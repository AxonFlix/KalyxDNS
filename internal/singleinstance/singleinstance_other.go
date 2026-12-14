//go:build !windows

// Package singleinstance prevents two KalyxDNS processes from sharing the same
// data directory. The non-Windows implementation is intentionally a no-op.
package singleinstance

// Lock is a no-op on non-Windows platforms.
type Lock struct{}

// Acquire always succeeds outside Windows.
func Acquire(string) (*Lock, bool, error) { return &Lock{}, false, nil }

// Release is a no-op.
func (l *Lock) Release() {}
