//go:build !windows

package service

import "os"

// A TUN device, a named pipe and a Windows service do not exist on another OS, and Vane
// does not target one. The stub exists so the package still builds; it refuses rather
// than pretending the folder was locked.

// unsupportedACL refuses every request.
type unsupportedACL struct{}

// defaultACLSetter returns the refusing stub.
func defaultACLSetter() ACLSetter { return unsupportedACL{} }

// LockDir refuses: there is no Windows DACL to set.
func (unsupportedACL) LockDir(string, string) error { return ErrUnsupported }

// isReparsePoint reports whether path is a symbolic link on non-Windows hosts.
func isReparsePoint(path string) (bool, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return false, err
	}
	return info.Mode()&os.ModeSymlink != 0, nil
}
