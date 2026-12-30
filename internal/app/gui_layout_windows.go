//go:build windows

package app

import (
	"strconv"
	"strings"
	"time"
	"unsafe"

	"github.com/MasoFod/ntfy-tray/internal/core"
	"github.com/MasoFod/ntfy-tray/internal/i18n"
)

type overviewLayout struct {
	kpis                   [3]winRect
	subCard, msgCard       winRect
	subList, msgList       winRect
	allSubsBtn, allHistBtn winRect
}

type messagesLayout struct {
	toolbar, searchOuter, comboOuter winRect
	clearBtn, countRect              winRect
	listCard, detailCard             winRect
	histList                         winRect
	listTitle, listHint              winRect
	detailTitle, detailMeta          winRect
	detailSub, detailServer          winRect
	bodyEdit, linkHint               winRect
	copyBtn, openBtn                 winRect
	dividerY                         int
}

type subsLayout struct {
	toolbar, searchOuter, comboOuter winRect
	newBtn, reconnectBtn             winRect
	listCard, subList                winRect
	listTitle, listCount             winRect
	editBtn, toggleBtn, deleteBtn    winRect
	summaryRect                      winRect
	dividerY                         int
}

type editorLayout struct {
	backBtn, backNote, formCard winRect
	sec1Header, sec2Header      winRect
	nameLbl, topicLbl           winRect
	serverLbl, tokenLbl         winRect
	nameOuter, topicOuter       winRect
	serverOuter, tokenOuter     winRect
	nameEdit, topicEdit         winRect
	serverEdit, tokenEdit       winRect
	tokenBtn                    winRect
	hintSrv, hintTok            winRect
	chkEnabledRect, chkMuteRect winRect
	chkEnabledDesc, chkMuteDesc winRect
	msgBanner                   winRect
	saveBtn, cancelBtn          winRect
	inlineLabels                bool
}

type settingsLayout struct {
	notifyCard, connCard, storageCard winRect
	notifyHeader, notifyBody          winRect
	testBtn, settingsBtn              winRect
	connHeader, connBody              winRect
	connBtn                           winRect
	storeHeader                       winRect
	langLabel, langCombo, langHint    winRect
	pathLabel, pathValue              winRect
	openConfigBtn, checkUpdateBtn     winRect
	autoStartChk                      winRect
	storeTip                          winRect
}

func (a *guiApp) sidebarW() int { return a.sc(208) }
func (a *guiApp) headerH() int  { return a.sc(76) }
func (a *guiApp) statusH() int  { return a.sc(30) }

func nonEmptyRect(r winRect) bool {
	return r.Right > r.Left && r.Bottom > r.Top
}

// splitTwoBoxes 在 [left, right] 内从左到右放两个块，严格保证 w1+gap+w2 <= 可用宽度时不越界、不重叠。
func splitTwoBoxes(left, right, gap, w1, w2 int) (winRect, winRect) {
	avail := right - left - gap
	if avail < 0 {
		avail = 0
	}
	if w1 < 0 {
		w1 = 0
	}
	if w2 < 0 {
		w2 = 0
	}
	if w1+w2 > avail {
		sum := w1 + w2
		if sum <= 0 {
			w1 = avail / 2
		} else {
			w1 = avail * w1 / sum
		}
		w2 = avail - w1
	}
	r1 := winRect{Left: int32(left), Right: int32(left + w1)}
	r2 := winRect{Left: int32(left + w1 + gap), Right: int32(left + w1 + gap + w2)}
	return r1, r2
}

func (a *guiApp) rightAlignedPair(left, right, gap, prefLW, prefRW, top, h int) (winRect, winRect) {
	lr, rr := splitTwoBoxes(left, right, gap, prefLW, prefRW)
	lw, rw := rectW(lr), rectW(rr)
	// 右对齐：两块整体靠右贴齐 right，若未占满则左侧留白。
	used := lw + gap + rw
	if used > right-left {
		used = maxInt(0, right-left)
	}
	start := right - used
	outL := rectWH(start, top, lw, h)
	outR := rectWH(start+lw+gap, top, rw, h)
	return outL, outR
}

func (a *guiApp) toolbarSearchAndCombo(left, right, top int) (winRect, winRect) {
	gap := a.sc(10)
	avail := right - left - gap
	if avail < 0 {
		avail = 0
	}
	comboW := clampInt(avail*34/100, minInt(a.sc(108), avail), minInt(a.sc(170), avail))
	searchW := avail - comboW
	if searchW < a.sc(80) {
		searchW = avail * 62 / 100
		comboW = avail - searchW
	}
	boxH := a.sc(36)
	r1 := rectWH(left, top, searchW, boxH)
	r2 := rectWH(left+searchW+gap, top, comboW, boxH)
	return r1, r2
}

func (a *guiApp) overviewGeo(w, h int) overviewLayout {
	var g overviewLayout
	m, gap := a.sc(16), a.sc(14)
	kpiH := a.sc(114)
	availW := w - 2*m - 2*gap
	if availW < 3 {
		availW = 3
	}
	kpiW := availW / 3
	for i := 0; i < 3; i++ {
		left := m + i*(kpiW+gap)
		right := left + kpiW
		if i == 2 {
			right = w - m
		}
		g.kpis[i] = rectWH(left, m, right-left, kpiH)
	}
	row2Top := m + kpiH + gap
	row2Bot := h - m
	innerW := w - 2*m - gap
	if innerW < 0 {
		innerW = 0
	}
	leftW := innerW * 60 / 100
	minRight := minInt(a.sc(220), innerW/3)
	if innerW >= a.sc(360) && innerW-leftW < minRight {
		leftW = innerW - minRight
	}
	if leftW < 0 {
		leftW = 0
	}
	g.subCard = rectWH(m, row2Top, leftW, row2Bot-row2Top)
	g.msgCard = rectWH(m+leftW+gap, row2Top, innerW-leftW, row2Bot-row2Top)

	btnW, btnH := a.sc(92), a.sc(28)
	if i18n.Current() == i18n.LangEN {
		btnW = a.sc(116)
	}
	g.allSubsBtn = rectWH(int(g.subCard.Right)-a.sc(14)-btnW, int(g.subCard.Top)+a.sc(11), btnW, btnH)
	g.allHistBtn = rectWH(int(g.msgCard.Right)-a.sc(14)-btnW, int(g.msgCard.Top)+a.sc(11), btnW, btnH)
	g.subList = winRect{Left: g.subCard.Left + int32(a.sc(10)), Top: g.subCard.Top + int32(a.sc(48)), Right: g.subCard.Right - int32(a.sc(10)), Bottom: g.subCard.Bottom - int32(a.sc(12))}
	g.msgList = winRect{Left: g.msgCard.Left + int32(a.sc(10)), Top: g.msgCard.Top + int32(a.sc(48)), Right: g.msgCard.Right - int32(a.sc(10)), Bottom: g.msgCard.Bottom - int32(a.sc(12))}
	return g
}

