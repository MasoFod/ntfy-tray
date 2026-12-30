//go:build windows

package app

import (
	"fmt"
	"testing"

	"github.com/MasoFod/ntfy-tray/internal/i18n"
)

func testRectOverlap(a, b winRect) bool {
	if !nonEmptyRect(a) || !nonEmptyRect(b) {
		return false
	}
	return !(a.Right <= b.Left || b.Right <= a.Left || a.Bottom <= b.Top || b.Bottom <= a.Top)
}

func assertNoPairOverlap(t *testing.T, ctx string, rects ...winRect) {
	t.Helper()
	for i := 0; i < len(rects); i++ {
		for j := i + 1; j < len(rects); j++ {
			if testRectOverlap(rects[i], rects[j]) {
				t.Errorf("%s: rect #%d %+v overlaps rect #%d %+v", ctx, i, rects[i], j, rects[j])
			}
		}
	}
}

func assertInside(t *testing.T, ctx string, inner, outer winRect, tol int32) {
	t.Helper()
	if !nonEmptyRect(inner) {
		return
	}
	if inner.Left < outer.Left-tol || inner.Top < outer.Top-tol || inner.Right > outer.Right+tol || inner.Bottom > outer.Bottom+tol {
		t.Errorf("%s: rect %+v outside container %+v", ctx, inner, outer)
	}
}

func TestDistributeColumnWidths(t *testing.T) {
	for _, total := range []int{40, 120, 380, 640, 1200} {
		weights := []int{74, 136, 192, 210}
		mins := []int{68, 52, 52, 52}
		got := distributeColumnWidths(total, weights, mins)
		sum := 0
		for i, w := range got {
			if w < 0 {
				t.Fatalf("total=%d col %d negative width %d", total, i, w)
			}
			sum += w
			if total >= 300 && w < mins[i] {
				t.Fatalf("total=%d col %d width %d below min %d", total, i, w, mins[i])
			}
		}
		if sum != total {
			t.Fatalf("total=%d: widths %v sum to %d", total, got, sum)
		}
	}
}

func TestLayoutsNeverOverlapAcrossDPIAndSizes(t *testing.T) {
	defer i18n.SetLanguage(i18n.Current())
	for _, lang := range []string{i18n.LangZhCN, i18n.LangEN} {
		i18n.SetLanguage(lang)
		t.Run(lang, testLayoutsNeverOverlapForCurrentLang)
	}
}

