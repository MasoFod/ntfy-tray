package icon

import (
	"math"
	"testing"

	"github.com/MasoFod/ntfy-tray/assets"
)

var testRenderer = NewRenderer(assets.Icons, "icons")

func TestAppLogoSolidBackgroundAndBell(t *testing.T) {
	// 主 Logo 必须同时包含实心绿色圆角方块底与清晰的白色实心铃铛。
	for _, size := range []int{16, 24, 32, 38, 64} {
		bgra, err := testRenderer.Render("app-logo", size, size, 0xFFFFFF)
		if err != nil {
			t.Fatalf("size %d rasterize failed: %v", size, err)
		}
		greenPx, whitePx := 0, 0
		for i := 0; i < size*size; i++ {
			b, g, r, a := bgra[i*4], bgra[i*4+1], bgra[i*4+2], bgra[i*4+3]
			if a == 255 && b == 0x4A && g == 0xA3 && r == 0x16 {
				greenPx++
			}
			if a == 255 && b >= 248 && g >= 248 && r >= 248 {
				whitePx++
			}
		}
		total := size * size
		if greenPx < total*35/100 {
			t.Fatalf("size %d logo green badge background missing/too small: %d/%d", size, greenPx, total)
		}
		if whitePx < total*10/100 {
			t.Fatalf("size %d logo white bell missing/too small: %d/%d", size, whitePx, total)
		}
	}
}

func TestAllEmbeddedSVGRasterizeCleanly(t *testing.T) {
	allIconNames := []string{
		"app-logo", "nav-overview", "nav-messages", "nav-subs", "nav-settings",
		"icon-plus", "icon-arrow-left", "icon-chevron-right", "icon-chevron-down",
		"icon-check", "icon-refresh", "icon-bell", "icon-power",
	}
	for _, name := range allIconNames {
		doc, err := testRenderer.load(name)
		if err != nil {
			t.Fatalf("%s parse err: %v", name, err)
		}
		if doc.vw <= 0 || doc.vh <= 0 || len(doc.prims) == 0 {
			t.Fatalf("%s invalid doc: %+v", name, doc)
		}
		for _, size := range []int{16, 20, 24, 32} {
			bgra, err := testRenderer.Render(name, size, size, 0x181A1E)
			if err != nil {
				t.Fatalf("%s raster err: %v", name, err)
			}
			if len(bgra) != size*size*4 {
				t.Fatalf("%s size=%d buffer len=%d", name, size, len(bgra))
			}
			nonZero, solid := 0, 0
			for i := 0; i < len(bgra); i += 4 {
				b, g, r, a := int(bgra[i]), int(bgra[i+1]), int(bgra[i+2]), int(bgra[i+3])
				if a > 8 {
					nonZero++
				}
				if a > 200 {
					solid++
				}
				if b > a || g > a || r > a {
					t.Fatalf("%s premultiplied violated: bgra=%v", name, bgra[i:i+4])
				}
			}
			if nonZero < 8 || solid < 3 {
				t.Fatalf("%s size=%d appears blank (nonZero=%d solid=%d)", name, size, nonZero, solid)
			}
		}
	}
}

func TestSVGPathCommandsAndArcs(t *testing.T) {
	subs, err := parsePathD("M10 10 L20 10 20 20 z m 2 2 h 5 v 5")
	if err != nil {
		t.Fatal(err)
	}
	if len(subs) != 2 || !subs[0].closed {
		t.Fatalf("unexpected subpaths: %+v", subs)
	}
	arcSubs, err := parsePathD("M4.93 19.07a10 10 0 0 1 0-14.14")
	if err != nil || len(arcSubs) != 1 || len(arcSubs[0].pts) < 8 {
		t.Fatalf("arc parse failed: %v subs=%d", err, len(arcSubs))
	}
	for _, d := range []string{
		"M3 3 C 5 1 9 1 11 3 S 18 8 19 12",
		"M2 10 Q 8 2 14 10 T 22 10",
		"M12 3 A 9 9 0 1 1 3 12",
	} {
		if _, err := parsePathD(d); err != nil {
			t.Fatalf("%q err: %v", d, err)
		}
	}
	s, err := parsePathD("M2 2 S 6 10 10 2")
	if err != nil || len(s) != 1 || len(s[0].pts) != 17 {
		t.Fatalf("smooth cubic after M failed: %v", err)
	}
}

func TestSmoothCubicAfterCubicUsesExactBernstein(t *testing.T) {
	subs, err := parsePathD("M0 0 C0 10 10 10 10 0 S20 -10 20 0")
	if err != nil {
		t.Fatal(err)
	}
	if len(subs) != 1 {
		t.Fatalf("expected 1 subpath, got %d", len(subs))
	}
	pts := subs[0].pts
	// M 追加 1 点，C 追加 16 点（下标 1..16），S 追加 16 点（下标 17..32）。
	if len(pts) != 33 {
		t.Fatalf("expected 33 points, got %d", len(pts))
	}
	// S 的反射首控制点为 (10,-10)，第二控制点 (20,-10)，终点 (20,0)。
	for k := 1; k <= 16; k++ {
		tf := float64(k) / 16
		mt := 1 - tf
		wantX := mt*mt*mt*10 + 3*mt*mt*tf*10 + 3*mt*tf*tf*20 + tf*tf*tf*20
		wantY := mt*mt*mt*0 + 3*mt*mt*tf*(-10) + 3*mt*tf*tf*(-10) + tf*tf*tf*0
		got := pts[16+k]
		if math.Abs(got.x-wantX) > 1e-9 || math.Abs(got.y-wantY) > 1e-9 {
			t.Fatalf("k=%d point=(%v,%v), want (%v,%v)", k, got.x, got.y, wantX, wantY)
		}
	}
}

func TestAppLogoClapperSymmetric(t *testing.T) {
	// 验证主 Logo 铃舌路径（含相对 s 指令）光栅化后左右对称、底部为半圆而非尖角。
	doc, err := testRenderer.load("app-logo")
	if err != nil {
		t.Fatal(err)
	}
	const size = 256
	bgra := rasterizeSVG(doc, size, size, 0xFFFFFF)
	// 铃舌位于 viewBox y=18.35~20.45（映射到 256px 约为 y=195~218），只统计铃体底部 y<175 以下的区域。
	for y := 192; y < 222; y++ {
		rowY := y
		leftX, rightX := -1, -1
		for x := 90; x < 166; x++ {
			a := bgra[(rowY*size+x)*4+3]
			if a > 128 {
				if leftX == -1 {
					leftX = x
				}
				rightX = x
			}
		}
		if leftX == -1 {
			continue
		}
		// 水平中心应接近 128（24 视口映射到 256：中心 x=12 -> 128px），左右偏差不超过 2px。
		if (leftX+rightX)/2 < 126 || (leftX+rightX)/2 > 130 {
			t.Fatalf("row y=%d clapper horizontal span [%d,%d] not centered around 128", y, leftX, rightX)
		}
	}
}

func TestSVGColor(t *testing.T) {
	r, g, b, ok := svgColor("#16A34A", 0)
	if !ok || r != 22 || g != 163 || b != 74 {
		t.Fatalf("svgColor #16A34A got %d,%d,%d", r, g, b)
	}
	_, _, _, ok = svgColor("none", 0)
	if ok {
		t.Fatal("none color should not draw")
	}
}
