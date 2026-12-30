package i18n

import (
	"fmt"
	"sync"
	"testing"
)

func TestCatalogsCompleteAndNonEmpty(t *testing.T) {
	if len(zhCN) == 0 || len(en) == 0 {
		t.Fatal("catalogs must not be empty")
	}
	for k, zv := range zhCN {
		ev, ok := en[k]
		if !ok {
			t.Errorf("key %q missing in English catalog", k)
			continue
		}
		if zv == "" || ev == "" {
			t.Errorf("key %q has empty translation (zh=%q en=%q)", k, zv, ev)
		}
	}
	for k := range en {
		if _, ok := zhCN[k]; !ok {
			t.Errorf("key %q exists only in English catalog", k)
		}
	}
}

func TestSetLanguageAndTranslate(t *testing.T) {
	defer SetLanguage(DefaultLang)

	SetLanguage(LangEN)
	if Current() != LangEN {
		t.Fatalf("Current() = %q, want %q", Current(), LangEN)
	}
	if got := T("nav.overview"); got != "Overview" {
		t.Fatalf("T(nav.overview) = %q", got)
	}
	if got := Tf("header.pill_connected", 2, 3); got != "2 / 3 connected" {
		t.Fatalf("Tf header.pill_connected = %q", got)
	}
	if got := T("nonexistent.key.xyz"); got != "nonexistent.key.xyz" {
		t.Fatalf("missing key should return key itself, got %q", got)
	}

	SetLanguage("EN_us")
	if Current() != LangEN {
		t.Fatalf("alias EN_us should normalize to en, got %q", Current())
	}
	SetLanguage("zh-CN")
	if got := T("nav.overview"); got != "概览" {
		t.Fatalf("T(nav.overview) zh = %q", got)
	}
}

func TestNormalizeLanguage(t *testing.T) {
	cases := map[string]string{
		"":        LangZhCN,
		"zh":      LangZhCN,
		"zh-CN":   LangZhCN,
		"zh-Hans": LangZhCN,
		"zh_TW":   LangZhCN, // 未提供繁中包时回退到中文简体（默认语言）
		"en":      LangEN,
		"en-US":   LangEN,
		"en-GB":   LangEN,
		"fr-FR":   LangZhCN, // 未支持语言回退到默认语言
		" EN_us ": LangEN,
	}
	for in, want := range cases {
		if got := NormalizeLanguage(in); got != want {
			t.Errorf("NormalizeLanguage(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestConcurrentLanguageSwitch(t *testing.T) {
	defer SetLanguage(DefaultLang)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				if (n+j)%2 == 0 {
					SetLanguage(LangEN)
				} else {
					SetLanguage(LangZhCN)
				}
				_ = T("status.connected")
				_ = fmt.Sprint(Tf("core.retry_in_secs", "err", 2))
			}
		}(i)
	}
	wg.Wait()
}
