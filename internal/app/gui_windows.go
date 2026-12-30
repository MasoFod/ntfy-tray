//go:build windows

package app

import (
	"fmt"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/MasoFod/ntfy-tray/internal/core"
	"github.com/MasoFod/ntfy-tray/internal/i18n"
)

const mainWindowClassName = "NtfyTrayMainWindow"

const (
	defaultClientW = 1080
	defaultClientH = 680
	minClientW     = 900
	minClientH     = 520
)

type pageID int

const (
	pageOverview pageID = iota
	pageMessages
	pageSubs
	pageEditor
	pageSettings
)

const (
	enSetFocus  = 0x0100
	enKillFocus = 0x0200
)

const (
	idSubList = 100 + iota
	idOvSubList
	idOvHistList
	idHistList
	idEditSubSearch
	idCmbSubFilter
	idEditHistSearch
	idCmbHistSub
	idEditDetailBody
	idEditServer
	idEditTopic
	idEditName
	idEditToken
	idChkEnabled
	idChkMute
	idChkAutoStart
	idBtnNewSub
	idBtnEditSub
	idBtnToggleSub
	idBtnDelete
	idBtnReconnect
	idBtnSaveEditor
	idBtnCancelEdit
	idBtnBackSubs
	idBtnToggleToken
	idBtnTest
	idBtnSettings
	idBtnClearHist
	idBtnOpenURL
	idBtnCopyMsg
	idBtnOpenConfig
	idBtnCheckUpdate
	idBtnOvAllSubs
	idBtnOvAllHist
	idBtnConnReconnect
	idCmbLanguage
	idNavOverview
	idNavMessages
	idNavSubs
	idNavSettings
)

var (
	g                        *guiApp
	registeredClassNameUTF16 []uint16
)

type guiApp struct {
	hwnd         uintptr
	hInst        uintptr
	hIcon        uintptr
	hIconSm      uintptr
	hIconTray    uintptr
	retiredIcons []uintptr
	dpi          int

	fontReg       uintptr
	fontBold      uintptr
	fontSmall     uintptr
	fontTitle     uintptr
	fontHero      uintptr
	fontBrand     uintptr
	brushWhite    uintptr
	listImageList uintptr

	children      []uintptr
	fontRoles     map[uintptr]int
	buttons       map[uintptr]*modernButton
	checks        map[uintptr]*modernCheckState
	selects       map[uintptr]*selectState
	listCols      map[uintptr][]int
	listCurWidths map[uintptr][]int
	listRowsData  map[uintptr][][]string
	svgBitmaps    map[svgBitmapKey]*svgBitmap
	placedRects   map[uintptr]winRect
	inLayout      bool
	hdwp          uintptr

	pageHwnds   map[pageID]uintptr
	pageKinds   map[uintptr]pageID
	navBtns     map[pageID]uintptr
	currentPage pageID

	navOverview, navMessages, navSubs, navSettings uintptr

	ovSubList, ovHistList         uintptr
	lblOvSubEmpty, lblOvHistEmpty uintptr
	ovAllSubsBtn, ovAllHistBtn    uintptr

	subList                                uintptr
	editSubSearch                          uintptr
	cmbSubFilter                           uintptr
	lblSubEmpty                            uintptr
	btnNewSub, btnReconnect                uintptr
	btnEditSub, btnToggleSub, btnDeleteSub uintptr

	histList                             uintptr
	editHistSearch                       uintptr
	cmbHistSub                           uintptr
	lblHistEmpty                         uintptr
	editDetailBody                       uintptr
	btnClearHist, btnCopyMsg, btnOpenURL uintptr

	btnBackSubs                  uintptr
	editServer, editTopic        uintptr
	editName, editToken          uintptr
	btnToggleToken               uintptr
	chkEnabled, chkMute          uintptr
	btnSaveEditor, btnCancelEdit uintptr

	btnTest, btnSettings          uintptr
	btnConnReconnect              uintptr
	btnOpenConfig, btnCheckUpdate uintptr
	chkAutoStart, cmbLanguage     uintptr
	upd                           updateUIState

	mgr      *core.Manager
	cfgPath  string // 非空时覆盖默认 config.json 路径（测试隔离用）
	notifier *toastService
	subs     []core.Subscription
	history  []core.Message
	statuses map[string]core.StatusInfo

	subRowMap         []int
	ovSubRows         []int
	histRowMap        []int
	ovHistRows        []int
	histFilterSubIDs  []string
	lastHistQuery     string
	lastHistSubFilter string

	detailMsg       *core.Message
	detailShownKey  string
	selectedHistKey string
	editingSubID    string
	tokenVisible    bool
	formDirty       bool
	loadingForm     bool
	formError       string
	building        bool
	updatingLists   bool

	subCountText  string
	histCountText string
	ovKpiHist     int
	statusText    string
	statConn      int
	statEnabled   int
	statTotal     int
	statMute      int
	statStopped   int

	ioMu           sync.Mutex
	lastBalloonURL string
	lastToastNote  string

	statusPending int32
}

func isWindowVisible(hwnd uintptr) bool {
	r, _, _ := pIsWindowVisible.Call(hwnd)
	return r != 0
}

func (a *guiApp) trackChild(h uintptr, role int) uintptr {
	if h != 0 {
		a.children = append(a.children, h)
		a.fontRoles[h] = role
		f := a.fontForRole(role)
		if f != 0 {
			sendMsg(h, wmSetFont, f, 1)
		}
	}
	return h
}

func (a *guiApp) addButton(parent uintptr, text string, kind, id int, parentBg uint32, role int) uintptr {
	h := createChild(parent, modernButtonClassName, text, wsChild|wsVisible|wsTabStop, 0, id)
	if h != 0 {
		a.buttons[h] = &modernButton{kind: kind, parentBg: parentBg}
	}
	return a.trackChild(h, role)
}

func (a *guiApp) addList(parent uintptr, id int, cols []listColumnSpec) uintptr {
	style := uint32(wsChild | wsVisible | wsTabStop | wsClipSiblings | lvsReport | lvsSingleSel | lvsShowSelAlways | lvsNoSortHeader)
	h := createChild(parent, "SysListView32", "", style, 0, id)
	a.trackChild(h, fontRoleReg)
	if h != 0 {
		a.lvSetupColumns(h, cols)
	}
	return h
}

func setEditCue(h uintptr, cue string) {
	if h == 0 {
		return
	}
	u, _ := syscall.UTF16FromString(cue)
	sendMsg(h, emSetCueBanner, 0, uintptr(unsafe.Pointer(&u[0])))
	runtime.KeepAlive(u)
	pInvalidateRect.Call(h, 0, 0)
}

func (a *guiApp) addEdit(parent uintptr, id int, extraStyle uint32, cue string) uintptr {
	h := createChild(parent, "Edit", "", wsChild|wsVisible|wsTabStop|extraStyle, 0, id)
	a.trackChild(h, fontRoleReg)
	if h != 0 && cue != "" {
		setEditCue(h, cue)
	}
	return h
}

func (a *guiApp) addCheckbox(parent uintptr, text string, id int) uintptr {
	h := createChild(parent, checkClassName, text, wsChild|wsVisible|wsTabStop, 0, id)
	if h != 0 {
		if a.checks == nil {
			a.checks = make(map[uintptr]*modernCheckState)
		}
		a.checks[h] = &modernCheckState{parentBg: colorCardBg}
	}
	return a.trackChild(h, fontRoleReg)
}

func (a *guiApp) addCombo(parent uintptr, id int, items []string) uintptr {
	h := createChild(parent, selectClassName, "", wsChild|wsTabStop|wsVisible, 0, id)
	a.trackChild(h, fontRoleReg)
	if h != 0 {
		pShowWindow.Call(h, swShowNA)
		for _, item := range items {
			addComboItem(h, item)
		}
		if len(items) > 0 {
			sendMsg(h, cbSetCurSel, 0, 0)
		}
	}
	return h
}

func addComboItem(h uintptr, item string) {
	u, _ := syscall.UTF16FromString(item)
	sendMsg(h, cbAddString, 0, uintptr(unsafe.Pointer(&u[0])))
	runtime.KeepAlive(u)
}

func (a *guiApp) addOverlayLabel(parent uintptr, text string) uintptr {
	h := createChild(parent, "Static", text, wsChild|ssCenter|ssCenterImage, 0, 0)
	return a.trackChild(h, fontRoleReg)
}

