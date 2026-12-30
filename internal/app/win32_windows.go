//go:build windows

package app

import (
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	comctl32 = syscall.NewLazyDLL("comctl32.dll")
	combase  = syscall.NewLazyDLL("combase.dll")
	dwmapi   = syscall.NewLazyDLL("dwmapi.dll")
	shcore   = syscall.NewLazyDLL("shcore.dll")

	pGetModuleHandleW = kernel32.NewProc("GetModuleHandleW")
	pCloseHandle      = kernel32.NewProc("CloseHandle")
	pCreateMutexW     = kernel32.NewProc("CreateMutexW")

	pRegisterClassExW              = user32.NewProc("RegisterClassExW")
	pCreateWindowExW               = user32.NewProc("CreateWindowExW")
	pDestroyWindow                 = user32.NewProc("DestroyWindow")
	pDefWindowProcW                = user32.NewProc("DefWindowProcW")
	pShowWindow                    = user32.NewProc("ShowWindow")
	pUpdateWindow                  = user32.NewProc("UpdateWindow")
	pSetWindowPos                  = user32.NewProc("SetWindowPos")
	pAdjustWindowRectEx            = user32.NewProc("AdjustWindowRectEx")
	pAdjustWindowRectExForDPI      = user32.NewProc("AdjustWindowRectExForDpi")
	pBeginDeferWindowPos           = user32.NewProc("BeginDeferWindowPos")
	pDeferWindowPos                = user32.NewProc("DeferWindowPos")
	pEndDeferWindowPos             = user32.NewProc("EndDeferWindowPos")
	pMonitorFromWindow             = user32.NewProc("MonitorFromWindow")
	pMonitorFromRect               = user32.NewProc("MonitorFromRect")
	pGetDpiForMonitor              = shcore.NewProc("GetDpiForMonitor")
	pGetWindowRect                 = user32.NewProc("GetWindowRect")
	pGetClientRect                 = user32.NewProc("GetClientRect")
	pSetWindowTextW                = user32.NewProc("SetWindowTextW")
	pGetWindowTextW                = user32.NewProc("GetWindowTextW")
	pGetWindowTextLengthW          = user32.NewProc("GetWindowTextLengthW")
	pGetMessageW                   = user32.NewProc("GetMessageW")
	pTranslateMessage              = user32.NewProc("TranslateMessage")
	pDispatchMessageW              = user32.NewProc("DispatchMessageW")
	pPostQuitMessage               = user32.NewProc("PostQuitMessage")
	pPostMessageW                  = user32.NewProc("PostMessageW")
	pSendMessageW                  = user32.NewProc("SendMessageW")
	pSetFocus                      = user32.NewProc("SetFocus")
	pSetForegroundWindow           = user32.NewProc("SetForegroundWindow")
	pBringWindowToTop              = user32.NewProc("BringWindowToTop")
	pIsWindowVisible               = user32.NewProc("IsWindowVisible")
	pFindWindowW                   = user32.NewProc("FindWindowW")
	pCreatePopupMenu               = user32.NewProc("CreatePopupMenu")
	pAppendMenuW                   = user32.NewProc("AppendMenuW")
	pTrackPopupMenu                = user32.NewProc("TrackPopupMenu")
	pDestroyMenu                   = user32.NewProc("DestroyMenu")
	pLoadCursorW                   = user32.NewProc("LoadCursorW")
	pCreateIconIndirect            = user32.NewProc("CreateIconIndirect")
	pDestroyIcon                   = user32.NewProc("DestroyIcon")
	pMessageBoxW                   = user32.NewProc("MessageBoxW")
	pGetSystemMetrics              = user32.NewProc("GetSystemMetrics")
	pGetCursorPos                  = user32.NewProc("GetCursorPos")
	pMonitorFromPoint              = user32.NewProc("MonitorFromPoint")
	pGetMonitorInfoW               = user32.NewProc("GetMonitorInfoW")
	pSetProcessDpiAwarenessContext = user32.NewProc("SetProcessDpiAwarenessContext")
	pGetDpiForWindow               = user32.NewProc("GetDpiForWindow")
	pSetProcessDPIAware            = user32.NewProc("SetProcessDPIAware")
	pGetDC                         = user32.NewProc("GetDC")
	pReleaseDC                     = user32.NewProc("ReleaseDC")
	pInvalidateRect                = user32.NewProc("InvalidateRect")
	pRedrawWindow                  = user32.NewProc("RedrawWindow")
	pBeginPaint                    = user32.NewProc("BeginPaint")
	pEndPaint                      = user32.NewProc("EndPaint")
	pFillRect                      = user32.NewProc("FillRect")
	pDrawTextW                     = user32.NewProc("DrawTextW")
	pGetParent                     = user32.NewProc("GetParent")
	pGetDlgCtrlID                  = user32.NewProc("GetDlgCtrlID")
	pIsWindowEnabled               = user32.NewProc("IsWindowEnabled")
	pGetFocus                      = user32.NewProc("GetFocus")
	pGetKeyState                   = user32.NewProc("GetKeyState")
	pGetNextDlgTabItem             = user32.NewProc("GetNextDlgTabItem")
	pReleaseCapture                = user32.NewProc("ReleaseCapture")
	pSetCapture                    = user32.NewProc("SetCapture")
	pTrackMouseEvent               = user32.NewProc("TrackMouseEvent")
	pOpenClipboard                 = user32.NewProc("OpenClipboard")
	pCloseClipboard                = user32.NewProc("CloseClipboard")
	pEmptyClipboard                = user32.NewProc("EmptyClipboard")
	pSetClipboardData              = user32.NewProc("SetClipboardData")

	pDwmSetWindowAttribute = dwmapi.NewProc("DwmSetWindowAttribute")

	pShellNotifyIconW           = shell32.NewProc("Shell_NotifyIconW")
	pShellExecuteW              = shell32.NewProc("ShellExecuteW")
	pSetCurrentProcessAppUserID = shell32.NewProc("SetCurrentProcessExplicitAppUserModelID")

	pInitCommonControlsEx = comctl32.NewProc("InitCommonControlsEx")
	pImageListCreate      = comctl32.NewProc("ImageList_Create")
	pImageListDestroy     = comctl32.NewProc("ImageList_Destroy")

	pCreateFontW            = gdi32.NewProc("CreateFontW")
	pDeleteObject           = gdi32.NewProc("DeleteObject")
	pSetBkMode              = gdi32.NewProc("SetBkMode")
	pCreateDIBSection       = gdi32.NewProc("CreateDIBSection")
	pCreateBitmap           = gdi32.NewProc("CreateBitmap")
	pGetDeviceCaps          = gdi32.NewProc("GetDeviceCaps")
	pCreateSolidBrush       = gdi32.NewProc("CreateSolidBrush")
	pCreatePen              = gdi32.NewProc("CreatePen")
	pSelectObject           = gdi32.NewProc("SelectObject")
	pCreateCompatibleDC     = gdi32.NewProc("CreateCompatibleDC")
	pCreateCompatibleBitmap = gdi32.NewProc("CreateCompatibleBitmap")
	pDeleteDC               = gdi32.NewProc("DeleteDC")
	pBitBlt                 = gdi32.NewProc("BitBlt")
	pRoundRect              = gdi32.NewProc("RoundRect")
	pEllipse                = gdi32.NewProc("Ellipse")
	pMoveToEx               = gdi32.NewProc("MoveToEx")
	pLineTo                 = gdi32.NewProc("LineTo")
	pSetTextColor           = gdi32.NewProc("SetTextColor")
	pSetBkColor             = gdi32.NewProc("SetBkColor")
	pGetStockObject         = gdi32.NewProc("GetStockObject")

	pGlobalAlloc  = kernel32.NewProc("GlobalAlloc")
	pGlobalLock   = kernel32.NewProc("GlobalLock")
	pGlobalUnlock = kernel32.NewProc("GlobalUnlock")
	pGlobalFree   = kernel32.NewProc("GlobalFree")
)

