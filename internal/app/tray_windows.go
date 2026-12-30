//go:build windows

package app

import (
	"runtime"
	"syscall"
	"unsafe"

	"github.com/MasoFod/ntfy-tray/internal/core"
	"github.com/MasoFod/ntfy-tray/internal/i18n"
)

const (
	nimAdd    = 0x00000000
	nimModify = 0x00000001
	nimDelete = 0x00000002

	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004
	nifInfo    = 0x00000010

	niifInfo    = 0x00000001
	niifWarning = 0x00000002
	niifError   = 0x00000003

	ninBalloonUserClick = wmUser + 5

	trayIconID     = 1
	wmTrayCallback = wmUser + 20

	menuOpen      = 1001
	menuReconnect = 1002
	menuTest      = 1003
	menuSettings  = 1004
	menuExit      = 1005

	spiGetWorkArea = 0x0030
	smCxScreen     = 0
	smCyScreen     = 1

	mfOwnerDraw   = 0x0100
	mimBackground = 0x00000002

	wmMeasureItem = 0x002C
	wmDrawItem    = 0x002B
	odtMenu       = 1
	odsSelected   = 0x0001

	trayMenuSepData = 0x7FFFFFFF
)

var (
	pSystemParametersInfoW = user32.NewProc("SystemParametersInfoW")
	pSetMenuInfo           = user32.NewProc("SetMenuInfo")
)

type menuInfoW struct {
	cbSize        uint32
	fMask         uint32
	dwStyle       uint32
	cyMax         uint32
	hbrBack       uintptr
	dwContextHelp uint32
	menuData      uintptr
}

type drawItemStructW struct {
	CtlType    uint32
	CtlID      uint32
	ItemID     uint32
	ItemAction uint32
	ItemState  uint32
	HwndItem   uintptr
	Hdc        uintptr
	RcItem     winRect
	ItemData   uintptr
}

type measureItemStructW struct {
	CtlType    uint32
	CtlID      uint32
	ItemID     uint32
	ItemWidth  uint32
	ItemHeight uint32
	ItemData   uintptr
}

type notifyIconData struct {
	cbSize           uint32
	hWnd             uintptr
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            uintptr
	szTip            [128]uint16
	dwState          uint32
	dwStateMask      uint32
	szInfo           [256]uint16
	uTimeout         uint32
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
	guidItem         core.GUID
	hBalloonIcon     uintptr
}

type notifyIconIdentifier struct {
	cbSize   uint32
	hWnd     uintptr
	uID      uint32
	guidItem core.GUID
}

type monitorInfo struct {
	cbSize    uint32
	rcMonitor winRect
	rcWork    winRect
	dwFlags   uint32
}

var trayHwndGlobal uintptr

func fillUTF16Array(dst []uint16, s string) {
	if len(dst) == 0 {
		return
	}
	s = core.TruncateRunes(s, len(dst)-1)
	u16, err := syscall.UTF16FromString(s)
	if err != nil || len(u16) == 0 {
		u16 = []uint16{0}
	}
	c := copy(dst, u16)
	if c >= len(dst) {
		dst[len(dst)-1] = 0
	}
}

func addTrayIcon(hwnd, hIcon uintptr, tip string) bool {
	trayHwndGlobal = hwnd
	nid := notifyIconData{
		cbSize:           uint32(unsafe.Sizeof(notifyIconData{})),
		hWnd:             hwnd,
		uID:              trayIconID,
		uFlags:           nifMessage | nifIcon | nifTip,
		uCallbackMessage: wmTrayCallback,
		hIcon:            hIcon,
	}
	fillUTF16Array(nid.szTip[:], tip)
	r, _, _ := pShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
	runtime.KeepAlive(&nid)
	return r != 0
}

func updateTrayIcon(hwnd, hIcon uintptr) {
	if hwnd == 0 || hIcon == 0 {
		return
	}
	nid := notifyIconData{
		cbSize: uint32(unsafe.Sizeof(notifyIconData{})),
		hWnd:   hwnd,
		uID:    trayIconID,
		uFlags: nifIcon,
		hIcon:  hIcon,
	}
	pShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
	runtime.KeepAlive(&nid)
}

