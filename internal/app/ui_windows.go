//go:build windows

package app

import (
	"runtime"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"github.com/MasoFod/ntfy-tray/internal/i18n"
)

const (
	modernButtonClassName  = "NtfyTrayModernButton"
	pageContainerClassName = "NtfyTrayPageContainer"
)

func rgbColor(r, g, b uint32) uint32 {
	return r | (g << 8) | (b << 16)
}

// 界面色板：深绿品牌侧栏 + 浅灰内容底 + 白色卡片 + 翠绿强调色。
var (
	colorSidebarBg     = rgbColor(17, 30, 24)
	colorSidebarHover  = rgbColor(27, 49, 37)
	colorSidebarActive = rgbColor(33, 73, 50)
	colorSidebarText   = rgbColor(182, 202, 190)
	colorSidebarMuted  = rgbColor(116, 146, 128)
	colorSidebarCardBg = rgbColor(24, 45, 34)
	colorAccent        = rgbColor(22, 163, 74)
	colorAccentHover   = rgbColor(21, 128, 61)
	colorAccentPressed = rgbColor(22, 101, 52)
	colorAccentBright  = rgbColor(74, 222, 128)
	colorAccentSoft    = rgbColor(233, 247, 239)
	colorAccentSoftBg  = rgbColor(242, 250, 245)
	colorContentBg     = rgbColor(244, 246, 248)
	colorCardBg        = rgbColor(255, 255, 255)
	colorBorder        = rgbColor(228, 233, 238)
	colorBorderStrong  = rgbColor(209, 221, 214)
	colorLineSoft      = rgbColor(239, 243, 240)
	colorText          = rgbColor(24, 34, 29)
	colorTextSecondary = rgbColor(91, 107, 99)
	colorTextMuted     = rgbColor(139, 152, 144)
	colorBlue          = rgbColor(37, 99, 235)
	colorBlueSoft      = rgbColor(235, 243, 255)
	colorAmber         = rgbColor(217, 119, 6)
	colorAmberSoft     = rgbColor(254, 243, 199)
	colorPurple        = rgbColor(124, 58, 237)
	colorPurpleSoft    = rgbColor(243, 238, 255)
	colorDanger        = rgbColor(220, 38, 38)
	colorDangerHover   = rgbColor(185, 28, 28)
	colorDangerSoft    = rgbColor(254, 242, 242)
)

const (
	fontRoleReg = iota
	fontRoleBold
	fontRoleSmall
	fontRoleTitle
	fontRoleHero
	fontRoleBrand
)

const (
	btnPrimary = iota + 1
	btnSecondary
	btnDanger
	btnNav
	btnLink
	btnGhost
)

type modernButton struct {
	kind      int
	parentBg  uint32
	iconName  string // 对应 assets/icons/<iconName>.svg
	iconRight bool
	active    bool
	hover     bool
	pressed   bool
}

var pGetTextExtentPoint32W = gdi32.NewProc("GetTextExtentPoint32W")

type listColumnSpec struct {
	title string
	width int
}

type lvItemW struct {
	mask       uint32
	iItem      int32
	iSubItem   int32
	state      uint32
	stateMask  uint32
	pszText    *uint16
	cchTextMax int32
	iImage     int32
	lParam     uintptr
}

type lvColumnW struct {
	mask       uint32
	fmt        int32
	cx         int32
	pszText    *uint16
	cchTextMax int32
	iSubItem   int32
}

type nmHdr struct {
	hwndFrom uintptr
	idFrom   uintptr
	code     uint32
}

type nmListView struct {
	hdr       nmHdr
	iItem     int32
	iSubItem  int32
	uNewState uint32
	uOldState uint32
	uChanged  uint32
	ptX       int32
	ptY       int32
	lParam    uintptr
}

type paintBuffer struct {
	ps     paintStruct
	target uintptr
	mem    uintptr
	bmp    uintptr
	oldBmp uintptr
	w      int
	h      int
}

func beginBufferedPaint(hwnd uintptr) paintBuffer {
	var b paintBuffer
	hdc, _, _ := pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&b.ps)))
	b.target = hdc
	var rc winRect
	pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	b.w = int(rc.Right - rc.Left)
	b.h = int(rc.Bottom - rc.Top)
	if b.w < 1 {
		b.w = 1
	}
	if b.h < 1 {
		b.h = 1
	}
	b.mem, _, _ = pCreateCompatibleDC.Call(hdc)
	b.bmp, _, _ = pCreateCompatibleBitmap.Call(hdc, uintptr(b.w), uintptr(b.h))
	if b.bmp != 0 {
		b.oldBmp, _, _ = pSelectObject.Call(b.mem, b.bmp)
	}
	return b
}

