package activation

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
)

func TestWriteReadRemoveHint(t *testing.T) {
	manager := New(t.TempDir())
	key := "0123456789abcdef0123"
	if err := manager.Write(key, "http://127.0.0.1:19850", 4242); err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	hint, err := manager.Read(key)
	if err != nil {
		t.Fatalf("Read() error = %v", err)
	}
	if hint.PID != 4242 || hint.UIURL != "http://127.0.0.1:19850" {
		t.Errorf("hint = %+v", hint)
	}
	if err := manager.Remove(key, 9999); err != nil {
		t.Fatalf("Remove(other pid) error = %v", err)
	}
	if _, err := manager.Read(key); err != nil {
		t.Errorf("foreign Remove deleted the hint: %v", err)
	}
	if err := manager.Remove(key, 4242); err != nil {
		t.Fatalf("Remove(own pid) error = %v", err)
	}
	if _, err := manager.Read(key); err == nil {
		t.Error("Read() succeeded after own Remove()")
	}
}

func TestActivateOpensRunningInstance(t *testing.T) {
	var opened atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			_, _ = io.WriteString(w, `<html><head><meta name="kalyx-token" content="run-token"></head></html>`)
		case "/api/system/open-ui":
			if r.Method != http.MethodPost || r.Header.Get("X-Kalyx-Token") != "run-token" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			opened.Store(true)
			_, _ = io.WriteString(w, `{"ok":true}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	manager := New(t.TempDir())
	key := "abcdefabcdefabcdefab"
	if err := manager.Write(key, server.URL, os.Getpid()); err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	if err := manager.Activate(key); err != nil {
		t.Fatalf("Activate() error = %v", err)
	}
	if !opened.Load() {
		t.Error("running instance did not receive the open-ui request")
	}
}

func TestActivateRejectsNonLoopbackHint(t *testing.T) {
	manager := New(t.TempDir())
	key := "11111111111111111111"
	if err := manager.Write(key, "http://example.com:19850", os.Getpid()); err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	if err := manager.Activate(key); err == nil {
		t.Error("Activate() accepted a non-loopback hint")
	}
}

func TestActivateRequiresTokenInPanelHTML(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "<html>not kalyxdns</html>")
	}))
	defer server.Close()
	manager := New(t.TempDir())
	key := "22222222222222222222"
	if err := manager.Write(key, server.URL, os.Getpid()); err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	if err := manager.Activate(key); err == nil {
		t.Error("Activate() succeeded without a panel token")
	}
}

func TestInvalidKeyRejected(t *testing.T) {
	manager := New(t.TempDir())
	for _, key := range []string{"", "../escape", "not-hex"} {
		if err := manager.Write(key, "http://127.0.0.1:19850", os.Getpid()); err == nil {
			t.Errorf("Write(%q) succeeded, want error", key)
		}
	}
}
