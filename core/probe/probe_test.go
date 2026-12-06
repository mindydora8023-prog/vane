package probe

// The tests use httptest and a stub prober: nothing here reaches the internet, and
// nothing here talks to a real proxy. That is the point - a speed test that depended
// on a network would be a test that fails on a train.

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// directProber is an HTTPProber with no proxy, for tests that talk to a local server.
func directProber(expected string, timeout time.Duration) *HTTPProber {
	return &HTTPProber{
		Expected: expected,
		Timeout:  timeout,
		Client: &http.Client{
			Timeout: timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

func TestProbeClassifiesAnswers(t *testing.T) {
	cases := []struct {
		name       string
		status     int
		expected   string
		want       Status
		wantReason bool
	}{
		{"a 204 is ok by default", http.StatusNoContent, "", StatusOK, false},
		{"a 200 is ok by default", http.StatusOK, "", StatusOK, false},
		{"an expected 401 is ok", http.StatusUnauthorized, "401", StatusOK, false},
		// An API answers 401 to any request without a key. A node that gets one is
		// working, so 401 is not a refusal unless the route says it is: only 403 is
		// the default, and it is what a site sends to a place it does not serve.
		{"a 401 is an error when 2xx was expected", http.StatusUnauthorized, "", StatusError, true},
		{"a 403 is a refusal", http.StatusForbidden, "", StatusRefused, true},
		{"a 403 stays a refusal even when 200 was named", http.StatusForbidden, "200", StatusRefused, true},
		{"a 404 is an error", http.StatusNotFound, "", StatusError, true},
		{"a 500 is an error", http.StatusInternalServerError, "", StatusError, true},
		{"a 204 matches a named range", http.StatusNoContent, "200-299", StatusOK, false},
		{"a 201 matches a named list", http.StatusCreated, "200,204", StatusError, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
			}))
			defer server.Close()

			result, err := directProber(tc.expected, 5*time.Second).
				Probe(context.Background(), "node-1", server.URL)
			if err != nil {
				t.Fatalf("probe: %v", err)
			}
			if result.Status != tc.want {
				t.Fatalf("status = %q, want %q (%+v)", result.Status, tc.want, result)
			}
			if result.HTTPStatus != tc.status {
				t.Errorf("HTTPStatus = %d, want %d", result.HTTPStatus, tc.status)
			}
			if tc.wantReason && result.Error == "" {
				t.Errorf("a %q result should explain itself: %+v", result.Status, result)
			}
			if result.TestedAt == 0 {
				t.Error("a result should carry a timestamp")
			}
		})
	}
}

func TestProbeMeasuresADelay(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(30 * time.Millisecond)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	result, err := directProber("", 5*time.Second).Probe(context.Background(), "slow", server.URL)
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if result.DelayMs < 25 {
		t.Errorf("delay = %d ms, want at least the server's 30 ms", result.DelayMs)
	}
}

func TestProbeReportsATimeoutAsItsOwnState(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(2 * time.Second)
	}))
	defer server.Close()

	result, err := directProber("", 150*time.Millisecond).Probe(context.Background(), "stuck", server.URL)
	if err != nil {
		t.Fatalf("a timeout should be a result, not an error: %v", err)
	}
	if result.Status != StatusTimeout {
		t.Fatalf("status = %q, want timeout (%+v)", result.Status, result)
	}
}

func TestProbeDoesNotFollowRedirects(t *testing.T) {
	// A redirect to a 200 would otherwise read as success and hide that the address
	// asked about is not the one that answered.
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()

	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer redirect.Close()

	result, err := directProber("", 5*time.Second).Probe(context.Background(), "n", redirect.URL)
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if result.HTTPStatus != http.StatusFound {
		t.Fatalf("HTTPStatus = %d, want 302: a redirect must not be followed", result.HTTPStatus)
	}
}

// stubProber records how many probes ran at once.
type stubProber struct {
	inFlight atomic.Int32
	peak     atomic.Int32
	delay    time.Duration
	fail     string
}

func (s *stubProber) Probe(ctx context.Context, node, testURL string) (Result, error) {
	now := s.inFlight.Add(1)
	for {
		peak := s.peak.Load()
		if now <= peak || s.peak.CompareAndSwap(peak, now) {
			break
		}
	}
	defer s.inFlight.Add(-1)

	if s.delay > 0 {
		select {
		case <-time.After(s.delay):
		case <-ctx.Done():
			return Result{Node: node, Status: StatusTimeout, Error: "已取消"}, nil
		}
	}
	if s.fail != "" && node == s.fail {
		return Result{Node: node, Status: StatusError, Error: "boom"}, errors.New("boom")
	}
	return Result{Node: node, Status: StatusOK, DelayMs: 10, HTTPStatus: 204}, nil
}

