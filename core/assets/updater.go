// Package assets refreshes the rule data Vane ships with (the .mrs rule sets and
// geoip.metadb) from the official MetaCubeX/meta-rules-dat repository.
//
// Refreshed files live in an override directory beside the user's data, never inside
// the bundled assets: the bundle stays the verified, pinned fallback, and the compiler
// prefers an override only when one exists. Every file is validated and written
// atomically, so a failed or partial update leaves the previous data in place.
package assets

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/vane-proxy/vane/core/routes"
)

// DefaultBaseURL is the only source: the repository fetch-core.ps1 pins from.
const DefaultBaseURL = "https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat"

const (
	maxRuleSetBytes = 10 << 20
	maxMetaDBBytes  = 32 << 20
	dialTimeout     = 10 * time.Second
	tlsTimeout      = 10 * time.Second
	headerTimeout   = 15 * time.Second
	fileTimeout     = 60 * time.Second
	metaFileName    = "meta.json"
)

// responseError indicates the server responded (HTTP error or invalid payload),
// distinguishing reachable endpoints from network/dial/TLS transport failures.
type responseError struct{ msg string }

func (e *responseError) Error() string { return e.msg }

// File is one refreshable asset.
type File struct {
	// Name is the file name the compiler looks up, e.g. "geosite-openai.mrs".
	Name string
	// URL is where it is fetched from.
	URL string
	// Max is the largest body accepted.
	Max int64
}

// rel is the path inside the override directory, matching the bundle's layout.
func (f File) rel() string {
	if strings.HasSuffix(f.Name, ".metadb") {
		return filepath.Join("geo", f.Name)
	}
	return filepath.Join("rules", f.Name)
}

// FileMeta is what was last stored for one file.
type FileMeta struct {
	ETag      string `json:"etag,omitempty"`
	SHA256    string `json:"sha256"`
	Size      int64  `json:"size"`
	UpdatedAt int64  `json:"updatedAt"`
}

// Meta is the persisted state of the override directory.
type Meta struct {
	Files         map[string]FileMeta `json:"files"`
	LastCheckedAt int64               `json:"lastCheckedAt"`
	LastUpdatedAt int64               `json:"lastUpdatedAt"`
	LastError     string              `json:"lastError,omitempty"`
}

// Result is one update run.
type Result struct {
	Checked   int
	Updated   int
	Unchanged int
	Failed    int
	At        int64
	Error     string
}

// Changed reports whether any file on disk is different afterwards.
func (r Result) Changed() bool { return r.Updated > 0 }

// State is the cached summary a snapshot reads.
type State struct {
	Total         int
	Override      int
	LastCheckedAt int64
	LastUpdatedAt int64
	LastError     string
}

// Updater refreshes assets into one override directory.
type Updater struct {
	dir string
	// BaseURL may be changed by a test; production keeps DefaultBaseURL.
	BaseURL string

	mu    sync.Mutex
	meta  Meta
	files []File
}

// NewUpdater opens (or starts) the override directory's state.
func NewUpdater(dir string) *Updater {
	u := &Updater{dir: dir, BaseURL: DefaultBaseURL}
	u.meta = Meta{Files: map[string]FileMeta{}}
	if b, err := os.ReadFile(filepath.Join(dir, metaFileName)); err == nil {
		var m Meta
		if json.Unmarshal(b, &m) == nil {
			if m.Files == nil {
				m.Files = map[string]FileMeta{}
			}
			if m.LastError != "" {
				m.LastError = sanitizeErrorString(m.LastError)
			}
			u.meta = m
		}
	}
	return u
}

// Dir is the override directory.
func (u *Updater) Dir() string { return u.dir }

// escapeName percent-encodes a rule name for a raw.githubusercontent.com path. Go leaves
// "!" alone as a sub-delimiter, but GitHub needs it as %21 (category-ai-!cn).
func escapeName(name string) string {
	return strings.ReplaceAll(url.PathEscape(name), "!", "%21")
}