func testLayoutsNeverOverlapForCurrentLang(t *testing.T) {
	dpis := []int{96, 120, 144, 168, 192}
	// 逻辑客户区尺寸：默认、最小尺寸保护、半屏/三分屏/四分之一屏 Snap、高缩放矮屏。
	sizes := [][2]int{
		{defaultClientW, defaultClientH},
		{minClientW, minClientH},
		{960, 540},
		{760, 560},
		{640, 600},
		{560, 560},
		{920, 430},
		{800, 400},
	}
	pageBounds := winRect{Left: 0, Top: 0}

	for _, dpi := range dpis {
		for _, sz := range sizes {
			a := &guiApp{dpi: dpi}
			clientW := scaleDPI(sz[0], dpi)
			clientH := scaleDPI(sz[1], dpi)
			w := clientW - a.sidebarW()
			h := clientH - a.headerH() - a.statusH()
			tag := fmt.Sprintf("dpi=%d clientLogical=%v pagePx=%dx%d", dpi, sz, w, h)
			bounds := winRect{Left: pageBounds.Left, Top: pageBounds.Top, Right: int32(w), Bottom: int32(h)}

			// 概览页
			ov := a.overviewGeo(w, h)
			ovCards := []winRect{ov.subCard, ov.msgCard}
			ovCards = append(ovCards, ov.kpis[:]...)
			assertNoPairOverlap(t, tag+" overview cards", ovCards...)
			for i, k := range ov.kpis {
				assertInside(t, fmt.Sprintf("%s kpi %d", tag, i), k, bounds, 1)
			}
			assertInside(t, tag+" ov subList", ov.subList, ov.subCard, 0)
			assertInside(t, tag+" ov msgList", ov.msgList, ov.msgCard, 0)

			// 消息中心
			mg := a.messagesGeo(w, h)
			assertNoPairOverlap(t, tag+" msg toolbar", mg.searchOuter, mg.comboOuter, mg.clearBtn, mg.countRect)
			for _, r := range []winRect{mg.searchOuter, mg.comboOuter, mg.clearBtn} {
				assertInside(t, tag+" msg toolbar item", r, mg.toolbar, 0)
			}
			assertNoPairOverlap(t, tag+" msg body cards", mg.listCard, mg.detailCard)
			assertInside(t, tag+" msg listCard", mg.listCard, bounds, 0)
			assertInside(t, tag+" msg detailCard", mg.detailCard, bounds, 0)
			assertInside(t, tag+" histList", mg.histList, mg.listCard, 0)
			assertNoPairOverlap(t, tag+" msg list header", mg.listTitle, mg.listHint)
			detailItems := []winRect{
				mg.detailTitle, mg.detailMeta, mg.detailSub, mg.detailServer,
				mg.bodyEdit, mg.linkHint, mg.copyBtn, mg.openBtn,
			}
			assertNoPairOverlap(t, tag+" detail pane", detailItems...)
			for _, r := range detailItems {
				assertInside(t, tag+" detail item", r, mg.detailCard, 0)
			}
			if !nonEmptyRect(mg.bodyEdit) {
				t.Errorf("%s: bodyEdit unexpectedly hidden", tag)
			}
			if nonEmptyRect(mg.bodyEdit) && nonEmptyRect(mg.detailServer) && mg.bodyEdit.Top < mg.detailServer.Bottom {
				t.Errorf("%s: bodyEdit overlaps above divider (%+v vs %+v)", tag, mg.bodyEdit, mg.detailServer)
			}

			// 订阅管理
			sg := a.subsGeo(w, h)
			assertNoPairOverlap(t, tag+" subs toolbar", sg.searchOuter, sg.comboOuter, sg.reconnectBtn, sg.newBtn)
			for _, r := range []winRect{sg.searchOuter, sg.comboOuter, sg.reconnectBtn, sg.newBtn} {
				assertInside(t, tag+" subs toolbar item", r, sg.toolbar, 0)
			}
			assertInside(t, tag+" subList", sg.subList, sg.listCard, 0)
			if nonEmptyRect(sg.subList) && sg.subList.Bottom > int32(sg.dividerY) {
				t.Errorf("%s: subList bottom %d crosses bottom bar divider %d", tag, sg.subList.Bottom, sg.dividerY)
			}
			assertNoPairOverlap(t, tag+" subs header", sg.listTitle, sg.listCount)
			barItems := []winRect{sg.editBtn, sg.toggleBtn, sg.deleteBtn, sg.summaryRect}
			assertNoPairOverlap(t, tag+" subs bottom bar", barItems...)
			for _, r := range barItems {
				assertInside(t, tag+" subs bar item", r, sg.listCard, 0)
			}

			// 二级编辑页（含标签、说明、横幅、按钮全部矩形）
			eg := a.editorGeo(w, h)
			assertNoPairOverlap(t, tag+" editor header vs card", eg.backBtn, eg.formCard, eg.backNote)
			assertInside(t, tag+" editor formCard", eg.formCard, bounds, 0)
			edItems := []winRect{
				eg.sec1Header, eg.nameLbl, eg.nameOuter, eg.topicLbl, eg.topicOuter,
				eg.serverLbl, eg.serverOuter, eg.tokenLbl, eg.tokenOuter,
				eg.hintSrv, eg.hintTok, eg.sec2Header,
				eg.chkEnabledRect, eg.chkEnabledDesc, eg.chkMuteRect, eg.chkMuteDesc,
				eg.msgBanner, eg.cancelBtn, eg.saveBtn,
			}
			assertNoPairOverlap(t, tag+" editor form items", edItems...)
			for _, r := range edItems {
				assertInside(t, tag+" editor item", r, eg.formCard, 0)
			}
			assertNoPairOverlap(t, tag+" token inner controls", eg.tokenEdit, eg.tokenBtn)
			if !nonEmptyRect(eg.nameEdit) || !nonEmptyRect(eg.topicEdit) || !nonEmptyRect(eg.serverEdit) || !nonEmptyRect(eg.tokenEdit) {
				t.Errorf("%s: an edit control collapsed to empty rect", tag)
			}

			// 设置页
			st := a.settingsGeo(w, h)
			assertNoPairOverlap(t, tag+" settings cards", st.notifyCard, st.connCard, st.storageCard)
			for _, c := range []winRect{st.notifyCard, st.connCard, st.storageCard} {
				assertInside(t, tag+" settings card", c, bounds, 0)
			}
			notifyItems := []winRect{st.notifyHeader, st.notifyBody, st.testBtn, st.settingsBtn}
			assertNoPairOverlap(t, tag+" settings notify card", notifyItems...)
			for _, r := range notifyItems {
				assertInside(t, tag+" notify item", r, st.notifyCard, 0)
			}
			connItems := []winRect{st.connHeader, st.connBody, st.connBtn}
			assertNoPairOverlap(t, tag+" settings conn card", connItems...)
			for _, r := range connItems {
				assertInside(t, tag+" conn item", r, st.connCard, 0)
			}
			storeItems := []winRect{st.storeHeader, st.langLabel, st.langCombo, st.langHint, st.pathLabel, st.pathValue, st.autoStartChk, st.openConfigBtn, st.checkUpdateBtn, st.storeTip}
			assertNoPairOverlap(t, tag+" settings storage card", storeItems...)
			for _, r := range storeItems {
				assertInside(t, tag+" store item", r, st.storageCard, 0)
			}
			for _, r := range []winRect{st.langLabel, st.langCombo, st.autoStartChk, st.checkUpdateBtn} {
				if !nonEmptyRect(r) {
					t.Errorf("%s: primary settings control collapsed to empty rect: %+v", tag, r)
				}
			}
		}
	}
}