func TestQueueRespectsItsConcurrencyLimit(t *testing.T) {
	prober := &stubProber{delay: 40 * time.Millisecond}
	queue := &Queue{Prober: prober, Concurrency: 3}

	nodes := make([]string, 24)
	for i := range nodes {
		nodes[i] = "n" + string(rune('a'+i%26)) + "-" + string(rune('0'+i/26))
	}
	results := queue.Run(context.Background(), nodes, "http://example.invalid")

	if len(results) != len(nodes) {
		t.Fatalf("got %d results for %d nodes", len(results), len(nodes))
	}
	if peak := prober.peak.Load(); peak > 3 {
		t.Fatalf("peak concurrency = %d, want at most 3", peak)
	}
	for i, result := range results {
		if result.Node != nodes[i] {
			t.Fatalf("result %d is for %q, want %q: order must be preserved", i, result.Node, nodes[i])
		}
	}
}

func TestQueueClampsAnAbsurdConcurrency(t *testing.T) {
	prober := &stubProber{delay: 5 * time.Millisecond}
	queue := &Queue{Prober: prober, Concurrency: 10_000}

	nodes := []string{"a", "b", "c", "d", "e", "f", "g", "h"}
	queue.Run(context.Background(), nodes, "http://example.invalid")

	if peak := prober.peak.Load(); peak > MaxConcurrency {
		t.Fatalf("peak concurrency = %d, want at most %d", peak, MaxConcurrency)
	}
}

func TestQueueKeepsOneFailureFromStoppingTheRest(t *testing.T) {
	prober := &stubProber{fail: "bad"}
	queue := &Queue{Prober: prober, Concurrency: 4}

	results := queue.Run(context.Background(), []string{"good-1", "bad", "good-2"}, "http://example.invalid")
	if len(results) != 3 {
		t.Fatalf("got %d results, want 3", len(results))
	}
	if results[1].Status != StatusError {
		t.Errorf("the failing node should be an error, got %+v", results[1])
	}
	if results[0].Status != StatusOK || results[2].Status != StatusOK {
		t.Errorf("the other nodes should still be measured: %+v", results)
	}
}

func TestQueueHandlesNoNodesAndNoProber(t *testing.T) {
	queue := &Queue{Prober: &stubProber{}}
	if got := queue.Run(context.Background(), nil, "http://example.invalid"); len(got) != 0 {
		t.Fatalf("no nodes should mean no results, got %d", len(got))
	}

	bare := &Queue{}
	results := bare.Run(context.Background(), []string{"a"}, "http://example.invalid")
	if len(results) != 1 || results[0].Status != StatusError {
		t.Fatalf("a queue with no prober should report an error per node: %+v", results)
	}
}

func TestParseExpectedHandlesTheDescriptionsTheConfigUses(t *testing.T) {
	cases := []struct {
		spec   string
		code   int
		expect bool
	}{
		{"", 204, true},
		{"", 401, false},
		{"401", 401, true},
		{"401", 200, false},
		{"200,204", 204, true},
		{"200,204", 201, false},
		{"200-299", 250, true},
		{"200-299", 300, false},
		// mihomo writes a list with slashes, and a route copied from a mihomo config
		// must not silently fall back to 2xx: that would report a 401-only API as
		// broken on every node.
		{"401/405", 401, true},
		{"401/405", 405, true},
		{"401/405", 403, false},
		{"nonsense", 200, true}, // an unparseable spec falls back to 2xx, not to "never"
	}
	for _, tc := range cases {
		if got := parseExpected(tc.spec).match(tc.code); got != tc.expect {
			t.Errorf("parseExpected(%q).match(%d) = %v, want %v", tc.spec, tc.code, got, tc.expect)
		}
	}
}