func (a *guiApp) addPage(kind pageID) uintptr {
	h := createChild(a.hwnd, pageContainerClassName, "", wsChild|wsClipChildren, 0, 0)
	if h != 0 {
		a.pageHwnds[kind] = h
		a.pageKinds[h] = kind
	}
	return h
}

func (a *guiApp) buildControls(hwnd uintptr) {
	a.hwnd = hwnd
	if r, _, _ := pGetDpiForWindow.Call(hwnd); r >= 72 && r <= 600 {
		a.dpi = int(r)
	} else if a.dpi == 0 {
		a.dpi = 96
	}
	a.building = true
	a.children = nil
	a.fontRoles = make(map[uintptr]int)
	a.buttons = make(map[uintptr]*modernButton)
	a.listCols = make(map[uintptr][]int)
	a.listCurWidths = make(map[uintptr][]int)
	a.listRowsData = make(map[uintptr][][]string)
	a.placedRects = make(map[uintptr]winRect)
	a.pageHwnds = make(map[pageID]uintptr)
	a.pageKinds = make(map[uintptr]pageID)
	a.navBtns = make(map[pageID]uintptr)
	a.currentPage = pageOverview
	a.statusText = i18n.T("status.initial")
	if a.mgr != nil {
		a.statuses = a.mgr.Statuses()
	}
	if a.brushWhite == 0 {
		b, _, _ := pCreateSolidBrush.Call(uintptr(colorCardBg))
		a.brushWhite = b
	}
	a.rebuildFonts()

	a.navOverview = a.addButton(hwnd, i18n.T("nav.overview"), btnNav, idNavOverview, colorSidebarBg, fontRoleReg)
	a.navMessages = a.addButton(hwnd, i18n.T("nav.messages"), btnNav, idNavMessages, colorSidebarBg, fontRoleReg)
	a.navSubs = a.addButton(hwnd, i18n.T("nav.subs"), btnNav, idNavSubs, colorSidebarBg, fontRoleReg)
	a.navSettings = a.addButton(hwnd, i18n.T("nav.settings"), btnNav, idNavSettings, colorSidebarBg, fontRoleReg)
	a.buttons[a.navOverview].iconName = "nav-overview"
	a.buttons[a.navMessages].iconName = "nav-messages"
	a.buttons[a.navSubs].iconName = "nav-subs"
	a.buttons[a.navSettings].iconName = "nav-settings"
	a.navBtns[pageOverview] = a.navOverview
	a.navBtns[pageMessages] = a.navMessages
	a.navBtns[pageSubs] = a.navSubs
	a.navBtns[pageSettings] = a.navSettings

	// 1. 概览页：指标卡 + 订阅健康度 + 最新动态。
	ovPage := a.addPage(pageOverview)
	a.ovAllSubsBtn = a.addButton(ovPage, i18n.T("ov.manage_all"), btnLink, idBtnOvAllSubs, colorCardBg, fontRoleSmall)
	a.ovAllHistBtn = a.addButton(ovPage, i18n.T("ov.view_all"), btnLink, idBtnOvAllHist, colorCardBg, fontRoleSmall)
	a.buttons[a.ovAllSubsBtn].iconName, a.buttons[a.ovAllSubsBtn].iconRight = "icon-chevron-right", true
	a.buttons[a.ovAllHistBtn].iconName, a.buttons[a.ovAllHistBtn].iconRight = "icon-chevron-right", true
	a.ovSubList = a.addList(ovPage, idOvSubList, []listColumnSpec{{i18n.T("col.name"), 140}, {i18n.T("col.topic"), 115}, {i18n.T("col.status"), 95}})
	a.ovHistList = a.addList(ovPage, idOvHistList, []listColumnSpec{{i18n.T("col.title"), 190}, {i18n.T("col.time"), 76}})
	a.lblOvSubEmpty = a.addOverlayLabel(ovPage, i18n.T("ov.sub_empty"))
	a.lblOvHistEmpty = a.addOverlayLabel(ovPage, i18n.T("ov.hist_empty"))

	// 2. 订阅管理页：只负责检索与列表操作，表单放在独立的二级编辑页。
	subsPage := a.addPage(pageSubs)
	a.editSubSearch = a.addEdit(subsPage, idEditSubSearch, esAutoHScroll, i18n.T("subs.search_cue"))
	a.cmbSubFilter = a.addCombo(subsPage, idCmbSubFilter, subFilterLabels())
	a.btnReconnect = a.addButton(subsPage, i18n.T("subs.reconnect_all"), btnSecondary, idBtnReconnect, colorCardBg, fontRoleReg)
	a.btnNewSub = a.addButton(subsPage, i18n.T("subs.new"), btnPrimary, idBtnNewSub, colorCardBg, fontRoleReg)
	a.buttons[a.btnNewSub].iconName = "icon-plus"
	a.subList = a.addList(subsPage, idSubList, []listColumnSpec{{i18n.T("col.name"), 170}, {i18n.T("col.server"), 230}, {i18n.T("col.topic"), 150}, {i18n.T("col.mode"), 72}, {i18n.T("col.status"), 130}})
	a.lblSubEmpty = a.addOverlayLabel(subsPage, i18n.T("subs.empty_none"))
	a.btnEditSub = a.addButton(subsPage, i18n.T("btn.edit"), btnSecondary, idBtnEditSub, colorCardBg, fontRoleReg)
	a.btnToggleSub = a.addButton(subsPage, i18n.T("btn.disable_sub"), btnSecondary, idBtnToggleSub, colorCardBg, fontRoleReg)
	a.btnDeleteSub = a.addButton(subsPage, i18n.T("btn.delete"), btnDanger, idBtnDelete, colorCardBg, fontRoleReg)

	// 3. 消息中心页：筛选工具栏 + 左侧列表 + 右侧阅读窗格。
	msgPage := a.addPage(pageMessages)
	a.editHistSearch = a.addEdit(msgPage, idEditHistSearch, esAutoHScroll, i18n.T("msg.search_cue"))
	a.cmbHistSub = a.addCombo(msgPage, idCmbHistSub, nil)
	a.rebuildHistFilterOptions()
	a.btnClearHist = a.addButton(msgPage, i18n.T("msg.clear"), btnSecondary, idBtnClearHist, colorCardBg, fontRoleReg)
	a.histList = a.addList(msgPage, idHistList, []listColumnSpec{{i18n.T("col.time"), 74}, {i18n.T("col.source"), 136}, {i18n.T("col.title"), 192}, {i18n.T("col.summary"), 210}})
	a.lblHistEmpty = a.addOverlayLabel(msgPage, i18n.T("msg.empty_filtered"))
	a.editDetailBody = a.addEdit(msgPage, idEditDetailBody, esMultiline|esReadOnly|esAutoVScroll|wsVScroll, "")
	a.btnCopyMsg = a.addButton(msgPage, i18n.T("msg.copy_body"), btnSecondary, idBtnCopyMsg, colorCardBg, fontRoleReg)
	a.btnOpenURL = a.addButton(msgPage, i18n.T("msg.open_link"), btnPrimary, idBtnOpenURL, colorCardBg, fontRoleReg)

	// 4. 二级编辑页：新建与编辑共用，保存后回到订阅列表。
	edPage := a.addPage(pageEditor)
	a.btnBackSubs = a.addButton(edPage, i18n.T("ed.back"), btnSecondary, idBtnBackSubs, colorContentBg, fontRoleReg)
	a.buttons[a.btnBackSubs].iconName = "icon-arrow-left"
	a.editName = a.addEdit(edPage, idEditName, esAutoHScroll, i18n.T("ed.cue_name"))
	a.editTopic = a.addEdit(edPage, idEditTopic, esAutoHScroll, i18n.T("ed.cue_topic"))
	a.editServer = a.addEdit(edPage, idEditServer, esAutoHScroll, core.DefaultServer)
	a.editToken = a.addEdit(edPage, idEditToken, esPassword|esAutoHScroll, i18n.T("ed.cue_token"))
	a.btnToggleToken = a.addButton(edPage, i18n.T("ed.show_token"), btnSecondary, idBtnToggleToken, colorCardBg, fontRoleSmall)
	a.chkEnabled = a.addCheckbox(edPage, i18n.T("ed.enabled_chk"), idChkEnabled)
	a.chkMute = a.addCheckbox(edPage, i18n.T("ed.mute_chk"), idChkMute)
	a.btnSaveEditor = a.addButton(edPage, i18n.T("ed.save"), btnPrimary, idBtnSaveEditor, colorCardBg, fontRoleReg)
	a.btnCancelEdit = a.addButton(edPage, i18n.T("ed.cancel"), btnSecondary, idBtnCancelEdit, colorCardBg, fontRoleReg)
	sendMsg(a.editToken, emSetPasswordChar, 0x2022, 0)

	// 5. 设置与工具页。
	setPage := a.addPage(pageSettings)
	a.btnTest = a.addButton(setPage, i18n.T("set.test_notify"), btnPrimary, idBtnTest, colorCardBg, fontRoleReg)
	a.btnSettings = a.addButton(setPage, i18n.T("set.sys_notify"), btnSecondary, idBtnSettings, colorCardBg, fontRoleReg)
	a.btnConnReconnect = a.addButton(setPage, i18n.T("set.reconnect_all"), btnSecondary, idBtnConnReconnect, colorCardBg, fontRoleReg)
	a.btnOpenConfig = a.addButton(setPage, i18n.T("set.open_config"), btnSecondary, idBtnOpenConfig, colorCardBg, fontRoleReg)
	a.chkAutoStart = a.addCheckbox(setPage, i18n.T("set.auto_start"), idChkAutoStart)
	a.cmbLanguage = a.addCombo(setPage, idCmbLanguage, []string{"简体中文", "English"})
	sendMsg(a.cmbLanguage, cbSetCurSel, uintptr(languageComboIndex()), 0)
	a.btnCheckUpdate = a.addButton(setPage, i18n.T("update.btn.check"), btnSecondary, idBtnCheckUpdate, colorCardBg, fontRoleReg)

	setWinText(a.editServer, core.DefaultServer)
	setCheckbox(a.chkEnabled, true)
	setCheckbox(a.chkMute, false)

	a.applyFonts()
	a.rebuildListImageList()
	a.refreshSubscriptionViews()
	a.refreshHistory()
	a.switchPage(pageOverview)
	a.building = false
	pInvalidateRect.Call(a.hwnd, 0, 0)
}

