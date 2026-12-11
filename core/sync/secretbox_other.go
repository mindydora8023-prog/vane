//go:build !windows

package sync

type unavailableSecretBox struct{}

func newPlatformSecretBox() SecretBox {
	return unavailableSecretBox{}
}

func (unavailableSecretBox) Seal([]byte) ([]byte, error) {
	return nil, ErrSecretBoxUnavailable
}

func (unavailableSecretBox) Open([]byte) ([]byte, error) {
	return nil, ErrSecretBoxUnavailable
}