// TestExpectedStatusWinsOverRefusal pins the precedence the whole fix is about.
//
// A probe URL that answers 401 to an unauthenticated request is healthy, but 401 used to
// be classified as a refusal before the expectation was consulted. The result was a list
// where every working node was marked "refused" and a user replaced them all.
func TestExpectedStatusWinsOverRefusal(t *testing.T) {
	cases := []struct {
		name     string
		expected string
		refused  string
		code     int
		want     Status
	}{
		{"an expected 401 is ok, not refused", "401", "", http.StatusUnauthorized, StatusOK},
		{"an expected 401/405 accepts 405", "401/405", "", http.StatusMethodNotAllowed, StatusOK},
		{"a 403 is still a refusal", "", "", http.StatusForbidden, StatusRefused},
		{"a 401 is an error by default", "", "", http.StatusUnauthorized, StatusError},
		{"an explicit refusal code is honoured", "200", "401,403", http.StatusUnauthorized, StatusRefused},
		// A route that expects 401 and also names it as a refusal must not be
		// contradictory: the expectation is decided first, so 401 is ok.
		{"the expectation is decided first", "401", "401", http.StatusUnauthorized, StatusOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, reason := ClassifyStatus(tc.code, tc.expected, tc.refused)
			if got != tc.want {
				t.Fatalf("ClassifyStatus(%d, %q, %q) = %q, want %q", tc.code, tc.expected, tc.refused, got, tc.want)
			}
			if tc.want != StatusOK && reason == "" {
				t.Errorf("a %q result should explain itself", got)
			}
			if tc.want == StatusOK && reason != "" {
				t.Errorf("an ok result should carry no reason, got %q", reason)
			}
		})
	}
}

// TestProbeRefusedStatusField checks the field is actually plumbed through Probe, not only
// through the pure classifier.
func TestProbeRefusedStatusField(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()

	prober := directProber("", 5*time.Second)
	prober.Refused = "401"

	result, err := prober.Probe(context.Background(), "node-1", server.URL)
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if result.Status != StatusRefused {
		t.Fatalf("status = %q, want refused (%+v)", result.Status, result)
	}
	if result.HTTPStatus != http.StatusUnauthorized {
		t.Errorf("HTTPStatus = %d, want 401", result.HTTPStatus)
	}
}

func TestParseCFTrace(t *testing.T) {
	body := strings.Join([]string{
		"fl=20f1",
		"h=www.cloudflare.com",
		"ip=203.0.113.9",
		"ts=1700000000.123",
		"loc=HK",
		"colo=HKG",
		"warp=off",
		"",
	}, "\n")

	info, err := ParseCFTrace(body)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if info.Country != "HK" || info.Colo != "HKG" || info.IP != "203.0.113.9" {
		t.Fatalf("parsed %+v", info)
	}
	if info.WARP {
		t.Error("warp=off should not read as on")
	}
	if info.Source != SourceProbe {
		t.Errorf("source = %q, want probe", info.Source)
	}
}

func TestParseCFTraceRejectsJunk(t *testing.T) {
	if _, err := ParseCFTrace(""); err == nil {
		t.Error("an empty body should be an error, not an empty answer")
	}
	if _, err := ParseCFTrace("hello\nworld\n"); err == nil {
		t.Error("a body without ip or loc should be an error")
	}
}

func TestLocatorUsesAFreshProbeAndExpiresAnOldOne(t *testing.T) {
	now := time.Now()
	locator := NewLocator("")
	locator.now = func() time.Time { return now }

	locator.Store("hk-01", ExitInfo{Country: "HK", Colo: "HKG", Source: SourceProbe})
	if info, ok := locator.Cached("hk-01"); !ok || info.Country != "HK" {
		t.Fatalf("a fresh probe should be cached: %+v ok=%v", info, ok)
	}

	// A day and a minute later the probe is stale, so the guess takes over.
	now = now.Add(maxAge + time.Minute)
	if _, ok := locator.Cached("hk-01"); ok {
		t.Error("a probe older than a day should not be trusted")
	}
}

func TestLocatorGuessFallsBackToTheName(t *testing.T) {
	locator := NewLocator("")

	info := locator.Guess("node-a", "🇯🇵 Tokyo Premium 01")
	if info.Country != "JP" {
		t.Errorf("a flag should be read as a country, got %+v", info)
	}
	if info.Source != SourceName {
		t.Errorf("a guess must be labelled as one, got source %q", info.Source)
	}

	if got := locator.Guess("node-b", "霍尔果斯专线"); got.Source != SourceUnknown {
		t.Errorf("an unrecognisable name should be unknown, got %+v", got)
	}
}

func TestStoreWritesAndReloadsTheCache(t *testing.T) {
	path := filepath.Join(t.TempDir(), "exit-cache.json")

	first := NewLocator(path)
	first.Store("n1", ExitInfo{Country: "SG", Colo: "SIN", Source: SourceProbe})

	second := NewLocator(path)
	info, ok := second.Cached("n1")
	if !ok {
		t.Fatal("the cache should survive a reload")
	}
	if info.Country != "SG" || info.Colo != "SIN" {
		t.Fatalf("reloaded %+v", info)
	}
}

