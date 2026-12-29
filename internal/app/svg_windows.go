//go:build windows

package app

import (
	"runtime"
	"syscall"
	"unsafe"

	"github.com/MasoFod/ntfy-tray/assets"
	"github.com/MasoFod/ntfy-tray/internal/icon"
)

// 图标以 SVG 矢量文件为源，经 internal/icon 纯 Go 光栅化后在此处转为 Win32 HICON / 预乘位图。

var pAlphaBlend = syscall.NewLazyDLL("msimg32.dll").NewProc("AlphaBlend")

var svgRenderer = icon.NewRenderer(assets.Icons, "icons")

func rasterizeNamedSVG(name string, pxW, pxH int, currentColor uint32) ([]byte, error) {
	return svgRenderer.Render(name, pxW, pxH, currentColor)
}

// ---------------- HICON 与位图缓存 ----------------

func createIconFromSVG(name string, size int, currentColor uint32) uintptr {
	bgra, err := rasterizeNamedSVG(name, size, size, currentColor)
	if err != nil || len(bgra) == 0 {
		return 0
	}
	hbmColor := hbmFromPremulBGRA(size, size, bgra)
	if hbmColor == 0 {
		return 0
	}
	rowBytes := ((size + 31) / 32) * 4
	mask := make([]byte, rowBytes*size)
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			if bgra[(y*size+x)*4+3] < 16 {
				mask[y*rowBytes+x/8] |= 0x80 >> uint(x%8)
			}
		}
	}
	hbmMask, _, _ := pCreateBitmap.Call(uintptr(size), uintptr(size), 1, 1, uintptr(unsafe.Pointer(&mask[0])))
	runtime.KeepAlive(mask)
	if hbmMask == 0 {
		pDeleteObject.Call(hbmColor)
		return 0
	}
	ii := iconInfo{FIcon: 1, HbmMask: hbmMask, HbmColor: hbmColor}
	hIcon, _, _ := pCreateIconIndirect.Call(uintptr(unsafe.Pointer(&ii)))
	pDeleteObject.Call(hbmMask)
	pDeleteObject.Call(hbmColor)
	return hIcon
}

func createAppIcon() uintptr {
	return createIconFromSVG("app-logo", 32, colorCardBg)
}

func hbmFromPremulBGRA(w, h int, bgra []byte) uintptr {
	hdcScreen, _, _ := pGetDC.Call(0)
	if hdcScreen == 0 {
		return 0
	}
	bmi := bitmapInfoHeader{}
	bmi.BiSize = uint32(unsafe.Sizeof(bmi))
	bmi.BiWidth = int32(w)
	bmi.BiHeight = -int32(h) // 自顶向下
	bmi.BiPlanes = 1
	bmi.BiBitCount = 32
	var bits unsafe.Pointer
	hbm, _, _ := pCreateDIBSection.Call(
		hdcScreen,
		uintptr(unsafe.Pointer(&bmi)),
		0,
		uintptr(unsafe.Pointer(&bits)),
		0, 0,
	)
	pReleaseDC.Call(0, hdcScreen)
	runtime.KeepAlive(&bmi)
	if hbm == 0 || bits == nil {
		return 0
	}
	dst := unsafe.Slice((*byte)(bits), len(bgra))
	copy(dst, bgra)
	return hbm
}

type svgBitmap struct {
	hbm, dc, oldObj uintptr
	w, h            int
}

type svgBitmapKey struct {
	name  string
	w, h  int
	color uint32
}

func (a *guiApp) svgIconBitmap(name string, w, h int, color uint32) *svgBitmap {
	if a.svgBitmaps == nil {
		a.svgBitmaps = make(map[svgBitmapKey]*svgBitmap)
	}
	key := svgBitmapKey{name: name, w: w, h: h, color: color}
	if b := a.svgBitmaps[key]; b != nil {
		return b
	}
	bgra, err := rasterizeNamedSVG(name, w, h, color)
	if err != nil {
		return nil
	}
	hbm := hbmFromPremulBGRA(w, h, bgra)
	if hbm == 0 {
		return nil
	}
	dc, _, _ := pCreateCompatibleDC.Call(0)
	if dc == 0 {
		pDeleteObject.Call(hbm)
		return nil
	}
	oldObj, _, _ := pSelectObject.Call(dc, hbm)
	b := &svgBitmap{hbm: hbm, dc: dc, oldObj: oldObj, w: w, h: h}
	a.svgBitmaps[key] = b
	return b
}

func (a *guiApp) drawSVGIcon(hdc uintptr, name string, x, y, w, h int, color uint32) {
	if hdc == 0 || w <= 0 || h <= 0 {
		return
	}
	b := a.svgIconBitmap(name, w, h, color)
	if b == nil {
		return
	}
	// BLENDFUNCTION 字节布局 [BlendOp=0, BlendFlags=0, SourceConstantAlpha=255, AlphaFormat=1(AC_SRC_ALPHA)]
	const blendFn = 0x01FF0000
	pAlphaBlend.Call(hdc, uintptr(int64(x)), uintptr(int64(y)), uintptr(w), uintptr(h), b.dc, 0, 0, uintptr(b.w), uintptr(b.h), blendFn)
}

func (a *guiApp) releaseSVGBitmaps() {
	for _, b := range a.svgBitmaps {
		if b == nil {
			continue
		}
		if b.oldObj != 0 && b.dc != 0 {
			pSelectObject.Call(b.dc, b.oldObj)
		}
		if b.hbm != 0 {
			pDeleteObject.Call(b.hbm)
		}
		if b.dc != 0 {
			pDeleteDC.Call(b.dc)
		}
	}
	a.svgBitmaps = make(map[svgBitmapKey]*svgBitmap)
}
