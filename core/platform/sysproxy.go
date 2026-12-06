// Package platform holds the Windows-specific things Vane does to the machine,
// behind interfaces so the rest of the code can be tested without touching it.
//
// The system proxy is the sharpest of those. Writing it is how traffic reaches
// Vane in system-proxy mode, and writing it wrongly is how a developer loses
// their network for an afternoon. So:
//
//   - Every WinINet call sits behind SysProxyBackend, and the default for a test
//     build is the no-op backend. `go test` can never change this machine's proxy.
//   - The state before Vane changed anything is saved, so it can be put back even
//     after a crash.
//   - The expected value is checked on a timer, because other programs (VPN
//     clients, corporate agents, the user) change it too, and a proxy that has
//     silently stopped pointing at Vane looks exactly like "the internet is
//     broken".
package platform

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// EntryStatus is what the system proxy is doing, measured rather than assumed.
type EntryStatus string

const (
	// EntryUnused means Vane is not using the system proxy at all.
	EntryUnused EntryStatus = "unused"
	// EntryActive means the system proxy points at Vane, as intended.
	EntryActive EntryStatus = "active"
	// EntryTampered means Vane set it, but something else has changed it since.
	// This is the state that deserves a visible warning: traffic the user
	// believes is proxied is going out directly.
	EntryTampered EntryStatus = "tampered"
	// EntryError means the setting could not be read or written.
	EntryError EntryStatus = "error"
)

// SysProxyState is the machine's proxy configuration, as far as Vane cares.
type SysProxyState struct {
	// Enabled is whether a proxy is in use.
	Enabled bool `json:"enabled"`
	// Server is the proxy address, e.g. "127.0.0.1:17890".
	Server string `json:"server"`
	// Bypass is the host list that skips the proxy.
	Bypass string `json:"bypass"`
}

// Same reports whether two states would behave identically. Used to decide
// whether a watchdog reading is the one Vane wrote.
func (s SysProxyState) Same(other SysProxyState) bool {
	if s.Enabled != other.Enabled {
		return false
	}
	if !s.Enabled {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(s.Server), strings.TrimSpace(other.Server)) &&
		normalizeBypass(s.Bypass) == normalizeBypass(other.Bypass)
}

// normalizeBypass makes two bypass lists comparable regardless of spacing and
// case, so a harmless rewrite does not read as tampering.
func normalizeBypass(list string) string {
	parts := strings.Split(list, ";")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.ToLower(strings.TrimSpace(p))
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, ";")
}

// SysProxyBackend reads and writes the machine's proxy setting.
type SysProxyBackend interface {
	// Read returns the current setting.
	Read() (SysProxyState, error)
	// Write applies a setting.
	Write(SysProxyState) error
	// Describe names the mechanism, for the API and for logs.
	Describe() string
}

// NoopSysProxyBackend never touches anything. It is what tests and
// --no-system-proxy use: reads report "no proxy" and writes are dropped.
type NoopSysProxyBackend struct{}

// Read always reports no proxy.
func (NoopSysProxyBackend) Read() (SysProxyState, error) { return SysProxyState{}, nil }

// Write does nothing.
func (NoopSysProxyBackend) Write(SysProxyState) error { return nil }

// Describe names the backend.
func (NoopSysProxyBackend) Describe() string { return "noop" }

// ErrNotSupported is returned by a backend that cannot do the operation.
var ErrNotSupported = errors.New("platform: operation not supported")

// windowsBypassFallback is the safe list used when the full one would be too long.
// Every entry is local, private, or an overlay, so nothing that matters is proxied and
// nothing private is sent to the proxy.
//
// The two multi-octet blocks are spelled out as the /16 wildcards WinINet can actually
// match, because the short forms are wrong: "172.2*" also captures 172.200-172.255,
// which is public address space, and there is no short form at all for 100.64.0.0/10
// (tailnet CGNAT) - omitting it would send every tailnet connection to the proxy.
var windowsBypassFallback = buildFallbackBypass()

