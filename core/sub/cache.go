package sub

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

	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/redact"
)

const (
	// v3 adds NodeSpec.DialerProxy so cached Clash nodes retain their upstream chain.
	// Older caches are treated as legacy and refreshed on service startup.
	CurrentCacheSchemaVersion = 3
	MaxSubscriptionBytes      = 32 << 20 // 32 MiB cap per subscription HTTP body
	DefaultFetchTimeout       = 20 * time.Second
	DefaultUserAgent          = "Vane/2.0 (sing-box; clash.meta)"
)

// ProviderCache is the persisted on-disk snapshot at <dataDir>/cache/providers/<providerID>.json.
type ProviderCache struct {
	SchemaVersion          int           `json:"schemaVersion,omitempty"`
	ProviderID             string        `json:"providerId"`
	UpdatedAt              time.Time     `json:"updatedAt,omitempty"`
	LastAttemptAt          time.Time     `json:"lastAttemptAt,omitempty"`
	LastError              string        `json:"lastError,omitempty"`
	ETag                   string        `json:"etag,omitempty"`
	Usage                  UsageInfo     `json:"usage"`
	ProxyServerNameservers []string      `json:"proxyServerNameservers,omitempty"`
	Nodes                  []NodeSpec    `json:"nodes"`
	Skipped                []SkippedItem `json:"skipped,omitempty"`
}

// ProviderRuntimeStatus tracks the latest refresh attempt metadata in memory,
// even when no initial cache file exists on disk yet.
type ProviderRuntimeStatus struct {
	ProviderID    string    `json:"providerId"`
	LastAttemptAt time.Time `json:"lastAttemptAt,omitempty"`
	LastError     string    `json:"lastError,omitempty"`
}

// ValidateProviderID rejects empty IDs and path-traversal tokens so provider
// cache files never escape <dataDir>/cache/providers/.
func ValidateProviderID(providerID string) error {
	id := strings.TrimSpace(providerID)
	if id == "" {
		return fmt.Errorf("sub: provider id cannot be empty")
	}
	if id == "." || id == ".." || strings.ContainsAny(id, `/\:`) || strings.ContainsRune(id, 0) {
		return fmt.Errorf("sub: unsafe provider id %q", providerID)
	}
	if filepath.Base(id) != id {
		return fmt.Errorf("sub: unsafe provider id %q", providerID)
	}
	return nil
}

// CacheStore manages thread-safe local persistence of per-provider node caches
// under <dataDir>/cache/providers/<providerID>.json.
type CacheStore struct {
	dir string

	mu     sync.RWMutex
	status map[string]ProviderRuntimeStatus
}

// NewCacheStore initializes <dataDir>/cache/providers and returns a CacheStore.
func NewCacheStore(dataDir string) (*CacheStore, error) {
	if strings.TrimSpace(dataDir) == "" {
		return nil, fmt.Errorf("sub: dataDir cannot be empty")
	}
	providersDir := filepath.Join(dataDir, "cache", "providers")
	if err := os.MkdirAll(providersDir, 0o700); err != nil {
		return nil, fmt.Errorf("sub: create cache dir: %w", err)
	}
	return &CacheStore{
		dir:    providersDir,
		status: make(map[string]ProviderRuntimeStatus),
	}, nil
}

// CachePath returns the validated absolute cache file path for providerID.
func (s *CacheStore) CachePath(providerID string) (string, error) {
	if err := ValidateProviderID(providerID); err != nil {
		return "", err
	}
	return filepath.Join(s.dir, strings.TrimSpace(providerID)+".json"), nil
}

// Status returns the latest in-memory refresh status for providerID.
func (s *CacheStore) Status(providerID string) (ProviderRuntimeStatus, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st, ok := s.status[strings.TrimSpace(providerID)]
	return st, ok
}

