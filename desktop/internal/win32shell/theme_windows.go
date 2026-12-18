//go:build windows

package win32shell

import (
	"errors"
	"os"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	dwmwaUseImmersiveDarkMode   = 20
	dwmwaWindowCornerPreference = 33
	dwmwcpRound                 = 2 // Native Windows 11 rounded corners + shadow on frameless window
	dwmwaSystemBackdropType     = 38
	dwmsbtMainWindow            = 2 // Native Windows 11 Mica

	personalizeKeyPath = `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`

	swHide        = 0
	swShowNormal  = 1
	swShow        = 5
	swRestore     = 9
	cfUnicodeText = 13
	gmemMoveable  = 0x0002
)

var (
	moduser32                  = windows.NewLazySystemDLL("user32.dll")
	moddwmapi                  = windows.NewLazySystemDLL("dwmapi.dll")
	moduxtheme                 = windows.NewLazySystemDLL("uxtheme.dll")
	modshell32                 = windows.NewLazySystemDLL("shell32.dll")
	modgdi32                   = windows.NewLazySystemDLL("gdi32.dll")
	modkernel32                = windows.NewLazySystemDLL("kernel32.dll")
	procDwmSetWindowAttribute  = moddwmapi.NewProc("DwmSetWindowAttribute")
	procEnumWindows            = moduser32.NewProc("EnumWindows")
	procGetWindowThreadProcID  = moduser32.NewProc("GetWindowThreadProcessId")
	procGetClassNameW          = moduser32.NewProc("GetClassNameW")
	procGetWindowTextW         = moduser32.NewProc("GetWindowTextW")
	procIsWindow               = moduser32.NewProc("IsWindow")
	procIsWindowVisible        = moduser32.NewProc("IsWindowVisible")
	procIsIconic               = moduser32.NewProc("IsIconic")
	procShowWindow             = moduser32.NewProc("ShowWindow")
	procSetForegroundWindow    = moduser32.NewProc("SetForegroundWindow")
	procBringWindowToTop       = moduser32.NewProc("BringWindowToTop")
	procOpenClipboard          = moduser32.NewProc("OpenClipboard")
	procCloseClipboard         = moduser32.NewProc("CloseClipboard")
	procEmptyClipboard         = moduser32.NewProc("EmptyClipboard")
	procSetClipboardData       = moduser32.NewProc("SetClipboardData")
	procGlobalAlloc            = modkernel32.NewProc("GlobalAlloc")
	procGlobalFree             = modkernel32.NewProc("GlobalFree")
	procGlobalLock             = modkernel32.NewProc("GlobalLock")
	procGlobalUnlock           = modkernel32.NewProc("GlobalUnlock")
	procSetProcessDpiAwareness = moduser32.NewProc("SetProcessDpiAwarenessContext")
)

// EnsurePerMonitorV2DPI requests DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 (-4)
// as an early runtime safeguard alongside the embedded Win32 application manifest.
func EnsurePerMonitorV2DPI() {
	if procSetProcessDpiAwareness.Find() == nil {
		const dpiAwarenessPerMonitorAwareV2 = ^uintptr(3) // (DPI_AWARENESS_CONTEXT)-4
		_, _, _ = procSetProcessDpiAwareness.Call(dpiAwarenessPerMonitorAwareV2)
	}
}

// ReadSystemLightTheme reads HKCU\...\Personalize\AppsUseLightTheme (defaults to true).
func ReadSystemLightTheme() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, personalizeKeyPath, registry.QUERY_VALUE)
	if err != nil {
		return true
	}
	defer k.Close()

	val, _, err := k.GetIntegerValue("AppsUseLightTheme")
	if err != nil {
		return true
	}
	return val != 0
}

