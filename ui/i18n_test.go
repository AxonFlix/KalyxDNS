package ui

import (
	"regexp"
	"strings"
	"testing"
)

var (
	uiKeyLine = regexp.MustCompile("(?m)^\\s*'([^']+)':\\s*`")
	htmlKey   = regexp.MustCompile(`data-i18n(?:-html|-aria-label|-placeholder|-title)?="([^"]+)"`)
	jsKey     = regexp.MustCompile(`'([a-z][a-zA-Z0-9_]*(?:\.[a-zA-Z0-9_]+)+)'`)
)

func TestControlPanelDictionaryKeyParity(t *testing.T) {
	source := string(I18NJS)
	trStart := strings.Index(source, "tr: {")
	enStart := strings.Index(source, "en: {")
	if trStart < 0 || enStart <= trStart {
		t.Fatal("i18n.js does not contain ordered tr/en dictionaries")
	}
	end := strings.Index(source[enStart:], "\n  };")
	if end < 0 {
		t.Fatal("i18n.js dictionary end marker not found")
	}
	tr := keysInBlock(source[trStart:enStart])
	en := keysInBlock(source[enStart : enStart+end])
	if len(tr) == 0 || len(en) == 0 {
		t.Fatalf("dictionary sizes tr=%d en=%d", len(tr), len(en))
	}
	for key := range tr {
		if !en[key] {
			t.Errorf("English dictionary is missing key %q", key)
		}
	}
	for key := range en {
		if !tr[key] {
			t.Errorf("Turkish dictionary is missing key %q", key)
		}
	}
	for _, match := range htmlKey.FindAllStringSubmatch(string(IndexHTML), -1) {
		if !tr[match[1]] {
			t.Errorf("index.html references missing i18n key %q", match[1])
		}
	}
	for _, match := range jsKey.FindAllStringSubmatch(string(AppJS), -1) {
		if !tr[match[1]] {
			t.Errorf("app.js references missing i18n key %q", match[1])
		}
	}
}

func TestControlPanelLoadsDictionaryAndSwitcher(t *testing.T) {
	html := string(IndexHTML)
	for _, want := range []string{
		`<script src="/assets/i18n.js" defer></script>`,
		`data-language="tr"`,
		`data-language="en"`,
		`data-i18n="nav.status"`,
		`data-i18n-aria-label="topbar.languageLabel"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("index.html is missing %s", want)
		}
	}
	script := string(AppJS)
	for _, want := range []string{
		`/api/system/language`,
		`handleLanguageSelection`,
		`syncLanguageFromState`,
	} {
		if !strings.Contains(script, want) {
			t.Errorf("app.js is missing language wiring %q", want)
		}
	}
}

func keysInBlock(block string) map[string]bool {
	keys := make(map[string]bool)
	for _, match := range uiKeyLine.FindAllStringSubmatch(block, -1) {
		keys[match[1]] = true
	}
	return keys
}
