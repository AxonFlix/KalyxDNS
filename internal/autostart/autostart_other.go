//go:build !windows

// Package autostart manages KalyxDNS's Windows logon task.
package autostart

import (
	"fmt"
	"strings"
)

// Command builds the quoted command line used for the scheduled task action.
func Command(exePath string, extraArgs ...string) string {
	parts := []string{quote(exePath)}
	parts = append(parts, extraArgs...)
	return strings.Join(parts, " ")
}

func quote(s string) string {
	if s == "" {
		return `""`
	}
	if !strings.ContainsAny(s, " \t\"") {
		return s
	}
	return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
}

// Enable is unsupported outside Windows.
func Enable(string, ...string) error {
	return fmt.Errorf("otomatik başlatma yalnızca Windows'ta desteklenir")
}

// Disable is a no-op outside Windows.
func Disable() error { return nil }
