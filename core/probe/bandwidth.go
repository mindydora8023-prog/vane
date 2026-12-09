package probe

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
	"sync"
	"time"
)

// A bandwidth test downloads a bounded body through one node and reports sustained
// throughput. The limits are fixed on purpose: they are what keep a "test this
// group" click from burning a metered subscription.
const (
	// DefaultBandwidthURL serves exactly the requested number of bytes.
	DefaultBandwidthURL = "https://speed.cloudflare.com/__down?bytes=10485760"
	// DefaultBandwidthMaxBytes caps one measurement.
	DefaultBandwidthMaxBytes int64 = 10 << 20
	// DefaultBandwidthTimeout bounds connect-plus-transfer, whichever ends first.
	DefaultBandwidthTimeout = 5 * time.Second
)

// BandwidthInfo is one node's measurement.
type BandwidthInfo struct {
	BytesPerSec int64  `json:"bytesPerSec"`
	Bytes       int64  `json:"bytes"`
	DurationMs  int64  `json:"durationMs"`
	TestedAt    int64  `json:"testedAt"`
	Error       string `json:"error,omitempty"`
}

// MeasureBandwidth downloads through the HTTP proxy at proxyAddr and reports throughput.
//
// The clock starts when response headers arrive, so connection setup does not depress
// the figure. Reaching the deadline after some bytes arrived is a success: the rate over
// that window is the answer. No bytes at all is a failure.
func MeasureBandwidth(ctx context.Context, proxyAddr, downloadURL string, maxBytes int64, timeout time.Duration) (BandwidthInfo, error) {
	info := BandwidthInfo{TestedAt: time.Now().UnixMilli()}
	fail := func(err error) (BandwidthInfo, error) {
		info.Error = err.Error()
		return info, err
	}
	if downloadURL == "" {
		downloadURL = DefaultBandwidthURL
	}
	if maxBytes <= 0 {
		maxBytes = DefaultBandwidthMaxBytes
	}
	if timeout <= 0 {
		timeout = DefaultBandwidthTimeout
	}

	callerCtx := ctx
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	tr := &http.Transport{DisableKeepAlives: true}
	if proxyAddr != "" {
		tr.Proxy = http.ProxyURL(&url.URL{Scheme: "http", Host: proxyAddr})
	}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return fail(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return fail(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fail(fmt.Errorf("HTTP %d", resp.StatusCode))
	}

	start := time.Now()
	n, copyErr := io.Copy(io.Discard, io.LimitReader(resp.Body, maxBytes))
	elapsed := time.Since(start)

	info.Bytes = n
	info.DurationMs = max(elapsed.Milliseconds(), 1)
	if n == 0 {
		if copyErr == nil {
			copyErr = errors.New("empty response")
		}
		return fail(copyErr)
	}
	// A deadline or a cut connection after bytes arrived still measured a rate; only
	// the caller giving up invalidates it.
	if err := callerCtx.Err(); err != nil {
		return fail(err)
	}
	info.BytesPerSec = n * 1000 / info.DurationMs
	return info, nil
}

// BandwidthStore keeps the last measurement per node, persisted so a restart does not
// forget what was learned.
type BandwidthStore struct {
	path string
	mu   sync.RWMutex
	data map[string]BandwidthInfo
}

// NewBandwidthStore loads path if it exists.
func NewBandwidthStore(path string) *BandwidthStore {
	s := &BandwidthStore{path: path, data: map[string]BandwidthInfo{}}
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &s.data)
		if s.data == nil {
			s.data = map[string]BandwidthInfo{}
		}
	}
	return s
}

// Get returns a node's last measurement.
func (s *BandwidthStore) Get(node string) (BandwidthInfo, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	info, ok := s.data[node]
	return info, ok
}

// Set records a measurement and persists the whole table atomically.
func (s *BandwidthStore) Set(node string, info BandwidthInfo) {
	s.mu.Lock()
	s.data[node] = info
	b, err := json.Marshal(s.data)
	s.mu.Unlock()
	if err != nil || s.path == "" {
		return
	}
	if os.MkdirAll(filepath.Dir(s.path), 0o700) != nil {
		return
	}
	dir := filepath.Dir(s.path)
	tmp, err := os.CreateTemp(dir, ".bandwidth-cache-*.tmp")
	if err != nil {
		return
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		_ = os.Remove(tmpName)
	}
}
