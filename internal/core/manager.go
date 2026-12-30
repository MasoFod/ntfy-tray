package core

import (
	"context"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/MasoFod/ntfy-tray/internal/i18n"
)

const (
	initialBackoff     = 2 * time.Second
	maxBackoff         = 60 * time.Second
	dedupCapacity      = 1024
	initialPollTimeout = 10 * time.Second
	historySaveDelay   = 400 * time.Millisecond
)

type subHandle struct {
	sub    Subscription
	cancel context.CancelFunc
}

type idSet struct {
	seen  map[string]struct{}
	order []string
	cap   int
}

func newIDSet(cap int) *idSet {
	if cap <= 0 {
		cap = 64
	}
	return &idSet{
		seen: make(map[string]struct{}, cap),
		cap:  cap,
	}
}

// add 返回 true 表示第一次见到该 key 并已记录；false 表示重复。
func (s *idSet) add(key string) bool {
	if key == "" {
		return true
	}
	if _, ok := s.seen[key]; ok {
		return false
	}
	s.seen[key] = struct{}{}
	s.order = append(s.order, key)
	if len(s.order) > s.cap {
		oldest := s.order[0]
		s.order = s.order[1:]
		delete(s.seen, oldest)
	}
	return true
}

// Manager 管理所有订阅的生命周期、运行状态与消息历史。
// historyPath 非空时，历史消息会落盘持久化（默认 NewManager 不落盘，便于测试与隔离）。
type Manager struct {
	mu         sync.Mutex
	subs       []Subscription
	running    map[string]*subHandle
	status     map[string]StatusInfo
	history    []Message // 按发布时间倒序，最新一条在索引 0
	dedup      *idSet
	onMessage  func(Message)
	onStatusFn func()

	// 磁盘写入锁顺序固定为 historyFileMu -> mu，且从不在持有 mu 时获取 historyFileMu，避免死锁。
	historyFileMu sync.Mutex
	historyPath   string
	historyDirty  bool
	historyTimer  *time.Timer
}

func NewManager() *Manager {
	return &Manager{
		running: make(map[string]*subHandle),
		status:  make(map[string]StatusInfo),
		dedup:   newIDSet(dedupCapacity),
	}
}

func (m *Manager) SetHandlers(onMsg func(Message), onStatus func()) {
	m.mu.Lock()
	m.onMessage = onMsg
	m.onStatusFn = onStatus
	m.mu.Unlock()
}

func (m *Manager) Subscriptions() []Subscription {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Subscription, len(m.subs))
	copy(out, m.subs)
	return out
}

func (m *Manager) History() []Message {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Message, len(m.history))
	copy(out, m.history)
	return out
}

func (m *Manager) Statuses() map[string]StatusInfo {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string]StatusInfo, len(m.status))
	for k, v := range m.status {
		out[k] = v
	}
	return out
}

// SeedState 预置内存中的订阅、状态与历史消息，不发起网络连接也不写盘。
// 适用于离线界面预览与不启动订阅协程的界面测试。
func (m *Manager) SeedState(subs []Subscription, statuses map[string]StatusInfo, history []Message) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.subs = append([]Subscription(nil), subs...)
	m.status = make(map[string]StatusInfo, len(statuses))
	for k, v := range statuses {
		m.status[k] = v
	}
	m.history = append([]Message(nil), history...)
	m.rebuildDedupLocked()
}

// ClearHistory 清空全部历史消息（内存与落盘文件同步清空）。
func (m *Manager) ClearHistory() {
	m.mu.Lock()
	m.history = nil
	m.rebuildDedupLocked()
	if m.historyPath != "" {
		m.historyDirty = true
	}
	m.mu.Unlock()
	m.flushHistoryNow()
}

// RemoveMessagesForSub 删除指定订阅的全部历史消息并立即写盘，返回被删除的条数。
func (m *Manager) RemoveMessagesForSub(subID string) int {
	if subID == "" {
		return 0
	}
	m.mu.Lock()
	kept := make([]Message, 0, len(m.history))
	removed := 0
	for _, msg := range m.history {
		if msg.SubID == subID {
			removed++
		} else {
			kept = append(kept, msg)
		}
	}
	if removed == 0 {
		m.mu.Unlock()
		return 0
	}
	m.history = kept
	m.rebuildDedupLocked()
	if m.historyPath != "" {
		m.historyDirty = true
	}
	m.mu.Unlock()
	m.flushHistoryNow()
	return removed
}

