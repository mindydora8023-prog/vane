// Package provider turns a subscription URL, a picked file or a pile of pasted
// node links into one local YAML file that mihomo reads as a proxy provider.
//
// The division of labour is deliberate. Vane downloads, parses the
// Subscription-Userinfo header, notices whether the config brings its own
// routing, and keeps a local copy. It does **not** parse proxy protocols:
// vmess, vless, hysteria2, tuic, wireguard and the rest are mihomo's job, and
// reimplementing them here would be a second, worse copy of a large and
// fast-moving surface. mihomo's provider loader already falls back to its
// own URI converter (`convert.ConvertsV2Ray`) when a file is not a Clash
// config, which is exactly the file Vane writes for pasted links.
package provider

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

// MaxDownloadBytes caps a subscription download. A config larger than this is
// not a config; refusing keeps a hostile or broken URL from filling the disk.
const MaxDownloadBytes = 20 << 20

// userAgent is what subscription servers expect. Several serve the Clash YAML
// only when they recognise it.
const userAgent = "clash.meta"

// Usage is the Subscription-Userinfo header, which most subscription servers
// send: bytes used, bytes allowed and when it expires.
type Usage struct {
	Upload   int64 `json:"upload"`
	Download int64 `json:"download"`
	Total    int64 `json:"total"`
	// Expire is the expiry time. Zero means the header said nothing.
	Expire time.Time `json:"expire,omitempty"`
}

// Used is bytes up and down so far.
func (u Usage) Used() int64 { return u.Upload + u.Download }

// Remaining is bytes left, or -1 when the server did not say how many there
// were.
func (u Usage) Remaining() int64 {
	if u.Total <= 0 {
		return -1
	}
	left := u.Total - u.Used()
	if left < 0 {
		return 0
	}
	return left
}

// ParseUserinfo reads a Subscription-Userinfo header value, e.g.
//
//	upload=123; download=456; total=1000; expire=1767225600
//
// Unknown keys and unparseable numbers are skipped rather than failing the
// whole header: a subscription that sends one odd field is still usable.
func ParseUserinfo(header string) Usage {
	var u Usage
	for _, part := range strings.Split(header, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		key, value, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		value = strings.TrimSpace(value)
		n, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			continue
		}
		switch key {
		case "upload":
			u.Upload = n
		case "download":
			u.Download = n
		case "total":
			u.Total = n
		case "expire":
			if n > 0 {
				u.Expire = time.Unix(n, 0)
			}
		}
	}
	return u
}

// Result is what fetching a provider produced.
type Result struct {
	// Usage is from the response header, when there was one.
	Usage Usage
	// NodeCount is how many nodes the file appears to hold. For a Clash config
	// it is the length of `proxies`; for a link list it is the number of
	// usable lines.
	NodeCount int
	// HasImportedRouting is true when the file is a complete config with its
	// own proxy groups and rules, which the user may choose to use whole.
	HasImportedRouting bool
	// ImportedGroupNames are that config's proxy group names.
	ImportedGroupNames []string
	// FileName is the local file the nodes were written to.
	FileName string
}

// linkSchemes are the URI schemes a pasted node link can use. Vane only needs
// to recognise them to count lines and to know a file is a link list; the
// parsing is mihomo's.
var linkSchemes = []string{
	"vmess://", "vless://", "ss://", "ssr://", "trojan://",
	"hysteria://", "hysteria2://", "hy2://", "tuic://",
	"wireguard://", "wg://", "anytls://", "snell://", "mieru://",
	"socks5://", "http://", "https://",
}

// IsLinkList reports whether body is a list of node links, possibly base64-
// encoded, rather than a Clash config.
//
// A base64 subscription decodes to text starting with a scheme, so the check is
// the same after decoding. This deliberately answers a yes/no question and
// stops there: it does not try to turn the links into nodes.
func IsLinkList(body []byte) bool {
	if looksLikeLinkList(body) {
		return true
	}
	if decoded, ok := decodeBase64(body); ok {
		return looksLikeLinkList(decoded)
	}
	return false
}

func looksLikeLinkList(body []byte) bool {
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		for _, scheme := range linkSchemes {
			if strings.HasPrefix(strings.ToLower(line), scheme) {
				return true
			}
		}
		// The first non-empty, non-comment line was not a link. A config's
		// first line is usually "mixed-port:" or "proxies:", so this settles
		// it without scanning a 20 MB file.
		return false
	}
	return false
}

