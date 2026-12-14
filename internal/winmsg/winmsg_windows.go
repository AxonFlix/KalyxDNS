//go:build windows

// Package winmsg shows native Windows message boxes for startup/runtime errors
// that would otherwise be invisible in a windowsgui build.
package winmsg

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	mbOK                     = 0x00000000
	mbYesNo                  = 0x00000004
	mbIconError              = 0x00000010
	mbIconWarning            = 0x00000030
	mbIconInfo               = 0x00000040
	mbDefButton1             = 0x00000000
	messageBoxIDYes          = 6
	messageBoxResultFallback = 0
)

var (
	user32      = windows.NewLazySystemDLL("user32.dll")
	messageBoxW = user32.NewProc("MessageBoxW")
)

func show(title, message string, flags uintptr) uintptr {
	titlePtr, titleErr := windows.UTF16PtrFromString(title)
	messagePtr, messageErr := windows.UTF16PtrFromString(message)
	if titleErr != nil || messageErr != nil {
		return messageBoxResultFallback
	}
	result, _, _ := messageBoxW.Call(0, uintptr(unsafe.Pointer(messagePtr)), uintptr(unsafe.Pointer(titlePtr)), flags)
	return result
}

// Error displays a modal error message box.
func Error(title, message string) { _ = show(title, message, mbOK|mbIconError) }

// Info displays a modal information message box.
func Info(title, message string) { _ = show(title, message, mbOK|mbIconInfo) }

// Warning displays a modal warning message box.
func Warning(title, message string) { _ = show(title, message, mbOK|mbIconWarning) }

// WarnConfirm displays a modal warning with Yes/No buttons. The Yes button is
// the default. It reports whether the user selected Yes.
func WarnConfirm(title, message string) bool {
	return show(title, message, mbYesNo|mbIconWarning|mbDefButton1) == messageBoxIDYes
}
