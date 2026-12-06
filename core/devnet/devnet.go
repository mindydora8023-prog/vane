// Package devnet keeps a machine's own network out of the tunnel.
//
// A proxy that also captures the LAN breaks the printer, the NAS and everything else
// on the same wire; a proxy that captures a Tailscale interface breaks the tailnet,
// including the SSH session a user is typing into. So the local network and any overlay
// are compiled into "direct, never proxy" rules and into the TUN device's exclusions,
// and those rules come before every scene group's.
//
// The overlay is read from the outside - `tailscale status --json` - rather than
// assumed, because a tailnet's addresses and MagicDNS suffix are per-user facts.
package devnet

import (
	"bytes"
	"encoding/json"
	"net/netip"
	"sort"
	"strings"
)

// LANPrefixes are the private and link-local ranges that must never enter the tunnel.
//
// 100.64.0.0/10 is here because it is the carrier-grade NAT range and also what some
// tailnets use; a machine on either needs it direct.
var LANPrefixes = []string{
	"10.0.0.0/8",
	"172.16.0.0/12",
	"192.168.0.0/16",
	"169.254.0.0/16",
	"100.64.0.0/10",
	"127.0.0.0/8",
}

// LANDomains are the suffixes that mean "this machine's own network".
var LANDomains = []string{"localhost", "local", "lan", "home.arpa", "mshome.net"}

// TailscalePeer is one machine in a tailnet.
type TailscalePeer struct {
	Name string   `json:"name"`
	FQDN string   `json:"fqdn"`
	IPs  []string `json:"ips"`
	// ExitNode marks the machine a tailnet routes everything through.
	ExitNode bool `json:"exitNode,omitempty"`
	// Tags are the peer's ACL tags, which is how an ingress relay identifies itself.
	Tags []string `json:"tags,omitempty"`
	// Shared marks a machine shared into this tailnet from another one.
	Shared bool `json:"shared,omitempty"`
}

// TailscaleInfo is what a read of tailscale reported.
type TailscaleInfo struct {
	// Running is false when the tailnet is stopped or absent, in which case its peers
	// are stale and must not be used: they describe a network that is not up.
	Running bool   `json:"running"`
	Backend string `json:"backend"`
	// Suffix is the MagicDNS suffix, e.g. "tail1a2b3.ts.net". Empty when MagicDNS is
	// off, in which case names cannot be resolved through it.
	Suffix string `json:"suffix,omitempty"`
	// SelfIPs are this machine's tailnet addresses.
	SelfIPs []string `json:"selfIps,omitempty"`
	// ExitNode is the tailnet exit node in use, "" for none.
	ExitNode string          `json:"exitNode,omitempty"`
	Peers    []TailscalePeer `json:"peers"`
}

// Env is the machine's network state as far as the overlay needs it.
type Env struct {
	Tailscale TailscaleInfo
	// Extra are suffixes and CIDRs the user added by hand.
	Extra []string
}

// Options are the user's choices.
type Options struct {
	// Disabled turns off one of the built-in scenarios by id: "lan", "tailscale".
	Disabled []string
	// Extra are additional suffixes and CIDRs to keep direct.
	Extra []string
}

// Rule is one DIRECT rule, without the target: one of these always points at DIRECT.
type Rule struct {
	Text string `json:"text"`
}

// WindowBypass is the overlay's bypass list as Windows' system proxy can take it.
//
// The WinINet exception list is a single string capped at 2000 characters and is an
// IPv4-only surface in practice: a v6 literal there is either ignored or, worse,
// truncated in the middle of an entry. IPv6 is still excluded from the TUN device and
// still matched by an IP-CIDR6 rule - it is only the system proxy's list that cannot
// carry it.
func (o Overlay) WindowBypass() []string {
	out := make([]string, 0, len(o.Bypass))
	for _, entry := range o.Bypass {
		if strings.Contains(entry, ":") {
			// A colon means an IPv6 literal or prefix; no domain contains one.
			continue
		}
		out = append(out, entry)
	}
	return out
}

// ipRule makes the rule line for an address or prefix, choosing the IPv6 form when
// the address needs it. mihomo rejects IP-CIDR with a v6 prefix, so the distinction is
// not cosmetic.
func ipRule(prefix string) (string, bool) {
	parsed, err := netip.ParsePrefix(prefix)
	if err != nil {
		return "", false
	}
	if parsed.Addr().Is6() && !parsed.Addr().Is4In6() {
		return "IP-CIDR6," + parsed.String() + ",DIRECT,no-resolve", true
	}
	return "IP-CIDR," + parsed.String() + ",DIRECT,no-resolve", true
}

