//go:build !windows

// Package winmsg provides message box helpers; the non-Windows implementation
// prints to stderr instead.
package winmsg

import (
	"fmt"
	"os"
)

// Error prints an error message to stderr.
func Error(title, message string) { fmt.Fprintf(os.Stderr, "%s: %s\n", title, message) }

// Info prints an information message to stdout.
func Info(title, message string) { fmt.Printf("%s: %s\n", title, message) }

// Warning prints a warning message to stdout.
func Warning(title, message string) { fmt.Printf("%s: %s\n", title, message) }

// WarnConfirm prints the prompt and reports No; non-Windows builds cannot
// elevate through UAC.
func WarnConfirm(title, message string) bool {
	fmt.Printf("%s: %s\n", title, message)
	return false
}
