//go:build android && cmfa

package main

// The Android-only DNS refresh.
//
// mihomo keeps a "system" resolver that is not a server at all: it is a placeholder whose
// real content is whatever the platform last said its resolvers were. On a phone the
// answer changes whenever the network does - wifi to cellular, a captive portal, a VPN
// coming up - and mihomo has no way to notice on its own.
//
// This file is the only place that knows about that hook, and it is built only for
// Android with the cmfa tag, because dns.UpdateSystemDNS exists under exactly that
// combination. Everything above it calls updateSystemDNS and does not care.

import (
	"github.com/metacubex/mihomo/component/iface"
	"github.com/metacubex/mihomo/dns"
)

// updateSystemDNS tells the engine which resolvers the phone is using now.
//
// The flush is not optional. mihomo caches negative answers and the previous network's
// answers alike, so switching from wifi to cellular without a flush leaves the old
// resolver's answers live for their whole TTL - which is the failure mode where a phone
// keeps failing to resolve a name that works everywhere else.
func updateSystemDNS(addresses []string) {
	dns.UpdateSystemDNS(addresses)
	dns.FlushCacheWithDefaultResolver()
	// The interface list decides which local address an outbound socket binds to, and
	// after a network change that list is stale in the same way.
	iface.FlushCache()
}