func modifyTrayTip(hwnd uintptr, tip string) {
	nid := notifyIconData{
		cbSize:           uint32(unsafe.Sizeof(notifyIconData{})),
		hWnd:             hwnd,
		uID:              trayIconID,
		uFlags:           nifTip | nifMessage,
		uCallbackMessage: wmTrayCallback,
	}
	fillUTF16Array(nid.szTip[:], tip)
	pShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
	runtime.KeepAlive(&nid)
}

func removeTrayIcon(hwnd uintptr) {
	nid := notifyIconData{
		cbSize: uint32(unsafe.Sizeof(notifyIconData{})),
		hWnd:   hwnd,
		uID:    trayIconID,
	}
	pShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
	runtime.KeepAlive(&nid)
}

func showTrayBalloon(title, body string, priority int) {
	if trayHwndGlobal == 0 {
		return
	}
	infoFlags := uint32(niifInfo)
	switch {
	case priority >= 5:
		infoFlags = niifError
	case priority == 4:
		infoFlags = niifWarning
	}
	if body == "" {
		body = title
	}
	nid := notifyIconData{
		cbSize:      uint32(unsafe.Sizeof(notifyIconData{})),
		hWnd:        trayHwndGlobal,
		uID:         trayIconID,
		uFlags:      nifInfo,
		uTimeout:    8000,
		dwInfoFlags: infoFlags,
	}
	fillUTF16Array(nid.szInfoTitle[:], title)
	fillUTF16Array(nid.szInfo[:], body)
	pShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
	runtime.KeepAlive(&nid)
}

// showTrayMenu 统一为应用内下拉风格：白底、微软雅黑 UI、SVG 图标与软绿选中胶囊。
func showTrayMenu(hwnd uintptr, visible bool) int {
	m, _, _ := pCreatePopupMenu.Call()
	if m == 0 {
		return 0
	}
	mi := menuInfoW{cbSize: uint32(unsafe.Sizeof(menuInfoW{})), fMask: mimBackground, hbrBack: cachedSolidBrush(colorCardBg)}
	pSetMenuInfo.Call(m, uintptr(unsafe.Pointer(&mi)))
	runtime.KeepAlive(&mi)

	pAppendMenuW.Call(m, mfString|mfOwnerDraw, menuOpen, menuOpen)
	pAppendMenuW.Call(m, mfSeparator|mfOwnerDraw, 0, trayMenuSepData)
	pAppendMenuW.Call(m, mfString|mfOwnerDraw, menuReconnect, menuReconnect)
	pAppendMenuW.Call(m, mfString|mfOwnerDraw, menuTest, menuTest)
	pAppendMenuW.Call(m, mfString|mfOwnerDraw, menuSettings, menuSettings)
	pAppendMenuW.Call(m, mfSeparator|mfOwnerDraw, 0, trayMenuSepData)
	pAppendMenuW.Call(m, mfString|mfOwnerDraw, menuExit, menuExit)

	pSetForegroundWindow.Call(hwnd)
	var pt winPoint
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	cmd, _, _ := pTrackPopupMenu.Call(
		m,
		uintptr(tpmRightButton|tpmReturnCmd),
		uintptr(int64(pt.X)),
		uintptr(int64(pt.Y)),
		0,
		hwnd,
		0,
	)
	postMsg(hwnd, wmNull, 0, 0)
	pDestroyMenu.Call(m)
	_ = visible
	return int(cmd)
}

func (a *guiApp) handleMeasureItem(lParam uintptr) uintptr {
	if lParam == 0 {
		return 0
	}
	mi := (*measureItemStructW)(unsafe.Pointer(lParam))
	if mi.CtlType != odtMenu {
		return 0
	}
	if mi.ItemData == trayMenuSepData {
		mi.ItemHeight = uint32(a.sc(10))
	} else {
		mi.ItemHeight = uint32(a.sc(34))
	}
	itemW := 224
	if i18n.Current() == i18n.LangEN {
		itemW = 260
	}
	mi.ItemWidth = uint32(a.sc(itemW))
	return 1
}