func (a *guiApp) rebuildFonts() {
	next := [6]uintptr{
		createUIFontPx(a.dpi, fwNormal, 13),
		createUIFontPx(a.dpi, fwSemiBold, 13),
		createUIFontPx(a.dpi, fwNormal, 12),
		createUIFontPx(a.dpi, fwSemiBold, 22),
		createUIFontPx(a.dpi, fwBold, 32),
		createUIFontPx(a.dpi, fwBold, 23),
	}
	old := [6]uintptr{a.fontReg, a.fontBold, a.fontSmall, a.fontTitle, a.fontHero, a.fontBrand}
	targets := []*uintptr{&a.fontReg, &a.fontBold, &a.fontSmall, &a.fontTitle, &a.fontHero, &a.fontBrand}
	for i := range targets {
		if next[i] != 0 {
			*targets[i] = next[i]
		}
	}
	for _, h := range old {
		if h != 0 {
			stillUsed := false
			for _, nh := range next {
				if nh == h {
					stillUsed = true
					break
				}
			}
			if !stillUsed {
				pDeleteObject.Call(h)
			}
		}
	}
	a.applyFonts()
}

func (a *guiApp) applyFonts() {
	for _, h := range a.children {
		f := a.fontForRole(a.fontRoles[h])
		if f != 0 {
			sendMsg(h, wmSetFont, f, 1)
		}
	}
	for _, lh := range []uintptr{a.subList, a.ovSubList, a.histList, a.ovHistList} {
		if lh == 0 {
			continue
		}
		hdr := sendMsg(lh, lvmGetHeader, 0, 0)
		if hdr != 0 && a.fontBold != 0 {
			sendMsg(hdr, wmSetFont, a.fontBold, 1)
		}
	}
	for h := range a.buttons {
		pInvalidateRect.Call(h, 0, 0)
	}
}

func (a *guiApp) rebuildListImageList() {
	himl, _, _ := pImageListCreate.Call(1, uintptr(a.sc(36)), uintptr(ilcColor32), 0, 1)
	if himl == 0 {
		return
	}
	for _, lh := range []uintptr{a.subList, a.ovSubList, a.histList, a.ovHistList} {
		if lh != 0 {
			sendMsg(lh, lvmSetImageList, lvsilSmall, himl)
		}
	}
	if a.listImageList != 0 {
		pImageListDestroy.Call(a.listImageList)
	}
	a.listImageList = himl
}

// syncIconsForDPI 按当前 DPI 的物理像素尺寸直接从 SVG 生成图标，避免系统拉伸导致的模糊。
// 旧句柄放入 retiredIcons，待退出时统一销毁，确保不会被窗口或状态栏通知区图标继续引用。
func (a *guiApp) syncIconsForDPI() {
	smPx := maxInt(16, scaleDPI(16, a.dpi))
	bigPx := maxInt(32, scaleDPI(32, a.dpi))
	ns := createIconFromSVG("app-logo", smPx, colorCardBg)
	nb := createIconFromSVG("app-logo", bigPx, colorCardBg)
	nt := createIconFromSVG("app-logo", maxInt(16, scaleDPI(16, a.dpi)), colorCardBg)
	if ns == 0 || nb == 0 || nt == 0 {
		for _, h := range []uintptr{ns, nb, nt} {
			if h != 0 {
				pDestroyIcon.Call(h)
			}
		}
		return
	}
	for _, old := range []uintptr{a.hIcon, a.hIconSm, a.hIconTray} {
		if old != 0 {
			a.retiredIcons = append(a.retiredIcons, old)
		}
	}
	a.hIcon, a.hIconSm, a.hIconTray = nb, ns, nt
	if a.hwnd != 0 {
		sendMsg(a.hwnd, wmSetIcon, 0, a.hIconSm) // ICON_SMALL
		sendMsg(a.hwnd, wmSetIcon, 1, a.hIcon)   // ICON_BIG
		sendMsg(a.hwnd, wmSetIcon, 2, a.hIconSm) // ICON_SMALL2
		updateTrayIcon(a.hwnd, a.hIconTray)
	}
}

func (a *guiApp) releaseResources() {
	a.closeAllSelectPopups()
	a.selects = nil
	for _, h := range a.retiredIcons {
		if h != 0 {
			pDestroyIcon.Call(h)
		}
	}
	a.retiredIcons = nil
	for _, p := range []*uintptr{&a.fontReg, &a.fontBold, &a.fontSmall, &a.fontTitle, &a.fontHero, &a.fontBrand} {
		if *p != 0 {
			pDeleteObject.Call(*p)
			*p = 0
		}
	}
	if a.brushWhite != 0 {
		pDeleteObject.Call(a.brushWhite)
		a.brushWhite = 0
	}
	if a.listImageList != 0 {
		pImageListDestroy.Call(a.listImageList)
		a.listImageList = 0
	}
	releaseGDIObjectCaches()
	a.releaseSVGBitmaps()
}

func (a *guiApp) setStatus(text string) {
	a.statusText = text
	if a.hwnd == 0 {
		return
	}
	var rc winRect
	pGetClientRect.Call(a.hwnd, uintptr(unsafe.Pointer(&rc)))
	r := rectWH(a.sidebarW(), int(rc.Bottom)-a.statusH(), int(rc.Right)-a.sidebarW(), a.statusH())
	pInvalidateRect.Call(a.hwnd, uintptr(unsafe.Pointer(&r)), 0)
}

func (a *guiApp) switchPage(p pageID) {
	if a.pageHwnds[p] == 0 {
		return
	}
	a.closeAllSelectPopups()
	a.currentPage = p
	for kind, ph := range a.pageHwnds {
		if kind == p {
			pShowWindow.Call(ph, swShowNA)
		} else {
			pShowWindow.Call(ph, swHide)
		}
	}
	activeNav := p
	if p == pageEditor {
		activeNav = pageSubs
	}
	for navPage, btnHwnd := range a.navBtns {
		if b := a.buttons[btnHwnd]; b != nil {
			b.active = navPage == activeNav
		}
		pInvalidateRect.Call(btnHwnd, 0, 0)
	}
	if p != pageEditor {
		a.updateSubStatuses()
		a.refreshHistory()
	}
	if p == pageSettings {
		a.refreshAutoStartCheckbox()
	}
	a.layout()
	pInvalidateRect.Call(a.hwnd, 0, 0)
	pInvalidateRect.Call(a.pageHwnds[p], 0, 0)
}

