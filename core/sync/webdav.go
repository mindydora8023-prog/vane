package sync

// Talking to a WebDAV server without assuming it is a good one.
//
// Every major server differs in the details that matter here, and each difference has
// cost a user a stuck sync in some other client:
//
//	MKCOL on a collection that exists answers 405 on most servers and 301 on some.
//	Both mean "it is there", and treating either as a failure makes the first sync
//	impossible.
//
//	A trailing slash on a collection URL is significant on Nextcloud and harmless
//	everywhere, so collection URLs are normalised to have one.
//
//	MOVE is atomic and is what makes an upload crash-safe, but ownCloud's MOVE refuses
//	without a Destination header it can parse and some servers do not allow it at all.
//	So the temp-file upload is a preference, not the only path.
//
// And a 429 is not a failure: it is the server asking for time, and honouring its
// Retry-After is the difference between giving up and succeeding a second later.

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"
)

// DefaultRemotePath is where a snapshot is kept when the user names no file.
//
// One file, not a directory: the snapshot is a single document, and a directory of
// per-device files would need a merge protocol where a single file needs only a conflict
// prompt.
const DefaultRemotePath = "/vane/shared.vane.enc"

// WebDAVConfig is one server.
type WebDAVConfig struct {
	// BaseURL is the collection the snapshot lives in, e.g.
	// https://dav.example.com/remote.php/dav/files/me.
	BaseURL string
	// RemotePath is the file inside it. Empty means DefaultRemotePath.
	RemotePath string
	Username   string
	Password   string
}

// maxAttempts bounds the retries. Four is a small number on purpose: a sync that keeps
// trying while a user watches is worse than one that reports the server's reason.
const maxAttempts = 4

// Client talks to one WebDAV server.
type Client struct {
	cfg WebDAVConfig
	// HTTPClient may be replaced by a test. Nil means one built from the config.
	HTTPClient *http.Client
	// Sleep is how the backoff waits. It is a field so a test can make four attempts
	// take no time, rather than sleeping through the backoff it is checking.
	Sleep func(ctx context.Context, d time.Duration) error
}

