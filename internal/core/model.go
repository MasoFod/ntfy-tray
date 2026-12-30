package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/MasoFod/ntfy-tray/internal/i18n"
)

const (
	AppName       = "ntfy-tray"
	AppID         = "NtfyTray.Client"
	DefaultServer = "https://ntfy.sh"
	maxHistory    = 300

	StateConnecting   = "connecting"
	StateConnected    = "connected"
	StateReconnecting = "reconnecting"
	StateStopped      = "stopped"
)

// Subscription 表示一条独立的订阅配置，每条订阅可以拥有自己的服务器地址。
type Subscription struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Server  string `json:"server"`
	Topic   string `json:"topic"`
	Token   string `json:"token,omitempty"`
	Enabled bool   `json:"enabled"`
	Mute    bool   `json:"mute"` // 静默：保持连接并记录历史，但不弹系统通知
}

// UnmarshalJSON 让旧配置或未显式给出 enabled 字段时默认启用订阅。
func (s *Subscription) UnmarshalJSON(data []byte) error {
	type alias Subscription
	aux := struct {
		Enabled *bool `json:"enabled"`
		*alias
	}{alias: (*alias)(s)}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	s.Enabled = true
	if aux.Enabled != nil {
		s.Enabled = *aux.Enabled
	}
	return nil
}

// DisplayName 返回列表和通知中显示的订阅名称。
func (s Subscription) DisplayName() string {
	if strings.TrimSpace(s.Name) != "" {
		return strings.TrimSpace(s.Name)
	}
	return strings.TrimSpace(s.Topic)
}

// Config 是持久化到磁盘的配置结构。
// Language 为界面语言代码（如 "zh-CN"、"en"），留空时默认简体中文。
type Config struct {
	Language      string         `json:"language,omitempty"`
	Subscriptions []Subscription `json:"subscriptions"`
}

// Message 是一条解析后的 ntfy 消息，并附带其来源订阅的信息。
type Message struct {
	ID       string   `json:"id"`
	Time     int64    `json:"time"`
	Event    string   `json:"event"`
	Topic    string   `json:"topic"`
	Title    string   `json:"title"`
	Body     string   `json:"message"`
	Priority FlexInt  `json:"priority"`
	Tags     []string `json:"tags"`
	Click    string   `json:"click"`

	SubID    string    `json:"subID,omitempty"`
	SubName  string    `json:"subName,omitempty"`
	Server   string    `json:"server,omitempty"`
	Received time.Time `json:"received,omitempty"`
	Silent   bool      `json:"-"`
}

// FlexInt 兼容 ntfy 服务端把 priority 输出为整数或字符串（如 "high"）的情况。
type FlexInt int

func (f *FlexInt) UnmarshalJSON(data []byte) error {
	s := strings.TrimSpace(string(data))
	if s == "" || s == "null" {
		*f = 0
		return nil
	}
	if n, err := strconv.Atoi(s); err == nil {
		*f = FlexInt(n)
		return nil
	}
	if fv, err := strconv.ParseFloat(s, 64); err == nil {
		*f = FlexInt(int(fv))
		return nil
	}
	if unq, err := strconv.Unquote(s); err == nil {
		switch strings.ToLower(strings.TrimSpace(unq)) {
		case "min", "1":
			*f = 1
		case "low", "2":
			*f = 2
		case "default", "", "3":
			*f = 3
		case "high", "4":
			*f = 4
		case "urgent", "5":
			*f = 5
		default:
			if n, err := strconv.Atoi(unq); err == nil {
				*f = FlexInt(n)
			} else {
				*f = 0
			}
		}
		return nil
	}
	return fmt.Errorf(i18n.T("core.invalid_priority"), s)
}

// StatusInfo 描述某个订阅当前的运行状态。
type StatusInfo struct {
	State   string    `json:"state"`
	Detail  string    `json:"detail"`
	Updated time.Time `json:"updated"`
}

func StatusDisplayText(st StatusInfo) string {
	switch st.State {
	case StateConnected:
		return i18n.T("status.connected")
	case StateConnecting:
		return i18n.T("status.connecting")
	case StateReconnecting:
		return i18n.T("status.reconnecting")
	case StateStopped:
		return i18n.T("status.stopped")
	default:
		return i18n.T("status.unknown")
	}
}