func (a *guiApp) messagesGeo(w, h int) messagesLayout {
	var g messagesLayout
	m, gap := a.sc(16), a.sc(12)
	g.toolbar = rectWH(m, m, w-2*m, a.sc(60))
	tbLeft, tbRight := int(g.toolbar.Left)+a.sc(14), int(g.toolbar.Right)-a.sc(14)
	tbTop := int(g.toolbar.Top) + a.sc(12)

	availBar := maxInt(0, tbRight-tbLeft)
	maxClearW := a.sc(96)
	if i18n.Current() == i18n.LangEN {
		maxClearW = a.sc(116)
	}
	clearW := clampInt(availBar/5, minInt(a.sc(76), availBar/2), minInt(maxClearW, availBar))
	g.clearBtn = rectWH(tbRight-clearW, tbTop, clearW, a.sc(36))
	leftEnd := int(g.clearBtn.Left) - a.sc(12)
	g.searchOuter, g.comboOuter = a.toolbarSearchAndCombo(tbLeft, leftEnd, tbTop)
	countLeft := int(g.comboOuter.Right) + a.sc(10)
	countRight := int(g.clearBtn.Left) - a.sc(8)
	if countRight-countLeft >= a.sc(48) {
		g.countRect = rectWH(countLeft, tbTop, countRight-countLeft, a.sc(36))
	}

	bodyTop := int(g.toolbar.Bottom) + a.sc(12)
	bodyBot := h - m
	innerW := w - 2*m - gap
	if innerW < 0 {
		innerW = 0
	}
	leftW := innerW * 60 / 100
	minDetail := minInt(a.sc(228), innerW/2)
	if innerW >= a.sc(360) && innerW-leftW < minDetail {
		leftW = innerW - minDetail
	}
	g.listCard = rectWH(m, bodyTop, leftW, bodyBot-bodyTop)
	g.detailCard = rectWH(m+leftW+gap, bodyTop, innerW-leftW, bodyBot-bodyTop)
	lcW := rectW(g.listCard)
	titleW := minInt(a.sc(110), maxInt(0, lcW-a.sc(36)))
	g.listTitle = rectWH(int(g.listCard.Left)+a.sc(18), int(g.listCard.Top)+a.sc(10), titleW, a.sc(28))
	lhLeft := int(g.listTitle.Right) + a.sc(10)
	lhRight := int(g.listCard.Right) - a.sc(18)
	if lhRight-lhLeft >= a.sc(60) {
		g.listHint = rectWH(lhLeft, int(g.listTitle.Top), lhRight-lhLeft, rectH(g.listTitle))
	}
	g.histList = winRect{Left: g.listCard.Left + int32(a.sc(10)), Top: g.listCard.Top + int32(a.sc(46)), Right: g.listCard.Right - int32(a.sc(10)), Bottom: g.listCard.Bottom - int32(a.sc(12))}
	if rectH(g.histList) < 0 {
		g.histList.Bottom = g.histList.Top
	}

	dc := g.detailCard
	dl, dr := int(dc.Left)+a.sc(16), int(dc.Right)-a.sc(16)
	dw := maxInt(0, dr-dl)
	btnH := a.sc(34)
	btnTop := int(dc.Bottom) - a.sc(12) - btnH
	g.copyBtn, g.openBtn = a.rightAlignedPair(dl, dr, a.sc(8), a.sc(96), a.sc(110), btnTop, btnH)

	availBeforeBtns := btnTop - int(dc.Top)
	g.detailTitle = rectWH(dl, int(dc.Top)+a.sc(12), dw, a.sc(28))
	switch {
	case availBeforeBtns >= a.sc(250):
		g.detailMeta = rectWH(dl, int(dc.Top)+a.sc(42), dw, a.sc(20))
		g.detailSub = rectWH(dl, int(dc.Top)+a.sc(62), dw, a.sc(20))
		g.detailServer = rectWH(dl, int(dc.Top)+a.sc(82), dw, a.sc(20))
		g.dividerY = int(dc.Top) + a.sc(108)
	case availBeforeBtns >= a.sc(195):
		g.detailMeta = rectWH(dl, int(dc.Top)+a.sc(42), dw, a.sc(20))
		g.detailSub = rectWH(dl, int(dc.Top)+a.sc(62), dw, a.sc(20))
		g.dividerY = int(dc.Top) + a.sc(88)
	default:
		g.detailMeta = rectWH(dl, int(dc.Top)+a.sc(42), dw, a.sc(20))
		g.dividerY = int(dc.Top) + a.sc(68)
	}
	bodyTopY := g.dividerY + a.sc(10)
	linkZoneTop := btnTop - a.sc(26)
	bodyLeft, bodyRight := int(dc.Left)+a.sc(14), int(dc.Right)-a.sc(14)
	if linkZoneTop-bodyTopY >= a.sc(42) {
		g.linkHint = rectWH(dl, linkZoneTop, dw, a.sc(20))
		g.bodyEdit = winRect{Left: int32(bodyLeft), Top: int32(bodyTopY), Right: int32(bodyRight), Bottom: int32(linkZoneTop - a.sc(6))}
	} else {
		g.bodyEdit = winRect{Left: int32(bodyLeft), Top: int32(bodyTopY), Right: int32(bodyRight), Bottom: int32(btnTop - a.sc(6))}
	}
	if rectH(g.bodyEdit) < 8 || rectW(g.bodyEdit) < 8 {
		g.bodyEdit = winRect{}
	}
	return g
}

func (a *guiApp) subsGeo(w, h int) subsLayout {
	var g subsLayout
	m := a.sc(16)
	g.toolbar = rectWH(m, m, w-2*m, a.sc(60))
	tbLeft, tbRight := int(g.toolbar.Left)+a.sc(14), int(g.toolbar.Right)-a.sc(14)
	tbTop := int(g.toolbar.Top) + a.sc(12)
	tw := maxInt(0, tbRight-tbLeft)

	newW, reW, bGap := a.sc(126), a.sc(100), a.sc(8)
	if i18n.Current() == i18n.LangEN {
		newW, reW = a.sc(164), a.sc(128)
	}
	maxRightW := tw * 50 / 100
	if reW+newW+bGap > maxRightW {
		availR := maxInt(0, maxRightW-bGap)
		reW = availR * 44 / 100
		newW = availR - reW
	}
	g.reconnectBtn, g.newBtn = a.rightAlignedPair(tbLeft, tbRight, bGap, reW, newW, tbTop, a.sc(36))
	// rightAlignedPair 右对齐且宽度不超过预算，保证左侧留出 >= 50% 工具栏宽度。
	leftEnd := int(g.reconnectBtn.Left) - a.sc(12)
	g.searchOuter, g.comboOuter = a.toolbarSearchAndCombo(tbLeft, leftEnd, tbTop)

	lcTop := int(g.toolbar.Bottom) + a.sc(12)
	g.listCard = rectWH(m, lcTop, w-2*m, h-m-lcTop)
	lc := g.listCard
	g.subList = winRect{Left: lc.Left + int32(a.sc(10)), Top: lc.Top + int32(a.sc(46)), Right: lc.Right - int32(a.sc(10)), Bottom: lc.Bottom - int32(a.sc(64))}
	if rectH(g.subList) < 0 {
		g.subList.Bottom = g.subList.Top
	}
	lcW := rectW(lc)
	titleW := minInt(a.sc(110), maxInt(0, lcW-a.sc(36)))
	g.listTitle = rectWH(int(lc.Left)+a.sc(18), int(lc.Top)+a.sc(10), titleW, a.sc(28))
	lcLeftCount := maxInt(int(g.listTitle.Right)+a.sc(8), int(lc.Right)-a.sc(18)-a.sc(260))
	lcRightCount := int(lc.Right) - a.sc(18)
	if lcRightCount-lcLeftCount >= a.sc(40) {
		g.listCount = rectWH(lcLeftCount, int(g.listTitle.Top), lcRightCount-lcLeftCount, rectH(g.listTitle))
	}

	g.dividerY = int(lc.Bottom) - a.sc(56)
	by := int(lc.Bottom) - a.sc(45)
	barH := a.sc(34)
	barLeft := int(lc.Left) + a.sc(16)
	barRight := int(lc.Right) - a.sc(16)
	bBudget := maxInt(0, (barRight-barLeft)*62/100)
	eW, tW, dW := a.sc(84), a.sc(100), a.sc(84)
	gaps := 2 * a.sc(8)
	if eW+tW+dW+gaps > bBudget {
		availB := maxInt(0, bBudget-gaps)
		eW = availB * 26 / 100
		tW = availB * 34 / 100
		dW = availB - eW - tW
	}
	x := barLeft
	g.editBtn = rectWH(x, by, eW, barH)
	x += eW + a.sc(8)
	g.toggleBtn = rectWH(x, by, tW, barH)
	x += tW + a.sc(8)
	g.deleteBtn = rectWH(x, by, dW, barH)

	sumLeft := int(g.deleteBtn.Right) + a.sc(12)
	if barRight-sumLeft >= a.sc(60) {
		g.summaryRect = rectWH(sumLeft, by, barRight-sumLeft, barH)
	}
	return g
}