// NewClient returns a client for cfg.
func NewClient(cfg WebDAVConfig) (*Client, error) {
	if strings.TrimSpace(cfg.BaseURL) == "" {
		return nil, errors.New("sync: no WebDAV URL")
	}
	parsed, err := url.Parse(cfg.BaseURL)
	if err != nil {
		return nil, fmt.Errorf("sync: bad WebDAV URL: %w", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, fmt.Errorf("sync: WebDAV URL must be http or https, not %q", parsed.Scheme)
	}
	if parsed.Host == "" {
		return nil, errors.New("sync: the WebDAV URL has no host")
	}
	return &Client{cfg: cfg, Sleep: sleepContext}, nil
}

// sleepContext waits for d or until ctx is done.
func sleepContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// filePath is the normalised remote path, with a leading slash and no trailing one.
func (c *Client) filePath() string {
	remote := strings.TrimSpace(c.cfg.RemotePath)
	if remote == "" {
		remote = DefaultRemotePath
	}
	remote = strings.ReplaceAll(remote, `\`, "/")
	if !strings.HasPrefix(remote, "/") {
		remote = "/" + remote
	}
	return path.Clean(remote)
}

// fileURL is the absolute URL of the snapshot.
func (c *Client) fileURL() string {
	return strings.TrimRight(c.cfg.BaseURL, "/") + c.filePath()
}

// dirURL is the absolute URL of the collection holding it, with a trailing slash.
func (c *Client) dirURL() string {
	dir := path.Dir(c.filePath())
	if !strings.HasSuffix(dir, "/") {
		dir += "/"
	}
	return strings.TrimRight(c.cfg.BaseURL, "/") + dir
}

// httpClient returns the client to use.
func (c *Client) httpClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return &http.Client{
		Timeout: 60 * time.Second,
		// A redirect from a WebDAV server is a configuration mistake, and following
		// one would turn a wrong URL into a silent write somewhere else.
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// do performs one request with the backoff policy, and returns the response.
//
// The caller closes the body. A retryable answer is consumed and discarded here so the
// connection can be reused; a response the caller needs is theirs.
func (c *Client) do(ctx context.Context, method, target string, body []byte, headers map[string]string) (*http.Response, error) {
	var lastErr error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if attempt > 0 {
			wait := backoff(attempt, lastErr)
			if err := c.sleep(ctx, wait); err != nil {
				return nil, err
			}
		}

		var reader io.Reader
		if body != nil {
			reader = bytes.NewReader(body)
		}
		req, err := http.NewRequestWithContext(ctx, method, target, reader)
		if err != nil {
			return nil, fmt.Errorf("sync: build %s %s: %w", method, target, err)
		}
		if c.cfg.Username != "" || c.cfg.Password != "" {
			req.SetBasicAuth(c.cfg.Username, c.cfg.Password)
		}
		for name, value := range headers {
			req.Header.Set(name, value)
		}

		resp, err := c.httpClient().Do(req)
		if err != nil {
			// A transport failure is transient until the context says otherwise: a
			// dropped connection mid-sync is exactly what a retry is for.
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			lastErr = err
			continue
		}

		if retryable(resp.StatusCode) {
			retryAfter := parseRetryAfter(resp.Header.Get("Retry-After"))
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
			resp.Body.Close()
			lastErr = &statusError{Code: resp.StatusCode, RetryAfter: retryAfter}
			continue
		}
		return resp, nil
	}
	if lastErr == nil {
		return nil, fmt.Errorf("sync: %s %s gave no answer", method, target)
	}
	return nil, fmt.Errorf("sync: %s %s: %w", method, target, lastErr)
}

// sleep waits for d, tolerating a client built without a Sleep function.
func (c *Client) sleep(ctx context.Context, d time.Duration) error {
	if c.Sleep != nil {
		return c.Sleep(ctx, d)
	}
	return sleepContext(ctx, d)
}

// statusError is a retryable non-2xx answer.
type statusError struct {
	Code       int
	RetryAfter time.Duration
}

func (e *statusError) Error() string {
	if e.Code == http.StatusTooManyRequests {
		return fmt.Sprintf("sync: the server is rate limiting (HTTP %d); try again later", e.Code)
	}
	return fmt.Sprintf("sync: the server answered HTTP %d", e.Code)
}

// retryable reports whether an answer is worth another attempt.
//
// 429 and 5xx are the server saying "not now". Everything else - 400, 401, 403, 404,
// 405 - is a request or a credential that will fail the same way next time, and retrying
// it would only delay the message the user needs.
func retryable(code int) bool {
	return code == http.StatusTooManyRequests || code >= 500
}

// backoff is the wait before attempt number n (1-based).
func backoff(attempt int, lastErr error) time.Duration {
	// The server's own Retry-After wins when it gave one, clamped so a hostile value
	// cannot stall the sync for an hour.
	var se *statusError
	if errors.As(lastErr, &se) && se.RetryAfter > 0 {
		if se.RetryAfter > 15*time.Second {
			return 15 * time.Second
		}
		return se.RetryAfter
	}
	wait := time.Duration(1<<uint(attempt-1)) * 500 * time.Millisecond
	if wait > 8*time.Second {
		wait = 8 * time.Second
	}
	return wait
}

// parseRetryAfter reads a Retry-After header in seconds. A date form is not used: the
// header is almost always a small integer, and a clock-skewed date is a worse wait than
// the exponential default.
func parseRetryAfter(value string) time.Duration {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	seconds, err := strconv.Atoi(value)
	if err != nil || seconds <= 0 {
		return 0
	}
	return time.Duration(seconds) * time.Second
}

// EnsureDir creates the collection, one segment at a time.
//
// Step by step rather than one MKCOL of the full path: WebDAV's MKCOL requires the parent
// to exist, so a single call on a fresh server fails for every segment above the last.
// "Already there" is 405 on most servers and 301 on a few; both are success.
func (c *Client) EnsureDir(ctx context.Context) error {
	filePath := c.filePath()
	dir := path.Dir(filePath)
	if dir == "/" || dir == "." {
		return nil
	}

	base := strings.TrimRight(c.cfg.BaseURL, "/")
	var current string
	for _, segment := range strings.Split(strings.TrimPrefix(dir, "/"), "/") {
		if segment == "" {
			continue
		}
		current = current + "/" + segment
		target := base + current + "/"

		resp, err := c.do(ctx, "MKCOL", target, nil, nil)
		if err != nil {
			return err
		}
		code := resp.StatusCode
		resp.Body.Close()
		switch {
		case code >= 200 && code < 300:
			// Created.
		case code == http.StatusMethodNotAllowed || code == http.StatusMovedPermanently ||
			code == http.StatusFound:
			// Already a collection. This is the normal path on every sync after the
			// first, and treating it as an error is the classic WebDAV client bug.
		default:
			return fmt.Errorf("sync: create %s: the server answered HTTP %d", target, code)
		}
	}
	return nil
}

// Get reads the snapshot. The bool is false when the file does not exist yet.
func (c *Client) Get(ctx context.Context) ([]byte, bool, error) {
	resp, err := c.do(ctx, http.MethodGet, c.fileURL(), nil, nil)
	if err != nil {
		return nil, false, err
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
		body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
		if err != nil {
			return nil, false, fmt.Errorf("sync: read the snapshot: %w", err)
		}
		return body, true, nil
	case http.StatusNotFound:
		return nil, false, nil
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, false, fmt.Errorf("sync: the server refused the credentials (HTTP %d)", resp.StatusCode)
	default:
		return nil, false, fmt.Errorf("sync: read the snapshot: the server answered HTTP %d", resp.StatusCode)
	}
}

// PutAtomic writes the snapshot.
//
// The temp file and the MOVE are a preference: a PUT is not atomic, so a crash mid-upload
// leaves a truncated file that the next sync would read as a corrupt snapshot. MOVE is
// atomic, which is why it is tried first. A server that refuses MOVE gets a direct PUT,
// which is no worse than what every client did before MOVE existed.
func (c *Client) PutAtomic(ctx context.Context, data []byte) error {
	if err := c.EnsureDir(ctx); err != nil {
		return err
	}

	tempURL, err := c.tempURL()
	if err != nil {
		return err
	}
	headers := map[string]string{"Content-Type": "application/octet-stream"}

	resp, err := c.do(ctx, http.MethodPut, tempURL, data, headers)
	if err != nil {
		return err
	}
	code := resp.StatusCode
	resp.Body.Close()
	if !putSucceeded(code) {
		return fmt.Errorf("sync: upload the snapshot: the server answered HTTP %d", code)
	}

	// MOVE the temp file into place. Destination must be an absolute URL on most
	// servers, and a URL on the same origin as the request.
	moveResp, err := c.do(ctx, "MOVE", tempURL, nil, map[string]string{
		"Destination": c.fileURL(),
		"Overwrite":   "T",
	})
	if err == nil {
		code = moveResp.StatusCode
		moveResp.Body.Close()
		switch {
		case putSucceeded(code):
			return nil
		case code == http.StatusMethodNotAllowed || code == http.StatusNotImplemented ||
			code == http.StatusForbidden || code == http.StatusBadRequest:
			// This server will not move. Fall through to the direct write.
		default:
			return fmt.Errorf("sync: move the snapshot into place: the server answered HTTP %d", code)
		}
	}

	// Best-effort cleanup: a temp file left behind is untidy, not broken.
	c.deleteQuietly(ctx, tempURL)

	resp, err = c.do(ctx, http.MethodPut, c.fileURL(), data, headers)
	if err != nil {
		return err
	}
	code = resp.StatusCode
	resp.Body.Close()
	if !putSucceeded(code) {
		return fmt.Errorf("sync: upload the snapshot: the server answered HTTP %d", code)
	}
	return nil
}

// tempURL is a sibling of the snapshot, named so a leftover is obviously Vane's.
func (c *Client) tempURL() (string, error) {
	var nonce [8]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return "", fmt.Errorf("sync: generate a temp name: %w", err)
	}
	dir := strings.TrimSuffix(c.dirURL(), "/")
	name := path.Base(c.filePath())
	return dir + "/." + name + ".tmp-" + hex.EncodeToString(nonce[:]), nil
}

// deleteQuietly removes a temp file, ignoring every outcome.
func (c *Client) deleteQuietly(ctx context.Context, target string) {
	resp, err := c.do(ctx, http.MethodDelete, target, nil, nil)
	if err != nil {
		return
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
	resp.Body.Close()
}

// putSucceeded reports whether an answer means the write landed.
//
// 201 Created and 204 No Content are both success: a server that had the file already
// answers 204, and treating that as a failure would make every second sync fail.
func putSucceeded(code int) bool {
	return code == http.StatusOK || code == http.StatusCreated || code == http.StatusNoContent
}

// TestConnection proves the URL, the credentials and the collection in one round trip.
func (c *Client) TestConnection(ctx context.Context) error {
	if err := c.EnsureDir(ctx); err != nil {
		return err
	}
	if _, _, err := c.Get(ctx); err != nil {
		return err
	}
	return nil
}