// domainRule makes the rule line for a suffix.
//
// fakeIPEntries is where the suffix is kept out of the fake-IP pool. mihomo wants the
// "+." prefix for "this and every subdomain"; a bare entry only matches the exact name,
// which for "local" would leave "printer.local" resolving to a synthetic address and
// the printer unreachable. "localhost" is the exception: it is a single name, and the
// prefix form would also capture anything ending in it.
func fakeIPFilterFor(domain string) string {
	switch domain {
	case "localhost":
		return "localhost"
	default:
		return "+." + domain
	}
}

// Overlay is what the compiler and the system proxy take from Build.
type Overlay struct {
	// Bypass is the system proxy's bypass list: suffixes and CIDRs.
	Bypass []string `json:"bypass"`
	// FakeIPFilter keeps these names out of the fake-IP pool, so a LAN name resolves
	// to its real address instead of a synthetic one.
	FakeIPFilter []string `json:"fakeIpFilter"`
	// Rules are DIRECT rules, in the order they should be tried.
	Rules []Rule `json:"rules"`
	// TunExclude are the CIDRs the TUN device must leave alone.
	TunExclude []string `json:"tunExclude"`
	// DirectHosts are names that must resolve locally.
	DirectHosts []string `json:"directHosts,omitempty"`
	// TailscaleRunning reports whether a tailnet was up when this overlay was built.
	//
	// It is part of the overlay rather than left to the caller because the compiler has to
	// know it: a policy that sends *.ts.net to MagicDNS is only correct while a tailnet is
	// actually answering there. With no tailnet, 100.100.100.100 answers nothing, and a
	// public Funnel name would hang instead of resolving. Being part of the struct also
	// puts it in the fingerprint, so Tailscale coming up or going away reloads the config.
	TailscaleRunning bool `json:"tailscaleRunning,omitempty"`
}

// Fingerprint changes when the overlay would change the compiled config.
//
// It exists so a refresh can decide whether the engine needs a reload: a tailnet's
// status is polled, and reloading on every poll would drop connections for nothing.
func (o Overlay) Fingerprint() string {
	body, _ := json.Marshal(o)
	return string(body)
}

// Empty reports whether the overlay adds nothing.
func (o Overlay) Empty() bool { return len(o.Rules) == 0 }

// disabledSet makes the option check readable at the call site.
func disabledSet(ids []string) map[string]bool {
	out := map[string]bool{}
	for _, id := range ids {
		out[strings.TrimSpace(id)] = true
	}
	return out
}

