// Package probe measures nodes.
//
// Two questions, and they are different questions:
//
//	A speed test answers "is this node usable, and how quickly does the site this
//	route carries answer through it". A node that returns 403 to OpenAI is working
//	perfectly and unhelpful, which is why a refusal is its own outcome rather than a
//	failure.
//
//	An exit probe answers "where does this node actually appear from". A node named
//	"HK-01" that exits in Frankfurt is a fact worth showing, and the only way to know
//	is to ask a server that reports the address it saw.
//
// Everything here takes an *http.Client or an interface, so a test supplies its own
// server and no test reaches the internet.
package probe

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Status is what one speed test concluded.
type Status string

const (
	// StatusOK means the site answered with an expected status in a measured time.
	StatusOK Status = "ok"
	// StatusRefused means the site answered with a refusal status: the node works,
	// and this site will not serve it from here. It is not a failure and must not
	// be shown as one, or a user would keep replacing a node that is fine.
	//
	// Which codes count as a refusal depends on the route. By default only 403 is
	// one - a region block - because 401 is what an API answers to any request
	// without a key, which is a healthy node. A route may name more; see
	// ClassifyStatus.
	StatusRefused Status = "refused"
	// StatusTimeout means nothing answered before the deadline.
	StatusTimeout Status = "timeout"
	// StatusError means the request failed for some other reason.
	StatusError Status = "error"
)

// Result is one node's measurement.
type Result struct {
	Node string `json:"node"`
	// Status is the classification, and the only thing a caller should branch on.
	Status Status `json:"status"`
	// DelayMs is the whole request's time, which is what a user feels. Zero when the
	// request did not complete.
	DelayMs int `json:"delayMs"`
	// HTTPStatus is the answer's status code, 0 when there was no answer. It is kept
	// because "403" and "401" mean different things about where the node is.
	HTTPStatus int    `json:"httpStatus,omitempty"`
	Error      string `json:"error,omitempty"`
	TestedAt   int64  `json:"testedAt"`
}

// OK reports whether the node should be treated as usable.
func (r Result) OK() bool { return r.Status == StatusOK }

// Prober measures one node through one endpoint.
type Prober interface {
	// Probe requests testURL through node and classifies the answer.
	Probe(ctx context.Context, node, testURL string) (Result, error)
}

// HTTPProber measures nodes by sending a request through the local mixed port with
// the node selected.
//
// The selection is the caller's job because it is a controller call, not an HTTP one:
// this type only knows how to make a request through a proxy address, which keeps it
// testable against an httptest.Server.
type HTTPProber struct {
	// ProxyAddr is the local proxy, host:port. Requests go through it.
	ProxyAddr string
	// Expected is the status description a successful answer matches.
	Expected string
	// Refused is the status description that means the site refused this node's
	// location. Empty means 403 only, which is the region block a site sends and,
	// by deliberate omission, not 401: 401 is what an API answers to a request with
	// no key, and a node that gets 401 from api.openai.com is working.
	Refused string
	// Timeout bounds one request.
	Timeout time.Duration
	// Client may be supplied by a test; when nil, one is built from ProxyAddr.
	Client *http.Client
}

// Target is one node to measure, with the address and answer that mean success for the
// route it serves.
//
// The per-target shape exists because "does this node work" has no single answer: a node
// is fine for OpenAI (which answers 401 to any unauthenticated request) and useless for a
// site that answers 403 to the wrong country. Sharing one probe URL across a whole
// subscription would report the first as broken.
type Target struct {
	Node string
	// URL is the site to ask. Empty falls back to a generate_204.
	URL string
	// Expected is the status description that means success for this route: "401",
	// "401/405", "200,204" or "200-299".
	Expected string
	// Refused is the status description that means the site refused this node's
	// location. Empty means 403 only; a route may name others, but 401 is never
	// assumed to be one.
	Refused string
}

// RunTargets measures each target with a bounded number in flight, preserving order.
//
// fn does the measuring, so the caller decides how a request is made (through the
// controller, or through the local mixed port) while this function owns the concurrency
// and the result slice.
func RunTargets(ctx context.Context, targets []Target, concurrency int, fn func(context.Context, Target) Result) []Result {
	results := make([]Result, len(targets))
	if len(targets) == 0 {
		return results
	}
	if fn == nil {
		for i, target := range targets {
			results[i] = Result{Node: target.Node, Status: StatusError, Error: "probe: no probe function", TestedAt: time.Now().UnixMilli()}
		}
		return results
	}

	limit := concurrency
	if limit <= 0 {
		limit = 8
	}
	if limit > MaxConcurrency {
		limit = MaxConcurrency
	}

	var wg sync.WaitGroup
	slots := make(chan struct{}, limit)
	for i, target := range targets {
		select {
		case <-ctx.Done():
			for j := i; j < len(targets); j++ {
				results[j] = Result{Node: targets[j].Node, Status: StatusTimeout, Error: "已取消", TestedAt: time.Now().UnixMilli()}
			}
			wg.Wait()
			return results
		default:
		}

		wg.Add(1)
		slots <- struct{}{}
		go func(index int, item Target) {
			defer wg.Done()
			defer func() { <-slots }()

			result := fn(ctx, item)
			if result.Node == "" {
				result.Node = item.Node
			}
			if result.TestedAt == 0 {
				result.TestedAt = time.Now().UnixMilli()
			}
			results[index] = result
		}(i, target)
	}
	wg.Wait()
	return results
}

