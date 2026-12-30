//go:build windows

package app

import (
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"unsafe"

	"github.com/MasoFod/ntfy-tray/internal/core"
	"github.com/MasoFod/ntfy-tray/internal/i18n"
)

func getColumnHeaderText(t *testing.T, list uintptr, col int) string {
	t.Helper()
	buf := make([]uint16, 256)
	lc := lvColumnW{
		mask:       lvCFText,
		pszText:    &buf[0],
		cchTextMax: int32(len(buf)),
	}
	r := sendMsg(list, lvmGetColumnW, uintptr(col), uintptr(unsafe.Pointer(&lc)))
	runtime.KeepAlive(buf)
	if r == 0 {
		t.Fatalf("LVM_GETCOLUMNW failed for col %d", col)
	}
	return syscall.UTF16ToString(buf)
}

func TestLanguageSwitchLiveOnRealControls(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	prevLang := i18n.Current()
	defer i18n.SetLanguage(prevLang)
	i18n.SetLanguage(i18n.LangZhCN)

	pSetProcessDpiAwarenessContext.Call(^uintptr(3))
	icc := initCommonControlsEx{
		DwSize: uint32(unsafe.Sizeof(initCommonControlsEx{})),
		DwICC:  iccListViewClasses | iccStandardClasses,
	}
	pInitCommonControlsEx.Call(uintptr(unsafe.Pointer(&icc)))

	oldG := g
	defer func() { g = oldG }()

	hInst, _, _ := pGetModuleHandleW.Call(0)
	if !registerUIClasses(hInst) {
		t.Fatal("registerUIClasses failed")
	}

	mgr := core.NewManager()
	subs := []core.Subscription{
		{ID: "s1", Name: "Ops Alerts", Server: "https://ntfy.sh", Topic: "alerts", Enabled: false, Mute: true},
		{ID: "s2", Name: "Home", Server: "https://ntfy.sh", Topic: "home", Enabled: false},
	}
	statuses := map[string]core.StatusInfo{
		"s1": {State: core.StateStopped},
		"s2": {State: core.StateStopped},
	}
	msgs := []core.Message{
		{ID: "m1", SubID: "s1", SubName: "Ops Alerts", Topic: "alerts", Title: "CPU high", Body: "load > 5", Time: 1700000000},
	}
	mgr.SeedState(subs, statuses, msgs)

	cfgPath := filepath.Join(t.TempDir(), "config.json")
	app := &guiApp{
		mgr:      mgr,
		dpi:      96,
		subs:     subs,
		statuses: map[string]core.StatusInfo{},
		cfgPath:  cfgPath,
	}
	g = app

	clsName, _ := syscall.UTF16FromString("NtfyTrayI18nProbeWindow")
	wc := wndClassExW{
		CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		LpfnWndProc:   syscall.NewCallback(wndProc),
		HInstance:     hInst,
		LpszClassName: &clsName[0],
	}
	if atom, _, _ := pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); atom == 0 {
		t.Fatal("failed to register i18n probe class")
	}
	defer pTestUnregisterCls.Call(uintptr(unsafe.Pointer(&clsName[0])))

	// 不设置 wsVisible，所有窗口句柄保持隐藏，不在桌面闪现。
	dwStyle := uint32(wsOverlapped | wsCaption | wsSysMenu | wsMinimizeBox | wsMaximizeBox | wsThickFrame)
	hwnd, _, _ := pCreateWindowExW.Call(0, uintptr(unsafe.Pointer(&clsName[0])), 0, uintptr(dwStyle), 30, 30, 1200, 760, 0, 0, hInst, 0)
	runtime.KeepAlive(clsName)
	if hwnd == 0 {
		t.Fatal("failed to create probe window")
	}
	defer func() {
		app.releaseResources()
		pDestroyWindow.Call(hwnd)
		var m winMSG
		for {
			pr, _, _ := pTestPeekMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0x0012, 0x0012, 1)
			if pr == 0 {
				break
			}
		}
	}()
	app.hwnd = hwnd

	// 初始为中文界面。
	if got := getWinText(app.navOverview); got != "概览" {
		t.Fatalf("initial navOverview = %q, want 概览", got)
	}
	if got := getColumnHeaderText(t, app.subList, 0); got != "名称" {
		t.Fatalf("initial subList col0 = %q", got)
	}

	// 在编辑页制造未保存草稿，并在订阅列表选择筛选条件，验证切语言后不丢失。
	app.switchPage(pageSubs)
	sendMsg(app.cmbSubFilter, cbSetCurSel, 3, 0) // "已停用" (index 3)
	app.openEditSubscription(0)
	setWinText(app.editTopic, "my-draft-topic")
	app.formDirty = true
	app.switchPage(pageSettings)

	// 模拟用户在设置页把语言切换为 English。
	sendMsg(app.cmbLanguage, cbSetCurSel, 1, 0)
	app.handleCommand(idCmbLanguage, cbnSelChange)

	if i18n.Current() != i18n.LangEN {
		t.Fatalf("language after switch = %q, want en", i18n.Current())
	}
	if got := getWinText(app.navOverview); got != "Overview" {
		t.Errorf("navOverview after switch = %q, want Overview", got)
	}
	if got := getWinText(app.navSubs); got != "Subscriptions" {
		t.Errorf("navSubs after switch = %q", got)
	}
	if got := getWinText(app.btnNewSub); got != "New Subscription" {
		t.Errorf("btnNewSub = %q", got)
	}
	if got := getWinText(app.btnSaveEditor); got != "Save & Apply" {
		t.Errorf("btnSaveEditor = %q", got)
	}
	if got := getWinText(app.chkAutoStart); got != "Start with Windows" {
		t.Errorf("chkAutoStart = %q", got)
	}
	if got := getWinText(app.chkEnabled); got != "Enabled" {
		t.Errorf("chkEnabled = %q", got)
	}
	if got := app.selectStateOf(app.cmbLanguage).cur; got != 1 {
		t.Errorf("cmbLanguage cur = %d, want 1", got)
	}
	if got := getColumnHeaderText(t, app.subList, 0); got != "Name" {
		t.Errorf("subList header col0 after switch = %q, want Name", got)
	}
	if got := getColumnHeaderText(t, app.histList, 3); got != "Preview" {
		t.Errorf("histList header col3 after switch = %q, want Preview", got)
	}
	if got := getColumnHeaderText(t, app.ovSubList, 2); got != "Status" {
		t.Errorf("ovSubList header col2 after switch = %q, want Status", got)
	}
	// 当前筛选 index=3 为 Stopped（两条订阅均未启用），列表应保留 2 行 Stopped 状态。
	if len(app.subRowMap) != 2 {
		t.Errorf("expected filter Stopped to keep 2 subs, got %d rows (filter cur=%d)", len(app.subRowMap), app.selectStateOf(app.cmbSubFilter).cur)
	}
	if got := app.cachedCellText(app.subList, 0, 4); got != "Stopped" {
		t.Errorf("status cell text = %q, want Stopped", got)
	}

	// 验证表单草稿、脏标记、筛选选中项均保留。
	if got := getWinText(app.editTopic); got != "my-draft-topic" {
		t.Errorf("draft editTopic lost: %q", got)
	}
	if !app.formDirty {
		t.Error("formDirty should be preserved across language switch")
	}
	if got := int(int32(uint32(sendMsg(app.cmbSubFilter, cbGetCurSel, 0, 0)))); got != 3 {
		t.Errorf("cmbSubFilter selection = %d, want 3", got)
	}

	// 验证语言已写入临时 config.json，且订阅列表完整。
	saved, err := core.LoadConfig(cfgPath)
	if err != nil {
		t.Fatalf("load saved config: %v", err)
	}
	if saved.Language != i18n.LangEN {
		t.Errorf("persisted Language = %q, want en", saved.Language)
	}
	if len(saved.Subscriptions) != 2 || saved.Subscriptions[0].ID != "s1" {
		t.Errorf("persisted subscriptions corrupted: %+v", saved.Subscriptions)
	}

	// 再触发一次普通订阅持久化（如保存订阅），语言设置不能被覆盖回中文。
	app.subs[0].Name = "Ops Alerts Renamed"
	if err := app.persistAndApply(); err != nil {
		t.Fatalf("persistAndApply failed: %v", err)
	}
	saved2, err := core.LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if saved2.Language != i18n.LangEN {
		t.Errorf("persistAndApply overwrote Language = %q, want en", saved2.Language)
	}

	// 英文界面下遍历各页面并缩放窗口，确保切换后的真实子控件不重叠。
	pages := []pageID{pageOverview, pageMessages, pageSubs, pageSettings}
	for _, sz := range [][2]int{{1200, 760}, {900, 540}} {
		pSetWindowPos.Call(hwnd, 0, 20, 20, uintptr(sz[0]), uintptr(sz[1]), uintptr(swpNoZOrder|swpNoActivate))
		for _, p := range pages {
			app.switchPage(p)
			assertRealChildrenNoOverlap(t, "English page", app.pageHwnds[p])
		}
		app.openNewSubscription()
		assertRealChildrenNoOverlap(t, "English editor", app.pageHwnds[pageEditor])
	}

	// 切回简体中文。
	sendMsg(app.cmbLanguage, cbSetCurSel, 0, 0)
	app.handleCommand(idCmbLanguage, cbnSelChange)
	if i18n.Current() != i18n.LangZhCN {
		t.Fatalf("expected zh-CN after switching back, got %s", i18n.Current())
	}
	if got := getWinText(app.navOverview); got != "概览" {
		t.Errorf("navOverview after switching back = %q", got)
	}
	savedBack, err := core.LoadConfig(cfgPath)
	if err != nil || savedBack.Language != i18n.LangZhCN {
		t.Errorf("expected persisted zh-CN, got %+v err=%v", savedBack, err)
	}
}
