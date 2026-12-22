package sync

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"
)

// DefaultRemotePath is the default encrypted vane.yaml blob path under BaseURL.
const DefaultRemotePath = "/vane-v2.enc"

const webdavMaxAttempts = 3

var (
	webdavDialTimeout           = 8 * time.Second
	webdavTLSHandshakeTimeout   = 10 * time.Second
	webdavResponseHeaderTimeout = 12 * time.Second
	// Materialized user rule snapshots are multi-megabyte encrypted objects.
	// A 12s whole-request cap aborted large downloads mid-body even though the
	// control connection was healthy; keep the fallback bounded but allow slow
	// residential links to finish reading the snapshot.
	webdavDirectFallbackTimeout = 60 * time.Second
)

// WebDAVConfig defines connection parameters for a WebDAV endpoint.
type WebDAVConfig struct {
	BaseURL      string
	RemotePath   string
	Username     string
	Password     string
	ProxyURLFunc func() string
	HTTPClient   *http.Client
	Sleep        func(ctx context.Context, d time.Duration) error
}

// RemoteObject represents the encrypted envelope fetched from WebDAV.
type RemoteObject struct {
	Data   []byte
	ETag   string
	Exists bool
}

// WebDAVClient speaks MKCOL, GET, HEAD, PUT, MOVE, and DELETE against a WebDAV
// server with automatic direct/proxy dual-leg fallback.
type WebDAVClient struct {
	cfg          WebDAVConfig
	origin       string
	fullFilePath string

	directHTTP   *http.Client
	proxyHTTP    *http.Client
	lastProxyRaw string
	useProxy     bool
}

