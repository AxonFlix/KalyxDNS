package app

import (
	"bytes"
	"strings"
	"testing"

	"github.com/AxonFlix/KalyxDNS/internal/privacy"
)

func TestRedactingWriterPreservesWriteContracts(t *testing.T) {
	var out bytes.Buffer
	redactor := privacy.NewRedactor([]privacy.Root{{Path: `C:\Users\Example`, Label: "%USERPROFILE%"}})
	writer := &redactingWriter{dst: &out, redactor: redactor}
	input := "path C:\\Users\\Example\\file.txt\n"
	n, err := writer.Write([]byte(input))
	if err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	if n != len(input) {
		t.Errorf("Write() returned %d, want %d", n, len(input))
	}
	if strings.Contains(out.String(), `C:\Users\Example`) {
		t.Errorf("output contains the private path: %q", out.String())
	}
	if !strings.Contains(out.String(), `%USERPROFILE%\file.txt`) {
		t.Errorf("output was not rewritten: %q", out.String())
	}
}
