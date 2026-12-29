//go:build windows

package app

import (
	"runtime"
	"syscall"
	"testing"
	"unsafe"

	"github.com/MasoFod/ntfy-tray/internal/core"
)

func makeTestPointLParam(x, y int) uintptr {
	return uintptr(uint16(x)) | (uintptr(uint16(y)) << 16)
}

func TestModernCheckBehaviorAndPaint(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	r, _, _ := pSetProcessDpiAwarenessContext.Call(^uintptr(3))
	_ = r

	hInst, _, _ := pGetModuleHandleW.Call(0)
	if !registerUIClasses(hInst) {
		t.Fatal("registerUIClasses failed")
	}

	oldG := g
	defer func() { g = oldG }()
	a := &guiApp{dpi: 96, fontRoles: make(map[uintptr]int), fontReg: createUIFontPx(96, fwNormal, 13)}
	g = a
	defer func() {
		a.releaseSVGBitmaps()
		if a.fontReg != 0 {
			pDeleteObject.Call(a.fontReg)
		}
	}()

	cmdCount, lastID, lastCode := 0, 0, -1
	parentClass := "NtfyTrayModernCheckTestParent"
	clsName, _ := syscall.UTF16FromString(parentClass)
	cur, _, _ := pLoadCursorW.Call(0, idcArrow)
	parentProc := syscall.NewCallback(func(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
		if msg == wmCommand {
			cmdCount++
			lastID = int(wParam & 0xFFFF)
			lastCode = int((wParam >> 16) & 0xFFFF)
			return 0
		}
		r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
		return r
	})
	defer runtime.KeepAlive(parentProc)

	wc := wndClassExW{
		CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		LpfnWndProc:   parentProc,
		HInstance:     hInst,
		HCursor:       cur,
		LpszClassName: &clsName[0],
	}
	if atom, _, _ := pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); atom == 0 {
		t.Fatal("failed to register test parent window class")
	}
	defer pTestUnregisterCls.Call(uintptr(unsafe.Pointer(&clsName[0])))

	// 创建不显示（无 wsVisible）的父窗口，避免测试中弹出可见窗口。
	hwnd, _, _ := pCreateWindowExW.Call(0, uintptr(unsafe.Pointer(&clsName[0])), 0, wsOverlapped, 0, 0, 300, 120, 0, 0, hInst, 0)
	runtime.KeepAlive(clsName)
	if hwnd == 0 {
		t.Fatal("failed to create test parent window")
	}
	defer pDestroyWindow.Call(hwnd)

	const testID = 4321
	chk := a.addCheckbox(hwnd, "开机自动启动", testID)
	if chk == 0 {
		t.Fatal("addCheckbox returned NULL handle")
	}
	pSetWindowPos.Call(chk, 0, 0, 0, 180, 24, uintptr(swpNoZOrder|swpNoActivate))

	if isChecked(chk) {
		t.Fatal("checkbox should default to unchecked")
	}
	setCheckbox(chk, true)
	if !isChecked(chk) {
		t.Fatal("setCheckbox(true) did not set BM_GETCHECK")
	}
	// 触发一次真实 WM_PAINT 检查自绘光栅化与 SVG 对勾位图绘制路径无异常。
	sendMsg(chk, wmPaint, 0, 0)

	// 鼠标按下并松开在控件内部：应切换为未勾选并通知父窗口 BN_CLICKED。
	sendMsg(chk, wmLButtonDown, 1, makeTestPointLParam(8, 10))
	sendMsg(chk, wmLButtonUp, 0, makeTestPointLParam(8, 10))
	if isChecked(chk) {
		t.Fatal("mouse click inside checkbox should uncheck it")
	}
	if cmdCount != 1 || lastID != testID || lastCode != bnClicked {
		t.Fatalf("unexpected parent notification: count=%d id=%d code=%d", cmdCount, lastID, lastCode)
	}

	// 键盘空格键在 KeyUp 时切换。
	sendMsg(chk, wmKeyDown, vkSpace, 0)
	sendMsg(chk, wmKeyUp, vkSpace, 0)
	if !isChecked(chk) || cmdCount != 2 {
		t.Fatalf("space key toggle failed: checked=%v cmdCount=%d", isChecked(chk), cmdCount)
	}

	if got := sendMsg(chk, wmSize, 0, makeTestPointLParam(180, 24)); got != 0 {
		t.Fatalf("wmSize should be handled with return 0, got %d", got)
	}
	pDestroyWindow.Call(chk)
}

