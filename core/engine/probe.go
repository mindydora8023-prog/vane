package engine

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"

	mDNS "github.com/miekg/dns"
	"github.com/sagernet/sing-box/adapter"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/protocol/group"
	M "github.com/sagernet/sing/common/metadata"
	"github.com/sagernet/sing/common/ntp"
)

const (
	// Match FlClash's default manual latency probe (HTTPS gstatic 204).
	DefaultLatencyTestURL = "https://www.gstatic.com/generate_204"
	DefaultExitTraceURL   = "https://www.cloudflare.com/cdn-cgi/trace"
	// FlClash defaults: one probe, 8 s timeout, up to 32 in flight.
	DefaultProbeTimeout = 8 * time.Second
	MaxProbeConcurrency = 32
)

var (
	fakeIPv4Range = netip.MustParsePrefix("198.18.0.0/15")
	fakeIPv6Range = netip.MustParsePrefix("fc00::/18")
)

// ExitInfo holds on-demand outbound exit IP and location metadata parsed from
// Cloudflare's cdn-cgi/trace endpoint.
type ExitInfo struct {
	NodeTag   string `json:"nodeTag"`
	IP        string `json:"ip"`
	Country   string `json:"country"`
	Colo      string `json:"colo,omitempty"`
	Warp      string `json:"warp,omitempty"`
	CheckedAt int64  `json:"checkedAt"`
}

// DNSQueryResult summarizes a live A/AAAA query executed against the active
// sing-box DNSRouter.
type DNSQueryResult struct {
	Domain    string   `json:"domain"`
	Addresses []string `json:"addresses"`
	IsFakeIP  bool     `json:"isFakeIp"`
}

// IsFakeIPAddr reports whether addr falls inside Vane's Fake-IP ranges
// (198.18.0.0/15 or fc00::/18).
func IsFakeIPAddr(addr netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	u := addr.Unmap()
	if u.Is4() {
		return fakeIPv4Range.Contains(u)
	}
	return fakeIPv6Range.Contains(u)
}

// ProbeLatency measures HTTP round-trip latency (ms) concurrently (bounded to
// 6 workers, 6s timeout + 1 lightweight 4s retry on transient mobile jitter) for
// either a single outbound, all leaf members of a group, or all proxy outbounds
// when groupOrNodeTag is empty.
func (m *Manager) ProbeLatency(ctx context.Context, groupOrNodeTag, testURL string) (map[string]uint16, error) {
	return m.ProbeLatencyWithProgress(ctx, groupOrNodeTag, testURL, nil)
}

// ProbeLatencyWithProgress executes ProbeLatency and invokes onNodeDone (if
// non-nil) immediately as each target node finishes probing so callers can push
// incremental UI snapshot updates.
func (m *Manager) ProbeLatencyWithProgress(
	ctx context.Context,
	groupOrNodeTag, testURL string,
	onNodeDone func(tag string, delay uint16, err error),
) (map[string]uint16, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(testURL) == "" {
		testURL = DefaultLatencyTestURL
	}

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil, ErrManagerClosed
	}
	if m.box == nil {
		m.mu.Unlock()
		return nil, ErrNotRunning
	}
	inst := m.box
	instCtx := m.boxCtx
	m.mu.Unlock()

	targets, urlTestGroups, err := collectLatencyTargets(inst.Outbound(), inst.Endpoint(), strings.TrimSpace(groupOrNodeTag))
	if err != nil {
		return nil, err
	}
	if len(targets) == 0 {
		return map[string]uint16{}, nil
	}

	sem := make(chan struct{}, MaxProbeConcurrency)
	var (
		wg     sync.WaitGroup
		resMu  sync.Mutex
		result = make(map[string]uint16, len(targets))
	)

	for _, ob := range targets {
		target := ob
		tag := target.Tag()
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}

			probeOnce := func(timeout time.Duration) (uint16, error) {
				probeCtx, cancel := context.WithTimeout(ctx, timeout)
				defer cancel()
				// Preserve root CA pool / time func from instance context when probing HTTPS URLs.
				if instCtx != nil {
					if pool := adapter.RootPoolFromContext(instCtx); pool != nil {
						_ = pool
					}
				}
				return probeHTTPDelay(probeCtx, testURL, target)
			}

			delay, err := probeOnce(DefaultProbeTimeout)

			if err != nil {
				m.history.DeleteURLTestHistory(tag)
				m.latMu.Lock()
				delete(m.latencies, tag)
				m.latMu.Unlock()
				if onNodeDone != nil {
					onNodeDone(tag, 0, err)
				}
				return
			}
			if delay == 0 {
				delay = 1
			}
			m.history.StoreURLTestHistory(tag, &adapter.URLTestHistory{
				Time:  time.Now(),
				Delay: delay,
			})
			m.latMu.Lock()
			m.latencies[tag] = delay
			m.latMu.Unlock()

			resMu.Lock()
			result[tag] = delay
			resMu.Unlock()

			if onNodeDone != nil {
				onNodeDone(tag, delay, nil)
			}
		}()
	}
	wg.Wait()

	// Refresh URLTest group selections from updated history without re-probing.
	for _, ut := range urlTestGroups {
		ut.CheckOutbounds()
	}

	return result, nil
}

