//go:build !windows

package i18n

import (
	"os"
	"strings"
)

func systemLanguage() string {
	for _, name := range []string{"KALYXDNS_LANG", "LC_ALL", "LC_MESSAGES", "LANG"} {
		value := strings.ToLower(strings.TrimSpace(os.Getenv(name)))
		if strings.HasPrefix(value, "tr") {
			return Turkish
		}
		if strings.HasPrefix(value, "en") {
			return English
		}
	}
	return English
}
