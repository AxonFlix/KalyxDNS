//go:build windows

package elevate

import (
	"strings"
	"testing"
	"time"
)

func TestRelaunchArgumentsQuoteDataDir(t *testing.T) {
	plain := RelaunchArguments(`C:\Users\Example\AppData\Local\KalyxDNS`, 10*time.Second)
	if !strings.Contains(plain, `--wait-for-lock 10s`) {
		t.Errorf("missing lock wait flag: %q", plain)
	}
	if !strings.Contains(plain, `--data-dir C:\Users\Example\AppData\Local\KalyxDNS`) {
		t.Errorf("data directory argument missing or altered: %q", plain)
	}
	args := RelaunchArguments(`C:\Users\Example\My Kalyx Data`, 10*time.Second)
	if !strings.Contains(args, `--data-dir "C:\Users\Example\My Kalyx Data"`) {
		t.Errorf("data directory containing spaces was not quoted: %q", args)
	}
	defaults := RelaunchArguments(`C:\KalyxDNS-data`, 0)
	if !strings.Contains(defaults, `--wait-for-lock 10s`) || !strings.Contains(defaults, `--data-dir C:\KalyxDNS-data`) {
		t.Errorf("non-positive wait did not use the default: %q", defaults)
	}
}

func TestRelaunchCommandLinePreservesExtraArgs(t *testing.T) {
	line := relaunchCommandLine(`C:\Users\Example\My Kalyx Data`, 10*time.Second,
		[]string{"--listen", "127.0.0.1:15353", "--api-port", "19855"})
	for _, want := range []string{
		`--wait-for-lock 10s`,
		`--data-dir "C:\Users\Example\My Kalyx Data"`,
		`--listen 127.0.0.1:15353`,
		`--api-port 19855`,
	} {
		if !strings.Contains(line, want) {
			t.Errorf("relaunch command line %q does not contain %q", line, want)
		}
	}
}