// NormalizeServerURL 规范化服务器地址：允许省略协议头、末尾斜杠，支持反向代理子路径。
func NormalizeServerURL(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		s = DefaultServer
	}
	if !strings.Contains(s, "://") {
		first := s
		if idx := strings.IndexAny(first, "/"); idx >= 0 {
			first = first[:idx]
		}
		host := looseHostname(first)
		lowerHost := strings.ToLower(host)
		if lowerHost == "localhost" || strings.HasSuffix(lowerHost, ".local") || net.ParseIP(host) != nil || !strings.Contains(lowerHost, ".") {
			s = "http://" + s
		} else {
			s = "https://" + s
		}
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", fmt.Errorf(i18n.T("core.server_url_invalid"), err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", errors.New(i18n.T("core.server_scheme"))
	}
	if u.Host == "" {
		return "", errors.New(i18n.T("core.server_no_host"))
	}
	u.RawQuery = ""
	u.Fragment = ""
	u.RawPath = ""
	u.Path = strings.TrimRight(u.Path, "/")
	out := u.String()
	out = strings.TrimRight(out, "/")
	if out == "" {
		return "", errors.New(i18n.T("core.server_empty_invalid"))
	}
	return out, nil
}

func looseHostname(hostport string) string {
	u, err := url.Parse("http://" + hostport)
	if err != nil || u.Hostname() == "" {
		return hostport
	}
	return u.Hostname()
}

func ValidateTopic(topic string) error {
	t := strings.TrimSpace(topic)
	if t == "" {
		return errors.New(i18n.T("core.topic_empty"))
	}
	if strings.Trim(t, "/") == "" {
		return errors.New(i18n.T("core.topic_slashes"))
	}
	if strings.IndexFunc(t, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	}) >= 0 {
		return errors.New(i18n.T("core.topic_space"))
	}
	return nil
}

// subscribeURL 根据每条订阅自己的服务器和主题构造 NDJSON 订阅地址。
func subscribeURL(server, topic string, since int64) (string, error) {
	s := ""
	if since > 0 {
		s = strconv.FormatInt(since, 10)
	}
	return subscribeStreamURL(server, topic, s, false)
}

