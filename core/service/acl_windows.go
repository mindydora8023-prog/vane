//go:build windows

package service

// The one place this package changes a permission.

import (
	"fmt"

	"golang.org/x/sys/windows"
)

// windowsACL is the real implementation.
type windowsACL struct{}

// defaultACLSetter returns the Windows setter.
func defaultACLSetter() ACLSetter { return windowsACL{} }

// LockDir replaces dir's DACL with the one sddl describes.
//
// The DACL is marked protected, which is the part that matters: without it, inheritance
// from ProgramData would re-add an ACE for a group the descriptor deliberately omits, and
// the folder would be writable by exactly the accounts the install is defending against.
func (windowsACL) LockDir(dir, sddl string) error {
	descriptor, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return fmt.Errorf("service: build security descriptor: %w", err)
	}
	dacl, _, err := descriptor.DACL()
	if err != nil {
		return fmt.Errorf("service: read the descriptor's DACL: %w", err)
	}
	if dacl == nil {
		// A descriptor with no DACL grants everyone everything, which is the opposite
		// of what this function is for.
		return fmt.Errorf("service: the security descriptor has no DACL")
	}
	// A nil owner and group leave those entries as they are; only the DACL is replaced.
	if err := windows.SetNamedSecurityInfo(
		dir,
		windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil, nil, dacl, nil,
	); err != nil {
		return fmt.Errorf("service: set the DACL on %s: %w", dir, err)
	}
	return nil
}
