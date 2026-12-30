package core

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/MasoFod/ntfy-tray/internal/i18n"
)

var streamTransport = newStreamTransport()

func newStreamTransport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.ResponseHeaderTimeout = 20 * time.Second
	t.TLSHandshakeTimeout = 10 * time.Second
	return t
}

type subHooks struct {
	onStatus  func(state string, detail string)
	onMessage func(msg Message)
}

func authHeader(token string) string {
	t := strings.TrimSpace(token)
	if t == "" {
		return ""
	}
	lower := strings.ToLower(t)
	if strings.HasPrefix(lower, "bearer ") || strings.HasPrefix(lower, "basic ") {
		return t
	}
	return "Bearer " + t
}

// openNDJSONRequest 发起流式 GET 请求并校验 HTTP 状态码，成功时返回响应体（由调用方负责关闭）。
func openNDJSONRequest(ctx context.Context, sub Subscription, u string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/x-ndjson")
	req.Header.Set("User-Agent", "ntfy-tray/"+Version)
	if h := authHeader(sub.Token); h != "" {
		req.Header.Set("Authorization", h)
	}

	client := &http.Client{Transport: streamTransport} // Timeout 必须为 0：流式长连接不能设整体超时（poll 超时由 ctx 控制）
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, simplifyNetError(err)
	}

	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		detail := strings.TrimSpace(string(body))
		var apiErr struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(body, &apiErr) == nil && apiErr.Error != "" {
			detail = apiErr.Error
		}
		if detail != "" {
			return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, TruncateRunes(detail, 120))
		}
		return nil, fmt.Errorf("HTTP %d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	return resp.Body, nil
}

// consumeNDJSON 持续解码 NDJSON 事件流直到 EOF、出错或 ctx 取消。
// 正常 EOF 原样返回 io.EOF，由调用方区分“poll 回放结束（正常）”与“长连接断开（需重连）”。
const maxNDJSONBytes = 4 << 20 // 4 MB per message

func consumeNDJSON(ctx context.Context, sub Subscription, body io.Reader, lastTime int64, hooks subHooks) (gotEvent bool, lastTimeOut int64, err error) {
	lastTimeOut = lastTime
	if body == nil {
		return false, lastTimeOut, io.EOF
	}
	scanner := bufio.NewScanner(body)
	// 每行（JSON message）限制 4 MB，防止单条消息导致内存膨胀。
	scanner.Buffer(make([]byte, 64*1024), maxNDJSONBytes)
	connectedSent := false
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		select {
		case <-ctx.Done():
			return gotEvent, lastTimeOut, ctx.Err()
		default:
		}
		var m Message
		if err := json.Unmarshal(line, &m); err != nil {
			return gotEvent, lastTimeOut, err
		}
		gotEvent = true
		switch m.Event {
		case "open", "keepalive", "message":
			if !connectedSent {
				if hooks.onStatus != nil {
					hooks.onStatus(StateConnected, "")
				}
				connectedSent = true
			}
			if m.Event != "message" {
				continue
			}
			if m.Time > lastTimeOut {
				lastTimeOut = m.Time
			}
			if m.Time <= 0 {
				m.Time = time.Now().Unix()
			}
			if m.Topic == "" {
				m.Topic = strings.Trim(strings.TrimSpace(sub.Topic), "/")
			}
			if hooks.onMessage != nil {
				hooks.onMessage(m)
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return gotEvent, lastTimeOut, err
	}
	return gotEvent, lastTimeOut, io.EOF
}

// consumeStream 建立一次实时订阅长连接并持续读取 NDJSON 流。
// sinceQuery 为 ntfy since 查询值（数字时间戳字符串，空串表示不带 since 纯实时）。
// 返回值 gotEvent 表示是否成功收到过流内事件（用于重连退避重置）。
func consumeStream(ctx context.Context, sub Subscription, sinceQuery string, lastTime int64, hooks subHooks) (gotEvent bool, lastTimeOut int64, err error) {
	lastTimeOut = lastTime
	u, err := subscribeStreamURL(sub.Server, sub.Topic, sinceQuery, false)
	if err != nil {
		return false, lastTimeOut, err
	}
	body, err := openNDJSONRequest(ctx, sub, u)
	if err != nil {
		return false, lastTimeOut, err
	}
	defer body.Close()

	gotEvent, lastTimeOut, err = consumeNDJSON(ctx, sub, body, lastTimeOut, hooks)
	if errors.Is(err, io.EOF) {
		return gotEvent, lastTimeOut, errors.New(i18n.T("core.err_stream_closed"))
	}
	return gotEvent, lastTimeOut, err
}

// fetchPastMessages 在订阅初次启动时通过 since=all&poll=1 拉取服务端已缓存的过去消息。
// 服务端回放完缓存即关闭连接；外部已施加超时控制。即使中途出错也返回已解析到的最大消息时间戳，
// 便于后续实时长连接用 since 无缝衔接，不漏消息也不重复。
func fetchPastMessages(ctx context.Context, sub Subscription, hooks subHooks) (maxTime int64) {
	u, err := subscribeStreamURL(sub.Server, sub.Topic, "all", true)
	if err != nil {
		return 0
	}
	body, err := openNDJSONRequest(ctx, sub, u)
	if err != nil {
		return 0
	}
	defer body.Close()

	_, maxTime, _ = consumeNDJSON(ctx, sub, body, 0, hooks)
	return maxTime
}

func simplifyNetError(err error) error {
	if err == nil {
		return errors.New(i18n.T("core.net_unknown"))
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		if ue.Timeout() {
			return errors.New(i18n.T("core.net_timeout"))
		}
		if ue.Err != nil {
			return errors.New(TruncateRunes(ue.Err.Error(), 120))
		}
	}
	return errors.New(TruncateRunes(err.Error(), 120))
}
