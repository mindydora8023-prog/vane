package engine

// The controller client speaks mihomo's own REST API. Both platforms use it
// unchanged: the Windows engine is a separate process whose controller listens
// on loopback, and the Android engine is mihomo in-process, which also exposes
// the controller on loopback. Nothing above this file knows which.
//
// The client deliberately models only what Vane calls. It is not a general
// mihomo client, so it cannot drift from what the product actually needs.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ControllerTimeout is how long a controller request may take. A loopback
// controller that has not answered by then is not going to.
const ControllerTimeout = 10 * time.Second

// streamDialTimeout is how long opening a controller websocket may take.
const streamDialTimeout = 10 * time.Second

// Controller is a client for one engine's controller.
type Controller struct {
	// endpoint is host:port, without a scheme.
	endpoint string
	secret   string
	http     *http.Client
}

// NewController returns a client for the controller at endpoint.
//
// The HTTP client has no redirect following and a short timeout: a controller
// that does not answer within a few seconds is not answering, and a redirect
// from a loopback address would be a bug rather than something to follow.
func NewController(endpoint, secret string) *Controller {
	return &Controller{
		endpoint: endpoint,
		secret:   secret,
		http: &http.Client{
			Timeout: 10 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

// Endpoint is the address the client talks to.
func (c *Controller) Endpoint() string { return c.endpoint }

// errStatus is a non-2xx answer, kept so a caller can tell "not found" from
// "refused".
type errStatus struct {
	Code int
	Body string
}

func (e *errStatus) Error() string {
	if e.Body == "" {
		return fmt.Sprintf("controller: HTTP %d", e.Code)
	}
	return fmt.Sprintf("controller: HTTP %d: %s", e.Code, e.Body)
}

// IsNotFound reports whether err is a 404 from the controller.
func IsNotFound(err error) bool {
	var es *errStatus
	return errors.As(err, &es) && es.Code == http.StatusNotFound
}

// IsGatewayTimeout reports whether err is a 504 Gateway Timeout from the controller
// (mihomo returns 504 when a proxy delay test exceeds its timeout).
func IsGatewayTimeout(err error) bool {
	var es *errStatus
	return errors.As(err, &es) && es.Code == http.StatusGatewayTimeout
}

// do performs one request and decodes a JSON answer into out, if out is not nil.
func (c *Controller) do(ctx context.Context, method, path string, body any, out any) error {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("controller: encode request: %w", err)
		}
		reader = bytes.NewReader(encoded)
	}

	req, err := http.NewRequestWithContext(ctx, method, "http://"+c.endpoint+path, reader)
	if err != nil {
		return fmt.Errorf("controller: build request: %w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.secret != "" {
		req.Header.Set("Authorization", "Bearer "+c.secret)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("controller: %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// The body of a refusal carries mihomo's own reason, which is usually
		// the only thing that explains it.
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		return &errStatus{Code: resp.StatusCode, Body: strings.TrimSpace(string(msg))}
	}
	if out == nil {
		io.Copy(io.Discard, resp.Body)
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("controller: decode %s: %w", path, err)
	}
	return nil
}

// Version is mihomo's version, used as the readiness probe after a start.
type Version struct {
	Meta    bool   `json:"meta"`
	Version string `json:"version"`
}// Version asks the controller what it is. A successful answer is the only proof
// that the engine is really up: the child process may have started and then
// refused its config.
func (c *Controller) Version(ctx context.Context) (Version, error) {
	var v Version
	err := c.do(ctx, http.MethodGet, "/version", nil, &v)
	return v, err
}

// DNSAnswer is what the controller's resolver said, as far as Vane needs it.
//
// The endpoint returns the whole DNS message; only the status and the answers are read,
// because the one question Vane asks it is "what address does this name have".
type DNSAnswer struct {
	Status int `json:"Status"`
	Answer []struct {
		Name string `json:"name"`
		Type int    `json:"type"`
		TTL  int    `json:"TTL"`
		Data string `json:"data"`
	} `json:"Answer"`
}

// QueryDNS resolves a name through the engine's own resolver.
//
// It exists for the built-in tailnet's status line: the answer to "what address does this
// node have" is a MagicDNS query, and the only resolver that can answer it is the one the
// engine was configured with. Asking it through the controller is also what makes the
// answer evidence: a name that resolves here resolves for every connection the engine
// makes.
func (c *Controller) QueryDNS(ctx context.Context, name, qtype string) (DNSAnswer, error) {
	var answer DNSAnswer
	if qtype == "" {
		qtype = "A"
	}
	path := "/dns/query?name=" + url.QueryEscape(name) + "&type=" + url.QueryEscape(qtype)
	err := c.do(ctx, http.MethodGet, path, nil, &answer)
	return answer, err
}

// A returns the first IPv4 answer, or "".
func (a DNSAnswer) A() string {
	for _, record := range a.Answer {
		if record.Type == 1 && record.Data != "" {
			return record.Data
		}
	}
	return ""
}

// ProxyDelayHistory is one delay entry recorded by mihomo for a proxy or URL.
type ProxyDelayHistory struct {
	Time  time.Time `json:"time"`
	Delay int       `json:"delay"`
}

// ProxyExtra holds per-target-URL healthcheck state from mihomo's `extra` map.
type ProxyExtra struct {
	Alive   bool                `json:"alive"`
	History []ProxyDelayHistory `json:"history,omitempty"`
}

// Proxy is one entry in mihomo's proxy table: a node, a group, or the built-in
// DIRECT/REJECT.
type Proxy struct {
	Name    string                `json:"name"`
	Type    string                `json:"type"`
	Alive   bool                  `json:"alive"`
	Now     string                `json:"now,omitempty"`
	All     []string              `json:"all,omitempty"`
	History []ProxyDelayHistory   `json:"history,omitempty"`
	Extra   map[string]ProxyExtra `json:"extra,omitempty"`
	// UDP reports whether the node carries UDP, which is what decides if a
	// quarantined group's QUIC traffic can go anywhere at all.
	UDP bool `json:"udp"`
}

// LatestDelayEntry returns the most recent delay record for targetURL (from
// mihomo's per-URL `extra` map when present, falling back to `history`).
func (p Proxy) LatestDelayEntry(targetURL string) (ProxyDelayHistory, bool) {
	if targetURL != "" {
		if ex, ok := p.Extra[targetURL]; ok && len(ex.History) > 0 {
			return ex.History[len(ex.History)-1], true
		}
	}
	if len(p.History) > 0 {
		return p.History[len(p.History)-1], true
	}
	return ProxyDelayHistory{}, false
}

// LatestDelay returns the most recent delay in milliseconds for targetURL and
// whether any measurement exists.
func (p Proxy) LatestDelay(targetURL string) (delay int, tested bool) {
	entry, ok := p.LatestDelayEntry(targetURL)
	if !ok {
		return 0, false
	}
	return entry.Delay, true
}

// Proxies is the whole proxy table.
type Proxies map[string]Proxy

// GetProxies reads the proxy table.
func (c *Controller) GetProxies(ctx context.Context) (Proxies, error) {
	var body struct {
		Proxies Proxies `json:"proxies"`
	}
	if err := c.do(ctx, http.MethodGet, "/proxies", nil, &body); err != nil {
		return nil, err
	}
	return body.Proxies, nil
}

// GetAllProxies reads /proxies and merges in provider-backed nodes from
// /providers/proxies (which mihomo omits from top-level /proxies). Top-level
// groups and builtins take precedence on name collisions, and a failure on
// /providers/proxies degrades gracefully to the /proxies response.
func (c *Controller) GetAllProxies(ctx context.Context) (Proxies, error) {
	proxies, err := c.GetProxies(ctx)
	if err != nil {
		return nil, err
	}
	if proxies == nil {
		proxies = Proxies{}
	}
	var body struct {
		Providers map[string]struct {
			Proxies []Proxy `json:"proxies"`
		} `json:"providers"`
	}
	if err := c.do(ctx, http.MethodGet, "/providers/proxies", nil, &body); err != nil {
		return proxies, nil
	}
	for _, prov := range body.Providers {
		for _, node := range prov.Proxies {
			if node.Name == "" {
				continue
			}
			if _, exists := proxies[node.Name]; !exists {
				proxies[node.Name] = node
			}
		}
	}
	return proxies, nil
}

// ProviderProxies maps a provider name (the staged file's stem) to the node
// names it currently holds, after any override suffix. This is the authoritative
// "which nodes exist" view for a provider: the flat /proxies table does not
// always expose provider nodes as top-level entries.
type ProviderProxies map[string][]string

// GetProviderProxies reads the per-provider node lists.
func (c *Controller) GetProviderProxies(ctx context.Context) (ProviderProxies, error) {
	var body struct {
		Providers map[string]struct {
			Proxies []struct {
				Name string `json:"name"`
			} `json:"proxies"`
		} `json:"providers"`
	}
	if err := c.do(ctx, http.MethodGet, "/providers/proxies", nil, &body); err != nil {
		return nil, err
	}
	out := ProviderProxies{}
	for name, p := range body.Providers {
		names := make([]string, 0, len(p.Proxies))
		for _, node := range p.Proxies {
			if node.Name != "" {
				names = append(names, node.Name)
			}
		}
		out[name] = names
	}
	return out, nil
}

// GetProxy reads one entry.
func (c *Controller) GetProxy(ctx context.Context, name string) (Proxy, error) {
	var p Proxy
	err := c.do(ctx, http.MethodGet, "/proxies/"+url.PathEscape(name), nil, &p)
	return p, err
}

// SelectProxy points a selector at one of its members, or at DIRECT. This is
// what a manual node choice does, and it needs no reload.
func (c *Controller) SelectProxy(ctx context.Context, group, name string) error {
	return c.do(ctx, http.MethodPut, "/proxies/"+url.PathEscape(group),
		map[string]string{"name": name}, nil)
}

// DelayResult is one delay measurement.
type DelayResult struct {
	Delay int `json:"delay"`
	// MeanDelay is mihomo's average when it ran several probes.
	MeanDelay int `json:"meanDelay,omitempty"`
}

// TestDelay measures one node's delay on one URL.
//
// expectedStatus is passed through because some sites answer 403 to a place
// they do not serve and 401 to any other, so a working node reads as broken
// unless the test is told which answer means success.
func (c *Controller) TestDelay(ctx context.Context, name, testURL string, timeout time.Duration, expectedStatus string) (DelayResult, error) {
	ms := int(timeout / time.Millisecond)
	if ms <= 0 {
		ms = 5000
	}
	path := "/proxies/" + url.PathEscape(name) + "/delay?url=" + url.QueryEscape(testURL) +
		"&timeout=" + strconv.Itoa(ms)
	if expectedStatus != "" {
		path += "&expected=" + url.QueryEscape(expectedStatus)
	}
	var res DelayResult
	err := c.do(ctx, http.MethodGet, path, nil, &res)
	return res, err
}

// TestGroupDelay measures every node in a mihomo proxy group concurrently on one URL
// via /group/{group}/delay, returning nodeName -> delayMs for nodes matching expectedStatus.
//
// Unlike /proxies/{name}/delay (which omits proxy-provider leaf nodes and returns 404 for them),
// /group/{group}/delay resolves provider-backed groups, honours unified-delay, and updates
// mihomo's internal delay history and url-test selection.
func (c *Controller) TestGroupDelay(ctx context.Context, group, testURL string, timeout time.Duration, expectedStatus string) (map[string]int, error) {
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	ms := int(timeout / time.Millisecond)
	if ms <= 0 {
		ms = 5000
	}
	path := "/group/" + url.PathEscape(group) + "/delay?url=" + url.QueryEscape(testURL) +
		"&timeout=" + strconv.Itoa(ms)
	if expectedStatus != "" {
		path += "&expected=" + url.QueryEscape(expectedStatus)
	}

	reqCtx, cancel := context.WithTimeout(ctx, timeout+15*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, "http://"+c.endpoint+path, nil)
	if err != nil {
		return nil, fmt.Errorf("controller: build request: %w", err)
	}
	if c.secret != "" {
		req.Header.Set("Authorization", "Bearer "+c.secret)
	}

	// Copy the client without its 10s Timeout so a group probe with a longer timeout is
	// governed cleanly by reqCtx rather than truncated by c.http.Timeout.
	client := *c.http
	client.Timeout = 0

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("controller: GET %s: %w", path, err)
	}
	defer resp.Body.Close()

	// mihomo returns 504 (or 503) when zero nodes in the group succeeded within timeout.
	if resp.StatusCode == http.StatusGatewayTimeout || resp.StatusCode == http.StatusServiceUnavailable {
		_, _ = io.Copy(io.Discard, resp.Body)
		return map[string]int{}, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		return nil, &errStatus{Code: resp.StatusCode, Body: strings.TrimSpace(string(msg))}
	}

	var delays map[string]int
	if err := json.NewDecoder(resp.Body).Decode(&delays); err != nil {
		return nil, fmt.Errorf("controller: decode %s: %w", path, err)
	}
	if delays == nil {
		delays = map[string]int{}
	}
	return delays, nil
}

// ReloadConfig reloads the engine from a config file path, which must be the
// path the engine already knows. mihomo also accepts a body, but a path keeps
// the file the engine reads and the file Vane wrote identical.
func (c *Controller) ReloadConfig(ctx context.Context, path string) error {
	return c.do(ctx, http.MethodPut, "/configs?force=true",
		map[string]string{"path": path}, nil)
}

// ReloadConfigBytes reloads the engine from config bytes. Used where the engine
// has no file of its own, as on Android.
func (c *Controller) ReloadConfigBytes(ctx context.Context, payload []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, "http://"+c.endpoint+"/configs?force=true",
		bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("controller: build reload: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if c.secret != "" {
		req.Header.Set("Authorization", "Bearer "+c.secret)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("controller: reload: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		return &errStatus{Code: resp.StatusCode, Body: strings.TrimSpace(string(msg))}
	}
	return nil
}

// ProxyMode is the engine's mode. It is a distinct type from Mode, which says
// how the engine receives traffic: one is what mihomo does with a rule, the
// other is how the machine gets traffic into mihomo.
type ProxyMode = string

// Constants for the three modes, as mihomo spells them.
const (
	ProxyModeRule   ProxyMode = "rule"
	ProxyModeGlobal ProxyMode = "global"
	ProxyModeDirect ProxyMode = "direct"
)

// SetMode switches the engine's mode without a reload, so open connections
// survive the switch.
func (c *Controller) SetMode(ctx context.Context, mode ProxyMode) error {
	return c.do(ctx, http.MethodPatch, "/configs", map[string]string{"mode": mode}, nil)
}

// ReloadProxyProvider asks the engine to re-read one provider's file after Vane
// replaced it, which is how a subscription refresh takes effect without
// restarting the engine or closing connections.
func (c *Controller) ReloadProxyProvider(ctx context.Context, name string) error {
	return c.do(ctx, http.MethodPut, "/providers/proxies/"+url.PathEscape(name), nil, nil)
}

// ReloadRuleProvider is the same for a rule provider.
func (c *Controller) ReloadRuleProvider(ctx context.Context, name string) error {
	return c.do(ctx, http.MethodPut, "/providers/rules/"+url.PathEscape(name), nil, nil)
}

// Connection is one live connection, as the UI lists it.
type Connection struct {
	ID       string `json:"id"`
	Upload   int64  `json:"upload"`
	Download int64  `json:"download"`
	Start    string `json:"start"`
	Chains   []string `json:"chains"`
	Rule     string `json:"rule"`
	RulePayload string `json:"rulePayload"`
	Metadata struct {
		Network    string `json:"network"`
		Type       string `json:"type"`
		SourceIP   string `json:"sourceIP"`
		DestinationIP string `json:"destinationIP"`
		SourcePort string `json:"sourcePort"`
		DestinationPort string `json:"destinationPort"`
		Host       string `json:"host"`
		DNSMode    string `json:"dnsMode"`
		ProcessPath string `json:"processPath"`
		// Process is the app that opened the connection. On Windows mihomo
		// fills it; on Android it comes from the package-name resolver.
		Process string `json:"process"`
	} `json:"metadata"`
}

// Connections is the live connection list.
type Connections struct {
	DownloadTotal int64        `json:"downloadTotal"`
	UploadTotal   int64        `json:"uploadTotal"`
	Connections   []Connection `json:"connections"`
}

// GetConnections reads the live connections.
func (c *Controller) GetConnections(ctx context.Context) (Connections, error) {
	var body Connections
	if err := c.do(ctx, http.MethodGet, "/connections", nil, &body); err != nil {
		return Connections{}, err
	}
	if body.Connections == nil {
		body.Connections = []Connection{}
	}
	return body, nil
}

// CloseConnection ends one connection.
func (c *Controller) CloseConnection(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/connections/"+url.PathEscape(id), nil, nil)
}

// CloseAllConnections ends every connection.
func (c *Controller) CloseAllConnections(ctx context.Context) error {
	return c.do(ctx, http.MethodDelete, "/connections", nil, nil)
}

// FlushFakeIP empties the fake-IP pool's persisted mapping. Existing connections are
// untouched; new lookups simply get fresh answers.
func (c *Controller) FlushFakeIP(ctx context.Context) error {
	return c.do(ctx, http.MethodPost, "/cache/fakeip/flush", nil, nil)
}

// FlushDNS empties the resolver's answer cache.
func (c *Controller) FlushDNS(ctx context.Context) error {
	return c.do(ctx, http.MethodPost, "/cache/dns/flush", nil, nil)
}

// Traffic is one sample from the traffic stream.
type Traffic struct {
	Up   int64 `json:"up"`
	Down int64 `json:"down"`
	// UpTotal and DownTotal are cumulative for this engine run.
	UpTotal   int64 `json:"upTotal"`
	DownTotal int64 `json:"downTotal"`
}

// Memory is one sample from the memory stream.
type Memory struct {
	Inuse   uint64 `json:"inuse"`
	OSLimit uint64 `json:"oslimit"`
}

// LogEntry is one line from the log stream.
type LogEntry struct {
	Type    string `json:"type"`
	Payload string `json:"payload"`
}

// StreamFunc receives one decoded JSON object from a stream.
type StreamFunc func(payload json.RawMessage) error

// stream reads a websocket stream, decoding each message and passing it on.
// It is used for traffic, memory and logs, which differ only in what they carry.
func (c *Controller) stream(ctx context.Context, path string, fn StreamFunc) error {
	wsURL := "ws://" + c.endpoint + path
	if c.secret != "" {
		sep := "?"
		if strings.Contains(path, "?") {
			sep = "&"
		}
		wsURL += sep + "token=" + url.QueryEscape(c.secret)
	}
	return dialStream(ctx, wsURL, c.secret, fn)
}

// StreamTraffic follows the engine's traffic samples, one per second.
func (c *Controller) StreamTraffic(ctx context.Context, fn StreamFunc) error {
	return c.stream(ctx, "/traffic", fn)
}

// StreamMemory follows the engine's memory samples.
func (c *Controller) StreamMemory(ctx context.Context, fn StreamFunc) error {
	return c.stream(ctx, "/memory", fn)
}

// StreamLogs follows the engine's log lines at the given level.
func (c *Controller) StreamLogs(ctx context.Context, level string, fn StreamFunc) error {
	if level == "" {
		level = "info"
	}
	return c.stream(ctx, "/logs?level="+url.QueryEscape(level), fn)
}

// PickFreeLoopbackAddr asks the operating system for a free loopback port and
// returns it as host:port.
//
// Both Vane's own API and the engine's controller are given a port this way, so
// nothing has to guess a number and two runs can never collide. The listener is
// closed before the address is returned; the window in which another process
// could take the port is small and the alternative, a fixed port, is worse.
func PickFreeLoopbackAddr() (string, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", fmt.Errorf("engine: pick a loopback port: %w", err)
	}
	addr := listener.Addr().String()
	if err := listener.Close(); err != nil {
		return "", fmt.Errorf("engine: release the loopback port: %w", err)
	}
	return addr, nil
}

// WaitForController polls the controller until it answers or the deadline
// passes. It is how a start is confirmed, and how a reload is confirmed to have
// been applied.
func (c *Controller) WaitForController(ctx context.Context, timeout time.Duration) (Version, error) {
	deadline := time.Now().Add(timeout)
	var lastErr error
	for {
		probe, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
		v, err := c.Version(probe)
		cancel()
		if err == nil {
			return v, nil
		}
		lastErr = err
		if time.Now().After(deadline) {
			return Version{}, fmt.Errorf("engine: the controller did not answer within %s: %w", timeout, lastErr)
		}
		select {
		case <-ctx.Done():
			return Version{}, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}
