package sub

import (
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strings"
)

var (
	cgnatPrefix  = netip.MustParsePrefix("100.64.0.0/10")
	fakeV4Prefix = netip.MustParsePrefix("198.18.0.0/15")
	fakeV6Prefix = netip.MustParsePrefix("fc00::/18")
)

// standardDomesticPlainResolvers lists public domestic DNS IPs already covered
// by Vane's encrypted DirectDNSTag (https://223.5.5.5:443). Ignoring unencrypted
// UDP/TCP references to these prevents downgrading encrypted DoH to hijack-prone
// plaintext port-53 DNS when generic Clash templates include boilerplate lists.
var standardDomesticPlainResolvers = map[string]struct{}{
	"223.5.5.5":       {},
	"223.6.6.6":       {},
	"119.29.29.29":    {},
	"119.28.28.28":    {},
	"114.114.114.114": {},
	"114.114.115.115": {},
	"180.76.76.76":    {},
	"180.184.1.1":     {},
	"180.184.2.2":     {},
	"1.2.4.8":         {},
}

// ParsedNameserver holds a validated, sing-box-compatible upstream DNS server
// extracted from Clash Meta's `dns.proxy-server-nameserver`.
type ParsedNameserver struct {
	Raw          string
	Type         string // "https" | "h3" | "tls" | "quic" | "tcp" | "udp"
	Server       string
	ServerPort   uint16
	Path         string
	Insecure     bool
	SNI          string
	IsDomainHost bool
}

// ParseProxyServerNameserver parses and validates a Clash Meta nameserver entry,
// rejecting loopback/private/LAN/local-stub addresses (such as Clash templates
// pointing `proxy-server-nameserver` back at `udp://127.0.0.1:7874`), system/dhcp
// pseudo-resolvers, and redundant plaintext domestic resolvers.
func ParseProxyServerNameserver(raw string) (ParsedNameserver, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ParsedNameserver{}, false
	}
	lower := strings.ToLower(s)
	if lower == "system" || strings.HasPrefix(lower, "system://") ||
		strings.HasPrefix(lower, "dhcp://") || strings.HasPrefix(lower, "rcode://") {
		return ParsedNameserver{}, false
	}

	// Split optional Clash Meta `#param=val&...` fragment before URL parsing.
	var frag string
	if hashIdx := strings.IndexByte(s, '#'); hashIdx >= 0 {
		frag = s[hashIdx+1:]
		s = strings.TrimSpace(s[:hashIdx])
	}
	if s == "" {
		return ParsedNameserver{}, false
	}

	var (
		forceH3  bool
		insecure bool
		sni      string
	)
	if frag != "" {
		for _, part := range strings.Split(frag, "&") {
			k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
			if !ok {
				continue
			}
			switch strings.ToLower(strings.TrimSpace(k)) {
			case "h3":
				forceH3 = toBool(v)
			case "skip-cert-verify":
				insecure = toBool(v)
			case "sni":
				sni = strings.TrimSpace(v)
			}
		}
	}

	if !strings.Contains(s, "://") {
		s = "udp://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return ParsedNameserver{}, false
	}

	host := strings.TrimPrefix(strings.TrimSuffix(strings.TrimSpace(u.Hostname()), "]"), "[")
	if host == "" {
		return ParsedNameserver{}, false
	}

	var port uint16
	if pStr := u.Port(); pStr != "" {
		p, perr := parsePortUint16(pStr)
		if perr != nil {
			return ParsedNameserver{}, false
		}
		port = p
	}

	var nsType string
	var path string
	switch strings.ToLower(u.Scheme) {
	case "https":
		if forceH3 {
			nsType = "h3"
		} else {
			nsType = "https"
		}
		if port == 0 {
			port = 443
		}
		path = strings.TrimSpace(u.Path)
	case "h3", "http3":
		nsType = "h3"
		if port == 0 {
			port = 443
		}
		path = strings.TrimSpace(u.Path)
	case "tls":
		nsType = "tls"
		if port == 0 {
			port = 853
		}
	case "quic":
		nsType = "quic"
		if port == 0 {
			port = 853
		}
	case "tcp":
		nsType = "tcp"
		if port == 0 {
			port = 53
		}
	case "udp":
		nsType = "udp"
		if port == 0 {
			port = 53
		}
	default:
		return ParsedNameserver{}, false
	}

	isDomain := true
	if addr, aerr := netip.ParseAddr(host); aerr == nil {
		addr = addr.Unmap()
		isDomain = false
		if !isPublicRoutableDNSAddr(addr) {
			return ParsedNameserver{}, false
		}
	} else {
		if isLocalOrReservedDNSDomain(host) || net.ParseIP(host) != nil {
			return ParsedNameserver{}, false
		}
	}

	// Skip unencrypted domestic public DNS (already upgraded by DirectDNSTag DoH)
	// and skip exact duplicate of built-in DirectDNSTag (https://223.5.5.5:443/dns-query).
	if (nsType == "udp" || nsType == "tcp") && port == 53 {
		if _, isStd := standardDomesticPlainResolvers[host]; isStd {
			return ParsedNameserver{}, false
		}
	}
	if nsType == "https" && (host == "223.5.5.5" || host == "223.6.6.6") && port == 443 &&
		(path == "" || path == "/dns-query") && !insecure && sni == "" {
		return ParsedNameserver{}, false
	}

	return ParsedNameserver{
		Raw:          strings.TrimSpace(raw),
		Type:         nsType,
		Server:       host,
		ServerPort:   port,
		Path:         path,
		Insecure:     insecure,
		SNI:          sni,
		IsDomainHost: isDomain,
	}, true
}

