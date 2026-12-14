//go:build windows

// Package elevate restarts KalyxDNS through the Windows UAC prompt with the
// same data directory after the current instance has been asked to exit.
package elevate

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const relaunchWait = 10 * time.Second

var procShellExecuteW = windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteW")

// Relaunch starts an elevated copy of exePath. The new process waits for the
// single-instance lock before starting, so the caller can shut down cleanly.
func Relaunch(exePath, dataDir string) error {
	return RelaunchArgs(exePath, dataDir)
}

// RelaunchArgs starts an elevated copy with the normal relaunch arguments plus
// extra command-line arguments (for example runtime-only listener overrides
// supplied on the original launch).
func RelaunchArgs(exePath, dataDir string, extra ...string) error {
	exePath = strings.TrimSpace(exePath)
	dataDir = strings.TrimSpace(dataDir)
	if exePath == "" {
		return fmt.Errorf("çalıştırılabilir dosya yolu belirlenemedi")
	}
	if dataDir == "" {
		return fmt.Errorf("veri dizini belirlenemedi")
	}
	verb, err := windows.UTF16PtrFromString("runas")
	if err != nil {
		return fmt.Errorf("yükseltme fiili hazırlanamadı: %w", err)
	}
	file, err := windows.UTF16PtrFromString(exePath)
	if err != nil {
		return fmt.Errorf("uygulama yolu hazırlanamadı: %w", err)
	}
	params, err := windows.UTF16PtrFromString(relaunchCommandLine(dataDir, relaunchWait, extra))
	if err != nil {
		return fmt.Errorf("başlatma parametreleri hazırlanamadı: %w", err)
	}
	workDir, err := windows.UTF16PtrFromString(filepath.Dir(exePath))
	if err != nil {
		return fmt.Errorf("çalışma dizini hazırlanamadı: %w", err)
	}

	result, _, callErr := procShellExecuteW.Call(
		0,
		uintptr(unsafe.Pointer(verb)),
		uintptr(unsafe.Pointer(file)),
		uintptr(unsafe.Pointer(params)),
		uintptr(unsafe.Pointer(workDir)),
		1, // SW_SHOWNORMAL
	)
	if result > 32 {
		return nil
	}
	if callErr != nil && errors.Is(callErr, windows.ERROR_CANCELLED) {
		return fmt.Errorf("yönetici izni iptal edildi")
	}
	if callErr != nil && !errors.Is(callErr, syscall.Errno(0)) {
		return fmt.Errorf("yönetici olarak yeniden başlatılamadı: %w", callErr)
	}
	return fmt.Errorf("yönetici olarak yeniden başlatılamadı (ShellExecute kodu %d)", result)
}

// RelaunchArguments builds the command line passed to the elevated instance.
// The elevated process waits for the current process to release the per-data
// directory instance lock before it starts the DNS listener and API.
func RelaunchArguments(dataDir string, wait time.Duration) string {
	if wait <= 0 {
		wait = relaunchWait
	}
	return relaunchCommandLine(dataDir, wait, nil)
}

func relaunchCommandLine(dataDir string, wait time.Duration, extra []string) string {
	if wait <= 0 {
		wait = relaunchWait
	}
	parts := []string{
		syscall.EscapeArg("--wait-for-lock"),
		syscall.EscapeArg(wait.String()),
		syscall.EscapeArg("--data-dir"),
		syscall.EscapeArg(dataDir),
	}
	for _, arg := range extra {
		parts = append(parts, syscall.EscapeArg(arg))
	}
	return strings.Join(parts, " ")
}
