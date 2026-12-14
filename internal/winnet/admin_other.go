//go:build !windows

package winnet

// IsAdmin always reports false on non-Windows builds.
func IsAdmin() bool { return false }