// LoadHistory 启用历史落盘路径并从磁盘加载已有消息（程序启动时调用一次）。
// 只保留 validSubs 中仍存在的订阅的历史，同时清理磁盘上的孤儿历史；加载的历史不会触发弹窗通知。
func (m *Manager) LoadHistory(path string, validSubs []Subscription) error {
	data, err := loadHistoryFile(path)
	m.mu.Lock()
	m.historyPath = path
	m.mu.Unlock()

	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		// 文件损坏时从空历史重新开始并覆写为合法空文件，后续新消息正常落盘。
		m.mu.Lock()
		m.history = nil
		m.rebuildDedupLocked()
		m.historyDirty = true
		m.mu.Unlock()
		m.flushHistoryNow()
		return err
	}

	validByID := make(map[string]Subscription, len(validSubs))
	for _, s := range validSubs {
		validByID[s.ID] = s
	}

	m.mu.Lock()
	kept := make([]Message, 0, len(data))
	removedOrChanged := false
	for _, msg := range data {
		sub, ok := validByID[msg.SubID]
		if !ok || msg.SubID == "" {
			removedOrChanged = true
			continue
		}
		msg.SubName = sub.DisplayName()
		srv := strings.TrimSpace(sub.Server)
		if srv == "" {
			srv = DefaultServer
		}
		msg.Server = strings.TrimRight(srv, "/")
		if msg.Topic == "" {
			msg.Topic = strings.Trim(strings.TrimSpace(sub.Topic), "/")
		}
		if msg.Received.IsZero() {
			if msg.Time > 0 {
				msg.Received = time.Unix(msg.Time, 0)
			} else {
				msg.Received = time.Now()
			}
		}
		msg.Silent = true
		kept = append(kept, msg)
	}
	sortMessagesDesc(kept)
	if len(kept) > maxHistory {
		removedOrChanged = true
		kept = kept[:maxHistory]
	}
	m.history = kept
	m.rebuildDedupLocked()
	if removedOrChanged {
		m.historyDirty = true
	}
	m.mu.Unlock()

	if removedOrChanged {
		m.flushHistoryNow()
	}
	return nil
}

// SaveHistoryNow 停止防抖定时器并同步把未落盘的历史写入磁盘（程序退出前调用）。
func (m *Manager) SaveHistoryNow() {
	m.mu.Lock()
	if m.historyTimer != nil {
		m.historyTimer.Stop()
		m.historyTimer = nil
	}
	m.mu.Unlock()
	m.flushHistoryNow()
}

// scheduleHistorySaveLocked 在持有 m.mu 时调用：合并短时间内的多次变更为一次防抖写盘。
func (m *Manager) scheduleHistorySaveLocked() {
	if m.historyPath == "" {
		return
	}
	m.historyDirty = true
	if m.historyTimer == nil {
		m.historyTimer = time.AfterFunc(historySaveDelay, m.flushHistoryNow)
	} else {
		m.historyTimer.Reset(historySaveDelay)
	}
}

func (m *Manager) flushHistoryNow() {
	m.historyFileMu.Lock()
	defer m.historyFileMu.Unlock()

	m.mu.Lock()
	if m.historyPath == "" || !m.historyDirty {
		m.mu.Unlock()
		return
	}
	path := m.historyPath
	snapshot := append([]Message(nil), m.history...)
	m.historyDirty = false
	m.mu.Unlock()

	if err := saveHistoryFile(path, snapshot); err != nil {
		// 写盘失败时恢复脏标记，后续变更或退出时重试。
		m.mu.Lock()
		m.historyDirty = true
		m.mu.Unlock()
	}
}

