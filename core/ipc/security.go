// Package ipc implements Vane 2.0's Named Pipe (Windows, protected by explicit
// user SID SDDL DACL + FILE_FLAG_FIRST_PIPE_INSTANCE) and Unix domain socket
// (non-Windows) NDJSON RPC and 1Hz zero-polling event subscription transport.
package ipc

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

const (
	// LocalSystemSID is the Windows NT AUTHORITY\SYSTEM SID (Session 0 service identity).
	// It must never be persisted or used as the target interactive user SID.
	LocalSystemSID = "S-1-5-18"
)

var (
	// ErrDaemonUnavailable indicates vaned is not listening on the target pipe/socket.
	ErrDaemonUnavailable = errors.New("ipc: vaned daemon is not running or pipe is unavailable")

	// ErrInvalidUserSID indicates a malformed or injected Windows SID string.
	ErrInvalidUserSID = errors.New("ipc: invalid Windows user SID")

	// ErrSystemSIDNotAllowed indicates S-1-5-18 (LocalSystem) was passed where an
	// interactive desktop user SID is required.
	ErrSystemSIDNotAllowed = errors.New("ipc: LocalSystem SID S-1-5-18 cannot be used as interactive user SID")

	strictUserSIDPattern = regexp.MustCompile(`^S-1-[0-9]+(-[0-9]+)+$`)
)

// IsSystemSID reports whether sid is the Windows LocalSystem account (S-1-5-18).
func IsSystemSID(sid string) bool {
	return strings.EqualFold(strings.TrimSpace(sid), LocalSystemSID)
}

// ValidateUserSID strictly validates a Windows user SID against ^S-1-\d+(-\d+)+$
// without trimming (preventing SDDL or command-line argument injection) and
// rejects S-1-5-18 (LocalSystem).
func ValidateUserSID(sid string) error {
	if !strictUserSIDPattern.MatchString(sid) {
		return fmt.Errorf("%w: %q", ErrInvalidUserSID, sid)
	}
	if IsSystemSID(sid) {
		return ErrSystemSIDNotAllowed
	}
	return nil
}

// ResolveUserSID validates explicitSID if non-empty, or queries CurrentUserSID()
// from the current process token when explicitSID is empty.
func ResolveUserSID(explicitSID string) (string, error) {
	if explicitSID != "" {
		if err := ValidateUserSID(explicitSID); err != nil {
			return "", err
		}
		return explicitSID, nil
	}
	cur, err := CurrentUserSID()
	if err != nil {
		return "", err
	}
	if err := ValidateUserSID(cur); err != nil {
		return "", err
	}
	return cur, nil
}

// BuildPipeSDDL constructs the protected Named Pipe DACL granting full control
// exclusively to LocalSystem (SY), Administrators (BA), and userSID:
//
//	D:P(A;;GA;;;SY)(A;;GA;;;BA)(A;;GA;;;<UserSID>)
func BuildPipeSDDL(userSID string) (string, error) {
	if err := ValidateUserSID(userSID); err != nil {
		return "", err
	}
	return "D:P(A;;GA;;;SY)(A;;GA;;;BA)(A;;GA;;;" + userSID + ")", nil
}

// BuildDataDirSDDL constructs the protected directory DACL (with object and
// container inheritance) granting full control exclusively to LocalSystem (SY),
// Administrators (BA), and userSID:
//
//	D:P(A;OICI;GA;;;SY)(A;OICI;GA;;;BA)(A;OICI;GA;;;<UserSID>)
func BuildDataDirSDDL(userSID string) (string, error) {
	if err := ValidateUserSID(userSID); err != nil {
		return "", err
	}
	return "D:P(A;OICI;GA;;;SY)(A;OICI;GA;;;BA)(A;OICI;GA;;;" + userSID + ")", nil
}

// ACLSetter abstracts applying a protected SDDL DACL to a directory tree so
// unit tests never mutate host filesystem ACLs.
type ACLSetter interface {
	LockDir(dir, sddl string) error
}

// DefaultACLSetter returns the platform directory DACL setter.
func DefaultACLSetter() ACLSetter {
	return defaultACLSetter()
}

// LockDirectoryDACL applies BuildDataDirSDDL(userSID) to dir using setter (or
// DefaultACLSetter() when setter is nil).
func LockDirectoryDACL(dir, userSID string, setter ACLSetter) error {
	sddl, err := BuildDataDirSDDL(userSID)
	if err != nil {
		return err
	}
	if setter == nil {
		setter = DefaultACLSetter()
	}
	return setter.LockDir(dir, sddl)
}
