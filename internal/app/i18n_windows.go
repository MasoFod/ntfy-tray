//go:build windows

package app

import (
	"github.com/MasoFod/ntfy-tray/internal/core"
	"github.com/MasoFod/ntfy-tray/internal/i18n"
)

func subFilterLabels() []string {
	return []string{
		i18n.T("subs.filter.all"),
		i18n.T("subs.filter.connected"),
		i18n.T("subs.filter.attention"),
		i18n.T("subs.filter.stopped"),
		i18n.T("subs.filter.muted"),
	}
}

func languageComboIndex() int {
	if i18n.Current() == i18n.LangEN {
		return 1
	}
	return 0
}

func (a *guiApp) configFilePath() string {
	if a.cfgPath != "" {
		return a.cfgPath
	}
	return core.ConfigFilePath()
}

// saveConfig 持久化当前语言与订阅列表，避免更新订阅或切换语言时覆盖彼此的字段。
func (a *guiApp) saveConfig() error {
	return core.SaveConfig(a.configFilePath(), core.Config{
		Language:      i18n.Current(),
		Subscriptions: a.subs,
	})
}

// applyLanguage 切换界面语言：立即生效并写入 config.json，无需重启应用。
func (a *guiApp) applyLanguage(lang string) {
	norm := i18n.NormalizeLanguage(lang)
	changed := norm != i18n.Current()
	i18n.SetLanguage(norm)

	if a.cmbLanguage != 0 {
		sendMsg(a.cmbLanguage, cbSetCurSel, uintptr(languageComboIndex()), 0)
	}
	if !changed {
		return
	}

	saveErr := a.saveConfig()
	a.refreshLocalizedUI()
	if saveErr != nil {
		messageBox(a.hwnd, i18n.Tf("dlg.lang_save_failed_fmt", saveErr.Error()), core.AppName, mbOK|mbIconWarning)
	}
}

