//go:build !windows

// Package elevate restarts KalyxDNS through the Windows UAC prompt.
package elevate

import "fmt"

// Relaunch is unsupported outside Windows.
func Relaunch(string, string) error {
	return fmt.Errorf("yönetici olarak yeniden başlatma yalnızca Windows'ta desteklenir")
}

// RelaunchArgs is unsupported outside Windows.
func RelaunchArgs(string, string, ...string) error {
	return fmt.Errorf("yönetici olarak yeniden başlatma yalnızca Windows'ta desteklenir")
}