func (a *guiApp) editorGeo(w, h int) editorLayout {
	var g editorLayout
	m := a.sc(16)
	g.backBtn = rectWH(m, a.sc(14), a.sc(126), a.sc(34))
	g.backNote = rectWH(int(g.backBtn.Right)+a.sc(14), int(g.backBtn.Top), maxInt(0, w-m-int(g.backBtn.Right)-a.sc(24)), a.sc(34))
	fcTop := a.sc(58)
	g.formCard = rectWH(m, fcTop, w-2*m, h-m-fcTop)
	fc := g.formCard

	pad, colGap := a.sc(24), a.sc(20)
	boxH := a.sc(36)
	btnH := a.sc(36)
	innerW := maxInt(2, rectW(fc)-2*pad)
	colW := maxInt(1, (innerW-colGap)/2)
	lx := int(fc.Left) + pad
	rx := lx + colW + colGap

	saveTop := int(fc.Bottom) - a.sc(12) - btnH
	g.cancelBtn, g.saveBtn = a.rightAlignedPair(lx, int(fc.Right)-pad, a.sc(10), a.sc(88), a.sc(126), saveTop, btnH)

	fcH := rectH(fc)
	topY := int(fc.Top)

	setBoxes := func(t1, l1h, t2, l2h int) {
		g.nameOuter = rectWH(lx, t1, colW, boxH)
		g.topicOuter = rectWH(rx, t1, colW, boxH)
		g.serverOuter = rectWH(lx, t2, colW, boxH)
		g.tokenOuter = rectWH(rx, t2, colW, boxH)
		g.nameLbl = rectWH(lx, t1-l1h-a.sc(2), colW, l1h)
		g.topicLbl = rectWH(rx, t1-l1h-a.sc(2), colW, l1h)
		g.serverLbl = rectWH(lx, t2-l2h-a.sc(2), colW, l2h)
		g.tokenLbl = rectWH(rx, t2-l2h-a.sc(2), colW, l2h)
	}

	switch {
	case fcH >= a.sc(402):
		g.sec1Header = rectWH(lx, topY+a.sc(16), innerW, a.sc(24))
		setBoxes(topY+a.sc(72), a.sc(20), topY+a.sc(146), a.sc(20))
		g.hintSrv = rectWH(lx, int(g.serverOuter.Bottom)+a.sc(2), colW, a.sc(18))
		g.hintTok = rectWH(rx, int(g.tokenOuter.Bottom)+a.sc(2), colW, a.sc(18))
		g.sec2Header = rectWH(lx, topY+a.sc(214), innerW, a.sc(24))
		g.chkEnabledRect = rectWH(lx, topY+a.sc(246), a.sc(112), a.sc(24))
		g.chkMuteRect = rectWH(lx, topY+a.sc(276), a.sc(112), a.sc(24))
		g.msgBanner = rectWH(lx, topY+a.sc(310), innerW, a.sc(30))

	case fcH >= a.sc(286):
		boxH = a.sc(34)
		g.sec1Header = rectWH(lx, topY+a.sc(10), innerW, a.sc(22))
		setBoxes(topY+a.sc(54), a.sc(18), topY+a.sc(112), a.sc(18))
		g.sec2Header = rectWH(lx, topY+a.sc(154), innerW, a.sc(22))
		g.chkEnabledRect = rectWH(lx, topY+a.sc(180), a.sc(112), a.sc(22))
		g.chkMuteRect = rectWH(lx, topY+a.sc(206), a.sc(112), a.sc(22))
		bannerBottom := int(g.saveBtn.Top) - a.sc(6)
		bannerTop := topY + a.sc(234)
		if bannerBottom-bannerTop >= a.sc(22) {
			bh := minInt(a.sc(28), bannerBottom-bannerTop)
			g.msgBanner = rectWH(lx, bannerBottom-bh, innerW, bh)
		}

	default:
		g.inlineLabels = true
		pad = a.sc(16)
		colGap = a.sc(16)
		innerW = maxInt(2, rectW(fc)-2*pad)
		colW = maxInt(1, (innerW-colGap)/2)
		lx = int(fc.Left) + pad
		rx = lx + colW + colGap
		labelW := clampInt(a.sc(62), 0, maxInt(0, colW-a.sc(8)))
		startY := topY + a.sc(6)
		endY := int(g.saveBtn.Top) - a.sc(6)
		availH := endY - startY
		if availH < 12 {
			availH = 12
		}
		bandH := maxInt(4, availH/3)
		bandSpan := func(b, maxContentH int) (int, int) {
			bt := startY + b*bandH
			bb := bt + bandH - a.sc(3)
			span := bb - bt
			ch := minInt(maxContentH, maxInt(2, span))
			top := (bt + bb - ch) / 2
			return top, top + ch
		}
		r1t, r1b := bandSpan(0, a.sc(34))
		r2t, r2b := bandSpan(1, a.sc(34))
		r3t, r3b := bandSpan(2, a.sc(24))

		lblW := maxInt(0, labelW-a.sc(6))
		g.nameOuter = winRect{Left: int32(lx + labelW), Top: int32(r1t), Right: int32(lx + colW), Bottom: int32(r1b)}
		g.topicOuter = winRect{Left: int32(rx + labelW), Top: int32(r1t), Right: int32(rx + colW), Bottom: int32(r1b)}
		g.nameLbl = rectWH(lx, r1t, lblW, r1b-r1t)
		g.topicLbl = rectWH(rx, r1t, lblW, r1b-r1t)
		g.serverOuter = winRect{Left: int32(lx + labelW), Top: int32(r2t), Right: int32(lx + colW), Bottom: int32(r2b)}
		g.tokenOuter = winRect{Left: int32(rx + labelW), Top: int32(r2t), Right: int32(rx + colW), Bottom: int32(r2b)}
		g.serverLbl = rectWH(lx, r2t, lblW, r2b-r2t)
		g.tokenLbl = rectWH(rx, r2t, lblW, r2b-r2t)

		c1, c2 := splitTwoBoxes(lx, int(fc.Right)-pad, a.sc(12), a.sc(112), a.sc(100))
		g.chkEnabledRect = winRect{Left: c1.Left, Top: int32(r3t), Right: c1.Right, Bottom: int32(r3b)}
		g.chkMuteRect = winRect{Left: c2.Left, Top: int32(r3t), Right: c2.Right, Bottom: int32(r3b)}
	}

	g.nameEdit = a.centeredEditRect(g.nameOuter)
	g.topicEdit = a.centeredEditRect(g.topicOuter)
	g.serverEdit = a.centeredEditRect(g.serverOuter)
	tokenH := rectH(g.tokenOuter)
	tokenPadV := minInt(a.sc(4), maxInt(0, (tokenH-4)/2))
	tw := clampInt(a.sc(56), minInt(a.sc(38), rectW(g.tokenOuter)/3), maxInt(0, rectW(g.tokenOuter)/4))
	g.tokenBtn = rectWH(int(g.tokenOuter.Right)-tw-a.sc(4), int(g.tokenOuter.Top)+tokenPadV, tw, maxInt(0, tokenH-2*tokenPadV))
	g.tokenEdit = a.centeredEditRect(g.tokenOuter)
	g.tokenEdit.Right = g.tokenBtn.Left - int32(a.sc(4))
	if rectW(g.tokenEdit) < 2 || rectH(g.tokenEdit) < 2 {
		g.tokenEdit = winRect{}
	}

	descLeft := int(g.chkEnabledRect.Right) + a.sc(12)
	descW := (int(fc.Right) - pad) - descLeft
	if descW >= a.sc(120) && !g.inlineLabels {
		g.chkEnabledDesc = rectWH(descLeft, int(g.chkEnabledRect.Top), descW, rectH(g.chkEnabledRect))
		g.chkMuteDesc = rectWH(descLeft, int(g.chkMuteRect.Top), descW, rectH(g.chkMuteRect))
	}
	return g
}

