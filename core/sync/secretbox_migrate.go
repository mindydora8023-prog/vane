package sync

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// LegacyScopeReporter is implemented by SecretBox values that still accept an
// older sealed format but produce the current format from Seal.
type LegacyScopeReporter interface {
	UsesLegacyScope(sealed []byte) bool
}

// MigrateLegacySealedFile re-seals a device-local credential file when it was
// written in a legacy format. A missing file or a file already in the current
// format is a no-op. The rewrite is atomic so readers see either the old blob
// or the new blob, never a partial one.
func MigrateLegacySealedFile(box SecretBox, path string) error {
	if box == nil {
		return ErrSecretBoxUnavailable
	}
	reporter, ok := box.(LegacyScopeReporter)
	if !ok {
		return nil
	}
	sealed, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if !reporter.UsesLegacyScope(sealed) {
		return nil
	}
	plain, err := box.Open(sealed)
	if err != nil {
		return fmt.Errorf("sync: open legacy sealed file %s: %w", filepath.Base(path), err)
	}
	upgraded, err := box.Seal(plain)
	if err != nil {
		return fmt.Errorf("sync: reseal %s: %w", filepath.Base(path), err)
	}
	if err := writeFileAtomic(path, upgraded, 0o600); err != nil {
		return fmt.Errorf("sync: write migrated %s: %w", filepath.Base(path), err)
	}
	return nil
}
