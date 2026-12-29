//go:build windows

package app

import (
	"runtime"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/MasoFod/ntfy-tray/internal/core"
)

var (
	pTestGetWindow     = user32.NewProc("GetWindow")
	pTestPeekMessageW  = user32.NewProc("PeekMessageW")
	pTestUnregisterCls = user32.NewProc("UnregisterClassW")
)

func directVisibleChildrenRects(parent uintptr) []namedRect {
	var out []namedRect
	ch, _, _ := pTestGetWindow.Call(parent, 5) // GW_CHILD
	for ch != 0 {
		if isWindowVisible(ch) {
			var r winRect
			pGetWindowRect.Call(ch, uintptr(unsafe.Pointer(&r)))
			id, _, _ := pGetDlgCtrlID.Call(ch)
			out = append(out, namedRect{rect: r, id: int(id)})
		}
		next, _, _ := pTestGetWindow.Call(ch, 2) // GW_HWNDNEXT
		ch = next
	}
	return out
}

type namedRect struct {
	rect winRect
	id   int
}

func assertRealChildrenNoOverlap(t *testing.T, ctx string, parent uintptr) {
	t.Helper()
	items := directVisibleChildrenRects(parent)
	for i := 0; i < len(items); i++ {
		for j := i + 1; j < len(items); j++ {
			if testRectOverlap(items[i].rect, items[j].rect) {
				t.Errorf("%s: visible child id=%d (%+v) overlaps id=%d (%+v)", ctx, items[i].id, items[i].rect, items[j].id, items[j].rect)
			}
		}
	}
}

