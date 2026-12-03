//go:build !windows

package platform

// Off Windows there is no WinINet, so the default backend is the no-op one. That
// keeps the shared code testable on any machine, and it is honest: the only
// platform Vane supports is Windows, and the phone drives its own VPN.

// defaultBackend returns the no-op backend away from Windows.
func defaultBackend() SysProxyBackend { return NoopSysProxyBackend{} }
