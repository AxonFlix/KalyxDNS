package app

import (
	"fmt"
	"io"
	"log"
	"os"
	"sync"

	"github.com/AxonFlix/KalyxDNS/internal/config"
	"github.com/AxonFlix/KalyxDNS/internal/privacy"
)

const maxLogBytes = 5 << 20 // 5 MiB

type rotatingWriter struct {
	mu       sync.Mutex
	path     string
	file     *os.File
	size     int64
	maxBytes int64
}

func newRotatingWriter(path string, maxBytes int64) (*rotatingWriter, error) {
	w := &rotatingWriter{path: path, maxBytes: maxBytes}
	if err := w.open(); err != nil {
		return nil, err
	}
	return w, nil
}

func (w *rotatingWriter) open() error {
	f, err := os.OpenFile(w.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return err
	}
	w.file = f
	w.size = info.Size()
	return nil
}

func (w *rotatingWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil {
		if err := w.open(); err != nil {
			return 0, err
		}
	}
	if w.size+int64(len(p)) > w.maxBytes {
		_ = w.file.Close()
		w.file = nil
		_ = os.Remove(w.path + ".1")
		if err := os.Rename(w.path, w.path+".1"); err != nil && !os.IsNotExist(err) {
			// If rotation fails, keep appending rather than losing logs.
			_ = os.Remove(w.path + ".1")
		}
		if err := w.open(); err != nil {
			return 0, err
		}
	}
	n, err := w.file.Write(p)
	w.size += int64(n)
	return n, err
}

func (w *rotatingWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil {
		return nil
	}
	err := w.file.Close()
	w.file = nil
	return err
}

type redactingWriter struct {
	dst      io.Writer
	redactor *privacy.Redactor
}

func (w *redactingWriter) Write(p []byte) (int, error) {
	if w == nil || w.dst == nil {
		return 0, fmt.Errorf("günlük yazıcısı hazır değil")
	}
	message := string(p)
	if w.redactor != nil {
		message = w.redactor.Apply(message)
	}
	if _, err := io.WriteString(w.dst, message); err != nil {
		return 0, err
	}
	return len(p), nil
}

func newServiceLogger(dataDir string, override *log.Logger) (*log.Logger, func()) {
	if override != nil {
		return override, func() {}
	}
	restoreStderr := func() *log.Logger {
		return log.New(&redactingWriter{dst: os.Stderr, redactor: privacy.NewEnvironmentRedactor()}, "", log.LstdFlags|log.Lmicroseconds)
	}
	_ = os.MkdirAll(dataDir, 0o755)
	writer, err := newRotatingWriter(config.LogPath(dataDir), maxLogBytes)
	if err != nil {
		return restoreStderr(), func() {}
	}
	output := &redactingWriter{
		dst:      io.MultiWriter(writer, os.Stderr),
		redactor: privacy.NewEnvironmentRedactor(),
	}
	logger := log.New(output, "", log.LstdFlags|log.Lmicroseconds)
	logger.Printf("KalyxDNS günlüğü açıldı")
	return logger, func() { _ = writer.Close() }
}

// Version is the application version reported by the API and --version.
const Version = "1.0.0"

func formatError(prefix string, err error) string {
	if err == nil {
		return ""
	}
	return fmt.Sprintf("%s: %v", prefix, err)
}
