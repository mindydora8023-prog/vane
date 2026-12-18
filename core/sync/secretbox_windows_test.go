//go:build windows

package sync

import (
	"bytes"
	"os"
	"path/filepath"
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

func TestWindowsDPAPIUsesMachineScopeAndMigratesLegacyUserBlob(t *testing.T) {
	box := NewDPAPISecretBox()
	secret := []byte(`{"password":"dav-secret-password","passphrase":"correct horse battery staple"}`)

	sealed, err := box.Seal(secret)
	if err != nil {
		t.Fatalf("DPAPI Seal failed: %v", err)
	}
	if !bytes.HasPrefix(sealed, dpapiMachinePrefix) {
		t.Fatalf("Seal must emit the machine-scoped format marker")
	}
	if reporter, ok := box.(LegacyScopeReporter); !ok || reporter.UsesLegacyScope(sealed) {
		t.Fatalf("machine-scoped blob must not be reported as legacy")
	}
	opened, err := box.Open(sealed)
	if err != nil || !bytes.Equal(opened, secret) {
		t.Fatalf("machine-scoped round-trip failed: opened=%q err=%v", opened, err)
	}

	// Produce a real legacy user-scoped DPAPI blob (bare ciphertext, no marker).
	legacy, err := callDPAPI(procCryptProtectData, secret, cryptProtectUIForbidden)
	if err != nil {
		t.Fatalf("legacy user-scoped CryptProtectData failed: %v", err)
	}
	if reporter, ok := box.(LegacyScopeReporter); !ok || !reporter.UsesLegacyScope(legacy) {
		t.Fatalf("bare user-scoped blob must be reported as legacy")
	}
	if opened, err := box.Open(legacy); err != nil || !bytes.Equal(opened, secret) {
		t.Fatalf("legacy user-scoped blob must remain readable: opened=%q err=%v", opened, err)
	}

	path := filepath.Join(t.TempDir(), "sync-secrets.bin")
	if err := os.WriteFile(path, legacy, 0o600); err != nil {
		t.Fatalf("write legacy blob: %v", err)
	}
	if err := MigrateLegacySealedFile(box, path); err != nil {
		t.Fatalf("MigrateLegacySealedFile failed: %v", err)
	}
	migrated, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read migrated blob: %v", err)
	}
	if !bytes.HasPrefix(migrated, dpapiMachinePrefix) {
		t.Fatalf("migrated file must use machine-scoped format")
	}
	if reporter, ok := box.(LegacyScopeReporter); !ok || reporter.UsesLegacyScope(migrated) {
		t.Fatalf("migrated file must not be reported as legacy")
	}
	if opened, err := box.Open(migrated); err != nil || !bytes.Equal(opened, secret) {
		t.Fatalf("migrated blob must open with the same plaintext: opened=%q err=%v", opened, err)
	}
	// Tampered machine-scoped ciphertext must fail without UI.
	bad := append([]byte(nil), migrated...)
	bad[len(bad)-1] ^= 0xFF
	if _, err := box.Open(bad); err == nil {
		t.Fatalf("expected tampered machine-scoped ciphertext to fail Open")
	}
}