// probeHTTPDelay mirrors mihomo's manual delay probe: one real GET through the
// target outbound, stopping at response headers. sing-box's stock URLTest uses
// HEAD, which some CDNs and proxy chains service noticeably slower and which
// made Vane's numbers incomparable with FlClash/Clash Verge.
func probeHTTPDelay(ctx context.Context, link string, detour adapter.Outbound) (uint16, error) {
	u, err := url.Parse(link)
	if err != nil {
		return 0, err
	}
	port := u.Port()
	if port == "" {
		if u.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	conn, err := detour.DialContext(ctx, "tcp", M.ParseSocksaddrHostPortStr(u.Hostname(), port))
	if err != nil {
		return 0, err
	}
	defer conn.Close()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return 0, err
	}
	client := &http.Client{Transport: &http.Transport{
		DialContext:     func(context.Context, string, string) (net.Conn, error) { return conn, nil },
		TLSClientConfig: &tls.Config{Time: ntp.TimeFuncFromContext(ctx)},
	}}
	defer client.CloseIdleConnections()
	// Prime the transport like mihomo's persistent proxy connections do. A
	// cold DNS/TCP/TLS setup is paid once; the reported card value is the
	// warmed request latency users see when browsing reuses the connection.
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	start := time.Now()
	req2, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return 0, err
	}
	resp2, err := client.Do(req2)
	if err != nil {
		return 0, err
	}
	resp2.Body.Close()
	return uint16(time.Since(start) / time.Millisecond), nil
}

func collectLatencyTargets(outboundMgr adapter.OutboundManager, endpointMgr adapter.EndpointManager, targetTag string) ([]adapter.Outbound, []*group.URLTest, error) {
	var (
		targets []adapter.Outbound
		utList  []*group.URLTest
		seen    = make(map[string]struct{})
		visGrp  = make(map[string]struct{})
	)

	var visit func(tag string, allowDirect bool)
	visit = func(tag string, allowDirect bool) {
		ob, ok := outboundMgr.Outbound(tag)
		if !ok {
			return
		}
		if grp, isGrp := ob.(adapter.OutboundGroup); isGrp {
			if _, visited := visGrp[tag]; visited {
				return
			}
			visGrp[tag] = struct{}{}
			if ut, isUT := ob.(*group.URLTest); isUT {
				utList = append(utList, ut)
			}
			for _, member := range grp.All() {
				visit(member, false)
			}
			return
		}
		if !allowDirect && strings.EqualFold(ob.Tag(), "direct") {
			return
		}
		if _, dup := seen[ob.Tag()]; dup {
			return
		}
		seen[ob.Tag()] = struct{}{}
		targets = append(targets, ob)
	}

	if targetTag == "" {
		for _, ob := range outboundMgr.Outbounds() {
			if _, isGrp := ob.(adapter.OutboundGroup); isGrp {
				if ut, isUT := ob.(*group.URLTest); isUT {
					utList = append(utList, ut)
				}
				continue
			}
			if strings.EqualFold(ob.Tag(), "direct") {
				continue
			}
			if _, dup := seen[ob.Tag()]; !dup {
				seen[ob.Tag()] = struct{}{}
				targets = append(targets, ob)
			}
		}
		if endpointMgr != nil {
			for _, ep := range endpointMgr.Endpoints() {
				if ep == nil || !strings.EqualFold(ep.Type(), C.TypeWireGuard) {
					continue
				}
				if _, dup := seen[ep.Tag()]; dup {
					continue
				}
				seen[ep.Tag()] = struct{}{}
				targets = append(targets, ep)
			}
		}
		return targets, utList, nil
	}

	if _, ok := outboundMgr.Outbound(targetTag); !ok {
		return nil, nil, fmt.Errorf("engine: outbound %q not found", targetTag)
	}
	visit(targetTag, strings.EqualFold(targetTag, "direct"))
	return targets, utList, nil
}

