//go:build windows

package sync

import (
	"bytes"
	"testing"
)

func TestWindowsDPAPISecretBoxRoundTripAndTamper(t *testing.T) {
	box := NewDPAPISecretBox()

	secret := []byte(`{"password":"dav-secret-password","passphrase":"correct horse battery staple"}`)
	sealed, err := box.Seal(secret)
	if err != nil {
		t.Fatalf("DPAPI Seal failed: %v", err)
	}
	if bytes.Equal(sealed, secret) || bytes.Contains(sealed, []byte("dav-secret-password")) {
		t.Fatalf("DPAPI ciphertext leaked plaintext bytes")
	}

	opened, err := box.Open(sealed)
	if err != nil {
		t.Fatalf("DPAPI Open failed: %v", err)
	}
	if !bytes.Equal(opened, secret) {
		t.Fatalf("DPAPI round-trip mismatch: got %q, want %q", opened, secret)
	}

	// Empty inputs are rejected cleanly without panic.
	if _, err := box.Seal(nil); err == nil {
		t.Fatalf("expected Seal(nil) error")
	}
	if _, err := box.Open(nil); err == nil {
		t.Fatalf("expected Open(nil) error")
	}

	// Tampered DPAPI blob must fail CryptUnprotectData without showing any UI dialog.
	corrupted := append([]byte(nil), sealed...)
	corrupted[len(corrupted)-1] ^= 0xFF
	if _, err := box.Open(corrupted); err == nil {
		t.Fatalf("expected tampered DPAPI ciphertext to fail Open")
	}
}
