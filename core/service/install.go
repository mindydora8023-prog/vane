package service

// Installing and removing the service, behind an interface.
//
// The real implementation talks to the Service Control Manager, which requires elevation
// and changes the machine's service database. That is why it is behind an interface: a
// test that ran it would either fail without admin or, worse, succeed and leave a service
// behind. Every test here uses a mock.

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// SCMBackend is what the installer needs from the operating system.
type SCMBackend interface {
	// Install registers the service to run this executable, with the user whose
	// client may reach its pipe. The SID must be passed through: the service runs as
	// LocalSystem, so without it the pipe would be owned by SYSTEM and the desktop
	// user who installed it could not connect.
	Install(opts InstallOptions) error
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
	// UserSID is the account whose client may use the pipe. It is required: the
	// service runs as LocalSystem, and an ACL naming SYSTEM only would lock out the
	// user who installed it.
	UserSID string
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

// DefaultInstallDir is where an install stages the service and the engine.
//
// ProgramData rather than Program Files: the folder is machine-wide (so a service can
// read it from any account) and, once its DACL is locked, writable only by an
// administrator. The TUN device needs the engine to sit somewhere an unelevated process
// cannot replace, or the digest check would be protecting a file the attacker also chose.
func DefaultInstallDir() string {
	base := os.Getenv("ProgramData")
	if base == "" {
		// The variable is absent on a stripped environment; the drive-qualified
		// default is still a real path, and a service installed from there is
		// installable, just oddly placed.
		base = `C:\ProgramData`
	}
	return filepath.Join(base, "Vane", "bin")
}

// StageInstallOptions describe one install from a portable folder into the protected one.
type StageInstallOptions struct {
	// SourceExe is the vane-service.exe in the portable folder.
	SourceExe string
	// SourceResourcesDir is the portable folder's resources. Empty means
	// <dir(SourceExe)>\resources.
	SourceResourcesDir string
	// TargetDir is the protected folder. Empty means DefaultInstallDir().
	TargetDir string
	// UserSID is the account whose client may use the pipe. Required.
	UserSID string
	Version string
	// Backend registers the service. Required.
	Backend SCMBackend
	// ACL locks the target folder's DACL. Nil means DefaultACLSetter().
	ACL ACLSetter
}

// StagedExecutableName is the service binary inside the protected folder.
const StagedExecutableName = "vane-service.exe"

// StagedEngineName is the engine binary inside the protected folder.
const StagedEngineName = "mihomo.exe"

// StagedManifestName is the manifest inside the protected folder.
const StagedManifestName = "manifest.json"

// StageAndInstall copies a portable install into the protected folder and registers it.
//
// The order is the security property, and it is not the obvious one:
//
//  1. The source engine's digest is checked against the source manifest before anything
//     is copied, so a tampered download is refused before it can be placed where the
//     service would run it.
//  2. The target folder's DACL is locked before the binaries land in it. Copying first
//     and locking afterwards would leave a window in which any user could replace the
//     engine the service is about to run.
//  3. The staged engine is re-hashed after the copy, because a copy is a second chance
//     for the bytes to differ from the ones that were verified.
func StageAndInstall(opts StageInstallOptions) (string, error) {
	if err := ValidateInstallPath(opts.SourceExe); err != nil {
		return "", fmt.Errorf("service: portable folder: %w", err)
	}
	// The SID is validated before anything is written: a malformed one becomes an
	// invalid security descriptor at the very end of the install, after the copies.
	if _, err := BuildPipeSDDL(opts.UserSID); err != nil {
		return "", err
	}
	if opts.Backend == nil {
		return "", errors.New("service: no SCM backend to install with")
	}
	acl := opts.ACL
	if acl == nil {
		acl = DefaultACLSetter()
	}
	targetDir := strings.TrimSpace(opts.TargetDir)
	if targetDir == "" {
		targetDir = DefaultInstallDir()
	}
	resources := strings.TrimSpace(opts.SourceResourcesDir)
	if resources == "" {
		resources = filepath.Join(filepath.Dir(opts.SourceExe), "resources")
	}

	sourceEngine := filepath.Join(resources, "bin", StagedEngineName)
	sourceManifest := filepath.Join(resources, StagedManifestName)

	// 1. What the manifest says the engine should hash to, then what it does.
	expected, err := ExpectedEngineSHA256FromManifest(sourceManifest)
	if err != nil {
		return "", fmt.Errorf("service: portable folder: %w", err)
	}
	if _, err := VerifyBinarySHA256(sourceEngine, expected); err != nil {
		return "", fmt.Errorf("service: portable engine: %w", err)
	}

	// 2. Stop an existing service before replacing its binaries, then lock the folder.
	if st, stErr := opts.Backend.Status(); stErr == nil && st.Installed {
		if err := opts.Backend.Uninstall(); err != nil {
			return "", fmt.Errorf("service: stop existing service: %w", err)
		}
	}
	for cur := filepath.Clean(targetDir); ; {
		if reparse, err := isReparsePoint(cur); err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				return "", fmt.Errorf("service: inspect %s: %w", cur, err)
			}
		} else if reparse {
			return "", fmt.Errorf("service: %s must not be a symlink or reparse point", cur)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return "", fmt.Errorf("service: create %s: %w", targetDir, err)
	}
	if err := acl.LockDir(targetDir, BuildInstallDirSDDL()); err != nil {
		return "", fmt.Errorf("service: lock %s: %w", targetDir, err)
	}
	workDir := filepath.Join(targetDir, "work")
	if reparse, err := isReparsePoint(workDir); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("service: inspect %s: %w", workDir, err)
		}
	} else if reparse {
		return "", fmt.Errorf("service: %s must not be a symlink or reparse point", workDir)
	}
	if err := os.MkdirAll(workDir, 0o700); err != nil {
		return "", fmt.Errorf("service: create %s: %w", workDir, err)
	}
	if err := acl.LockDir(workDir, BuildWorkDirSDDL()); err != nil {
		return "", fmt.Errorf("service: lock %s: %w", workDir, err)
	}

	stagedEngine := filepath.Join(targetDir, StagedEngineName)
	stagedManifest := filepath.Join(targetDir, StagedManifestName)
	stagedExe := filepath.Join(targetDir, StagedExecutableName)

	for _, copy := range []struct{ from, to string }{
		{opts.SourceExe, stagedExe},
		{sourceEngine, stagedEngine},
		{sourceManifest, stagedManifest},
	} {
		if err := copyFileAtomic(copy.from, copy.to); err != nil {
			return "", err
		}
	}

	// 3. The bytes on disk, not the bytes that were read.
	if _, err := VerifyBinarySHA256(stagedEngine, expected); err != nil {
		return "", fmt.Errorf("service: staged engine: %w", err)
	}

	if err := opts.Backend.Install(InstallOptions{
		ExePath: stagedExe,
		Version: opts.Version,
		UserSID: opts.UserSID,
	}); err != nil {
		return "", err
	}
	return stagedExe, nil
}

// copyFileAtomic writes a file through a temp sibling and a rename, so a crash mid-copy
// cannot leave a half-written executable where the service would run it.
func copyFileAtomic(from, to string) error {
	source, err := os.Open(from)
	if err != nil {
		return fmt.Errorf("service: open %s: %w", filepath.Base(from), err)
	}
	defer source.Close()

	dir := filepath.Dir(to)
	temp, err := os.CreateTemp(dir, "."+filepath.Base(to)+".*")
	if err != nil {
		return fmt.Errorf("service: temp file for %s: %w", filepath.Base(to), err)
	}
	tempName := temp.Name()
	defer os.Remove(tempName)

	if _, err := io.Copy(temp, source); err != nil {
		temp.Close()
		return fmt.Errorf("service: copy %s: %w", filepath.Base(to), err)
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return fmt.Errorf("service: sync %s: %w", filepath.Base(to), err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("service: close %s: %w", filepath.Base(to), err)
	}
	if err := os.Rename(tempName, to); err != nil {
		return fmt.Errorf("service: replace %s: %w", filepath.Base(to), err)
	}
	return nil
}
