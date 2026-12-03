package service

// Locking the install folder's permissions, behind an interface.
//
// The real implementation changes a machine-wide ACL and needs administrator rights. A
// test that ran it would either fail without elevation or, worse, succeed and leave a
// folder whose permissions it changed. Every test here supplies a fake.
//
// The interface is one method because there is one thing to say: this folder is the
// service's, and only an administrator may write to it.

// ACLSetter applies a security descriptor to a directory.
type ACLSetter interface {
	// LockDir replaces dir's DACL with sddl, marked protected so inheritance cannot
	// widen it.
	LockDir(dir, sddl string) error
}

// DefaultACLSetter returns the setter for this platform.
func DefaultACLSetter() ACLSetter { return defaultACLSetter() }