// BuildSingBoxDNSServerMap converts a validated ParsedNameserver into a native
// sing-box v1.12.25 DNS server JSON object map.
func BuildSingBoxDNSServerMap(ns ParsedNameserver, tag string, bootstrapResolverTag string) map[string]any {
	srv := map[string]any{
		"type":        ns.Type,
		"tag":         tag,
		"server":      ns.Server,
		"server_port": ns.ServerPort,
	}
	if (ns.Type == "https" || ns.Type == "h3") && ns.Path != "" && ns.Path != "/dns-query" {
		srv["path"] = ns.Path
	}
	if ns.IsDomainHost && strings.TrimSpace(bootstrapResolverTag) != "" {
		srv["domain_resolver"] = strings.TrimSpace(bootstrapResolverTag)
	}
	if (ns.Type == "https" || ns.Type == "h3" || ns.Type == "tls" || ns.Type == "quic") && (ns.Insecure || ns.SNI != "") {
		tlsObj := map[string]any{"enabled": true}
		if ns.Insecure {
			tlsObj["insecure"] = true
		}
		if ns.SNI != "" {
			tlsObj["server_name"] = ns.SNI
		}
		srv["tls"] = tlsObj
	}
	return srv
}

func extractProxyServerNameservers(items []any) []string {
	if len(items) == 0 {
		return nil
	}
	var (
		encrypted []string
		plaintext []string
		seen      = make(map[string]struct{})
	)
	for _, item := range items {
		s, ok := item.(string)
		if !ok {
			continue
		}
		parsed, valid := ParseProxyServerNameserver(s)
		if !valid {
			continue
		}
		key := fmt.Sprintf("%s|%s|%d|%s|%t|%s", parsed.Type, strings.ToLower(parsed.Server), parsed.ServerPort, parsed.Path, parsed.Insecure, strings.ToLower(parsed.SNI))
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		switch parsed.Type {
		case "https", "h3", "tls", "quic":
			encrypted = append(encrypted, parsed.Raw)
		default:
			plaintext = append(plaintext, parsed.Raw)
		}
	}
	out := append(encrypted, plaintext...)
	if len(out) == 0 {
		return nil
	}
	return out
}

func extractClashHosts(rawHosts map[string]any) map[string]string {
	if len(rawHosts) == 0 {
		return nil
	}
	out := make(map[string]string, len(rawHosts))
	for k, v := range rawHosts {
		host := strings.ToLower(strings.Trim(strings.TrimSpace(k), "."))
		if host == "" || strings.ContainsAny(host, "*+") {
			continue
		}
		switch val := v.(type) {
		case string:
			if addr, err := netip.ParseAddr(strings.TrimSpace(val)); err == nil {
				out[host] = addr.Unmap().String()
			}
		case []any:
			for _, item := range val {
				if addr, err := netip.ParseAddr(strings.TrimSpace(fmt.Sprint(item))); err == nil {
					out[host] = addr.Unmap().String()
					break
				}
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func isPublicRoutableDNSAddr(addr netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	if addr.IsLoopback() || addr.IsUnspecified() || addr.IsPrivate() ||
		addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsMulticast() {
		return false
	}
	if addr.Is4() {
		if cgnatPrefix.Contains(addr) || fakeV4Prefix.Contains(addr) {
			return false
		}
	} else if fakeV6Prefix.Contains(addr) {
		return false
	}
	return true
}

func isLocalOrReservedDNSDomain(host string) bool {
	h := strings.ToLower(strings.Trim(strings.TrimSpace(host), "."))
	if h == "" || h == "localhost" || !strings.Contains(h, ".") {
		return true
	}
	for _, suf := range []string{".localhost", ".local", ".lan", ".internal", ".home.arpa", ".invalid", ".test", ".localdomain"} {
		if strings.HasSuffix(h, suf) {
			return true
		}
	}
	return false
}
