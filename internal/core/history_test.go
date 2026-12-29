package core

import (
	"path/filepath"
	"testing"
	"time"
)

func testHistorySubs() []Subscription {
	return []Subscription{
		{ID: "s1", Name: "告警", Server: "https://ntfy.sh", Topic: "alerts", Enabled: false},
		{ID: "s2", Name: "运维", Server: "https://ntfy.sh", Topic: "ops", Enabled: false},
	}
}

func TestHistoryPersistRoundtripAndDedupAcrossRestart(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "history.json")
	subs := testHistorySubs()
	now := time.Now().Unix()

	m1 := NewManager()
	m1.Reconcile(subs) // 未启用订阅不会发起网络连接，仅填充 m.subs
	if err := m1.LoadHistory(path, subs); err != nil {
		t.Fatalf("LoadHistory on missing file: %v", err)
	}
	h1 := &subHandle{sub: subs[0]}
	h2 := &subHandle{sub: subs[1]}
	for _, tc := range []struct {
		h    *subHandle
		id   string
		time int64
		body string
	}{
		{h1, "m1", now - 300, "first"},
		{h1, "m2", now - 200, "second"},
		{h2, "m3", now - 100, "third"},
	} {
		if _, ok := m1.recordMessage(tc.h, Message{ID: tc.id, Time: tc.time, Body: tc.body}, true); !ok {
			t.Fatalf("recordMessage %s not added", tc.id)
		}
	}
	m1.SaveHistoryNow()

	m2 := NewManager()
	m2.Reconcile(subs)
	if err := m2.LoadHistory(path, subs); err != nil {
		t.Fatalf("second LoadHistory: %v", err)
	}
	defer m2.SaveHistoryNow()

	got := m2.History()
	if len(got) != 3 || got[0].ID != "m3" || got[1].ID != "m2" || got[2].ID != "m1" {
		t.Fatalf("unexpected persisted history order/content: %+v", got)
	}
	if got[0].Body != "third" || got[0].SubName != "运维" || got[0].Server != "https://ntfy.sh" {
		t.Fatalf("persisted metadata missing: %+v", got[0])
	}
	// 重启后从服务端补收缓存历史时，磁盘里已有的消息 ID 不应重复入库。
	if _, ok := m2.recordMessage(h1, Message{ID: "m1", Time: now - 300, Body: "duplicate"}, true); ok {
		t.Fatal("dedup did not survive restart for persisted message ID")
	}
	if len(m2.History()) != 3 {
		t.Fatalf("duplicate after restart entered history: %d", len(m2.History()))
	}
}

func TestHistoryDebounceAutoSaveToDisk(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "history.json")
	subs := testHistorySubs()

	m := NewManager()
	m.Reconcile(subs)
	if err := m.LoadHistory(path, subs); err != nil {
		t.Fatal(err)
	}
	defer m.SaveHistoryNow()

	m.recordMessage(&subHandle{sub: subs[0]}, Message{ID: "auto1", Time: time.Now().Unix(), Body: "auto"}, false)

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		msgs, err := loadHistoryFile(path)
		if err == nil && len(msgs) == 1 && msgs[0].ID == "auto1" {
			return // 未调用 SaveHistoryNow 的情况下防抖定时器已自动写盘
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("history was not auto-saved to disk by debounce timer")
}

func TestHistoryRemoveSubscriptionDeletesItsMessagesOnDisk(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "history.json")
	subs := testHistorySubs()
	now := time.Now().Unix()

	m := NewManager()
	m.Reconcile(subs)
	if err := m.LoadHistory(path, subs); err != nil {
		t.Fatal(err)
	}
	h1, h2 := &subHandle{sub: subs[0]}, &subHandle{sub: subs[1]}
	m.recordMessage(h1, Message{ID: "a1", Time: now - 30, Body: "a"}, false)
	m.recordMessage(h1, Message{ID: "a2", Time: now - 20, Body: "b"}, false)
	m.recordMessage(h2, Message{ID: "b1", Time: now - 10, Body: "c"}, false)
	m.SaveHistoryNow()

	removed := m.RemoveMessagesForSub("s1")
	if removed != 2 {
		t.Fatalf("RemoveMessagesForSub removed = %d, want 2", removed)
	}
	if got := m.History(); len(got) != 1 || got[0].ID != "b1" {
		t.Fatalf("memory history after removal: %+v", got)
	}
	diskMsgs, err := loadHistoryFile(path)
	if err != nil || len(diskMsgs) != 1 || diskMsgs[0].SubID != "s2" {
		t.Fatalf("disk history not updated immediately on delete: %+v err=%v", diskMsgs, err)
	}

	// 订阅被移除后，旧连接晚到的消息也不能再写回历史（先更新 m.subs 模拟 Reconcile 移除）。
	onlyS2 := subs[1:]
	m.Reconcile(onlyS2)
	if _, ok := m.recordMessage(h1, Message{ID: "zombie", Time: now, Body: "late"}, false); ok {
		t.Fatal("late message from deleted subscription was recorded")
	}
	// 同一 topic 删除后重新添加（新 SubID），旧去重键已清理，服务端重发的历史消息能正常入库。
	subsAfterReadd := []Subscription{onlyS2[0], {ID: "s1-new", Server: "https://ntfy.sh", Topic: "alerts", Enabled: false}}
	m.Reconcile(subsAfterReadd)
	if _, ok := m.recordMessage(&subHandle{sub: subsAfterReadd[1]}, Message{ID: "a1", Time: now - 30, Body: "re-fetched"}, true); !ok {
		t.Fatal("dedup key from deleted subscription blocked re-added subscription history")
	}
}

func TestHistoryClearHistoryWritesEmptyToDiskAndFiltersOrphans(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "history.json")
	subs := testHistorySubs()

	// 预置含孤儿订阅历史（SubID 为已不存在的 "deleted-sub"）的文件。
	now := time.Now()
	seed := []Message{
		{ID: "keep1", SubID: "s1", Time: now.Add(-time.Minute).Unix(), Body: "keep"},
		{ID: "orphan", SubID: "deleted-sub", Time: now.Add(-2 * time.Minute).Unix(), Body: "orphan"},
	}
	if err := saveHistoryFile(path, seed); err != nil {
		t.Fatal(err)
	}

	m := NewManager()
	if err := m.LoadHistory(path, subs[:1]); err != nil {
		t.Fatal(err)
	}
	if got := m.History(); len(got) != 1 || got[0].ID != "keep1" {
		t.Fatalf("orphan messages not filtered on load: %+v", got)
	}
	if diskMsgs, err := loadHistoryFile(path); err != nil || len(diskMsgs) != 1 {
		t.Fatalf("orphan messages not cleaned from disk file: %+v err=%v", diskMsgs, err)
	}

	m.ClearHistory()
	if len(m.History()) != 0 {
		t.Fatal("ClearHistory left memory items")
	}
	if diskMsgs, err := loadHistoryFile(path); err != nil || len(diskMsgs) != 0 {
		t.Fatalf("ClearHistory did not empty disk file: %+v err=%v", diskMsgs, err)
	}
}
