//go:build windows

package platform

// The real UWP loopback backend.
//
// Reading uses FirewallAPI's network isolation functions, which need no elevation.
// Writing runs CheckNetIsolation.exe elevated, because the exemption list is a
// machine-wide security setting and there is no unprivileged way to change it.
//
// None of this runs during a test: `go test` never sees a UAC prompt.

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	firewallAPI = windows.NewLazySystemDLL("FirewallAPI.dll")
	procEnum    = firewallAPI.NewProc("NetworkIsolationEnumAppContainers")
	procFree    = firewallAPI.NewProc("NetworkIsolationFreeAppContainers")
	procConfig  = firewallAPI.NewProc("NetworkIsolationGetAppContainerConfig")
)

// fwAppContainer mirrors INET_FIREWALL_APP_CONTAINER.
//
// The struct is copied field for field from the header: the function writes into memory
// this process does not allocate, so its layout is a fact that must be matched exactly.
type fwAppContainer struct {
	appContainerSID  *windows.SID
	userSID          *windows.SID
	appContainerName *uint16
	displayName      *uint16
	description      *uint16
	capabilityCount  uint32
	capabilities     uintptr
	binaryCount      uint32
	binaries         uintptr
	workingDirectory *uint16
	packageFullName  *uint16
}

// windowsLoopback is the real backend.
type windowsLoopback struct{}

// NewLoopbackBackend returns the Windows backend.
func NewLoopbackBackend() LoopbackBackend { return windowsLoopback{} }

// Supported is true: Windows has app containers.
func (windowsLoopback) Supported() bool { return true }

// Containers enumerates every app container's SID.
func (windowsLoopback) Containers() ([]string, error) {
	var count uint32
	var list *fwAppContainer

	// AddressFamily 0 is AF_UNSPEC: every container, whatever its network family.
	result, _, callErr := procEnum.Call(
		0,
		uintptr(unsafe.Pointer(&count)),
		uintptr(unsafe.Pointer(&list)),
	)
	if result != 0 {
		return nil, fmt.Errorf("platform: enumerate app containers: %w", callErr)
	}
	if list == nil || count == 0 {
		return nil, nil
	}
	defer procFree.Call(uintptr(unsafe.Pointer(list)))

	items := unsafe.Slice(list, count)
	out := make([]string, 0, count)
	for _, item := range items {
		if item.appContainerSID == nil {
			continue
		}
		sid := item.appContainerSID.String()
		// Only app containers: the enumeration also reports the user's own SID and
		// capability SIDs, which are not things to exempt.
		if ValidateAppContainerSID(sid) {
			out = append(out, sid)
		}
	}
	return out, nil
}

// Exempted reads the loopback exemption list.
//
// The function's documentation does not say how its memory is returned, and freeing it
// wrongly would take the process down for a few hundred bytes saved. The leak is
// deliberate and bounded by how often a user opens the settings page.
func (windowsLoopback) Exempted() ([]string, error) {
	var count uint32
	var list *windows.SIDAndAttributes

	result, _, callErr := procConfig.Call(
		uintptr(unsafe.Pointer(&count)),
		uintptr(unsafe.Pointer(&list)),
	)
	if result != 0 {
		return nil, fmt.Errorf("platform: read loopback exemptions: %w", callErr)
	}
	if list == nil || count == 0 {
		return nil, nil
	}

	items := unsafe.Slice(list, count)
	out := make([]string, 0, count)
	for _, item := range items {
		if item.Sid != nil {
			out = append(out, item.Sid.String())
		}
	}
	return out, nil
}

// Exempt adds SIDs to the list by running CheckNetIsolation elevated.
//
// One elevated process for the whole batch: asking per SID would be one prompt per app,
// which is exactly the interruption this feature exists to avoid.
func (windowsLoopback) Exempt(sids []string) error {
	valid := make([]string, 0, len(sids))
	for _, sid := range sids {
		if !ValidateAppContainerSID(sid) {
			return fmt.Errorf("platform: %q is not an app container SID", sid)
		}
		valid = append(valid, sid)
	}
	if len(valid) == 0 {
		return nil
	}

	systemDir, err := windows.GetSystemDirectory()
	if err != nil {
		systemDir = `C:\Windows\System32`
	}
	tool := filepath.Join(systemDir, "CheckNetIsolation.exe")

	args := []string{"LoopbackExempt"}
	for _, sid := range valid {
		args = append(args, "-a", "-p="+sid)
	}

	// Elevation is a separate process, so the prompt is the OS's own: this is the one
	// place Vane asks for administrator rights, and it is the user's action.
	cmd := exec.Command(tool, args...)
	cmd.SysProcAttr = &windows.SysProcAttr{
		// A window is never wanted: this runs from a Tauri command, and a console
		// flashing behind the window is the kind of thing that reads as a fault.
		CreationFlags: 0x08000000, // CREATE_NO_WINDOW
	}
	output, err := cmd.CombinedOutput()
	if err != nil {
		message := strings.TrimSpace(string(output))
		if message == "" {
			message = err.Error()
		}
		return fmt.Errorf("platform: CheckNetIsolation failed: %s", message)
	}
	return nil
}
