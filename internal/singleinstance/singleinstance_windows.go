//go:build windows

// Package singleinstance prevents two KalyxDNS processes from sharing the same
// data directory (and therefore the same state file and DNS takeover).
package singleinstance

import (
	"errors"
	"fmt"

	"golang.org/x/sys/windows"
)

// Lock holds a Windows named mutex until Release is called or the process exits.
type Lock struct {
	handle windows.Handle
}

// Acquire creates or opens the named mutex. The boolean is true when another
// process already owns the mutex. Mutex names are session-local when prefixed
// with "Local\".
func Acquire(name string) (*Lock, bool, error) {
	namePtr, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, false, fmt.Errorf("mutex adı: %w", err)
	}
	handle, createErr := windows.CreateMutex(nil, false, namePtr)
	if createErr != nil {
		if handle != 0 {
			_ = windows.CloseHandle(handle)
		}
		if errors.Is(createErr, windows.ERROR_ALREADY_EXISTS) {
			return nil, true, nil
		}
		return nil, false, fmt.Errorf("tek örnek kilidi: %w", createErr)
	}
	return &Lock{handle: handle}, false, nil
}

// Release closes the mutex handle. It is safe to call more than once.
func (l *Lock) Release() {
	if l == nil || l.handle == 0 {
		return
	}
	_ = windows.CloseHandle(l.handle)
	l.handle = 0
}
