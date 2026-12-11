//go:build windows

package sysproxy

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const createNoWindow = 0x08000000

var (
	firewallAPIDLL                       = windows.NewLazySystemDLL("FirewallAPI.dll")
	procNetworkIsolationEnumContainers   = firewallAPIDLL.NewProc("NetworkIsolationEnumAppContainers")
	procNetworkIsolationFreeContainers   = firewallAPIDLL.NewProc("NetworkIsolationFreeAppContainers")
	procNetworkIsolationGetContainerConf = firewallAPIDLL.NewProc("NetworkIsolationGetAppContainerConfig")
)

// fwAppContainer matches Windows SDK INET_FIREWALL_APP_CONTAINER layout.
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

type windowsUWPBackend struct{}

func defaultUWPBackend() UWPBackend { return windowsUWPBackend{} }

func (windowsUWPBackend) Supported() bool { return true }

func (windowsUWPBackend) Containers() ([]string, error) {
	var count uint32
	var list *fwAppContainer

	res, _, callErr := procNetworkIsolationEnumContainers.Call(
		0, // NETISO_FLAG (0 = enumerate all AppContainers)
		uintptr(unsafe.Pointer(&count)),
		uintptr(unsafe.Pointer(&list)),
	)
	if res != 0 {
		return nil, fmt.Errorf("sysproxy: NetworkIsolationEnumAppContainers: %w", callErr)
	}
	if list == nil || count == 0 {
		return nil, nil
	}
	defer procNetworkIsolationFreeContainers.Call(uintptr(unsafe.Pointer(list)))

	items := unsafe.Slice(list, count)
	out := make([]string, 0, count)
	for _, item := range items {
		if item.appContainerSID == nil {
			continue
		}
		sid := item.appContainerSID.String()
		if ValidateAppContainerSID(sid) {
			out = append(out, sid)
		}
	}
	return out, nil
}

func (windowsUWPBackend) Exempted() ([]string, error) {
	var count uint32
	var list *windows.SIDAndAttributes

	res, _, callErr := procNetworkIsolationGetContainerConf.Call(
		uintptr(unsafe.Pointer(&count)),
		uintptr(unsafe.Pointer(&list)),
	)
	if res != 0 {
		return nil, fmt.Errorf("sysproxy: NetworkIsolationGetAppContainerConfig: %w", callErr)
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

func (windowsUWPBackend) Exempt(sids []string) error {
	invocations, err := buildCheckNetIsolationArgs(sids)
	if err != nil {
		return err
	}
	if len(invocations) == 0 {
		return nil
	}

	sysDir, err := windows.GetSystemDirectory()
	if err != nil || sysDir == "" {
		sysDir = `C:\Windows\System32`
	}
	tool := filepath.Join(sysDir, "CheckNetIsolation.exe")

	for _, args := range invocations {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		cmd := exec.CommandContext(ctx, tool, args...)
		cmd.SysProcAttr = &windows.SysProcAttr{
			CreationFlags: createNoWindow,
		}
		out, err := cmd.CombinedOutput()
		cancel()
		if err != nil {
			msg := strings.TrimSpace(string(out))
			if msg == "" {
				msg = err.Error()
			}
			return fmt.Errorf("sysproxy: CheckNetIsolation %s failed: %s", args[2], msg)
		}
	}
	return nil
}
