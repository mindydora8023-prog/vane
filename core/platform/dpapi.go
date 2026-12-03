package platform

// Protecting a local secret with the machine's own key.
//
// WebDAV credentials and the snapshot passphrase must be usable without asking the user
// every time, and must not be readable by another account on the same machine. Windows
// answers that with DPAPI: the ciphertext is bound to the account and the machine, so a
// copy of the file on another machine decrypts to nothing.
//
// The interface exists because a test cannot arrange for a second account, and because the
// package must build on a platform that has no DPAPI. Its tests use the real Windows
// implementation - the round trip is the point - but nothing there touches a file.

// SecretBox encrypts a secret for storage on this machine.
type SecretBox interface {
	// Protect returns ciphertext that only this account on this machine can open.
	Protect(plain []byte) ([]byte, error)
	// Unprotect reverses Protect.
	Unprotect(cipher []byte) ([]byte, error)
	// Describe names the mechanism, for the settings page and for logs.
	Describe() string
}

// DefaultSecretBox returns the box for this platform.
func DefaultSecretBox() SecretBox { return defaultSecretBox() }