// decodeBase64 decodes a subscription that arrives base64-encoded, tolerating
// the missing padding and line breaks subscriptions often have.
func decodeBase64(body []byte) ([]byte, bool) {
	cleaned := bytes.Map(func(r rune) rune {
		switch r {
		case '\n', '\r', ' ', '\t':
			return -1
		}
		return r
	}, body)
	for _, enc := range []*base64.Encoding{
		base64.StdEncoding, base64.RawStdEncoding,
		base64.URLEncoding, base64.RawURLEncoding,
	} {
		if decoded, err := enc.DecodeString(string(cleaned)); err == nil && len(decoded) > 0 {
			return decoded, true
		}
	}
	return nil, false
}

// clashConfig is the part of a Clash config Vane looks at. Everything else is
// passed through to mihomo untouched, which is the point: a complete config
// keeps working if Vane only reads it.
type clashConfig struct {
	Proxies     []map[string]any `yaml:"proxies"`
	ProxyGroups []struct {
		Name string `yaml:"name"`
		Type string `yaml:"type"`
	} `yaml:"proxy-groups"`
	Rules []string `yaml:"rules"`
	// Sub-rule sets and the rule providers they use, which a config's own
	// routing depends on.
	SubRules []map[string]any `yaml:"sub-rules"`
}

// Inspect reads a downloaded body and says what it is. It is used both when
// adding a provider and after a refresh, so the UI can tell whether "use its
// routing" is on offer.
func Inspect(body []byte) (Result, error) {
	var res Result

	var cfg clashConfig
	if err := yaml.Unmarshal(body, &cfg); err == nil && (len(cfg.Proxies) > 0 || len(cfg.ProxyGroups) > 0) {
		res.NodeCount = len(cfg.Proxies)
		res.HasImportedRouting = len(cfg.ProxyGroups) > 0 && len(cfg.Rules) > 0
		for _, g := range cfg.ProxyGroups {
			if g.Name != "" {
				res.ImportedGroupNames = append(res.ImportedGroupNames, g.Name)
			}
		}
		return res, nil
	}

	if IsLinkList(body) {
		decoded := body
		if !looksLikeLinkList(body) {
			if d, ok := decodeBase64(body); ok {
				decoded = d
			}
		}
		res.NodeCount = countLinks(decoded)
		if res.NodeCount == 0 {
			return res, errors.New("provider: the link list holds no usable node")
		}
		return res, nil
	}

	return res, errors.New("provider: the download is neither a Clash config nor a list of node links")
}

// MaxImportBytes caps a local file import. A node file larger than this is not
// one the sync snapshot should carry byte for byte, and it matches the size the
// sync payload is allowed to hold.
const MaxImportBytes = 1 << 20

// importExtensions are the file types a local import accepts.
var importExtensions = map[string]bool{".yaml": true, ".yml": true, ".txt": true}

// ImportFile validates a picked local file and returns the normalised proxy-
// provider bytes plus the node count.
//
// Two inputs are accepted and both become a plain `proxies:` file:
//
//	a complete Clash config - only its proxies are kept; its groups and rules are
//	the operator's, not this device's, so importing them would silently replace
//	Vane's routing; and
//
//	a pure proxy-provider file, which already is a `proxies:` document.
//
// A .txt that is really a list of node links is also accepted. Anything else -
// oversize, non-UTF-8, unparseable, or holding zero usable nodes - is refused with
// a reason, because a provider with no nodes is a group with nothing to route.
func ImportFile(name string, body []byte) ([]byte, int, error) {
	if len(body) == 0 {
		return nil, 0, errors.New("provider: the file is empty")
	}
	if len(body) > MaxImportBytes {
		return nil, 0, fmt.Errorf("provider: the file is larger than the %d KB limit", MaxImportBytes>>10)
	}
	if !utf8.Valid(body) {
		return nil, 0, errors.New("provider: the file is not UTF-8 text")
	}
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(name)))
	if ext == "" || !importExtensions[ext] {
		return nil, 0, fmt.Errorf("provider: unsupported file type %q (use .yaml, .yml or .txt)", ext)
	}

	var cfg clashConfig
	parseErr := yaml.Unmarshal(body, &cfg)
	if parseErr == nil && len(cfg.Proxies) > 0 {
		proxies := validProxies(cfg.Proxies)
		if len(proxies) == 0 {
			return nil, 0, errors.New("provider: no usable node was found (each node needs a name and a type)")
		}
		out, err := yaml.Marshal(struct {
			Proxies []map[string]any `yaml:"proxies"`
		}{Proxies: proxies})
		if err != nil {
			return nil, 0, fmt.Errorf("provider: encode the node file: %w", err)
		}
		return out, len(proxies), nil
	}

	// A plain list of node links, which is a legitimate node file even though it
	// is not YAML. The same link-list path a pasted provider uses applies.
	if IsLinkList(body) {
		decoded := body
		if !looksLikeLinkList(body) {
			if d, ok := decodeBase64(body); ok {
				decoded = d
			}
		}
		wrapped, count, err := WrapLinks(splitNonEmptyLines(decoded))
		if err != nil {
			return nil, 0, err
		}
		return wrapped, count, nil
	}

	if parseErr != nil {
		return nil, 0, errors.New("provider: the file is neither valid YAML nor a list of node links")
	}
	return nil, 0, errors.New("provider: no usable node was found (each node needs a name and a type)")
}

