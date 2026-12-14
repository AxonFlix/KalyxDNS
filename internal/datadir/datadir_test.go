package datadir

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AxonFlix/KalyxDNS/internal/privacy"
)

func TestResolveCreatesPrimaryDirectory(t *testing.T) {
	primary := filepath.Join(t.TempDir(), "KalyxDNS")
	res, err := Resolve(primary)
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	if res.Dir != primary {
		t.Errorf("Dir = %q, want %q", res.Dir, primary)
	}
	if res.Fallback || res.Temporary {
		t.Errorf("unexpected fallback: %+v", res)
	}
	if res.Reason != "" {
		t.Errorf("Reason = %q, want empty", res.Reason)
	}
	if len(res.Attempts) != 1 || !res.Attempts[0].Selected || res.Attempts[0].Error != "" {
		t.Errorf("attempts = %+v, want one clean selected attempt", res.Attempts)
	}
	if got := privacy.NewEnvironmentRedactor().PathLabel(primary); res.Label != got {
		t.Errorf("Label = %q, want %q", res.Label, got)
	}
	if info, statErr := os.Stat(primary); statErr != nil || !info.IsDir() {
		t.Fatalf("primary data directory was not created: %v", statErr)
	}
}

func TestResolveFallsBackWhenPrimaryIsAFile(t *testing.T) {
	base := t.TempDir()
	primary := filepath.Join(base, "KalyxDNS")
	if err := os.WriteFile(primary, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := Resolve(primary)
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	fallback := primary + "-fallback"
	if !res.Fallback || res.Temporary || res.Dir != fallback {
		t.Fatalf("resolution = %+v, want sibling fallback %q", res, fallback)
	}
	if len(res.Attempts) != 2 {
		t.Fatalf("attempts = %+v, want failed primary and selected fallback", res.Attempts)
	}
	if !strings.Contains(res.Attempts[0].Error, "dosya") {
		t.Errorf("primary error = %q, want a file-not-directory explanation", res.Attempts[0].Error)
	}
	if !res.Attempts[1].Selected || res.Attempts[1].Error != "" {
		t.Errorf("selected fallback attempt = %+v", res.Attempts[1])
	}
	if res.Reason == "" || !strings.Contains(res.Reason, res.Label) {
		t.Errorf("Reason = %q, want a readable fallback summary with %q", res.Reason, res.Label)
	}
	if strings.Contains(res.Reason, filepath.Dir(primary)) {
		t.Errorf("Reason leaked a raw directory: %q", res.Reason)
	}
	if info, statErr := os.Stat(fallback); statErr != nil || !info.IsDir() {
		t.Fatalf("fallback data directory was not created: %v", statErr)
	}
}

func TestResolveFallsBackToTemporaryDirectory(t *testing.T) {
	base := t.TempDir()
	primary := filepath.Join(base, "KalyxDNS")
	tempBase := filepath.Join(t.TempDir(), "temp-area")
	fail := func(path string, perm fs.FileMode) error {
		if strings.HasPrefix(strings.ToLower(path), strings.ToLower(tempBase)+string(os.PathSeparator)) {
			return nil
		}
		return &os.PathError{Op: "mkdir", Path: path, Err: fs.ErrPermission}
	}
	res, err := resolve(primary, tempBase, fail)
	if err != nil {
		t.Fatalf("resolve() error = %v", err)
	}
	if !res.Fallback || !res.Temporary {
		t.Fatalf("resolution = %+v, want temporary fallback", res)
	}
	if filepath.Dir(res.Dir) != tempBase {
		t.Errorf("Dir = %q, want a child of %q", res.Dir, tempBase)
	}
	if len(res.Attempts) != 3 {
		t.Fatalf("attempts = %+v, want three attempts", res.Attempts)
	}
	if res.Attempts[0].Error != "erişim engellendi" || res.Attempts[1].Error != "erişim engellendi" {
		t.Errorf("failure reasons = %q, %q; want access denied", res.Attempts[0].Error, res.Attempts[1].Error)
	}
	if !res.Attempts[2].Selected || res.Attempts[2].Error != "" || !res.Attempts[2].Temporary {
		t.Errorf("temporary attempt = %+v", res.Attempts[2])
	}
	if !strings.Contains(res.Reason, "erişim engellendi") || !strings.Contains(res.Reason, "geçici") {
		t.Errorf("Reason = %q, want access-denied and temporary-fallback wording", res.Reason)
	}
}

func TestResolveNoWritableDirectoryReturnsMaskedDiagnostics(t *testing.T) {
	base := t.TempDir()
	primary := filepath.Join(base, "KalyxDNS")
	tempBase := filepath.Join(t.TempDir(), "blocked-temp")
	fail := func(path string, perm fs.FileMode) error {
		return &os.PathError{Op: "mkdir", Path: path, Err: fs.ErrPermission}
	}
	res, err := resolve(primary, tempBase, fail)
	if res != nil || err == nil {
		t.Fatalf("resolve() = (%v, %v), want nil resolution and error", res, err)
	}
	var dataErr *Error
	if !errors.As(err, &dataErr) {
		t.Fatalf("error type = %T, want *datadir.Error", err)
	}
	if len(dataErr.Attempts) != 3 {
		t.Fatalf("attempts = %+v, want three", dataErr.Attempts)
	}
	message := err.Error()
	for _, want := range []string{"Denenen konumlar", "erişim engellendi", "Yapabilecekleriniz", "KALYXDNS_DATA_DIR"} {
		if !strings.Contains(message, want) {
			t.Errorf("error message missing %q:\n%s", want, message)
		}
	}
	if strings.Contains(message, primary) || strings.Contains(message, tempBase) {
		t.Errorf("error message leaked a raw path:\n%s", message)
	}
	if strings.Contains(strings.ToLower(message), `c:\users\`) {
		t.Errorf("error message leaked a user profile path:\n%s", message)
	}
}

func TestBuildCandidatesDeduplicates(t *testing.T) {
	tempBase := t.TempDir()
	primary := filepath.Join(tempBase, "KalyxDNS")
	candidates := buildCandidates(primary, tempBase)
	if len(candidates) != 3 {
		t.Fatalf("candidates = %+v, want three", candidates)
	}
	candidates = buildCandidates(primary, "")
	if len(candidates) != 2 {
		t.Fatalf("candidates without temp = %+v, want two", candidates)
	}
}