func (b paintBuffer) end(hwnd uintptr) {
	if b.mem != 0 {
		pBitBlt.Call(b.target, 0, 0, uintptr(b.w), uintptr(b.h), b.mem, 0, 0, uintptr(srcCopy))
	}
	if b.bmp != 0 {
		if b.oldBmp != 0 {
			pSelectObject.Call(b.mem, b.oldBmp)
		}
		pDeleteObject.Call(b.bmp)
	}
	if b.mem != 0 {
		pDeleteDC.Call(b.mem)
	}
	pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&b.ps)))
}

func rectWH(x, y, w, h int) winRect {
	return winRect{Left: int32(x), Top: int32(y), Right: int32(x + w), Bottom: int32(y + h)}
}

func rectW(r winRect) int { return int(r.Right - r.Left) }
func rectH(r winRect) int { return int(r.Bottom - r.Top) }

func insetRect(r winRect, dx, dy int) winRect {
	r.Left += int32(dx)
	r.Right -= int32(dx)
	r.Top += int32(dy)
	r.Bottom -= int32(dy)
	return r
}

func (a *guiApp) sc(v int) int {
	return scaleDPI(v, a.dpi)
}

// 绘制期画刷与 1px 画笔缓存：仅在 UI 线程访问，避免每帧反复创建/销毁 GDI 句柄造成抖动。
var (
	gBrushCache   = make(map[uint32]uintptr)
	gPenCache     = make(map[uint32]uintptr)
	gDrawUTF16Buf []uint16
)

func cachedSolidBrush(color uint32) uintptr {
	if hbr := gBrushCache[color]; hbr != 0 {
		return hbr
	}
	hbr, _, _ := pCreateSolidBrush.Call(uintptr(color))
	if hbr != 0 {
		gBrushCache[color] = hbr
	}
	return hbr
}

func cachedSolidPen(color uint32) uintptr {
	if hpen := gPenCache[color]; hpen != 0 {
		return hpen
	}
	hpen, _, _ := pCreatePen.Call(psSolid, 1, uintptr(color))
	if hpen != 0 {
		gPenCache[color] = hpen
	}
	return hpen
}

func releaseGDIObjectCaches() {
	for _, h := range gBrushCache {
		if h != 0 {
			pDeleteObject.Call(h)
		}
	}
	gBrushCache = make(map[uint32]uintptr)
	for _, h := range gPenCache {
		if h != 0 {
			pDeleteObject.Call(h)
		}
	}
	gPenCache = make(map[uint32]uintptr)
}

func fillRectColor(hdc uintptr, r winRect, color uint32) {
	if r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	hbr := cachedSolidBrush(color)
	if hbr == 0 {
		return
	}
	pFillRect.Call(hdc, uintptr(unsafe.Pointer(&r)), hbr)
}

func drawHLine(hdc uintptr, x1, x2, y int, color uint32) {
	fillRectColor(hdc, rectWH(x1, y, x2-x1, 1), color)
}

func fillRoundRect(hdc uintptr, r winRect, radius int, fill, border uint32) {
	if r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	hbr := cachedSolidBrush(fill)
	if hbr == 0 {
		return
	}
	oldBrush, _, _ := pSelectObject.Call(hdc, hbr)
	var hpen uintptr
	if border == noBorder {
		hpen, _, _ = pGetStockObject.Call(nullPen)
	} else {
		hpen = cachedSolidPen(border)
	}
	var oldPen uintptr
	if hpen != 0 {
		oldPen, _, _ = pSelectObject.Call(hdc, hpen)
	}
	d := radius * 2
	pRoundRect.Call(hdc, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right), uintptr(r.Bottom), uintptr(d), uintptr(d))
	if oldPen != 0 {
		pSelectObject.Call(hdc, oldPen)
	}
	pSelectObject.Call(hdc, oldBrush)
}

func fillCircle(hdc uintptr, cx, cy, r int, color uint32) {
	if r < 1 {
		r = 1
	}
	hbr := cachedSolidBrush(color)
	if hbr == 0 {
		return
	}
	oldBrush, _, _ := pSelectObject.Call(hdc, hbr)
	hpen, _, _ := pGetStockObject.Call(nullPen)
	oldPen, _, _ := pSelectObject.Call(hdc, hpen)
	pEllipse.Call(hdc, uintptr(int64(cx-r)), uintptr(int64(cy-r)), uintptr(int64(cx+r)), uintptr(int64(cy+r)))
	pSelectObject.Call(hdc, oldPen)
	pSelectObject.Call(hdc, oldBrush)
}

func drawText(hdc uintptr, text string, r winRect, color uint32, font uintptr, flags uint32) {
	if text == "" || r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	// 复用 UTF-16 缓冲区，避免每个单元格每帧产生堆分配引发 GC 卡顿。
	buf := gDrawUTF16Buf[:0]
	if cap(gDrawUTF16Buf) < 512 {
		buf = make([]uint16, 0, 1024)
	}
	for _, r := range text {
		if r == 0 {
			continue
		}
		buf = utf16.AppendRune(buf, r)
	}
	gDrawUTF16Buf = buf
	if len(buf) == 0 {
		return
	}
	var oldFont uintptr
	if font != 0 {
		oldFont, _, _ = pSelectObject.Call(hdc, font)
	}
	pSetTextColor.Call(hdc, uintptr(color))
	pSetBkMode.Call(hdc, uintptr(transpBkMode))
	pDrawTextW.Call(
		hdc,
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
		uintptr(unsafe.Pointer(&r)),
		uintptr(flags|dtNoPrefix),
	)
	if font != 0 {
		pSelectObject.Call(hdc, oldFont)
	}
	runtime.KeepAlive(buf)
}

