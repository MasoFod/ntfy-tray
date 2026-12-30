//go:build windows

package app

import (
	"runtime"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/MasoFod/ntfy-tray/internal/i18n"
)

const (
	selectClassName      = "NtfyTraySelect"
	selectPopupClassName = "NtfyTraySelectPopup"

	wsPopup        = 0x80000000
	wsExNoActivate = 0x08000000
	wsExToolWindow = 0x00000080
	csDropShadow   = 0x00020000

	wmMouseWheel     = 0x020A
	wmCaptureChanged = 0x0215
	wmActivateApp    = 0x001C
	wmMove           = 0x0003

	vkHome = 0x24
	vkEnd  = 0x23
	vkUp   = 0x26
	vkDown = 0x28

	cbGetCount = 0x0146

	cbErrRet = ^uintptr(0)
)

var (
	pWindowFromPoint = user32.NewProc("WindowFromPoint")
	pScreenToClient  = user32.NewProc("ScreenToClient")
	pGetCapture      = user32.NewProc("GetCapture")
)

type selectState struct {
	items     []string
	cur       int
	active    int // 弹出列表中的高亮下标
	hover     bool
	open      bool
	scroll    int // 弹出列表顶部可见项下标
	hoverItem int // 鼠标悬停项下标（-1 无）
	ignoreUp  bool
	popup     uintptr
	closedMs  int64
}

var (
	gOpenSelectHwnd       uintptr
	selectPopupOwnerByHwd = make(map[uintptr]uintptr)
	gClosingSelectPopup   bool
)

func (a *guiApp) selectStateOf(hwnd uintptr) *selectState {
	if a.selects == nil {
		a.selects = make(map[uintptr]*selectState)
	}
	st := a.selects[hwnd]
	if st == nil {
		st = &selectState{cur: -1, active: -1, hoverItem: -1}
		a.selects[hwnd] = st
	}
	return st
}

func utf16FromPtr(p uintptr) string {
	if p == 0 {
		return ""
	}
	var buf []uint16
	ptr := (*uint16)(unsafe.Pointer(p))
	for i := 0; i < 8192; i++ {
		v := *(*uint16)(unsafe.Pointer(uintptr(unsafe.Pointer(ptr)) + uintptr(i)*2))
		if v == 0 {
			break
		}
		buf = append(buf, v)
	}
	return string(utf16.Decode(buf))
}

func (a *guiApp) selectNotifyChange(hwnd uintptr) {
	parent, _, _ := pGetParent.Call(hwnd)
	id, _, _ := pGetDlgCtrlID.Call(hwnd)
	if parent != 0 {
		sendMsg(parent, wmCommand, uintptr(uint16(id))|(uintptr(cbnSelChange)<<16), hwnd)
	}
}

func selectWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	if g == nil {
		r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
		return r
	}
	a := g
	st := a.selectStateOf(hwnd)

	switch msg {
	case wmCreate:
		return 0
	case wmEraseBkgnd:
		return 1
	case wmPaint:
		a.paintSelectClosed(hwnd, st)
		return 0
	case wmSetFont, wmSetText:
		r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
		pInvalidateRect.Call(hwnd, 0, 0)
		return r
	case cbAddString:
		s := utf16FromPtr(lParam)
		st.items = append(st.items, s)
		pInvalidateRect.Call(hwnd, 0, 0)
		return uintptr(len(st.items) - 1)
	case cbResetContent:
		a.closeSelectPopup(hwnd)
		st.items = nil
		st.cur = -1
		pInvalidateRect.Call(hwnd, 0, 0)
		return 0
	case cbSetCurSel:
		idx := int(int32(uint32(wParam)))
		if idx < -1 || idx >= len(st.items) {
			return cbErrRet
		}
		st.cur = idx
		pInvalidateRect.Call(hwnd, 0, 0)
		return uintptr(idx)
	case cbGetCurSel:
		return uintptr(uint32(int32(st.cur)))
	case cbGetCount:
		return uintptr(len(st.items))
	case wmMouseMove:
		if !st.hover {
			st.hover = true
			tme := trackMouseEvent{CbSize: uint32(unsafe.Sizeof(trackMouseEvent{})), DwFlags: tmeLeave, HwndTrack: hwnd}
			pTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tme)))
			pInvalidateRect.Call(hwnd, 0, 0)
		}
		return 0
	case wmMouseLeave:
		st.hover = false
		pInvalidateRect.Call(hwnd, 0, 0)
		return 0
	case wmLButtonDown:
		pSetFocus.Call(hwnd)
		if st.open {
			// 打开状态下点击控件本体：关闭并忽略随后的抬起事件，防止立即重开。
			a.closeSelectPopup(hwnd)
			st.ignoreUp = true
		}
		pInvalidateRect.Call(hwnd, 0, 0)
		return 0
	case wmLButtonUp:
		if st.ignoreUp {
			st.ignoreUp = false
			return 0
		}
		// 如果刚刚因外部点击关闭了本下拉（例如捕获窗口处理了该次点击），不立即重开。
		if time.Now().UnixMilli()-st.closedMs < 160 {
			return 0
		}
		if !st.open {
			a.openSelectPopup(hwnd)
		}
		return 0
	case wmKillFocus:
		if st.open {
			a.closeSelectPopup(hwnd)
		}
		pInvalidateRect.Call(hwnd, 0, 0)
		return 0
	case wmSize:
		// 未启用 CS_HREDRAW/CS_VREDRAW，宽度变化时需要整体重绘以刷新右侧箭头位置。
		pInvalidateRect.Call(hwnd, 0, 0)
		return 0
	case wmSetFocus, wmEnable:
		pInvalidateRect.Call(hwnd, 0, 0)
		return 0
	case wmKeyDown:
		if a.handleSelectKey(hwnd, st, wParam) {
			return 0
		}
	case wmMouseWheel:
		if st.open {
			a.scrollSelectPopup(hwnd, st, wheelDeltaToSteps(wParam))
			return 0
		}
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return r
}