// Files lists every refreshable asset, derived from the built-in catalog so it can
// never name a rule set the compiler does not use.
func (u *Updater) Files() []File {
	seen := map[string]bool{}
	var out []File
	out = append(out, File{Name: "geoip.metadb", URL: u.BaseURL + "/release/geoip.metadb", Max: maxMetaDBBytes})
	seen["geoip.metadb"] = true
	for _, svc := range routes.Catalog() {
		for _, a := range svc.Assets {
			if seen[a.File] {
				continue
			}
			seen[a.File] = true
			kind, rest, ok := strings.Cut(strings.TrimSuffix(a.File, ".mrs"), "-")
			if !ok || (kind != "geosite" && kind != "geoip") {
				continue
			}
			out = append(out, File{
				Name: a.File,
				URL:  fmt.Sprintf("%s/meta/geo/%s/%s.mrs", u.BaseURL, kind, escapeName(rest)),
				Max:  maxRuleSetBytes,
			})
		}
	}
	sort.Slice(out[1:], func(i, j int) bool { return out[1+i].Name < out[1+j].Name })
	return out
}

// State summarises the override directory without touching the network or disk.
func (u *Updater) State() State {
	u.mu.Lock()
	defer u.mu.Unlock()
	return State{
		Total:         len(u.Files()),
		Override:      len(u.meta.Files),
		LastCheckedAt: u.meta.LastCheckedAt,
		LastUpdatedAt: u.meta.LastUpdatedAt,
		LastError:     u.meta.LastError,
	}
}

// Update fetches every asset. proxyAddr ("127.0.0.1:port") is tried first when set, and
// the direct connection is the fallback, so an update works with or without the engine.
// It is serialised by the caller; the mutex only guards the state it shares with State.
func (u *Updater) Update(ctx context.Context, proxyAddr string) Result {
	files := u.Files()
	res := Result{At: time.Now().UnixMilli()}
	var firstErr string
	activeProxy := proxyAddr
	transportFails := 0

	for _, f := range files {
		if ctx.Err() != nil {
			break
		}
		res.Checked++
		changed, proxyDead, err := u.fetchWithFallback(ctx, f, activeProxy)
		if proxyDead {
			activeProxy = ""
		}
		switch {
		case err != nil:
			res.Failed++
			if firstErr == "" {
				firstErr = fmt.Sprintf("%s：%s", f.Name, sanitizeError(err))
			}
			var respErr *responseError
			if !errors.As(err, &respErr) {
				transportFails++
			}
		case changed:
			res.Updated++
		default:
			res.Unchanged++
		}
		// Abort early when consecutive transport failures show the upstream is unreachable.
		if res.Updated == 0 && res.Unchanged == 0 && transportFails >= 2 {
			break
		}
	}
	res.Error = firstErr

	u.mu.Lock()
	// A run in which nothing could be reached is not a check: leaving the time alone
	// lets the next scheduled attempt try again instead of waiting a week.
	if res.Failed < res.Checked {
		u.meta.LastCheckedAt = res.At
	}
	if res.Updated > 0 {
		u.meta.LastUpdatedAt = res.At
	}
	u.meta.LastError = firstErr
	snapshot := u.meta
	u.mu.Unlock()
	_ = u.save(snapshot)
	return res
}

func (u *Updater) fetchWithFallback(ctx context.Context, f File, proxyAddr string) (changed bool, proxyDead bool, err error) {
	if proxyAddr != "" {
		changed, proxyErr := u.fetch(ctx, f, proxyAddr)
		if proxyErr == nil {
			return changed, false, nil
		}
		if ctx.Err() != nil {
			return false, false, ctx.Err()
		}
		changed, directErr := u.fetch(ctx, f, "")
		if directErr == nil {
			return changed, true, nil
		}
		// Keep proxy error context when both proxy and direct fail so users know why
		// the proxied download did not complete instead of seeing only a direct-connect RST.
		return false, false, fmt.Errorf("经代理拉取失败（%s），直连回退亦失败（%s）", sanitizeError(proxyErr), sanitizeError(directErr))
	}
	changed, err = u.fetch(ctx, f, "")
	return changed, false, err
}

// sanitizeError converts raw Go net/http transport errors into concise, user-safe
// messages without exposing local/public IP addresses or socket tuples.
func sanitizeError(err error) string {
	if err == nil {
		return ""
	}
	var respErr *responseError
	if errors.As(err, &respErr) {
		return respErr.msg
	}
	return sanitizeErrorString(err.Error())
}

