package core

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestNormalizeServerURL(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", "https://ntfy.sh"},
		{"ntfy.sh", "https://ntfy.sh"},
		{"ntfy.sh/", "https://ntfy.sh"},
		{"http://192.168.1.10:8080/", "http://192.168.1.10:8080"},
		{"192.168.1.10:8080", "http://192.168.1.10:8080"},
		{"localhost:8080", "http://localhost:8080"},
		{"nas:8080/ntfy", "http://nas:8080/ntfy"},
		{"https://example.com/ntfy/", "https://example.com/ntfy"},
	}
	for _, tc := range cases {
		got, err := NormalizeServerURL(tc.in)
		if err != nil {
			t.Fatalf("normalizeServerURL(%q) unexpected err: %v", tc.in, err)
		}
		if got != tc.want {
			t.Errorf("normalizeServerURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	for _, bad := range []string{"ftp://example.com", "http://"} {
		if _, err := NormalizeServerURL(bad); err == nil {
			t.Errorf("normalizeServerURL(%q) expected error", bad)
		}
	}
}

func TestSubscribeURL(t *testing.T) {
	u, err := subscribeURL("https://ntfy.sh", "alerts", 0)
	if err != nil || u != "https://ntfy.sh/alerts/json" {
		t.Fatalf("got %q err %v", u, err)
	}

	u, err = subscribeURL("http://192.168.1.10:8080/ntfy/", "/team/ops/", 1700000000)
	if err != nil || u != "http://192.168.1.10:8080/ntfy/team/ops/json?since=1700000000" {
		t.Fatalf("got %q err %v", u, err)
	}

	u, err = subscribeURL("ntfy.sh", "主题", 0)
	if err != nil || !strings.Contains(u, "/%E4%B8%BB%E9%A2%98/json") {
		t.Fatalf("unicode topic url = %q err %v", u, err)
	}

	if _, err := subscribeURL("ntfy.sh", "bad topic", 0); err == nil {
		t.Fatal("topic with space should fail")
	}
}

func TestSubscriptionUnmarshalDefaultEnabled(t *testing.T) {
	var s Subscription
	if err := json.Unmarshal([]byte(`{"topic":"a"}`), &s); err != nil {
		t.Fatal(err)
	}
	if !s.Enabled {
		t.Fatal("Enabled should default to true when omitted")
	}
	if err := json.Unmarshal([]byte(`{"topic":"a","enabled":false,"mute":true}`), &s); err != nil {
		t.Fatal(err)
	}
	if s.Enabled || !s.Mute {
		t.Fatalf("unexpected flags: %+v", s)
	}
}

func TestFlexInt(t *testing.T) {
	cases := map[string]FlexInt{
		`4`:        4,
		`"high"`:   4,
		`"urgent"`: 5,
		`"5"`:      5,
		`null`:     0,
		`3.0`:      3,
	}
	for raw, want := range cases {
		var f FlexInt
		if err := json.Unmarshal([]byte(raw), &f); err != nil {
			t.Fatalf("unmarshal %s: %v", raw, err)
		}
		if f != want {
			t.Errorf("FlexInt(%s) = %d, want %d", raw, f, want)
		}
	}
}

func TestSanitizeAndEscapeXML(t *testing.T) {
	in := "a\x00\x08<b>&\"c\"\n你好"
	out := EscapeXML(in)
	if strings.ContainsAny(out, "\x00\x08") {
		t.Fatalf("control characters not removed: %q", out)
	}
	if out != "a&lt;b&gt;&amp;&quot;c&quot;\n你好" {
		t.Fatalf("unexpected escaped xml: %q", out)
	}
	if strings.Contains(out, "&#") {
		t.Fatalf("unexpected escaped xml: %q", out)
	}
}

func TestGUIDLayout(t *testing.T) {
	g := MustGUID("50ac103f-d235-4598-bbef-98fe4d1a3ad4")
	if g.Data1 != 0x50ac103f || g.Data2 != 0xd235 || g.Data3 != 0x4598 {
		t.Fatalf("unexpected GUID fields: %+v", g)
	}
	want4 := [8]byte{0xbb, 0xef, 0x98, 0xfe, 0x4d, 0x1a, 0x3a, 0xd4}
	if g.Data4 != want4 {
		t.Fatalf("unexpected Data4: %x", g.Data4)
	}
	if _, err := ParseGUID("not-a-guid"); err == nil {
		t.Fatal("expected error for invalid GUID")
	}
}

func TestTruncateRunes(t *testing.T) {
	if got := TruncateRunes("一二三四五", 3); got != "一二…" {
		t.Fatalf("got %q", got)
	}
	if got := TruncateRunes("abc", 10); got != "abc" {
		t.Fatalf("got %q", got)
	}
}

func TestIDSetEviction(t *testing.T) {
	s := newIDSet(3)
	if !s.add("a") || !s.add("b") || !s.add("c") {
		t.Fatal("first adds must return true")
	}
	if s.add("a") {
		t.Fatal("duplicate add must return false")
	}
	if !s.add("d") {
		t.Fatal("adding d should succeed")
	}
	if !s.add("a") {
		t.Fatal("a should have been evicted from FIFO window")
	}
}

func TestConfigSaveLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "config.json")
	cfg := Config{Subscriptions: []Subscription{
		{ID: "s1", Name: "工作", Server: "https://ntfy.sh", Topic: "t1", Enabled: true},
		{ID: "s1", Name: "重复ID", Server: "http://localhost:8080", Topic: "t2", Enabled: false},
	}}
	if err := SaveConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	got, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Subscriptions) != 2 {
		t.Fatalf("expected 2 subs, got %d", len(got.Subscriptions))
	}
	if got.Subscriptions[0].ID != "s1" || got.Subscriptions[1].ID == "s1" || got.Subscriptions[1].ID == "" {
		t.Fatalf("duplicate IDs were not fixed: %+v", got.Subscriptions)
	}
	if got.Subscriptions[1].Enabled {
		t.Fatal("explicit enabled=false should survive save/load")
	}

	missing, err := LoadConfig(filepath.Join(t.TempDir(), "none.json"))
	if err != nil || len(missing.Subscriptions) != 0 {
		t.Fatalf("missing config should return empty cfg without error, got %v", err)
	}
	if err := os.WriteFile(path, []byte("{bad json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadConfig(path); err == nil {
		t.Fatal("invalid JSON should return error")
	}
}