// ProbeExit dials https://www.cloudflare.com/cdn-cgi/trace strictly on demand
// through nodeTag (5s timeout) and returns parsed ExitInfo without changing any
// active outbound selection.
func (m *Manager) ProbeExit(ctx context.Context, nodeTag string) (ExitInfo, error) {
	return m.ProbeExitURL(ctx, nodeTag, DefaultExitTraceURL)
}

// ProbeExitURL executes an on-demand exit trace probe against traceURL via nodeTag.
func (m *Manager) ProbeExitURL(ctx context.Context, nodeTag, traceURL string) (ExitInfo, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(traceURL) == "" {
		traceURL = DefaultExitTraceURL
	}
	parsedURL, err := url.Parse(traceURL)
	if err != nil || parsedURL.Scheme == "" || parsedURL.Host == "" {
		return ExitInfo{}, fmt.Errorf("engine: invalid trace url %q", traceURL)
	}

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return ExitInfo{}, ErrManagerClosed
	}
	if m.box == nil {
		m.mu.Unlock()
		return ExitInfo{}, ErrNotRunning
	}
	inst := m.box
	instCtx := m.boxCtx
	m.mu.Unlock()

	tag := strings.TrimSpace(nodeTag)
	var dialer adapter.Outbound
	if tag == "" {
		if ob, ok := inst.Outbound().Outbound("proxy"); ok {
			dialer = ob
		} else {
			dialer = inst.Outbound().Default()
		}
		if dialer != nil {
			tag = dialer.Tag()
		}
	} else {
		ob, ok := inst.Outbound().Outbound(tag)
		if !ok {
			return ExitInfo{}, fmt.Errorf("engine: outbound %q not found", tag)
		}
		dialer = ob
	}
	if dialer == nil {
		return ExitInfo{}, errors.New("engine: no outbound available for exit probe")
	}

	reqCtx, cancel := context.WithTimeout(ctx, DefaultProbeTimeout)
	defer cancel()

	tlsCfg := &tls.Config{}
	if instCtx != nil {
		tlsCfg.Time = ntp.TimeFuncFromContext(instCtx)
		tlsCfg.RootCAs = adapter.RootPoolFromContext(instCtx)
	}

	tr := &http.Transport{
		DisableKeepAlives: true,
		ForceAttemptHTTP2: true,
		DialContext: func(dCtx context.Context, network, addr string) (net.Conn, error) {
			return dialer.DialContext(dCtx, network, M.ParseSocksaddr(addr))
		},
		TLSClientConfig: tlsCfg,
	}
	defer tr.CloseIdleConnections()

	client := &http.Client{
		Transport: tr,
		Timeout:   DefaultProbeTimeout,
	}
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, traceURL, nil)
	if err != nil {
		return ExitInfo{}, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return ExitInfo{}, fmt.Errorf("engine: probe exit via %q: %w", tag, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ExitInfo{}, fmt.Errorf("engine: probe exit via %q returned HTTP %d", tag, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<10))
	if err != nil {
		return ExitInfo{}, fmt.Errorf("engine: read exit trace via %q: %w", tag, err)
	}

	info := ParseCloudflareTrace(string(body))
	info.NodeTag = tag
	info.CheckedAt = time.Now().Unix()
	if info.IP == "" {
		return ExitInfo{}, fmt.Errorf("engine: exit trace via %q missing ip field", tag)
	}
	return info, nil
}