// buildFallbackBypass assembles that list from the ranges themselves, so the entries
// and the comment cannot drift apart.
func buildFallbackBypass() string {
	entries := []string{"localhost", "127.*", "10.*", "169.254.*"}
	for octet := 16; octet <= 31; octet++ {
		entries = append(entries, fmt.Sprintf("172.%d.*", octet))
	}
	entries = append(entries, "192.168.*")
	for octet := 64; octet <= 127; octet++ {
		entries = append(entries, fmt.Sprintf("100.%d.*", octet))
	}
	entries = append(entries, "*.local", "*.ts.net", "<local>")
	return strings.Join(entries, ";")
}

// maxWindowsBypass is WinINet's practical limit. Measured reports put the hard
// limit near 2064 characters; Vane stays well under it.
const maxWindowsBypass = 2000

// FormatWindowsBypass turns a list of networks and hosts into WinINet's
// ProxyOverride format.
//
// The rules are specific to WinINet and are why this is a function rather than
// a join:
//
//   - It matches by wildcard on the text, not by network, so a CIDR has to be
//     written as the patterns that would match its hosts. Only /8, /16 and /24
//     end on an octet boundary; a prefix that lands inside one (/17, /20) is
//     dropped rather than turned into a pattern that would match more than asked.
//     A prefix wider than /16 but still octet-aligned in the second octet (/9
//     through /15, which is 172.16.0.0/12 and 100.64.0.0/10 among them) is
//     expanded into the run of /16 wildcards it covers.
//   - It does not understand IPv6 at all. An IPv6 entry is dropped instead of
//     being written as a literal, which Windows would treat as a hostname.
//   - It has a length limit, and a truncated list is worse than a short one:
//     truncation can cut mid-entry and leave a pattern that matches something
//     else. So an over-long list is replaced wholesale by the safe fallback.
func FormatWindowsBypass(entries []string) string {
	var out []string
	seen := map[string]bool{}

	add := func(s string) {
		if s == "" || seen[s] {
			return
		}
		seen[s] = true
		out = append(out, s)
	}

	for _, raw := range entries {
		entry := strings.TrimSpace(raw)
		if entry == "" {
			continue
		}
		// An IPv6 address or CIDR cannot be expressed; skip it rather than write
		// something Windows would misread.
		if strings.Contains(entry, ":") {
			continue
		}
		if _, network, err := net.ParseCIDR(entry); err == nil {
			ones, bits := network.Mask.Size()
			if bits != 32 {
				continue
			}
			// The masked address, not the one that was written: 100.64.5.1/10 is
			// the block 100.64.0.0, and using the host address would start the run
			// at the wrong octet.
			masked := network.IP.To4()
			if masked == nil {
				continue
			}
			// Only sizes the wildcard form can express exactly.
			switch {
			case ones == 8:
				add(fmt.Sprintf("%d.*", masked[0]))
			case ones > 8 && ones <= 16:
				// Whole second-octet blocks: 172.16.0.0/12 is 172.16.* through
				// 172.31.*, 100.64.0.0/10 is 100.64.* through 100.127.*.
				count := 1 << (16 - ones)
				for i := 0; i < count; i++ {
					add(fmt.Sprintf("%d.%d.*", masked[0], int(masked[1])+i))
				}
			case ones == 24:
				add(fmt.Sprintf("%d.%d.%d.*", masked[0], masked[1], masked[2]))
			case ones == 32:
				add(masked.String())
			}
			continue
		}
		// A plain address is a single host.
		if ip := net.ParseIP(entry); ip != nil {
			if v4 := ip.To4(); v4 != nil {
				add(v4.String())
			}
			continue
		}
		lower := strings.ToLower(entry)
		switch {
		case strings.Contains(lower, "*"):
			// An existing wildcard pattern, already in the form WinINet wants.
			add(lower)
		case strings.HasPrefix(lower, "."):
			// A suffix, which is how devnet writes "this and every subdomain". The
			// leading dot is the whole marker, so the wildcard replaces it rather
			// than being prepended to it: "*..lan" would match nothing.
			suffix := strings.TrimPrefix(lower, ".")
			if suffix == "" {
				continue
			}
			// "localhost" is one name; the wildcard form matches nothing extra,
			// and the exact name is added unconditionally below.
			if suffix != "localhost" {
				add("*." + suffix)
			}
		default:
			// A hostname. A bare domain should also cover its subdomains, which
			// ProxyOverride expresses with a leading wildcard.
			add(lower)
			if strings.Contains(lower, ".") {
				add("*." + lower)
			}
		}
	}

	// Local names always bypass: a program talking to this machine must not be
	// sent through a proxy.
	add("localhost")
	add("127.*")
	add("<local>")

	joined := strings.Join(out, ";")
	if len(joined) > maxWindowsBypass {
		// A cut list can end mid-pattern, which is worse than a shorter list.
		return windowsBypassFallback
	}
	return joined
}

