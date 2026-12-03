package service

// Installing and removing the service, behind an interface.
//
// The real implementation talks to the Service Control Manager, which requires elevation
// and changes the machine's service database. That is why it is behind an interface: a
// test that ran it would either fail without admin or, worse, succeed and leave a service
// behind. Every test here uses a mock.

// SCMBackend is what the installer needs from the operating system.
type SCMBackend interface {
	// Install registers the service to run this executable.
	Install(exePath string, version string) error
	// Uninstall stops and removes the service. Removing one that is absent is not an
	// error: the goal is "not installed", and it is already true.
	Uninstall() error
	// Status reports whether it is installed and running.
	Status() (SCMStatus, error)
}

// SCMStatus is the service's registration state.
type SCMStatus struct {
	Installed bool   `json:"installed"`
	Running   bool   `json:"running"`
	Version   string `json:"version,omitempty"`
	// Error is why a status could not be read, when it could not.
	Error string `json:"error,omitempty"`
}

// InstallOptions are what an install needs beyond the backend.
type InstallOptions struct {
	// ExePath is the service executable's path. It must be absolute: a service is
	// started by the SCM from an arbitrary working directory, so a relative path would
	// point somewhere that has nothing to do with the install.
	ExePath string
	Version string
}

// ValidateInstallPath checks that a service executable path is absolute and an .exe.
func ValidateInstallPath(exePath string) error {
	if exePath == "" {
		return errEmptyInstallPath
	}
	if !isAbsPath(exePath) {
		return errRelativeInstallPath
	}
	if extOf(exePath) != ".exe" {
		return errNotExecutable
	}
	return nil
}