// Win32 消息与常量（全部以 Go 表达式组合，避免手写十六进制相加出错）。
const (
	wmNull            = 0x0000
	wmCreate          = 0x0001
	wmDestroy         = 0x0002
	wmSize            = 0x0005
	wmSetFocus        = 0x0007
	wmKillFocus       = 0x0008
	wmEnable          = 0x000A
	wmSetRedraw       = 0x000B
	wmSetFont         = 0x0030
	wmSetText         = 0x000C
	wmGetText         = 0x000D
	wmGetTextLen      = 0x000E
	wmPaint           = 0x000F
	wmClose           = 0x0010
	wmEraseBkgnd      = 0x0014
	wmGetMinMaxInfo   = 0x0024
	wmSetIcon         = 0x0080
	wmNotify          = 0x004E
	wmContextMenu     = 0x007B
	wmDisplayChange   = 0x007E
	wmCommand         = 0x0111
	wmKeyDown         = 0x0100
	wmKeyUp           = 0x0101
	wmCtlColorEdit    = 0x0133
	wmCtlColorListBox = 0x0134
	wmCtlColorBtn     = 0x0135
	wmCtlColorStatic  = 0x0138
	wmUser            = 0x0400
	wmApp             = 0x8000
	wmDpiChanged      = 0x02E0
	wmMouseMove       = 0x0200
	wmLButtonDown     = 0x0201
	wmLButtonUp       = 0x0202
	wmLButtonDbl      = 0x0203
	wmRButtonUp       = 0x0205
	wmMouseLeave      = 0x02A3

	wmAppShowMain    = wmApp + 1
	wmAppSubStatus   = wmApp + 2
	wmAppHistChanged = wmApp + 3
	wmAppToastNote   = wmApp + 4
	wmAppUpdateEvent = wmApp + 5

	csVRedraw = 0x0001
	csHRedraw = 0x0002
	csDblClks = 0x0008

	wsOverlapped   = 0x00000000
	wsCaption      = 0x00C00000
	wsMaximizeBox  = 0x00010000
	wsSysMenu      = 0x00080000
	wsMinimizeBox  = 0x00020000
	wsThickFrame   = 0x00040000
	wsVScroll      = 0x00200000
	wsClipSiblings = 0x04000000
	wsClipChildren = 0x02000000
	wsChild        = 0x40000000
	wsVisible      = 0x10000000
	wsTabStop      = 0x00010000
	wsGroup        = 0x00020000

	wsExClientEdge = 0x00000200

	ssLeft        = 0x0000
	ssCenter      = 0x0001
	ssRight       = 0x0002
	ssCenterImage = 0x0200

	bsPushButton   = 0x0000
	bsAutoCheckbox = 0x0003

	esMultiline   = 0x0004
	esAutoVScroll = 0x0040
	esPassword    = 0x0020
	esAutoHScroll = 0x0080
	esReadOnly    = 0x0800

	bmGetCheck   = 0x00F0
	bmSetCheck   = 0x00F1
	bstUnchecked = 0
	bstChecked   = 1

	emSetPasswordChar = 0x00CC
	emSetSel          = 0x00B1
	emScrollCaret     = 0x00B7
	emSetCueBanner    = 0x1501

	cbAddString    = 0x0143
	cbResetContent = 0x014B
	cbGetCurSel    = 0x0147
	cbSetCurSel    = 0x014E
	cbnSelChange   = 1
	enChange       = 0x0300
	bnClicked      = 0

	vkTab    = 0x09
	vkReturn = 0x0D
	vkShift  = 0x10
	vkEscape = 0x1B
	vkSpace  = 0x20

	tmeLeave = 0x00000002

	swHide       = 0
	swShowNormal = 1
	swShow       = 5
	swShowNA     = 8

	swpNoSize     = 0x0001
	swpNoMove     = 0x0002
	swpNoZOrder   = 0x0004
	swpNoRedraw   = 0x0008
	swpNoActivate = 0x0010
	swpNoCopyBits = 0x0100

	rdwInvalidate  = 0x0001
	rdwErase       = 0x0002
	rdwFrame       = 0x0004
	rdwAllChildren = 0x0080

	sizeMinimized = 1

	cwUseDefault = 0x80000000

	colorBtnFace = 15

	mbOK              = 0x00000000
	mbYesNo           = 0x00000004
	mbIconError       = 0x00000010
	mbIconQuestion    = 0x00000020
	mbIconWarning     = 0x00000030
	mbIconInformation = 0x00000040
	idYes             = 6

	mfString    = 0x0000
	mfSeparator = 0x0800

	tpmRightButton = 0x0002
	tpmReturnCmd   = 0x0100

	idiApplication = 32512
	idcArrow       = 32512
	idcHand        = 32649

	fwNormal         = 400
	fwSemiBold       = 600
	fwBold           = 700
	defaultCharset   = 1
	transpBkMode     = 1
	opaqueBkMode     = 2
	clearTypeQuality = 5

	psSolid   = 0
	nullPen   = 8
	nullBrush = 5
	noBorder  = uint32(0xFFFFFFFF)
	srcCopy   = 0x00CC0020

	dtTop         = 0x0000
	dtLeft        = 0x0000
	dtCenter      = 0x0001
	dtRight       = 0x0002
	dtVCenter     = 0x0004
	dtWordBreak   = 0x0010
	dtSingleLine  = 0x0020
	dtCalcRect    = 0x0400
	dtNoPrefix    = 0x0800
	dtEndEllipsis = 0x8000

	gmemMoveable  = 0x0002
	cfUnicodeText = 13

	dwmwaUseImmersiveDarkMode   = 20
	dwmwaWindowCornerPreference = 33
	dwmwcpRound                 = 2

	iccListViewClasses = 0x00000001
	iccStandardClasses = 0x00004000

	lvsReport        = 0x0001
	lvsSingleSel     = 0x0004
	lvsShowSelAlways = 0x0008
	lvsNoSortHeader  = 0x8000

	lvsExGridLines     = 0x00000001
	lvsExFullRowSelect = 0x00000020
	lvsExDoubleBuffer  = 0x00010000
	lvsExLabelTip      = 0x00020000
	lvsilSmall         = 1
	ilcColor32         = 0x20

	lvmFirst            = 0x1000
	lvmSetBkColor       = lvmFirst + 1
	lvmSetImageList     = lvmFirst + 3
	lvmGetItemCount     = lvmFirst + 4
	lvmSetUnicodeFormat = lvmFirst + 5
	lvmDeleteAllItems   = lvmFirst + 9
	lvmGetNextItem      = lvmFirst + 12
	lvmGetItemRect      = lvmFirst + 14
	lvmEnsureVisible    = lvmFirst + 19
	lvmScroll           = lvmFirst + 20
	lvmGetTopIndex      = lvmFirst + 39
	lvmSetColumnWidth   = lvmFirst + 30
	lvmGetHeader        = lvmFirst + 31
	lvmSetTextColor     = lvmFirst + 36
	lvmSetTextBkColor   = lvmFirst + 38
	lvmSetItemState     = lvmFirst + 43
	lvmGetItemState     = lvmFirst + 44
	lvmSetExtendedStyle = lvmFirst + 54
	lvmGetColumnWidth   = lvmFirst + 29
	lvmInsertItemW      = lvmFirst + 77
	lvmInsertColumnW    = lvmFirst + 97
	lvmGetColumnW       = lvmFirst + 95
	lvmSetColumnW       = lvmFirst + 96
	lvmSetItemTextW     = lvmFirst + 116

	lvCFText     = 0x0004
	lvCFWidth    = 0x0001
	lvCFSubItem  = 0x0008
	lvIFText     = 0x0001
	lvisFocused  = 0x0001
	lvisSelected = 0x0002
	lvniSelected = 0x0002

	lvnFirst       uint32 = ^uint32(99) // LVN_FIRST = 0U - 100
	lvnItemChanged        = lvnFirst - 1

	nmClick      uint32 = ^uint32(1)  // NM_FIRST(0U) - 2
	nmDblClk     uint32 = ^uint32(2)  // NM_FIRST(0U) - 3
	nmCustomDraw uint32 = ^uint32(11) // NM_FIRST(0U) - 12

	cddsPrePaint      = 0x00000001
	cddsPostPaint     = 0x00000002
	cddsItem          = 0x00010000
	cddsItemPrePaint  = 0x00010001
	cddsItemPostPaint = 0x00010002
	cddsSubItem       = 0x00020000

	cdrfDODefault         = 0x00000000
	cdrfSkipDefault       = 0x00000004
	cdrfNotifyItemDraw    = 0x00000020
	cdrfNotifySubItemDraw = 0x00000040

	errorAlreadyExists      = 183
	monitorDefaultToNearest = 2
)

