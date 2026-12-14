//go:build windows

// Package autostart registers KalyxDNS to start at user logon through Task
// Scheduler with the highest available privileges, avoiding a UAC prompt at
// every login. An older HKCU Run entry is removed when present.
package autostart

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	taskName   = "KalyxDNS"
	runKeyPath = `Software\Microsoft\Windows\CurrentVersion\Run`
	valueName  = "KalyxDNS"
)

// ErrNeedsAdmin is returned when the scheduled task cannot be managed without
// an elevated process.
var ErrNeedsAdmin = errors.New("otomatik başlatma için yönetici izni gerekir")

// Command builds the quoted command line stored as the scheduled task action.
func Command(exePath string, extraArgs ...string) string {
	args := make([]string, 0, len(extraArgs)+1)
	args = append(args, syscall.EscapeArg(exePath))
	args = append(args, extraArgs...)
	return strings.Join(args, " ")
}

func validateExePath(exePath string) error {
	exePath = strings.TrimSpace(exePath)
	if exePath == "" {
		return fmt.Errorf("çalıştırılabilir dosya yolu boş olamaz")
	}
	if !strings.ContainsAny(exePath, `\/`) {
		return fmt.Errorf("geçersiz çalıştırılabilir dosya yolu: %q", exePath)
	}
	return nil
}

// createTaskArgs builds the schtasks.exe arguments for a logon task that runs
// with the highest available privileges. The task runs only while the current
// user is logged on, so no password has to be stored.
func createTaskArgs(exePath string, extraArgs ...string) []string {
	return []string{
		"/Create",
		"/TN", taskName,
		"/TR", Command(exePath, extraArgs...),
		"/SC", "ONLOGON",
		"/RL", "HIGHEST",
		"/F",
	}
}

type runnerFunc func(ctx context.Context, name string, args ...string) ([]byte, error)

// Enable creates or replaces the scheduled logon task for KalyxDNS.
func Enable(exePath string, args ...string) error {
	if err := validateExePath(exePath); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := enableWith(ctx, runHidden, isElevated(), exePath, args...); err != nil {
		return err
	}
	// A pre-existing Run-key entry would start a second copy at logon.
	_ = disableLegacyRegistry()
	return nil
}

func enableWith(ctx context.Context, run runnerFunc, elevated bool, exePath string, args ...string) error {
	if !elevated {
		return ErrNeedsAdmin
	}
	if _, err := run(ctx, "schtasks.exe", createTaskArgs(exePath, args...)...); err != nil {
		return fmt.Errorf("zamanlanmış görev oluşturulamadı: %w", err)
	}
	return nil
}

// Disable removes the scheduled task and any legacy Run-key entry. Missing
// entries are not an error.
func Disable() error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := disableWith(ctx, runHidden, isElevated()); err != nil {
		return err
	}
	// The Run-key entry is a legacy cleanup path. A restricted registry handle
	// must not prevent the scheduled task from being removed or block startup.
	_ = disableLegacyRegistry()
	return nil
}

func disableWith(ctx context.Context, run runnerFunc, elevated bool) error {
	if _, err := run(ctx, "schtasks.exe", "/Query", "/TN", taskName); err != nil {
		// The task does not exist. Access-denied errors from a non-elevated
		// process are ignored here; the elevated UI reports the state instead.
		return nil
	}
	if _, err := run(ctx, "schtasks.exe", "/Delete", "/TN", taskName, "/F"); err != nil {
		if !elevated {
			return ErrNeedsAdmin
		}
		return fmt.Errorf("zamanlanmış görev silinemedi: %w", err)
	}
	return nil
}

func isElevated() bool {
	return windows.GetCurrentProcessToken().IsElevated()
}

func disableLegacyRegistry() error {
	key, err := registry.OpenKey(registry.CURRENT_USER, runKeyPath, registry.SET_VALUE)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("eski başlangıç kayıt anahtarı açılamadı: %w", err)
	}
	defer key.Close()
	if err := key.DeleteValue(valueName); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return fmt.Errorf("eski başlangıç kaydı silinemedi: %w", err)
	}
	return nil
}

func runHidden(ctx context.Context, name string, args ...string) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000, // CREATE_NO_WINDOW
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return stdout.Bytes(), fmt.Errorf("%s: %w", name, ctxErr)
		}
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = strings.TrimSpace(stdout.String())
		}
		if detail != "" {
			return stdout.Bytes(), fmt.Errorf("%s başarısız (%v): %s", name, err, detail)
		}
		return stdout.Bytes(), fmt.Errorf("%s başarısız: %w", name, err)
	}
	return stdout.Bytes(), nil
}
