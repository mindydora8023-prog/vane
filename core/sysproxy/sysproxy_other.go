//go:build !windows

package sysproxy

import "errors"

var errUnsupportedPlatform = errors.New("sysproxy: WinINet system proxy is only supported on Windows")

func platformSupported() bool { return false }

func defaultRegistryBackend() RegistryBackend { return unsupportedRegistryBackend{} }

type unsupportedRegistryBackend struct{}

func (unsupportedRegistryBackend) Supported() bool { return false }

func (unsupportedRegistryBackend) ReadCurrentUser() (ProxySetting, error) {
	return ProxySetting{}, errUnsupportedPlatform
}

func (unsupportedRegistryBackend) WriteCurrentUser(ProxySetting) error {
	return errUnsupportedPlatform
}

func (unsupportedRegistryBackend) ReadUserSID(string) (ProxySetting, error) {
	return ProxySetting{}, errUnsupportedPlatform
}

func (unsupportedRegistryBackend) WriteUserSID(string, ProxySetting) error {
	return errUnsupportedPlatform
}

func (unsupportedRegistryBackend) NotifyChanged() error {
	return nil
}
