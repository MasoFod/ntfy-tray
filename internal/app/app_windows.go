//go:build windows

package app

import (
	"fmt"
	"os"
	"runtime"
	"sync/atomic"
	"syscall"
	"unsafe"

	"github.com/MasoFod/ntfy-tray/internal/core"
	"github.com/MasoFod/ntfy-tray/internal/i18n"
)

type winMSG struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	ptX     int32
	ptY     int32
}

// Run 启动客户端主消息循环（单实例、DPI 自适应、WinRT 通知与订阅管理）。
func Run() {
	// 自动更新的替换辅助进程模式：在初始化窗口与单实例互斥锁之前执行。
	if maybeRunUpdaterMode() {
		return
	}
	runtime.LockOSThread()

	// Per-Monitor V2 DPI 感知（宏值 -4，即指针全 1 低 2 位补 0 的补码），失败则退回系统级 DPI 感知。
	r, _, _ := pSetProcessDpiAwarenessContext.Call(^uintptr(3))
	if r == 0 {
		pSetProcessDPIAware.Call()
	}

	// 设置进程 AUMID，改善任务栏和系统通知归属。
	aumid, _ := syscall.UTF16FromString(core.AppID)
	pSetCurrentProcessAppUserID.Call(uintptr(unsafe.Pointer(&aumid[0])))
	runtime.KeepAlive(aumid)

	// 单实例互斥：重复启动时把已有实例的小窗口唤出来，然后直接退出本进程。
	muName, _ := syscall.UTF16FromString("Local\\" + core.AppID + ".Mutex")
	hMutex, _, callErr := pCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(&muName[0])))
	runtime.KeepAlive(muName)
	alreadyRunning := false
	if errno, ok := callErr.(syscall.Errno); ok && int(errno) == errorAlreadyExists {
		alreadyRunning = true
	}
	if alreadyRunning {
		cls, _ := syscall.UTF16FromString(mainWindowClassName)
		existing, _, _ := pFindWindowW.Call(uintptr(unsafe.Pointer(&cls[0])), 0)
		runtime.KeepAlive(cls)
		if existing != 0 {
			postMsg(existing, wmAppShowMain, 0, 0)
		}
		if hMutex != 0 {
			pCloseHandle.Call(hMutex)
		}
		return
	}
	if hMutex != 0 {
		defer pCloseHandle.Call(hMutex)
	}

	_ = os.MkdirAll(core.AppDataDir(), 0o755)

	icc := initCommonControlsEx{
		DwSize: uint32(unsafe.Sizeof(initCommonControlsEx{})),
		DwICC:  iccListViewClasses | iccStandardClasses,
	}
	pInitCommonControlsEx.Call(uintptr(unsafe.Pointer(&icc)))

	cfgPath := core.ConfigFilePath()
	cfg, cfgErr := core.LoadConfig(cfgPath)
	i18n.SetLanguage(cfg.Language)

	// 创建前先确定鼠标所在目标显示器的有效 DPI 与工作区，避免按固定 96 DPI 建出在高缩放屏上过小的窗口。
	var cursorPt winPoint
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&cursorPt)))
	runtime.KeepAlive(&cursorPt)
	if cursorPt.X == 0 && cursorPt.Y == 0 {
		wa := primaryWorkArea()
		cursorPt.X = (wa.Left + wa.Right) / 2
		cursorPt.Y = (wa.Top + wa.Bottom) / 2
	}
	startMon := monitorFromCoords(cursorPt.X, cursorPt.Y)
	startDPI := effectiveDPIForMonitor(startMon)
	startWork := workAreaOfMonitor(startMon)

	mgr := core.NewManager()
	histErr := mgr.LoadHistory(core.HistoryFilePath(), cfg.Subscriptions)
	ts := newToastService()
	g = &guiApp{
		mgr:      mgr,
		notifier: ts,
		subs:     cfg.Subscriptions,
		dpi:      startDPI,
		statuses: make(map[string]core.StatusInfo),
	}
	if histErr != nil {
		g.lastToastNote = i18n.T("app.hist_read_err") + core.TruncateRunes(histErr.Error(), 60)
	}
	g.syncIconsForDPI()
	hInst, _, _ := pGetModuleHandleW.Call(0)
	g.hInst = hInst
	if !registerUIClasses(hInst) {
		messageBox(0, i18n.T("app.reg_ui_fail"), core.AppName, mbOK|mbIconError)
		return
	}

	regName, _ := syscall.UTF16FromString(mainWindowClassName)
	registeredClassNameUTF16 = regName // 保留切片，确保类名内存在整个进程生命周期有效
	cur, _, _ := pLoadCursorW.Call(0, idcArrow)
	wc := wndClassExW{
		CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		Style:         csDblClks, // 去掉 CS_HREDRAW/CS_VREDRAW，拖动缩放时由局部双缓冲与批处理刷新
		LpfnWndProc:   syscall.NewCallback(wndProc),
		HInstance:     hInst,
		HIcon:         g.hIcon,
		HCursor:       cur,
		HbrBackground: 0, // 背景由 WM_PAINT 双缓冲自绘，避免缩放/切页闪烁
		LpszClassName: &regName[0],
		HIconSm:       g.hIconSm,
	}
	wcAtom, _, _ := pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	runtime.KeepAlive(regName)
	if wcAtom == 0 {
		messageBox(0, i18n.T("app.reg_win_fail"), core.AppName, mbOK|mbIconError)
		return
	}

	dwStyle := uint32(wsOverlapped | wsCaption | wsSysMenu | wsMinimizeBox | wsMaximizeBox | wsThickFrame | wsClipChildren)
	outerW, outerH, winX, winY, fitOK := computeFittedOuterWindow(startWork, defaultClientW, defaultClientH, minClientW, minClientH, startDPI, dwStyle)
	_ = fitOK

	titleUTF16, _ := syscall.UTF16FromString(core.AppName)
	hwnd, _, _ := pCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(&regName[0])),
		uintptr(unsafe.Pointer(&titleUTF16[0])),
		uintptr(dwStyle),
		uintptr(int64(winX)), uintptr(int64(winY)),
		uintptr(outerW), uintptr(outerH),
		0, 0, hInst, 0,
	)
	runtime.KeepAlive(regName)
	runtime.KeepAlive(titleUTF16)
	if hwnd == 0 {
		messageBox(0, i18n.T("app.create_win_fail"), core.AppName, mbOK|mbIconError)
		return
	}
	g.hwnd = hwnd
	if g.hIconSm != 0 {
		sendMsg(hwnd, wmSetIcon, 0, g.hIconSm) // ICON_SMALL
		sendMsg(hwnd, wmSetIcon, 2, g.hIconSm) // ICON_SMALL2
	}
	if g.hIcon != 0 {
		sendMsg(hwnd, wmSetIcon, 1, g.hIcon) // ICON_BIG
	}
	configureWindowChrome(hwnd)

	ts.onNote = func(note string) {
		g.ioMu.Lock()
		g.lastToastNote = note
		g.ioMu.Unlock()
		postMsg(g.hwnd, wmAppToastNote, 0, 0)
	}
	ts.Start()

	mgr.SetHandlers(func(msg core.Message) {
		if !msg.Silent {
			title := msg.Title
			if title == "" {
				title = msg.SubName
			}
			if title == "" {
				title = i18n.T("toast.default_title")
			}
			body := msg.Body
			if body == "" {
				body = title
			}
			g.ioMu.Lock()
			g.lastBalloonURL = msg.Click
			g.ioMu.Unlock()
			ts.Enqueue(toastJob{
				title:    title,
				body:     body,
				attr:     displayServerText(msg.Server) + " · " + msg.Topic,
				priority: int(msg.Priority),
				clickURL: msg.Click,
			})
		}
		postMsg(g.hwnd, wmAppHistChanged, 0, 0)
	}, func() {
		if atomic.CompareAndSwapInt32(&g.statusPending, 0, 1) {
			postMsg(g.hwnd, wmAppSubStatus, 0, 0)
		}
	})

	addTrayIcon(g.hwnd, g.hIconTray, core.AppName)
	mgr.Reconcile(g.subs)
	g.updateSubStatuses()
	g.refreshHistory()

	if cfgErr != nil {
		messageBox(g.hwnd, fmt.Sprintf(i18n.T("dlg.config_read_fail_fmt"), cfgErr.Error()), core.AppName, mbOK|mbIconError)
		g.setStatus(i18n.T("status.config_read_fail") + core.TruncateRunes(cfgErr.Error(), 50))
		showMainWindowOnStart(g)
	} else if len(g.subs) == 0 {
		// 首次运行没有订阅时直接进入二级新建页引导添加；之后启动默认静默驻留后台。
		g.openNewSubscription()
		showMainWindowOnStart(g)
	}

	// 若上次通过一键更新启动，后台清理 .old 备份与更新暂存目录；自启路径随移动位置自动对齐。
	go func() {
		cleanupOldUpdateArtifacts()
		syncAutoStartPathIfEnabled()
	}()

	var m winMSG
	for {
		r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if r == 0 || int32(uint32(r)) == -1 {
			break
		}
		if m.message == wmKeyDown && isDescendantOrSelf(hwnd, m.hwnd) {
			if m.wParam == vkTab {
				ks, _, _ := pGetKeyState.Call(vkShift)
				var prev uintptr
				if ks&0x8000 != 0 {
					prev = 1
				}
				container := tabContainerFor(hwnd, m.hwnd)
				next, _, _ := pGetNextDlgTabItem.Call(container, m.hwnd, prev)
				if next != 0 {
					pSetFocus.Call(next)
				}
				continue
			}
			if m.wParam == vkEscape && g.currentPage == pageEditor {
				g.requestSwitchPage(pageSubs)
				continue
			}
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}

	// 清理资源并退出。
	mgr.Reconcile(nil)
	mgr.SaveHistoryNow()
	ts.Close()
	removeTrayIcon(g.hwnd)
	g.releaseResources()
	if g.hIcon != 0 {
		pDestroyIcon.Call(g.hIcon)
	}
	if g.hIconSm != 0 {
		pDestroyIcon.Call(g.hIconSm)
	}
	if g.hIconTray != 0 {
		pDestroyIcon.Call(g.hIconTray)
	}
}

func isDescendantOrSelf(root, h uintptr) bool {
	for i := 0; i < 64 && h != 0; i++ {
		if h == root {
			return true
		}
		ph, _, _ := pGetParent.Call(h)
		h = ph
	}
	return h == root
}

func tabContainerFor(root, h uintptr) uintptr {
	if h == 0 || h == root {
		return root
	}
	cur := h
	for i := 0; i < 64; i++ {
		ph, _, _ := pGetParent.Call(cur)
		if ph == 0 || ph == root {
			return cur
		}
		cur = ph
	}
	return root
}

func showMainWindowOnStart(a *guiApp) {
	a.showMainWindow()
}