// validProxies keeps the entries that carry the two fields every node must have.
// An entry without a name or a type cannot be referenced or dialled, so it is
// dropped rather than handed to mihomo to reject the whole file.
func validProxies(in []map[string]any) []map[string]any {
	out := make([]map[string]any, 0, len(in))
	for _, proxy := range in {
		name, _ := proxy["name"].(string)
		typ, _ := proxy["type"].(string)
		if strings.TrimSpace(name) == "" || strings.TrimSpace(typ) == "" {
			continue
		}
		out = append(out, proxy)
	}
	return out
}

// splitNonEmptyLines returns the non-blank, non-comment lines of a text body.
func splitNonEmptyLines(body []byte) []string {
	var out []string
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		out = append(out, line)
	}
	return out
}

// countLinks counts non-empty, non-comment lines that start with a known scheme.
func countLinks(body []byte) int {
	n := 0
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		for _, scheme := range linkSchemes {
			if strings.HasPrefix(strings.ToLower(line), scheme) {
				n++
				break
			}
		}
	}
	return n
}

// WrapLinks turns pasted node links into a file mihomo can read.
//
// mihomo's provider loader unmarshals a file as YAML and, when that fails,
// hands the bytes to its own URI converter. A bare list of links is not valid
// YAML and would be handed over verbatim; base64-encoding it first is what the
// converter expects, and it is the same shape a subscription server sends. So
// the links are joined one per line and base64-encoded, and nothing in Vane
// ever looks inside a link.
func WrapLinks(links []string) ([]byte, int, error) {
	var kept []string
	for _, link := range links {
		link = strings.TrimSpace(link)
		if link == "" || strings.HasPrefix(link, "#") {
			continue
		}
		isLink := false
		for _, scheme := range linkSchemes {
			if strings.HasPrefix(strings.ToLower(link), scheme) {
				isLink = true
				break
			}
		}
		if !isLink {
			return nil, 0, fmt.Errorf("provider: %q is not a node link", truncate(link, 40))
		}
		kept = append(kept, link)
	}
	if len(kept) == 0 {
		return nil, 0, errors.New("provider: no node links were given")
	}
	joined := strings.Join(kept, "\n")
	return []byte(base64.StdEncoding.EncodeToString([]byte(joined))), len(kept), nil
}

// defaultFetchTimeout bounds a subscription download.
const defaultFetchTimeout = 30 * time.Second

// fallbackProxyTimeout bounds the proxy stage of FetchWithFallback.
//
// It is shorter than a normal fetch on purpose. The proxy stage is an attempt at a route
// that may not work yet - the engine is up but its nodes are not doing anything useful -
// and the direct stage behind it is the one that has to answer. A user adding a
// subscription should not wait the full 30 seconds to discover that the proxy is useless
// and the direct route was fine all along.
//
// It is a variable rather than a constant so a test can shorten it and prove the timeout
// path without sleeping for nine seconds.
var fallbackProxyTimeout = 9 * time.Second

// Fetch downloads a subscription with a deadline and a size cap, returning the
// body and the server's usage header.
//
// It connects directly. On a phone that is not always enough, so the caller that
// wants the engine's own route uses FetchWithFallback instead; a direct fetch is
// still the right answer for a desktop that has no engine running.
func Fetch(rawURL string) ([]byte, Usage, error) {
	return FetchContext(context.Background(), rawURL)
}

// FetchContext is Fetch bounded by ctx, so a caller that has given up on a subscription
// can stop waiting for it rather than holding the whole sync hostage.
func FetchContext(ctx context.Context, rawURL string) ([]byte, Usage, error) {
	return fetchWithTimeoutContext(ctx, rawURL, "", defaultFetchTimeout)
}

