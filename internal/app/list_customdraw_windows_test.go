//go:build windows

package app

import (
	"runtime"
	"syscall"
	"testing"
	"unsafe"

	"github.com/MasoFod/ntfy-tray/internal/core"
)

func TestListStatusCustomDrawStaysInsideRowRect(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	pSetProcessDpiAwarenessContext.Call(^uintptr(3))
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
		{ID: "ds", Name: "DeepSeek更新监控", Server: "https://ntfy.sh", Topic: "ds-monitor", Enabled: true},
	}
	mgr.SeedState(subs, map[string]core.StatusInfo{"ds": {State: core.StateConnected}}, nil)
	app := &guiApp{mgr: mgr, dpi: 96, subs: subs, statuses: map[string]core.StatusInfo{}, history: mgr.History()}
	g = app

	clsName, _ := syscall.UTF16FromString("NtfyTrayCustomDrawTestWindow")
	wc := wndClassExW{
		CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		LpfnWndProc:   syscall.NewCallback(wndProc),
		HInstance:     hInst,
		LpszClassName: &clsName[0],
	}
	if atom, _, _ := pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); atom == 0 {
		t.Fatal("register probe window class failed")
	}
	defer pTestUnregisterCls.Call(uintptr(unsafe.Pointer(&clsName[0])))

	dwStyle := uint32(wsOverlapped | wsCaption | wsSysMenu | wsMinimizeBox | wsMaximizeBox | wsThickFrame)
	hwnd, _, _ := pCreateWindowExW.Call(0, uintptr(unsafe.Pointer(&clsName[0])), 0, uintptr(dwStyle), 20, 20, 1120, 700, 0, 0, hInst, 0)
	runtime.KeepAlive(clsName)
	if hwnd == 0 {
		t.Fatal("create probe window failed")
	}
	app.hwnd = hwnd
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
		var m winMSG
		for {
			pr, _, _ := pTestPeekMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0x0012, 0x0012, 1)
			if pr == 0 {
				break
			}
		}
	}()

	app.updateSubStatuses()
	app.switchPage(pageOverview)
	app.layout()

	lh := app.ovSubList
	if cnt := int(sendMsg(lh, lvmGetItemCount, 0, 0)); cnt < 1 {
		t.Fatalf("overview sub list item count = %d, want >= 1", cnt)
	}
	var rowRc winRect
	if sendMsg(lh, lvmGetItemRect, 0, uintptr(unsafe.Pointer(&rowRc))) == 0 {
		t.Fatal("LVM_GETITEMRECT failed for row 0")
	}

	// 构造与真机一致的自绘回调：CDDS_ITEMPREPAINT 且 nm.Rc = (0,0,0,0)。
	var crc winRect
	pGetClientRect.Call(lh, uintptr(unsafe.Pointer(&crc)))
	w, h := maxInt(32, int(crc.Right)), maxInt(64, int(crc.Bottom))
	screenDC, _, _ := pGetDC.Call(0)
	memDC, _, _ := pCreateCompatibleDC.Call(screenDC)
	bi := bitmapInfoHeader{}
	bi.BiSize = uint32(unsafe.Sizeof(bi))
	bi.BiWidth = int32(w)
	bi.BiHeight = -int32(h)
	bi.BiPlanes = 1
	bi.BiBitCount = 32
	var bits unsafe.Pointer
	hbm, _, _ := pCreateDIBSection.Call(screenDC, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	oldBmp, _, _ := pSelectObject.Call(memDC, hbm)
	defer func() {
		pSelectObject.Call(memDC, oldBmp)
		pDeleteObject.Call(hbm)
		pDeleteDC.Call(memDC)
		pReleaseDC.Call(0, screenDC)
	}()

	fillRectColor(memDC, rectWH(0, 0, w, h), colorCardBg)
	nm := nmCustomDrawW{
		Hdr:         nmHdr{hwndFrom: lh, code: nmCustomDraw},
		DwDrawStage: cddsItemPrePaint,
		Hdc:         memDC,
		Rc:          winRect{}, // 与真机 CDDS_ITEMPREPAINT 一致传入空矩形
		DwItemSpec:  0,
	}
	r, handled := app.handleCustomDraw(uintptr(unsafe.Pointer(&nm)))
	if !handled || r != cdrfSkipDefault {
		t.Fatalf("custom draw not handled: handled=%v ret=%d", handled, r)
	}

	buf := unsafe.Slice((*byte)(bits), w*h*4)
	pixelAt := func(x, y int) (byte, byte, byte) {
		if x < 0 || y < 0 || x >= w || y >= h {
			return 255, 255, 255
		}
		i := (y*w + x) * 4
		return buf[i+2], buf[i+1], buf[i] // r, g, b
	}

	// 1. 行矩形上方的表头区域（y < rowTop）绝不能出现任何被自绘污染的像素。
	rowTop, rowBot := int(rowRc.Top), int(rowRc.Bottom)
	strayAbove := 0
	for y := 0; y < rowTop; y++ {
		for x := 0; x < w; x++ {
			rr, gg, bb := pixelAt(x, y)
			if rr != 255 || gg != 255 || bb != 255 {
				strayAbove++
			}
		}
	}
	if strayAbove != 0 {
		t.Fatalf("found %d stray pixels drawn above row rect (y < %d) — green dot in header bug", strayAbove, rowTop)
	}

	// 2. 状态列内应存在绿色圆点和“已连接”文字（均位于行高度范围内）。
	w0 := int(int32(uint32(sendMsg(lh, lvmGetColumnWidth, 0, 0))))
	w1 := int(int32(uint32(sendMsg(lh, lvmGetColumnWidth, 1, 0))))
	statusLeft := w0 + w1
	dotGreenPx, textPx, namePx := 0, 0, 0
	for y := rowTop + 1; y < rowBot-1 && y < h; y++ {
		for x := statusLeft; x < minInt(w, statusLeft+app.sc(28)); x++ {
			rr, gg, bb := pixelAt(x, y)
			if gg > 130 && rr < 90 && bb < 120 { // colorAccent 绿色
				dotGreenPx++
			}
		}
		for x := statusLeft + app.sc(22); x < minInt(w, statusLeft+app.sc(100)); x++ {
			rr, gg, _ := pixelAt(x, y)
			if gg > 120 && rr < 100 { // “已连接”绿色文字笔画
				textPx++
			}
		}
		for x := app.sc(4); x < minInt(w, w0-app.sc(6)); x++ {
			rr, gg, bb := pixelAt(x, y)
			if rr < 120 && gg < 120 && bb < 120 { // 深色名称文字
				namePx++
			}
		}
	}
	if dotGreenPx < 8 {
		t.Fatalf("status dot missing inside row rect (rowTop=%d rowBot=%d): greenPx=%d", rowTop, rowBot, dotGreenPx)
	}
	if textPx < 10 {
		t.Fatalf("status text missing inside row rect: textPx=%d", textPx)
	}
	if namePx < 10 {
		t.Fatalf("row name text missing inside row rect: namePx=%d", namePx)
	}
}
