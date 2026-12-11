//go:build windows

package sysproxy

import (
	"golang.org/x/sys/windows/registry"
)

const (
	tcpipParamsSubKey     = `SYSTEM\CurrentControlSet\Services\Tcpip\Parameters`
	tcpipInterfacesSubKey = `SYSTEM\CurrentControlSet\Services\Tcpip\Parameters\Interfaces`
)

// readPlatformMagicDNSSuffix inspects read-only Windows TCP/IP DNS parameters
// to discover an active Tailnet "*.ts.net" suffix. Any read failure returns "".
func readPlatformMagicDNSSuffix() string {
	var candidates []string

	if key, err := registry.OpenKey(registry.LOCAL_MACHINE, tcpipParamsSubKey, registry.QUERY_VALUE); err == nil {
		for _, name := range []string{"SearchList", "Domain", "NV Domain", "DhcpDomain"} {
			if val, _, err := key.GetStringValue(name); err == nil && val != "" {
				candidates = append(candidates, val)
			}
		}
		key.Close()
	}
	if suffix := ExtractMagicDNSSuffix(candidates...); suffix != "" {
		return suffix
	}

	ifacesKey, err := registry.OpenKey(
		registry.LOCAL_MACHINE,
		tcpipInterfacesSubKey,
		registry.ENUMERATE_SUB_KEYS|registry.QUERY_VALUE,
	)
	if err != nil {
		return ""
	}
	defer ifacesKey.Close()

	subKeys, err := ifacesKey.ReadSubKeyNames(-1)
	if err != nil {
		return ""
	}
	for _, sub := range subKeys {
		subKey, err := registry.OpenKey(ifacesKey, sub, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		var subCandidates []string
		for _, name := range []string{"SearchList", "Domain", "DhcpDomain"} {
			if val, _, err := subKey.GetStringValue(name); err == nil && val != "" {
				subCandidates = append(subCandidates, val)
			}
		}
		subKey.Close()
		if suffix := ExtractMagicDNSSuffix(subCandidates...); suffix != "" {
			return suffix
		}
	}
	return ""
}
