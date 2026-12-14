//go:build windows

package install

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
)

// createShortcut writes a standard Windows .lnk through the WScript.Shell COM
// object. Direct COM avoids spawning a hidden PowerShell process, which keeps
// the installer's behaviour transparent to security software.
func createShortcut(shortcutPath, targetPath, workingDir string) error {
	shortcutAbs, err := filepath.Abs(shortcutPath)
	if err != nil {
		return fmt.Errorf("kısayol yolu çözümlenemedi: %w", err)
	}
	targetAbs, err := filepath.Abs(targetPath)
	if err != nil {
		return fmt.Errorf("hedef yol çözümlenemedi: %w", err)
	}
	workAbs, err := filepath.Abs(workingDir)
	if err != nil {
		return fmt.Errorf("çalışma dizini çözümlenemedi: %w", err)
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if err := ole.CoInitializeEx(0, ole.COINIT_APARTMENTTHREADED|ole.COINIT_DISABLE_OLE1DDE); err != nil {
		var oleErr *ole.OleError
		if !errors.As(err, &oleErr) || (oleErr.Code() != 1 && oleErr.Code() != 0x80010106) {
			return fmt.Errorf("COM başlatılamadı: %w", err)
		}
	} else {
		defer ole.CoUninitialize()
	}

	unknown, err := oleutil.CreateObject("WScript.Shell")
	if err != nil {
		return fmt.Errorf("kabuk nesnesi oluşturulamadı: %w", err)
	}
	defer unknown.Release()
	shell, err := unknown.QueryInterface(ole.IID_IDispatch)
	if err != nil {
		return fmt.Errorf("kabuk arayüzü alınamadı: %w", err)
	}
	defer shell.Release()

	result, err := oleutil.CallMethod(shell, "CreateShortcut", shortcutAbs)
	if err != nil {
		return fmt.Errorf("kısayol nesnesi oluşturulamadı: %w", err)
	}
	defer result.Clear()
	shortcut := result.ToIDispatch()
	if shortcut == nil {
		return fmt.Errorf("kısayol nesnesi geçersiz")
	}

	properties := []struct {
		name  string
		value string
	}{
		{"TargetPath", targetAbs},
		{"WorkingDirectory", workAbs},
		{"IconLocation", targetAbs + ",0"},
		{"Description", "KalyxDNS"},
		{"Arguments", ""},
	}
	for _, property := range properties {
		if _, err := oleutil.PutProperty(shortcut, property.name, property.value); err != nil {
			return fmt.Errorf("kısayol özelliği yazılamadı (%s): %w", strings.TrimSpace(property.name), err)
		}
	}
	if _, err := oleutil.CallMethod(shortcut, "Save"); err != nil {
		return fmt.Errorf("kısayol kaydedilemedi: %w", err)
	}
	return nil
}
