//go:build windows

package ipc

import (
	"fmt"
	"io/fs"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// CurrentUserSID returns the current Windows process token's user SID string
// (for example, "S-1-5-21-...-1001").
func CurrentUserSID() (string, error) {
	token, err := windows.OpenCurrentProcessToken()
	if err != nil {
		return "", fmt.Errorf("ipc: open current process token: %w", err)
	}
	defer token.Close()

	user, err := token.GetTokenUser()
	if err != nil {
		return "", fmt.Errorf("ipc: query token user: %w", err)
	}
	if user.User.Sid == nil {
		return "", fmt.Errorf("ipc: process token contains nil user SID")
	}
	return user.User.Sid.String(), nil
}

// IsProcessElevated reports whether the current Windows process token is elevated.
func IsProcessElevated() bool {
	token, err := windows.OpenCurrentProcessToken()
	if err != nil {
		return false
	}
	defer token.Close()
	return token.IsElevated()
}

type windowsACLSetter struct{}

func defaultACLSetter() ACLSetter { return windowsACLSetter{} }

func (windowsACLSetter) LockDir(dir, sddl string) error {
	descriptor, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return fmt.Errorf("ipc: parse directory SDDL: %w", err)
	}
	dacl, _, err := descriptor.DACL()
	if err != nil {
		return fmt.Errorf("ipc: extract directory DACL: %w", err)
	}
	if dacl == nil {
		return fmt.Errorf("ipc: directory SDDL contains nil DACL")
	}

	return filepath.WalkDir(dir, func(p string, _ fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return fmt.Errorf("ipc: inspect %s: %w", p, walkErr)
		}
		reparse, err := isReparsePoint(p)
		if err != nil {
			return fmt.Errorf("ipc: check attributes on %s: %w", p, err)
		}
		if reparse {
			return fmt.Errorf("ipc: %s must not be a symlink or reparse point", p)
		}
		if err := windows.SetNamedSecurityInfo(
			p,
			windows.SE_FILE_OBJECT,
			windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
			nil, nil, dacl, nil,
		); err != nil {
			return fmt.Errorf("ipc: apply protected DACL on %s: %w", p, err)
		}
		return nil
	})
}

func isReparsePoint(path string) (bool, error) {
	ptr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return false, err
	}
	attrs, err := windows.GetFileAttributes(ptr)
	if err != nil {
		return false, err
	}
	return (attrs & windows.FILE_ATTRIBUTE_REPARSE_POINT) != 0, nil
}