// ApplyWin32MenuTheme synchronizes uxtheme dark/light popup menu rendering for
// native Win32 TrackPopupMenu menus on Windows 11.
func ApplyWin32MenuTheme(dark bool) {
	if err := moduxtheme.Load(); err != nil {
		return
	}
	// Ordinal 135: SetPreferredAppMode (1 = AllowDark, 2 = ForceDark, 3 = ForceLight)
	if setMode, err := windows.GetProcAddress(windows.Handle(moduxtheme.Handle()), "#135"); err == nil && setMode != 0 {
		mode := uintptr(3) // ForceLight
		if dark {
			mode = 2 // ForceDark
		}
		_, _, _ = syscall.SyscallN(setMode, mode)
	}
	// Ordinal 136: FlushMenuThemes()
	if flush, err := windows.GetProcAddress(windows.Handle(moduxtheme.Handle()), "#136"); err == nil && flush != 0 {
		_, _, _ = syscall.SyscallN(flush)
	}
}

// ApplyWindowMicaAndTheme enables Windows 11 native Mica (DWMSBT_MAINWINDOW = 2)
// and synchronizes DWMWA_USE_IMMERSIVE_DARK_MODE on hwnd.
func ApplyWindowMicaAndTheme(hwnd uintptr, dark bool) {
	ApplyWin32MenuTheme(dark)
	if hwnd == 0 || procDwmSetWindowAttribute.Find() != nil {
		return
	}
	var darkVal int32
	if dark {
		darkVal = 1
	}
	_, _, _ = procDwmSetWindowAttribute.Call(
		hwnd,
		dwmwaUseImmersiveDarkMode,
		uintptr(unsafe.Pointer(&darkVal)),
		unsafe.Sizeof(darkVal),
	)
	corner := int32(dwmwcpRound)
	_, _, _ = procDwmSetWindowAttribute.Call(
		hwnd,
		dwmwaWindowCornerPreference,
		uintptr(unsafe.Pointer(&corner)),
		unsafe.Sizeof(corner),
	)
	backdrop := int32(dwmsbtMainWindow)
	_, _, _ = procDwmSetWindowAttribute.Call(
		hwnd,
		dwmwaSystemBackdropType,
		uintptr(unsafe.Pointer(&backdrop)),
		unsafe.Sizeof(backdrop),
	)
}

// FindProcessMainWindow locates the current process's Wails WebView2 main window HWND,
// ignoring our hidden tray message window.
func FindProcessMainWindow(expectedTitle string) uintptr {
	selfPID := windows.GetCurrentProcessId()
	var found uintptr

	cb := syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
		var pid uint32
		_, _, _ = procGetWindowThreadProcID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if pid != selfPID {
			return 1
		}
		var clsBuf [128]uint16
		n, _, _ := procGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&clsBuf[0])), uintptr(len(clsBuf)))
		cls := windows.UTF16ToString(clsBuf[:n])
		if cls == trayWindowClassName {
			return 1
		}
		if strings.Contains(strings.ToLower(cls), "wails") {
			found = hwnd
			return 0
		}
		var titleBuf [128]uint16
		tn, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&titleBuf[0])), uintptr(len(titleBuf)))
		title := windows.UTF16ToString(titleBuf[:tn])
		if expectedTitle != "" && title == expectedTitle {
			found = hwnd
			return 0
		}
		return 1
	})

	_, _, _ = procEnumWindows.Call(cb, 0)
	return found
}

// ToggleMainWindow Visibility: shows/restores & foregrounds hwnd if hidden or minimized;
// hides hwnd to tray if currently visible. Returns true if window is now shown.
func ToggleMainWindow(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	vis, _, _ := procIsWindowVisible.Call(hwnd)
	iconic, _, _ := procIsIconic.Call(hwnd)
	if vis == 0 || iconic != 0 {
		ShowMainWindow(hwnd)
		return true
	}
	HideMainWindow(hwnd)
	return false
}

// ShowMainWindow restores and brings hwnd to the foreground.
func ShowMainWindow(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	iconic, _, _ := procIsIconic.Call(hwnd)
	if iconic != 0 {
		_, _, _ = procShowWindow.Call(hwnd, swRestore)
	} else {
		_, _, _ = procShowWindow.Call(hwnd, swShow)
	}
	_, _, _ = procBringWindowToTop.Call(hwnd)
	_, _, _ = procSetForegroundWindow.Call(hwnd)
}

