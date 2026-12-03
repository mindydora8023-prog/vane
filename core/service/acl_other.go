//go:build !windows

package service

// A TUN device, a named pipe and a Windows service do not exist on another OS, and Vane
// does not target one. The stub exists so the package still builds; it refuses rather
// than pretending the folder was locked.

// unsupportedACL refuses every request.
type unsupportedACL struct{}

// defaultACLSetter returns the refusing stub.
func defaultACLSetter() ACLSetter { return unsupportedACL{} }

// LockDir refuses: there is no Windows DACL to set.
func (unsupportedACL) LockDir(string, string) error { return ErrUnsupported }
