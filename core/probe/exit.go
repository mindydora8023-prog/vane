package probe

// Where a node exits, learned by asking Cloudflare.
//
// https://www.cloudflare.com/cdn-cgi/trace answers plain text key=value lines with the
// address and the datacentre Cloudflare saw. It is the cheapest honest answer to
// "where does this node appear from", and it costs one request through the node.
//
// The result is cached per node for a day: an exit location does not move often, and a
// UI that probes on every snapshot would cost a request a second. When the probe
// cannot run, the node's own name is used as a guess and labelled as one - "HK-01"
// very probably exits in Hong Kong, and saying so is better than an empty cell, as
// long as the UI does not present a guess as a measurement.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Sources of an ExitInfo.
const (
	// SourceProbe is a real measurement through the node.
	SourceProbe = "probe"
	// SourceName is a guess from the node's display name.
	SourceName = "name"
	// SourceUnknown is neither.
	SourceUnknown = "unknown"
)

// TraceURL is the endpoint that reports the caller's exit.
const TraceURL = "https://www.cloudflare.com/cdn-cgi/trace"

// maxAge is how long a probe is trusted.
const maxAge = 24 * time.Hour

// maxTraceBytes bounds the read: the response is a dozen short lines, and a body
// larger than this is not the trace.
const maxTraceBytes = 8 << 10

// ExitInfo is where a node exits, and how that is known.
type ExitInfo struct {
	// Country is a two-letter code, e.g. "HK". Empty when nothing is known.
	Country string `json:"country,omitempty"`
	// Colo is the Cloudflare datacentre that answered, e.g. "HKG".
	Colo string `json:"colo,omitempty"`
	// IP is the address Cloudflare saw.
	IP string `json:"ip,omitempty"`
	// WARP reports whether the node's traffic reached Cloudflare through WARP.
	WARP bool `json:"warp,omitempty"`
	// Source is how this was learned.
	Source string `json:"source"`
	// At is when it was measured, Unix milliseconds.
	At int64 `json:"at"`
}

// Known reports whether the info names a location.
func (e ExitInfo) Known() bool { return e.Country != "" }

// ParseCFTrace reads Cloudflare's trace body.
func ParseCFTrace(body string) (ExitInfo, error) {
	info := ExitInfo{Source: SourceProbe, At: time.Now().UnixMilli()}

	lines := 0
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		lines++
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		switch strings.TrimSpace(key) {
		case "ip":
			info.IP = value
		case "loc":
			info.Country = strings.ToUpper(value)
		case "colo":
			info.Colo = strings.ToUpper(value)
		case "warp":
			info.WARP = value == "on"
		}
	}

	if lines == 0 {
		return ExitInfo{Source: SourceUnknown, At: time.Now().UnixMilli()},
			errors.New("probe: the trace body was empty")
	}
	if info.IP == "" && info.Country == "" {
		// A body with keys but none of ours is a changed endpoint, not a node with no
		// location: report it rather than caching an empty answer for a day.
		return ExitInfo{Source: SourceUnknown, At: time.Now().UnixMilli()},
			errors.New("probe: the trace body had no ip or loc line")
	}
	return info, nil
}

// Locator caches exit probes per node and persists them.
//
// One probe runs at a time. The probe needs the node selected in the running engine,
// which is a single global resource, so serialising is what makes two concurrent
// requests measure two nodes instead of each measuring whichever was selected last.
type Locator struct {
	cachePath string
	now       func() time.Time
	slot      chan struct{}
	mu        sync.Mutex
	cache     map[string]ExitInfo
}

// NewLocator returns a locator whose probes are kept in cachePath, loading what is
// already there. An empty path keeps the cache in memory only.
func NewLocator(cachePath string) *Locator {
	l := &Locator{
		cachePath: cachePath,
		now:       time.Now,
		slot:      make(chan struct{}, 1),
		cache:     map[string]ExitInfo{},
	}
	if cachePath == "" {
		return l
	}
	body, err := os.ReadFile(cachePath)
	if err != nil {
		return l
	}
	var loaded map[string]ExitInfo
	if err := json.Unmarshal(body, &loaded); err == nil && loaded != nil {
		l.cache = loaded
	}
	return l
}

