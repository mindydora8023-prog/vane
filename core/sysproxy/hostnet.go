package sysproxy

import (
	"net"
	"net/netip"
	"strings"
)

var (
	tailscaleCGNATPrefix = netip.MustParsePrefix("100.64.0.0/10")
	tailscaleULAPrefix   = netip.MustParsePrefix("fd7a:115c:a1e0::/48")
)

var baseTUNExcludePrefixes = []string{
	"10.0.0.0/8",
	"172.16.0.0/12",
	"192.168.0.0/16",
	"169.254.0.0/16",
	"224.0.0.0/4",
	"fe80::/10",
	"fc00::/7",
	"ff00::/8",
}

// HostNetwork summarizes active host LAN/Tailscale state used by the Windows
// desktop compiler to populate TUN route_exclude_address and bind Tailscale DNS.
type HostNetwork struct {
	TailscaleActive    bool     `json:"tailscaleActive"`
	TailscaleInterface string   `json:"tailscaleInterface,omitempty"`
	TailscaleIPv4      string   `json:"tailscaleIPv4,omitempty"`
	MagicDNSSuffix     string   `json:"magicDnsSuffix,omitempty"`
	TUNExcludePrefixes []string `json:"tunExcludePrefixes"`
}

// InterfaceSnapshot is a platform-independent view of one network interface,
// enabling deterministic unit testing of host Tailscale and route exclusion logic.
type InterfaceSnapshot struct {
	Name     string
	Up       bool
	Loopback bool
	Addrs    []netip.Addr
}

// DetectHostNetwork inspects live OS network interfaces and read-only DNS
// search suffixes to build TUN exclusion prefixes and Tailscale binding info.
func DetectHostNetwork() HostNetwork {
	ifaces, err := snapshotLiveInterfaces()
	if err != nil {
		return detectHostNetwork(nil, nil)
	}
	return detectHostNetwork(ifaces, readPlatformMagicDNSSuffix)
}

func snapshotLiveInterfaces() ([]InterfaceSnapshot, error) {
	rawIfaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	out := make([]InterfaceSnapshot, 0, len(rawIfaces))
	for _, iface := range rawIfaces {
		snap := InterfaceSnapshot{
			Name:     iface.Name,
			Up:       iface.Flags&net.FlagUp != 0,
			Loopback: iface.Flags&net.FlagLoopback != 0,
		}
		rawAddrs, err := iface.Addrs()
		if err == nil {
			for _, a := range rawAddrs {
				if ip := extractNetIPAddr(a); ip.IsValid() {
					snap.Addrs = append(snap.Addrs, ip)
				}
			}
		}
		out = append(out, snap)
	}
	return out, nil
}

func extractNetIPAddr(a net.Addr) netip.Addr {
	switch v := a.(type) {
	case *net.IPNet:
		if addr, ok := netip.AddrFromSlice(v.IP); ok {
			return addr.Unmap()
		}
	case *net.IPAddr:
		if addr, ok := netip.AddrFromSlice(v.IP); ok {
			return addr.Unmap()
		}
	default:
		s := a.String()
		if slash := strings.IndexByte(s, '/'); slash >= 0 {
			s = s[:slash]
		}
		if addr, err := netip.ParseAddr(s); err == nil {
			return addr.Unmap()
		}
	}
	return netip.Addr{}
}

func detectHostNetwork(ifaces []InterfaceSnapshot, magicDNSReader func() string) HostNetwork {
	excludes := make([]string, len(baseTUNExcludePrefixes))
	copy(excludes, baseTUNExcludePrefixes)

	var (
		bestScore int
		bestName  string
		bestIPv4  string
	)

	for _, iface := range ifaces {
		if !iface.Up || iface.Loopback {
			continue
		}
		namedTailscale := strings.Contains(strings.ToLower(iface.Name), "tailscale")
		var cgnatIPv4 string
		var hasTailscaleULA bool

		for _, addr := range iface.Addrs {
			addr = addr.Unmap()
			if addr.Is4() && tailscaleCGNATPrefix.Contains(addr) && cgnatIPv4 == "" {
				cgnatIPv4 = addr.String()
			}
			if addr.Is6() && tailscaleULAPrefix.Contains(addr) {
				hasTailscaleULA = true
			}
		}

		// Score candidate Tailscale interfaces so an interface named "Tailscale"
		// with an active 100.64.0.0/10 address always wins. Plain physical NICs
		// (e.g. WLAN/Ethernet) on ISP or campus CGNAT (100.64.0.0/10) without a
		// "tailscale" interface name or Tailscale's fd7a:115c:a1e0::/48 ULA score 0.
		score := 0
		switch {
		case namedTailscale && cgnatIPv4 != "":
			score = 4
		case hasTailscaleULA && cgnatIPv4 != "":
			score = 3
		case namedTailscale:
			score = 2
		case hasTailscaleULA:
			score = 1
		}
		if score > bestScore {
			bestScore = score
			bestName = iface.Name
			bestIPv4 = cgnatIPv4
		}
	}

	res := HostNetwork{
		TUNExcludePrefixes: excludes,
	}
	if bestScore > 0 {
		res.TailscaleActive = true
		res.TailscaleInterface = bestName
		res.TailscaleIPv4 = bestIPv4
		// Only exclude 100.64.0.0/10 and fd7a:115c:a1e0::/48 when Tailscale is active,
		// preventing unintended route leaks on ISP CGNAT networks without Tailscale.
		res.TUNExcludePrefixes = append(res.TUNExcludePrefixes,
			tailscaleCGNATPrefix.String(),
			tailscaleULAPrefix.String(),
		)
		if magicDNSReader != nil {
			res.MagicDNSSuffix = magicDNSReader()
		}
	}
	return res
}

// ExtractMagicDNSSuffix scans DNS SearchList / Domain strings and returns the
// first normalized "<tailnet>.ts.net" suffix, or "" if none is present.
func ExtractMagicDNSSuffix(candidates ...string) string {
	for _, raw := range candidates {
		for _, field := range strings.FieldsFunc(raw, func(r rune) bool {
			return r == ',' || r == ';' || r == ' ' || r == '\t' || r == '\r' || r == '\n'
		}) {
			domain := strings.ToLower(strings.Trim(field, "."))
			if strings.HasSuffix(domain, ".ts.net") {
				prefix := strings.TrimSuffix(domain, ".ts.net")
				if prefix != "" && !strings.ContainsAny(prefix, `/\:`) {
					return domain
				}
			}
		}
	}
	return ""
}
