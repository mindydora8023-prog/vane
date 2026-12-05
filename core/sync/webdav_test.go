package sync

// A WebDAV server that is deliberately awkward, because the real ones are.
//
// Each behaviour below is a difference a real server has: MKCOL on an existing collection
// answering 405 or 301, a trailing slash mattering, MOVE being refused, a 429 with a
// Retry-After. A client tested only against the happy path works until it meets the first
// server that is not the one it was written against.
//
// The fake serves a map of path to bytes and each test chooses how it misbehaves. Nothing
// here reaches the network: httptest binds loopback and the test closes it.

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeDAV is an in-memory collection.
type fakeDAV struct {
	mu sync.Mutex
	// files is every stored path, keyed by its cleaned form without a trailing slash.
	files map[string][]byte
	// dirs are the collections that exist.
	dirs map[string]bool

	// mkcolExisting is the answer to MKCOL on a collection that exists.
	mkcolExisting int
	// moveRefused makes MOVE fail with this status (0 means it works).
	moveRefused int
	// tempPutRefused makes PUT to a dot-named temp path fail with this status.
	//
	// Some servers refuse a leading-dot name, which is why the direct write is a
	// fallback rather than an impossible case.
	tempPutRefused int
	// rateLimitFirst makes the first n requests answer 429.
	rateLimitFirst int
	// retryAfter is the Retry-After header sent with a 429.
	retryAfter string
	// failWith answers every request with this status (0 means never).
	failWith int

	// requests records every method and path, for assertions about retries.
	requests []string
}

func newFakeDAV() *fakeDAV {
	return &fakeDAV{
		files:         map[string][]byte{},
		dirs:          map[string]bool{},
		mkcolExisting: http.StatusMethodNotAllowed,
	}
}

func (d *fakeDAV) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.requests = append(d.requests, r.Method+" "+r.URL.Path)

	if d.rateLimitFirst > 0 {
		d.rateLimitFirst--
		if d.retryAfter != "" {
			w.Header().Set("Retry-After", d.retryAfter)
		}
		w.WriteHeader(http.StatusTooManyRequests)
		return
	}
	if d.failWith != 0 {
		w.WriteHeader(d.failWith)
		return
	}

	clean := strings.TrimSuffix(r.URL.Path, "/")
	hadTrailingSlash := strings.HasSuffix(r.URL.Path, "/")

	switch r.Method {
	case "MKCOL":
		if d.dirs[clean] {
			w.WriteHeader(d.mkcolExisting)
			return
		}
		d.dirs[clean] = true
		w.WriteHeader(http.StatusCreated)

	case http.MethodGet:
		body, ok := d.files[clean]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)

	case http.MethodPut:
		if hadTrailingSlash {
			w.WriteHeader(http.StatusConflict)
			return
		}
		if d.tempPutRefused != 0 && strings.Contains(clean, ".tmp-") {
			w.WriteHeader(d.tempPutRefused)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, existed := d.files[clean]
		d.files[clean] = body
		if existed {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusCreated)

	case "MOVE":
		if d.moveRefused != 0 {
			w.WriteHeader(d.moveRefused)
			return
		}
		destination := r.Header.Get("Destination")
		if destination == "" {
			// A real server refuses a MOVE with no destination, and so does this one:
			// the header is how the target is named.
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		// The path part of the destination, which is what the map is keyed by.
		destPath := destination
		if i := strings.Index(destPath, "://"); i >= 0 {
			destPath = destPath[i+3:]
			if j := strings.Index(destPath, "/"); j >= 0 {
				destPath = destPath[j:]
			}
		}
		destPath = strings.TrimSuffix(destPath, "/")
		body, ok := d.files[clean]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		d.files[destPath] = body
		delete(d.files, clean)
		w.WriteHeader(http.StatusCreated)

	case http.MethodDelete:
		delete(d.files, clean)
		w.WriteHeader(http.StatusNoContent)

	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

// snapshot of the requests, for assertions.
func (d *fakeDAV) log() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.requests...)
}

