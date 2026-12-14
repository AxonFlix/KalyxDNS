//go:build windows

package autostart

import (
	"context"
	"errors"
	"strings"
	"syscall"
	"testing"
)

func TestCommandQuoting(t *testing.T) {
	exe := `C:\Program Files\KalyxDNS\KalyxDNS.exe`
	got := Command(exe, "--minimized")
	want := syscall.EscapeArg(exe) + " --minimized"
	if got != want {
		t.Errorf("Command() = %q, want %q", got, want)
	}
	if !strings.Contains(got, `"C:\Program Files\KalyxDNS\KalyxDNS.exe"`) || !strings.HasSuffix(got, " --minimized") {
		t.Errorf("quoted command looks wrong: %q", got)
	}
	simple := Command(`C:\KalyxDNS.exe`, "--minimized")
	if simple != `C:\KalyxDNS.exe --minimized` {
		t.Errorf("simple Command() = %q", simple)
	}
	noArgs := Command(`C:\KalyxDNS.exe`)
	if noArgs != `C:\KalyxDNS.exe` {
		t.Errorf("Command() without args = %q", noArgs)
	}
}

func TestEnableRejectsBadPaths(t *testing.T) {
	if err := Enable(""); err == nil {
		t.Error("Enable(empty path) succeeded")
	}
	if err := Enable("KalyxDNS.exe"); err == nil {
		t.Error("Enable(non-path) succeeded")
	}
}

func TestCreateTaskArgs(t *testing.T) {
	args := createTaskArgs(`C:\Program Files\KalyxDNS\KalyxDNS.exe`, "--minimized")
	joined := strings.Join(args, "|")
	for _, want := range []string{"/Create", "/TN|KalyxDNS", "/SC|ONLOGON", "/RL|HIGHEST", "/F"} {
		if !strings.Contains(joined, want) {
			t.Errorf("task args %q do not contain %q", joined, want)
		}
	}
	if !strings.Contains(joined, `/TR|"C:\Program Files\KalyxDNS\KalyxDNS.exe" --minimized`) {
		t.Errorf("task action is not quoted: %q", joined)
	}
}

type fakeRunner struct {
	calls []string
	fn    func(ctx context.Context, name string, args ...string) ([]byte, error)
}

func (f *fakeRunner) run(ctx context.Context, name string, args ...string) ([]byte, error) {
	f.calls = append(f.calls, name+" "+strings.Join(args, " "))
	if f.fn != nil {
		return f.fn(ctx, name, args...)
	}
	return nil, nil
}

func TestEnableWithFakeRunner(t *testing.T) {
	runner := &fakeRunner{}
	if err := enableWith(context.Background(), runner.run, true, `C:\Program Files\KalyxDNS\KalyxDNS.exe`, "--minimized"); err != nil {
		t.Fatalf("enableWith() error = %v", err)
	}
	if len(runner.calls) != 1 || !strings.Contains(runner.calls[0], "schtasks.exe /Create") {
		t.Fatalf("unexpected calls: %v", runner.calls)
	}
	if !strings.Contains(runner.calls[0], "/RL HIGHEST") {
		t.Errorf("task is not elevated: %s", runner.calls[0])
	}

	runner = &fakeRunner{}
	err := enableWith(context.Background(), runner.run, false, `C:\Program Files\KalyxDNS\KalyxDNS.exe`, "--minimized")
	if !errors.Is(err, ErrNeedsAdmin) {
		t.Fatalf("enableWith(non-admin) error = %v, want ErrNeedsAdmin", err)
	}
	if len(runner.calls) != 0 {
		t.Errorf("non-admin enable still ran commands: %v", runner.calls)
	}
}

func TestDisableWithFakeRunner(t *testing.T) {
	runner := &fakeRunner{}
	if err := disableWith(context.Background(), runner.run, true); err != nil {
		t.Fatalf("disableWith(existing) error = %v", err)
	}
	if len(runner.calls) != 2 || !strings.Contains(runner.calls[1], "/Delete") {
		t.Errorf("unexpected calls: %v", runner.calls)
	}

	missing := &fakeRunner{fn: func(context.Context, string, ...string) ([]byte, error) {
		return nil, errors.New("task not found")
	}}
	if err := disableWith(context.Background(), missing.run, true); err != nil {
		t.Fatalf("disableWith(missing) error = %v, want nil", err)
	}
	if len(missing.calls) != 1 {
		t.Errorf("missing task should not be deleted: %v", missing.calls)
	}

	failing := &fakeRunner{fn: func(_ context.Context, _ string, args ...string) ([]byte, error) {
		if len(args) > 0 && args[0] == "/Query" {
			return nil, nil
		}
		return nil, errors.New("access denied")
	}}
	if err := disableWith(context.Background(), failing.run, true); err == nil {
		t.Error("disableWith(delete error) returned nil")
	}
	if err := disableWith(context.Background(), failing.run, false); !errors.Is(err, ErrNeedsAdmin) {
		t.Errorf("non-admin delete error = %v, want ErrNeedsAdmin", err)
	}
}