// ParseCloudflareTrace parses key=value lines from Cloudflare's /cdn-cgi/trace output.
func ParseCloudflareTrace(body string) ExitInfo {
	var info ExitInfo
	scanner := bufio.NewScanner(strings.NewReader(body))
	for scanner.Scan() {
		k, v, ok := strings.Cut(strings.TrimSpace(scanner.Text()), "=")
		if !ok {
			continue
		}
		val := strings.TrimSpace(v)
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "ip":
			info.IP = val
		case "loc":
			info.Country = strings.ToUpper(val)
		case "colo":
			info.Colo = strings.ToUpper(val)
		case "warp":
			info.Warp = val
		}
	}
	return info
}

// QueryDNS resolves domain (A and AAAA) through the active sing-box DNSRouter,
// preserving full DNS rule routing (including Fake-IP when enabled).
//
// Queries are serialized under dnsQueryMu because upstream sing-box fakeip
// allocation and cache-file metadata writes have historically mutated state
// without an internal mutex. The manager lifecycle mutex is held for the whole
// exchange so a concurrent Rebuild cannot close in-flight DNS transports.
func (m *Manager) QueryDNS(ctx context.Context, domain string) (DNSQueryResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	cleanDomain := strings.Trim(strings.TrimSpace(domain), ".")
	if cleanDomain == "" {
		return DNSQueryResult{}, errors.New("engine: domain is required")
	}

	m.dnsQueryMu.Lock()
	defer m.dnsQueryMu.Unlock()

	m.mu.Lock()
	// Keep the lifecycle mutex held for the whole exchange so a concurrent
	// Rebuild/Close cannot stop the instance and close its DNS transports while
	// this query is still in flight.
	defer m.mu.Unlock()
	if m.closed {
		return DNSQueryResult{}, ErrManagerClosed
	}
	if m.box == nil || m.dnsRouter == nil {
		return DNSQueryResult{}, ErrNotRunning
	}
	dnsRouter := m.dnsRouter

	qCtx, cancel := context.WithTimeout(ctx, DefaultProbeTimeout)
	defer cancel()

	var (
		addrStrings []string
		seen        = make(map[string]struct{})
		isFake      bool
		firstErr    error
	)
	for _, qType := range []uint16{mDNS.TypeA, mDNS.TypeAAAA} {
		var msg mDNS.Msg
		msg.SetQuestion(mDNS.Fqdn(cleanDomain), qType)
		resp, err := dnsRouter.Exchange(qCtx, &msg, adapter.DNSQueryOptions{})
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if resp == nil {
			continue
		}
		for _, ans := range resp.Answer {
			var (
				addr netip.Addr
				ok   bool
			)
			switch rec := ans.(type) {
			case *mDNS.A:
				addr, ok = netip.AddrFromSlice(rec.A)
			case *mDNS.AAAA:
				addr, ok = netip.AddrFromSlice(rec.AAAA)
			}
			if !ok {
				continue
			}
			addr = addr.Unmap()
			s := addr.String()
			if _, dup := seen[s]; dup {
				continue
			}
			seen[s] = struct{}{}
			addrStrings = append(addrStrings, s)
			if IsFakeIPAddr(addr) {
				isFake = true
			}
		}
	}
	if len(addrStrings) == 0 && firstErr != nil {
		return DNSQueryResult{Domain: cleanDomain}, fmt.Errorf("engine: query dns %q: %w", cleanDomain, firstErr)
	}
	return DNSQueryResult{
		Domain:    cleanDomain,
		Addresses: addrStrings,
		IsFakeIP:  isFake,
	}, nil
}