func (a *guiApp) settingsGeo(w, h int) settingsLayout {
	var g settingsLayout
	m, gap := a.sc(16), a.sc(14)
	innerW := maxInt(0, w-2*m-gap)
	w1 := innerW / 2
	w2 := innerW - w1

	availStack := maxInt(0, h-2*m-gap)
	topCardH := availStack * 44 / 100
	if topCardH > a.sc(196) {
		topCardH = a.sc(196)
	}
	g.notifyCard = rectWH(m, m, w1, topCardH)
	g.connCard = rectWH(m+w1+gap, m, w2, topCardH)

	btnH := a.sc(34)
	nbL, nbR := int(g.notifyCard.Left)+a.sc(18), int(g.notifyCard.Right)-a.sc(18)
	ntBtnTop := int(g.notifyCard.Bottom) - a.sc(12) - btnH
	testW, settingsW := a.sc(120), a.sc(132)
	if i18n.Current() == i18n.LangEN {
		testW, settingsW = a.sc(156), a.sc(176)
	}
	g.testBtn, g.settingsBtn = a.rightAlignedPair(nbL, nbR, a.sc(10), testW, settingsW, ntBtnTop, btnH)
	g.notifyHeader = rectWH(nbL, int(g.notifyCard.Top)+a.sc(12), maxInt(0, nbR-nbL), a.sc(22))
	nBodyTop := int(g.notifyHeader.Bottom) + a.sc(6)
	nBodyBot := int(g.testBtn.Top) - a.sc(8)
	if nBodyBot-nBodyTop >= a.sc(18) {
		g.notifyBody = rectWH(nbL, nBodyTop, maxInt(0, nbR-nbL), nBodyBot-nBodyTop)
	}

	cnL, cnR := int(g.connCard.Left)+a.sc(18), int(g.connCard.Right)-a.sc(18)
	cnBtnTop := int(g.connCard.Bottom) - a.sc(12) - btnH
	connPref := a.sc(132)
	if i18n.Current() == i18n.LangEN {
		connPref = a.sc(144)
	}
	connW := minInt(connPref, maxInt(0, cnR-cnL))
	g.connBtn = rectWH(cnL, cnBtnTop, connW, btnH)
	g.connHeader = rectWH(cnL, int(g.connCard.Top)+a.sc(12), maxInt(0, cnR-cnL), a.sc(22))
	cBodyTop := int(g.connHeader.Bottom) + a.sc(6)
	cBodyBot := int(g.connBtn.Top) - a.sc(8)
	if cBodyBot-cBodyTop >= a.sc(18) {
		g.connBody = rectWH(cnL, cBodyTop, maxInt(0, cnR-cnL), cBodyBot-cBodyTop)
	}

	scTop := int(g.notifyCard.Bottom) + gap
	scBot := h - m
	g.storageCard = rectWH(m, scTop, w-2*m, scBot-scTop)
	sc := g.storageCard
	sl, sr := int(sc.Left)+a.sc(18), int(sc.Right)-a.sc(18)
	sw := maxInt(0, sr-sl)
	g.storeHeader = rectWH(sl, int(sc.Top)+a.sc(12), sw, a.sc(22))

	stBtnTop := int(sc.Bottom) - a.sc(12) - btnH
	btnGap := a.sc(8)
	updW := a.sc(112)
	updLeft := maxInt(sl, sr-updW)
	g.checkUpdateBtn = rectWH(updLeft, stBtnTop, maxInt(0, sr-updLeft), btnH)

	chkPref := a.sc(128)
	if i18n.Current() == i18n.LangEN {
		chkPref = a.sc(152)
	}
	chkW := minInt(chkPref, maxInt(0, sr-sl))
	chkH := a.sc(22)
	chkTop := stBtnTop + (btnH-chkH)/2
	g.autoStartChk = rectWH(sl, chkTop, chkW, chkH)

	cfgLeft := int(g.autoStartChk.Right) + btnGap
	cfgRightLimit := int(g.checkUpdateBtn.Left) - btnGap
	if cfgRightLimit-cfgLeft >= a.sc(96) {
		cw := minInt(a.sc(112), cfgRightLimit-cfgLeft)
		g.openConfigBtn = rectWH(cfgRightLimit-cw, stBtnTop, cw, btnH)
	}

	// 中部信息区自上而下依次放置：语言选择 -> 配置路径 -> 版本/更新状态。
	// 每步都检查与底部按钮栏的剩余空间，不足时自动收起次要行，保证互不重叠。
	curY := int(g.storeHeader.Bottom) + a.sc(6)
	limit := stBtnTop - a.sc(6)
	plW := minInt(a.sc(76), maxInt(0, sw/3))
	if limit-curY >= a.sc(22) {
		g.langLabel = rectWH(sl, curY, plW, a.sc(22))
		cmbLeft := int(g.langLabel.Right) + a.sc(8)
		availMid := sr - cmbLeft
		if availMid >= a.sc(60) {
			cmbW := minInt(a.sc(180), availMid)
			g.langCombo = rectWH(cmbLeft, curY, cmbW, a.sc(22))
			hintLeft := int(g.langCombo.Right) + a.sc(12)
			if sr-hintLeft >= a.sc(120) {
				g.langHint = rectWH(hintLeft, curY, sr-hintLeft, a.sc(22))
			}
			curY += a.sc(28)
		}
	}
	if limit-curY >= a.sc(22) {
		g.pathLabel = rectWH(sl, curY, plW, a.sc(22))
		pvLeft := int(g.pathLabel.Right) + a.sc(8)
		if sr-pvLeft > 0 {
			g.pathValue = rectWH(pvLeft, curY, sr-pvLeft, a.sc(22))
		}
		curY += a.sc(26)
	}
	if limit-curY >= a.sc(18) {
		g.storeTip = rectWH(sl, curY, sw, limit-curY)
	}
	return g
}

func (a *guiApp) place(h uintptr, r winRect) {
	if h == 0 {
		return
	}
	w, ht := rectW(r), rectH(r)
	if w < 0 {
		w = 0
	}
	if ht < 0 {
		ht = 0
	}
	if a.placedRects != nil {
		if prev, ok := a.placedRects[h]; ok && rectW(prev) == w && rectH(prev) == ht && prev.Left == r.Left && prev.Top == r.Top {
			return
		}
	}
	// swpNoCopyBits 禁止系统把旧像素块直接拷贝到新位置，避免自绘边框/文字在缩放拖动时残留拉伸。
	flags := uintptr(swpNoZOrder | swpNoActivate | swpNoCopyBits)
	if a.hdwp != 0 {
		res, _, _ := pDeferWindowPos.Call(a.hdwp, h, 0, uintptr(int64(r.Left)), uintptr(int64(r.Top)), uintptr(w), uintptr(ht), flags)
		if res != 0 {
			a.hdwp = res
			if a.placedRects != nil {
				a.placedRects[h] = r
			}
			pInvalidateRect.Call(h, 0, 0)
			return
		}
	}
	pSetWindowPos.Call(h, 0, uintptr(int64(r.Left)), uintptr(int64(r.Top)), uintptr(w), uintptr(ht), flags)
	if a.placedRects != nil {
		a.placedRects[h] = r
	}
	pInvalidateRect.Call(h, 0, 0)
}

