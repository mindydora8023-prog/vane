//go:build !windows

package service

// The non-Windows answers for the parts that are Windows-only.
//
// Each one refuses plainly. A TUN device, a named pipe and a Windows service do not
// exist on another OS, and Vane does not target one; these stubs exist so the package
// still builds while the frontend is being worked on elsewhere.

import "errors"

// NewSCMBackend returns a backend that refuses to manage a service.
func NewSCMBackend() SCMBackend { return unsupportedSCM{} }

type unsupportedSCM struct{}

func (unsupportedSCM) Install(InstallOptions) error { return ErrUnsupported }
func (unsupportedSCM) Uninstall() error             { return ErrUnsupported }
func (unsupportedSCM) Status() (SCMStatus, error) {
	return SCMStatus{Error: ErrUnsupported.Error()}, nil
}

// RunService refuses: there is no service manager to run under.
func RunService(func(stop <-chan struct{}) error) error {
	return errors.New("service: only implemented on Windows")
}

// Elevated is false, because elevation is a Windows notion here.
func Elevated() bool { return false }

// CurrentUserSID has no meaning here: there is no pipe ACL to name a user in.
func CurrentUserSID() (string, error) {
	return "", errors.New("service: only implemented on Windows")
}