func wheelDeltaToSteps(wParam uintptr) int {
	// GET_WHEEL_DELTA_WPARAM 取高 16 位有符号整数。
	d := int(int16(uint16((wParam >> 16) & 0xFFFF)))
	switch {
	case d > 0:
		return -1
	case d < 0:
		return 1
	default:
		return 0
	}
}

func (a *guiApp) handleSelectKey(hwnd uintptr, st *selectState, key uintptr) bool {
	if st.open {
		switch key {
		case vkDown:
			a.moveSelectActive(hwnd, st, 1)
			return true
		case vkUp:
			a.moveSelectActive(hwnd, st, -1)
			return true
		case vkHome:
			a.setSelectActiveVisible(hwnd, st, 0)
			return true
		case vkEnd:
			a.setSelectActiveVisible(hwnd, st, len(st.items)-1)
			return true
		case vkReturn, vkSpace:
			if st.active >= 0 && st.active < len(st.items) && st.active != st.cur {
				st.cur = st.active
				a.closeSelectPopup(hwnd)
				a.selectNotifyChange(hwnd)
			} else {
				a.closeSelectPopup(hwnd)
			}
			return true
		case vkEscape:
			a.closeSelectPopup(hwnd)
			return true
		}
		return false
	}
	switch key {
	case vkReturn, vkSpace:
		a.openSelectPopup(hwnd)
		return true
	case vkDown, vkUp:
		// 收起时上下键直接切换选择并触发 CBN_SELCHANGE，符合系统下拉框习惯。
		if len(st.items) == 0 {
			return true
		}
		idx := st.cur
		if key == vkDown {
			idx++
			if idx >= len(st.items) {
				idx = 0
			}
		} else {
			idx--
			if idx < 0 {
				idx = len(st.items) - 1
			}
		}
		if idx != st.cur {
			st.cur = idx
			pInvalidateRect.Call(hwnd, 0, 0)
			a.selectNotifyChange(hwnd)
		}
		return true
	}
	return false
}

func (a *guiApp) selectPopupMetrics(owner uintptr, st *selectState) (w, h, visibleRows, rowH, padY int) {
	var rc winRect
	pGetWindowRect.Call(owner, uintptr(unsafe.Pointer(&rc)))
	w = rectW(rc)
	rowH = a.sc(32)
	padY = a.sc(6)
	visibleRows = minInt(len(st.items), 8)
	if visibleRows < 1 {
		visibleRows = 1 // 空列表显示一行占位高度
	}
	h = visibleRows*rowH + 2*padY

	// 受工作区高度约束时减少同屏行数，优先保证完整落在屏幕内。
	sr := workAreaNearRect(rc)
	maxH := int(sr.Bottom-sr.Top) - a.sc(16)
	if h > maxH && maxH > 2*padY+rowH {
		visibleRows = maxInt(1, (maxH-2*padY)/rowH)
		h = visibleRows*rowH + 2*padY
	}
	return w, h, visibleRows, rowH, padY
}

