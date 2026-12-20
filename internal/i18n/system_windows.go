//go:build windows

package i18n

import "golang.org/x/sys/windows"

var procGetUserDefaultUILanguage = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetUserDefaultUILanguage")

func systemLanguage() string {
	langID, _, _ := procGetUserDefaultUILanguage.Call()
	// LANGID low 10 bits are the primary language id. 0x1F is Turkish.
	if uint16(langID)&0x03ff == 0x001f {
		return Turkish
	}
	return English
}