type winPoint struct {
	X int32
	Y int32
}

type winRect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type paintStruct struct {
	Hdc         uintptr
	FErase      int32
	RcPaint     winRect
	FRestore    int32
	FIncUpdate  int32
	RgbReserved [32]byte
}

type trackMouseEvent struct {
	CbSize      uint32
	DwFlags     uint32
	HwndTrack   uintptr
	DwHoverTime uint32
}

type minMaxInfo struct {
	PtReserved     winPoint
	PtMaxSize      winPoint
	PtMaxPosition  winPoint
	PtMinTrackSize winPoint
	PtMaxTrackSize winPoint
}

type nmCustomDrawW struct {
	Hdr         nmHdr
	DwDrawStage uint32
	Hdc         uintptr
	Rc          winRect
	DwItemSpec  uintptr
	UItemState  uint32
	LItemlParam uintptr
}

type wndClassExW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type iconInfo struct {
	FIcon    int32
	XHotspot uint32
	YHotspot uint32
	HbmMask  uintptr
	HbmColor uintptr
}

type bitmapInfoHeader struct {
	BiSize          uint32
	BiWidth         int32
	BiHeight        int32
	BiPlanes        uint16
	BiBitCount      uint16
	BiCompression   uint32
	BiSizeImage     uint32
	BiXPelsPerMeter int32
	BiYPelsPerMeter int32
	BiClrUsed       uint32
	BiClrImportant  uint32
}