// HideMainWindow hides hwnd into the system tray without terminating the process.
func HideMainWindow(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	_, _, _ = procShowWindow.Call(hwnd, swHide)
}

// IsValidWindow reports whether hwnd still refers to a live Win32 window.
func IsValidWindow(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	r, _, _ := procIsWindow.Call(hwnd)
	return r != 0
}

// IsWindowVisibleAndRestored reports whether hwnd is currently visible and not minimized.
func IsWindowVisibleAndRestored(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	vis, _, _ := procIsWindowVisible.Call(hwnd)
	iconic, _, _ := procIsIconic.Call(hwnd)
	return vis != 0 && iconic == 0
}

// QueryServiceState performs a strictly read-only, non-elevated Windows SCM
// check (SC_MANAGER_CONNECT + SERVICE_QUERY_STATUS) reporting whether
// serviceName is registered and currently in SERVICE_RUNNING state.
func QueryServiceState(serviceName string) (installed bool, running bool) {
	name := strings.TrimSpace(serviceName)
	if name == "" {
		return false, false
	}
	scm, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return false, false
	}
	defer windows.CloseServiceHandle(scm)

	namePtr, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return false, false
	}
	svcHandle, err := windows.OpenService(scm, namePtr, windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return false, false
	}
	defer windows.CloseServiceHandle(svcHandle)

	var st windows.SERVICE_STATUS
	if err := windows.QueryServiceStatus(svcHandle, &st); err != nil {
		return true, false
	}
	return true, st.CurrentState == windows.SERVICE_RUNNING
}

// CurrentUserSID returns the current Windows process token's user SID string
// (e.g. "S-1-5-21-...-1001"), or "" if unavailable.
func CurrentUserSID() string {
	tok, err := windows.OpenCurrentProcessToken()
	if err != nil {
		return ""
	}
	defer tok.Close()
	u, err := tok.GetTokenUser()
	if err != nil || u.User.Sid == nil {
		return ""
	}
	return u.User.Sid.String()
}

// SetClipboardText writes UTF-16 text directly into the Windows system clipboard.
func SetClipboardText(text string) error {
	utf16, err := syscall.UTF16FromString(text)
	if err != nil {
		return err
	}
	r, _, callErr := procOpenClipboard.Call(0)
	if r == 0 {
		return callErr
	}
	defer procCloseClipboard.Call()

	_, _, _ = procEmptyClipboard.Call()

	byteLen := uintptr(len(utf16) * 2)
	hMem, _, allocErr := procGlobalAlloc.Call(gmemMoveable, byteLen)
	if hMem == 0 {
		return allocErr
	}
	ptr, _, lockErr := procGlobalLock.Call(hMem)
	if ptr == 0 {
		_, _, _ = procGlobalFree.Call(hMem)
		return lockErr
	}
	dst := unsafe.Slice((*uint16)(unsafe.Pointer(ptr)), len(utf16))
	copy(dst, utf16)
	_, _, _ = procGlobalUnlock.Call(hMem)

	sr, _, setErr := procSetClipboardData.Call(cfUnicodeText, hMem)
	if sr == 0 {
		_, _, _ = procGlobalFree.Call(hMem)
		return setErr
	}
	return nil
}

type winRunRegistryBackend struct{}

func defaultPlatformRunBackend() RunRegistryBackend {
	return &winRunRegistryBackend{}
}

func (b *winRunRegistryBackend) Get(name string) (string, bool, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, runRegistryKeyPath, registry.QUERY_VALUE)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) || errors.Is(err, os.ErrNotExist) {
			return "", false, nil
		}
		return "", false, err
	}
	defer k.Close()

	val, _, err := k.GetStringValue(name)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) || errors.Is(err, os.ErrNotExist) {
			return "", false, nil
		}
		return "", false, err
	}
	return val, true, nil
}

func (b *winRunRegistryBackend) Set(name, command string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runRegistryKeyPath, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue(name, command)
}

func (b *winRunRegistryBackend) Delete(name string) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, runRegistryKeyPath, registry.SET_VALUE)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) || errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	defer k.Close()
	err = k.DeleteValue(name)
	if errors.Is(err, registry.ErrNotExist) || errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
