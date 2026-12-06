//go:build windows

package platform

// The real WinINet backend. Nothing in this file runs under `go test`, and it is
// never constructed when the core was started with --no-system-proxy: the default
// backend for a test build is the no-op one, and the app chooses explicitly.
//
// WinINet's settings are two registry values plus a notification. The registry
// value is what persists; the notification is what makes already-running programs
// notice. Both are needed: writing the value alone leaves every open browser on
// the old setting until it restarts.

import (
	"errors"
	"fmt"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// wininetSettingsKey is where WinINet keeps the machine user's proxy setting.
const wininetSettingsKey = `Software\Microsoft\Windows\CurrentVersion\Internet Settings`

// winINetDLL is loaded lazily by the notify calls.
var (
	wininetDLL                    = windows.NewLazySystemDLL("wininet.dll")
	procInternetSetOptionW        = wininetDLL.NewProc("InternetSetOptionW")
)

// The two option codes that make a change take effect for running programs.
const (
	internetOptionSettingsChanged = 39
	internetOptionRefresh         = 37
)

// WinINetBackend is the machine's real system proxy.
type WinINetBackend struct{}

// Describe names the mechanism.
func (WinINetBackend) Describe() string { return "wininet" }

// Read returns the current WinINet setting.
func (WinINetBackend) Read() (SysProxyState, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, wininetSettingsKey, registry.QUERY_VALUE)
	if err != nil {
		return SysProxyState{}, fmt.Errorf("platform: open WinINet settings: %w", err)
	}
	defer key.Close()

	// ProxyEnable is a DWORD; its absence means no proxy.
	var state SysProxyState
	if value, _, err := key.GetIntegerValue("ProxyEnable"); err == nil {
		state.Enabled = value != 0
	}
	if value, _, err := key.GetStringValue("ProxyServer"); err == nil {
		state.Server = value
	}
	if value, _, err := key.GetStringValue("ProxyOverride"); err == nil {
		state.Bypass = value
	}
	return state, nil
}

// Write applies a setting and tells running programs about it.
func (WinINetBackend) Write(state SysProxyState) error {
	key, err := registry.OpenKey(registry.CURRENT_USER, wininetSettingsKey, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("platform: open WinINet settings for writing: %w", err)
	}
	defer key.Close()

	if state.Enabled {
		// Write ProxyServer and ProxyOverride before ProxyEnable=1 so WinINet never
		// observes ProxyEnable=1 paired with a stale or empty ProxyServer.
		if err := key.SetStringValue("ProxyServer", state.Server); err != nil {
			return fmt.Errorf("platform: set ProxyServer: %w", err)
		}
		if err := key.SetStringValue("ProxyOverride", state.Bypass); err != nil {
			return fmt.Errorf("platform: set ProxyOverride: %w", err)
		}
		if err := key.SetDWordValue("ProxyEnable", 1); err != nil {
			return fmt.Errorf("platform: set ProxyEnable: %w", err)
		}
	} else {
		if err := key.SetDWordValue("ProxyEnable", 0); err != nil {
			return fmt.Errorf("platform: set ProxyEnable: %w", err)
		}
	}
	// A change to this key is otherwise only noticed by programs that re-read it
	// when a connection fails.
	if err := notifySettingsChanged(); err != nil {
		return err
	}
	return nil
}

// notifySettingsChanged tells WinINet that the settings changed and that it
// should refresh its cached copy.
func notifySettingsChanged() error {
	for _, option := range []uintptr{internetOptionSettingsChanged, internetOptionRefresh} {
		ret, _, callErr := procInternetSetOptionW.Call(0, option, 0, 0)
		if ret == 0 {
			// The call reports failure through its return value; the error is
			// usually ERROR_SUCCESS, which is why it is only used for detail.
			if callErr != nil && !errors.Is(callErr, syscall.Errno(0)) {
				return fmt.Errorf("platform: notify WinINet (option %d): %w", option, callErr)
			}
			return fmt.Errorf("platform: notify WinINet (option %d) failed", option)
		}
	}
	return nil
}

// defaultBackend returns the real backend on Windows.
func defaultBackend() SysProxyBackend { return WinINetBackend{} }

// Ensure the interface is satisfied at compile time.
var _ SysProxyBackend = WinINetBackend{}

// Keep unsafe imported for the syscall signature, which takes uintptr arguments.
var _ = unsafe.Pointer(nil)
