//go:build windows

package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/MasoFod/ntfy-tray/internal/core"
)

const (
	updaterFlag        = "--apply-update"
	updateStageDirName = ".ntfy-tray-update"
	updateErrorLogName = "update-error.log"

	synchronizeAccess     = 0x00100000
	detachedProcess       = 0x00000008
	createNewProcessGroup = 0x00000200
)

var (
	pOpenProcess         = kernel32.NewProc("OpenProcess")
	pWaitForSingleObject = kernel32.NewProc("WaitForSingleObject")
)

type updateEventKind int

const (
	updateEvChecked updateEventKind = iota + 1
	updateEvProgress
	updateEvReadyToApply
	updateEvFailed
)

type updateEvent struct {
	kind    updateEventKind
	rel     *core.ReleaseInfo
	err     error
	percent int
}

// updateUIState 的所有字段（除 ch 由工作协程读取外）仅在主消息循环线程读写。
type updateUIState struct {
	ch           chan updateEvent
	busy         bool
	status       string
	availableTag string
	release      *core.ReleaseInfo
	lastPct      int
	stageDir     string
	targetExe    string
}

func displayCurrentVersionLabel() string {
	v := strings.TrimSpace(core.Version)
	if v == "" || strings.EqualFold(v, "dev") || strings.HasPrefix(strings.ToLower(v), "0.0.0-dev") {
		return "本地开发构建 (" + v + ")"
	}
	return v
}

func (a *guiApp) invalidateSettingsView() {
	if a.pageHwnds[pageSettings] != 0 {
		pInvalidateRect.Call(a.pageHwnds[pageSettings], 0, 1)
	}
}

func (a *guiApp) onClickCheckUpdate() {
	if a.upd.ch == nil {
		a.upd.ch = make(chan updateEvent, 16)
	}
	if a.upd.busy {
		return
	}
	// 若已检查到可安装的新版本，按钮处于“一键更新”状态。
	if a.upd.availableTag != "" && a.upd.release != nil {
		a.beginApplyUpdate()
		return
	}

	a.upd.busy = true
	a.upd.status = "正在从 GitHub Releases 检查最新正式版…"
	setWinText(a.btnCheckUpdate, "检查中…")
	a.setStatus("正在检查更新…")
	a.invalidateSettingsView()

	ch := a.upd.ch
	hwnd := a.hwnd
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		rel, err := core.FetchLatestRelease(ctx, nil)
		ch <- updateEvent{kind: updateEvChecked, rel: rel, err: err}
		postMsg(hwnd, wmAppUpdateEvent, 0, 0)
	}()
}

func (a *guiApp) beginApplyUpdate() {
	rel := a.upd.release
	if rel == nil || a.upd.busy {
		return
	}
	exePath, err := os.Executable()
	if err != nil || strings.TrimSpace(exePath) == "" {
		a.showUpdateApplyError("无法获取当前程序路径", rel.HTMLURL)
		return
	}
	exePath, _ = filepath.Abs(exePath)
	stageDir := filepath.Join(filepath.Dir(exePath), updateStageDirName)

	// 提前检查安装目录写权限，避免下载后才发现无法替换文件。
	if werr := probeDirWritable(stageDir); werr != nil {
		msg := "当前程序所在目录没有写入权限，无法直接替换程序（例如放在 Program Files 目录下）。\n\n点击“是”在浏览器中打开下载页面手动更新，点击“否”取消。"
		if messageBox(a.hwnd, msg, "无法自动更新", mbYesNo|mbIconWarning) == idYes {
			openShellTarget(rel.HTMLURL)
		}
		return
	}

	if a.upd.ch == nil {
		a.upd.ch = make(chan updateEvent, 16)
	}
	a.upd.busy = true
	a.upd.stageDir = stageDir
	a.upd.targetExe = exePath
	a.upd.lastPct = -1
	a.upd.status = "正在准备下载更新包…"
	setWinText(a.btnCheckUpdate, "准备中…")
	a.setStatus("正在准备自动更新…")
	a.invalidateSettingsView()

	ch := a.upd.ch
	hwnd := a.hwnd
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
		defer cancel()
		downloadAndStageUpdate(ctx, ch, hwnd, stageDir, rel, runtime.GOARCH)
	}()
}