// NewWebDAVClient validates cfg and returns a WebDAVClient.
func NewWebDAVClient(cfg WebDAVConfig) (*WebDAVClient, error) {
	rawBase := strings.TrimSpace(cfg.BaseURL)
	if rawBase == "" {
		return nil, errors.New("sync: WebDAV base URL is required")
	}
	parsed, err := url.Parse(rawBase)
	if err != nil {
		return nil, fmt.Errorf("sync: invalid WebDAV base URL: %w", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, fmt.Errorf("sync: WebDAV scheme must be http or https, got %q", parsed.Scheme)
	}
	if parsed.Host == "" {
		return nil, errors.New("sync: WebDAV base URL has no host")
	}

	rel := strings.TrimSpace(cfg.RemotePath)
	if rel == "" {
		rel = DefaultRemotePath
	}
	rel = strings.ReplaceAll(rel, `\`, "/")
	if !strings.HasPrefix(rel, "/") {
		rel = "/" + rel
	}
	basePath := strings.TrimRight(parsed.Path, "/")
	fullPath := path.Clean(basePath + rel)
	if fullPath == "/" || fullPath == "." {
		return nil, errors.New("sync: WebDAV remote file path resolves to root collection")
	}

	if cfg.Sleep == nil {
		cfg.Sleep = sleepWithContext
	}

	return &WebDAVClient{
		cfg:          cfg,
		origin:       parsed.Scheme + "://" + parsed.Host,
		fullFilePath: fullPath,
	}, nil
}

// FileURL returns the full remote URL of the encrypted sync file.
func (c *WebDAVClient) FileURL() string {
	return c.origin + c.fullFilePath
}

func (c *WebDAVClient) dirPath() string {
	return path.Dir(c.fullFilePath)
}

// EnsureDir creates missing ancestor collections via MKCOL. It first attempts
// the leaf parent collection directly (1 round-trip on existing mounts) and
// walks segments from root only on RFC 4918 HTTP 409 Conflict.
func (c *WebDAVClient) EnsureDir(ctx context.Context) error {
	dir := c.dirPath()
	if dir == "/" || dir == "." {
		return nil
	}

	leafTarget := c.origin + strings.TrimRight(dir, "/") + "/"
	resp, err := c.do(ctx, "MKCOL", leafTarget, nil, nil)
	if err != nil {
		return err
	}
	code := resp.StatusCode
	resp.Body.Close()

	if mkcolExistsOrCreated(code) {
		return nil
	}
	if code == http.StatusUnauthorized || code == http.StatusForbidden {
		return fmt.Errorf("sync: WebDAV credentials refused on MKCOL %s (HTTP %d)", leafTarget, code)
	}
	if code != http.StatusConflict {
		return fmt.Errorf("sync: MKCOL %s failed with HTTP %d", leafTarget, code)
	}

	// Ancestor missing (409): create each collection segment top-down.
	segments := strings.Split(strings.TrimPrefix(dir, "/"), "/")
	var cur string
	for i, seg := range segments {
		if seg == "" {
			continue
		}
		cur += "/" + seg
		target := c.origin + cur + "/"
		segResp, err := c.do(ctx, "MKCOL", target, nil, nil)
		if err != nil {
			return err
		}
		segCode := segResp.StatusCode
		segResp.Body.Close()

		isLeaf := i == len(segments)-1
		switch {
		case mkcolExistsOrCreated(segCode):
			continue
		case !isLeaf && segCode == http.StatusForbidden:
			// Root WebDAV mount points frequently forbid MKCOL on the mount prefix itself.
			continue
		case segCode == http.StatusUnauthorized || segCode == http.StatusForbidden:
			return fmt.Errorf("sync: WebDAV credentials refused on MKCOL %s (HTTP %d)", target, segCode)
		default:
			return fmt.Errorf("sync: MKCOL %s failed with HTTP %d", target, segCode)
		}
	}
	return nil
}

func mkcolExistsOrCreated(code int) bool {
	return (code >= 200 && code < 300) ||
		code == http.StatusMethodNotAllowed ||
		code == http.StatusMovedPermanently ||
		code == http.StatusFound
}

// Get downloads the remote encrypted envelope and its ETag.
func (c *WebDAVClient) Get(ctx context.Context) (RemoteObject, error) {
	resp, err := c.do(ctx, http.MethodGet, c.FileURL(), nil, nil)
	if err != nil {
		return RemoteObject{}, err
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
		data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
		if err != nil {
			return RemoteObject{}, fmt.Errorf("sync: read WebDAV object: %w", err)
		}
		return RemoteObject{
			Data:   data,
			ETag:   strings.TrimSpace(resp.Header.Get("ETag")),
			Exists: true,
		}, nil
	case http.StatusNotFound:
		return RemoteObject{Exists: false}, nil
	case http.StatusUnauthorized, http.StatusForbidden:
		return RemoteObject{}, fmt.Errorf("sync: WebDAV credentials refused (HTTP %d)", resp.StatusCode)
	default:
		return RemoteObject{}, fmt.Errorf("sync: GET %s returned HTTP %d", c.FileURL(), resp.StatusCode)
	}
}

// PutAtomic uploads data via temp-file PUT + atomic MOVE (falling back to direct
// PUT on servers that restrict MOVE or dot-prefixed temp files) and returns the
// resulting ETag when provided by the server.
func (c *WebDAVClient) PutAtomic(ctx context.Context, data []byte) (string, error) {
	if len(data) == 0 {
		return "", errors.New("sync: refusing to upload empty envelope")
	}
	if err := c.EnsureDir(ctx); err != nil {
		return "", err
	}

	tempURL, err := c.tempFileURL()
	if err != nil {
		return "", err
	}
	putHeaders := map[string]string{"Content-Type": "application/octet-stream"}

	resp, err := c.do(ctx, http.MethodPut, tempURL, data, putHeaders)
	if err != nil {
		return "", err
	}
	tempCode := resp.StatusCode
	tempETag := strings.TrimSpace(resp.Header.Get("ETag"))
	resp.Body.Close()

	if putStatusOK(tempCode) {
		moveResp, moveErr := c.do(ctx, "MOVE", tempURL, nil, map[string]string{
			"Destination": c.FileURL(),
			"Overwrite":   "T",
		})
		if moveErr == nil {
			moveCode := moveResp.StatusCode
			moveETag := strings.TrimSpace(moveResp.Header.Get("ETag"))
			moveResp.Body.Close()

			switch {
			case putStatusOK(moveCode):
				if moveETag != "" {
					return moveETag, nil
				}
				if headETag := c.headETagQuietly(ctx); headETag != "" {
					return headETag, nil
				}
				return tempETag, nil
			case moveCode == http.StatusUnauthorized:
				c.deleteQuietly(ctx, tempURL)
				return "", fmt.Errorf("sync: WebDAV credentials refused on MOVE (HTTP %d)", moveCode)
			case moveFallbackAllowed(moveCode):
				// Fall through to direct PUT below.
			default:
				c.deleteQuietly(ctx, tempURL)
				return "", fmt.Errorf("sync: MOVE into %s failed with HTTP %d", c.FileURL(), moveCode)
			}
		}
		c.deleteQuietly(ctx, tempURL)
	} else if tempCode == http.StatusUnauthorized {
		return "", fmt.Errorf("sync: WebDAV credentials refused on PUT (HTTP %d)", tempCode)
	} else if tempCode != http.StatusBadRequest &&
		tempCode != http.StatusForbidden &&
		tempCode != http.StatusConflict &&
		tempCode != http.StatusMethodNotAllowed &&
		tempCode != http.StatusUnprocessableEntity {
		return "", fmt.Errorf("sync: temp PUT %s failed with HTTP %d", tempURL, tempCode)
	}

	directResp, err := c.do(ctx, http.MethodPut, c.FileURL(), data, putHeaders)
	if err != nil {
		return "", err
	}
	directCode := directResp.StatusCode
	directETag := strings.TrimSpace(directResp.Header.Get("ETag"))
	directResp.Body.Close()
	if !putStatusOK(directCode) {
		return "", fmt.Errorf("sync: PUT %s failed with HTTP %d", c.FileURL(), directCode)
	}
	if directETag != "" {
		return directETag, nil
	}
	return c.headETagQuietly(ctx), nil
}

// TestConnection verifies credentials and collection writability/readability.
func (c *WebDAVClient) TestConnection(ctx context.Context) error {
	if err := c.EnsureDir(ctx); err != nil {
		return err
	}
	_, err := c.Get(ctx)
	return err
}

func (c *WebDAVClient) tempFileURL() (string, error) {
	var rnd [6]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return "", fmt.Errorf("sync: generate temp filename: %w", err)
	}
	dir := strings.TrimRight(c.dirPath(), "/")
	base := path.Base(c.fullFilePath)
	return c.origin + dir + "/." + base + ".tmp-" + hex.EncodeToString(rnd[:]), nil
}

func (c *WebDAVClient) headETagQuietly(ctx context.Context) string {
	resp, err := c.do(ctx, http.MethodHead, c.FileURL(), nil, nil)
	if err != nil {
		return ""
	}
	etag := strings.TrimSpace(resp.Header.Get("ETag"))
	resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		return etag
	}
	return ""
}

func (c *WebDAVClient) deleteQuietly(ctx context.Context, targetURL string) {
	resp, err := c.do(ctx, http.MethodDelete, targetURL, nil, nil)
	if err != nil {
		return
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
	resp.Body.Close()
}

func putStatusOK(code int) bool {
	return code == http.StatusOK || code == http.StatusCreated || code == http.StatusNoContent
}

func moveFallbackAllowed(code int) bool {
	switch code {
	case http.StatusMethodNotAllowed,
		http.StatusNotImplemented,
		http.StatusForbidden,
		http.StatusBadRequest,
		http.StatusConflict,
		http.StatusPreconditionFailed,
		http.StatusUnprocessableEntity,
		http.StatusMovedPermanently,
		http.StatusFound:
		return true
	default:
		return false
	}
}

func (c *WebDAVClient) resolveLegs() (primary, secondary *http.Client, primaryIsProxy bool, err error) {
	if c.cfg.HTTPClient != nil {
		return c.cfg.HTTPClient, nil, false, nil
	}

	var proxyRaw string
	if c.cfg.ProxyURLFunc != nil {
		proxyRaw = strings.TrimSpace(c.cfg.ProxyURLFunc())
	}

	if proxyRaw == "" {
		if c.directHTTP == nil {
			c.directHTTP = newTransportHTTPClient(nil, 45*time.Second)
		}
		return c.directHTTP, nil, false, nil
	}

	if proxyRaw != c.lastProxyRaw || c.proxyHTTP == nil {
		parsedProxy, err := parseProxyURL(proxyRaw)
		if err != nil {
			return nil, nil, false, err
		}
		c.proxyHTTP = newTransportHTTPClient(parsedProxy, 45*time.Second)
		c.lastProxyRaw = proxyRaw
	}
	if c.directHTTP == nil {
		c.directHTTP = newTransportHTTPClient(nil, webdavDirectFallbackTimeout)
	}

	if c.useProxy {
		return c.proxyHTTP, c.directHTTP, true, nil
	}
	return c.directHTTP, c.proxyHTTP, false, nil
}

func parseProxyURL(raw string) (*url.URL, error) {
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("sync: invalid proxy URL %q: %w", raw, err)
	}
	switch u.Scheme {
	case "http", "https", "socks5", "socks5h":
	default:
		return nil, fmt.Errorf("sync: unsupported proxy scheme %q", u.Scheme)
	}
	if u.Host == "" {
		return nil, fmt.Errorf("sync: proxy URL %q missing host", raw)
	}
	return u, nil
}

func newTransportHTTPClient(proxyURL *url.URL, timeout time.Duration) *http.Client {
	var tr *http.Transport
	if base, ok := http.DefaultTransport.(*http.Transport); ok {
		tr = base.Clone()
	} else {
		tr = &http.Transport{}
	}
	dialer := &net.Dialer{
		Timeout:   webdavDialTimeout,
		KeepAlive: 30 * time.Second,
	}
	tr.DialContext = dialer.DialContext
	tr.TLSHandshakeTimeout = webdavTLSHandshakeTimeout
	tr.ResponseHeaderTimeout = webdavResponseHeaderTimeout
	if proxyURL != nil {
		tr.Proxy = http.ProxyURL(proxyURL)
	} else {
		tr.Proxy = nil
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: tr,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func (c *WebDAVClient) doOnce(
	ctx context.Context,
	client *http.Client,
	method, target string,
	body []byte,
	headers map[string]string,
) (*http.Response, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		return nil, fmt.Errorf("sync: build %s %s: %w", method, target, err)
	}
	if body != nil {
		req.ContentLength = int64(len(body))
		req.GetBody = func() (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(body)), nil
		}
	}
	if c.cfg.Username != "" || c.cfg.Password != "" {
		req.SetBasicAuth(c.cfg.Username, c.cfg.Password)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	return client.Do(req)
}

func (c *WebDAVClient) do(
	ctx context.Context,
	method, target string,
	body []byte,
	headers map[string]string,
) (*http.Response, error) {
	var lastErr error
	for attempt := 0; attempt < webdavMaxAttempts; attempt++ {
		if attempt > 0 {
			wait := retryBackoff(attempt, lastErr)
			if err := c.cfg.Sleep(ctx, wait); err != nil {
				return nil, err
			}
		}

		primary, secondary, primaryIsProxy, err := c.resolveLegs()
		if err != nil {
			return nil, err
		}

		resp, err := c.doOnce(ctx, primary, method, target, body, headers)
		// If the proxy leg itself returns 502/504 Bad Gateway (e.g. broken node)
		// and a direct leg is available, let the secondary direct leg try immediately.
		if err == nil && primaryIsProxy && secondary != nil &&
			(resp.StatusCode == http.StatusBadGateway || resp.StatusCode == http.StatusGatewayTimeout) {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
			resp.Body.Close()
			err = fmt.Errorf("proxy leg answered HTTP %d", resp.StatusCode)
			resp = nil
		}

		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if secondary != nil {
				fbResp, fbErr := c.doOnce(ctx, secondary, method, target, body, headers)
				if fbErr == nil {
					c.useProxy = !primaryIsProxy
					resp = fbResp
				} else {
					if ctx.Err() != nil {
						return nil, ctx.Err()
					}
					lastErr = fmt.Errorf("%w (fallback leg: %v)", err, fbErr)
					continue
				}
			} else {
				lastErr = err
				continue
			}
		}

		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			ra := parseRetryAfterSeconds(resp.Header.Get("Retry-After"))
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
			resp.Body.Close()
			lastErr = &httpRetryError{code: resp.StatusCode, retryAfter: ra}
			continue
		}
		return resp, nil
	}
	return nil, fmt.Errorf("sync: %s %s failed: %w", method, target, lastErr)
}

type httpRetryError struct {
	code       int
	retryAfter time.Duration
}

func (e *httpRetryError) Error() string {
	return fmt.Sprintf("HTTP %d", e.code)
}

func retryBackoff(attempt int, lastErr error) time.Duration {
	var re *httpRetryError
	if errors.As(lastErr, &re) && re.retryAfter > 0 {
		if re.retryAfter > 10*time.Second {
			return 10 * time.Second
		}
		return re.retryAfter
	}
	d := time.Duration(1<<uint(attempt-1)) * 300 * time.Millisecond
	if d > 3*time.Second {
		d = 3 * time.Second
	}
	return d
}

func parseRetryAfterSeconds(v string) time.Duration {
	sec, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || sec <= 0 {
		return 0
	}
	return time.Duration(sec) * time.Second
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