func TestMainWindowResizeWithoutSwitchingTabs(t *testing.T) {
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

	mgr := core.NewManager()
	subs := []core.Subscription{
		{ID: "r1", Name: "测试告警", Server: "https://ntfy.sh", Topic: "alerts", Enabled: true},
		{ID: "r2", Name: "内网运维", Server: "http://nas:8080", Topic: "ops", Enabled: true},
	}
	mgr.SeedState(subs, map[string]core.StatusInfo{
		"r1": {State: core.StateConnected},
		"r2": {State: core.StateReconnecting, Detail: "重连中"},
	}, nil)
	app := &guiApp{mgr: mgr, dpi: 96, statuses: map[string]core.StatusInfo{}, subs: subs}
	g = app

	clsName, _ := syscall.UTF16FromString("NtfyTrayResizeProbeMainWindow")
	wc := wndClassExW{
		CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		LpfnWndProc:   syscall.NewCallback(wndProc),
		HInstance:     hInst,
		LpszClassName: &clsName[0],
	}
	if atom, _, _ := pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); atom == 0 {
		t.Fatal("failed to register probe main window class")
	}
	defer pTestUnregisterCls.Call(uintptr(unsafe.Pointer(&clsName[0])))

	dwStyle := uint32(wsOverlapped | wsCaption | wsSysMenu | wsMinimizeBox | wsMaximizeBox | wsThickFrame)
	// 不启用 wsVisible：全程隐藏窗口句柄做几何与消息测试，不在用户桌面闪现窗口。
	hwnd, _, _ := pCreateWindowExW.Call(0, uintptr(unsafe.Pointer(&clsName[0])), 0, uintptr(dwStyle), 40, 40, 1120, 700, 0, 0, hInst, 0)
	runtime.KeepAlive(clsName)
	if hwnd == 0 {
		t.Fatal("failed to create probe main window")
	}
	defer func() {
		app.releaseResources()
		if app.hIcon != 0 {
			pDestroyIcon.Call(app.hIcon)
		}
		if app.hIconSm != 0 {
			pDestroyIcon.Call(app.hIconSm)
		}
		if app.hIconTray != 0 {
			pDestroyIcon.Call(app.hIconTray)
		}
		pDestroyWindow.Call(hwnd)
		// 排空 wmDestroy 投递的 WM_QUIT，避免影响同进程其他窗口测试。
		var m winMSG
		for {
			pr, _, _ := pTestPeekMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0x0012, 0x0012, 1)
			if pr == 0 {
				break
			}
		}
	}()

	sizes := [][2]int{{1160, 740}, {940, 580}, {1280, 780}, {900, 540}, {1080, 680}}
	for _, page := range []pageID{pageOverview, pageMessages, pageSubs, pageSettings, pageEditor} {
		app.switchPage(page)
		// 每个页面内连续多次缩放主窗口，中途不切换标签页，模拟用户拖拽边框过程。
		for _, sz := range sizes {
			pSetWindowPos.Call(hwnd, 0, 30, 30, uintptr(sz[0]), uintptr(sz[1]), uintptr(swpNoZOrder|swpNoActivate))

			var mc, pc winRect
			pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&mc)))
			ph := app.pageHwnds[page]
			if ph == 0 {
				t.Fatalf("page %v hwnd is NULL", page)
			}
			pGetClientRect.Call(ph, uintptr(unsafe.Pointer(&pc)))
			wantW := maxInt(1, int(mc.Right)-app.sidebarW())
			wantH := maxInt(1, int(mc.Bottom)-app.headerH()-app.statusH())
			gotW, gotH := int(pc.Right), int(pc.Bottom)
			if gotW != wantW || gotH != wantH {
				t.Fatalf("page %v after resize to %dx: page client = %dx%d, want %dx%d (not updated without tab switch)", page, sz, gotW, gotH, wantW, wantH)
			}
			assertRealChildrenNoOverlap(t, "resize without tab switch", ph)
		}
	}
}