func probeDirWritable(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	probe := filepath.Join(dir, ".write-probe")
	if err := os.WriteFile(probe, []byte("ok"), 0o600); err != nil {
		return err
	}
	return os.Remove(probe)
}

func sendUpdateEvent(ch chan updateEvent, hwnd uintptr, ev updateEvent, blocking bool) {
	if blocking {
		ch <- ev
		postMsg(hwnd, wmAppUpdateEvent, 0, 0)
		return
	}
	select {
	case ch <- ev:
		postMsg(hwnd, wmAppUpdateEvent, 0, 0)
	default:
	}
}

func downloadAndStageUpdate(ctx context.Context, ch chan updateEvent, hwnd uintptr, stageDir string, rel *core.ReleaseInfo, goarch string) {
	fail := func(err error) {
		sendUpdateEvent(ch, hwnd, updateEvent{kind: updateEvFailed, err: err}, true)
	}

	zipAsset, sumsAsset, err := core.SelectUpdateAssets(rel, goarch)
	if err != nil {
		fail(err)
		return
	}

	sumsData, err := core.DownloadBytes(ctx, nil, sumsAsset.BrowserDownloadURL, 4<<20)
	if err != nil {
		fail(fmt.Errorf("获取 SHA256 校验信息失败：%w", err))
		return
	}
	zipName := filepath.Base(zipAsset.Name)
	expectedSHA, err := core.ExpectedSHA256(core.ParseSHA256Sums(string(sumsData)), zipName)
	if err != nil {
		fail(err)
		return
	}

	zipPath := filepath.Join(stageDir, zipName)
	lastPct := -1
	progress := func(done, total int64) {
		if total <= 0 {
			return
		}
		pct := int(done * 100 / total)
		if pct < 0 {
			pct = 0
		} else if pct > 100 {
			pct = 100
		}
		if pct == lastPct {
			return
		}
		lastPct = pct
		sendUpdateEvent(ch, hwnd, updateEvent{kind: updateEvProgress, percent: pct}, false)
	}
	if err := core.DownloadFile(ctx, nil, zipAsset.BrowserDownloadURL, zipPath, zipAsset.Size, progress); err != nil {
		fail(err)
		return
	}
	if err := core.VerifyFileSHA256(zipPath, expectedSHA); err != nil {
		_ = os.Remove(zipPath)
		fail(err)
		return
	}

	stagedExe := filepath.Join(stageDir, "ntfy-tray.exe")
	if err := core.ExtractExeFromZip(zipPath, stagedExe, 0); err != nil {
		fail(err)
		return
	}
	// 复制一份作为独立替换辅助进程，避免辅助进程锁定待替换的新 exe。
	helperExe := filepath.Join(stageDir, "updater.exe")
	if err := copyFileBytes(stagedExe, helperExe); err != nil {
		fail(err)
		return
	}
	_ = os.Remove(zipPath)

	sendUpdateEvent(ch, hwnd, updateEvent{kind: updateEvReadyToApply}, true)
}