func (a *guiApp) requestSwitchPage(p pageID) {
	if a.currentPage == pageEditor && p != pageEditor && a.formDirty {
		if messageBox(a.hwnd, i18n.T("dlg.unsaved_msg"), i18n.T("dlg.unsaved_title"), mbYesNo|mbIconQuestion) != idYes {
			return
		}
		a.formDirty = false
	}
	a.switchPage(p)
	switch p {
	case pageOverview:
		a.setStatus(i18n.T("status.page_overview"))
	case pageMessages:
		a.setStatus(i18n.T("status.page_messages"))
	case pageSubs:
		a.setStatus(i18n.T("status.page_subs"))
	case pageSettings:
		a.setStatus(i18n.T("status.page_settings"))
	}
}

// ---------------- 列表数据、筛选与详情同步 ----------------

func displayServerText(s string) string {
	t := strings.TrimSpace(s)
	if t == "" {
		return core.DefaultServer
	}
	return t
}

func subStatusLabel(s core.Subscription, statuses map[string]core.StatusInfo) string {
	if !s.Enabled {
		return core.StatusDisplayText(core.StatusInfo{State: core.StateStopped})
	}
	if st, ok := statuses[s.ID]; ok {
		return core.StatusDisplayText(st)
	}
	return core.StatusDisplayText(core.StatusInfo{State: core.StateConnecting})
}

func oneLine(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	return strings.TrimSpace(s)
}

// messageTime 优先使用消息自身携带的服务端发布时间（Unix 秒），补收的历史消息也能显示真实发生时间。
func messageTime(m core.Message) time.Time {
	if m.Time > 0 {
		return time.Unix(m.Time, 0)
	}
	if !m.Received.IsZero() {
		return m.Received
	}
	return time.Unix(0, 0)
}

// historyTimeLabel 今天内的消息显示 HH:MM；非当天的历史消息显示 MM-DD，避免过去消息被误读为刚刚收到。
func historyTimeLabel(t time.Time) string {
	t = t.Local()
	now := time.Now()
	ty, tm, td := t.Date()
	ny, nm, nd := now.Date()
	if ty == ny && tm == nm && td == nd {
		return t.Format("15:04")
	}
	return t.Format("01-02")
}

func (a *guiApp) recomputeStats() {
	a.statConn, a.statEnabled, a.statTotal, a.statMute, a.statStopped = 0, 0, len(a.subs), 0, 0
	for _, s := range a.subs {
		if s.Mute {
			a.statMute++
		}
		if !s.Enabled {
			a.statStopped++
			continue
		}
		a.statEnabled++
		if st, ok := a.statuses[s.ID]; ok && st.State == core.StateConnected {
			a.statConn++
		}
	}
}

func (a *guiApp) updateSummaryOnly() {
	a.recomputeStats()
	if a.hwnd != 0 {
		modifyTrayTip(a.hwnd, i18n.Tf("tray.tip_fmt", core.AppName, a.statConn, a.statEnabled))
	}
}

func (a *guiApp) refreshSubscriptionViews() {
	// 只重建当前可见页面的列表，避免后台隐藏列表在每次状态变化时整表刷新。
	if a.currentPage == pageSubs {
		a.rebuildSubList()
	}
	if a.currentPage == pageOverview {
		a.rebuildOverviewSubList()
	}
}

func (a *guiApp) updateSubStatuses() {
	if a.mgr != nil {
		a.statuses = a.mgr.Statuses()
	}
	a.refreshSubscriptionViews()
	a.updateSummaryOnly()
	pInvalidateRect.Call(a.hwnd, 0, 0)
	for _, ph := range a.pageHwnds {
		pInvalidateRect.Call(ph, 0, 0)
	}
}

func (a *guiApp) selectedSubIndex() int {
	if a.subList == 0 {
		return -1
	}
	row := lvSelectedIndex(a.subList)
	if row < 0 || row >= len(a.subRowMap) {
		return -1
	}
	return a.subRowMap[row]
}

func (a *guiApp) rebuildSubList() {
	if a.subList == 0 {
		return
	}
	prevID := ""
	if idx := a.selectedSubIndex(); idx >= 0 && idx < len(a.subs) {
		prevID = a.subs[idx].ID
	}
	query := ""
	if a.editSubSearch != 0 {
		query = getWinText(a.editSubSearch)
	}
	filterIdx := core.SubFilterAll
	if a.cmbSubFilter != 0 {
		filterIdx = int(int32(uint32(sendMsg(a.cmbSubFilter, cbGetCurSel, 0, 0))))
		if filterIdx < 0 {
			filterIdx = core.SubFilterAll
		}
	}
	indices := core.FilterSubscriptionIndices(a.subs, a.statuses, query, filterIdx)
	a.subRowMap = indices

	a.updatingLists = true
	sendMsg(a.subList, wmSetRedraw, 0, 0)
	a.lvDeleteAll(a.subList)
	for _, idx := range indices {
		s := a.subs[idx]
		mode := i18n.T("mode.notify")
		if s.Mute {
			mode = i18n.T("mode.mute")
		}
		a.lvAddRow(a.subList, []string{
			s.DisplayName(), displayServerText(s.Server), s.Topic, mode, subStatusLabel(s, a.statuses),
		})
	}
	selRow := -1
	if prevID != "" {
		for row, idx := range indices {
			if a.subs[idx].ID == prevID {
				selRow = row
				break
			}
		}
	}
	if selRow < 0 && len(indices) > 0 {
		selRow = 0
	}
	if selRow >= 0 {
		selectListRow(a.subList, selRow, len(indices), false)
	} else {
		clearListSelection(a.subList)
	}
	sendMsg(a.subList, wmSetRedraw, 1, 0)
	pInvalidateRect.Call(a.subList, 0, 1)
	a.updatingLists = false

	a.subCountText = i18n.Tf("subs.count_fmt", len(indices), len(a.subs))
	emptyText := i18n.T("subs.empty_none")
	if len(a.subs) > 0 {
		emptyText = i18n.T("subs.empty_filtered")
	}
	updateOverlayLabel(a.lblSubEmpty, len(indices) == 0, emptyText)
	a.updateSubToggleText()
}

func (a *guiApp) rebuildOverviewSubList() {
	if a.ovSubList == 0 {
		return
	}
	prevID := ""
	if row := lvSelectedIndex(a.ovSubList); row >= 0 && row < len(a.ovSubRows) {
		idx := a.ovSubRows[row]
		if idx >= 0 && idx < len(a.subs) {
			prevID = a.subs[idx].ID
		}
	}
	a.ovSubRows = make([]int, 0, len(a.subs))
	sendMsg(a.ovSubList, wmSetRedraw, 0, 0)
	a.lvDeleteAll(a.ovSubList)
	for i, s := range a.subs {
		a.lvAddRow(a.ovSubList, []string{s.DisplayName(), s.Topic, subStatusLabel(s, a.statuses)})
		a.ovSubRows = append(a.ovSubRows, i)
	}
	selRow := -1
	if prevID != "" {
		for row, idx := range a.ovSubRows {
			if a.subs[idx].ID == prevID {
				selRow = row
				break
			}
		}
	}
	if selRow >= 0 {
		selectListRow(a.ovSubList, selRow, len(a.ovSubRows), false)
	} else {
		clearListSelection(a.ovSubList)
	}
	sendMsg(a.ovSubList, wmSetRedraw, 1, 0)
	pInvalidateRect.Call(a.ovSubList, 0, 1)
	updateOverlayLabel(a.lblOvSubEmpty, len(a.ovSubRows) == 0, i18n.T("ov.sub_empty_link"))
}

func updateOverlayLabel(lbl uintptr, show bool, text string) {
	if lbl == 0 {
		return
	}
	if getWinText(lbl) != text {
		setWinText(lbl, text)
	}
	if show {
		pShowWindow.Call(lbl, swShowNA)
	} else {
		pShowWindow.Call(lbl, swHide)
	}
}