// bypassBeforeFile is where the state before Vane changed anything is kept.
//
// It is written before the first write and only removed when the state has been
// put back, so a crash at any point leaves enough information for the next start
// to undo Vane's change.
const bypassBeforeFile = "sysproxy-before.json"

// ProxyManager owns the system proxy: whether Vane set it, what it looked like
// before, and whether it still points at Vane.
type ProxyManager struct {
	backend SysProxyBackend
	dataDir string
	// port is the local proxy port Vane expects the setting to name.
	port int

	mu sync.Mutex
	// ours is the state Vane wrote, when it has written one.
	ours *SysProxyState
	// status is the last measured state.
	status EntryStatus
	lastErr string
	// extraBypass is the machine's own network: the LAN and any overlay, kept out of
	// the proxy so a printer or a tailnet machine is reached directly.
	extraBypass []string
}

// SetExtraBypass records the entries the machine's own network needs.
//
// It does not write the system proxy: the list is applied the next time the setting is
// written, so a refresh does not re-point a setting the user may have changed by hand.
func (m *ProxyManager) SetExtraBypass(entries []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.extraBypass = append([]string{}, entries...)
	return nil
}

// SetPort updates Vane's expected local proxy port and refreshes the OS setting if
// Vane currently holds the system proxy, leaving sysproxy-before.json untouched.
func (m *ProxyManager) SetPort(port int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if port <= 0 || m.port == port {
		return nil
	}
	m.port = port
	if m.ours == nil {
		return nil
	}
	target := m.targetLocked(nil)
	if err := m.backend.Write(target); err != nil {
		m.status, m.lastErr = EntryError, err.Error()
		return fmt.Errorf("platform: update system proxy port: %w", err)
	}
	m.ours = &target
	m.status, m.lastErr = EntryActive, ""
	return nil
}

// NewProxyManager returns a manager for one machine.
//
// backend may be nil, in which case the machine's real backend is used on
// Windows and the no-op backend elsewhere. Callers that must not touch the
// machine, such as --no-system-proxy, pass NoopSysProxyBackend explicitly.
func NewProxyManager(backend SysProxyBackend, dataDir string, port int) *ProxyManager {
	if backend == nil {
		backend = defaultBackend()
	}
	return &ProxyManager{
		backend: backend,
		dataDir: dataDir,
		port:    port,
		status:  EntryUnused,
	}
}

// Backend names the mechanism in use, for the API and for the UI to explain
// itself.
func (m *ProxyManager) Backend() string { return m.backend.Describe() }

// Status is the last measured state.
func (m *ProxyManager) Status() (EntryStatus, string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.status, m.lastErr
}

// Target is the state Vane wants the machine to have: the local proxy, with the
// recorded bypass list plus anything the caller adds for this write.
func (m *ProxyManager) Target(extraBypass []string) SysProxyState {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.targetLocked(extraBypass)
}