func (a *guiApp) openSelectPopup(owner uintptr) {
	if owner == 0 {
		return
	}
	// 同时只存在一个下拉弹出层。
	if gOpenSelectHwnd != 0 && gOpenSelectHwnd != owner {
		a.closeSelectPopup(gOpenSelectHwnd)
	}
	st := a.selectStateOf(owner)
	if st.open {
		return
	}
	st.ignoreUp = false
	st.active = st.cur
	if st.active < 0 && len(st.items) > 0 {
		st.active = 0
	}
	w, h, _, _, _ := a.selectPopupMetrics(owner, st)
	var sr winRect
	pGetWindowRect.Call(owner, uintptr(unsafe.Pointer(&sr)))
	wa := workAreaNearRect(sr)

	x := int(sr.Left)
	y := int(sr.Bottom) + a.sc(4)
	if y+h > int(wa.Bottom) && int(sr.Top)-a.sc(4)-h >= int(wa.Top) {
		y = int(sr.Top) - a.sc(4) - h // 下方空间不足时向上弹出
	}
	if y+h > int(wa.Bottom) {
		y = int(wa.Bottom) - h
	}
	if y < int(wa.Top) {
		y = int(wa.Top)
	}
	if x+w > int(wa.Right) {
		x = int(wa.Right) - w
	}
	if x < int(wa.Left) {
		x = int(wa.Left)
	}

	cls, _ := syscall.UTF16FromString(selectPopupClassName)
	// hWndParent 传入主窗口作为 owner，使弹出窗口始终位于主窗口之上、随主窗口隐藏且不显示任务栏按钮。
	popup, _, _ := pCreateWindowExW.Call(
		uintptr(wsExNoActivate|wsExToolWindow),
		uintptr(unsafe.Pointer(&cls[0])), 0,
		uintptr(wsPopup),
		uintptr(int64(x)), uintptr(int64(y)), uintptr(w), uintptr(h),
		a.hwnd, 0, 0, 0,
	)
	runtime.KeepAlive(cls)
	if popup == 0 {
		return
	}
	st.popup = popup
	st.open = true
	gOpenSelectHwnd = owner
	selectPopupOwnerByHwd[popup] = owner

	// 初始滚动位置确保当前高亮项可见。
	_, _, visRows, _, _ := a.selectPopupMetrics(owner, st)
	st.scroll = 0
	if st.active >= visRows {
		st.scroll = st.active - visRows + 1
	}
	st.hoverItem = -1

	// 不激活弹出窗口，让键盘焦点保留在下拉控件上，方向键/Enter/Esc 直接可控。
	pShowWindow.Call(popup, swShowNA)
	pUpdateWindow.Call(popup)
	pSetCapture.Call(popup) // 捕获鼠标：点击外部时关闭并把点击交还原控件。
	pInvalidateRect.Call(owner, 0, 0)
}

func (a *guiApp) closeSelectPopup(owner uintptr) {
	if owner == 0 {
		return
	}
	st := a.selectStateOf(owner)
	if !st.open && st.popup == 0 {
		return
	}
	st.closedMs = time.Now().UnixMilli()
	popup := st.popup
	st.popup = 0
	st.open = false
	st.hoverItem = -1
	if gOpenSelectHwnd == owner {
		gOpenSelectHwnd = 0
	}
	if popup != 0 {
		delete(selectPopupOwnerByHwd, popup)
		gClosingSelectPopup = true
		if c, _, _ := pGetCapture.Call(); c == popup {
			pReleaseCapture.Call()
		}
		pDestroyWindow.Call(popup)
		gClosingSelectPopup = false
	}
	pInvalidateRect.Call(owner, 0, 0)
}

func (a *guiApp) closeAllSelectPopups() {
	if gOpenSelectHwnd != 0 {
		a.closeSelectPopup(gOpenSelectHwnd)
	}
	for owner := range a.selects {
		if st := a.selects[owner]; st != nil && st.open {
			a.closeSelectPopup(owner)
		}
	}
}

func (a *guiApp) commitSelectItem(owner uintptr, idx int) {
	st := a.selectStateOf(owner)
	if idx < 0 || idx >= len(st.items) {
		a.closeSelectPopup(owner)
		return
	}
	changed := idx != st.cur
	st.cur = idx
	a.closeSelectPopup(owner)
	if changed {
		a.selectNotifyChange(owner)
	}
}

func (a *guiApp) moveSelectActive(owner uintptr, st *selectState, delta int) {
	n := len(st.items)
	if n == 0 {
		return
	}
	idx := st.active + delta
	if idx < 0 {
		idx = n - 1
	} else if idx >= n {
		idx = 0
	}
	a.setSelectActiveVisible(owner, st, idx)
}