// Load reads <dataDir>/cache/providers/<providerID>.json and overlays any newer
// in-memory failure status (LastAttemptAt / LastError) without mutating Nodes.
func (s *CacheStore) Load(providerID string) (*ProviderCache, error) {
	path, err := s.CachePath(providerID)
	if err != nil {
		return nil, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cache ProviderCache
	if err := json.Unmarshal(raw, &cache); err != nil {
		return nil, fmt.Errorf("sub: parse cache %s: %w", filepath.Base(path), err)
	}
	if st, ok := s.status[strings.TrimSpace(providerID)]; ok && st.LastAttemptAt.After(cache.LastAttemptAt) {
		cache.LastAttemptAt = st.LastAttemptAt
		cache.LastError = st.LastError
	}
	return &cache, nil
}

// Save atomically persists a validated non-empty ProviderCache to disk.
func (s *CacheStore) Save(cache ProviderCache) error {
	path, err := s.CachePath(cache.ProviderID)
	if err != nil {
		return err
	}
	if cache.SchemaVersion == 0 {
		cache.SchemaVersion = CurrentCacheSchemaVersion
	}
	cache.ProviderID = strings.TrimSpace(cache.ProviderID)
	cache.LastError = redact.RedactText(cache.LastError)

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := writeCacheAtomic(path, cache); err != nil {
		return err
	}
	s.status[cache.ProviderID] = ProviderRuntimeStatus{
		ProviderID:    cache.ProviderID,
		LastAttemptAt: cache.LastAttemptAt,
		LastError:     cache.LastError,
	}
	return nil
}

// RecordFailure updates in-memory LastAttemptAt and redacted LastError without
// touching or overwriting the cached node list on disk.
func (s *CacheStore) RecordFailure(providerID string, attemptAt time.Time, cause error) {
	id := strings.TrimSpace(providerID)
	msg := ""
	if cause != nil {
		msg = redact.RedactText(cause.Error())
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status[id] = ProviderRuntimeStatus{
		ProviderID:    id,
		LastAttemptAt: attemptAt,
		LastError:     msg,
	}
}

// Remove deletes a provider's cache file if it exists.
func (s *CacheStore) Remove(providerID string) error {
	path, err := s.CachePath(providerID)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.status, strings.TrimSpace(providerID))
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// Fetcher downloads, parses, and caches remote subscriptions with proxy-to-direct
// fallback and strict preservation of last-known-good node caches on failure.
type Fetcher struct {
	store     *CacheStore
	client    *http.Client
	userAgent string
}

// NewFetcher constructs a subscription Fetcher backed by store.
// If client is nil, a default HTTP client with DefaultFetchTimeout is used for
// direct requests.
func NewFetcher(store *CacheStore, client *http.Client) *Fetcher {
	return &Fetcher{
		store:     store,
		client:    client,
		userAgent: DefaultUserAgent,
	}
}

// RefreshProvider downloads p.URL (trying proxyURL first when non-empty and
// falling back automatically to a direct connection), converts all supported
// nodes, and updates the provider cache.
//
// Hard constraint: if HTTP fetching fails, parsing fails, or 0 valid nodes are
// produced, the existing on-disk node cache is NEVER overwritten or cleared;
// only in-memory LastError / LastAttemptAt metadata is updated, and any
// previously cached ProviderCache is returned alongside the redacted error.
func (f *Fetcher) RefreshProvider(ctx context.Context, p config.ProviderConfig, proxyURL string) (*ProviderCache, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ValidateProviderID(p.ID); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	subURL := strings.TrimSpace(p.URL)
	if subURL == "" {
		err := fmt.Errorf("sub: provider %q url is empty", p.ID)
		f.store.RecordFailure(p.ID, now, err)
		prev, _ := f.store.Load(p.ID)
		return prev, err
	}

	body, headers, fetchErr := f.fetchWithFallback(ctx, subURL, strings.TrimSpace(proxyURL))
	if fetchErr != nil {
		cleanErr := errors.New(redact.RedactText(fetchErr.Error()))
		f.store.RecordFailure(p.ID, now, cleanErr)
		prev, _ := f.store.Load(p.ID)
		return prev, cleanErr
	}

	parsed, parseErr := ParseSubscription(ctx, body, p.ID, p.EffectiveBadge())
	if parseErr != nil {
		cleanErr := fmt.Errorf("sub: parse provider %q (%s): %s", p.ID, redact.RedactURL(subURL), redact.RedactText(parseErr.Error()))
		f.store.RecordFailure(p.ID, now, cleanErr)
		prev, _ := f.store.Load(p.ID)
		return prev, cleanErr
	}
	if len(parsed.Nodes) == 0 {
		cleanErr := fmt.Errorf("sub: provider %q (%s) yielded 0 valid nodes (%d skipped)", p.ID, redact.RedactURL(subURL), len(parsed.Skipped))
		f.store.RecordFailure(p.ID, now, cleanErr)
		prev, _ := f.store.Load(p.ID)
		return prev, cleanErr
	}

	next := ProviderCache{
		SchemaVersion:          CurrentCacheSchemaVersion,
		ProviderID:             strings.TrimSpace(p.ID),
		UpdatedAt:              now,
		LastAttemptAt:          now,
		LastError:              "",
		ETag:                   strings.TrimSpace(headers.Get("ETag")),
		Usage:                  ParseUserinfo(headers.Get("Subscription-Userinfo")),
		ProxyServerNameservers: parsed.ProxyServerNameservers,
		Nodes:                  parsed.Nodes,
		Skipped:                parsed.Skipped,
	}
	if err := f.store.Save(next); err != nil {
		cleanErr := errors.New(redact.RedactText(err.Error()))
		f.store.RecordFailure(p.ID, now, cleanErr)
		prev, _ := f.store.Load(p.ID)
		return prev, cleanErr
	}
	return &next, nil
}

func (f *Fetcher) fetchWithFallback(ctx context.Context, targetURL, proxyURL string) ([]byte, http.Header, error) {
	if proxyURL != "" {
		proxyClient, err := f.buildProxyClient(proxyURL)
		if err == nil {
			body, hdr, perr := f.doFetch(ctx, proxyClient, targetURL)
			if perr == nil {
				return body, hdr, nil
			}
		}
	}
	return f.doFetch(ctx, f.directClient(), targetURL)
}

func (f *Fetcher) buildProxyClient(proxyURL string) (*http.Client, error) {
	u, err := url.Parse(proxyURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("invalid proxy url")
	}
	timeout := DefaultFetchTimeout
	if f.client != nil && f.client.Timeout > 0 {
		timeout = f.client.Timeout
	}
	tr := &http.Transport{
		Proxy:             http.ProxyURL(u),
		ForceAttemptHTTP2: true,
	}
	return &http.Client{
		Transport: tr,
		Timeout:   timeout,
	}, nil
}

func (f *Fetcher) directClient() *http.Client {
	if f.client != nil {
		return f.client
	}
	return &http.Client{
		Transport: &http.Transport{
			Proxy:             nil,
			ForceAttemptHTTP2: true,
		},
		Timeout: DefaultFetchTimeout,
	}
}

func (f *Fetcher) doFetch(ctx context.Context, client *http.Client, targetURL string) ([]byte, http.Header, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("sub: build request for %s: %w", redact.RedactURL(targetURL), err)
	}
	ua := f.userAgent
	if ua == "" {
		ua = DefaultUserAgent
	}
	req.Header.Set("User-Agent", ua)

	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("sub: fetch %s: %w", redact.RedactURL(targetURL), err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, nil, fmt.Errorf("sub: fetch %s returned HTTP %d", redact.RedactURL(targetURL), resp.StatusCode)
	}

	limited := io.LimitReader(resp.Body, MaxSubscriptionBytes+1)
	body, err := io.ReadAll(limited)
	if err != nil {
		return nil, nil, fmt.Errorf("sub: read %s: %w", redact.RedactURL(targetURL), err)
	}
	if len(body) > MaxSubscriptionBytes {
		return nil, nil, fmt.Errorf("sub: %s exceeds %d byte size cap", redact.RedactURL(targetURL), MaxSubscriptionBytes)
	}
	return body, resp.Header.Clone(), nil
}

func writeCacheAtomic(path string, cache ProviderCache) error {
	body, err := json.MarshalIndent(cache, "", "  ")
	if err != nil {
		return fmt.Errorf("sub: encode cache %s: %w", filepath.Base(path), err)
	}
	body = append(body, '\n')

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("sub: create dir %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return fmt.Errorf("sub: temp file for %s: %w", filepath.Base(path), err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	if _, err := tmp.Write(body); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}
