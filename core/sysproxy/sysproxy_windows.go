//go:build windows

package sysproxy

import (
	"errors"
	"fmt"
	"os"
	"syscall"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const wininetSettingsSubKey = `Software\Microsoft\Windows\CurrentVersion\Internet Settings`

const (
	internetOptionRefresh         uintptr = 37
	internetOptionSettingsChanged uintptr = 39
)

var (
	wininetDLL             = windows.NewLazySystemDLL("wininet.dll")
	procInternetSetOptionW = wininetDLL.NewProc("InternetSetOptionW")
)

func platformSupported() bool { return true }

func defaultRegistryBackend() RegistryBackend { return windowsRegistryBackend{} }

type windowsRegistryBackend struct{}

// NewWindowsRegistryBackend returns the live Windows HKCU/HKU + WinINet backend.
// Callers in --dev or tests must pass NoSystemProxy: true or a mock RegistryBackend.
func NewWindowsRegistryBackend() RegistryBackend {
	return windowsRegistryBackend{}
}

func (windowsRegistryBackend) Supported() bool { return true }

func (windowsRegistryBackend) ReadCurrentUser() (ProxySetting, error) {
	return readProxyKey(registry.CURRENT_USER, wininetSettingsSubKey)
}

func (windowsRegistryBackend) WriteCurrentUser(setting ProxySetting) error {
	return writeProxyKey(registry.CURRENT_USER, wininetSettingsSubKey, setting)
}

func (windowsRegistryBackend) ReadUserSID(userSID string) (ProxySetting, error) {
	return readProxyKey(registry.USERS, userSID+`\`+wininetSettingsSubKey)
}

func (windowsRegistryBackend) WriteUserSID(userSID string, setting ProxySetting) error {
	return writeProxyKey(registry.USERS, userSID+`\`+wininetSettingsSubKey, setting)
}

func (windowsRegistryBackend) NotifyChanged() error {
	for _, opt := range []uintptr{internetOptionSettingsChanged, internetOptionRefresh} {
		ret, _, callErr := procInternetSetOptionW.Call(0, opt, 0, 0)
		if ret == 0 {
			if callErr != nil && !errors.Is(callErr, syscall.Errno(0)) {
				return fmt.Errorf("sysproxy: InternetSetOptionW(%d): %w", opt, callErr)
			}
			return fmt.Errorf("sysproxy: InternetSetOptionW(%d) returned FALSE", opt)
		}
	}
	return nil
}

func readProxyKey(root registry.Key, subKey string) (ProxySetting, error) {
	key, err := registry.OpenKey(root, subKey, registry.QUERY_VALUE)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return ProxySetting{}, fmt.Errorf("sysproxy: open %s: %w", subKey, os.ErrNotExist)
		}
		return ProxySetting{}, fmt.Errorf("sysproxy: open %s: %w", subKey, err)
	}
	defer key.Close()

	var s ProxySetting
	if v, _, err := key.GetIntegerValue("ProxyEnable"); err == nil {
		s.Enabled = v != 0
	}
	if v, _, err := key.GetStringValue("ProxyServer"); err == nil {
		s.Server = v
	}
	if v, _, err := key.GetStringValue("ProxyOverride"); err == nil {
		s.Override = v
	}
	return s, nil
}

func writeProxyKey(root registry.Key, subKey string, s ProxySetting) error {
	key, err := registry.OpenKey(root, subKey, registry.SET_VALUE)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return fmt.Errorf("sysproxy: open %s for write: %w", subKey, os.ErrNotExist)
		}
		return fmt.Errorf("sysproxy: open %s for write: %w", subKey, err)
	}
	defer key.Close()

	if s.Enabled {
		// Populate ProxyServer and ProxyOverride before flipping ProxyEnable=1
		// so concurrent readers never observe an enabled proxy with an empty server.
		if err := key.SetStringValue("ProxyServer", s.Server); err != nil {
			return fmt.Errorf("sysproxy: set ProxyServer: %w", err)
		}
		if err := key.SetStringValue("ProxyOverride", s.Override); err != nil {
			return fmt.Errorf("sysproxy: set ProxyOverride: %w", err)
		}
		if err := key.SetDWordValue("ProxyEnable", 1); err != nil {
			return fmt.Errorf("sysproxy: set ProxyEnable=1: %w", err)
		}
		return nil
	}

	if err := key.SetDWordValue("ProxyEnable", 0); err != nil {
		return fmt.Errorf("sysproxy: set ProxyEnable=0: %w", err)
	}
	return nil
}
