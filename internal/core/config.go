package core

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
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
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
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
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return cfg, err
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