// Cached returns a stored probe for a node, if it is fresh enough to use.
func (l *Locator) Cached(node string) (ExitInfo, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	info, ok := l.cache[node]
	if !ok || info.Source != SourceProbe {
		return ExitInfo{}, false
	}
	if l.now().Sub(time.UnixMilli(info.At)) > maxAge {
		return ExitInfo{}, false
	}
	return info, true
}

// Guess answers without the network: a fresh probe, else the node's name.
func (l *Locator) Guess(node, displayName string) ExitInfo {
	if info, ok := l.Cached(node); ok {
		return info
	}
	if country := CountryFromName(displayName); country != "" {
		return ExitInfo{Country: country, Source: SourceName, At: l.now().UnixMilli()}
	}
	return ExitInfo{Source: SourceUnknown, At: l.now().UnixMilli()}
}

// Store records a probe result and writes the cache.
func (l *Locator) Store(node string, info ExitInfo) {
	if info.Source == "" {
		info.Source = SourceProbe
	}
	if info.At == 0 {
		info.At = l.now().UnixMilli()
	}
	l.mu.Lock()
	l.cache[node] = info
	l.mu.Unlock()
	l.save()
}

// save writes the cache. A failure is not worth reporting: the cache is an
// optimisation, and the next probe replaces it.
func (l *Locator) save() {
	if l.cachePath == "" {
		return
	}
	l.mu.Lock()
	body, err := json.Marshal(l.cache)
	l.mu.Unlock()
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(l.cachePath), 0o700); err != nil {
		return
	}
	// Written to a unique neighbour and renamed, so concurrent workers never collide
	// on the same .tmp file and a reader never sees half a file.
	dir := filepath.Dir(l.cachePath)
	tmp, err := os.CreateTemp(dir, ".exit-cache-*.tmp")
	if err != nil {
		return
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(body); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return
	}
	if err := os.Rename(tmpName, l.cachePath); err != nil {
		_ = os.Remove(tmpName)
	}
}

// Probe fetches the trace through proxyAddr and records the answer.
func (l *Locator) Probe(ctx context.Context, node, proxyAddr string) (ExitInfo, error) {
	select {
	case l.slot <- struct{}{}:
		defer func() { <-l.slot }()
	case <-ctx.Done():
		return ExitInfo{Source: SourceUnknown, At: l.now().UnixMilli()}, ctx.Err()
	}

	body, err := FetchTrace(ctx, proxyAddr)
	if err != nil {
		return ExitInfo{Source: SourceUnknown, At: l.now().UnixMilli()}, err
	}
	info, err := ParseCFTrace(body)
	if err != nil {
		return info, err
	}
	l.Store(node, info)
	return info, nil
}

// ProbeDirect fetches the trace through a dedicated per-probe proxy listener without
// contending on the single global slot, allowing concurrent batch probes.
func (l *Locator) ProbeDirect(ctx context.Context, node, proxyAddr string) (ExitInfo, error) {
	body, err := FetchTrace(ctx, proxyAddr)
	if err != nil {
		return ExitInfo{Source: SourceUnknown, At: l.now().UnixMilli()}, err
	}
	info, err := ParseCFTrace(body)
	if err != nil {
		return info, err
	}
	l.Store(node, info)
	return info, nil
}

// FetchTrace requests the trace through a local proxy.
//
// It is a function rather than a method so a test can exercise it against its own
// server without a Locator, and so the HTTP shape lives in one place.
func FetchTrace(ctx context.Context, proxyAddr string) (string, error) {
	return FetchTraceFrom(ctx, proxyAddr, TraceURL)
}

