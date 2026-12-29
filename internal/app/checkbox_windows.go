//go:build windows

package app

import "unsafe"

const checkClassName = "NtfyTrayModernCheck"

// modernCheckState 是自绘复选框的内部状态（视觉与 modernButton / select 控件保持一致）。
type modernCheckState struct {
	checked  bool
	hover    bool
	pressed  bool
	parentBg uint32
}

func (a *guiApp) checkStateFor(hwnd uintptr) *modernCheckState {
	if a.checks == nil {
		a.checks = make(map[uintptr]*modernCheckState)
	}
	st := a.checks[hwnd]
	if st == nil {
		st = &modernCheckState{parentBg: colorCardBg}
		a.checks[hwnd] = st
	}
	return st
}

func checkWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	var st *modernCheckState
	if g != nil {
		st = g.checkStateFor(hwnd)
	} else {
		st = &modernCheckState{parentBg: colorCardBg}
	}

	notifyToggle := func() {
		st.checked = !st.checked
		pInvalidateRect.Call(hwnd, 0, 0)
		if g == nil {
			return
		}
		idv, _, _ := pGetDlgCtrlID.Call(hwnd)
		parent, _, _ := pGetParent.Call(hwnd)
		if parent != 0 {
			sendMsg(parent, wmCommand, uintptr(int(idv)), hwnd) // wParam 高字为 0 即 BN_CLICKED
		}
	}

	switch msg {
	case bmGetCheck:
		if st.checked {
			return bstChecked
		}
		return bstUnchecked
	case bmSetCheck:
		st.checked = wParam == bstChecked
		pInvalidateRect.Call(hwnd, 0, 0)
		return 0
	case wmEraseBkgnd:
		return 1
	case wmPaint:
		if g != nil {
			g.paintModernCheck(hwnd, st)
		}
		return 0
	case wmSize, wmSetFont:
		// 类未启用 CS_HREDRAW/CS_VREDRAW，尺寸或字体变化时必须手动整控件重绘。
		pInvalidateRect.Call(hwnd, 0, 0)
		return 0
	case wmMouseMove:
		if !st.hover {
			st.hover = true
			tme := trackMouseEvent{
				CbSize:    uint32(unsafe.Sizeof(trackMouseEvent{})),
				DwFlags:   tmeLeave,
				HwndTrack: hwnd,
			}
			pTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tme)))
		}
		pInvalidateRect.Call(hwnd, 0, 0)
		return 0
	case wmMouseLeave:
		st.hover = false
		st.pressed = false
		pInvalidateRect.Call(hwnd, 0, 0)
		return 0
	case wmLButtonDown:
		pSetFocus.Call(hwnd)
		pSetCapture.Call(hwnd)
		st.pressed = true
		st.hover = true
		pInvalidateRect.Call(hwnd, 0, 0)
		return 0
	case wmLButtonUp:
		wasPressed := st.pressed
		st.pressed = false
		pReleaseCapture.Call()
		if wasPressed {
			var rc winRect
			pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
			x := int(int16(uint16(lParam & 0xFFFF)))
			y := int(int16(uint16((lParam >> 16) & 0xFFFF)))
			if x >= 0 && y >= 0 && int32(x) < rc.Right && int32(y) < rc.Bottom {
				notifyToggle()
			}
		}
		pInvalidateRect.Call(hwnd, 0, 0)
		return 0
	case wmKeyDown:
		if wParam == vkSpace || wParam == vkReturn {
			st.pressed = true
			pInvalidateRect.Call(hwnd, 0, 0)
			return 0
		}
	case wmKeyUp:
		if wParam == vkSpace || wParam == vkReturn {
			wasPressed := st.pressed
			st.pressed = false
			if wasPressed {
				notifyToggle()
			}
			pInvalidateRect.Call(hwnd, 0, 0)
			return 0
		}
	case wmKillFocus:
		st.pressed = false
		st.hover = false
		pInvalidateRect.Call(hwnd, 0, 0)
		return 0
	case wmSetFocus, wmEnable:
		pInvalidateRect.Call(hwnd, 0, 0)
		return 0
	case wmSetText:
		r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
		pInvalidateRect.Call(hwnd, 0, 1)
		return r
	}

	r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return r
}

// paintModernCheck 绘制与项目一致的圆角勾选框（选中态填充品牌绿并绘制 SVG 对勾，焦点/悬停使用柔和绿高亮）。
func (a *guiApp) paintModernCheck(hwnd uintptr, st *modernCheckState) {
	pb := beginBufferedPaint(hwnd)
	defer pb.end(hwnd)
	mem := pb.mem

	parentBg := st.parentBg
	if parentBg == 0 {
		parentBg = colorCardBg
	}
	fillRectColor(mem, rectWH(0, 0, pb.w, pb.h), parentBg)

	enabledR, _, _ := pIsWindowEnabled.Call(hwnd)
	enabled := enabledR != 0
	focused := focusedWindow() == hwnd && enabled

	boxPx := minInt(a.sc(20), maxInt(4, pb.h))
	boxX := a.sc(2)
	boxY := maxInt(0, (pb.h-boxPx)/2)
	rBox := rectWH(boxX, boxY, boxPx, boxPx)

	if focused || st.hover {
		// 焦点环或悬停描边（向外扩展 2px 的柔和绿外环，收在控件客户区内）。
		outer := insetRect(rBox, -a.sc(2), -a.sc(2))
		ringColor := colorAccent
		if focused {
			ringColor = colorAccentSoft
		}
		fillRoundRect(mem, outer, a.sc(6), ringColor, ringColor)
	}

	radius := maxInt(2, a.sc(4))
	switch {
	case st.checked:
		bg := colorAccent
		if st.pressed && st.hover {
			bg = colorAccentPressed
		} else if st.hover {
			bg = colorAccentHover
		}
		if !enabled {
			bg = colorBorder
		}
		fillRoundRect(mem, rBox, radius, bg, bg)
		iconPx := minInt(a.sc(14), maxInt(6, rectW(rBox)-2))
		iconX := int(rBox.Left) + (rectW(rBox)-iconPx)/2
		iconY := int(rBox.Top) + (rectH(rBox)-iconPx)/2
		a.drawSVGIcon(mem, "icon-check", iconX, iconY, iconPx, iconPx, colorCardBg)
	default:
		bg := colorCardBg
		border := colorBorderStrong
		if st.hover {
			bg = colorAccentSoftBg
			border = colorAccent
		}
		if st.pressed {
			bg = colorAccentSoft
		}
		if !enabled {
			bg = colorBorder
		}
		fillRoundRect(mem, rBox, radius, bg, border)
	}

	// 文本标签绘制在勾选框右侧，使用与界面正文一致的字号与字色。
	textLeft := int(rBox.Right) + a.sc(8)
	textRight := pb.w - a.sc(2)
	if textRight-textLeft > 4 {
		fg := colorText
		if !enabled {
			fg = colorTextMuted
		}
		font := a.fontForRole(a.fontRoles[hwnd])
		drawText(mem, getWinText(hwnd), rectWH(textLeft, 0, textRight-textLeft, pb.h), fg, font, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
	}
}