func sanitizeErrorString(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	// Preserve an optional leading "filename: " prefix when cleaning persisted meta.json.
	prefix := ""
	if idx := strings.Index(s, ": "); idx > 0 && idx < 48 {
		head := s[:idx]
		if strings.HasSuffix(head, ".mrs") || strings.HasSuffix(head, ".metadb") {
			prefix = head + "："
			s = strings.TrimSpace(s[idx+2:])
		}
	}
	lower := strings.ToLower(s)
	switch {
	case strings.Contains(lower, "经代理拉取失败"):
		return prefix + s
	case strings.Contains(lower, "forcibly closed") || strings.Contains(lower, "connection reset"):
		return prefix + "连接被远端重置，请确认代理节点可用后重试"
	case strings.Contains(lower, "context deadline exceeded") || strings.Contains(lower, "client.timeout") || strings.Contains(lower, "i/o timeout"):
		return prefix + "连接超时，请检查当前代理节点或网络状况"
	case strings.Contains(lower, "connection refused") || strings.Contains(lower, "actively refused"):
		return prefix + "目标或代理端口拒绝连接"
	case strings.Contains(lower, "no such host"):
		return prefix + "域名解析失败"
	case strings.Contains(lower, "tls:") || strings.Contains(lower, "x509:") || strings.Contains(lower, "handshake"):
		return prefix + "TLS 握手失败，请检查代理链路或系统时间"
	case strings.Contains(lower, "eof"):
		return prefix + "远端提前断开连接"
	case strings.Contains(lower, "network is unreachable") || strings.Contains(lower, "host is unreachable"):
		return prefix + "目标网络不可达"
	}
	// Fallback: strip raw URL and tcp/udp socket endpoints if an unknown Go net error leaks through.
	if idx := strings.LastIndex(s, ": "); idx > 0 && (strings.Contains(s, "://") || strings.Contains(s, "->")) {
		s = strings.TrimSpace(s[idx+2:])
	}
	return prefix + s
}

func newClient(proxyAddr string) *http.Client {
	tr := &http.Transport{
		DisableKeepAlives:     true,
		DialContext:           (&net.Dialer{Timeout: dialTimeout}).DialContext,
		TLSHandshakeTimeout:   tlsTimeout,
		ResponseHeaderTimeout: headerTimeout,
	}
	if proxyAddr != "" {
		tr.Proxy = http.ProxyURL(&url.URL{Scheme: "http", Host: proxyAddr})
	} else {
		tr.Proxy = nil
	}
	return &http.Client{Transport: tr, Timeout: fileTimeout}
}

func (u *Updater) fetch(ctx context.Context, f File, proxyAddr string) (bool, error) {
	path := filepath.Join(u.dir, f.rel())

	u.mu.Lock()
	prev, known := u.meta.Files[f.Name]
	u.mu.Unlock()
	_, statErr := os.Stat(path)
	haveLocal := statErr == nil

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.URL, nil)
	if err != nil {
		return false, err
	}
	if known && prev.ETag != "" && haveLocal {
		req.Header.Set("If-None-Match", prev.ETag)
	}
	resp, err := newClient(proxyAddr).Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotModified && haveLocal {
		return false, nil
	}
	if resp.StatusCode != http.StatusOK {
		return false, &responseError{fmt.Sprintf("HTTP %d", resp.StatusCode)}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, f.Max+1))
	if err != nil {
		return false, err
	}
	if len(body) == 0 {
		return false, &responseError{"empty body"}
	}
	if int64(len(body)) > f.Max {
		return false, &responseError{fmt.Sprintf("larger than %d bytes", f.Max)}
	}
	head := strings.ToLower(strings.TrimSpace(string(body[:min(len(body), 64)])))
	if strings.HasPrefix(head, "<!doctype") || strings.HasPrefix(head, "<html") {
		return false, &responseError{"got an HTML page instead of rule data"}
	}

	sum := sha256.Sum256(body)
	digest := hex.EncodeToString(sum[:])
	etag := resp.Header.Get("ETag")

	if known && haveLocal && prev.SHA256 == digest {
		u.mu.Lock()
		prev.ETag = etag
		u.meta.Files[f.Name] = prev
		u.mu.Unlock()
		return false, nil
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return false, err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, body, 0o600); err != nil {
		return false, err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return false, err
	}
	u.mu.Lock()
	u.meta.Files[f.Name] = FileMeta{ETag: etag, SHA256: digest, Size: int64(len(body)), UpdatedAt: time.Now().UnixMilli()}
	u.mu.Unlock()
	return true, nil
}

func (u *Updater) save(m Meta) error {
	if err := os.MkdirAll(u.dir, 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(u.dir, metaFileName)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
