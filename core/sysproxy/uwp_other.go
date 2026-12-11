//go:build !windows

package sysproxy

import "errors"

type unsupportedUWPBackend struct{}

func defaultUWPBackend() UWPBackend { return unsupportedUWPBackend{} }

func (unsupportedUWPBackend) Supported() bool { return false }

func (unsupportedUWPBackend) Containers() ([]string, error) {
	return nil, errors.New("sysproxy: UWP loopback exemption is only supported on Windows")
}

func (unsupportedUWPBackend) Exempted() ([]string, error) {
	return nil, errors.New("sysproxy: UWP loopback exemption is only supported on Windows")
}

func (unsupportedUWPBackend) Exempt([]string) error {
	return errors.New("sysproxy: UWP loopback exemption is only supported on Windows")
}