func TestManagerStreamReconnectAndDedup(t *testing.T) {
	var requests atomic.Int32
	secondSince := make(chan string, 4)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/alerts/json" {
			http.Error(w, `{"error":"bad path"}`, http.StatusNotFound)
			return
		}
		if r.Header.Get("Authorization") != "Bearer tk_secret" {
			http.Error(w, `{"error":"forbidden"}`, http.StatusForbidden)
			return
		}
		n := requests.Add(1)
		w.Header().Set("Content-Type", "application/x-ndjson")
		flusher, ok := w.(http.Flusher)
		if !ok {
			t.Error("response writer does not support Flush")
			return
		}
		if n == 1 {
			_, _ = w.Write([]byte("{\"id\":\"k1\",\"event\":\"open\"}\n"))
			_, _ = w.Write([]byte("{\"id\":\"m1\",\"event\":\"message\",\"time\":1700000100,\"topic\":\"alerts\",\"message\":\"hello\",\"title\":\"Hi\",\"priority\":4,\"tags\":[\"bell\"]}\n"))
			flusher.Flush()
			return // 立即断开，触发客户端断线重连
		}
		secondSince <- r.URL.Query().Get("since")
		_, _ = w.Write([]byte("{\"event\":\"keepalive\"}\n"))
		// 第一条与之前已收消息 ID 相同（重连 since 重叠），应被去重
		_, _ = w.Write([]byte("{\"id\":\"m1\",\"event\":\"message\",\"time\":1700000100,\"topic\":\"alerts\",\"message\":\"hello-again\"}\n"))
		// 断线期间错过的新消息应被补上
		_, _ = w.Write([]byte("{\"id\":\"m2\",\"event\":\"message\",\"time\":1700000101,\"topic\":\"alerts\",\"message\":\"world\",\"priority\":\"high\"}\n"))
		flusher.Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()

	m := NewManager()
	msgs := make(chan Message, 16)
	m.SetHandlers(func(msg Message) {
		msgs <- msg
	}, nil)

	m.Reconcile([]Subscription{{
		ID:      "sub1",
		Server:  srv.URL,
		Topic:   "alerts",
		Token:   "tk_secret",
		Enabled: true,
	}})
	defer m.Reconcile(nil)

	var received []Message
	timeout := time.After(8 * time.Second)
	for len(received) < 2 {
		select {
		case msg := <-msgs:
			received = append(received, msg)
		case <-timeout:
			t.Fatalf("timed out waiting for messages, got %d: %+v", len(received), received)
		}
	}

	if received[0].ID != "m1" || received[0].Body != "hello" {
		t.Fatalf("unexpected first message: %+v", received[0])
	}
	if received[1].ID != "m2" || received[1].Body != "world" || int(received[1].Priority) != 4 {
		t.Fatalf("unexpected second message: %+v", received[1])
	}

	select {
	case s := <-secondSince:
		if s != "1700000099" {
			t.Fatalf("reconnect since = %q, want 1700000099", s)
		}
	default:
		t.Fatal("second connection did not send since parameter")
	}

	if len(m.History()) != 2 {
		t.Fatalf("expected 2 history entries after dedup, got %d", len(m.History()))
	}
}