// FetchTraceFrom requests a trace URL through a local proxy.
//
// The URL is a parameter because a test's server is on http, while Cloudflare is on
// https, and the two take different paths through a proxy: an http request carries an
// absolute URI, an https one is tunnelled with CONNECT. Testing the https path would
// mean a TLS server and a CONNECT handler that prove nothing about the parsing.
func FetchTraceFrom(ctx context.Context, proxyAddr, traceURL string) (string, error) {
	if proxyAddr == "" {
		return "", errors.New("probe: no proxy address")
	}
	proxyURL, err := url.Parse("http://" + proxyAddr)
	if err != nil {
		return "", fmt.Errorf("probe: bad proxy address %q: %w", proxyAddr, err)
	}
	client := &http.Client{
		Timeout: 10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
		Transport: &http.Transport{
			Proxy:             http.ProxyURL(proxyURL),
			DisableKeepAlives: true,
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, traceURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Vane/1 exit-probe")

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("probe: trace: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("probe: trace answered HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxTraceBytes))
	if err != nil {
		return "", fmt.Errorf("probe: read trace: %w", err)
	}
	return string(body), nil
}

// CountryFromName guesses a country from a node's display name.
//
// It is a heuristic and is labelled as one. The table holds the tokens that appear in
// real subscription names in this project's experience: the common city and country
// abbreviations, and the flag emoji that some providers put in front.
func CountryFromName(name string) string {
	upper := strings.ToUpper(name)

	// A flag emoji is two regional indicator symbols; the second one's offset from
	// U+1F1E6 is the letter. Checked first because it is unambiguous.
	if code := flagCountry(name); code != "" {
		return code
	}

	// Ordered so a longer, more specific token wins: "HK" before "H", "JP" before "P".
	for _, entry := range nameHints {
		if containsHintToken(upper, entry.token) {
			return entry.country
		}
	}
	return ""
}

// containsHintToken reports whether token appears in upper as a word of its own.
//
// An ASCII token must not be glued to letters on either side: "IT" is Italy in
// "IT-01" but not in "Reality", and "DE" is Germany in "DE 02" but not in "Node". A
// digit, hyphen, space, bracket or CJK character is a boundary. CJK tokens carry no
// such ambiguity and match anywhere.
func containsHintToken(upper, token string) bool {
	ascii := true
	for i := 0; i < len(token); i++ {
		if token[i] >= 0x80 {
			ascii = false
			break
		}
	}
	if !ascii {
		return strings.Contains(upper, token)
	}
	isLetter := func(b byte) bool { return b >= 'A' && b <= 'Z' }
	for from := 0; from < len(upper); {
		i := strings.Index(upper[from:], token)
		if i < 0 {
			return false
		}
		start := from + i
		end := start + len(token)
		if (start == 0 || !isLetter(upper[start-1])) && (end == len(upper) || !isLetter(upper[end])) {
			return true
		}
		from = start + 1
	}
	return false
}

type nameHint struct {
	token   string
	country string
}

// nameHints is ordered longest-first so a two-letter code does not pre-empt a longer
// name that contains it.
var nameHints = []nameHint{
	{"HONG KONG", "HK"}, {"HONGKONG", "HK"}, {"新加坡", "SG"}, {"SINGAPORE", "SG"},
	{"SILICON VALLEY", "US"}, {"LOS ANGELES", "US"}, {"SAN JOSE", "US"}, {"SEATTLE", "US"},
	{"NEW YORK", "US"}, {"UNITED STATES", "US"}, {"AMSTERDAM", "NL"}, {"NETHERLANDS", "NL"},
	{"FRANKFURT", "DE"}, {"GERMANY", "DE"}, {"LONDON", "GB"}, {"UNITED KINGDOM", "GB"},
	{"TOKYO", "JP"}, {"OSAKA", "JP"}, {"JAPAN", "JP"}, {"SEOUL", "KR"}, {"KOREA", "KR"},
	{"TAIPEI", "TW"}, {"TAIWAN", "TW"}, {"MUMBAI", "IN"}, {"SINGAPORE", "SG"},
	{"SYDNEY", "AU"}, {"AUSTRALIA", "AU"}, {"TORONTO", "CA"}, {"CANADA", "CA"},
	{"MOSCOW", "RU"}, {"RUSSIA", "RU"}, {"ISTANBUL", "TR"}, {"TURKEY", "TR"},
	{"DUBAI", "AE"}, {"EMIRATES", "AE"}, {"SAO PAULO", "BR"}, {"BRAZIL", "BR"},
	{"JOHANNESBURG", "ZA"}, {"SOUTH AFRICA", "ZA"}, {"PARIS", "FR"}, {"FRANCE", "FR"},
	{"ZURICH", "CH"}, {"SWITZERLAND", "CH"}, {"STOCKHOLM", "SE"}, {"SWEDEN", "SE"},
	{"HELSINKI", "FI"}, {"FINLAND", "FI"}, {"WARSAW", "PL"}, {"POLAND", "PL"},
	{"MADRID", "ES"}, {"SPAIN", "ES"}, {"MILAN", "IT"}, {"ITALY", "IT"},
	{"香港", "HK"}, {"台湾", "TW"}, {"台北", "TW"}, {"日本", "JP"}, {"东京", "JP"},
	{"大阪", "JP"}, {"韩国", "KR"}, {"首尔", "KR"}, {"美国", "US"}, {"洛杉矶", "US"},
	{"圣何塞", "US"}, {"西雅图", "US"}, {"纽约", "US"}, {"英国", "GB"}, {"伦敦", "GB"},
	{"德国", "DE"}, {"法兰克福", "DE"}, {"法国", "FR"}, {"巴黎", "FR"}, {"荷兰", "NL"},
	{"阿姆斯特丹", "NL"}, {"俄罗斯", "RU"}, {"莫斯科", "RU"}, {"土耳其", "TR"},
	{"澳大利亚", "AU"}, {"悉尼", "AU"}, {"加拿大", "CA"}, {"多伦多", "CA"},
	{"印度", "IN"}, {"孟买", "IN"}, {"阿联酋", "AE"}, {"迪拜", "AE"}, {"巴西", "BR"},
	{"南非", "ZA"}, {"瑞士", "CH"}, {"瑞典", "SE"}, {"芬兰", "FI"}, {"波兰", "PL"},
	{"西班牙", "ES"}, {"意大利", "IT"}, {"米兰", "IT"},
	// Two-letter codes last, with word boundaries implied by their position in a name
	// such as "HK-01" or "us west".
	{"HK", "HK"}, {"SG", "SG"}, {"JP", "JP"}, {"KR", "KR"}, {"TW", "TW"},
	{"US", "US"}, {"UK", "GB"}, {"DE", "DE"}, {"NL", "NL"}, {"FR", "FR"},
	{"RU", "RU"}, {"CA", "CA"}, {"AU", "AU"}, {"IN", "IN"}, {"TR", "TR"},
	{"AE", "AE"}, {"BR", "BR"}, {"ZA", "ZA"}, {"CH", "CH"}, {"SE", "SE"},
	{"FI", "FI"}, {"PL", "PL"}, {"ES", "ES"}, {"IT", "IT"}, {"MY", "MY"},
	{"TH", "TH"}, {"VN", "VN"}, {"PH", "PH"}, {"ID", "ID"},
}

// flagCountry reads a flag emoji from a name.
//
// The check is precise: a regional indicator pair, so a name with the letters "US" is
// not mistaken for the flag and a flag is not read as arbitrary text.
func flagCountry(name string) string {
	runes := []rune(name)
	const regionalA = 0x1F1E6
	const regionalZ = 0x1F1FF
	for i := 0; i+1 < len(runes); i++ {
		a, b := runes[i], runes[i+1]
		if a >= regionalA && a <= regionalZ && b >= regionalA && b <= regionalZ {
			return string([]rune{rune('A' + (a - regionalA)), rune('A' + (b - regionalA))})
		}
	}
	return ""
}
