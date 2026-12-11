//go:build !windows

package sysproxy

func readPlatformMagicDNSSuffix() string {
	return ""
}