func TestFilterSubscriptionIndices(t *testing.T) {
	subs := []Subscription{
		{ID: "a", Name: "运维告警", Server: "https://ntfy.sh", Topic: "ops", Enabled: true},
		{ID: "b", Name: "家庭通知", Server: "http://nas:8080", Topic: "home", Enabled: true, Mute: true},
		{ID: "c", Name: "备用通道", Server: "https://ntfy.sh", Topic: "backup", Enabled: false},
	}
	statuses := map[string]StatusInfo{
		"a": {State: StateConnected},
		"b": {State: StateReconnecting},
		"c": {State: StateStopped},
	}
	cases := []struct {
		name   string
		query  string
		filter int
		want   []int
	}{
		{"全部", "", SubFilterAll, []int{0, 1, 2}},
		{"仅已连接", "", subFilterConnected, []int{0}},
		{"连接异常", "", subFilterAttention, []int{1}},
		{"已停用", "", subFilterStopped, []int{2}},
		{"静默模式", "", subFilterMuted, []int{1}},
		{"关键词大小写与服务器", "NAS:8080", SubFilterAll, []int{1}},
		{"主题过滤后再筛选", "ntfy.sh", subFilterStopped, []int{2}},
		{"无匹配", "不存在", SubFilterAll, []int{}},
	}
	for _, tc := range cases {
		got := FilterSubscriptionIndices(subs, statuses, tc.query, tc.filter)
		if len(got) != len(tc.want) {
			t.Fatalf("%s: got %v, want %v", tc.name, got, tc.want)
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Fatalf("%s: got %v, want %v", tc.name, got, tc.want)
			}
		}
	}
}