func copyFileBytes(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".tmp"
	_ = os.Remove(tmp)
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	_ = os.Remove(dst)
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func (a *guiApp) drainUpdateEvents() {
	if a.upd.ch == nil {
		return
	}
	for {
		select {
		case ev := <-a.upd.ch:
			a.applyUpdateEvent(ev)
		default:
			return
		}
	}
}

func (a *guiApp) applyUpdateEvent(ev updateEvent) {
	switch ev.kind {
	case updateEvProgress:
		if ev.percent == a.upd.lastPct {
			return
		}
		a.upd.lastPct = ev.percent
		a.upd.status = fmt.Sprintf("正在下载更新包… %d%%（下载后自动校验 SHA256）", ev.percent)
		a.setStatus(fmt.Sprintf("正在下载更新 %d%%", ev.percent))
		a.invalidateSettingsView()

	case updateEvChecked:
		a.upd.busy = false
		if ev.err != nil {
			a.upd.availableTag = ""
			if errors.Is(ev.err, core.ErrNoRelease) {
				a.upd.status = "尚未发现已发布的正式版本（仓库可能还未发布 Release）。"
			} else {
				a.upd.status = "检查更新失败：" + core.TruncateRunes(ev.err.Error(), 85)
			}
			setWinText(a.btnCheckUpdate, "检查更新")
			a.setStatus("检查更新未完成")
			a.invalidateSettingsView()
			return
		}

		a.upd.release = ev.rel
		if core.IsUpdateAvailable(core.Version, ev.rel.TagName) {
			curLabel := displayCurrentVersionLabel()
			a.upd.availableTag = ev.rel.TagName
			a.upd.status = fmt.Sprintf("发现新版本 %s（当前 %s）。点击“一键更新”自动下载、校验并重启。", ev.rel.TagName, curLabel)
			setWinText(a.btnCheckUpdate, "一键更新")
			a.setStatus("发现新版本 " + ev.rel.TagName)
			a.invalidateSettingsView()
			msg := fmt.Sprintf("发现新版本 %s（当前 %s）。\n\n是否立即下载并自动更新？程序会自动完成下载与校验，随后短暂关闭并重新启动。", ev.rel.TagName, curLabel)
			if messageBox(a.hwnd, msg, "发现新版本", mbYesNo|mbIconQuestion) == idYes {
				a.beginApplyUpdate()
			}
		} else {
			a.upd.availableTag = ""
			a.upd.status = fmt.Sprintf("当前已是最新版本（%s）。", ev.rel.TagName)
			setWinText(a.btnCheckUpdate, "检查更新")
			a.setStatus("当前已是最新版本")
			a.invalidateSettingsView()
		}

	case updateEvReadyToApply:
		a.upd.status = "更新包已下载并通过 SHA256 校验，正在关闭并安装新版本…"
		a.invalidateSettingsView()

		helperExe := filepath.Join(a.upd.stageDir, "updater.exe")
		stagedExe := filepath.Join(a.upd.stageDir, "ntfy-tray.exe")
		targetExe := a.upd.targetExe
		cmd := exec.Command(helperExe,
			updaterFlag,
			"--pid="+strconv.Itoa(os.Getpid()),
			"--target="+targetExe,
			"--source="+stagedExe,
		)
		cmd.Dir = filepath.Dir(targetExe)
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: detachedProcess | createNewProcessGroup}
		if err := cmd.Start(); err != nil {
			a.upd.busy = false
			a.upd.status = "无法启动更新程序：" + core.TruncateRunes(err.Error(), 70)
			setWinText(a.btnCheckUpdate, "一键更新")
			a.setStatus("启动更新程序失败")
			a.invalidateSettingsView()
			return
		}
		_ = cmd.Process.Release()

		// 走正常退出链：触发 wmDestroy -> PostQuitMessage，随后消息循环退出并保存历史、释放单实例互斥锁。
		pDestroyWindow.Call(a.hwnd)

	case updateEvFailed:
		a.upd.busy = false
		msg := "未知错误"
		if ev.err != nil {
			msg = ev.err.Error()
		}
		a.upd.status = "自动更新失败：" + core.TruncateRunes(msg, 80)
		if a.upd.release != nil && a.upd.availableTag != "" {
			setWinText(a.btnCheckUpdate, "一键更新")
		} else {
			setWinText(a.btnCheckUpdate, "检查更新")
		}
		a.setStatus("自动更新失败")
		a.invalidateSettingsView()
		manualTip := ""
		if a.upd.release != nil {
			manualTip = "\n\n若目录权限不足，可将程序移到桌面等有写权限的目录后重试。"
		}
		messageBox(a.hwnd, "自动更新未完成：\n"+msg+manualTip, "更新失败", mbOK|mbIconWarning)
	}
}

func (a *guiApp) showUpdateApplyError(msg, htmlURL string) {
	if htmlURL != "" && messageBox(a.hwnd, msg+"\n\n点击“是”打开下载页面手动更新。", "更新失败", mbYesNo|mbIconWarning) == idYes {
		openShellTarget(htmlURL)
	}
}