// targetLocked is Target for a caller that already holds the lock.
func (m *ProxyManager) targetLocked(extraBypass []string) SysProxyState {
	return SysProxyState{
		Enabled: true,
		Server:  fmt.Sprintf("127.0.0.1:%d", m.port),
		Bypass:  FormatWindowsBypass(mergeBypass(m.extraBypass, extraBypass)),
	}
}

// mergeBypass concatenates two lists, keeping the first occurrence of each entry.
//
// Order is preserved rather than sorted: the list is read by a human debugging a
// machine's settings, and a LAN entry before an overlay entry is easier to follow than
// alphabetical soup. Duplicates are dropped because WinINet's limit is characters, and a
// repeated 12-character CIDR is a character budget spent on nothing.
func mergeBypass(first, second []string) []string {
	out := make([]string, 0, len(first)+len(second))
	seen := map[string]bool{}
	for _, list := range [][]string{first, second} {
		for _, entry := range list {
			entry = strings.TrimSpace(entry)
			if entry == "" || seen[entry] {
				continue
			}
			seen[entry] = true
			out = append(out, entry)
		}
	}
	return out
}

// Enable saves the machine's current setting and points it at Vane.
//
// The save happens first and is on disk, so a crash between the two leaves the
// previous state recoverable.
func (m *ProxyManager) Enable(extraBypass []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	current, err := m.backend.Read()
	if err != nil {
		m.status, m.lastErr = EntryError, err.Error()
		return fmt.Errorf("platform: read system proxy: %w", err)
	}
	if err := m.saveBefore(current); err != nil {
		return err
	}

	target := m.targetLocked(extraBypass)
	if err := m.backend.Write(target); err != nil {
		m.status, m.lastErr = EntryError, err.Error()
		return fmt.Errorf("platform: set system proxy: %w", err)
	}
	m.ours = &target
	m.status, m.lastErr = EntryActive, ""
	return nil
}

// Disable puts the machine's setting back the way it was, then forgets it.
//
// Only a setting that still points at Vane is put back: if the user or another
// program has changed it since, that change is theirs and overwriting it would
// be rude and possibly destructive.
func (m *ProxyManager) Disable() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	before, ok := m.loadBefore()
	if !ok {
		// Nothing was saved, so nothing was changed by Vane.
		m.status = EntryUnused
		return nil
	}

	current, err := m.backend.Read()
	if err != nil {
		m.status, m.lastErr = EntryError, err.Error()
		return fmt.Errorf("platform: read system proxy: %w", err)
	}
	if m.ours != nil && !current.Same(*m.ours) {
		// Someone else has taken it over. Leave it, and stop claiming it.
		m.ours = nil
		m.status = EntryUnused
		_ = m.clearBefore()
		return nil
	}
	if err := m.backend.Write(before); err != nil {
		m.status, m.lastErr = EntryError, err.Error()
		return fmt.Errorf("platform: restore system proxy: %w", err)
	}
	m.ours = nil
	m.status = EntryUnused
	m.lastErr = ""
	_ = m.clearBefore()
	return nil
}

// Check measures whether the system proxy still points at Vane. It is what the
// 2-second watchdog calls.
func (m *ProxyManager) Check() EntryStatus {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.ours == nil {
		m.status = EntryUnused
		return m.status
	}
	current, err := m.backend.Read()
	if err != nil {
		m.status, m.lastErr = EntryError, err.Error()
		return m.status
	}
	if current.Same(*m.ours) {
		m.status, m.lastErr = EntryActive, ""
		return m.status
	}
	// Something else changed it. This is the case worth telling the user about:
	// traffic they think is proxied is going out directly.
	m.status, m.lastErr = EntryTampered, ""
	return m.status
}

// Repair puts Vane's setting back after it was changed, without overwriting the
// saved "before" state, which still describes the machine before Vane touched it.
func (m *ProxyManager) Repair(extraBypass []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	target := m.targetLocked(extraBypass)
	if err := m.backend.Write(target); err != nil {
		m.status, m.lastErr = EntryError, err.Error()
		return fmt.Errorf("platform: repair system proxy: %w", err)
	}
	m.ours = &target
	m.status, m.lastErr = EntryActive, ""
	return nil
}

