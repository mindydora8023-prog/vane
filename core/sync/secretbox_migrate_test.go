package sync

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

const currentTestScopePrefix = "machine:"

// prefixingLegacyBox is a deterministic SecretBox double whose old format was
// bare plaintext and whose current format carries a scope marker.
type prefixingLegacyBox struct{}

func (prefixingLegacyBox) Seal(plain []byte) ([]byte, error) {
	return append([]byte(currentTestScopePrefix), plain...), nil
}

func (prefixingLegacyBox) Open(sealed []byte) ([]byte, error) {
	return bytes.TrimPrefix(sealed, []byte(currentTestScopePrefix)), nil
}

func (prefixingLegacyBox) UsesLegacyScope(sealed []byte) bool {
	return !bytes.HasPrefix(sealed, []byte(currentTestScopePrefix))
}

func TestMigrateLegacySealedFileIsNoOpWhenMissingOrCurrent(t *testing.T) {
	box := prefixingLegacyBox{}
	dir := t.TempDir()

	if err := MigrateLegacySealedFile(box, filepath.Join(dir, "missing.bin")); err != nil {
		t.Fatalf("missing file must be a no-op: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "missing.bin")); !os.IsNotExist(err) {
		t.Fatalf("missing file must not be created")
	}

	current := []byte(currentTestScopePrefix + "already-current")
	path := filepath.Join(dir, "current.bin")
	if err := os.WriteFile(path, current, 0o600); err != nil {
		t.Fatalf("write current blob: %v", err)
	}
	if err := MigrateLegacySealedFile(box, path); err != nil {
		t.Fatalf("current file migration failed: %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read current blob: %v", err)
	}
	if !bytes.Equal(after, current) {
		t.Fatalf("current-format file must not be rewritten: got %q want %q", after, current)
	}
}

func TestLoadSecretsMigratesLegacyBlobForServiceReads(t *testing.T) {
	dir := t.TempDir()
	box := prefixingLegacyBox{}
	mgr, err := NewManager(ManagerOptions{
		DataDir:    dir,
		ConfigPath: filepath.Join(dir, "vane.yaml"),
		SecretBox:  box,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	want := Secrets{Password: "dav-password", Passphrase: "correct horse battery staple"}
	raw, err := json.Marshal(want)
	if err != nil {
		t.Fatalf("marshal secrets: %v", err)
	}
	// Simulate a legacy user-scoped file: no current format marker.
	if err := os.WriteFile(mgr.secretsPath, raw, 0o600); err != nil {
		t.Fatalf("write legacy secrets: %v", err)
	}

	got, err := mgr.loadSecretsLocked()
	if err != nil {
		t.Fatalf("loadSecretsLocked: %v", err)
	}
	if got != want {
		t.Fatalf("secrets mismatch: got %+v want %+v", got, want)
	}
	onDisk, err := os.ReadFile(mgr.secretsPath)
	if err != nil {
		t.Fatalf("read migrated secrets: %v", err)
	}
	if !bytes.HasPrefix(onDisk, []byte(currentTestScopePrefix)) {
		t.Fatalf("legacy secrets were not rewritten in current format")
	}
	if again, err := mgr.loadSecretsLocked(); err != nil || again != want {
		t.Fatalf("migrated secrets must stay readable: got %+v err=%v", again, err)
	}
}

func TestLoadSecretsMissingFileReportsNotConfigured(t *testing.T) {
	dir := t.TempDir()
	mgr, err := NewManager(ManagerOptions{
		DataDir:    dir,
		ConfigPath: filepath.Join(dir, "vane.yaml"),
		SecretBox:  prefixingLegacyBox{},
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	if _, err := mgr.loadSecretsLocked(); err != ErrNotConfigured {
		t.Fatalf("missing secrets file must report ErrNotConfigured, got %v", err)
	}
}