// maybeRunUpdaterMode 检查是否以替换辅助进程模式启动；若是则执行替换并以指定退出码终止进程。
func maybeRunUpdaterMode() bool {
	if len(os.Args) < 2 || os.Args[1] != updaterFlag {
		return false
	}
	fs := flag.NewFlagSet("apply-update", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	pid := fs.Int("pid", 0, "")
	target := fs.String("target", "", "")
	source := fs.String("source", "", "")
	if err := fs.Parse(os.Args[2:]); err != nil || *pid <= 0 || *target == "" || *source == "" {
		os.Exit(2)
	}
	os.Exit(runUpdateHelper(*pid, *target, *source))
	return true
}

func runUpdateHelper(pid int, target, source string) int {
	if !filepath.IsAbs(target) || !filepath.IsAbs(source) || pid <= 0 {
		return 2
	}

	// 等待旧主进程完全退出（含文件句柄与互斥锁释放）。
	if h, _, _ := pOpenProcess.Call(synchronizeAccess, 0, uintptr(pid)); h != 0 {
		pWaitForSingleObject.Call(h, 60000)
		pCloseHandle.Call(h)
	}
	time.Sleep(300 * time.Millisecond)

	if err := swapExecutableFiles(target, source, 30, 500*time.Millisecond); err != nil {
		writeUpdateErrorLog(fmt.Sprintf("替换可执行文件失败（已尽量回退到原版本）: %v", err))
		startDetachedGUI(target)
		return 1
	}

	startDetachedGUI(target)
	// 暂存目录（含正在退出的本 updater.exe）与 .old 备份由新启动的主程序在后台清理。
	return 0
}

// swapExecutableFiles 将 source 替换到 target（旧文件先改名为 target.old，失败时自动回滚）。
// 替换成功后 target.old 保留给主程序下次启动时清理。
func swapExecutableFiles(target, source string, tries int, interval time.Duration) error {
	backup := target + ".old"
	_ = os.Remove(backup)
	// 先将旧 exe 重命名让位（NTFS 同卷重命名是原子的，且避免旧 exe 句柄残留导致覆盖失败）。
	if err := renameWithRetry(target, backup, tries, interval); err != nil {
		return fmt.Errorf("移动旧程序让位失败: %w", err)
	}
	if err := renameWithRetry(source, target, tries, interval); err != nil {
		// 回滚：恢复旧 exe，确保用户手里仍有一份可用程序。
		if rbErr := renameWithRetry(backup, target, tries, interval); rbErr != nil {
			return fmt.Errorf("写入新程序失败 (%v)，且回滚失败 (%v)", err, rbErr)
		}
		return fmt.Errorf("写入新程序失败，已恢复原版本: %w", err)
	}
	return nil
}

func renameWithRetry(oldPath, newPath string, tries int, interval time.Duration) error {
	var err error
	for i := 0; i < tries; i++ {
		err = os.Rename(oldPath, newPath)
		if err == nil {
			return nil
		}
		time.Sleep(interval)
	}
	return err
}

func startDetachedGUI(target string) {
	cmd := exec.Command(target)
	cmd.Dir = filepath.Dir(target)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNewProcessGroup}
	if err := cmd.Start(); err == nil {
		_ = cmd.Process.Release()
	}
}

func writeUpdateErrorLog(detail string) {
	path := filepath.Join(core.AppDataDir(), updateErrorLogName)
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	line := time.Now().Format("2006-01-02 15:04:05") + " " + detail + "\n"
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	_, _ = f.WriteString(line)
	_ = f.Close()
}

// cleanupOldUpdateArtifacts 在程序启动后后台清理上次更新的备份文件与暂存目录。
func cleanupOldUpdateArtifacts() {
	time.Sleep(3 * time.Second)
	exePath, err := os.Executable()
	if err != nil || exePath == "" {
		return
	}
	exePath = filepath.Clean(exePath)
	for i := 0; i < 5; i++ {
		err := os.Remove(exePath + ".old")
		if err == nil || os.IsNotExist(err) {
			break
		}
		time.Sleep(1 * time.Second)
	}
	_ = os.RemoveAll(filepath.Join(filepath.Dir(exePath), updateStageDirName))
}