type initCommonControlsEx struct {
	DwSize uint32
	DwICC  uint32
}

func scaleDPI(v, dpi int) int {
	if dpi <= 0 {
		dpi = 96
	}
	return (v*dpi + 48) / 96
}

// adjustWindowRectForDPI 按指定显示器 DPI 计算边框尺寸；PerMonitorV2 下 AdjustWindowRectEx 会误用系统 DPI。
func adjustWindowRectForDPI(r *winRect, style, exStyle uint32, dpi int) {
	if dpi <= 0 {
		dpi = 96
	}
	res, _, _ := pAdjustWindowRectExForDPI.Call(
		uintptr(unsafe.Pointer(r)), uintptr(style), 0, uintptr(exStyle), uintptr(dpi),
	)
	runtime.KeepAlive(r)
	if res == 0 {
		pAdjustWindowRectEx.Call(uintptr(unsafe.Pointer(r)), uintptr(style), 0, uintptr(exStyle))
		runtime.KeepAlive(r)
	}
}

func effectiveDPIForMonitor(hMon uintptr) int {
	if hMon != 0 {
		var dx, dy uint32
		hr, _, _ := pGetDpiForMonitor.Call(hMon, 0, uintptr(unsafe.Pointer(&dx)), uintptr(unsafe.Pointer(&dy))) // MDT_EFFECTIVE_DPI
		runtime.KeepAlive(&dx)
		runtime.KeepAlive(&dy)
		if int32(uint32(hr)) == 0 && dx >= 72 && dx <= 480 {
			return int(dx)
		}
	}
	sys, _, _ := u32GetDpiForSystem.Call()
	if sys >= 72 && sys <= 480 {
		return int(sys)
	}
	return 96
}

