//go:build windows

package singleinstance

import (
	"crypto/rand"
	"encoding/hex"
	"testing"
)

func TestAcquireNamedMutex(t *testing.T) {
	raw := make([]byte, 8)
	if _, err := rand.Read(raw); err != nil {
		t.Fatal(err)
	}
	name := `Local\KalyxDNS-test-` + hex.EncodeToString(raw)

	first, already, err := Acquire(name)
	if err != nil {
		t.Fatalf("first Acquire() error = %v", err)
	}
	if already || first == nil {
		t.Fatalf("first Acquire() = already %v lock %v, want a fresh lock", already, first)
	}

	second, already, err := Acquire(name)
	if err != nil {
		t.Fatalf("second Acquire() error = %v", err)
	}
	if !already || second != nil {
		t.Fatalf("second Acquire() = already %v lock %v, want alreadyRunning", already, second)
	}

	first.Release()
	first.Release() // idempotent

	third, already, err := Acquire(name)
	if err != nil {
		t.Fatalf("third Acquire() error = %v", err)
	}
	if already || third == nil {
		t.Fatalf("third Acquire() after release = already %v lock %v, want a fresh lock", already, third)
	}
	third.Release()
}