// statusMatcher decides whether an answer counts as success.
//
// The descriptions are the ones the routing config already accepts, so a route's
// expected status and its speed test agree: "401", "200,204", "200-299". mihomo also
// writes a list with slashes ("401/405"), so both separators are understood. An empty
// description means 2xx, which is what a generate_204 or a 200 page gives.
type statusMatcher struct {
	single  int
	set     map[int]bool
	low     int
	high    int
	generic bool
}

// statusListSeparator splits a status description on both separators the config uses.
var statusListSeparator = func(r rune) bool { return r == ',' || r == '/' }

func parseExpected(spec string) statusMatcher {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return statusMatcher{low: 200, high: 299, generic: true}
	}
	m := statusMatcher{set: map[int]bool{}}
	for _, part := range strings.FieldsFunc(spec, statusListSeparator) {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if lo, hi, ok := strings.Cut(part, "-"); ok {
			a, errA := strconv.Atoi(strings.TrimSpace(lo))
			b, errB := strconv.Atoi(strings.TrimSpace(hi))
			if errA == nil && errB == nil && a <= b {
				if m.low == 0 || a < m.low {
					m.low = a
				}
				if b > m.high {
					m.high = b
				}
			}
			continue
		}
		if code, err := strconv.Atoi(part); err == nil {
			m.set[code] = true
			if m.single == 0 {
				m.single = code
			}
		}
	}
	if len(m.set) == 0 && m.low == 0 {
		// An unparseable description is treated as the 2xx default rather than as
		// "nothing succeeds", which would make every node look broken.
		return statusMatcher{low: 200, high: 299, generic: true}
	}
	return m
}

func (m statusMatcher) match(code int) bool {
	if m.set[code] {
		return true
	}
	return m.low != 0 && code >= m.low && code <= m.high
}

// MatchesExpected reports whether code is an answer the route's expectation accepts.
//
// It is exported because the controller path classifies an answer it never sees: mihomo's
// delay endpoint reports a delay for a match that Vane then has to label. Both paths must
// agree on what "expected" means, so both ask this.
func MatchesExpected(expected string, code int) bool {
	return parseExpected(expected).match(code)
}

// DefaultRefusedStatus is the status description a route refuses on when it names none.
//
// 403 only. 401 is deliberately absent: an API answers 401 to any request without a key,
// so a node that gets 401 from api.openai.com is working and calling it refused would send
// a user replacing a node that is fine.
const DefaultRefusedStatus = "403"

// ClassifyStatus turns an answer into an outcome, in the order that matters.
//
// The expectation wins over the refusal. A route that expects 401 is healthy when it gets
// one, and that must be decided before any refusal rule runs, or the two would disagree
// about the same code.
func ClassifyStatus(code int, expected, refused string) (Status, string) {
	if MatchesExpected(expected, code) {
		return StatusOK, ""
	}
	refusal := strings.TrimSpace(refused)
	if refusal == "" {
		refusal = DefaultRefusedStatus
	}
	if MatchesExpected(refusal, code) {
		// The node reached the site, and the site refused the location. Calling it an
		// error would send a user looking for a better node when the node is fine and
		// the site is the constraint.
		return StatusRefused, fmt.Sprintf("站点拒绝该节点位置（HTTP %d）", code)
	}
	return StatusError, fmt.Sprintf("非预期状态 HTTP %d", code)
}

// client returns the HTTP client to use, building one from ProxyAddr when needed.
func (p *HTTPProber) client() (*http.Client, error) {
	if p.Client != nil {
		return p.Client, nil
	}
	if p.ProxyAddr == "" {
		return nil, errors.New("probe: no proxy address and no client")
	}
	proxyURL, err := url.Parse("http://" + p.ProxyAddr)
	if err != nil {
		return nil, fmt.Errorf("probe: bad proxy address %q: %w", p.ProxyAddr, err)
	}
	return &http.Client{
		// A redirect is not an answer to the question being asked, and following one
		// would turn a 302 into a 200 and hide the original.
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
		Transport: &http.Transport{
			Proxy: http.ProxyURL(proxyURL),
			// A fresh connection per test: a reused one would measure the pool, not
			// the node.
			DisableKeepAlives:   true,
			MaxIdleConnsPerHost: 0,
			DialContext: (&net.Dialer{
				Timeout: 10 * time.Second,
			}).DialContext,
		},
	}, nil
}