// subscribeStreamURL 构造 NDJSON 流地址；since 支持 Unix 秒时间戳字符串或 ntfy 特殊值（如 "all"）。
// poll 为 true 时附加 poll=1（服务端回放缓存消息后关闭连接，用于初次静默补收过去消息）。
func subscribeStreamURL(server, topic, since string, poll bool) (string, error) {
	base, err := NormalizeServerURL(server)
	if err != nil {
		return "", err
	}
	if err := ValidateTopic(topic); err != nil {
		return "", err
	}
	u, err := url.Parse(base)
	if err != nil {
		return "", err
	}
	t := strings.Trim(strings.TrimSpace(topic), "/")
	u.Path = strings.TrimRight(u.Path, "/") + "/" + t + "/json"
	u.RawPath = ""
	q := u.Query()
	if since != "" {
		q.Set("since", since)
	}
	if poll {
		q.Set("poll", "1")
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// sanitizeXMLText 移除 XML 1.0 不允许的控制字符，避免 WinRT LoadXml 失败。
func sanitizeXMLText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r == '\t' || r == '\n' || r == '\r' {
			b.WriteRune(r)
			continue
		}
		if (r >= 0x20 && r <= 0xD7FF) || (r >= 0xE000 && r <= 0xFFFD) || (r >= 0x10000 && r <= 0x10FFFF) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

var xmlEscaper = strings.NewReplacer(
	"&", "&amp;",
	"<", "&lt;",
	">", "&gt;",
	`"`, "&quot;",
	"'", "&apos;",
)

func EscapeXML(s string) string {
	return xmlEscaper.Replace(sanitizeXMLText(s))
}

func TruncateRunes(s string, max int) string {
	if max <= 0 {
		return ""
	}
	r := []rune(strings.ReplaceAll(s, "\r\n", "\n"))
	if len(r) <= max {
		return string(r)
	}
	if max <= 1 {
		return string(r[:max])
	}
	return string(r[:max-1]) + "…"
}

func PriorityText(p int) string {
	switch p {
	case 1:
		return i18n.T("priority.min")
	case 2:
		return i18n.T("priority.low")
	case 4:
		return i18n.T("priority.high")
	case 5:
		return i18n.T("priority.urgent")
	default:
		return i18n.T("priority.default")
	}
}

// GUID 与 Windows C 结构体 GUID 内存布局一致（前三个字段为小端整数）。
type GUID struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

func ParseGUID(s string) (GUID, error) {
	var g GUID
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "{")
	s = strings.TrimSuffix(s, "}")
	if len(s) != 36 || s[8] != '-' || s[13] != '-' || s[18] != '-' || s[23] != '-' {
		return g, errors.New(i18n.T("core.guid_invalid") + s)
	}
	d1, err := strconv.ParseUint(s[0:8], 16, 32)
	if err != nil {
		return g, err
	}
	d2, err := strconv.ParseUint(s[9:13], 16, 16)
	if err != nil {
		return g, err
	}
	d3, err := strconv.ParseUint(s[14:18], 16, 16)
	if err != nil {
		return g, err
	}
	g.Data1 = uint32(d1)
	g.Data2 = uint16(d2)
	g.Data3 = uint16(d3)
	raw := s[19:23] + s[24:36]
	for i := 0; i < 8; i++ {
		b, err := strconv.ParseUint(raw[i*2:i*2+2], 16, 8)
		if err != nil {
			return g, err
		}
		g.Data4[i] = byte(b)
	}
	return g, nil
}

func MustGUID(s string) GUID {
	g, err := ParseGUID(s)
	if err != nil {
		panic(err)
	}
	return g
}

const (
	SubFilterAll = iota
	subFilterConnected
	subFilterAttention
	subFilterStopped
	subFilterMuted
)

// FilterSubscriptionIndices 按状态分类与关键词返回匹配的订阅下标，供列表行映射使用。
func FilterSubscriptionIndices(subs []Subscription, statuses map[string]StatusInfo, query string, filter int) []int {
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]int, 0, len(subs))
	for i, s := range subs {
		st := statuses[s.ID]
		if !s.Enabled {
			st.State = StateStopped
		} else if st.State == "" {
			st.State = StateConnecting
		}
		switch filter {
		case subFilterConnected:
			if st.State != StateConnected {
				continue
			}
		case subFilterAttention:
			if st.State == StateConnected || st.State == StateStopped {
				continue
			}
		case subFilterStopped:
			if st.State != StateStopped {
				continue
			}
		case subFilterMuted:
			if !s.Mute {
				continue
			}
		}
		if q != "" {
			srv := strings.TrimSpace(s.Server)
			if srv == "" {
				srv = DefaultServer
			}
			hay := strings.ToLower(strings.Join([]string{s.Name, s.DisplayName(), s.Topic, srv}, " "))
			if !strings.Contains(hay, q) {
				continue
			}
		}
		out = append(out, i)
	}
	return out
}

// FilterMessageIndices 按订阅与关键词过滤历史消息，返回原切片下标。
func FilterMessageIndices(msgs []Message, query, subID string) []int {
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]int, 0, len(msgs))
	for i, m := range msgs {
		if subID != "" && m.SubID != subID {
			continue
		}
		if q != "" {
			hay := strings.ToLower(strings.Join([]string{
				m.Title, m.Body, m.SubName, m.Topic, m.Server, strings.Join(m.Tags, " "),
			}, " "))
			if !strings.Contains(hay, q) {
				continue
			}
		}
		out = append(out, i)
	}
	return out
}

// MessageIdentity 为历史消息生成稳定标识，刷新列表后仍能选中同一条消息。
func MessageIdentity(m Message) string {
	if m.ID != "" {
		return m.SubID + "|" + m.ID
	}
	t := m.Received
	if t.IsZero() {
		t = time.Unix(m.Time, 0)
	}
	return fmt.Sprintf("%s|%d|%s", m.SubID, t.UnixNano(), m.Body)
}