func (a *guiApp) updateSubToggleText() {
	if a.btnToggleSub == 0 {
		return
	}
	text := i18n.T("btn.disable_sub")
	if idx := a.selectedSubIndex(); idx >= 0 && idx < len(a.subs) && !a.subs[idx].Enabled {
		text = i18n.T("btn.enable_sub")
	}
	if getWinText(a.btnToggleSub) != text {
		setWinText(a.btnToggleSub, text)
	}
}

func (a *guiApp) selectSubByID(id string, ensureVisible bool) {
	for row, idx := range a.subRowMap {
		if idx >= 0 && idx < len(a.subs) && a.subs[idx].ID == id {
			selectListRow(a.subList, row, len(a.subRowMap), ensureVisible)
			a.updateSubToggleText()
			return
		}
	}
}

func (a *guiApp) selectedHistFilterSubID() string {
	if a.cmbHistSub == 0 {
		return ""
	}
	idx := int(int32(uint32(sendMsg(a.cmbHistSub, cbGetCurSel, 0, 0))))
	if idx < 0 || idx >= len(a.histFilterSubIDs) {
		return ""
	}
	return a.histFilterSubIDs[idx]
}

func (a *guiApp) rebuildHistFilterOptions() {
	if a.cmbHistSub == 0 {
		return
	}
	prev := a.selectedHistFilterSubID()
	sendMsg(a.cmbHistSub, cbResetContent, 0, 0)
	addComboItem(a.cmbHistSub, i18n.T("msg.filter_all_subs"))
	ids := []string{""}
	for _, s := range a.subs {
		addComboItem(a.cmbHistSub, s.DisplayName())
		ids = append(ids, s.ID)
	}
	a.histFilterSubIDs = ids
	sel := 0
	if prev != "" {
		for i, id := range ids {
			if id == prev {
				sel = i
				break
			}
		}
	}
	sendMsg(a.cmbHistSub, cbSetCurSel, uintptr(sel), 0)
}

func (a *guiApp) refreshHistory() {
	if a.mgr != nil {
		a.history = a.mgr.History()
	}
	keepKey := a.selectedHistKey
	if keepKey == "" && a.detailMsg != nil {
		keepKey = core.MessageIdentity(*a.detailMsg)
	}
	query := ""
	if a.editHistSearch != 0 {
		query = getWinText(a.editHistSearch)
	}
	subFilter := a.selectedHistFilterSubID()
	indices := core.FilterMessageIndices(a.history, query, subFilter)
	a.histRowMap = indices
	filterChanged := query != a.lastHistQuery || subFilter != a.lastHistSubFilter
	a.lastHistQuery, a.lastHistSubFilter = query, subFilter

	// 新消息后台到达且筛选条件未变时，记住当前滚动位置，避免列表跳到顶部造成视觉跳动。
	prevTop := -1
	if !filterChanged && isWindowVisible(a.pageHwnds[pageMessages]) {
		prevTop = int(int32(uint32(sendMsg(a.histList, lvmGetTopIndex, 0, 0))))
		if prevTop < 0 {
			prevTop = 0
		}
	}

	a.updatingLists = true
	sendMsg(a.histList, wmSetRedraw, 0, 0)
	a.lvDeleteAll(a.histList)
	for _, mi := range indices {
		m := a.history[mi]
		title := m.Title
		if strings.TrimSpace(title) == "" {
			title = i18n.T("msg.no_title")
		}
		name := m.SubName
		if name == "" {
			name = m.Topic
		}
		a.lvAddRow(a.histList, []string{
			historyTimeLabel(messageTime(m)),
			name,
			oneLine(title),
			core.TruncateRunes(oneLine(m.Body), 140),
		})
	}
	selRow := -1
	if keepKey != "" {
		for row, mi := range indices {
			if core.MessageIdentity(a.history[mi]) == keepKey {
				selRow = row
				break
			}
		}
	}
	if selRow < 0 && len(indices) > 0 {
		selRow = 0
	}
	if selRow >= 0 {
		selectListRow(a.histList, selRow, len(indices), false)
	} else {
		clearListSelection(a.histList)
	}
	if prevTop >= 0 && len(indices) > 0 {
		curTop := int(int32(uint32(sendMsg(a.histList, lvmGetTopIndex, 0, 0))))
		dy := (prevTop - curTop) * a.sc(36)
		if dy != 0 {
			sendMsg(a.histList, lvmScroll, 0, uintptr(int64(int32(dy))))
		}
	}
	sendMsg(a.histList, wmSetRedraw, 1, 0)
	pInvalidateRect.Call(a.histList, 0, 0)
	a.updatingLists = false

	a.histCountText = i18n.Tf("msg.hist_count_fmt", len(indices), len(a.history))
	updateOverlayLabel(a.lblHistEmpty, len(indices) == 0, i18n.T("msg.empty_filtered"))
	if a.currentPage == pageOverview {
		a.refreshOverviewHistList()
		if len(a.history) != a.ovKpiHist {
			a.ovKpiHist = len(a.history)
			if ph := a.pageHwnds[pageOverview]; ph != 0 {
				pInvalidateRect.Call(ph, 0, 0)
			}
		}
	}
	a.detailFromSelection()
}

func (a *guiApp) refreshOverviewHistList() {
	if a.ovHistList == 0 {
		return
	}
	a.ovHistRows = make([]int, 0, len(a.history))
	sendMsg(a.ovHistList, wmSetRedraw, 0, 0)
	a.lvDeleteAll(a.ovHistList)
	for i, m := range a.history {
		title := m.Title
		if strings.TrimSpace(title) == "" {
			title = i18n.T("msg.no_title")
		}
		a.lvAddRow(a.ovHistList, []string{oneLine(title), historyTimeLabel(messageTime(m))})
		a.ovHistRows = append(a.ovHistRows, i)
	}
	sendMsg(a.ovHistList, wmSetRedraw, 1, 0)
	pInvalidateRect.Call(a.ovHistList, 0, 1)
	updateOverlayLabel(a.lblOvHistEmpty, len(a.ovHistRows) == 0, i18n.T("ov.hist_empty_hint"))
}

func (a *guiApp) selectedHistMsgIndex() int {
	if a.histList == 0 {
		return -1
	}
	row := lvSelectedIndex(a.histList)
	if row < 0 || row >= len(a.histRowMap) {
		return -1
	}
	return a.histRowMap[row]
}

func (a *guiApp) detailFromSelection() {
	idx := a.selectedHistMsgIndex()
	if idx < 0 || idx >= len(a.history) {
		a.selectedHistKey = ""
		if a.detailMsg != nil || a.detailShownKey != "" {
			a.detailMsg = nil
			a.detailShownKey = ""
			if a.editDetailBody != 0 {
				setWinText(a.editDetailBody, "")
			}
			if ph := a.pageHwnds[pageMessages]; ph != 0 {
				pInvalidateRect.Call(ph, 0, 0)
			}
		}
		return
	}
	m := a.history[idx]
	key := core.MessageIdentity(m)
	a.detailMsg = &m
	a.selectedHistKey = key
	if key != a.detailShownKey {
		a.detailShownKey = key
		if a.editDetailBody != 0 {
			setWinText(a.editDetailBody, m.Body)
			sendMsg(a.editDetailBody, emSetSel, 0, 0)
			sendMsg(a.editDetailBody, emScrollCaret, 0, 0)
		}
	}
	if ph := a.pageHwnds[pageMessages]; ph != 0 {
		pInvalidateRect.Call(ph, 0, 0)
	}
}

func (a *guiApp) selectHistByKey(key string) {
	for row, mi := range a.histRowMap {
		if mi >= 0 && mi < len(a.history) && core.MessageIdentity(a.history[mi]) == key {
			selectListRow(a.histList, row, len(a.histRowMap), true)
			a.detailFromSelection()
			return
		}
	}
}

// ---------------- 订阅编辑与业务操作 ----------------

func (a *guiApp) beginEditorLoad() {
	a.loadingForm = true
	a.tokenVisible = false
	sendMsg(a.editToken, emSetPasswordChar, 0x2022, 0)
	setWinText(a.btnToggleToken, i18n.T("ed.show_token"))
	a.formError = ""
}

func (a *guiApp) endEditorLoad() {
	a.loadingForm = false
	a.formDirty = false
}