func (a *guiApp) setSelectActiveVisible(owner uintptr, st *selectState, idx int) {
	if len(st.items) == 0 {
		return
	}
	st.active = clampInt(idx, 0, len(st.items)-1)
	_, _, visRows, _, _ := a.selectPopupMetrics(owner, st)
	if st.active < st.scroll {
		st.scroll = st.active
	} else if st.active >= st.scroll+visRows {
		st.scroll = st.active - visRows + 1
	}
	maxScroll := maxInt(0, len(st.items)-visRows)
	st.scroll = clampInt(st.scroll, 0, maxScroll)
	if st.popup != 0 {
		pInvalidateRect.Call(st.popup, 0, 0)
	}
}

func (a *guiApp) scrollSelectPopup(owner uintptr, st *selectState, rowsDelta int) {
	if rowsDelta == 0 || len(st.items) == 0 {
		return
	}
	_, _, visRows, _, _ := a.selectPopupMetrics(owner, st)
	maxScroll := maxInt(0, len(st.items)-visRows)
	st.scroll = clampInt(st.scroll+rowsDelta, 0, maxScroll)
	if st.popup != 0 {
		pInvalidateRect.Call(st.popup, 0, 0)
	}
}

func (a *guiApp) paintSelectClosed(hwnd uintptr, st *selectState) {
	pb := beginBufferedPaint(hwnd)
	defer pb.end(hwnd)
	mem := pb.mem
	w, h := pb.w, pb.h
	r := rectWH(0, 0, w, h)
	// 双缓冲位图初始像素未定义，必须先填满父卡片背景，避免圆角外四角残留黑边。
	fillRectColor(mem, r, colorCardBg)
	focused := focusedWindow() == hwnd

	border := colorBorderStrong
	switch {
	case st.open || focused:
		border = colorAccent
	case st.hover:
		border = rgbColor(176, 202, 185)
	}
	fillRoundRect(mem, r, a.sc(7), colorCardBg, border)

	text := ""
	if st.cur >= 0 && st.cur < len(st.items) {
		text = st.items[st.cur]
	}
	drawText(mem, text, rectWH(a.sc(12), 0, maxInt(0, w-a.sc(12)-a.sc(34)), h), colorText, a.fontReg, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)

	iconPx := a.sc(16)
	iconColor := colorTextSecondary
	if st.open || st.hover {
		iconColor = colorAccentHover
	}
	a.drawSVGIcon(mem, "icon-chevron-down", w-a.sc(10)-iconPx, (h-iconPx)/2, iconPx, iconPx, iconColor)
}

func (a *guiApp) selectPopupItemAt(owner, popup uintptr, st *selectState, screenX, screenY int32) int {
	var pr winRect
	pGetWindowRect.Call(popup, uintptr(unsafe.Pointer(&pr)))
	_, _, visRows, rowH, padY := a.selectPopupMetrics(owner, st)
	localY := int(screenY - pr.Top)
	if localY < padY || screenX < pr.Left+int32(a.sc(4)) || screenX > pr.Right-int32(a.sc(4)) {
		return -1
	}
	row := (localY - padY) / rowH
	if row < 0 || row >= visRows {
		return -1
	}
	idx := st.scroll + row
	if idx < 0 || idx >= len(st.items) {
		return -1
	}
	return idx
}

func selectPopupWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case wmEraseBkgnd:
		return 1
	case wmPaint:
		if g != nil {
			owner := selectPopupOwnerByHwd[hwnd]
			if owner != 0 {
				g.paintSelectPopup(owner, hwnd)
			}
		}
		return 0
	case wmMouseMove:
		if g != nil {
			owner := selectPopupOwnerByHwd[hwnd]
			if owner != 0 {
				st := g.selectStateOf(owner)
				var pt winPoint
				pGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
				runtime.KeepAlive(&pt)
				idx := g.selectPopupItemAt(owner, hwnd, st, pt.X, pt.Y)
				if idx != st.hoverItem {
					st.hoverItem = idx
					pInvalidateRect.Call(hwnd, 0, 0)
				}
			}
		}
		return 0
	case wmMouseWheel:
		if g != nil {
			owner := selectPopupOwnerByHwd[hwnd]
			if owner != 0 {
				st := g.selectStateOf(owner)
				steps := wheelDeltaToSteps(wParam)
				g.scrollSelectPopup(owner, st, steps*3)
			}
		}
		return 0
	case wmLButtonDown:
		// 鼠标已被捕获：所有按下事件都会进入这里（含点击弹窗外的位置）。
		return 0
	case wmLButtonUp:
		if g != nil {
			owner := selectPopupOwnerByHwd[hwnd]
			if owner != 0 {
				st := g.selectStateOf(owner)
				var pt winPoint
				pGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
				runtime.KeepAlive(&pt)
				if idx := g.selectPopupItemAt(owner, hwnd, st, pt.X, pt.Y); idx >= 0 {
					g.commitSelectItem(owner, idx)
					return 0
				}
				// 点在弹窗外：关闭下拉并把这次点击交还给原目标窗口。
				var sr winRect
				pGetWindowRect.Call(owner, uintptr(unsafe.Pointer(&sr)))
				inOwner := pt.X >= sr.Left && pt.X < sr.Right && pt.Y >= sr.Top && pt.Y < sr.Bottom
				g.closeSelectPopup(owner)
				if !inOwner {
					point := pt
					hit, _, _ := pWindowFromPoint.Call(packPoint(point))
					if hit != 0 {
						clientPt := point
						pScreenToClient.Call(hit, uintptr(unsafe.Pointer(&clientPt)))
						lp := packPoint(clientPt)
						postMsg(hit, wmLButtonDown, 1, lp)
						postMsg(hit, wmLButtonUp, 0, lp)
					}
				}
			}
		}
		return 0
	case wmCaptureChanged:
		if g != nil && !gClosingSelectPopup {
			owner := selectPopupOwnerByHwd[hwnd]
			if owner != 0 {
				g.closeSelectPopup(owner)
			}
		}
		return 0
	case wmKeyDown:
		// 弹出窗口不持有键盘焦点；若系统把键发到这里则同样处理。
		if g != nil {
			owner := selectPopupOwnerByHwd[hwnd]
			if owner != 0 {
				st := g.selectStateOf(owner)
				g.handleSelectKey(owner, st, wParam)
				return 0
			}
		}
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return r
}

func packPoint(p winPoint) uintptr {
	switch runtime.GOARCH {
	case "386", "arm":
		return uintptr(uint32(uint16(p.X)) | (uint32(uint16(p.Y)) << 16))
	default:
		return (uintptr(uint32(p.X)) & 0xFFFFFFFF) | ((uintptr(uint32(p.Y)) & 0xFFFFFFFF) << 32)
	}
}

func (a *guiApp) paintSelectPopup(owner, popup uintptr) {
	st := a.selectStateOf(owner)
	pb := beginBufferedPaint(popup)
	defer pb.end(popup)
	mem := pb.mem
	w, h := pb.w, pb.h
	fillRectColor(mem, rectWH(0, 0, w, h), colorCardBg)

	_, _, visRows, rowH, padY := a.selectPopupMetrics(owner, st)
	if len(st.items) == 0 {
		drawText(mem, i18n.T("select.empty"), rectWH(a.sc(14), padY, w-a.sc(28), rowH), colorTextMuted, a.fontReg, dtLeft|dtVCenter|dtSingleLine)
		return
	}
	for row := 0; row < visRows; row++ {
		idx := st.scroll + row
		if idx >= len(st.items) {
			break
		}
		y := padY + row*rowH
		rc := rectWH(a.sc(5), y, w-a.sc(10), rowH)
		isCur := idx == st.cur
		isHot := idx == st.hoverItem || (st.hoverItem < 0 && idx == st.active)
		if isCur {
			fillRoundRect(mem, rc, a.sc(6), colorAccentSoft, noBorder)
		} else if isHot {
			fillRoundRect(mem, rc, a.sc(6), rgbColor(244, 248, 245), noBorder)
		}
		fg := colorText
		font := a.fontReg
		if isCur {
			fg = colorAccentHover
			font = a.fontBold
		}
		textW := w - a.sc(14+36)
		drawText(mem, st.items[idx], rectWH(a.sc(14), y, maxInt(0, textW), rowH), fg, font, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
		if isCur {
			iconPx := a.sc(16)
			a.drawSVGIcon(mem, "icon-check", w-a.sc(14)-iconPx, y+(rowH-iconPx)/2, iconPx, iconPx, colorAccent)
		}
	}

	// 超出同屏行数时绘制轻量滚动条指示，提示可用滚轮或键盘查看更多。
	if len(st.items) > visRows {
		trackTop, trackH := padY, visRows*rowH
		thumbH := maxInt(a.sc(20), trackH*visRows/len(st.items))
		maxScroll := maxInt(1, len(st.items)-visRows)
		thumbY := trackTop + (trackH-thumbH)*st.scroll/maxScroll
		fillRoundRect(mem, rectWH(w-a.sc(6), thumbY, a.sc(3), thumbH), a.sc(2), colorBorderStrong, noBorder)
	}
}