// RestoreOnStart undoes a change a previous run did not get to undo.
//
// It is called at startup, before anything else touches the proxy, so a crash
// while Vane held the setting cannot leave the machine pointed at a port nothing
// is listening on.
func (m *ProxyManager) RestoreOnStart() (restored bool, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	before, ok := m.loadBefore()
	if !ok {
		return false, nil
	}
	current, readErr := m.backend.Read()
	if readErr != nil {
		return false, fmt.Errorf("platform: read system proxy: %w", readErr)
	}
	// Only a setting that still points at Vane's port on loopback is put back. Anything else
	// is someone's deliberate change.
	if current.Enabled && serverPointsToLoopbackPort(current.Server, m.port) {
		if err := m.backend.Write(before); err != nil {
			return false, fmt.Errorf("platform: restore system proxy: %w", err)
		}
		restored = true
	}
	_ = m.clearBefore()
	return restored, nil
}

// saveBefore writes the state to disk, unless a file is already there.
func (m *ProxyManager) saveBefore(state SysProxyState) error {
	if m.dataDir == "" {
		return nil
	}
	path := filepath.Join(m.dataDir, bypassBeforeFile)
	if _, err := os.Stat(path); err == nil {
		// The first copy is the one that describes the machine before Vane, so
		// a second Enable does not overwrite it with Vane's own setting.
		return nil
	}
	if err := os.MkdirAll(m.dataDir, 0o700); err != nil {
		return fmt.Errorf("platform: create data dir: %w", err)
	}
	body, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("platform: encode proxy backup: %w", err)
	}
	body = append(body, '\n')
	if err := os.WriteFile(path, body, 0o600); err != nil {
		return fmt.Errorf("platform: write proxy backup: %w", err)
	}
	return nil
}

// loadBefore reads the saved state.
func (m *ProxyManager) loadBefore() (SysProxyState, bool) {
	if m.dataDir == "" {
		return SysProxyState{}, false
	}
	body, err := os.ReadFile(filepath.Join(m.dataDir, bypassBeforeFile))
	if err != nil {
		return SysProxyState{}, false
	}
	var state SysProxyState
	if err := json.Unmarshal(body, &state); err != nil {
		// A corrupt backup is no backup; refusing to start would be worse.
		return SysProxyState{}, false
	}
	return state, true
}

// clearBefore removes the saved state, once it has been put back.
func (m *ProxyManager) clearBefore() error {
	if m.dataDir == "" {
		return nil
	}
	err := os.Remove(filepath.Join(m.dataDir, bypassBeforeFile))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// parseServerPort pulls the port out of "host:port", for a caller that wants to
// check whether a server is Vane's.
func parseServerPort(server string) int {
	_, portStr, err := net.SplitHostPort(server)
	if err != nil {
		// A bare port, which some configurations use.
		portStr = server
	}
	port, err := strconv.Atoi(strings.TrimSpace(portStr))
	if err != nil {
		return 0
	}
	return port
}

// serverPointsToLoopbackPort reports whether a WinINet ProxyServer value contains
// an entry targeting loopback (127.0.0.1 / localhost / ::1) at the exact wantPort.
func serverPointsToLoopbackPort(server string, wantPort int) bool {
	if wantPort <= 0 {
		return false
	}
	for _, part := range strings.Split(server, ";") {
		entry := strings.TrimSpace(part)
		if entry == "" {
			continue
		}
		if _, rhs, ok := strings.Cut(entry, "="); ok {
			entry = strings.TrimSpace(rhs)
		}
		host, portStr, err := net.SplitHostPort(entry)
		if err != nil {
			continue
		}
		port, err := strconv.Atoi(strings.TrimSpace(portStr))
		if err != nil || port != wantPort {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(host)) {
		case "127.0.0.1", "localhost", "::1":
			return true
		}
	}
	return false
}
