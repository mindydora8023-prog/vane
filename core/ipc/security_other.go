//go:build !windows

package ipc

import (
	"fmt"
	"os"
)

// CurrentUserSID returns a deterministic synthetic non-SYSTEM user SID on
// non-Windows platforms so cross-platform tests and builds succeed.
func CurrentUserSID() (string, error) {
	return fmt.Sprintf("S-1-5-21-0-0-0-%d", os.Getuid()+1000), nil
}

// IsProcessElevated reports whether the current process runs as root on Unix.
func IsProcessElevated() bool {
	return os.Geteuid() == 0
}

type posixACLSetter struct{}

func defaultACLSetter() ACLSetter { return posixACLSetter{} }

func (posixACLSetter) LockDir(dir, _ string) error {
	return os.Chmod(dir, 0o700)
}