func (a *guiApp) placeCombo(h uintptr, outer winRect) {
	// 自绘下拉控件高度与输入框外框完全一致；下拉列表在独立弹出窗口中绘制，不改变本体尺寸。
	a.place(h, outer)
}

func (a *guiApp) layout() {
	if a.hwnd == 0 || a.inLayout {
		return
	}
	var rc winRect
	pGetClientRect.Call(a.hwnd, uintptr(unsafe.Pointer(&rc)))
	w, h := int(rc.Right), int(rc.Bottom)
	if w <= 0 || h <= 0 {
		return
	}
	a.inLayout = true
	defer func() { a.inLayout = false }()

	sw := a.sidebarW()
	navX, navW, navH := a.sc(12), sw-a.sc(24), a.sc(40)
	contentX, contentY := sw, a.headerH()
	contentW, contentH := w-sw, h-a.headerH()-a.statusH()
	if contentW < 1 {
		contentW = 1
	}
	if contentH < 1 {
		contentH = 1
	}

	hdwp, _, _ := pBeginDeferWindowPos.Call(16)
	a.hdwp = hdwp
	a.place(a.navOverview, rectWH(navX, a.sc(122), navW, navH))
	a.place(a.navMessages, rectWH(navX, a.sc(168), navW, navH))
	a.place(a.navSubs, rectWH(navX, a.sc(214), navW, navH))
	a.place(a.navSettings, rectWH(navX, a.sc(290), navW, navH))
	for _, ph := range a.pageHwnds {
		a.place(ph, rectWH(contentX, contentY, contentW, contentH))
	}
	if a.hdwp != 0 {
		pEndDeferWindowPos.Call(a.hdwp)
		a.hdwp = 0
	}

	// 第二个批次一次性提交当前可见页面的所有子控件位置，最后再调整当前页列表列宽。
	hdwp2, _, _ := pBeginDeferWindowPos.Call(32)
	a.hdwp = hdwp2
	a.layoutPage(a.currentPage, a.pageHwnds[a.currentPage])
	if a.hdwp != 0 {
		pEndDeferWindowPos.Call(a.hdwp)
		a.hdwp = 0
	}
	a.fitPageLists(a.currentPage)
	pInvalidateRect.Call(a.hwnd, 0, 0)
	if ph := a.pageHwnds[a.currentPage]; ph != 0 {
		pInvalidateRect.Call(ph, 0, 0)
	}
}

func (a *guiApp) layoutPageByHwnd(hwnd uintptr) {
	if kind, ok := a.pageKinds[hwnd]; ok {
		a.layoutPage(kind, hwnd)
		a.fitPageLists(kind)
	}
}

func (a *guiApp) fitPageLists(kind pageID) {
	switch kind {
	case pageOverview:
		a.fitListColumns(a.ovSubList)
		a.fitListColumns(a.ovHistList)
	case pageMessages:
		a.fitListColumns(a.histList)
	case pageSubs:
		a.fitListColumns(a.subList)
	}
}

func (a *guiApp) layoutPage(kind pageID, hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	var rc winRect
	pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	w, h := int(rc.Right), int(rc.Bottom)
	if w < 16 || h < 16 {
		return
	}

	switch kind {
	case pageOverview:
		g := a.overviewGeo(w, h)
		a.place(a.ovAllSubsBtn, g.allSubsBtn)
		a.place(a.ovAllHistBtn, g.allHistBtn)
		a.place(a.ovSubList, g.subList)
		a.place(a.ovHistList, g.msgList)
		a.place(a.lblOvSubEmpty, g.subList)
		a.place(a.lblOvHistEmpty, g.msgList)

	case pageMessages:
		g := a.messagesGeo(w, h)
		a.place(a.editHistSearch, a.centeredEditRect(g.searchOuter))
		a.placeCombo(a.cmbHistSub, g.comboOuter)
		a.place(a.btnClearHist, g.clearBtn)
		a.place(a.histList, g.histList)
		a.place(a.lblHistEmpty, g.histList)
		a.place(a.editDetailBody, g.bodyEdit)
		a.place(a.btnCopyMsg, g.copyBtn)
		a.place(a.btnOpenURL, g.openBtn)

	case pageSubs:
		g := a.subsGeo(w, h)
		a.place(a.editSubSearch, a.centeredEditRect(g.searchOuter))
		a.placeCombo(a.cmbSubFilter, g.comboOuter)
		a.place(a.btnNewSub, g.newBtn)
		a.place(a.btnReconnect, g.reconnectBtn)
		a.place(a.subList, g.subList)
		a.place(a.lblSubEmpty, g.subList)
		a.place(a.btnEditSub, g.editBtn)
		a.place(a.btnToggleSub, g.toggleBtn)
		a.place(a.btnDeleteSub, g.deleteBtn)

	case pageEditor:
		g := a.editorGeo(w, h)
		a.place(a.btnBackSubs, g.backBtn)
		a.place(a.editName, g.nameEdit)
		a.place(a.editTopic, g.topicEdit)
		a.place(a.editServer, g.serverEdit)
		a.place(a.editToken, g.tokenEdit)
		a.place(a.btnToggleToken, g.tokenBtn)
		a.place(a.chkEnabled, g.chkEnabledRect)
		a.place(a.chkMute, g.chkMuteRect)
		a.place(a.btnSaveEditor, g.saveBtn)
		a.place(a.btnCancelEdit, g.cancelBtn)

	case pageSettings:
		g := a.settingsGeo(w, h)
		a.place(a.btnTest, g.testBtn)
		a.place(a.btnSettings, g.settingsBtn)
		a.place(a.btnConnReconnect, g.connBtn)
		a.place(a.btnOpenConfig, g.openConfigBtn)
		a.place(a.btnCheckUpdate, g.checkUpdateBtn)
		a.place(a.chkAutoStart, g.autoStartChk)
		a.placeCombo(a.cmbLanguage, g.langCombo)
	}
	pInvalidateRect.Call(hwnd, 0, 0)
}

// centeredEditRect 计算单行 Edit 控件在自绘圆角外框内的放置矩形。
// Windows 原生单行 Edit 的文字不是按自身窗口高度垂直居中，而是从窗口顶部固定偏移处绘制
// （96DPI、13px 微软雅黑字体下墨迹中心距 Edit 顶部约 10px）；若把高大的 Edit 窗口居中，文字就会明显偏上。
// 这里让 Edit 高度贴合字体行高（约 20px），并按墨迹偏移定位顶边，使实际输入文字在外框内垂直居中。
func (a *guiApp) centeredEditRect(outer winRect) winRect {
	ow, oh := rectW(outer), rectH(outer)
	if ow < 8 || oh < 8 {
		return winRect{}
	}
	left := int(outer.Left) + a.sc(10)
	right := int(outer.Right) - a.sc(10)
	if right-left < 4 {
		left = int(outer.Left) + a.sc(4)
		right = int(outer.Right) - a.sc(4)
	}
	if right-left < 4 {
		return winRect{}
	}
	editH := minInt(a.sc(20), maxInt(4, oh-a.sc(6)))
	outerCenterY := (int(outer.Top) + int(outer.Bottom)) / 2
	top := outerCenterY - a.sc(10)
	minTop := int(outer.Top) + a.sc(2)
	maxTop := int(outer.Bottom) - a.sc(2) - editH
	if maxTop < minTop {
		maxTop = minTop
	}
	top = clampInt(top, minTop, maxTop)
	return rectWH(left, top, right-left, editH)
}