// TestDPIChangeAndResizeRealControlsNoOverlap 在真实窗口句柄上模拟跨 DPI 切换与最小尺寸缩放。
// 不启动网络协程与通知服务，不读写用户真实配置。
func TestDPIChangeAndResizeRealControlsNoOverlap(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	r, _, _ := pSetProcessDpiAwarenessContext.Call(^uintptr(3))
	_ = r

	icc := initCommonControlsEx{
		DwSize: uint32(unsafe.Sizeof(initCommonControlsEx{})),
		DwICC:  iccListViewClasses | iccStandardClasses,
	}
	pInitCommonControlsEx.Call(uintptr(unsafe.Pointer(&icc)))

	oldG := g
	defer func() { g = oldG }()

	hInst, _, _ := pGetModuleHandleW.Call(0)
	if !registerUIClasses(hInst) {
		t.Fatal("registerUIClasses failed")
	}

	mgr := core.NewManager() // 不调用 Reconcile，不启动任何连接协程
	subs := []core.Subscription{
		{ID: "s1", Name: "运维告警中心", Server: "https://ntfy.sh", Topic: "ops-alerts", Enabled: true},
		{ID: "s2", Name: "家庭智能助手", Server: "http://nas:8080", Topic: "home-lab", Enabled: true, Mute: true},
		{ID: "s3", Name: "发布流水线", Server: "https://ci.example.com", Topic: "release-ci", Enabled: false},
		{ID: "s4", Name: "边缘节点同步", Server: "https://edge.example.com", Topic: "edge-sync", Enabled: true},
	}
	statuses := map[string]core.StatusInfo{
		"s1": {State: core.StateConnected},
		"s2": {State: core.StateConnected},
		"s3": {State: core.StateStopped},
		"s4": {State: core.StateReconnecting, Detail: "连接超时"},
	}
	var msgs []core.Message
	for i := 0; i < 24; i++ {
		msgs = append(msgs, core.Message{
			ID: "m" + string(rune('a'+i%26)), Time: time.Now().Unix() - int64(i*60),
			Title: "测试消息标题", Body: "这是一段用于布局验证的正文内容。\n第二行文本。",
			SubID: subs[i%len(subs)].ID, SubName: subs[i%len(subs)].DisplayName(), Topic: subs[i%len(subs)].Topic,
			Server: subs[i%len(subs)].Server, Received: time.Now().Add(-time.Duration(i) * time.Minute),
		})
	}
	mgr.SeedState(subs, statuses, msgs)

	app := &guiApp{mgr: mgr, dpi: 96, statuses: map[string]core.StatusInfo{}}
	g = app

	clsName := "NtfyTrayDPIProbeMainWindow"
	cls, _ := syscall.UTF16FromString(clsName)
	wc := wndClassExW{
		CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		Style:         0,
		LpfnWndProc:   syscall.NewCallback(wndProc),
		HInstance:     hInst,
		LpszClassName: &cls[0],
	}
	if atom, _, _ := pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); atom == 0 {
		t.Fatal("register probe main class failed")
	}
	defer pTestUnregisterCls.Call(uintptr(unsafe.Pointer(&cls[0])))

	dwStyle := uint32(wsOverlapped | wsCaption | wsSysMenu | wsMinimizeBox | wsMaximizeBox | wsThickFrame | wsClipChildren)
	wa := workAreaForWindow(0)
	ow, oh, ox, oy, ok := computeFittedOuterWindow(wa, defaultClientW, defaultClientH, minClientW, minClientH, 96, dwStyle)
	if !ok {
		t.Fatal("computeFittedOuterWindow failed")
	}
	hwnd, _, _ := pCreateWindowExW.Call(
		0, uintptr(unsafe.Pointer(&cls[0])), 0, uintptr(dwStyle),
		uintptr(int64(ox)), uintptr(int64(oy)), uintptr(ow), uintptr(oh),
		0, 0, hInst, 0,
	)
	runtime.KeepAlive(cls)
	if hwnd == 0 {
		t.Fatal("create probe window failed")
	}
	defer func() {
		app.releaseResources()
		if app.hIconSm != 0 {
			pDestroyIcon.Call(app.hIconSm)
		}
		if app.hIconTray != 0 {
			pDestroyIcon.Call(app.hIconTray)
		}
		pDestroyWindow.Call(hwnd)
		// 清理 wmDestroy 投递的 WM_QUIT，避免残留到测试进程后续窗口操作。
		var m winMSG
		for {
			pr, _, _ := pTestPeekMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0x0012, 0x0012, 1) // WM_QUIT, PM_REMOVE
			if pr == 0 {
				break
			}
		}
	}()
	app.hwnd = hwnd
	app.hIcon = createAppIcon()
	defer func() {
		if app.hIcon != 0 {
			pDestroyIcon.Call(app.hIcon)
		}
	}()

	pages := []pageID{pageOverview, pageMessages, pageSubs, pageSettings}
	for _, dpi := range []int{96, 120, 144, 192} {
		// 1. 模拟跨显示器 WM_DPICHANGED（wParam 高低字分别为水平/垂直 DPI，lParam 为建议外框）。
		sugW, sugH, sx, sy, _ := computeFittedOuterWindow(wa, defaultClientW, defaultClientH, minClientW, minClientH, dpi, dwStyle)
		sug := winRect{Left: int32(sx), Top: int32(sy), Right: int32(sx + sugW), Bottom: int32(sy + sugH)}
		wParam := uintptr(uint16(dpi)) | (uintptr(uint16(dpi)) << 16)
		sendMsg(hwnd, wmDpiChanged, wParam, uintptr(unsafe.Pointer(&sug)))
		runtime.KeepAlive(&sug)
		if app.dpi != dpi {
			t.Fatalf("expected dpi %d after WM_DPICHANGED, got %d", dpi, app.dpi)
		}

		for _, p := range pages {
			app.switchPage(p)
			assertRealChildrenNoOverlap(t, "DPI switched page", app.pageHwnds[p])
		}
		app.openNewSubscription()
		assertRealChildrenNoOverlap(t, "new editor page", app.pageHwnds[pageEditor])
		app.openEditSubscription(0)
		assertRealChildrenNoOverlap(t, "edit editor page", app.pageHwnds[pageEditor])

		// 2. 请求极小窗口尺寸，触发 WM_GETMINMAXINFO 钳制到当前 DPI 与工作区允许的最小尺寸。
		pSetWindowPos.Call(hwnd, 0, 60, 40, 320, 240, 0)
		var cr winRect
		pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&cr)))
		cw, ch := int(cr.Right-cr.Left), int(cr.Bottom-cr.Top)
		t.Logf("dpi=%d clamped tiny SetWindowPos -> client %dx%d (logical ~%dx%d)", dpi, cw, ch, cw*96/dpi, ch*96/dpi)

		for _, p := range pages {
			app.switchPage(p)
			assertRealChildrenNoOverlap(t, "min-size page", app.pageHwnds[p])
		}
		app.openNewSubscription()
		assertRealChildrenNoOverlap(t, "min-size editor", app.pageHwnds[pageEditor])
	}
}
