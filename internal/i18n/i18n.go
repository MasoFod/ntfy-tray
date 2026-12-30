// Package i18n provides lightweight, thread-safe UI string localization
// using only the Go standard library.
package i18n

import (
	"fmt"
	"strings"
	"sync"
)

const (
	LangZhCN = "zh-CN"
	LangEN   = "en"

	// DefaultLang is used when no language has been configured.
	DefaultLang = LangZhCN
)

// Supported lists the language codes exposed in the settings selector.
// Labels in the selector are intentionally kept in their own language (autonyms).
var Supported = []string{LangZhCN, LangEN}

var (
	mu          sync.RWMutex
	currentLang = DefaultLang
)

// NormalizeLanguage canonicalizes common language tag variants to a supported code.
// Unknown or empty values fall back to DefaultLang.
func NormalizeLanguage(lang string) string {
	s := strings.ToLower(strings.TrimSpace(lang))
	s = strings.ReplaceAll(s, "_", "-")
	switch {
	case s == "zh" || strings.HasPrefix(s, "zh-cn") || strings.HasPrefix(s, "zh-hans") || strings.HasPrefix(s, "zh-sg"):
		return LangZhCN
	case s == "en" || strings.HasPrefix(s, "en-") || strings.HasPrefix(s, "en_"):
		return LangEN
	default:
		return DefaultLang
	}
}

// SetLanguage switches the active language to a supported language code.
func SetLanguage(lang string) {
	norm := NormalizeLanguage(lang)
	mu.Lock()
	currentLang = norm
	mu.Unlock()
}

// Current returns the active canonical language code.
func Current() string {
	mu.RLock()
	lang := currentLang
	mu.RUnlock()
	return lang
}

func catalogFor(lang string) map[string]string {
	switch NormalizeLanguage(lang) {
	case LangEN:
		return en
	default:
		return zhCN
	}
}

// T returns the localized string for key in the active language.
// Missing keys fall back to Simplified Chinese, then to the key itself.
func T(key string) string {
	mu.RLock()
	lang := currentLang
	mu.RUnlock()

	if v, ok := catalogFor(lang)[key]; ok && v != "" {
		return v
	}
	if v, ok := zhCN[key]; ok {
		return v
	}
	return key
}

// Tf returns the localized string for key formatted with args.
// When args is empty it returns the raw translation without format processing.
func Tf(key string, args ...any) string {
	s := T(key)
	if len(args) == 0 {
		return s
	}
	return fmt.Sprintf(s, args...)
}