func (a *guiApp) openNewSubscription() {
	a.beginEditorLoad()
	setWinText(a.editServer, core.DefaultServer)
	setWinText(a.editTopic, "")
	setWinText(a.editName, "")
	setWinText(a.editToken, "")
	setCheckbox(a.chkEnabled, true)
	setCheckbox(a.chkMute, false)
	a.editingSubID = ""
	a.endEditorLoad()
	a.switchPage(pageEditor)
	a.setStatus(i18n.T("status.new_sub_hint"))
	pSetFocus.Call(a.editTopic)
}

func (a *guiApp) openEditSubscription(idx int) {
	if idx < 0 || idx >= len(a.subs) {
		return
	}
	s := a.subs[idx]
	a.beginEditorLoad()
	setWinText(a.editServer, displayServerText(s.Server))
	setWinText(a.editTopic, s.Topic)
	setWinText(a.editName, s.Name)
	setWinText(a.editToken, s.Token)
	setCheckbox(a.chkEnabled, s.Enabled)
	setCheckbox(a.chkMute, s.Mute)
	a.editingSubID = s.ID
	a.endEditorLoad()
	a.switchPage(pageEditor)
	pSetFocus.Call(a.editTopic)
	if st, ok := a.statuses[s.ID]; ok && st.Detail != "" {
		a.setStatus(s.DisplayName() + " · " + st.Detail)
	} else {
		a.setStatus(i18n.T("status.editing_sub") + s.DisplayName())
	}
}

func (a *guiApp) toggleTokenVisibility() {
	a.tokenVisible = !a.tokenVisible
	if a.tokenVisible {
		sendMsg(a.editToken, emSetPasswordChar, 0, 0)
		setWinText(a.btnToggleToken, i18n.T("ed.hide_token"))
	} else {
		sendMsg(a.editToken, emSetPasswordChar, 0x2022, 0)
		setWinText(a.btnToggleToken, i18n.T("ed.show_token"))
	}
	pInvalidateRect.Call(a.editToken, 0, 1)
}

func (a *guiApp) readForm() (core.Subscription, error) {
	srv := strings.TrimSpace(getWinText(a.editServer))
	if srv == "" {
		srv = core.DefaultServer
	}
	normSrv, err := core.NormalizeServerURL(srv)
	if err != nil {
		return core.Subscription{}, err
	}
	topic := strings.Trim(strings.TrimSpace(getWinText(a.editTopic)), "/")
	if err := core.ValidateTopic(topic); err != nil {
		return core.Subscription{}, err
	}
	return core.Subscription{
		Server:  normSrv,
		Topic:   topic,
		Name:    strings.TrimSpace(getWinText(a.editName)),
		Token:   strings.TrimSpace(getWinText(a.editToken)),
		Enabled: isChecked(a.chkEnabled),
		Mute:    isChecked(a.chkMute),
	}, nil
}

func (a *guiApp) persistAndApply() error {
	saveErr := a.saveConfig()
	if a.mgr != nil {
		a.mgr.Reconcile(a.subs)
		a.statuses = a.mgr.Statuses()
	}
	a.refreshSubscriptionViews()
	a.updateSummaryOnly()
	pInvalidateRect.Call(a.hwnd, 0, 0)
	if saveErr != nil {
		a.setStatus(i18n.T("status.config_save_fail") + saveErr.Error())
		messageBox(a.hwnd, fmt.Sprintf(i18n.T("dlg.config_save_fail_fmt"), saveErr.Error()), core.AppName, mbOK|mbIconError)
	}
	return saveErr
}

func (a *guiApp) saveEditor() {
	sub, err := a.readForm()
	if err != nil {
		a.formError = i18n.T("status.form_invalid") + err.Error()
		a.setStatus(a.formError)
		pInvalidateRect.Call(a.pageHwnds[pageEditor], 0, 0)
		return
	}
	if a.editingSubID != "" {
		found := false
		for i := range a.subs {
			if a.subs[i].ID == a.editingSubID {
				sub.ID = a.editingSubID
				a.subs[i] = sub
				found = true
				break
			}
		}
		if !found {
			sub.ID = core.NewID()
			a.subs = append(a.subs, sub)
		}
	} else {
		sub.ID = core.NewID()
		a.subs = append(a.subs, sub)
	}
	a.formDirty = false
	if saveErr := a.persistAndApply(); saveErr != nil {
		a.formError = i18n.T("status.form_save_failed")
		pInvalidateRect.Call(a.pageHwnds[pageEditor], 0, 0)
		return
	}
	a.formError = ""
	a.rebuildHistFilterOptions()
	a.switchPage(pageSubs)
	a.selectSubByID(sub.ID, true)
	a.setStatus(i18n.T("status.sub_saved") + sub.DisplayName())
}

func (a *guiApp) handleCommand(id int, code int) {
	if code == enChange {
		switch id {
		case idEditSubSearch:
			if !a.building {
				a.rebuildSubList()
			}
			return
		case idEditHistSearch:
			if !a.building {
				a.refreshHistory()
			}
			return
		case idEditServer, idEditTopic, idEditName, idEditToken:
			if !a.loadingForm {
				a.formDirty = true
				if a.formError != "" {
					a.formError = ""
					if ph := a.pageHwnds[pageEditor]; ph != 0 {
						pInvalidateRect.Call(ph, 0, 0)
					}
					a.setStatus(i18n.T("status.input_updated"))
				}
			}
			return
		default:
			return
		}
	}
	if code == enSetFocus || code == enKillFocus {
		if ph := a.pageHwnds[a.currentPage]; ph != 0 {
			pInvalidateRect.Call(ph, 0, 0)
		}
		return
	}
	if code == cbnSelChange {
		switch id {
		case idCmbSubFilter:
			if !a.building {
				a.rebuildSubList()
			}
		case idCmbHistSub:
			if !a.building {
				a.refreshHistory()
			}
		case idCmbLanguage:
			if !a.building {
				idx := int(int32(uint32(sendMsg(a.cmbLanguage, cbGetCurSel, 0, 0))))
				if idx >= 0 && idx < len(i18n.Supported) {
					a.applyLanguage(i18n.Supported[idx])
				}
			}
		}
		return
	}
	if id == idChkAutoStart {
		a.onToggleAutoStart()
		return
	}
	if id == idChkEnabled || id == idChkMute {
		if !a.loadingForm {
			a.formDirty = true
		}
		return
	}

	switch id {
	case idNavOverview:
		a.requestSwitchPage(pageOverview)
	case idNavMessages:
		a.requestSwitchPage(pageMessages)
	case idNavSubs:
		a.requestSwitchPage(pageSubs)
	case idNavSettings:
		a.requestSwitchPage(pageSettings)
	case idBtnOvAllSubs:
		a.requestSwitchPage(pageSubs)
	case idBtnOvAllHist:
		a.requestSwitchPage(pageMessages)

	case idBtnNewSub:
		a.openNewSubscription()
	case idBtnEditSub:
		if idx := a.selectedSubIndex(); idx >= 0 {
			a.openEditSubscription(idx)
		} else {
			a.setStatus(i18n.T("status.select_sub_edit"))
		}
	case idBtnToggleSub:
		idx := a.selectedSubIndex()
		if idx < 0 || idx >= len(a.subs) {
			a.setStatus(i18n.T("status.select_sub_toggle"))
			return
		}
		idStr := a.subs[idx].ID
		a.subs[idx].Enabled = !a.subs[idx].Enabled
		enabled := a.subs[idx].Enabled
		name := a.subs[idx].DisplayName()
		a.persistAndApply()
		a.selectSubByID(idStr, true)
		if enabled {
			a.setStatus(i18n.T("status.sub_enabled") + name)
		} else {
			a.setStatus(i18n.T("status.sub_disabled") + name)
		}
	case idBtnDelete:
		idx := a.selectedSubIndex()
		if idx < 0 || idx >= len(a.subs) {
			a.setStatus(i18n.T("status.select_sub_del"))
			return
		}
		s := a.subs[idx]
		if messageBox(a.hwnd, i18n.Tf("dlg.delete_sub_msg_fmt", s.DisplayName()), i18n.T("dlg.delete_sub_title"), mbYesNo|mbIconQuestion) == idYes {
			nextID := ""
			if idx+1 < len(a.subs) {
				nextID = a.subs[idx+1].ID
			} else if idx > 0 {
				nextID = a.subs[idx-1].ID
			}
			a.subs = append(a.subs[:idx], a.subs[idx+1:]...)
			a.persistAndApply()
			removedMsgs := 0
			if a.mgr != nil {
				removedMsgs = a.mgr.RemoveMessagesForSub(s.ID)
			}
			a.rebuildHistFilterOptions()
			a.refreshHistory()
			if nextID != "" {
				a.selectSubByID(nextID, false)
			}
			if removedMsgs > 0 {
				a.setStatus(i18n.Tf("status.deleted_sub_with_msgs_fmt", s.DisplayName(), removedMsgs))
			} else {
				a.setStatus(i18n.Tf("status.deleted_sub_fmt", s.DisplayName()))
			}
		}
	case idBtnReconnect, idBtnConnReconnect:
		if a.mgr != nil {
			a.mgr.ReconnectAll()
		}
		a.updateSubStatuses()
		a.setStatus(i18n.T("status.reconnecting_all"))
	case idBtnTest:
		a.sendTestNotification()
	case idBtnSettings:
		if openShellURL("ms-settings:notifications") {
			a.setStatus(i18n.T("status.opened_sys_notify"))
		} else {
			a.setStatus(i18n.T("status.open_sys_notify_failed"))
		}
	case idBtnClearHist:
		if a.mgr != nil {
			a.mgr.ClearHistory()
		} else {
			a.history = nil
		}
		a.detailMsg = nil
		a.detailShownKey = ""
		a.selectedHistKey = ""
		a.refreshHistory()
		a.setStatus(i18n.T("status.history_cleared"))
	case idBtnOpenURL:
		a.openSelectedMessageLink()
	case idBtnCopyMsg:
		if a.detailMsg == nil {
			a.setStatus(i18n.T("status.select_msg_copy"))
			return
		}
		if copyTextToClipboard(a.hwnd, a.detailMsg.Body) {
			a.setStatus(i18n.T("status.copied"))
		} else {
			a.setStatus(i18n.T("status.copy_failed"))
		}
	case idBtnBackSubs, idBtnCancelEdit:
		a.requestSwitchPage(pageSubs)
	case idBtnToggleToken:
		a.toggleTokenVisibility()
	case idBtnSaveEditor:
		a.saveEditor()
	case idBtnOpenConfig:
		if openFolderInExplorer(core.AppDataDir()) {
			a.setStatus(i18n.T("status.opened_config"))
		} else {
			a.setStatus(i18n.T("status.open_config_failed") + core.AppDataDir())
		}
	case idBtnCheckUpdate:
		a.onClickCheckUpdate()
	}
}

