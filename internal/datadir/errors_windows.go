//go:build windows

package datadir

import (
	"errors"

	"golang.org/x/sys/windows"
)

func platformErrorText(err error) (string, bool) {
	switch {
	case errors.Is(err, windows.ERROR_ACCESS_DENIED):
		return "erişim engellendi", true
	case errors.Is(err, windows.ERROR_PRIVILEGE_NOT_HELD):
		return "yönetici ayrıcalığı gerekiyor", true
	case errors.Is(err, windows.ERROR_SHARING_VIOLATION), errors.Is(err, windows.ERROR_LOCK_VIOLATION):
		return "dizin başka bir işlem tarafından kullanılıyor", true
	case errors.Is(err, windows.ERROR_WRITE_PROTECT):
		return "salt okunur ortam", true
	case errors.Is(err, windows.ERROR_DISK_FULL), errors.Is(err, windows.ERROR_HANDLE_DISK_FULL):
		return "disk dolu", true
	case errors.Is(err, windows.ERROR_PATH_NOT_FOUND):
		return "dizin yolu bulunamadı", true
	case errors.Is(err, windows.ERROR_INVALID_NAME), errors.Is(err, windows.ERROR_BAD_PATHNAME):
		return "geçersiz dizin adı", true
	}
	return "", false
}
