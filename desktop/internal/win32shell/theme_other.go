//go:build !windows

package win32shell

import "errors"

func EnsurePerMonitorV2DPI()                       {}
func ReadSystemLightTheme() bool                   { return true }
func ApplyWin32MenuTheme(_ bool)                   {}
func ApplyWindowMicaAndTheme(_ uintptr, _ bool)    {}
func FindProcessMainWindow(_ string) uintptr       { return 0 }
func ToggleMainWindow(_ uintptr) bool              { return false }
func ShowMainWindow(_ uintptr)                     {}
func HideMainWindow(_ uintptr)                     {}
func IsValidWindow(_ uintptr) bool                          { return false }
func IsWindowVisibleAndRestored(_ uintptr) bool             { return false }
func QueryServiceState(_ string) (installed, running bool)  { return false, false }
func CurrentUserSID() string                                { return "" }
func SetClipboardText(_ string) error                       { return errors.New("clipboard unsupported") }
func defaultPlatformRunBackend() RunRegistryBackend { return newFileRunBackend("/tmp/vane-run.json") }