func TestInitialWindowFitsScaledWorkArea(t *testing.T) {
	// 不同 DPI 下按目标工作区计算初始外框，必须落在工作区内，且优先容纳默认逻辑客户区。
	workAreas := []winRect{
		{Left: 0, Top: 0, Right: 1920, Bottom: 1032}, // 1080p @100%
		{Left: 0, Top: 0, Right: 1920, Bottom: 1020}, // 1080p @125% (任务栏约60px)
		{Left: 0, Top: 0, Right: 1920, Bottom: 1008}, // 1080p @150% (任务栏约72px)
		{Left: 0, Top: 0, Right: 1366, Bottom: 708},  // 1366x768 @125%
	}
	dpiList := []int{96, 120, 144}
	style := uint32(wsOverlapped | wsCaption | wsSysMenu | wsMinimizeBox | wsMaximizeBox | wsThickFrame)
	for i, wa := range workAreas {
		dpi := dpiList[i%len(dpiList)]
		w, h, _, _, ok := computeFittedOuterWindow(wa, defaultClientW, defaultClientH, minClientW, minClientH, dpi, style)
		if !ok {
			t.Fatalf("workArea %+v dpi=%d: computeFittedOuterWindow failed", wa, dpi)
		}
		if w > int(wa.Right-wa.Left) || h > int(wa.Bottom-wa.Top) {
			t.Errorf("workArea %+v dpi=%d: outer size %dx%d exceeds work area", wa, dpi, w, h)
		}
		// 验证外框反推的客户区确实按目标 DPI 可用且不会小于紧凑布局底线。
		a := &guiApp{dpi: dpi}
		pageHLogical := h - scaleDPI(38, dpi) - a.headerH() - a.statusH()
		if pageHLogical < scaleDPI(270, dpi) && h >= int(wa.Bottom-wa.Top)-2 {
			// 工作区本身很矮时不强求；只要能装下 UltraCompact 最小高度即可。
			if h < scaleDPI(300, dpi) {
				t.Errorf("outer height %d too small at dpi %d", h, dpi)
			}
		}
	}
}