var u32GetDpiForSystem = user32.NewProc("GetDpiForSystem")

func workAreaOfMonitor(hMon uintptr) winRect {
	if hMon != 0 {
		mi := monitorInfo{cbSize: uint32(unsafe.Sizeof(monitorInfo{}))}
		r, _, _ := pGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi)))
		runtime.KeepAlive(&mi)
		if r != 0 && mi.rcWork.Right > mi.rcWork.Left && mi.rcWork.Bottom > mi.rcWork.Top {
			return mi.rcWork
		}
	}
	return primaryWorkArea()
}

func workAreaForWindow(hwnd uintptr) winRect {
	if hwnd != 0 {
		hMon, _, _ := pMonitorFromWindow.Call(hwnd, monitorDefaultToNearest)
		if hMon != 0 {
			return workAreaOfMonitor(hMon)
		}
	}
	return primaryWorkArea()
}

func workAreaNearRect(r winRect) winRect {
	hMon, _, _ := pMonitorFromRect.Call(uintptr(unsafe.Pointer(&r)), monitorDefaultToNearest)
	runtime.KeepAlive(&r)
	if hMon != 0 {
		return workAreaOfMonitor(hMon)
	}
	return primaryWorkArea()
}

// computeFittedOuterWindow 计算指定 DPI 与目标显示器工作区下的初始窗口外框（尺寸适配工作区并在工作区内居中）。
func computeFittedOuterWindow(workArea winRect, wantCWLog, wantCHLog, minCWLog, minCHLog, dpi int, style uint32) (w, h, x, y int, ok bool) {
	workW := int(workArea.Right - workArea.Left)
	workH := int(workArea.Bottom - workArea.Top)
	if workW <= 0 || workH <= 0 {
		return 0, 0, 0, 0, false
	}
	margin := scaleDPI(8, dpi)
	maxOuterW := maxInt(80, workW-2*margin)
	maxOuterH := maxInt(80, workH-2*margin)

	measure := func(clientW, clientH int) (ow, oh, fw, fh int) {
		r := winRect{Left: 0, Top: 0, Right: int32(clientW), Bottom: int32(clientH)}
		adjustWindowRectForDPI(&r, style, 0, dpi)
		ow, oh = int(r.Right-r.Left), int(r.Bottom-r.Top)
		fw, fh = ow-clientW, oh-clientH
		return
	}
	_, _, fw, fh := measure(100, 100)
	maxClientW := maxInt(64, maxOuterW-fw)
	maxClientH := maxInt(64, maxOuterH-fh)
	minClientWpx := minInt(scaleDPI(minCWLog, dpi), maxClientW)
	minClientHpx := minInt(scaleDPI(minCHLog, dpi), maxClientH)
	wantClientWpx := scaleDPI(wantCWLog, dpi)
	wantClientHpx := scaleDPI(wantCHLog, dpi)
	cw := clampInt(wantClientWpx, minClientWpx, maxClientW)
	ch := clampInt(wantClientHpx, minClientHpx, maxClientH)

	ow, oh, _, _ := measure(cw, ch)
	w, h = ow, oh
	if w > workW {
		w = workW
	}
	if h > workH {
		h = workH
	}
	x = int(workArea.Left) + (workW-w)/2
	y = int(workArea.Top) + (workH-h)/2
	return w, h, x, y, true
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func clampInt(v, lo, hi int) int {
	if lo > hi {
		lo, hi = hi, lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func sendMsg(hwnd uintptr, msg uint32, w, l uintptr) uintptr {
	r, _, _ := pSendMessageW.Call(hwnd, uintptr(msg), w, l)
	return r
}

func postMsg(hwnd uintptr, msg uint32, w, l uintptr) {
	pPostMessageW.Call(hwnd, uintptr(msg), w, l)
}

func setWinText(hwnd uintptr, s string) {
	u16, err := syscall.UTF16FromString(s)
	if err != nil || len(u16) == 0 {
		u16 = []uint16{0}
	}
	pSetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&u16[0])))
	runtime.KeepAlive(u16)
}