// Probe makes one request through the proxy and classifies the answer.
func (p *HTTPProber) Probe(ctx context.Context, node, testURL string) (Result, error) {
	result := Result{Node: node, TestedAt: time.Now().UnixMilli()}

	timeout := p.Timeout
	if timeout <= 0 {
		timeout = 8 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	client, err := p.client()
	if err != nil {
		result.Status = StatusError
		result.Error = err.Error()
		return result, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, testURL, nil)
	if err != nil {
		result.Status = StatusError
		result.Error = err.Error()
		return result, err
	}
	// A small GET with no cache: measure post-handshake RTT (GotFirstResponseByte -
	// WroteRequest) to match mihomo's unified-delay instead of counting cold dial/TLS.
	req.Header.Set("User-Agent", "Vane/1 speed-test")
	req.Header.Set("Cache-Control", "no-cache")

	var wroteAt, firstByteAt time.Time
	trace := &httptrace.ClientTrace{
		WroteRequest: func(httptrace.WroteRequestInfo) {
			wroteAt = time.Now()
		},
		GotFirstResponseByte: func() {
			if firstByteAt.IsZero() {
				firstByteAt = time.Now()
			}
		},
	}
	req = req.WithContext(httptrace.WithClientTrace(req.Context(), trace))

	started := time.Now()
	resp, err := client.Do(req)
	elapsed := time.Since(started)
	if err != nil {
		result.DelayMs = int(elapsed / time.Millisecond)
		if isTimeout(err) {
			result.Status = StatusTimeout
			result.Error = "请求超时"
			return result, nil
		}
		result.Status = StatusError
		result.Error = err.Error()
		return result, nil
	}
	defer resp.Body.Close()

	measured := elapsed
	if !wroteAt.IsZero() && !firstByteAt.IsZero() && !firstByteAt.Before(wroteAt) {
		measured = firstByteAt.Sub(wroteAt)
	}
	delayMs := int(measured / time.Millisecond)
	if measured > 0 && delayMs <= 0 {
		delayMs = 1
	}
	result.DelayMs = delayMs
	result.HTTPStatus = resp.StatusCode

	result.Status, result.Error = ClassifyStatus(resp.StatusCode, p.Expected, p.Refused)
	return result, nil
}

// isTimeout reports whether an error is a deadline rather than a refusal.
func isTimeout(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return netErr.Timeout()
	}
	return false
}

// Queue runs speed tests with a bounded number in flight.
//
// A proxy client that fires one request per node at a large subscription will open
// hundreds of connections at once, which on a phone is a stall and on a desktop is a
// router's NAT table in distress. The cap is small and the results keep their input
// order, so a caller can store them by index.
type Queue struct {
	Prober      Prober
	Concurrency int
}

// MaxConcurrency bounds a caller's request. Anything above it is a number nobody
// needs: a few tests at once already saturates a home connection.
const MaxConcurrency = 32

// Run probes every node against testURL and returns one result per node, in order.
//
// A node that fails does not stop the others: the point of a queue is that a broken
// node costs one result rather than the whole test.
func (q *Queue) Run(ctx context.Context, nodes []string, testURL string) []Result {
	results := make([]Result, len(nodes))
	if len(nodes) == 0 {
		return results
	}
	if q.Prober == nil {
		for i, node := range nodes {
			results[i] = Result{
				Node: node, Status: StatusError, Error: "probe: no prober",
				TestedAt: time.Now().UnixMilli(),
			}
		}
		return results
	}

	limit := q.Concurrency
	if limit <= 0 {
		limit = 8
	}
	if limit > MaxConcurrency {
		limit = MaxConcurrency
	}

	var wg sync.WaitGroup
	slots := make(chan struct{}, limit)
	for i, node := range nodes {
		select {
		case <-ctx.Done():
			// The caller gave up: the remaining nodes are reported as cancelled
			// rather than left zero, so a table does not show a blank row.
			for j := i; j < len(nodes); j++ {
				results[j] = Result{Node: nodes[j], Status: StatusTimeout, Error: "已取消", TestedAt: time.Now().UnixMilli()}
			}
			wg.Wait()
			return results
		default:
		}

		wg.Add(1)
		slots <- struct{}{}
		go func(index int, name string) {
			defer wg.Done()
			defer func() { <-slots }()

			result, err := q.Prober.Probe(ctx, name, testURL)
			if err != nil && result.Status == "" {
				result = Result{Node: name, Status: StatusError, Error: err.Error(), TestedAt: time.Now().UnixMilli()}
			}
			results[index] = result
		}(i, node)
	}
	wg.Wait()
	return results
}
