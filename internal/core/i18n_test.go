package core

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/MasoFod/ntfy-tray/internal/i18n"
)

func TestConfigLanguagePersistence(t *testing.T) {
	defer i18n.SetLanguage(i18n.DefaultLang)

	// 旧配置没有 language 字段时默认简体中文。
	dir := t.TempDir()
	legacyPath := filepath.Join(dir, "legacy.json")
	if err := os.WriteFile(legacyPath, []byte(`{"subscriptions":[{"topic":"ops"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	legacy, err := LoadConfig(legacyPath)
	if err != nil {
		t.Fatal(err)
	}
	if legacy.Language != i18n.LangZhCN {
		t.Fatalf("legacy config Language = %q, want %q", legacy.Language, i18n.LangZhCN)
	}

	// 保存英文配置并可重新读回。
	enPath := filepath.Join(dir, "en.json")
	if err := SaveConfig(enPath, Config{
		Language:      "en-US",
		Subscriptions: []Subscription{{ID: "s1", Topic: "ops", Server: DefaultServer, Enabled: true}},
	}); err != nil {
		t.Fatal(err)
	}
	got, err := LoadConfig(enPath)
	if err != nil {
		t.Fatal(err)
	}
	if got.Language != i18n.LangEN {
		t.Fatalf("saved Language = %q, want en", got.Language)
	}
	if len(got.Subscriptions) != 1 || got.Subscriptions[0].Topic != "ops" {
		t.Fatalf("subscriptions lost on language save: %+v", got.Subscriptions)
	}
}

func TestCoreLocalizedLabels(t *testing.T) {
	defer i18n.SetLanguage(i18n.DefaultLang)

	i18n.SetLanguage(i18n.LangEN)
	if got := StatusDisplayText(StatusInfo{State: StateConnected}); got != "Connected" {
		t.Errorf("EN StatusDisplayText = %q", got)
	}
	if got := PriorityText(5); got != "Urgent" {
		t.Errorf("EN PriorityText(5) = %q", got)
	}
	if err := ValidateTopic("bad topic"); err == nil || err.Error() != "Topic cannot contain spaces or control characters" {
		t.Errorf("EN ValidateTopic err = %v", err)
	}

	i18n.SetLanguage(i18n.LangZhCN)
	if got := StatusDisplayText(StatusInfo{State: StateConnected}); got != "已连接" {
		t.Errorf("ZH StatusDisplayText = %q", got)
	}
	if got := PriorityText(5); got != "紧急" {
		t.Errorf("ZH PriorityText(5) = %q", got)
	}
}