func (a *guiApp) openSelectedMessageLink() {
	var m *core.Message
	if a.detailMsg != nil {
		m = a.detailMsg
	} else if idx := a.selectedHistMsgIndex(); idx >= 0 && idx < len(a.history) {
		m = &a.history[idx]
	}
	if m == nil {
		a.setStatus(i18n.T("status.select_msg_first"))
		return
	}
	u := strings.TrimSpace(m.Click)
	if u == "" {
		a.setStatus(i18n.T("status.msg_no_link"))
		return
	}
	if openShellTarget(u) {
		a.setStatus(i18n.T("status.opened_link") + core.TruncateRunes(u, 60))
	} else {
		a.setStatus(i18n.T("status.open_link_failed") + core.TruncateRunes(u, 60))
	}
}

func (a *guiApp) sendTestNotification() {
	if a.notifier == nil {
		a.setStatus(i18n.T("test.notifier_not_ready"))
		return
	}
	attr := i18n.T("test.attr_diag")
	if a.statEnabled > 0 {
		attr = i18n.Tf("test.attr_conn_fmt", a.statConn, a.statEnabled)
	}
	a.ioMu.Lock()
	a.lastBalloonURL = ""
	a.ioMu.Unlock()
	a.notifier.Enqueue(toastJob{
		title:    i18n.T("test.title"),
		body:     i18n.T("test.body"),
		attr:     attr,
		priority: 3,
	})
	a.setStatus(i18n.T("test.sent_status"))
}

// ---------------- 通知、窗口与后台事件 ----------------

func (a *guiApp) handleNotify(lParam uintptr) uintptr {
	if lParam == 0 {
		return 0
	}
	hdr := (*nmHdr)(unsafe.Pointer(lParam))
	if hdr.code == nmCustomDraw {
		if r, ok := a.handleCustomDraw(lParam); ok {
			return r
		}
	}
	switch hdr.hwndFrom {
	case a.subList:
		switch hdr.code {
		case nmDblClk:
			if idx := a.selectedSubIndex(); idx >= 0 {
				a.openEditSubscription(idx)
			}
		case lvnItemChanged:
			if !a.updatingLists {
				a.updateSubToggleText()
			}
		}
	case a.ovSubList:
		if hdr.code == nmDblClk {
			row := lvSelectedIndex(a.ovSubList)
			if row >= 0 && row < len(a.ovSubRows) {
				a.openEditSubscription(a.ovSubRows[row])
			}
		}
	case a.histList:
		switch hdr.code {
		case lvnItemChanged:
			if !a.updatingLists {
				nmlv := (*nmListView)(unsafe.Pointer(lParam))
				if nmlv.uNewState&lvisSelected != 0 {
					a.detailFromSelection()
				}
			}
		case nmDblClk:
			a.openSelectedMessageLink()
		}
	}
	return 0
}

func (a *guiApp) toggleMainWindow() {
	if isWindowVisible(a.hwnd) {
		a.closeAllSelectPopups()
		pShowWindow.Call(a.hwnd, swHide)
		return
	}
	a.showMainWindow()
}

func (a *guiApp) showMainWindow() {
	// 隐藏期间若切换了显示器或调整了缩放/分辨率，先同步当前窗口真实 DPI。
	if r, _, _ := pGetDpiForWindow.Call(a.hwnd); r >= 72 && r <= 600 && int(r) != a.dpi {
		a.dpi = int(r)
		a.rebuildFonts()
		a.rebuildListImageList()
		a.releaseSVGBitmaps()
		a.syncIconsForDPI()
		a.placedRects = make(map[uintptr]winRect)
	}
	a.updateSubStatuses()
	a.refreshHistory()
	// 每次从后台唤出或二次启动唤出都显示在当前鼠标所在显示器的工作区正中央。
	wa := a.cursorMonitorWorkArea()
	var wr winRect
	pGetWindowRect.Call(a.hwnd, uintptr(unsafe.Pointer(&wr)))
	w, h := int(wr.Right-wr.Left), int(wr.Bottom-wr.Top)
	// 保持用户当前窗口尺寸，仅保证不超出目标工作区，然后在工作区正中央居中（避开任务栏）。
	maxW, maxH := int(wa.Right-wa.Left)-a.sc(12), int(wa.Bottom-wa.Top)-a.sc(12)
	w, h = minInt(w, maxW), minInt(h, maxH)
	x := int(wa.Left) + (int(wa.Right-wa.Left)-w)/2
	y := int(wa.Top) + (int(wa.Bottom-wa.Top)-h)/2
	pSetWindowPos.Call(a.hwnd, 0, uintptr(int64(x)), uintptr(int64(y)), uintptr(w), uintptr(h), uintptr(swpNoZOrder|swpNoActivate|swpNoRedraw))
	a.layout()
	pShowWindow.Call(a.hwnd, swShow)
	pUpdateWindow.Call(a.hwnd)
	pSetForegroundWindow.Call(a.hwnd)
	pBringWindowToTop.Call(a.hwnd)
}

func (a *guiApp) cursorMonitorWorkArea() winRect {
	var pt winPoint
	r, _, _ := pGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	runtime.KeepAlive(&pt)
	if r != 0 {
		if hm := monitorFromCoords(pt.X, pt.Y); hm != 0 {
			return workAreaOfMonitor(hm)
		}
	}
	return workAreaForWindow(a.hwnd)
}

