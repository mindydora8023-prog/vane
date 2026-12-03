//go:build !windows

package platform

// There is no DPAPI here, and Vane does not target a machine that would need one. The
// stub refuses rather than storing the secret in the clear: a fallback that silently kept
// a password plaintext would be worse than a sync that does not work.

import "errors"

// unsupportedSecretBox refuses every request.
type unsupportedSecretBox struct{}

// defaultSecretBox returns the refusing stub.
func defaultSecretBox() SecretBox { return unsupportedSecretBox{} }

// Describe names the (absent) mechanism.
func (unsupportedSecretBox) Describe() string { return "unsupported" }

// Protect refuses.
func (unsupportedSecretBox) Protect([]byte) ([]byte, error) {
	return nil, errors.New("platform: DPAPI is only available on Windows")
}

// Unprotect refuses.
func (unsupportedSecretBox) Unprotect([]byte) ([]byte, error) {
	return nil, errors.New("platform: DPAPI is only available on Windows")
}