func TestFilterMessageIndicesAndIdentity(t *testing.T) {
	msgs := []Message{
		{ID: "m1", SubID: "s1", SubName: "运维", Topic: "ops", Title: "CPU 过高", Body: "负载超过阈值", Tags: []string{"warning"}, Priority: 4},
		{ID: "m2", SubID: "s2", SubName: "家庭", Topic: "home", Body: "门禁已打开"},
		{ID: "m1", SubID: "s2", Topic: "ops", Body: "不同订阅同 ID"},
	}
	if got := FilterMessageIndices(msgs, "cpu", ""); len(got) != 1 || got[0] != 0 {
		t.Fatalf("query match failed: %v", got)
	}
	if got := FilterMessageIndices(msgs, "", "s2"); len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Fatalf("subID filter failed: %v", got)
	}
	if got := FilterMessageIndices(msgs, "warning", "s1"); len(got) != 1 || got[0] != 0 {
		t.Fatalf("tag search failed: %v", got)
	}
	if MessageIdentity(msgs[0]) == MessageIdentity(msgs[2]) {
		t.Fatal("same message ID on different subscriptions must have distinct identities")
	}
	noID := Message{SubID: "s1", Time: 1700000000, Body: "正文"}
	if MessageIdentity(noID) != MessageIdentity(noID) || MessageIdentity(noID) == "" {
		t.Fatal("fallback identity should be deterministic and non-empty")
	}
}

func TestSubscribeStreamURLWithPoll(t *testing.T) {
	u, err := subscribeStreamURL("https://ntfy.sh", "alerts", "all", true)
	if err != nil || u != "https://ntfy.sh/alerts/json?poll=1&since=all" {
		t.Fatalf("poll since=all url = %q err=%v", u, err)
	}
	u, err = subscribeStreamURL("https://ntfy.sh", "alerts", "1700000000", false)
	if err != nil || u != "https://ntfy.sh/alerts/json?since=1700000000" {
		t.Fatalf("live since url = %q err=%v", u, err)
	}
	u, err = subscribeStreamURL("https://ntfy.sh", "alerts", "", false)
	if err != nil || u != "https://ntfy.sh/alerts/json" {
		t.Fatalf("pure live url = %q err=%v", u, err)
	}
}