func (a *guiApp) fontForRole(role int) uintptr {
	switch role {
	case fontRoleBold:
		if a.fontBold != 0 {
			return a.fontBold
		}
	case fontRoleSmall:
		if a.fontSmall != 0 {
			return a.fontSmall
		}
	case fontRoleTitle:
		if a.fontTitle != 0 {
			return a.fontTitle
		}
	case fontRoleHero:
		if a.fontHero != 0 {
			return a.fontHero
		}
	case fontRoleBrand:
		if a.fontBrand != 0 {
			return a.fontBrand
		}
	}
	return a.fontReg
}

func registerUIClasses(hInst uintptr) bool {
	cur, _, _ := pLoadCursorW.Call(0, idcArrow)
	hand, _, _ := pLoadCursorW.Call(0, idcHand)
	if hand == 0 {
		hand = cur
	}
	register := func(className string, proc uintptr, cursor uintptr, style uint32) bool {
		cls, _ := syscall.UTF16FromString(className)
		wc := wndClassExW{
			CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			Style:         style, // 主界面不启用 CS_HREDRAW/CS_VREDRAW，避免拖动边框时整窗连同子控件全量重绘撕裂
			LpfnWndProc:   proc,
			HInstance:     hInst,
			HCursor:       cursor,
			LpszClassName: &cls[0],
		}
		r, _, callErr := pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		runtime.KeepAlive(cls)
		if r != 0 {
			return true
		}
		if errno, ok := callErr.(syscall.Errno); ok && errno == 1410 { // ERROR_CLASS_ALREADY_EXISTS
			return true
		}
		return false
	}
	okPage := register(pageContainerClassName, syscall.NewCallback(pageWndProc), cur, 0)
	okBtn := register(modernButtonClassName, syscall.NewCallback(modernButtonProc), hand, 0)
	okSel := register(selectClassName, syscall.NewCallback(selectWndProc), hand, 0)
	okPop := register(selectPopupClassName, syscall.NewCallback(selectPopupWndProc), cur, csDropShadow)
	okChk := register(checkClassName, syscall.NewCallback(checkWndProc), hand, 0)
	return okPage && okBtn && okSel && okPop && okChk
}

func configureWindowChrome(hwnd uintptr) {
	dark := int32(0)
	pDwmSetWindowAttribute.Call(hwnd, dwmwaUseImmersiveDarkMode, uintptr(unsafe.Pointer(&dark)), 4)
	corner := uint32(dwmwcpRound)
	pDwmSetWindowAttribute.Call(hwnd, dwmwaWindowCornerPreference, uintptr(unsafe.Pointer(&corner)), 4)
}

func pageWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case wmEraseBkgnd:
		return 1
	case wmPaint:
		if g != nil {
			g.paintPage(hwnd)
		}
		return 0
	case wmSize:
		// 页面卡片与说明文字直接绘制在页面容器画布上；未启用 CS_HREDRAW/CS_VREDRAW 时必须显式整页重绘。
		pInvalidateRect.Call(hwnd, 0, 0)
		if g != nil && !g.inLayout {
			g.layoutPageByHwnd(hwnd)
		}
		return 0
	case wmCommand:
		if g != nil {
			g.handleCommand(int(uint16(wParam&0xFFFF)), int(uint16(wParam>>16)))
		}
		return 0
	case wmNotify:
		if g != nil {
			return g.handleNotify(lParam)
		}
		return 0
	case wmCtlColorEdit, wmCtlColorListBox, wmCtlColorBtn, wmCtlColorStatic:
		if g != nil {
			return g.handleCtlColor(msg, wParam)
		}
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return r
}

func modernButtonProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	var b *modernButton
	if g != nil {
		b = g.buttons[hwnd]
	}
	if b == nil {
		b = &modernButton{kind: btnSecondary, parentBg: colorCardBg}
		if g != nil {
			g.buttons[hwnd] = b
		}
	}
	notifyClick := func() {
		if g == nil {
			return
		}
		idv, _, _ := pGetDlgCtrlID.Call(hwnd)
		id := int(idv)
		parent, _, _ := pGetParent.Call(hwnd)
		if parent != 0 {
			sendMsg(parent, wmCommand, uintptr(id), hwnd)
		}
	}

	switch msg {
	case wmEraseBkgnd:
		return 1
	case wmPaint:
		if g != nil {
			g.paintModernButton(hwnd, b)
		}
		return 0
	case wmSize:
		// 自绘按钮无 CS_HREDRAW/CS_VREDRAW，宽度变化后必须整体重绘圆角边框与文字。
		pInvalidateRect.Call(hwnd, 0, 0)
		return 0
	case wmMouseMove:
		if !b.hover {
			b.hover = true
			tme := trackMouseEvent{
				CbSize:    uint32(unsafe.Sizeof(trackMouseEvent{})),
				DwFlags:   tmeLeave,
				HwndTrack: hwnd,
			}
			pTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tme)))
			pInvalidateRect.Call(hwnd, 0, 0)
		}
		return 0
	case wmMouseLeave:
		b.hover = false
		pInvalidateRect.Call(hwnd, 0, 0)
		return 0
	case wmLButtonDown:
		pSetFocus.Call(hwnd)
		pSetCapture.Call(hwnd)
		b.pressed = true
		b.hover = true
		pInvalidateRect.Call(hwnd, 0, 0)
		return 0
	case wmLButtonUp:
		wasPressed := b.pressed
		b.pressed = false
		pReleaseCapture.Call()
		var rc winRect
		pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
		x := int(int16(uint16(lParam & 0xFFFF)))
		y := int(int16(uint16((lParam >> 16) & 0xFFFF)))
		if wasPressed && x >= 0 && y >= 0 && int32(x) < rc.Right && int32(y) < rc.Bottom {
			notifyClick()
		}
		pInvalidateRect.Call(hwnd, 0, 0)
		return 0
	case wmKeyDown:
		if wParam == vkSpace || wParam == vkReturn {
			b.pressed = true
			pInvalidateRect.Call(hwnd, 0, 0)
			return 0
		}
	case wmKeyUp:
		if wParam == vkSpace || wParam == vkReturn {
			wasPressed := b.pressed
			b.pressed = false
			if wasPressed {
				notifyClick()
			}
			pInvalidateRect.Call(hwnd, 0, 0)
			return 0
		}
	case wmKillFocus:
		b.pressed = false
		b.hover = false
		pInvalidateRect.Call(hwnd, 0, 0)
	case wmSetFocus, wmEnable:
		pInvalidateRect.Call(hwnd, 0, 0)
	case wmSetText:
		r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
		pInvalidateRect.Call(hwnd, 0, 1)
		return r
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return r
}