func TestFetchTraceReadsThroughAProxy(t *testing.T) {
	// A proxy that answers every request itself, so the trace URL is never fetched.
	// The request line carries an absolute URI because it is an http URL, which is the
	// path a proxy takes for a plain request.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !r.URL.IsAbs() {
			t.Errorf("a proxied request should carry an absolute URL, got %q", r.URL.String())
		}
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("ip=198.51.100.7\nloc=DE\ncolo=FRA\nwarp=on\n"))
	}))
	defer server.Close()

	body, err := FetchTraceFrom(context.Background(), strings.TrimPrefix(server.URL, "http://"), "http://trace.invalid/cdn-cgi/trace")
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	info, err := ParseCFTrace(body)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if info.Country != "DE" || !info.WARP {
		t.Fatalf("parsed %+v", info)
	}
}

func TestFetchTraceRefusesANonOKAnswer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer server.Close()

	if _, err := FetchTraceFrom(context.Background(), strings.TrimPrefix(server.URL, "http://"), "http://trace.invalid/x"); err == nil {
		t.Fatal("a non-200 trace should be an error, not an empty location")
	}
}

func TestFlagCountryDoesNotMatchPlainLetters(t *testing.T) {
	// "US West" contains the letters US but is not a flag; the two-letter table must
	// be what catches that, and the flag reader must not.
	if got := flagCountry("US West"); got != "" {
		t.Errorf("plain letters read as a flag: %q", got)
	}
	if got := flagCountry("🇺🇸 West"); got != "US" {
		t.Errorf("a flag was not read: %q", got)
	}
}

func TestCountryFromNameNeedsAWholeWord(t *testing.T) {
	for name, want := range map[string]string{
		"GCP-Reality · e6cc": "", // "IT" inside "Reality"
		"Node-7":             "", // "DE" inside "Node"
		"Trojan-Plus-Ultra":  "", // "TR", "US" inside words
		"HK01":               "HK",
		"HK-01":              "HK",
		"us west":            "US",
		"[US] 03":            "US",
		"香港HK":               "HK",
		"Hong Kong Premium":  "HK",
		"IT-Milan":           "IT",
	} {
		if got := CountryFromName(name); got != want {
			t.Errorf("CountryFromName(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestCountryFromNamePrefersLongerTokens(t *testing.T) {
	if got := CountryFromName("Hong Kong Premium"); got != "HK" {
		t.Errorf("Hong Kong = %q, want HK", got)
	}
	if got := CountryFromName("Singapore 03"); got != "SG" {
		t.Errorf("Singapore = %q, want SG", got)
	}
	if got := CountryFromName("香港 01"); got != "HK" {
		t.Errorf("香港 = %q, want HK", got)
	}
}

func TestQueueCancelsRemainingNodes(t *testing.T) {
	prober := &stubProber{delay: 200 * time.Millisecond}
	queue := &Queue{Prober: prober, Concurrency: 1}

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	results := queue.Run(ctx, []string{"a", "b", "c", "d"}, "http://example.invalid")
	if len(results) != 4 {
		t.Fatalf("got %d results, want one per node", len(results))
	}
	// Whatever the timing, every slot is filled: a blank row in the UI would look like
	// a measurement that never happened rather than one that was cancelled.
	for i, result := range results {
		if result.Node != []string{"a", "b", "c", "d"}[i] {
			t.Errorf("slot %d holds %q", i, result.Node)
		}
		if result.Status == "" {
			t.Errorf("slot %d has no status", i)
		}
	}
}

func TestProbeExcludesDialHandshakeOverhead(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	prober := &HTTPProber{
		Timeout: 5 * time.Second,
		Client: &http.Client{
			Timeout: 5 * time.Second,
			Transport: &http.Transport{
				DisableKeepAlives: true,
				DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
					time.Sleep(120 * time.Millisecond)
					return (&net.Dialer{}).DialContext(ctx, network, addr)
				},
			},
		},
	}

	result, err := prober.Probe(context.Background(), "dial-slow", server.URL)
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	if result.Status != StatusOK {
		t.Fatalf("status = %q, want ok (%+v)", result.Status, result)
	}
	if result.DelayMs >= 80 {
		t.Fatalf("DelayMs = %d, want < 80ms (dial overhead should be excluded)", result.DelayMs)
	}
}