// ---------------- 主框架与各页面绘制 ----------------

func (a *guiApp) drawCard(hdc uintptr, r winRect) {
	if !nonEmptyRect(r) {
		return
	}
	fillRoundRect(hdc, r, a.sc(11), colorCardBg, colorBorder)
}

func (a *guiApp) drawInputBox(hdc uintptr, outer winRect, focused bool) {
	if !nonEmptyRect(outer) {
		return
	}
	border := colorBorderStrong
	if focused {
		border = colorAccent
	}
	fillRoundRect(hdc, outer, a.sc(7), colorCardBg, border)
}

func (a *guiApp) drawSectionHeader(hdc uintptr, r winRect, title string) {
	if !nonEmptyRect(r) {
		return
	}
	barH := minInt(a.sc(15), rectH(r))
	cy := int(r.Top+r.Bottom) / 2
	fillRoundRect(hdc, rectWH(int(r.Left), cy-barH/2, a.sc(3), barH), a.sc(2), colorAccent, noBorder)
	txt := winRect{Left: r.Left + int32(a.sc(10)), Top: r.Top, Right: r.Right, Bottom: r.Bottom}
	drawText(hdc, title, txt, colorText, a.fontBold, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
}

func (a *guiApp) paintMain() {
	if a.hwnd == 0 {
		return
	}
	pb := beginBufferedPaint(a.hwnd)
	defer pb.end(a.hwnd)
	mem := pb.mem
	w, h := pb.w, pb.h
	sw, hh, stH := a.sidebarW(), a.headerH(), a.statusH()

	fillRectColor(mem, rectWH(0, 0, w, h), colorContentBg)
	fillRectColor(mem, rectWH(0, 0, sw, h), colorSidebarBg)
	fillRectColor(mem, rectWH(sw, 0, w-sw, hh), colorCardBg)
	fillRectColor(mem, rectWH(sw, h-stH, w-sw, stH), colorCardBg)
	drawHLine(mem, sw, w, hh-1, colorBorder)
	drawHLine(mem, sw, w, h-stH, colorBorder)
	fillRectColor(mem, rectWH(sw-1, 0, 1, h), colorBorder)

	if h >= a.sc(100) {
		a.drawSVGIcon(mem, "app-logo", a.sc(20), a.sc(22), a.sc(38), a.sc(38), colorCardBg)
	}
	drawText(mem, "ntfy-tray", rectWH(a.sc(66), a.sc(18), maxInt(0, sw-a.sc(76)), a.sc(30)), colorCardBg, a.fontBrand, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
	drawText(mem, i18n.T("app.subtitle"), rectWH(a.sc(66), a.sc(46), maxInt(0, sw-a.sc(76)), a.sc(20)), rgbColor(139, 170, 150), a.fontSmall, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
	drawText(mem, i18n.T("sidebar.workspace"), rectWH(a.sc(22), a.sc(96), sw-a.sc(40), a.sc(20)), colorSidebarMuted, a.fontSmall, dtLeft|dtVCenter|dtSingleLine)
	drawText(mem, i18n.T("sidebar.preferences"), rectWH(a.sc(22), a.sc(264), sw-a.sc(40), a.sc(20)), colorSidebarMuted, a.fontSmall, dtLeft|dtVCenter|dtSingleLine)

	// 侧栏底部状态卡与“设置”按钮保持至少 20px 间距，紧凑高度下自动隐藏。
	cardTop := h - stH - a.sc(106)
	if cardTop >= a.sc(290+40+20) {
		card := rectWH(a.sc(14), cardTop, sw-a.sc(28), a.sc(90))
		fillRoundRect(mem, card, a.sc(10), colorSidebarCardBg, rgbColor(38, 68, 52))
		fillCircle(mem, int(card.Left)+a.sc(20), int(card.Top)+a.sc(24), a.sc(4), colorAccentBright)
		drawText(mem, i18n.T("sidebar.service_running"), rectWH(int(card.Left)+a.sc(32), int(card.Top)+a.sc(12), rectW(card)-a.sc(44), a.sc(24)), colorCardBg, a.fontBold, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
		drawText(mem, i18n.Tf("sidebar.subs_connected", a.statConn, a.statEnabled), rectWH(int(card.Left)+a.sc(16), int(card.Top)+a.sc(38), rectW(card)-a.sc(28), a.sc(20)), colorSidebarText, a.fontSmall, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
		drawText(mem, i18n.T("sidebar.bg_hint"), rectWH(int(card.Left)+a.sc(16), int(card.Top)+a.sc(60), rectW(card)-a.sc(28), a.sc(20)), colorSidebarMuted, a.fontSmall, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
	}

	title, subtitle := "", ""
	switch a.currentPage {
	case pageOverview:
		title, subtitle = i18n.T("header.overview.title"), i18n.T("header.overview.sub")
	case pageMessages:
		title, subtitle = i18n.T("header.messages.title"), i18n.T("header.messages.sub")
	case pageSubs:
		title, subtitle = i18n.T("header.subs.title"), i18n.T("header.subs.sub")
	case pageEditor:
		if a.editingSubID == "" {
			title = i18n.T("header.editor.new")
		} else {
			title = i18n.T("header.editor.edit")
		}
		subtitle = i18n.T("header.editor.sub")
	case pageSettings:
		title, subtitle = i18n.T("header.settings.title"), i18n.T("header.settings.sub")
	}
	pillBg, pillFg, pillDot := colorAccentSoft, colorAccentHover, colorAccent
	pillText := ""
	switch {
	case a.statEnabled > 0 && a.statConn == a.statEnabled:
		pillText = i18n.Tf("header.pill_connected", a.statConn, a.statEnabled)
	case a.statEnabled > 0:
		pillBg, pillFg, pillDot = colorAmberSoft, colorAmber, colorAmber
		pillText = i18n.Tf("header.pill_connected", a.statConn, a.statEnabled)
	default:
		pillBg, pillFg, pillDot = rgbColor(240, 244, 242), colorTextSecondary, colorTextMuted
		pillText = i18n.T("header.pill_none")
	}
	pillW := maxInt(a.sc(140), measureTextPx(mem, pillText, a.fontSmall)+a.sc(52))
	pill := rectWH(w-a.sc(26)-pillW, a.sc(23), pillW, a.sc(30))
	titleLeft := sw + a.sc(28)
	titleRight := int(pill.Left) - a.sc(16)
	if titleRight-titleLeft < a.sc(40) {
		pill = winRect{}
		titleRight = w - a.sc(24)
	}
	drawText(mem, title, rectWH(titleLeft, a.sc(12), maxInt(0, titleRight-titleLeft), a.sc(32)), colorText, a.fontTitle, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
	drawText(mem, subtitle, rectWH(titleLeft, a.sc(46), maxInt(0, titleRight-titleLeft), a.sc(20)), colorTextSecondary, a.fontSmall, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)

	if nonEmptyRect(pill) {
		fillRoundRect(mem, pill, rectH(pill)/2, pillBg, noBorder)
		cy := int(pill.Top+pill.Bottom) / 2
		fillCircle(mem, int(pill.Left)+a.sc(18), cy, a.sc(4), pillDot)
		drawText(mem, pillText, rectWH(int(pill.Left)+a.sc(30), int(pill.Top), rectW(pill)-a.sc(38), a.sc(30)), pillFg, a.fontSmall, dtLeft|dtVCenter|dtSingleLine)
	}

	statusY := h - stH
	statusDotColor := colorAccent
	if a.currentPage == pageEditor && a.formError != "" {
		statusDotColor = colorDanger
	}
	fillCircle(mem, sw+a.sc(22), statusY+stH/2, a.sc(3), statusDotColor)
	statusText := a.statusText
	if statusText == "" {
		statusText = i18n.T("status.ready")
	}
	hint := ""
	if a.currentPage == pageEditor {
		hint = i18n.T("status.esc_hint")
	}
	hintW, hintX := 0, w
	if hint != "" {
		hintW = measureTextPx(mem, hint, a.fontSmall) + a.sc(16)
		hintX = w - a.sc(16) - hintW
		if hintX < sw+a.sc(150) {
			hintW = 0
			hintX = w
		}
	}
	drawText(mem, statusText, rectWH(sw+a.sc(34), statusY, maxInt(0, hintX-sw-a.sc(34)-a.sc(10)), stH), colorTextSecondary, a.fontSmall, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
	if hintW > 0 {
		drawText(mem, hint, rectWH(hintX, statusY, hintW, stH), colorTextMuted, a.fontSmall, dtRight|dtVCenter|dtSingleLine)
	}
}

func (a *guiApp) paintPage(hwnd uintptr) {
	pb := beginBufferedPaint(hwnd)
	defer pb.end(hwnd)
	fillRectColor(pb.mem, rectWH(0, 0, pb.w, pb.h), colorContentBg)
	switch a.pageKinds[hwnd] {
	case pageOverview:
		a.paintOverview(pb.mem, pb.w, pb.h)
	case pageMessages:
		a.paintMessages(pb.mem, pb.w, pb.h)
	case pageSubs:
		a.paintSubs(pb.mem, pb.w, pb.h)
	case pageEditor:
		a.paintEditor(pb.mem, pb.w, pb.h)
	case pageSettings:
		a.paintSettings(pb.mem, pb.w, pb.h)
	}
}

func (a *guiApp) paintOverview(hdc uintptr, w, h int) {
	g := a.overviewGeo(w, h)
	a.ovKpiHist = len(a.history)
	type kpiSpec struct {
		badgeBg, badgeFg uint32
		iconName, title  string
		value, caption   string
		numColor         uint32
	}
	specs := [3]kpiSpec{
		{colorAccentSoft, colorAccent, "icon-check", i18n.T("ov.kpi.connected"), strconv.Itoa(a.statConn), i18n.Tf("ov.kpi.enabled_fmt", a.statEnabled), colorAccentHover},
		{colorBlueSoft, colorBlue, "nav-subs", i18n.T("ov.kpi.total"), strconv.Itoa(a.statTotal), i18n.Tf("ov.kpi.mute_stopped", a.statMute, a.statStopped), colorText},
		{colorPurpleSoft, colorPurple, "nav-messages", i18n.T("ov.kpi.hist"), strconv.Itoa(len(a.history)), i18n.T("ov.kpi.hist_cap"), colorText},
	}
	for i, k := range g.kpis {
		a.drawCard(hdc, k)
		s := specs[i]
		badge := rectWH(int(k.Left)+a.sc(20), int(k.Top)+a.sc(18), a.sc(32), a.sc(32))
		fillRoundRect(hdc, badge, a.sc(8), s.badgeBg, noBorder)
		iconPx := a.sc(18)
		a.drawSVGIcon(hdc, s.iconName, int(badge.Left)+(rectW(badge)-iconPx)/2, int(badge.Top)+(rectH(badge)-iconPx)/2, iconPx, iconPx, s.badgeFg)
		drawText(hdc, s.title, rectWH(int(badge.Right)+a.sc(10), int(badge.Top), maxInt(0, rectW(k)-a.sc(74)), a.sc(32)), colorTextSecondary, a.fontBold, dtLeft|dtVCenter|dtSingleLine)
		drawText(hdc, s.value, rectWH(int(k.Left)+a.sc(20), int(k.Top)+a.sc(56), a.sc(80), a.sc(44)), s.numColor, a.fontHero, dtLeft|dtVCenter|dtSingleLine)
		drawText(hdc, s.caption, rectWH(int(k.Left)+a.sc(90), int(k.Top)+a.sc(74), maxInt(0, rectW(k)-a.sc(110)), a.sc(24)), colorTextMuted, a.fontSmall, dtRight|dtVCenter|dtSingleLine|dtEndEllipsis)
	}

	a.drawCard(hdc, g.subCard)
	subTitleW := int(g.allSubsBtn.Left) - int(g.subCard.Left) - a.sc(32)
	drawText(hdc, i18n.T("ov.sub_status_title"), rectWH(int(g.subCard.Left)+a.sc(18), int(g.subCard.Top)+a.sc(12), maxInt(0, subTitleW-a.sc(18)), a.sc(28)), colorText, a.fontBold, dtLeft|dtVCenter|dtSingleLine)
	a.drawCard(hdc, g.msgCard)
	histTitleW := int(g.allHistBtn.Left) - int(g.msgCard.Left) - a.sc(32)
	drawText(hdc, i18n.T("ov.latest_msgs"), rectWH(int(g.msgCard.Left)+a.sc(18), int(g.msgCard.Top)+a.sc(12), maxInt(0, histTitleW-a.sc(18)), a.sc(28)), colorText, a.fontBold, dtLeft|dtVCenter|dtSingleLine)
}

func (a *guiApp) paintMessages(hdc uintptr, w, h int) {
	g := a.messagesGeo(w, h)
	a.drawCard(hdc, g.toolbar)
	a.drawInputBox(hdc, g.searchOuter, focusedWindow() == a.editHistSearch)
	drawText(hdc, a.histCountText, g.countRect, colorTextSecondary, a.fontSmall, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)

	a.drawCard(hdc, g.listCard)
	drawText(hdc, i18n.T("msg.list_title"), g.listTitle, colorText, a.fontBold, dtLeft|dtVCenter|dtSingleLine)
	drawText(hdc, i18n.T("msg.list_hint"), g.listHint, colorTextMuted, a.fontSmall, dtRight|dtVCenter|dtSingleLine)

	a.drawCard(hdc, g.detailCard)
	if a.detailMsg == nil {
		drawText(hdc, i18n.T("msg.select_detail"), g.detailTitle, colorTextMuted, a.fontReg, dtLeft|dtVCenter|dtSingleLine)
		r := g.bodyEdit
		if nonEmptyRect(r) {
			hh := minInt(a.sc(60), maxInt(0, rectH(r)-a.sc(12)))
			drawText(hdc, i18n.T("msg.empty_pane_hint"), rectWH(int(r.Left)+a.sc(4), int(r.Top)+a.sc(12), maxInt(0, rectW(r)-a.sc(8)), hh), colorTextMuted, a.fontReg, dtLeft|dtTop|dtWordBreak)
		}
		return
	}
	m := *a.detailMsg
	title := m.Title
	if strings.TrimSpace(title) == "" {
		title = i18n.T("msg.no_title")
	}
	t := m.Received
	if t.IsZero() {
		t = time.Unix(m.Time, 0)
	}
	subName := m.SubName
	if subName == "" {
		subName = m.Topic
	}
	drawText(hdc, title, g.detailTitle, colorText, a.fontBold, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
	drawText(hdc, t.Format("2006-01-02 15:04:05")+"  ·  "+i18n.T("msg.priority_label")+core.PriorityText(int(m.Priority)), g.detailMeta, colorTextSecondary, a.fontSmall, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
	drawText(hdc, i18n.T("msg.source_label")+subName+"  ·  "+m.Topic, g.detailSub, colorTextSecondary, a.fontSmall, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
	extra := i18n.T("msg.server_label") + m.Server
	if len(m.Tags) > 0 {
		extra += "  ·  " + i18n.T("msg.tags_label") + strings.Join(m.Tags, ", ")
	}
	drawText(hdc, extra, g.detailServer, colorTextSecondary, a.fontSmall, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
	if nonEmptyRect(g.bodyEdit) {
		drawHLine(hdc, int(g.detailCard.Left)+a.sc(14), int(g.detailCard.Right)-a.sc(14), g.dividerY, colorLineSoft)
	}

	if nonEmptyRect(g.linkHint) {
		if strings.TrimSpace(m.Click) != "" {
			drawText(hdc, i18n.T("msg.link_label")+m.Click, g.linkHint, colorAccentHover, a.fontSmall, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
		} else {
			drawText(hdc, i18n.T("msg.no_link"), g.linkHint, colorTextMuted, a.fontSmall, dtLeft|dtVCenter|dtSingleLine)
		}
	}
}

func (a *guiApp) paintSubs(hdc uintptr, w, h int) {
	g := a.subsGeo(w, h)
	a.drawCard(hdc, g.toolbar)
	a.drawInputBox(hdc, g.searchOuter, focusedWindow() == a.editSubSearch)

	a.drawCard(hdc, g.listCard)
	drawText(hdc, i18n.T("subs.title"), g.listTitle, colorText, a.fontBold, dtLeft|dtVCenter|dtSingleLine)
	drawText(hdc, a.subCountText, g.listCount, colorTextMuted, a.fontSmall, dtRight|dtVCenter|dtSingleLine|dtEndEllipsis)
	if nonEmptyRect(g.subList) {
		drawHLine(hdc, int(g.listCard.Left)+a.sc(12), int(g.listCard.Right)-a.sc(12), g.dividerY, colorLineSoft)
	}
	if nonEmptyRect(g.summaryRect) {
		summary := i18n.Tf("subs.summary_fmt", a.statConn, a.statEnabled, a.statTotal)
		drawText(hdc, summary, g.summaryRect, colorTextSecondary, a.fontSmall, dtRight|dtVCenter|dtSingleLine|dtEndEllipsis)
	}
}

func (a *guiApp) paintEditor(hdc uintptr, w, h int) {
	g := a.editorGeo(w, h)
	drawText(hdc, i18n.T("ed.back_note"), g.backNote, colorTextMuted, a.fontSmall, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)

	fc := g.formCard
	a.drawCard(hdc, fc)
	pad := a.sc(24)
	if g.inlineLabels {
		pad = a.sc(16)
	}
	a.drawSectionHeader(hdc, g.sec1Header, i18n.T("ed.sec_basic"))
	a.drawSectionHeader(hdc, g.sec2Header, i18n.T("ed.sec_options"))

	nameText, topicText, srvText, tokText := i18n.T("ed.lbl_name"), i18n.T("ed.lbl_topic"), i18n.T("ed.lbl_server"), i18n.T("ed.lbl_token")
	if g.inlineLabels {
		nameText, topicText, srvText, tokText = i18n.T("ed.lbl_name_short"), i18n.T("ed.lbl_topic_short"), i18n.T("ed.lbl_server_short"), i18n.T("ed.lbl_token_short")
	}
	drawText(hdc, nameText, g.nameLbl, colorTextSecondary, a.fontSmall, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
	drawText(hdc, topicText, g.topicLbl, colorTextSecondary, a.fontSmall, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
	drawText(hdc, srvText, g.serverLbl, colorTextSecondary, a.fontSmall, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
	drawText(hdc, tokText, g.tokenLbl, colorTextSecondary, a.fontSmall, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)

	a.drawInputBox(hdc, g.nameOuter, focusedWindow() == a.editName)
	a.drawInputBox(hdc, g.topicOuter, focusedWindow() == a.editTopic)
	a.drawInputBox(hdc, g.serverOuter, focusedWindow() == a.editServer)
	a.drawInputBox(hdc, g.tokenOuter, focusedWindow() == a.editToken)

	drawText(hdc, i18n.T("ed.hint_server"), g.hintSrv, colorTextMuted, a.fontSmall, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
	drawText(hdc, i18n.T("ed.hint_token"), g.hintTok, colorTextMuted, a.fontSmall, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)

	if nonEmptyRect(g.sec2Header) {
		drawHLine(hdc, int(fc.Left)+pad, int(fc.Right)-pad, int(g.sec2Header.Top)-a.sc(6), colorLineSoft)
	}
	drawText(hdc, i18n.T("ed.desc_enabled"), g.chkEnabledDesc, colorTextSecondary, a.fontSmall, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
	drawText(hdc, i18n.T("ed.desc_mute"), g.chkMuteDesc, colorTextSecondary, a.fontSmall, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)

	if nonEmptyRect(g.msgBanner) {
		bTxt := winRect{Left: g.msgBanner.Left + int32(a.sc(26)), Top: g.msgBanner.Top, Right: g.msgBanner.Right - int32(a.sc(10)), Bottom: g.msgBanner.Bottom}
		cy := int(g.msgBanner.Top+g.msgBanner.Bottom) / 2
		if a.formError != "" {
			fillRoundRect(hdc, g.msgBanner, a.sc(7), colorDangerSoft, rgbColor(254, 202, 202))
			fillCircle(hdc, int(g.msgBanner.Left)+a.sc(16), cy, a.sc(3), colorDanger)
			drawText(hdc, a.formError, bTxt, colorDanger, a.fontSmall, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
		} else {
			fillRoundRect(hdc, g.msgBanner, a.sc(7), colorAccentSoftBg, colorAccentSoft)
			fillCircle(hdc, int(g.msgBanner.Left)+a.sc(16), cy, a.sc(3), colorAccent)
			drawText(hdc, i18n.T("ed.save_note"), bTxt, colorTextSecondary, a.fontSmall, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
		}
	}
}

func (a *guiApp) paintSettings(hdc uintptr, w, h int) {
	g := a.settingsGeo(w, h)
	a.drawCard(hdc, g.notifyCard)
	a.drawSectionHeader(hdc, g.notifyHeader, i18n.T("set.notify_title"))
	drawText(hdc, i18n.T("set.notify_body"), g.notifyBody, colorTextSecondary, a.fontSmall, dtLeft|dtTop|dtWordBreak|dtEndEllipsis)

	a.drawCard(hdc, g.connCard)
	a.drawSectionHeader(hdc, g.connHeader, i18n.T("set.conn_title"))
	connBody := i18n.Tf("set.conn_body_fmt", a.statConn, a.statEnabled)
	drawText(hdc, connBody, g.connBody, colorTextSecondary, a.fontSmall, dtLeft|dtTop|dtWordBreak|dtEndEllipsis)

	a.drawCard(hdc, g.storageCard)
	a.drawSectionHeader(hdc, g.storeHeader, i18n.T("set.app_title"))
	drawText(hdc, i18n.T("set.lang_label"), g.langLabel, colorTextSecondary, a.fontSmall, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
	drawText(hdc, i18n.T("set.lang_hint"), g.langHint, colorTextMuted, a.fontSmall, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
	drawText(hdc, i18n.T("set.config_label"), g.pathLabel, colorTextSecondary, a.fontSmall, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
	drawText(hdc, core.ConfigFilePath(), g.pathValue, colorText, a.fontSmall, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
	statusText := a.upd.status
	if strings.TrimSpace(statusText) == "" {
		statusText = i18n.Tf("set.version_default_fmt", core.Version)
	}
	drawText(hdc, statusText, g.storeTip, colorTextSecondary, a.fontSmall, dtLeft|dtTop|dtWordBreak|dtEndEllipsis)
}
