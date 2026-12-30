package core

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/MasoFod/ntfy-tray/internal/i18n"
)

var idCounter uint64

func AppDataDir() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		dir = os.TempDir()
	}
	return filepath.Join(dir, "NtfyTray")
}

func ConfigFilePath() string {
	return filepath.Join(AppDataDir(), "config.json")
}

func HistoryFilePath() string {
	return filepath.Join(AppDataDir(), "history.json")
}

type historyFileData struct {
	Version  int       `json:"version"`
	Messages []Message `json:"messages"`
}

// saveHistoryFile 以原子替换方式把历史消息写入磁盘（与 config.json 同一目录）。
func saveHistoryFile(path string, msgs []Message) error {
	if msgs == nil {
		msgs = []Message{}
	}
	data, err := json.MarshalIndent(historyFileData{Version: 1, Messages: msgs}, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func loadHistoryFile(path string) ([]Message, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	const maxHistoryBytes = 10 << 20 // 10 MB
	data, err := io.ReadAll(io.LimitReader(f, maxHistoryBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxHistoryBytes {
		return nil, fmt.Errorf(i18n.T("core.history_too_large"))
	}
	var fd historyFileData
	if err := json.Unmarshal(data, &fd); err != nil {
		return nil, err
	}
	return fd.Messages, nil
}

func NewID() string {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err == nil {
		return hex.EncodeToString(buf[:])
	}
	n := atomic.AddUint64(&idCounter, 1)
	return fmt.Sprintf("%x%x", time.Now().UnixNano(), n)
}

// LoadConfig 读取配置文件；不存在时返回空订阅列表。损坏或无效条目会被跳过。
func LoadConfig(path string) (Config, error) {
	cfg := Config{Language: i18n.DefaultLang, Subscriptions: []Subscription{}}
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return cfg, err
	}
	defer f.Close()
	const maxConfigBytes = 2 << 20 // 2 MB
	data, err := io.ReadAll(io.LimitReader(f, maxConfigBytes+1))
	if err != nil {
		return cfg, err
	}
	if int64(len(data)) > maxConfigBytes {
		return cfg, fmt.Errorf(i18n.T("core.config_too_large"))
	}
	var loaded Config
	if err := json.Unmarshal(data, &loaded); err != nil {
		return cfg, fmt.Errorf(i18n.T("core.config_corrupt"), err)
	}
	cfg.Language = i18n.NormalizeLanguage(loaded.Language)
	seenIDs := make(map[string]bool)
	for _, sub := range loaded.Subscriptions {
		sub.Name = strings.TrimSpace(sub.Name)
		sub.Server = strings.TrimSpace(sub.Server)
		sub.Topic = strings.Trim(strings.TrimSpace(sub.Topic), "/")
		sub.Token = strings.TrimSpace(sub.Token)
		if sub.Topic == "" {
			continue
		}
		if sub.ID == "" || seenIDs[sub.ID] {
			sub.ID = NewID()
		}
		seenIDs[sub.ID] = true
		cfg.Subscriptions = append(cfg.Subscriptions, sub)
	}
	return cfg, nil
}

// SaveConfig 以原子替换方式写入配置（先写临时文件再重命名）。
func SaveConfig(path string, cfg Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	cfg.Language = i18n.NormalizeLanguage(cfg.Language)
	if cfg.Subscriptions == nil {
		cfg.Subscriptions = []Subscription{}
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
