package main

// The Android Keystore, seen from Go as a platform.SecretBox.
//
// Why it is a callback and not a file: the sync credentials (a WebDAV password and the
// snapshot passphrase) must be unusable on another device, and on Android the only key
// that guarantees that is the one in the hardware-backed Keystore. That key cannot be
// exported, so the crypto has to happen on the Kotlin side, inside the :vpn process -
// which is exactly where this Go code runs.
//
// The UI process never sees any of it. It asks the core over the local HTTP API whether a
// secret is stored, and the answer crosses as two booleans. There is no SharedPreferences
// file and no encrypted blob that both processes can read: the only key lives in :vpn.

import (
	"errors"

	"github.com/vane-proxy/vane/core/platform"
)

// SecretTransformFunc seals or unseals one blob with the platform key.
//
// A nil function is a real state - a workstation test has no Keystore - and turns the box
// into a refusing one, so a test that accidentally calls it fails loudly instead of
// storing a credential in the clear.
type SecretTransformFunc func([]byte) ([]byte, error)

// keystoreSecretBox implements platform.SecretBox over the Kotlin Keystore callbacks.
type keystoreSecretBox struct {
	protect   SecretTransformFunc
	unprotect SecretTransformFunc
}

// errNoKeystore is what a bridge without callbacks answers. It names the reason rather
// than returning a generic failure: the sentence reaches the settings page, and "this
// build has no Keystore" is actionable where "error" is not.
var errNoKeystore = errors.New("android-bridge: this build has no Keystore callbacks wired")

// Protect seals a secret for storage.
func (b keystoreSecretBox) Protect(plain []byte) ([]byte, error) {
	if b.protect == nil {
		return nil, errNoKeystore
	}
	if len(plain) == 0 {
		return nil, errors.New("android-bridge: refusing to seal an empty secret")
	}
	cipher, err := b.protect(plain)
	if err != nil {
		return nil, err
	}
	if len(cipher) == 0 {
		return nil, errors.New("android-bridge: the Keystore returned no ciphertext")
	}
	return cipher, nil
}

// Unprotect reverses Protect.
func (b keystoreSecretBox) Unprotect(cipher []byte) ([]byte, error) {
	if b.unprotect == nil {
		return nil, errNoKeystore
	}
	if len(cipher) == 0 {
		return nil, errors.New("android-bridge: refusing to open an empty blob")
	}
	return b.unprotect(cipher)
}

// Describe names the mechanism, for the settings page and for logs.
func (keystoreSecretBox) Describe() string { return "android-keystore" }

// keystoreBox is the same thing as a platform.SecretBox, for callers that want the
// interface rather than the concrete type.
var _ platform.SecretBox = keystoreSecretBox{}
