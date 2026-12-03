//go:build windows

package service

// The two questions this package asks about its own process, both reads that change
// nothing:
//
//	Am I elevated?          the UI offers "install" only when it can be done
//	What is my SID?         the pipe's ACL names this user, so it must be resolved
//
// Both use the standard library's token support rather than raw unsafe calls: the
// token's own methods already handle the structure sizes correctly.

import (
	"fmt"

	"golang.org/x/sys/windows"
)

// windowsElevated reports whether this process runs elevated.
//
// The token's elevation flag distinguishes an administrator who approved the prompt from
// one who did not: both hold the Administrators group, but only one holds it enabled.
func windowsElevated() bool {
	token, err := windows.OpenCurrentProcessToken()
	if err != nil {
		return false
	}
	defer token.Close()
	return token.IsElevated()
}

// CurrentUserSID returns this process's user SID in string form, e.g. S-1-5-21-...-1001.
//
// It is the SID the pipe's ACL grants, so it must come from the token and not from a
// user name: a name can be renamed, and a domain account's name is not its identity.
func CurrentUserSID() (string, error) {
	token, err := windows.OpenCurrentProcessToken()
	if err != nil {
		return "", fmt.Errorf("service: open the process token: %w", err)
	}
	defer token.Close()

	user, err := token.GetTokenUser()
	if err != nil {
		return "", fmt.Errorf("service: read the token's user: %w", err)
	}
	if user.User.Sid == nil {
		return "", fmt.Errorf("service: the process token has no user SID")
	}
	return user.User.Sid.String(), nil
}