// refreshLocalizedUI 在不销毁任何子控件的情况下刷新界面全部可见文本。
// 保留当前页面、编辑表单输入、列表筛选条件与选中行。
func (a *guiApp) refreshLocalizedUI() {
	if a.hwnd == 0 {
		return
	}
	a.closeAllSelectPopups()

	// 左侧导航与顶部窗口标题。
	setWinText(a.navOverview, i18n.T("nav.overview"))
	setWinText(a.navMessages, i18n.T("nav.messages"))
	setWinText(a.navSubs, i18n.T("nav.subs"))
	setWinText(a.navSettings, i18n.T("nav.settings"))
	setWinText(a.hwnd, core.AppName)

	// 概览页。
	setWinText(a.ovAllSubsBtn, i18n.T("ov.manage_all"))
	setWinText(a.ovAllHistBtn, i18n.T("ov.view_all"))
	a.lvSetColumnTitles(a.ovSubList, []string{i18n.T("col.name"), i18n.T("col.topic"), i18n.T("col.status")})
	a.lvSetColumnTitles(a.ovHistList, []string{i18n.T("col.title"), i18n.T("col.time")})

	// 订阅管理页（保留状态筛选下拉的当前选中项）。
	setEditCue(a.editSubSearch, i18n.T("subs.search_cue"))
	if a.cmbSubFilter != 0 {
		filterIdx := int(int32(uint32(sendMsg(a.cmbSubFilter, cbGetCurSel, 0, 0))))
		if filterIdx < 0 || filterIdx >= 5 {
			filterIdx = 0
		}
		sendMsg(a.cmbSubFilter, cbResetContent, 0, 0)
		for _, label := range subFilterLabels() {
			addComboItem(a.cmbSubFilter, label)
		}
		sendMsg(a.cmbSubFilter, cbSetCurSel, uintptr(filterIdx), 0)
	}
	setWinText(a.btnReconnect, i18n.T("subs.reconnect_all"))
	setWinText(a.btnNewSub, i18n.T("subs.new"))
	setWinText(a.btnEditSub, i18n.T("btn.edit"))
	setWinText(a.btnDeleteSub, i18n.T("btn.delete"))
	a.lvSetColumnTitles(a.subList, []string{i18n.T("col.name"), i18n.T("col.server"), i18n.T("col.topic"), i18n.T("col.mode"), i18n.T("col.status")})

	// 消息中心页。
	setEditCue(a.editHistSearch, i18n.T("msg.search_cue"))
	setWinText(a.btnClearHist, i18n.T("msg.clear"))
	setWinText(a.btnCopyMsg, i18n.T("msg.copy_body"))
	setWinText(a.btnOpenURL, i18n.T("msg.open_link"))
	a.lvSetColumnTitles(a.histList, []string{i18n.T("col.time"), i18n.T("col.source"), i18n.T("col.title"), i18n.T("col.summary")})
	a.rebuildHistFilterOptions()

	// 订阅编辑页（保留表单输入内容、脏标记与令牌可见性）。
	setWinText(a.btnBackSubs, i18n.T("ed.back"))
	setEditCue(a.editName, i18n.T("ed.cue_name"))
	setEditCue(a.editTopic, i18n.T("ed.cue_topic"))
	setEditCue(a.editToken, i18n.T("ed.cue_token"))
	if a.tokenVisible {
		setWinText(a.btnToggleToken, i18n.T("ed.hide_token"))
	} else {
		setWinText(a.btnToggleToken, i18n.T("ed.show_token"))
	}
	setWinText(a.chkEnabled, i18n.T("ed.enabled_chk"))
	setWinText(a.chkMute, i18n.T("ed.mute_chk"))
	setWinText(a.btnSaveEditor, i18n.T("ed.save"))
	setWinText(a.btnCancelEdit, i18n.T("ed.cancel"))

	// 设置与工具页。
	setWinText(a.btnTest, i18n.T("set.test_notify"))
	setWinText(a.btnSettings, i18n.T("set.sys_notify"))
	setWinText(a.btnConnReconnect, i18n.T("set.reconnect_all"))
	setWinText(a.btnOpenConfig, i18n.T("set.open_config"))
	setWinText(a.chkAutoStart, i18n.T("set.auto_start"))
	if a.cmbLanguage != 0 {
		sendMsg(a.cmbLanguage, cbSetCurSel, uintptr(languageComboIndex()), 0)
	}
	a.refreshUpdateButtonText()
	a.refreshUpdateStatusText()

	// 重新生成列表内容、计数与状态颜色。
	a.rebuildSubList()
	a.rebuildOverviewSubList()
	a.refreshHistory()
	a.refreshOverviewHistList()
	a.updateSubToggleText()
	a.updateSummaryOnly()

	switch a.currentPage {
	case pageOverview:
		a.setStatus(i18n.T("status.page_overview"))
	case pageMessages:
		a.setStatus(i18n.T("status.page_messages"))
	case pageSubs:
		a.setStatus(i18n.T("status.page_subs"))
	case pageSettings:
		a.setStatus(i18n.T("status.page_settings"))
	case pageEditor:
		a.setStatus(i18n.T("ed.back_note"))
	}

	// 部分按钮宽度按语言自适应，清空位置缓存后强制重新排布并整窗刷新。
	a.placedRects = make(map[uintptr]winRect)
	a.layout()
	pRedrawWindow.Call(a.hwnd, 0, 0, uintptr(rdwInvalidate|rdwErase|rdwFrame|rdwAllChildren))
	for _, ph := range a.pageHwnds {
		if ph != 0 {
			pRedrawWindow.Call(ph, 0, 0, uintptr(rdwInvalidate|rdwErase|rdwAllChildren))
		}
	}
	for _, h := range []uintptr{a.subList, a.ovSubList, a.histList, a.ovHistList} {
		if h != 0 {
			pRedrawWindow.Call(h, 0, 0, uintptr(rdwInvalidate|rdwErase|rdwFrame|rdwAllChildren))
		}
	}
}