func TestManagerInitialSubscribeFetchesPastMessages(t *testing.T) {
	pastBase := time.Now().Unix() - 3600
	liveSinceCh := make(chan string, 4)
	pollQueryCh := make(chan string, 4)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		w.Header().Set("Content-Type", "application/x-ndjson")
		fl := w.(http.Flusher)
		if q.Get("poll") == "1" {
			pollQueryCh <- r.URL.RawQuery
			_, _ = w.Write([]byte("{\"event\":\"open\"}\n"))
			_, _ = w.Write([]byte("{\"id\":\"p1\",\"event\":\"message\",\"time\":" + strconv.FormatInt(pastBase, 10) + ",\"topic\":\"alerts\",\"message\":\"past-1\"}\n"))
			_, _ = w.Write([]byte("{\"id\":\"p2\",\"event\":\"message\",\"time\":" + strconv.FormatInt(pastBase+100, 10) + ",\"topic\":\"alerts\",\"message\":\"past-2\"}\n"))
			_, _ = w.Write([]byte("{\"id\":\"p3\",\"event\":\"message\",\"time\":" + strconv.FormatInt(pastBase+200, 10) + ",\"topic\":\"alerts\",\"message\":\"past-3\"}\n"))
			fl.Flush()
			return // poll=1 服务端回放完缓存后关闭连接
		}
		liveSinceCh <- q.Get("since")
		_, _ = w.Write([]byte("{\"event\":\"open\"}\n"))
		// 重叠时间窗口内的 p3 应被去重
		_, _ = w.Write([]byte("{\"id\":\"p3\",\"event\":\"message\",\"time\":" + strconv.FormatInt(pastBase+200, 10) + ",\"topic\":\"alerts\",\"message\":\"dup-p3\"}\n"))
		_, _ = w.Write([]byte("{\"id\":\"live1\",\"event\":\"message\",\"time\":" + strconv.FormatInt(time.Now().Unix(), 10) + ",\"topic\":\"alerts\",\"message\":\"live-now\"}\n"))
		fl.Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()

	m := NewManager()
	cbMsgs := make(chan Message, 16)
	m.SetHandlers(func(msg Message) { cbMsgs <- msg }, nil)
	defer m.Reconcile(nil)

	m.Reconcile([]Subscription{{ID: "sub-past", Server: srv.URL, Topic: "alerts", Enabled: true}})

	var cbs []Message
	deadline := time.After(6 * time.Second)
	for len(cbs) < 2 {
		select {
		case cm := <-cbMsgs:
			cbs = append(cbs, cm)
		case <-deadline:
			t.Fatalf("timed out waiting for catch-up + live callbacks, got %d", len(cbs))
		}
	}

	// 第一次回调是补收批次结束后的汇总通知（最后一条历史消息 p3，Silent=true）；第二次是实时消息。
	if cbs[0].ID != "p3" || !cbs[0].Silent {
		t.Fatalf("expected batched catch-up notification for p3 with Silent=true, got %+v", cbs[0])
	}
	if cbs[1].ID != "live1" || cbs[1].Silent {
		t.Fatalf("expected live message live1 with Silent=false, got %+v", cbs[1])
	}

	hist := m.History()
	if len(hist) != 4 {
		t.Fatalf("expected 4 history entries (3 past + 1 live, dedup overlap), got %d: %+v", len(hist), hist)
	}
	wantOrder := []string{"live1", "p3", "p2", "p1"}
	for i, id := range wantOrder {
		if hist[i].ID != id {
			t.Fatalf("history[%d].ID = %q, want %q (full: %+v)", i, hist[i].ID, id, hist)
		}
		if i == 0 {
			if hist[i].Silent {
				t.Fatalf("live message should not be Silent: %+v", hist[i])
			}
		} else if !hist[i].Silent {
			t.Fatalf("past catch-up message should be Silent: %+v", hist[i])
		}
	}
	if hist[3].Body != "past-1" {
		t.Fatalf("past message body not parsed correctly: %+v", hist[3])
	}

	select {
	case pq := <-pollQueryCh:
		if !strings.Contains(pq, "poll=1") || !strings.Contains(pq, "since=all") {
			t.Fatalf("initial poll query missing poll=1&since=all: %q", pq)
		}
	default:
		t.Fatal("expected initial poll request")
	}
	select {
	case ls := <-liveSinceCh:
		wantSince := strconv.FormatInt(pastBase+199, 10)
		if ls != wantSince {
			t.Fatalf("live stream bridge since = %q, want %q", ls, wantSince)
		}
	default:
		t.Fatal("expected live stream request")
	}
}

func TestManagerInitialPollFailureFallsBackToLive(t *testing.T) {
	liveSinceCh := make(chan string, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("poll") == "1" {
			http.Error(w, `{"error":"poll unsupported"}`, http.StatusInternalServerError)
			return
		}
		liveSinceCh <- r.URL.Query().Get("since")
		w.Header().Set("Content-Type", "application/x-ndjson")
		fl := w.(http.Flusher)
		_, _ = w.Write([]byte("{\"event\":\"open\"}\n"))
		_, _ = w.Write([]byte("{\"id\":\"live-only\",\"event\":\"message\",\"time\":" + strconv.FormatInt(time.Now().Unix(), 10) + ",\"topic\":\"alerts\",\"message\":\"still works\"}\n"))
		fl.Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()

	m := NewManager()
	m.SetHandlers(nil, nil)
	defer m.Reconcile(nil)
	m.Reconcile([]Subscription{{ID: "sub-fail", Server: srv.URL, Topic: "alerts", Enabled: true}})

	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		h := m.History()
		if len(h) == 1 {
			if h[0].ID != "live-only" || h[0].Silent {
				t.Fatalf("unexpected live message after poll failure: %+v", h[0])
			}
			if ls := <-liveSinceCh; ls != "" {
				t.Fatalf("live since should be empty when poll produced no messages, got %q", ls)
			}
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("live message did not arrive after initial poll failure")
}
