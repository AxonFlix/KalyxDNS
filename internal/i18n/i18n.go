// Package i18n resolves the application language and provides the small Go-side
// message catalog used by the tray and native dialogs. The web control panel
// uses its own bundled JavaScript dictionary.
package i18n

import (
	"fmt"
	"strings"
)

const (
	// Auto follows the Windows display language.
	Auto = "auto"
	// Turkish selects Turkish.
	Turkish = "tr"
	// English selects English.
	English = "en"
)

// NormalizeSetting canonicalizes a configured language value.
func NormalizeSetting(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "tr", "tr-tr", "turkish", "türkçe", "turkce":
		return Turkish
	case "en", "en-us", "en-gb", "english":
		return English
	default:
		return Auto
	}
}

// Resolve returns the effective language ("tr" or "en") for a setting.
func Resolve(setting string) string {
	if normalized := NormalizeSetting(setting); normalized != Auto {
		return normalized
	}
	if lang := systemLanguage(); lang == Turkish {
		return Turkish
	}
	return English
}

// Text returns a localized message. The language argument may be a setting
// ("auto") or an effective language. Missing translations fall back to the
// other catalog rather than exposing a message key.
func Text(languageOrSetting, key string, args ...any) string {
	lang := NormalizeSetting(languageOrSetting)
	if lang == Auto {
		lang = systemLanguage()
	}
	message, ok := messages[lang][key]
	if !ok {
		fallback := Turkish
		if lang == Turkish {
			fallback = English
		}
		message, ok = messages[fallback][key]
		if !ok {
			return key
		}
	}
	if len(args) == 0 {
		return message
	}
	return fmt.Sprintf(message, args...)
}

var messages = map[string]map[string]string{
	Turkish: turkishMessages,
	English: englishMessages,
}
