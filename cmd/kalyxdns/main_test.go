package main

import (
	"strings"
	"testing"
)

func TestInstanceKey(t *testing.T) {
	a := instanceKey(`C:\Users\Example\AppData\Local\KalyxDNS`)
	b := instanceKey(`c:\users\example\appdata\local\kalyxdns\`)
	if a != b {
		t.Errorf("instance key should be case- and trailing-separator-insensitive: %q vs %q", a, b)
	}
	if len(a) != 20 {
		t.Errorf("instance key length = %d, want 20 hex chars", len(a))
	}
	c := instanceKey(`C:\Users\Example\AppData\Local\KalyxDNS-Other`)
	if a == c {
		t.Errorf("different data directories produced the same instance key")
	}
}

func TestRelaunchExtraArgs(t *testing.T) {
	got := relaunchExtraArgs("127.0.0.1:15353", "127.0.0.1:15354", 19855, true, 30)
	want := []string{
		"--listen", "127.0.0.1:15353",
		"--fallback-listen", "127.0.0.1:15354",
		"--api-port", "19855",
		"--no-ipv6",
		"--run-seconds", "30",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("relaunchExtraArgs() = %v, want %v", got, want)
	}
	if extra := relaunchExtraArgs("", "", 0, false, 0); len(extra) != 0 {
		t.Errorf("relaunchExtraArgs(defaults) = %v, want empty", extra)
	}
}
