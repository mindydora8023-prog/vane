// Package sync provides device-local credential sealing (SecretBox) and
// end-to-end encrypted WebDAV synchronization exclusively for vane.yaml
// (preserving 100% of user comments and protecting local edits with .bak backups).
package sync

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
)

// ErrSecretBoxUnavailable indicates no platform SecretBox is built in (e.g.
// Android without an injected Keystore callback).
var ErrSecretBoxUnavailable = errors.New("sync: platform SecretBox unavailable; inject NewCallbackSecretBox")

// SecretBox seals and opens device-local credentials (WebDAV password and
// E2EE sync passphrase) at rest.
type SecretBox interface {
	Seal(plain []byte) ([]byte, error)
	Open(sealed []byte) ([]byte, error)
}

// NewPlatformSecretBox returns the native OS SecretBox (Windows DPAPI with
// CRYPTPROTECT_UI_FORBIDDEN, or an unavailable stub on platforms that inject
// Keystore callbacks via NewCallbackSecretBox).
func NewPlatformSecretBox() SecretBox {
	return newPlatformSecretBox()
}

type callbackSecretBox struct {
	seal func([]byte) ([]byte, error)
	open func([]byte) ([]byte, error)
}

// NewCallbackSecretBox wraps external seal/open callbacks (used by Android
// Keystore via gomobile bind).
func NewCallbackSecretBox(seal, open func([]byte) ([]byte, error)) SecretBox {
	return &callbackSecretBox{seal: seal, open: open}
}

func (b *callbackSecretBox) Seal(plain []byte) ([]byte, error) {
	if len(plain) == 0 {
		return nil, errors.New("sync: cannot seal empty secret")
	}
	if b == nil || b.seal == nil {
		return nil, ErrSecretBoxUnavailable
	}
	out, err := b.seal(plain)
	if err != nil {
		return nil, err
	}
	return append([]byte(nil), out...), nil
}

func (b *callbackSecretBox) Open(sealed []byte) ([]byte, error) {
	if len(sealed) == 0 {
		return nil, errors.New("sync: cannot open empty secret")
	}
	if b == nil || b.open == nil {
		return nil, ErrSecretBoxUnavailable
	}
	out, err := b.open(sealed)
	if err != nil {
		return nil, err
	}
	return append([]byte(nil), out...), nil
}

type memorySecretBox struct {
	aead cipher.AEAD
}

// NewMemorySecretBox constructs an ephemeral in-memory AES-256-GCM SecretBox
// for unit tests so sealed blobs on disk never contain plaintext secrets.
func NewMemorySecretBox() SecretBox {
	var key [32]byte
	if _, err := rand.Read(key[:]); err != nil {
		panic(fmt.Sprintf("sync: rand.Read failed: %v", err))
	}
	block, err := aes.NewCipher(key[:])
	if err != nil {
		panic(fmt.Sprintf("sync: aes.NewCipher failed: %v", err))
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		panic(fmt.Sprintf("sync: cipher.NewGCM failed: %v", err))
	}
	return &memorySecretBox{aead: aead}
}

func (m *memorySecretBox) Seal(plain []byte) ([]byte, error) {
	if len(plain) == 0 {
		return nil, errors.New("sync: cannot seal empty secret")
	}
	nonce := make([]byte, m.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("sync: generate memory nonce: %w", err)
	}
	return m.aead.Seal(nonce, nonce, plain, []byte("vane-mem-secretbox")), nil
}

func (m *memorySecretBox) Open(sealed []byte) ([]byte, error) {
	if len(sealed) == 0 {
		return nil, errors.New("sync: cannot open empty secret")
	}
	ns := m.aead.NonceSize()
	if len(sealed) <= ns {
		return nil, errors.New("sync: truncated memory sealed secret")
	}
	plain, err := m.aead.Open(nil, sealed[:ns], sealed[ns:], []byte("vane-mem-secretbox"))
	if err != nil {
		return nil, fmt.Errorf("sync: unseal memory secret: %w", err)
	}
	return plain, nil
}