func (m *Manager) rebuildDedupLocked() {
	m.dedup = newIDSet(dedupCapacity)
	// 从旧到新注册，容量溢出时优先淘汰最旧消息 ID。
	for i := len(m.history) - 1; i >= 0; i-- {
		msg := m.history[i]
		key := ""
		if msg.ID != "" {
			key = strings.TrimRight(strings.TrimSpace(msg.Server), "/") + "|" + msg.Topic + "|" + msg.ID
		}
		m.dedup.add(key)
	}
}

func historySortTime(m Message) int64 {
	if m.Time > 0 {
		return m.Time
	}
	return m.Received.Unix()
}

func sortMessagesDesc(msgs []Message) {
	sort.SliceStable(msgs, func(i, j int) bool {
		ti, tj := historySortTime(msgs[i]), historySortTime(msgs[j])
		if ti != tj {
			return ti > tj
		}
		return msgs[i].Received.After(msgs[j].Received)
	})
}

func (m *Manager) emitStatusChange() {
	m.mu.Lock()
	fn := m.onStatusFn
	m.mu.Unlock()
	if fn != nil {
		fn()
	}
}

func (m *Manager) setStatus(subID string, handle *subHandle, state, detail string) {
	m.mu.Lock()
	// 若旧协程晚于新协程退出，忽略过期协程的状态更新。
	if handle != nil && m.running[subID] != handle {
		m.mu.Unlock()
		return
	}
	m.status[subID] = StatusInfo{State: state, Detail: detail, Updated: time.Now()}
	fn := m.onStatusFn
	m.mu.Unlock()
	if fn != nil {
		fn()
	}
}

// Reconcile 让运行中的订阅与目标配置保持一致：启动新增、停止移除、重启配置有变化的订阅。
func (m *Manager) Reconcile(subs []Subscription) {
	m.reconcile(subs, false)
}

func (m *Manager) ReconnectAll() {
	m.mu.Lock()
	subs := append([]Subscription(nil), m.subs...)
	m.mu.Unlock()
	m.reconcile(subs, true)
}

func (m *Manager) reconcile(subs []Subscription, force bool) {
	m.mu.Lock()
	m.subs = append([]Subscription(nil), subs...)

	desired := make(map[string]Subscription)
	for _, s := range subs {
		if s.ID != "" {
			desired[s.ID] = s
		}
	}

	// cancel 仅关闭上下文通道、不等待协程退出，可在锁内安全调用。
	for id, h := range m.running {
		d, ok := desired[id]
		if !ok || !d.Enabled || force || d != h.sub {
			delete(m.running, id)
			h.cancel()
		}
	}

	for _, d := range subs {
		if d.ID == "" || !d.Enabled {
			if d.ID != "" {
				m.status[d.ID] = StatusInfo{State: StateStopped, Updated: time.Now()}
			}
			continue
		}
		if _, running := m.running[d.ID]; running {
			continue
		}
		ctx, cancel := context.WithCancel(context.Background())
		h := &subHandle{sub: d, cancel: cancel}
		m.running[d.ID] = h
		m.status[d.ID] = StatusInfo{State: StateConnecting, Updated: time.Now()}
		go m.runSub(ctx, h)
	}
	fn := m.onStatusFn
	m.mu.Unlock()
	if fn != nil {
		fn()
	}
}