// Build assembles the overlay from the machine's state and the user's choices.
//
// Order matters and is deliberate:
//
//  1. the LAN, because a printer is the most common thing a proxy breaks
//  2. the tailnet, because a user's SSH session through it is the least forgiving
//  3. the user's own entries, because they know their network best
func Build(env Env, opts Options) Overlay {
	off := disabledSet(opts.Disabled)
	overlay := Overlay{
		Bypass:       []string{},
		FakeIPFilter: []string{},
		Rules:        []Rule{},
		TunExclude:   []string{},
	}
	seenRule := map[string]bool{}
	seenBypass := map[string]bool{}
	seenFake := map[string]bool{}
	seenExclude := map[string]bool{}

	addRule := func(text string) {
		if seenRule[text] {
			return
		}
		seenRule[text] = true
		overlay.Rules = append(overlay.Rules, Rule{Text: text})
	}
	addBypass := func(entry string) {
		if entry == "" || seenBypass[entry] {
			return
		}
		seenBypass[entry] = true
		overlay.Bypass = append(overlay.Bypass, entry)
	}
	addFake := func(entry string) {
		if entry == "" || seenFake[entry] {
			return
		}
		seenFake[entry] = true
		overlay.FakeIPFilter = append(overlay.FakeIPFilter, entry)
	}
	addExclude := func(entry string) {
		if entry == "" || seenExclude[entry] {
			return
		}
		seenExclude[entry] = true
		overlay.TunExclude = append(overlay.TunExclude, entry)
	}
	// addIPRule writes the right IP rule for a prefix's family. A prefix that does not
	// parse is dropped rather than written: a malformed rule would fail the whole
	// config and take every rule with it.
	addIPRule := func(prefix string) {
		if line, ok := ipRule(prefix); ok {
			addRule(line)
		}
	}

	// --- 1. the local network -------------------------------------------------
	if !off["lan"] {
		for _, domain := range LANDomains {
			addRule("DOMAIN-SUFFIX," + domain + ",DIRECT")
			addBypass("." + domain)
			addFake(fakeIPFilterFor(domain))
		}
		for _, prefix := range LANPrefixes {
			// no-resolve: the address itself decides, so matching must not trigger a
			// DNS lookup for a name that was never involved.
			addIPRule(prefix)
			addBypass(prefix)
			addExclude(prefix)
		}
		overlay.DirectHosts = append(overlay.DirectHosts, LANDomains...)
	}

	// --- 2. the tailnet -------------------------------------------------------
	ts := env.Tailscale
	if !off["tailscale"] && ts.Running {
		overlay.TailscaleRunning = true
		// MagicDNS names and the tailnet's own addresses. A suffix is only useful when
		// MagicDNS is on: without it the names do not resolve, and a rule pointing at
		// them matches nothing.
		if ts.Suffix != "" {
			addRule("DOMAIN-SUFFIX," + ts.Suffix + ",DIRECT")
			addBypass("." + ts.Suffix)
			addFake(fakeIPFilterFor(ts.Suffix))
			overlay.DirectHosts = append(overlay.DirectHosts, ts.Suffix)
		}

		for _, self := range ts.SelfIPs {
			if prefix, ok := hostPrefix(self); ok {
				addIPRule(prefix)
				addBypass(prefix)
				addExclude(prefix)
			}
		}

		for _, peer := range ts.Peers {
			// A peer reachable by name is matched by the suffix rule; a peer with an
			// address the suffix does not cover needs its own.
			if peer.FQDN != "" && ts.Suffix != "" && strings.HasSuffix(peer.FQDN, ts.Suffix) {
				continue
			}
			for _, ip := range peer.IPs {
				if prefix, ok := hostPrefix(ip); ok {
					addIPRule(prefix)
					addBypass(prefix)
					addExclude(prefix)
				}
			}
		}
	}

	// --- 3. the user's own ----------------------------------------------------
	for _, extra := range append(append([]string{}, opts.Extra...), env.Extra...) {
		entry := strings.TrimSpace(extra)
		if entry == "" {
			continue
		}
		if _, err := netip.ParsePrefix(entry); err == nil {
			addIPRule(entry)
			addBypass(entry)
			addExclude(entry)
			continue
		}
		if prefix, ok := hostPrefix(entry); ok {
			addIPRule(prefix)
			addBypass(prefix)
			addExclude(prefix)
			continue
		}
		domain := strings.TrimPrefix(entry, ".")
		addRule("DOMAIN-SUFFIX," + domain + ",DIRECT")
		addBypass("." + domain)
		addFake(fakeIPFilterFor(domain))
		overlay.DirectHosts = append(overlay.DirectHosts, domain)
	}

	// A stable order for the lists that are not order-sensitive keeps the fingerprint
	// stable, which is what stops a reload for nothing.
	sort.Strings(overlay.Bypass)
	sort.Strings(overlay.TunExclude)
	sort.Strings(overlay.FakeIPFilter)
	overlay.DirectHosts = uniqueSorted(overlay.DirectHosts)
	return overlay
}

// hostPrefix turns a bare address into the single-host prefix that matches it.
//
// A TUN exclusion and an IP-CIDR rule both want a prefix; an address with /32 (or
// /128 for v6) is the narrowest form and matches exactly one host.
func hostPrefix(address string) (string, bool) {
	addr, err := netip.ParseAddr(strings.TrimSpace(address))
	if err != nil {
		return "", false
	}
	return netip.PrefixFrom(addr, addr.BitLen()).String(), true
}

// uniqueSorted sorts and deduplicates, so the fingerprint does not move when the same
// name arrives twice in a different order.
func uniqueSorted(values []string) []string {
	if len(values) == 0 {
		return []string{}
	}
	sort.Strings(values)
	out := make([]string, 0, len(values))
	for i, value := range values {
		if i == 0 || value != values[i-1] {
			out = append(out, value)
		}
	}
	return out
}

// --- reading tailscale -------------------------------------------------------

// CommandRunner runs a program and returns its output. A test supplies its own, which
// is why nothing here shells out on its own.
type CommandRunner interface {
	Run(name string, args ...string) ([]byte, error)
}

// Detector reads the machine's network state.
type Detector struct {
	Runner CommandRunner
}

// ErrNoTailscale means the command is not installed, which is not a failure worth
// surfacing: a machine without Tailscale simply has no tailnet.
var ErrNoTailscale = errNoTailscale{}

type errNoTailscale struct{}

func (errNoTailscale) Error() string { return "devnet: tailscale is not installed" }

// Tailscale reads the machine's tailnet state.
//
// A stopped tailnet is reported as not running with no peers. Its peers are a
// historical list, and turning them into DIRECT rules would leave a stopped tailnet's
// addresses outside the tunnel after the user turned it off - which is the opposite of
// what a stopped tailnet should do.
func (d Detector) Tailscale() (TailscaleInfo, error) {
	if d.Runner == nil {
		return TailscaleInfo{}, ErrNoTailscale
	}
	out, err := d.Runner.Run("tailscale", "status", "--json")
	if err != nil {
		return TailscaleInfo{}, err
	}
	return ParseTailscaleStatus(out)
}