// FetchWithProxy downloads a subscription, optionally through a local proxy.
//
// proxyAddr is Vane's own mixed port when the engine is running, empty for a
// direct connection. The distinction is load-bearing on Android: Vane is
// excluded from its own TUN device (a VPN that carried its own outbound traffic
// would loop), so a subscription host that is only reachable through the tunnel
// must be fetched through 127.0.0.1:<mixedPort> explicitly. Making that choice
// here, rather than patching the process proxy environment, keeps it explicit:
// setting HTTP_PROXY would silently change every other request the process makes,
// including the ones that must stay direct.
//
// An empty proxyAddr sets Transport.Proxy to nil rather than leaving the
// default, which would honour HTTP_PROXY/HTTPS_PROXY from the environment and
// reintroduce exactly the ambiguity this function exists to remove.
func FetchWithProxy(rawURL, proxyAddr string) ([]byte, Usage, error) {
	return fetchWithTimeoutContext(context.Background(), rawURL, proxyAddr, defaultFetchTimeout)
}

// fetchWithTimeoutContext is the one implementation the exported fetches share.
func fetchWithTimeoutContext(ctx context.Context, rawURL, proxyAddr string, timeout time.Duration) ([]byte, Usage, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, Usage{}, fmt.Errorf("provider: bad URL: %w", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, Usage{}, fmt.Errorf("provider: %q is not an http(s) URL", parsed.Scheme)
	}

	var transport *http.Transport
	if base, ok := http.DefaultTransport.(*http.Transport); ok {
		transport = base.Clone()
	} else {
		transport = &http.Transport{}
	}
	// The environment's proxy settings are never what Vane means: the caller
	// states its route, and "no proxy address" means a direct connection.
	transport.Proxy = nil
	defer transport.CloseIdleConnections()

	trimmed := strings.TrimSpace(proxyAddr)
	if trimmed != "" {
		proxyURL, err := parseProxyAddress(trimmed)
		if err != nil {
			return nil, Usage{}, err
		}
		transport.Proxy = http.ProxyURL(proxyURL)
	}

	client := &http.Client{Timeout: timeout, Transport: transport}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return nil, Usage{}, fmt.Errorf("provider: build request: %w", err)
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "*/*")

	resp, err := client.Do(req)
	if err != nil {
		return nil, Usage{}, redactFetchError("provider: download", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, Usage{}, fmt.Errorf("provider: server answered %s", resp.Status)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxDownloadBytes+1))
	if err != nil {
		return nil, Usage{}, fmt.Errorf("provider: read body: %w", err)
	}
	if len(body) > MaxDownloadBytes {
		return nil, Usage{}, fmt.Errorf("provider: the download is larger than %d MB", MaxDownloadBytes>>20)
	}
	if len(body) == 0 {
		return nil, Usage{}, errors.New("provider: the download is empty")
	}

	usage := ParseUserinfo(resp.Header.Get("Subscription-Userinfo"))
	return body, usage, nil
}

// FetchWithFallback tries the proxy first, then a direct connection.
//
// The order matters. On a phone behind a network that blocks the subscription
// host, the proxy is the only route that works; but the proxy is also the thing
// being configured, so at the moment a user adds their first subscription there
// may be no working node to route through. Trying the proxy first and falling
// back keeps both cases working.
//
// The two stages have different deadlines on purpose: the proxy stage is capped at
// fallbackProxyTimeout, so a stalled proxy costs nine seconds rather than thirty, while
// the direct stage gets the full budget because it is the one that has to answer. The
// combined error names both failures, because "the proxy is not up yet" and "the host is
// unreachable" call for different actions from the user.
func FetchWithFallback(rawURL, proxyAddr string) ([]byte, Usage, error) {
	return FetchWithFallbackContext(context.Background(), rawURL, proxyAddr)
}

// FetchWithFallbackContext is FetchWithFallback bounded by ctx.
func FetchWithFallbackContext(ctx context.Context, rawURL, proxyAddr string) ([]byte, Usage, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(proxyAddr) == "" {
		return fetchWithTimeoutContext(ctx, rawURL, "", defaultFetchTimeout)
	}

	body, usage, proxyErr := fetchWithTimeoutContext(ctx, rawURL, proxyAddr, fallbackProxyTimeout)
	if proxyErr == nil {
		return body, usage, nil
	}
	if ctx.Err() != nil {
		return nil, Usage{}, ctx.Err()
	}

	body, usage, directErr := fetchWithTimeoutContext(ctx, rawURL, "", defaultFetchTimeout)
	if directErr == nil {
		return body, usage, nil
	}
	return nil, Usage{}, fmt.Errorf("%w (direct fallback: %v)", proxyErr, directErr)
}