func (d *fakeDAV) file(path string) ([]byte, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	body, ok := d.files[strings.TrimSuffix(path, "/")]
	return body, ok
}

func (d *fakeDAV) setFile(path string, body []byte) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.files[strings.TrimSuffix(path, "/")] = body
}

// clientFor returns a client pointed at server, with an instant sleep.
func clientFor(t *testing.T, server *httptest.Server, remotePath string) *Client {
	t.Helper()
	client, err := NewClient(WebDAVConfig{
		BaseURL:    server.URL,
		RemotePath: remotePath,
		Username:   "user",
		Password:   "password",
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	// A test that slept through the backoff would take eight seconds per retry and teach
	// nothing: the waits are recorded instead of waited.
	client.Sleep = func(context.Context, time.Duration) error { return nil }
	return client
}

func TestEnsureDirCreatesEverySegment(t *testing.T) {
	dav := newFakeDAV()
	server := httptest.NewServer(dav)
	defer server.Close()

	client := clientFor(t, server, "/vane/deep/nested/shared.vane.enc")
	if err := client.EnsureDir(context.Background()); err != nil {
		t.Fatalf("EnsureDir: %v", err)
	}

	// One MKCOL per segment, in order: WebDAV's MKCOL requires the parent to exist, so a
	// single call on a fresh server fails.
	var mkcols []string
	for _, entry := range dav.log() {
		if strings.HasPrefix(entry, "MKCOL ") {
			mkcols = append(mkcols, strings.TrimPrefix(entry, "MKCOL "))
		}
	}
	want := []string{"/vane/", "/vane/deep/", "/vane/deep/nested/"}
	if len(mkcols) != len(want) {
		t.Fatalf("MKCOL paths = %v, want %v", mkcols, want)
	}
	for i := range want {
		if mkcols[i] != want[i] {
			t.Errorf("MKCOL %d = %q, want %q", i, mkcols[i], want[i])
		}
	}
}

func TestEnsureDirTreatsAlreadyThereAsSuccess(t *testing.T) {
	// 405 and 301 are both "the collection is there". Treating either as an error is the
	// classic bug: every sync after the first fails.
	for _, code := range []int{http.StatusMethodNotAllowed, http.StatusMovedPermanently, http.StatusFound} {
		t.Run(fmt.Sprintf("HTTP %d", code), func(t *testing.T) {
			dav := newFakeDAV()
			dav.dirs["/vane"] = true
			dav.mkcolExisting = code
			server := httptest.NewServer(dav)
			defer server.Close()

			client := clientFor(t, server, "/vane/shared.vane.enc")
			if err := client.EnsureDir(context.Background()); err != nil {
				t.Fatalf("an existing collection answering %d was treated as an error: %v", code, err)
			}
		})
	}
}

func TestPutAtomicUsesTempAndMove(t *testing.T) {
	dav := newFakeDAV()
	server := httptest.NewServer(dav)
	defer server.Close()

	client := clientFor(t, server, "/vane/shared.vane.enc")
	if err := client.PutAtomic(context.Background(), []byte("sealed")); err != nil {
		t.Fatalf("PutAtomic: %v", err)
	}

	// The final path holds the bytes, and no temp file was left behind.
	body, ok := dav.file("/vane/shared.vane.enc")
	if !ok {
		t.Fatal("the snapshot is not at its final path")
	}
	if string(body) != "sealed" {
		t.Errorf("bytes = %q, want sealed", body)
	}
	for path := range dav.files {
		if strings.Contains(path, ".tmp-") {
			t.Errorf("a temp file was left behind: %s", path)
		}
	}

	// The order is the contract: the PUT went to the temp path, and the MOVE is what
	// made it visible.
	var sawTempPut, sawMove bool
	for _, entry := range dav.log() {
		if strings.HasPrefix(entry, "PUT ") && strings.Contains(entry, ".tmp-") {
			sawTempPut = true
		}
		if strings.HasPrefix(entry, "MOVE ") && strings.Contains(entry, ".tmp-") {
			sawMove = true
		}
	}
	if !sawTempPut {
		t.Error("the upload did not go to a temp file first")
	}
	if !sawMove {
		t.Error("the temp file was not moved into place")
	}
}

func TestPutAtomicFallsBackWhenMoveIsRefused(t *testing.T) {
	// ownCloud's MOVE refuses without a Destination it can parse, and some servers do not
	// implement it at all. A direct PUT is no worse than what every client did before
	// MOVE existed, so it is the fallback.
	for _, code := range []int{
		http.StatusMethodNotAllowed,
		http.StatusNotImplemented,
		http.StatusForbidden,
		http.StatusBadRequest,
	} {
		t.Run(fmt.Sprintf("MOVE %d", code), func(t *testing.T) {
			dav := newFakeDAV()
			dav.moveRefused = code
			server := httptest.NewServer(dav)
			defer server.Close()

			client := clientFor(t, server, "/vane/shared.vane.enc")
			if err := client.PutAtomic(context.Background(), []byte("sealed")); err != nil {
				t.Fatalf("a refused MOVE should have fallen back to a direct PUT: %v", err)
			}

			body, ok := dav.file("/vane/shared.vane.enc")
			if !ok || string(body) != "sealed" {
				t.Fatalf("the fallback did not write the snapshot: %q, ok=%v", body, ok)
			}
			// The temp file was cleaned up: a leftover on every sync would accumulate.
			for path := range dav.files {
				if strings.Contains(path, ".tmp-") {
					t.Errorf("the temp file was not cleaned up after the fallback: %s", path)
				}
			}
		})
	}
}

func TestPutAtomicRetries429ThenSucceeds(t *testing.T) {
	dav := newFakeDAV()
	dav.rateLimitFirst = 2
	dav.retryAfter = "1"
	server := httptest.NewServer(dav)
	defer server.Close()

	client := clientFor(t, server, "/vane/shared.vane.enc")
	// The waits are recorded rather than slept, so the test can assert the header was
	// honoured without taking a second.
	var waits []time.Duration
	client.Sleep = func(_ context.Context, d time.Duration) error {
		waits = append(waits, d)
		return nil
	}

	if err := client.PutAtomic(context.Background(), []byte("sealed")); err != nil {
		t.Fatalf("PutAtomic: %v", err)
	}
	if _, ok := dav.file("/vane/shared.vane.enc"); !ok {
		t.Fatal("the snapshot did not land after the retries")
	}
	// Two retries, and the server's Retry-After was used rather than the exponential
	// default.
	if len(waits) < 2 {
		t.Fatalf("waits = %v, want at least two retries", waits)
	}
	if waits[0] != time.Second {
		t.Errorf("first wait = %v, want 1s from Retry-After", waits[0])
	}
}

func TestPutAtomicGivesUpAfterTheAttemptBudget(t *testing.T) {
	// A server that is rate limiting forever must produce an error, not a loop. The
	// budget is what makes a stuck sync a message rather than a hung window.
	dav := newFakeDAV()
	dav.rateLimitFirst = 100
	server := httptest.NewServer(dav)
	defer server.Close()

	client := clientFor(t, server, "/vane/shared.vane.enc")
	client.Sleep = func(context.Context, time.Duration) error { return nil }

	err := client.PutAtomic(context.Background(), []byte("sealed"))
	if err == nil {
		t.Fatal("a permanently rate-limited server should produce an error")
	}
	if !strings.Contains(err.Error(), "429") {
		t.Errorf("the error should name the status: %v", err)
	}

	// Bounded: the budget is four attempts per request. Without the bound this test
	// would never return.
	if got := len(dav.log()); got > maxAttempts*4 {
		t.Errorf("%d requests, which is more than the attempt budget allows", got)
	}
}

func TestPutAtomicDoesNotRetryACredentialFailure(t *testing.T) {
	// 401 is not "not now": retrying it would delay the message the user needs, which is
	// that the password is wrong.
	dav := newFakeDAV()
	dav.failWith = http.StatusUnauthorized
	server := httptest.NewServer(dav)
	defer server.Close()

	client := clientFor(t, server, "/vane/shared.vane.enc")
	client.Sleep = func(context.Context, time.Duration) error {
		t.Error("a 401 was retried")
		return nil
	}

	if err := client.PutAtomic(context.Background(), []byte("sealed")); err == nil {
		t.Fatal("a 401 should fail")
	}
}

func TestGetDistinguishesNotFoundFromABrokenServer(t *testing.T) {
	dav := newFakeDAV()
	server := httptest.NewServer(dav)
	defer server.Close()
	client := clientFor(t, server, "/vane/shared.vane.enc")

	// Absent is not an error: the first sync is a push.
	body, found, err := client.Get(context.Background())
	if err != nil {
		t.Fatalf("Get on an empty server: %v", err)
	}
	if found || body != nil {
		t.Errorf("found=%v body=%q, want absent", found, body)
	}

	dav.setFile("/vane/shared.vane.enc", []byte("sealed"))
	body, found, err = client.Get(context.Background())
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !found || string(body) != "sealed" {
		t.Errorf("found=%v body=%q, want sealed", found, body)
	}
}

func TestGetRefusesABadCredential(t *testing.T) {
	dav := newFakeDAV()
	dav.failWith = http.StatusForbidden
	server := httptest.NewServer(dav)
	defer server.Close()

	client := clientFor(t, server, "/vane/shared.vane.enc")
	if _, _, err := client.Get(context.Background()); err == nil {
		t.Fatal("a 403 should be reported")
	}
}

func TestPathNormalisation(t *testing.T) {
	// A path pasted from a browser often has no leading slash and sometimes has a
	// Windows separator. Both are normalised rather than refused.
	cases := map[string]string{
		"":                        DefaultRemotePath,
		"/vane/shared.vane.enc":   "/vane/shared.vane.enc",
		"vane/shared.vane.enc":    "/vane/shared.vane.enc",
		`vane\shared.vane.enc`:    "/vane/shared.vane.enc",
		"/vane//shared.vane.enc":  "/vane/shared.vane.enc",
		"/vane/./shared.vane.enc": "/vane/shared.vane.enc",
	}
	for input, want := range cases {
		client, err := NewClient(WebDAVConfig{BaseURL: "https://dav.example.com", RemotePath: input})
		if err != nil {
			t.Fatalf("NewClient(%q): %v", input, err)
		}
		if got := client.filePath(); got != want {
			t.Errorf("filePath(%q) = %q, want %q", input, got, want)
		}
		// The directory URL always ends in a slash, which is significant to Nextcloud.
		if !strings.HasSuffix(client.dirURL(), "/") {
			t.Errorf("dirURL(%q) = %q, want a trailing slash", input, client.dirURL())
		}
	}
}

func TestNewClientRefusesANonHTTPURL(t *testing.T) {
	for _, url := range []string{"", "   ", "ftp://dav.example.com", "dav.example.com/path", "file:///C:/vane"} {
		if _, err := NewClient(WebDAVConfig{BaseURL: url}); err == nil {
			t.Errorf("NewClient(%q) should have been refused", url)
		}
	}
}

func TestRetryAfterParsing(t *testing.T) {
	cases := map[string]time.Duration{
		"":         0,
		"0":        0,
		"-1":       0,
		"1":        time.Second,
		"30":       30 * time.Second,
		"nonsense": 0,
		// A date is not read as a duration: a clock-skewed date is a worse wait than
		// the exponential default.
		"Wed, 21 Oct 2015 07:28:00 GMT": 0,
	}
	for input, want := range cases {
		if got := parseRetryAfter(input); got != want {
			t.Errorf("parseRetryAfter(%q) = %v, want %v", input, got, want)
		}
	}
}

func TestBackoffIsBounded(t *testing.T) {
	// The exponential default must not grow past the clamp: a fifth attempt that waited a
	// minute would be indistinguishable from a hang.
	for attempt := 1; attempt <= 10; attempt++ {
		if got := backoff(attempt, nil); got > 8*time.Second {
			t.Fatalf("backoff(%d) = %v, which is over the clamp", attempt, got)
		}
	}
	// And a server's own Retry-After is clamped too.
	se := &statusError{Code: http.StatusTooManyRequests, RetryAfter: time.Hour}
	if got := backoff(1, se); got > 15*time.Second {
		t.Fatalf("backoff honoured an hour-long Retry-After: %v", got)
	}
}

// TestClientFallsBackToProxyOnDirectFailure is the Android case.
//
// Vane is excluded from its own tunnel, so its sockets leave the phone directly; a WebDAV
// server reachable only through the tunnel therefore fails on the direct leg and has to be
// retried through the mixed port. The body matters more than the status: a PUT that lost
// its bytes would overwrite a good snapshot with an empty file.
func TestClientFallsBackToProxyOnDirectFailure(t *testing.T) {
	dav := newFakeDAV()
	var proxyHits atomic.Int32
	proxyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyHits.Add(1)
		dav.ServeHTTP(w, r)
	}))
	defer proxyServer.Close()

	// A closed loopback port: the direct leg fails at connect, instantly.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	deadAddr := ln.Addr().String()
	ln.Close()

	client, err := NewClient(WebDAVConfig{
		BaseURL:    "http://" + deadAddr,
		RemotePath: "/vane/shared.vane.enc",
		Username:   "user",
		Password:   "password",
		ProxyAddr:  strings.TrimPrefix(proxyServer.URL, "http://"),
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	client.Sleep = func(context.Context, time.Duration) error { return nil }

	payload := []byte("vane-sync-v1-envelope-bytes-that-must-survive-the-fallback")
	if err := client.PutAtomic(context.Background(), payload); err != nil {
		t.Fatalf("PutAtomic through the proxy fallback: %v", err)
	}
	if !client.useProxy {
		t.Error("useProxy did not latch after the direct leg failed")
	}

	stored, ok := dav.file("/vane/shared.vane.enc")
	if !ok {
		t.Fatal("the snapshot did not land on the remote")
	}
	if len(stored) == 0 {
		t.Fatal("the fallback uploaded a zero-byte snapshot")
	}
	if string(stored) != string(payload) {
		t.Fatalf("stored %d bytes, want %d; the body was not replayed", len(stored), len(payload))
	}

	// A later call rides the latched leg directly and still reads the same bytes.
	got, found, err := client.Get(context.Background())
	if err != nil {
		t.Fatalf("Get on the latched proxy leg: %v", err)
	}
	if !found || string(got) != string(payload) {
		t.Fatalf("Get found=%v len=%d, want the pushed payload", found, len(got))
	}
	if proxyHits.Load() < 2 {
		t.Errorf("proxy saw %d requests; the fallback did not carry the work", proxyHits.Load())
	}
}

// TestClientFallsBackToProxyOnDirectHeaderTimeout covers the slower failure: a direct leg
// that connects and then stalls. The per-leg header timeout is what makes that survivable
// rather than a full-minute wait before the proxy is even tried.
func TestClientFallsBackToProxyOnDirectHeaderTimeout(t *testing.T) {
	origHeader, origDirect := legResponseHeaderTimeout, directFallbackTimeout
	legResponseHeaderTimeout = 150 * time.Millisecond
	directFallbackTimeout = 400 * time.Millisecond
	t.Cleanup(func() {
		legResponseHeaderTimeout = origHeader
		directFallbackTimeout = origDirect
	})

	stalled := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(3 * time.Second):
		}
	}))
	defer stalled.Close()

	dav := newFakeDAV()
	dav.setFile("/vane/shared.vane.enc", []byte("served-through-the-proxy"))
	proxyServer := httptest.NewServer(dav)
	defer proxyServer.Close()

	client, err := NewClient(WebDAVConfig{
		BaseURL:    stalled.URL,
		RemotePath: "/vane/shared.vane.enc",
		ProxyAddr:  strings.TrimPrefix(proxyServer.URL, "http://"),
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	client.Sleep = func(context.Context, time.Duration) error { return nil }

	body, found, err := client.Get(context.Background())
	if err != nil {
		t.Fatalf("Get after a stalled direct leg: %v", err)
	}
	if !found || string(body) != "served-through-the-proxy" {
		t.Fatalf("Get = (%q, %v), want the proxy's copy", body, found)
	}
	if !client.useProxy {
		t.Error("useProxy did not latch after the direct header timeout")
	}
}

// TestPutAtomicFallsBackWithIntactBody pins the two repair paths of an upload, and the one
// refusal that must never take them.
func TestPutAtomicFallsBackWithIntactBody(t *testing.T) {
	payload := []byte("sealed-envelope-body-that-must-arrive-whole")

	t.Run("empty body is refused", func(t *testing.T) {
		dav := newFakeDAV()
		server := httptest.NewServer(dav)
		defer server.Close()
		if err := clientFor(t, server, "/vane/shared.vane.enc").PutAtomic(context.Background(), nil); err == nil {
			t.Fatal("an empty body should be refused rather than truncating the remote")
		}
		if len(dav.log()) != 0 {
			t.Error("an empty body reached the server")
		}
	})

	// Servers that refuse MOVE for a reason other than "not implemented" - a refused
	// overwrite, a Destination they cannot parse - still get the direct write.
	for _, code := range []int{
		http.StatusConflict,
		http.StatusPreconditionFailed,
		http.StatusUnprocessableEntity,
		http.StatusMovedPermanently,
		http.StatusFound,
	} {
		t.Run(fmt.Sprintf("MOVE %d", code), func(t *testing.T) {
			dav := newFakeDAV()
			dav.moveRefused = code
			server := httptest.NewServer(dav)
			defer server.Close()

			if err := clientFor(t, server, "/vane/shared.vane.enc").PutAtomic(context.Background(), payload); err != nil {
				t.Fatalf("a refused MOVE (%d) should fall back to a direct PUT: %v", code, err)
			}
			got, ok := dav.file("/vane/shared.vane.enc")
			if !ok || string(got) != string(payload) {
				t.Fatalf("stored %d bytes, want %d whole", len(got), len(payload))
			}
		})
	}

	t.Run("temp PUT 403", func(t *testing.T) {
		dav := newFakeDAV()
		dav.tempPutRefused = http.StatusForbidden
		server := httptest.NewServer(dav)
		defer server.Close()

		if err := clientFor(t, server, "/vane/shared.vane.enc").PutAtomic(context.Background(), payload); err != nil {
			t.Fatalf("a server that refuses a dot-named temp file should still accept the write: %v", err)
		}
		got, ok := dav.file("/vane/shared.vane.enc")
		if !ok || string(got) != string(payload) {
			t.Fatalf("stored %d bytes, want %d whole", len(got), len(payload))
		}
	})

	t.Run("MOVE 401 does not fall back", func(t *testing.T) {
		dav := newFakeDAV()
		dav.moveRefused = http.StatusUnauthorized
		server := httptest.NewServer(dav)
		defer server.Close()

		if err := clientFor(t, server, "/vane/shared.vane.enc").PutAtomic(context.Background(), payload); err == nil {
			t.Fatal("a credential failure should be reported, not retried as a direct write")
		}
		if _, ok := dav.file("/vane/shared.vane.enc"); ok {
			t.Error("a 401 was retried and wrote the final path")
		}
	})
}
