//go:build !(android && cmfa)

package main

// The desktop answer, so the bridge builds and its tests run on a workstation.
//
// There is no UpdateSystemDNS outside Android-with-cmfa: mihomo's system resolver there
// reads the host's resolvers directly, so there is nothing to push in. The interface
// cache is still flushed, because a test that changes networks on the host would
// otherwise keep stale local addresses - and because the flush is the one part of the
// Android path that can be exercised here.

import "github.com/metacubex/mihomo/component/iface"

// updateSystemDNS flushes the interface cache and ignores the addresses.
//
// It ignores them rather than storing them: a desktop has one resolver list, it belongs
// to the OS, and pretending to override it here would be a silent divergence between what
// the tests exercise and what the phone does.
func updateSystemDNS([]string) {
	iface.FlushCache()
}