// parseProxyAddress turns a proxy address into a URL, defaulting the scheme.
//
// A bare "127.0.0.1:17890" is what a port is called in the rest of Vane, so it is
// accepted as an HTTP proxy rather than rejected for lacking a scheme.
func parseProxyAddress(addr string) (*url.URL, error) {
	if !strings.Contains(addr, "://") {
		addr = "http://" + addr
	}
	parsed, err := url.Parse(addr)
	if err != nil {
		return nil, fmt.Errorf("provider: bad proxy %q: %w", addr, err)
	}
	switch parsed.Scheme {
	case "http", "https", "socks5", "socks5h":
	default:
		return nil, fmt.Errorf("provider: %q is not an http or socks proxy", parsed.Scheme)
	}
	if parsed.Host == "" {
		return nil, fmt.Errorf("provider: proxy %q has no host", addr)
	}
	return parsed, nil
}

// Save writes a provider's local copy under dir, replacing any previous one in
// one step. For a Clash config the bytes are written as they arrived; for a
// link list the encoded form from WrapLinks is written.
func Save(dir, fileName string, body []byte) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("provider: create dir: %w", err)
	}
	path := filepath.Join(dir, fileName)
	tmp, err := os.CreateTemp(dir, "."+fileName+".*")
	if err != nil {
		return fmt.Errorf("provider: temp file: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	if _, err := tmp.Write(body); err != nil {
		tmp.Close()
		return fmt.Errorf("provider: write: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("provider: sync: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("provider: close: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("provider: replace: %w", err)
	}
	return nil
}

// Meta is the per-provider record Vane keeps beside the downloads: what the
// last fetch found, so the UI can show usage and expiry without downloading
// again, and a failed refresh can be reported against the last good copy.
type Meta struct {
	ID      string    `json:"id"`
	Usage   Usage     `json:"usage"`
	Fetched time.Time `json:"fetched"`
	NodeCount          int      `json:"nodeCount"`
	HasImportedRouting bool     `json:"hasImportedRouting"`
	ImportedGroupNames []string `json:"importedGroupNames,omitempty"`
	// LastError is the most recent failure, kept so a row can say why its data
	// is stale. It is cleared by a successful fetch.
	LastError string `json:"lastError,omitempty"`
}

// SaveMeta writes the metadata file for all providers.
func SaveMeta(dir string, metas map[string]Meta) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("provider: create dir: %w", err)
	}
	body, err := json.MarshalIndent(metas, "", "  ")
	if err != nil {
		return fmt.Errorf("provider: encode meta: %w", err)
	}
	body = append(body, '\n')
	path := filepath.Join(dir, "provider-meta.json")
	tmp, err := os.CreateTemp(dir, ".provider-meta.*")
	if err != nil {
		return fmt.Errorf("provider: temp meta: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(body); err != nil {
		tmp.Close()
		return fmt.Errorf("provider: write meta: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("provider: close meta: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("provider: replace meta: %w", err)
	}
	return nil
}

// LoadMeta reads the metadata file. A missing file is empty metadata, not an
// error: it is regenerated by the next fetch.
func LoadMeta(dir string) (map[string]Meta, error) {
	body, err := os.ReadFile(filepath.Join(dir, "provider-meta.json"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[string]Meta{}, nil
		}
		return nil, fmt.Errorf("provider: read meta: %w", err)
	}
	metas := map[string]Meta{}
	if err := json.Unmarshal(body, &metas); err != nil {
		// Corrupt metadata costs a re-fetch, not a refusal to start.
		return map[string]Meta{}, nil
	}
	return metas, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// redactFetchError formats a download error without leaking query tokens, userinfo,
// or secret path segments from a wrapped *url.Error.
func redactFetchError(prefix string, err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		target := ""
		if parsed, parseErr := url.Parse(ue.URL); parseErr == nil && parsed.Host != "" {
			target = parsed.Scheme + "://" + parsed.Host
		}
		if target != "" {
			return fmt.Errorf("%s: %s %s: %w", prefix, ue.Op, target, ue.Err)
		}
		return fmt.Errorf("%s: %s: %w", prefix, ue.Op, ue.Err)
	}
	return fmt.Errorf("%s: %w", prefix, err)
}