func (a *guiApp) paintModernButton(hwnd uintptr, b *modernButton) {
	pb := beginBufferedPaint(hwnd)
	defer pb.end(hwnd)
	mem := pb.mem

	fillRectColor(mem, rectWH(0, 0, pb.w, pb.h), b.parentBg)
	text := getWinText(hwnd)
	enabledR, _, _ := pIsWindowEnabled.Call(hwnd)
	enabled := enabledR != 0
	focused := focusedWindow() == hwnd
	radius := a.sc(7)
	r := rectWH(0, 0, pb.w, pb.h)
	font := a.fontForRole(a.fontRoles[hwnd])

	if b.kind == btnNav {
		pill := winRect{Left: int32(a.sc(6)), Top: int32(a.sc(2)), Right: int32(int64(pb.w) - int64(a.sc(6))), Bottom: int32(int64(pb.h) - int64(a.sc(2)))}
		bg, border := colorSidebarBg, colorSidebarBg
		fg := colorSidebarText
		font = a.fontReg
		switch {
		case b.active:
			bg, border, fg = colorSidebarActive, colorSidebarActive, colorCardBg
			font = a.fontBold
		case b.hover:
			bg, border, fg = colorSidebarHover, colorSidebarHover, colorCardBg
		}
		fillRoundRect(mem, pill, a.sc(8), bg, border)
		if b.active {
			cy := int(pill.Top+pill.Bottom) / 2
			fillRoundRect(mem, rectWH(int(pill.Left)+a.sc(2), cy-a.sc(9), a.sc(3), a.sc(18)), a.sc(2), colorAccentBright, noBorder)
		}
		if b.iconName != "" {
			iconPx := a.sc(20)
			iconY := (pb.h - iconPx) / 2
			a.drawSVGIcon(mem, b.iconName, a.sc(20), iconY, iconPx, iconPx, fg)
		}
		textRect := winRect{Left: int32(a.sc(48)), Top: pill.Top, Right: pill.Right - int32(a.sc(8)), Bottom: pill.Bottom}
		drawText(mem, text, textRect, fg, font, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
		return
	}

	bg, border, fg := colorCardBg, colorBorderStrong, colorText
	switch b.kind {
	case btnPrimary:
		bg, fg = colorAccent, colorCardBg
		if b.hover {
			bg = colorAccentHover
		}
		if b.pressed {
			bg = colorAccentPressed
		}
		if !enabled {
			bg, fg = colorBorder, colorTextMuted
		}
		border = bg
		if focused && enabled {
			border = colorAccentPressed
		}
	case btnSecondary:
		bg = colorCardBg
		border = colorBorderStrong
		if b.hover {
			bg = rgbColor(245, 249, 246)
			border = rgbColor(176, 202, 185)
		}
		if b.pressed {
			bg = rgbColor(234, 242, 237)
		}
		if focused && enabled {
			border = colorAccent
		}
		if !enabled {
			fg = colorTextMuted
		}
	case btnDanger:
		bg = colorDangerSoft
		border = rgbColor(254, 226, 226)
		fg = colorDanger
		if b.hover {
			bg = rgbColor(254, 226, 226)
			border = rgbColor(252, 165, 165)
		}
		if b.pressed {
			bg = rgbColor(254, 202, 202)
		}
		if focused && enabled {
			border = colorDangerHover
		}
	case btnLink:
		fg = colorAccent
		bg = b.parentBg
		border = bg
		if b.hover {
			bg = colorAccentSoftBg
		}
		if b.pressed {
			fg = colorAccentPressed
		}
	default: // btnGhost
		bg = b.parentBg
		if b.hover {
			bg = rgbColor(239, 245, 241)
		}
		if b.pressed {
			bg = rgbColor(228, 237, 232)
		}
		border = bg
		if focused {
			border = colorAccent
		}
		fg = colorTextSecondary
	}
	fillRoundRect(mem, r, radius, bg, border)

	if b.iconName != "" {
		if b.iconRight {
			iconPx := a.sc(15)
			iconX := pb.w - a.sc(10) - iconPx
			iconY := (pb.h - iconPx) / 2
			a.drawSVGIcon(mem, b.iconName, iconX, iconY, iconPx, iconPx, fg)
			tRect := winRect{Left: r.Left + int32(a.sc(6)), Top: r.Top, Right: int32(iconX) - int32(a.sc(2)), Bottom: r.Bottom}
			drawText(mem, text, tRect, fg, font, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
			return
		}
		// 左侧 SVG 图标与文字作为一个整体在按钮内居中。
		iconPx := a.sc(16)
		textW := measureTextPx(mem, text, font)
		gap := a.sc(6)
		groupW := iconPx + gap + textW
		startX := (pb.w - groupW) / 2
		if startX < a.sc(4) {
			startX = a.sc(4)
		}
		iconY := (pb.h - iconPx) / 2
		a.drawSVGIcon(mem, b.iconName, startX, iconY, iconPx, iconPx, fg)
		tRect := rectWH(startX+iconPx+gap, 0, maxInt(0, pb.w-(startX+iconPx+gap)), pb.h)
		drawText(mem, text, tRect, fg, font, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
		return
	}

	textRect := insetRect(r, a.sc(8), 0)
	drawText(mem, text, textRect, fg, font, dtCenter|dtVCenter|dtSingleLine|dtEndEllipsis)
}

func measureTextPx(hdc uintptr, text string, font uintptr) int {
	if text == "" || hdc == 0 {
		return 0
	}
	u, err := syscall.UTF16FromString(text)
	if err != nil || len(u) <= 1 {
		return 0
	}
	var oldFont uintptr
	if font != 0 {
		oldFont, _, _ = pSelectObject.Call(hdc, font)
	}
	var sz winPoint
	pGetTextExtentPoint32W.Call(hdc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&sz)))
	if font != 0 {
		pSelectObject.Call(hdc, oldFont)
	}
	runtime.KeepAlive(u)
	return int(sz.X)
}

func focusedWindow() uintptr {
	r, _, _ := pGetFocus.Call()
	return r
}

func getWinTextSafe(hwnd uintptr) (string, bool) {
	n := int(sendMsg(hwnd, wmGetTextLen, 0, 0))
	if n <= 0 {
		return "", true
	}
	buf := make([]uint16, n+2)
	sendMsg(hwnd, wmGetText, uintptr(len(buf)), uintptr(unsafe.Pointer(&buf[0])))
	runtime.KeepAlive(buf)
	return syscall.UTF16ToString(buf), true
}

func (a *guiApp) handleCtlColor(msg uint32, wParam uintptr) uintptr {
	hdc := wParam
	switch msg {
	case wmCtlColorEdit, wmCtlColorListBox:
		pSetTextColor.Call(hdc, uintptr(colorText))
		pSetBkColor.Call(hdc, uintptr(colorCardBg))
		pSetBkMode.Call(hdc, uintptr(opaqueBkMode))
		return a.brushWhite
	case wmCtlColorStatic:
		pSetTextColor.Call(hdc, uintptr(colorTextMuted))
		pSetBkColor.Call(hdc, uintptr(colorCardBg))
		pSetBkMode.Call(hdc, uintptr(opaqueBkMode))
		return a.brushWhite
	case wmCtlColorBtn:
		pSetTextColor.Call(hdc, uintptr(colorText))
		pSetBkColor.Call(hdc, uintptr(colorCardBg))
		pSetBkMode.Call(hdc, uintptr(opaqueBkMode))
		return a.brushWhite
	}
	return 0
}

const (
	lvCellRegular = iota
	lvCellStrong
	lvCellMuted
	lvCellStatus
	lvCellMode
)

func (a *guiApp) listCellRole(h uintptr, col int) int {
	switch h {
	case a.subList:
		switch col {
		case 0:
			return lvCellStrong
		case 1, 2:
			return lvCellMuted
		case 3:
			return lvCellMode
		case 4:
			return lvCellStatus
		}
	case a.ovSubList:
		switch col {
		case 0:
			return lvCellStrong
		case 1:
			return lvCellMuted
		case 2:
			return lvCellStatus
		}
	case a.histList:
		switch col {
		case 0, 1, 3:
			return lvCellMuted
		default:
			return lvCellRegular
		}
	case a.ovHistList:
		if col == 1 {
			return lvCellMuted
		}
		return lvCellStrong
	}
	return lvCellRegular
}

func (a *guiApp) isManagedList(h uintptr) bool {
	return h != 0 && (h == a.subList || h == a.ovSubList || h == a.histList || h == a.ovHistList)
}

func (a *guiApp) handleCustomDraw(lParam uintptr) (uintptr, bool) {
	nm := (*nmCustomDrawW)(unsafe.Pointer(lParam))
	if !a.isManagedList(nm.Hdr.hwndFrom) {
		return 0, false
	}
	h := nm.Hdr.hwndFrom
	switch nm.DwDrawStage {
	case cddsPrePaint:
		return cdrfNotifyItemDraw, true
	case cddsItemPrePaint:
		row := int(int32(uint32(nm.DwItemSpec)))
		// Win32 ListView 在 CDDS_ITEMPREPAINT 阶段传入的 nm.Rc 可能是 (0,0,0,0)，
		// 必须调用 LVM_GETITEMRECT 获取真实行矩形；否则会把圆点画到 y=0（表头上方）且文字画不出。
		var rc winRect
		if sendMsg(h, lvmGetItemRect, uintptr(row), uintptr(unsafe.Pointer(&rc))) == 0 || rectW(rc) <= 0 || rectH(rc) <= 0 {
			return cdrfDODefault, true
		}
		fillRectColor(nm.Hdc, rc, colorCardBg)
		// 直接查询 ListView 项状态，避免不同版本 uItemState 标志位差异。
		selected := sendMsg(h, lvmGetItemState, uintptr(row), lvisSelected)&lvisSelected != 0
		if selected {
			pill := insetRect(rc, a.sc(3), a.sc(2))
			fillRoundRect(nm.Hdc, pill, a.sc(7), colorAccentSoft, noBorder)
		} else {
			drawHLine(nm.Hdc, int(rc.Left)+a.sc(8), int(rc.Right)-a.sc(8), int(rc.Bottom)-1, colorLineSoft)
		}

		colWidths := a.listCurWidths[h]
		weights := a.listCols[h]
		xPos := rc.Left
		for col := range weights {
			// 直接读取 ListView 当前真实列宽，确保圆点与文字严格对齐“状态”等表头列。
			cw := int(int32(uint32(sendMsg(h, lvmGetColumnWidth, uintptr(col), 0))))
			if cw <= 0 && col < len(colWidths) {
				cw = colWidths[col]
			}
			if cw <= 0 {
				cw = rectW(rc) / maxInt(1, len(weights))
			}
			cell := winRect{Left: xPos, Top: rc.Top, Right: xPos + int32(cw), Bottom: rc.Bottom}
			xPos += int32(cw)
			textRect := insetRect(cell, a.sc(9), 0)
			textRect.Right -= int32(a.sc(4))
			role := a.listCellRole(h, col)
			text := a.cachedCellText(h, row, col)
			fg := colorText
			font := a.fontReg
			switch role {
			case lvCellStrong:
				font = a.fontBold
			case lvCellMuted:
				fg = colorTextSecondary
				font = a.fontSmall
			case lvCellStatus:
				fg = statusColor(text)
				dotR := a.sc(4)
				cy := int(cell.Top+cell.Bottom) / 2
				fillCircle(nm.Hdc, int(cell.Left)+a.sc(14), cy, dotR, fg)
				textRect.Left = cell.Left + int32(a.sc(26))
			case lvCellMode:
				if text == i18n.T("mode.mute") {
					fg = colorPurple
				} else {
					fg = colorTextSecondary
				}
			}
			drawText(nm.Hdc, text, textRect, fg, font, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
		}
		return cdrfSkipDefault, true
	case cddsItemPostPaint, cddsPostPaint:
		return cdrfDODefault, true
	}
	return cdrfDODefault, true
}

func statusColor(text string) uint32 {
	switch text {
	case i18n.T("status.connected"):
		return colorAccent
	case i18n.T("status.connecting"), i18n.T("status.reconnecting"):
		return colorAmber
	default:
		return colorTextMuted
	}
}

// lvSetColumnTitles 在运行时更新列表表头文字（用于切换语言后无需重建控件即可刷新）。
func (a *guiApp) lvSetColumnTitles(h uintptr, titles []string) {
	if h == 0 {
		return
	}
	for i, title := range titles {
		txt, _ := syscall.UTF16FromString(title)
		lc := lvColumnW{
			mask:       lvCFText,
			pszText:    &txt[0],
			cchTextMax: int32(len(txt)),
			iSubItem:   int32(i),
		}
		sendMsg(h, lvmSetColumnW, uintptr(i), uintptr(unsafe.Pointer(&lc)))
		runtime.KeepAlive(txt)
	}
	hdr := sendMsg(h, lvmGetHeader, 0, 0)
	if hdr != 0 {
		pInvalidateRect.Call(hdr, 0, 1)
	}
	pInvalidateRect.Call(h, 0, 1)
}

func (a *guiApp) lvSetupColumns(h uintptr, cols []listColumnSpec) {
	sendMsg(h, lvmSetUnicodeFormat, 1, 0)
	ex := uintptr(lvsExFullRowSelect | lvsExDoubleBuffer | lvsExLabelTip)
	sendMsg(h, lvmSetExtendedStyle, ex, ex)
	sendMsg(h, lvmSetBkColor, 0, uintptr(colorCardBg))
	sendMsg(h, lvmSetTextBkColor, 0, uintptr(colorCardBg))
	sendMsg(h, lvmSetTextColor, 0, uintptr(colorText))
	for i, col := range cols {
		txt, _ := syscall.UTF16FromString(col.title)
		lc := lvColumnW{
			mask:       lvCFText | lvCFWidth,
			cx:         int32(a.sc(col.width)),
			pszText:    &txt[0],
			cchTextMax: int32(len(txt)),
			iSubItem:   int32(i),
		}
		sendMsg(h, lvmInsertColumnW, uintptr(i), uintptr(unsafe.Pointer(&lc)))
		runtime.KeepAlive(txt)
	}
	a.listCols[h] = append([]int(nil), colsToWeights(cols)...)
	hdr := sendMsg(h, lvmGetHeader, 0, 0)
	if hdr != 0 && a.fontBold != 0 {
		sendMsg(hdr, wmSetFont, a.fontBold, 1)
	}
}

func colsToWeights(cols []listColumnSpec) []int {
	out := make([]int, len(cols))
	for i, c := range cols {
		if c.width <= 0 {
			c.width = 100
		}
		out[i] = c.width
	}
	return out
}

// distributeColumnWidths 在总宽内分配列宽：总和恒等于 total；总宽足够时每列不小于 mins[i]。
func distributeColumnWidths(total int, weights, mins []int) []int {
	n := len(weights)
	if n == 0 || total <= 0 {
		return nil
	}
	base := make([]int, n)
	ws := make([]int, n)
	sumBase, sumW := 0, 0
	for i := 0; i < n; i++ {
		if i < len(mins) && mins[i] > 0 {
			base[i] = mins[i]
		}
		sumBase += base[i]
		if i < len(weights) && weights[i] > 0 {
			ws[i] = weights[i]
		} else {
			ws[i] = 1
		}
		sumW += ws[i]
	}
	out := make([]int, n)
	if sumBase >= total {
		// 极端窄空间按基准宽度比例收缩，总和严格等于 total。
		for i := 0; i < n-1; i++ {
			if sumBase > 0 {
				out[i] = total * base[i] / sumBase
			} else {
				out[i] = total / n
			}
		}
		assigned := 0
		for i := 0; i < n-1; i++ {
			assigned += out[i]
		}
		out[n-1] = total - assigned
		return out
	}
	assignedExtra := 0
	for i := 0; i < n-1; i++ {
		extra := (total - sumBase) * ws[i] / sumW
		out[i] = base[i] + extra
		assignedExtra += extra
	}
	out[n-1] = base[n-1] + (total - sumBase - assignedExtra)
	return out
}

func (a *guiApp) fitListColumns(h uintptr) {
	weights := a.listCols[h]
	if h == 0 || len(weights) == 0 {
		return
	}
	var rc winRect
	pGetClientRect.Call(h, uintptr(unsafe.Pointer(&rc)))
	total := int(rc.Right-rc.Left) - a.sc(4)
	if total < 40 {
		return
	}
	mins := make([]int, len(weights))
	for i := range mins {
		mLogical := 52
		if h == a.histList && i == 0 {
			mLogical = 64 // 保证 HH:MM 时间列不被省略号截断
		}
		mins[i] = a.sc(mLogical)
	}
	cws := distributeColumnWidths(total, weights, mins)
	if a.listCurWidths == nil {
		a.listCurWidths = make(map[uintptr][]int)
	}
	a.listCurWidths[h] = cws
	changed := false
	for i, cw := range cws {
		cur := int(int32(uint32(sendMsg(h, lvmGetColumnWidth, uintptr(i), 0))))
		if cur != cw {
			changed = true
			break
		}
	}
	if !changed {
		return
	}
	// 批量改列宽并只触发一次重绘，避免拖动边框时逐列闪烁/撕裂。
	sendMsg(h, wmSetRedraw, 0, 0)
	for i, cw := range cws {
		cur := int(int32(uint32(sendMsg(h, lvmGetColumnWidth, uintptr(i), 0))))
		if cur != cw {
			sendMsg(h, lvmSetColumnWidth, uintptr(i), uintptr(cw))
		}
	}
	sendMsg(h, wmSetRedraw, 1, 0)
	pRedrawWindow.Call(h, 0, 0, uintptr(rdwInvalidate|rdwErase|rdwFrame|rdwAllChildren))
}

func (a *guiApp) lvDeleteAll(h uintptr) {
	if a.listRowsData != nil {
		delete(a.listRowsData, h)
	}
	sendMsg(h, lvmDeleteAllItems, 0, 0)
}

func (a *guiApp) lvAddRow(h uintptr, values []string) {
	if len(values) == 0 {
		return
	}
	if a.listRowsData == nil {
		a.listRowsData = make(map[uintptr][][]string)
	}
	row := len(a.listRowsData[h])
	a.listRowsData[h] = append(a.listRowsData[h], append([]string(nil), values...))

	u0, _ := syscall.UTF16FromString(values[0])
	it := lvItemW{mask: lvIFText, iItem: int32(row), iSubItem: 0, pszText: &u0[0], cchTextMax: int32(len(u0))}
	sendMsg(h, lvmInsertItemW, 0, uintptr(unsafe.Pointer(&it)))
	runtime.KeepAlive(u0)
	for col := 1; col < len(values); col++ {
		lvSetCell(h, row, col, values[col])
	}
}

func (a *guiApp) cachedCellText(h uintptr, row, col int) string {
	rows := a.listRowsData[h]
	if row >= 0 && row < len(rows) && col >= 0 && col < len(rows[row]) {
		return rows[row][col]
	}
	return ""
}

func lvSetCell(h uintptr, row, col int, text string) {
	txt, _ := syscall.UTF16FromString(text)
	lit := lvItemW{mask: lvIFText, iItem: int32(row), iSubItem: int32(col), pszText: &txt[0], cchTextMax: int32(len(txt))}
	sendMsg(h, lvmSetItemTextW, uintptr(row), uintptr(unsafe.Pointer(&lit)))
	runtime.KeepAlive(txt)
}

func lvSelectedIndex(h uintptr) int {
	r := sendMsg(h, lvmGetNextItem, ^uintptr(0), lvniSelected)
	idx := int(int32(uint32(r)))
	if idx < 0 {
		return -1
	}
	return idx
}

func selectListRow(h uintptr, idx, count int, ensureVisible bool) {
	if h == 0 || idx < 0 || idx >= count {
		return
	}
	itClear := lvItemW{stateMask: lvisSelected | lvisFocused, state: 0}
	sendMsg(h, lvmSetItemState, ^uintptr(0), uintptr(unsafe.Pointer(&itClear)))
	itSel := lvItemW{stateMask: lvisSelected | lvisFocused, state: lvisSelected | lvisFocused}
	sendMsg(h, lvmSetItemState, uintptr(idx), uintptr(unsafe.Pointer(&itSel)))
	if ensureVisible {
		sendMsg(h, lvmEnsureVisible, uintptr(idx), 0)
	}
	pInvalidateRect.Call(h, 0, 0)
}

func clearListSelection(h uintptr) {
	if h == 0 {
		return
	}
	itClear := lvItemW{stateMask: lvisSelected | lvisFocused, state: 0}
	sendMsg(h, lvmSetItemState, ^uintptr(0), uintptr(unsafe.Pointer(&itClear)))
}

func copyTextToClipboard(owner uintptr, text string) bool {
	if text == "" {
		return false
	}
	u16, err := syscall.UTF16FromString(text)
	if err != nil || len(u16) == 0 {
		return false
	}
	r, _, _ := pOpenClipboard.Call(owner)
	if r == 0 {
		return false
	}
	defer pCloseClipboard.Call()
	pEmptyClipboard.Call()
	size := uintptr(len(u16) * 2)
	hMem, _, _ := pGlobalAlloc.Call(gmemMoveable, size)
	if hMem == 0 {
		return false
	}
	ptr, _, _ := pGlobalLock.Call(hMem)
	if ptr == 0 {
		pGlobalFree.Call(hMem)
		return false
	}
	dst := unsafe.Slice((*uint16)(unsafe.Pointer(ptr)), len(u16))
	copy(dst, u16)
	pGlobalUnlock.Call(hMem)
	runtime.KeepAlive(u16)
	res, _, _ := pSetClipboardData.Call(cfUnicodeText, hMem)
	if res == 0 {
		pGlobalFree.Call(hMem)
		return false
	}
	return true
}