func (m *Manager) runSub(ctx context.Context, h *subHandle) {
	sub := h.sub
	defer func() {
		m.mu.Lock()
		if m.running[sub.ID] == h {
			delete(m.running, sub.ID)
			m.status[sub.ID] = StatusInfo{State: StateStopped, Updated: time.Now()}
		}
		fn := m.onStatusFn
		m.mu.Unlock()
		if fn != nil {
			fn()
		}
	}()

	backoff := initialBackoff
	lastSeen := int64(0)
	initialCatchupDone := false
	firstAttempt := true

	for {
		if ctx.Err() != nil {
			return
		}
		if firstAttempt {
			m.setStatus(sub.ID, h, StateConnecting, "")
		}
		firstAttempt = false

		// 1. 初次订阅先用 poll=1&since=all 静默补收服务端缓存的过去消息：
		//    全部入库到历史列表但不逐条弹系统通知，结束后统一通知一次界面刷新。
		if !initialCatchupDone {
			var lastStored Message
			added := 0
			pollHooks := subHooks{
				onStatus: func(state string, detail string) {
					m.setStatus(sub.ID, h, state, detail)
				},
				onMessage: func(msg Message) {
					if stored, ok := m.recordMessage(h, msg, true); ok {
						lastStored = stored
						added++
					}
				},
			}
			pollCtx, cancel := context.WithTimeout(ctx, initialPollTimeout)
			pollMax := fetchPastMessages(pollCtx, sub, pollHooks)
			cancel()
			if ctx.Err() != nil {
				return
			}
			if pollMax > lastSeen {
				lastSeen = pollMax
			}
			initialCatchupDone = true
			if added > 0 {
				m.emitMessage(lastStored)
			}
		}

		// 2. 实时长连接：携带数字 since（重叠 1 秒靠 ID 去重）衔接刚才的补收进度；无历史时纯实时。
		sinceQuery := ""
		if lastSeen > 0 {
			since := lastSeen - 1
			if since < 1 {
				since = 1
			}
			sinceQuery = strconv.FormatInt(since, 10)
		}

		hooks := subHooks{
			onStatus: func(state string, detail string) {
				m.setStatus(sub.ID, h, state, detail)
			},
			onMessage: func(msg Message) {
				if stored, ok := m.recordMessage(h, msg, false); ok {
					m.emitMessage(stored)
				}
			},
		}

		gotEvent, afterLastSeen, err := consumeStream(ctx, sub, sinceQuery, lastSeen, hooks)
		if ctx.Err() != nil {
			return
		}
		if afterLastSeen > lastSeen {
			lastSeen = afterLastSeen
		}
		if gotEvent {
			backoff = initialBackoff
		}

		detail := i18n.T("core.conn_interrupted")
		if err != nil {
			detail = TruncateRunes(simplifyNetError(err).Error(), 50)
		}
		secs := int(backoff.Round(time.Second) / time.Second)
		if secs < 1 {
			secs = 1
		}
		m.setStatus(sub.ID, h, StateReconnecting,
			TruncateRunes(i18n.Tf("core.retry_in_secs", detail, secs), 80))

		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}

		backoff *= 2
		if backoff > maxBackoff {
			backoff = maxBackoff
		}
	}
}

// recordMessage 将新消息按 server|topic|ID 去重后写入内存历史（最新在索引 0，上限 maxHistory）。
// catchup 为 true 表示历史补收消息，Silent 置 true 以抑制系统弹窗通知；返回 false 表示重复消息。
func (m *Manager) recordMessage(h *subHandle, msg Message, catchup bool) (Message, bool) {
	srv := strings.TrimSpace(h.sub.Server)
	if srv == "" {
		srv = DefaultServer
	}
	srv = strings.TrimRight(srv, "/")
	topic := msg.Topic
	if topic == "" {
		topic = h.sub.Topic
	}
	topic = strings.Trim(strings.TrimSpace(topic), "/")

	m.mu.Lock()
	defer m.mu.Unlock()
	foundSub := false
	for _, s := range m.subs {
		if s.ID == h.sub.ID {
			foundSub = true
			break
		}
	}
	if !foundSub {
		// 订阅已被删除/停用移除后，旧连接晚到的消息不再写入历史。
		return Message{}, false
	}
	key := ""
	if msg.ID != "" {
		key = srv + "|" + topic + "|" + msg.ID
	}
	if !m.dedup.add(key) {
		return Message{}, false
	}
	msg.Topic = topic
	msg.SubID = h.sub.ID
	msg.SubName = h.sub.DisplayName()
	msg.Server = srv
	msg.Received = time.Now()
	msg.Silent = h.sub.Mute || catchup

	m.history = append([]Message{msg}, m.history...)
	sortMessagesDesc(m.history)
	if len(m.history) > maxHistory {
		m.history = m.history[:maxHistory]
	}
	m.scheduleHistorySaveLocked()
	return msg, true
}

func (m *Manager) emitMessage(msg Message) {
	m.mu.Lock()
	fn := m.onMessage
	m.mu.Unlock()
	if fn != nil {
		fn(msg)
	}
}
