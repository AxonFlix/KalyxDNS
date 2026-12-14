package privacy

import (
	"strings"
	"testing"
)

func TestRedactorMasksKnownRootsLongestFirst(t *testing.T) {
	redactor := NewRedactor([]Root{
		{Path: `C:\Users\Example`, Label: "%USERPROFILE%"},
		{Path: `C:\Users\Example\AppData\Local`, Label: "%LOCALAPPDATA%"},
		{Path: `C:\Users\Example\AppData\Local\Temp\dsh-ABC`, Label: "%TEMP%"},
		{Path: `C:\Program Files`, Label: "%ProgramFiles%"},
	})
	message := `open C:\Users\Example\AppData\Local\KalyxDNS\kalyxdns.log failed; c:\users\example\AppData\Local\Temp\dsh-ABC\KalyxDNS\x and C:\Users\Example\file and C:\Program Files\KalyxDNS`
	got := redactor.Apply(message)
	if strings.Contains(strings.ToLower(got), `c:\users\example`) {
		t.Errorf("redacted message still contains the profile path: %q", got)
	}
	for _, want := range []string{
		`%LOCALAPPDATA%\KalyxDNS\kalyxdns.log`,
		`%TEMP%\KalyxDNS\x`,
		`%USERPROFILE%\file`,
		`%ProgramFiles%\KalyxDNS`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("redacted message %q does not contain %q", got, want)
		}
	}
}

func TestRedactorDeduplicatesRootsAndKeepsLabels(t *testing.T) {
	redactor := NewRedactor([]Root{
		{Path: `C:\Users\Example`, Label: "%USERPROFILE%"},
		{Path: `c:\users\example`, Label: "%USERPROFILE%"},
		{Path: `C:\Users\Example\AppData\Local`, Label: "%LOCALAPPDATA%"},
	})
	got := redactor.Apply(`C:\Users\Example\AppData\Local\KalyxDNS`)
	if got != `%LOCALAPPDATA%\KalyxDNS` {
		t.Errorf("Apply() = %q, want %q", got, `%LOCALAPPDATA%\KalyxDNS`)
	}
}

func TestPathLabelHandlesEmptyAndCustomPaths(t *testing.T) {
	redactor := NewRedactor([]Root{{Path: `C:\Users\Example`, Label: "%USERPROFILE%"}})
	if got := redactor.PathLabel(""); got != "—" {
		t.Errorf("PathLabel(empty) = %q, want em dash", got)
	}
	if got := redactor.PathLabel(`C:\Users\Example\AppData\Local\KalyxDNS`); got != `%USERPROFILE%\AppData\Local\KalyxDNS` {
		t.Errorf("PathLabel(profile path) = %q", got)
	}
	if got := redactor.PathLabel(`D:\KalyxDNS-data`); got != `D:\KalyxDNS-data` {
		t.Errorf("PathLabel(custom path) = %q, want unchanged", got)
	}
}