func getWinText(hwnd uintptr) string {
	n := int(sendMsg(hwnd, wmGetTextLen, 0, 0))
	if n <= 0 {
		return ""
	}
	buf := make([]uint16, n+2)
	sendMsg(hwnd, wmGetText, uintptr(len(buf)), uintptr(unsafe.Pointer(&buf[0])))
	runtime.KeepAlive(buf)
	return syscall.UTF16ToString(buf)
}

func messageBox(owner uintptr, text, title string, flags uint32) int {
	t, _ := syscall.UTF16FromString(text)
	c, _ := syscall.UTF16FromString(title)
	r, _, _ := pMessageBoxW.Call(
		owner,
		uintptr(unsafe.Pointer(&t[0])),
		uintptr(unsafe.Pointer(&c[0])),
		uintptr(flags),
	)
	runtime.KeepAlive(t)
	runtime.KeepAlive(c)
	return int(r)
}

func createChild(parent uintptr, className, text string, style, exStyle uint32, id int) uintptr {
	cls, _ := syscall.UTF16FromString(className)
	txt, _ := syscall.UTF16FromString(text)
	hMenu := uintptr(0)
	if id > 0 {
		hMenu = uintptr(id)
	}
	r, _, _ := pCreateWindowExW.Call(
		uintptr(exStyle),
		uintptr(unsafe.Pointer(&cls[0])),
		uintptr(unsafe.Pointer(&txt[0])),
		uintptr(style),
		0, 0, 10, 10,
		parent,
		hMenu,
		0, // 子控件 hInstance 传 0 在 Win32 合法，由系统使用父窗口实例；传入 g.hInst 亦可
		0,
	)
	runtime.KeepAlive(cls)
	runtime.KeepAlive(txt)
	return r
}

