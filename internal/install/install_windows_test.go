//go:build windows

package install

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
)

func TestInstallCopiesAndCreatesShortcut(t *testing.T) {
	base := t.TempDir()
	source := filepath.Join(base, "source", "KalyxDNS.exe")
	if err := os.MkdirAll(filepath.Dir(source), 0o755); err != nil {
		t.Fatal(err)
	}
	payload := []byte("KalyxDNS test binary payload")
	if err := os.WriteFile(source, payload, 0o755); err != nil {
		t.Fatal(err)
	}
	paths := Paths{
		InstallDir:   filepath.Join(base, "Program Files", "KalyxDNS"),
		ExePath:      filepath.Join(base, "Program Files", "KalyxDNS", "KalyxDNS.exe"),
		ShortcutPath: filepath.Join(base, "Start Menu", "Programs", "KalyxDNS.lnk"),
	}
	if IsInstalled(paths) {
		t.Fatal("fresh temp installation reports installed")
	}
	if err := Install(source, paths); err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	if !IsInstalled(paths) {
		t.Error("IsInstalled() = false after Install()")
	}
	got, err := os.ReadFile(paths.ExePath)
	if err != nil {
		t.Fatalf("read installed exe: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Errorf("installed bytes differ from source")
	}
	info, err := os.Stat(paths.ShortcutPath)
	if err != nil {
		t.Fatalf("shortcut missing: %v", err)
	}
	if info.Size() == 0 {
		t.Error("shortcut file is empty")
	}
	target, err := readShortcutTarget(paths.ShortcutPath)
	if err != nil {
		t.Fatalf("read shortcut target: %v", err)
	}
	if !SamePath(target, paths.ExePath) {
		t.Errorf("shortcut target = %q, want %q", target, paths.ExePath)
	}

	if SamePath(source, paths.ExePath) {
		t.Fatal("test setup unexpectedly treats the source and target as the same file")
	}

	// Reinstalling from the installed path repairs the shortcut without
	// failing to copy a file over itself.
	if err := os.WriteFile(paths.ShortcutPath, []byte("broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Install(paths.ExePath, paths); err != nil {
		t.Fatalf("Install(installed path) error = %v", err)
	}
	repaired, err := readShortcutTarget(paths.ShortcutPath)
	if err != nil {
		t.Fatalf("read repaired shortcut target: %v", err)
	}
	if !SamePath(repaired, paths.ExePath) {
		t.Errorf("repaired shortcut target = %q, want %q", repaired, paths.ExePath)
	}
}

func TestInstallRemovesPerUserShortcutAfterCommonIsCreated(t *testing.T) {
	base := t.TempDir()
	source := filepath.Join(base, "source", "KalyxDNS.exe")
	if err := os.MkdirAll(filepath.Dir(source), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, []byte("KalyxDNS test binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	userShortcut := filepath.Join(base, "user-start-menu", "KalyxDNS.lnk")
	if err := os.MkdirAll(filepath.Dir(userShortcut), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(userShortcut, []byte("old portable shortcut"), 0o644); err != nil {
		t.Fatal(err)
	}
	paths := Paths{
		InstallDir:       filepath.Join(base, "Program Files", "KalyxDNS"),
		ExePath:          filepath.Join(base, "Program Files", "KalyxDNS", "KalyxDNS.exe"),
		ShortcutPath:     filepath.Join(base, "common-start-menu", "KalyxDNS.lnk"),
		UserShortcutPath: userShortcut,
	}
	if err := Install(source, paths); err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	if _, err := os.Stat(paths.ShortcutPath); err != nil {
		t.Fatalf("common shortcut missing: %v", err)
	}
	if _, err := os.Stat(userShortcut); !os.IsNotExist(err) {
		t.Errorf("per-user shortcut was not removed after common shortcut creation: %v", err)
	}
}

func TestEnsureShortcutCreatesLinkAtCustomPath(t *testing.T) {
	base := t.TempDir()
	target := filepath.Join(base, "KalyxDNS.exe")
	if err := os.WriteFile(target, []byte("KalyxDNS test binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	shortcut := filepath.Join(base, "Start Menu", "Programs", "KalyxDNS.lnk")
	if err := EnsureShortcut(shortcut, target); err != nil {
		t.Fatalf("EnsureShortcut() error = %v", err)
	}
	got, err := readShortcutTarget(shortcut)
	if err != nil {
		t.Fatalf("readShortcutTarget() error = %v", err)
	}
	if !strings.EqualFold(got, target) {
		t.Errorf("shortcut target = %q, want %q", got, target)
	}
}

func TestInstallRejectsBadSource(t *testing.T) {
	paths := Paths{
		InstallDir:   t.TempDir(),
		ExePath:      filepath.Join(t.TempDir(), "KalyxDNS.exe"),
		ShortcutPath: filepath.Join(t.TempDir(), "KalyxDNS.lnk"),
	}
	if err := Install("", paths); err == nil {
		t.Error("Install(empty source) succeeded")
	}
	if err := Install(t.TempDir(), paths); err == nil {
		t.Error("Install(directory source) succeeded")
	}
	if err := Install(filepath.Join(t.TempDir(), "missing.exe"), paths); err == nil {
		t.Error("Install(missing source) succeeded")
	}
	if IsInstalled(Paths{ExePath: filepath.Join(t.TempDir(), "absent.exe")}) {
		t.Error("IsInstalled(absent) = true")
	}
}

func readShortcutTarget(path string) (string, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := ole.CoInitializeEx(0, ole.COINIT_APARTMENTTHREADED|ole.COINIT_DISABLE_OLE1DDE); err != nil {
		var oleErr *ole.OleError
		if !errors.As(err, &oleErr) || (oleErr.Code() != 1 && oleErr.Code() != 0x80010106) {
			return "", err
		}
	} else {
		defer ole.CoUninitialize()
	}
	unknown, err := oleutil.CreateObject("WScript.Shell")
	if err != nil {
		return "", err
	}
	defer unknown.Release()
	shell, err := unknown.QueryInterface(ole.IID_IDispatch)
	if err != nil {
		return "", err
	}
	defer shell.Release()
	result, err := oleutil.CallMethod(shell, "CreateShortcut", path)
	if err != nil {
		return "", err
	}
	defer result.Clear()
	shortcut := result.ToIDispatch()
	if shortcut == nil {
		return "", errors.New("shortcut dispatch is nil")
	}
	target, err := oleutil.GetProperty(shortcut, "TargetPath")
	if err != nil {
		return "", err
	}
	value, _ := target.Value().(string)
	if strings.TrimSpace(value) == "" {
		return "", errors.New("shortcut target is empty")
	}
	return value, nil
}