// fitWindowIntoWorkArea 保证窗口不会超出所在显示器工作区（分辨率降低、任务栏变化或高缩放屏上尤其重要）。
func (a *guiApp) fitWindowIntoWorkArea() {
	if a.hwnd == 0 {
		return
	}
	var wr winRect
	pGetWindowRect.Call(a.hwnd, uintptr(unsafe.Pointer(&wr)))
	w, h := int(wr.Right-wr.Left), int(wr.Bottom-wr.Top)
	wa := workAreaForWindow(a.hwnd)
	margin := a.sc(8)
	maxW := maxInt(120, int(wa.Right-wa.Left)-margin)
	maxH := maxInt(120, int(wa.Bottom-wa.Top)-margin)
	newW, newH := minInt(w, maxW), minInt(h, maxH)
	flags := uintptr(swpNoMove | swpNoZOrder | swpNoActivate | swpNoRedraw)
	if newW != w || newH != h {
		pSetWindowPos.Call(a.hwnd, 0, 0, 0, uintptr(newW), uintptr(newH), flags)
	}
}

func (a *guiApp) hideToTray() {
	a.closeAllSelectPopups()
	pShowWindow.Call(a.hwnd, swHide)
}

func (a *guiApp) handleTrayEvent(lParam uintptr) {
	switch uint32(lParam) {
	case wmLButtonUp:
		a.toggleMainWindow()
	case wmLButtonDbl:
		a.showMainWindow()
	case wmRButtonUp, wmContextMenu:
		visible := isWindowVisible(a.hwnd)
		cmd := showTrayMenu(a.hwnd, visible)
		a.handleTrayMenuCommand(cmd)
	case ninBalloonUserClick:
		a.ioMu.Lock()
		u := a.lastBalloonURL
		a.ioMu.Unlock()
		if strings.TrimSpace(u) != "" {
			openShellTarget(u)
		} else {
			a.showMainWindow()
		}
	}
}

func (a *guiApp) handleTrayMenuCommand(cmd int) {
	switch cmd {
	case menuOpen:
		a.toggleMainWindow()
	case menuReconnect:
		if a.mgr != nil {
			a.mgr.ReconnectAll()
		}
		a.updateSubStatuses()
		a.setStatus(i18n.T("status.reconnecting_all"))
	case menuTest:
		a.sendTestNotification()
	case menuSettings:
		a.showMainWindow()
		a.requestSwitchPage(pageSettings)
	case menuExit:
		pDestroyWindow.Call(a.hwnd)
	}
}

func (a *guiApp) handleWMDpiChanged(wParam, lParam uintptr) uintptr {
	newDPI := int(uint16(wParam & 0xFFFF))
	if newDPI < 72 || newDPI > 600 {
		newDPI = a.dpi
	}
	// 先切换 DPI、字体与行高，再设置建议外框；防止 WM_SIZE 先按旧 DPI 布局出一帧。
	if newDPI != a.dpi {
		a.closeAllSelectPopups()
		a.dpi = newDPI
		a.rebuildFonts()
		a.rebuildListImageList()
		a.releaseSVGBitmaps()
		if a.hIcon != 0 || a.hIconSm != 0 || a.hIconTray != 0 {
			a.syncIconsForDPI()
		}
		a.placedRects = make(map[uintptr]winRect)
	} else {
		// DPI 未变但窗口位置被系统建议移动（跨屏拖动）时，同步关闭浮层防止错位残留。
		a.closeAllSelectPopups()
	}
	if lParam != 0 {
		r := (*winRect)(unsafe.Pointer(lParam))
		rw, rh := int(r.Right-r.Left), int(r.Bottom-r.Top)
		wa := workAreaNearRect(*r)
		margin := a.sc(8)
		maxW := maxInt(120, int(wa.Right-wa.Left)-margin)
		maxH := maxInt(120, int(wa.Bottom-wa.Top)-margin)
		if rw > maxW {
			rw = maxW
		}
		if rh > maxH {
			rh = maxH
		}
		pSetWindowPos.Call(a.hwnd, 0,
			uintptr(int64(r.Left)), uintptr(int64(r.Top)),
			uintptr(rw), uintptr(rh),
			uintptr(swpNoZOrder|swpNoActivate))
	}
	a.layout()
	pInvalidateRect.Call(a.hwnd, 0, 0)
	if ph := a.pageHwnds[a.currentPage]; ph != 0 {
		pInvalidateRect.Call(ph, 0, 0)
	}
	return 0
}

func wndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case wmCreate:
		if g != nil {
			g.hwnd = hwnd
			g.buildControls(hwnd)
		}
		return 0
	case wmEraseBkgnd:
		return 1
	case wmPaint:
		if g != nil {
			g.paintMain()
			return 0
		}
	case wmGetMinMaxInfo:
		if lParam != 0 && g != nil {
			mmi := (*minMaxInfo)(unsafe.Pointer(lParam))
			r := winRect{Right: int32(scaleDPI(minClientW, g.dpi)), Bottom: int32(scaleDPI(minClientH, g.dpi))}
			style := uint32(wsOverlapped | wsCaption | wsSysMenu | wsMinimizeBox | wsMaximizeBox | wsThickFrame)
			adjustWindowRectForDPI(&r, style, 0, g.dpi)
			mw, mh := int(r.Right-r.Left), int(r.Bottom-r.Top)
			// 低分辨率或高缩放显示器上，最小尺寸也不能大于工作区，避免窗口被强制卡在屏幕外。
			wa := workAreaForWindow(hwnd)
			mw = minInt(mw, int(wa.Right-wa.Left))
			mh = minInt(mh, int(wa.Bottom-wa.Top))
			mmi.PtMinTrackSize.X = int32(maxInt(120, mw))
			mmi.PtMinTrackSize.Y = int32(maxInt(120, mh))
		}
		return 0
	case wmTrayCallback:
		if g != nil {
			g.handleTrayEvent(lParam)
		}
		return 0
	case wmContextMenu:
		if g != nil && wParam == hwnd {
			cmd := showTrayMenu(g.hwnd, isWindowVisible(g.hwnd))
			g.handleTrayMenuCommand(cmd)
			return 0
		}
	case wmMeasureItem:
		if g != nil {
			return g.handleMeasureItem(lParam)
		}
		return 0
	case wmDrawItem:
		if g != nil {
			return g.handleDrawItem(lParam)
		}
		return 0
	case wmActivateApp:
		if g != nil && wParam == 0 {
			g.closeAllSelectPopups()
		}
	case wmAppShowMain:
		if g != nil {
			g.showMainWindow()
		}
		return 0
	case wmAppSubStatus:
		if g != nil {
			atomic.StoreInt32(&g.statusPending, 0)
			g.updateSubStatuses()
		}
		return 0
	case wmAppHistChanged:
		if g != nil {
			if isWindowVisible(g.hwnd) {
				g.refreshHistory()
			} else if g.mgr != nil {
				g.history = g.mgr.History()
			}
		}
		return 0
	case wmAppToastNote:
		if g != nil {
			g.ioMu.Lock()
			note := g.lastToastNote
			g.ioMu.Unlock()
			if note != "" {
				g.setStatus(note)
			}
		}
		return 0
	case wmAppUpdateEvent:
		if g != nil {
			g.drainUpdateEvents()
		}
		return 0
	case wmCommand:
		id := int(uint16(wParam & 0xFFFF))
		if id == menuExit {
			pDestroyWindow.Call(hwnd)
			return 0
		}
		if g != nil {
			g.handleCommand(id, int(uint16(wParam>>16)))
		}
		return 0
	case wmNotify:
		if g != nil {
			return g.handleNotify(lParam)
		}
	case wmCtlColorEdit, wmCtlColorListBox, wmCtlColorBtn, wmCtlColorStatic:
		if g != nil {
			return g.handleCtlColor(msg, wParam)
		}
	case wmDisplayChange:
		if g != nil {
			g.fitWindowIntoWorkArea()
			g.layout()
			pInvalidateRect.Call(hwnd, 0, 0)
		}
		return 0
	case wmMove:
		if g != nil {
			g.closeAllSelectPopups()
		}
		return 0
	case wmSize:
		if g != nil {
			if wParam == sizeMinimized {
				g.closeAllSelectPopups()
			} else {
				g.layout()
			}
		}
		return 0
	case wmDpiChanged:
		if g != nil {
			return g.handleWMDpiChanged(wParam, lParam)
		}
		return 0
	case wmClose:
		if g != nil {
			g.hideToTray()
		} else {
			pShowWindow.Call(hwnd, swHide)
		}
		return 0
	case wmDestroy:
		removeTrayIcon(hwnd)
		pPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return r
}