func setCheckbox(hwnd uintptr, checked bool) {
	v := uintptr(bstUnchecked)
	if checked {
		v = bstChecked
	}
	sendMsg(hwnd, bmSetCheck, v, 0)
}

func isChecked(hwnd uintptr) bool {
	return sendMsg(hwnd, bmGetCheck, 0, 0) == bstChecked
}

func createUIFont(dpi, weight int) uintptr {
	return createUIFontPx(dpi, weight, 13)
}

// createUIFontPx 以 96 DPI 下的逻辑像素高度创建字体，优先使用中文显示更清晰的微软雅黑 UI。
func createUIFontPx(dpi, weight, logicalPx int) uintptr {
	if dpi <= 0 {
		dpi = 96
	}
	pixelH := -((logicalPx*dpi + 48) / 96)
	if pixelH > -8 {
		pixelH = -12
	}
	face, _ := syscall.UTF16FromString("Microsoft YaHei UI")
	var faceBuf [32]uint16
	copy(faceBuf[:], face)
	r, _, _ := pCreateFontW.Call(
		uintptr(int64(pixelH)),
		0, 0, 0,
		uintptr(weight),
		0, 0, 0,
		uintptr(defaultCharset),
		0, 0, uintptr(clearTypeQuality), 0,
		uintptr(unsafe.Pointer(&faceBuf[0])),
	)
	runtime.KeepAlive(face)
	return r
}

func openShellTarget(target string) bool {
	t := strings.TrimSpace(target)
	if t == "" {
		return false
	}
	// 安全白名单：仅允许 http / https 协议，拒绝 file:、mailto:、cmd:、ms-settings: 等任意协议处理器。
	u, err := url.Parse(t)
	if err != nil || u.Scheme == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	lp, _ := syscall.UTF16FromString("open")
	tp, _ := syscall.UTF16FromString(t)
	r, _, _ := pShellExecuteW.Call(0, uintptr(unsafe.Pointer(&lp[0])), uintptr(unsafe.Pointer(&tp[0])), 0, 0, swShowNormal)
	runtime.KeepAlive(lp)
	runtime.KeepAlive(tp)
	return int32(uint32(r)) > 32
}

// openShellURL 用于受信任的内部目标（系统设置页等不可由远程数据驱动的 URI）。
func openShellURL(target string) bool {
	if strings.TrimSpace(target) == "" {
		return false
	}
	lp, _ := syscall.UTF16FromString("open")
	tp, _ := syscall.UTF16FromString(target)
	r, _, _ := pShellExecuteW.Call(0, uintptr(unsafe.Pointer(&lp[0])), uintptr(unsafe.Pointer(&tp[0])), 0, 0, swShowNormal)
	runtime.KeepAlive(lp)
	runtime.KeepAlive(tp)
	return int32(uint32(r)) > 32
}

// openFolderInExplorer 仅允许打开已存在的本地目录（用于打开配置目录）。
func openFolderInExplorer(dir string) bool {
	abs, err := filepath.Abs(strings.TrimSpace(dir))
	if err != nil {
		return false
	}
	if st, err := os.Stat(abs); err != nil || !st.IsDir() {
		return false
	}
	lp, _ := syscall.UTF16FromString("explorer.exe")
	tp, _ := syscall.UTF16FromString(abs)
	r, _, _ := pShellExecuteW.Call(0, uintptr(unsafe.Pointer(&lp[0])), uintptr(unsafe.Pointer(&tp[0])), 0, 0, swShowNormal)
	runtime.KeepAlive(lp)
	runtime.KeepAlive(tp)
	return int32(uint32(r)) > 32
}