// rawTailscale mirrors the parts of `tailscale status --json` that are read.
type rawTailscale struct {
	BackendState   string   `json:"BackendState"`
	TailscaleIPs   []string `json:"TailscaleIPs"`
	CurrentTailnet struct {
		Name            string `json:"Name"`
		MagicDNSSuffix  string `json:"MagicDNSSuffix"`
		MagicDNSEnabled bool   `json:"MagicDNSEnabled"`
	} `json:"CurrentTailnet"`
	Peer map[string]struct {
		HostName     string   `json:"HostName"`
		DNSName      string   `json:"DNSName"`
		TailscaleIPs []string `json:"TailscaleIPs"`
		Tags         []string `json:"Tags"`
		ShareeNode   bool     `json:"ShareeNode"`
		ExitNode     bool     `json:"ExitNode"`
	} `json:"Peer"`
	ExitNodeStatus *struct {
		ID string `json:"ID"`
	} `json:"ExitNodeStatus"`
}

// ParseTailscaleStatus reads `tailscale status --json`.
//
// Two things here are less obvious than they look:
//
//   - A Funnel ingress relay appears as a peer of every tailnet, shared in, with no
//     DNS name and only an IPv6. Taking them would put a different address under the
//     same name on every read, making the overlay change and the engine reload for
//     nothing.
//   - Peers arrive in a map, so their order is random. They are sorted, because an
//     overlay whose fingerprint moves on every poll is a config that reloads every
//     poll.
func ParseTailscaleStatus(data []byte) (TailscaleInfo, error) {
	var raw rawTailscale
	if err := json.Unmarshal(bytes.TrimSpace(data), &raw); err != nil {
		return TailscaleInfo{}, err
	}

	info := TailscaleInfo{
		Backend: raw.BackendState,
		Running: raw.BackendState == "Running",
	}
	if !info.Running {
		// A stopped tailnet's peer list describes a network that is not up.
		return info, nil
	}

	info.SelfIPs = append([]string{}, raw.TailscaleIPs...)
	if raw.CurrentTailnet.MagicDNSEnabled {
		if suffix := strings.TrimSuffix(raw.CurrentTailnet.MagicDNSSuffix, "."); suffix != "" {
			info.Suffix = suffix
		}
	}
	if raw.ExitNodeStatus != nil && raw.ExitNodeStatus.ID != "" {
		info.ExitNode = raw.ExitNodeStatus.ID
	}

	type peerKey struct {
		name string
		fqdn string
		ips  string
	}
	type pending struct {
		key  peerKey
		peer TailscalePeer
	}
	var gathered []pending

	for _, entry := range raw.Peer {
		// A Funnel ingress relay is tagged and shared with no DNS name. Either sign is
		// enough on its own, because both describe a machine that is not the user's.
		if hasTag(entry.Tags, "tag:ingress") {
			continue
		}
		fqdn := strings.TrimSuffix(entry.DNSName, ".")
		if entry.ShareeNode && fqdn == "" {
			continue
		}

		name := fqdn
		if short, _, ok := strings.Cut(fqdn, "."); ok {
			name = short
		}
		if name == "" {
			name = strings.ToLower(entry.HostName)
		}
		if name == "" {
			continue
		}

		ips := append([]string{}, entry.TailscaleIPs...)
		sort.Strings(ips)

		gathered = append(gathered, pending{
			key: peerKey{name: name, fqdn: fqdn, ips: strings.Join(ips, ",")},
			peer: TailscalePeer{
				Name:     name,
				FQDN:     fqdn,
				IPs:      ips,
				Tags:     append([]string{}, entry.Tags...),
				Shared:   entry.ShareeNode,
				ExitNode: entry.ExitNode,
			},
		})
	}

	// Sorting on the whole key: two machines can share a short name ("laptop" on two
	// tailnets), and sorting on the name alone would leave their relative order up to
	// the map.
	sort.Slice(gathered, func(i, j int) bool {
		a, b := gathered[i].key, gathered[j].key
		if a.name != b.name {
			return a.name < b.name
		}
		if a.fqdn != b.fqdn {
			return a.fqdn < b.fqdn
		}
		return a.ips < b.ips
	})
	for _, item := range gathered {
		info.Peers = append(info.Peers, item.peer)
	}
	return info, nil
}

// hasTag reports whether a peer carries one of the listed tags.
func hasTag(tags []string, want string) bool {
	for _, tag := range tags {
		if strings.EqualFold(strings.TrimSpace(tag), want) {
			return true
		}
	}
	return false
}
