//go:build windows

package app

import (
	"os"
	"syscall"
	"testing"
)

func TestSVGIconHandlesNoLeak(t *testing.T) {
	h := createAppIcon()
	if h == 0 {
		t.Fatal("SVG app-logo produced NULL HICON")
	}
	pDestroyIcon.Call(h)
	hs := createIconFromSVG("app-logo", 16, colorCardBg)
	if hs == 0 {
		t.Fatal("16px SVG app-logo produced NULL HICON")
	}
	pDestroyIcon.Call(hs)

	// 校验 GUI 位图缓存重复获取命中缓存且释放后 GDI 句柄回到基线。
	k32 := syscall.NewLazyDLL("kernel32.dll")
	pOpen := k32.NewProc("OpenProcess")
	pClose := k32.NewProc("CloseHandle")
	ph, _, _ := pOpen.Call(0x1000, 0, uintptr(os.Getpid()))
	if ph != 0 {
		defer pClose.Call(ph)
	}
	countGDI := func() uint32 {
		if ph == 0 {
			return 0
		}
		r, _, _ := user32.NewProc("GetGuiResources").Call(ph, 0)
		return uint32(r)
	}
	// 先预热一次系统解码器/字体缓存，再测严格零泄漏。
	warm := &guiApp{}
	_ = warm.svgIconBitmap("icon-check", 18, 18, colorAccent)
	warm.releaseSVGBitmaps()
	base := countGDI()

	a := &guiApp{}
	b1 := a.svgIconBitmap("icon-check", 18, 18, colorAccent)
	b2 := a.svgIconBitmap("icon-check", 18, 18, colorAccent)
	if b1 == nil || b1 != b2 {
		t.Fatal("svgIconBitmap cache miss or failed to create")
	}
	a.releaseSVGBitmaps()
	if after := countGDI(); base != 0 && after != base {
		t.Fatalf("SVG bitmap cache leaked GDI handles: base=%d after=%d", base, after)
	}
}
