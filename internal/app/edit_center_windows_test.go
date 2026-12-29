//go:build windows

package app

import "testing"

func TestCenteredEditRectPlacesInkCenterAtOuterCenter(t *testing.T) {
	for _, dpi := range []int{96, 120, 144, 192} {
		a := &guiApp{dpi: dpi}
		for _, logicalH := range []int{36, 34, 30} {
			outer := rectWH(20, 100, 360, a.sc(logicalH))
			r := a.centeredEditRect(outer)
			if !nonEmptyRect(r) {
				t.Fatalf("dpi=%d logicalH=%d: centeredEditRect returned empty rect", dpi, logicalH)
			}
			// Edit 控件必须落在边框内侧（不覆盖圆角边框）。
			if r.Top <= outer.Top || r.Bottom >= outer.Bottom {
				t.Fatalf("dpi=%d logicalH=%d: edit rect touches/overlaps border: r=%+v outer=%+v", dpi, logicalH, r, outer)
			}
			// 96DPI 下文字墨迹中心距 Edit 顶部约 a.sc(10)，据此校验推算墨迹中心与外框中心的偏差。
			inkCenter := float64(r.Top) + float64(a.sc(10))
			outerCenter := float64(outer.Top+outer.Bottom) / 2
			diff := inkCenter - outerCenter
			if diff < -1 || diff > 1 {
				t.Fatalf("dpi=%d logicalH=%d: expected ink center within 1px of outer center, got diff=%.2f (r=%+v outer=%+v)", dpi, logicalH, diff, r, outer)
			}
		}
	}
}
