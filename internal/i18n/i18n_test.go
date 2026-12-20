package i18n

import "testing"

func TestLanguagesNormalizeAndResolveExplicitValues(t *testing.T) {
	if got := NormalizeSetting(" TR "); got != Turkish {
		t.Errorf("NormalizeSetting(TR) = %q", got)
	}
	if got := Resolve("en"); got != English {
		t.Errorf("Resolve(en) = %q", got)
	}
	if got := Resolve("tr"); got != Turkish {
		t.Errorf("Resolve(tr) = %q", got)
	}
	if got := NormalizeSetting("de"); got != Auto {
		t.Errorf("NormalizeSetting(de) = %q, want auto", got)
	}
	if got := Resolve("tr-TR"); got != Turkish {
		t.Errorf("Resolve(tr-TR) = %q", got)
	}
}

func TestCatalogKeyParity(t *testing.T) {
	for key := range turkishMessages {
		if _, ok := englishMessages[key]; !ok {
			t.Errorf("English catalog is missing key %q", key)
		}
	}
	for key := range englishMessages {
		if _, ok := turkishMessages[key]; !ok {
			t.Errorf("Turkish catalog is missing key %q", key)
		}
	}
}

func TestTextFormatsAndFallsBack(t *testing.T) {
	if got := Text("en", "tray.quit"); got != "Quit (Restore DNS)" {
		t.Errorf("Text(en, tray.quit) = %q", got)
	}
	if got := Text(Turkish, "tray.dns.active"); got != "Otomatik DNS: Aktif" {
		t.Errorf("Text(tr, tray.dns.active) = %q", got)
	}
	if got := Text(English, "tray.tooltip.local", "127.0.0.1:5353"); got != "KalyxDNS — Local DNS: 127.0.0.1:5353" {
		t.Errorf("Text with argument = %q", got)
	}
	if got := Text(English, "definitely.missing.key"); got != "definitely.missing.key" {
		t.Errorf("missing key = %q, want key fallback", got)
	}
}