func (a *guiApp) handleDrawItem(lParam uintptr) uintptr {
	if lParam == 0 {
		return 0
	}
	dis := (*drawItemStructW)(unsafe.Pointer(lParam))
	if dis.CtlType != odtMenu || dis.Hdc == 0 {
		return 0
	}
	rc := dis.RcItem
	fillRectColor(dis.Hdc, rc, colorCardBg)
	if dis.ItemData == trayMenuSepData {
		cy := int(rc.Top+rc.Bottom) / 2
		drawHLine(dis.Hdc, int(rc.Left)+a.sc(12), int(rc.Right)-a.sc(12), cy, colorLineSoft)
		return 1
	}

	id := int(dis.ItemID)
	label, icon := "", ""
	switch id {
	case menuOpen:
		label = i18n.T("tray.show_window")
		if isWindowVisible(a.hwnd) {
			label = i18n.T("tray.hide_window")
		}
		icon = "nav-overview"
	case menuReconnect:
		label, icon = i18n.T("tray.reconnect"), "icon-refresh"
	case menuTest:
		label, icon = i18n.T("tray.test"), "icon-bell"
	case menuSettings:
		label, icon = i18n.T("nav.settings"), "nav-settings"
	case menuExit:
		label, icon = i18n.T("tray.exit"), "icon-power"
	}

	selected := dis.ItemState&odsSelected != 0
	isExit := id == menuExit
	fg, iconColor := colorText, colorTextSecondary
	if isExit {
		fg = colorDanger
		iconColor = colorDanger
		if selected {
			fillRoundRect(dis.Hdc, insetRect(rc, a.sc(6), a.sc(1)), a.sc(7), colorDangerSoft, noBorder)
		}
	} else {
		if selected {
			fillRoundRect(dis.Hdc, insetRect(rc, a.sc(6), a.sc(1)), a.sc(7), colorAccentSoft, noBorder)
			iconColor = colorAccentHover
			fg = colorAccentHover
		}
	}

	iconPx := a.sc(17)
	a.drawSVGIcon(dis.Hdc, icon, int(rc.Left)+a.sc(12), int(rc.Top+rc.Bottom)/2-iconPx/2, iconPx, iconPx, iconColor)
	font := a.fontReg
	if selected {
		font = a.fontBold
	}
	drawText(dis.Hdc, label, rectWH(int(rc.Left)+a.sc(38), int(rc.Top), rectW(rc)-a.sc(48), rectH(rc)), fg, font, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
	return 1
}

// monitorFromCoords 兼容 32/64 位调用约定：MonitorFromPoint 的 POINT 参数在 x64 按单个 64 位值传递，在 x86 占两个栈槽。
func monitorFromCoords(x, y int32) uintptr {
	switch runtime.GOARCH {
	case "386", "arm":
		r, _, _ := pMonitorFromPoint.Call(uintptr(uint32(x)), uintptr(uint32(y)), uintptr(monitorDefaultToNearest))
		return r
	default:
		packed := uint64(uint32(x)) | (uint64(uint32(y)) << 32)
		r, _, _ := pMonitorFromPoint.Call(uintptr(packed), uintptr(monitorDefaultToNearest))
		return r
	}
}

func primaryWorkArea() winRect {
	var r winRect
	res, _, _ := pSystemParametersInfoW.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&r)), 0)
	if res != 0 && r.Right > r.Left && r.Bottom > r.Top {
		return r
	}
	cx, _, _ := pGetSystemMetrics.Call(smCxScreen)
	cy, _, _ := pGetSystemMetrics.Call(smCyScreen)
	return winRect{Left: 0, Top: 0, Right: int32(cx), Bottom: int32(cy)}
}
