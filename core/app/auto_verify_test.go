package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vane-proxy/vane/core/api"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/engine"
	"github.com/vane-proxy/vane/core/probe"
	"github.com/vane-proxy/vane/core/routes"
)

// fakeMihomo serves the slice of mihomo's controller the feature reads and writes: one
// route group (ai) whose selector can point at any node.
type fakeMihomo struct {
	mu       sync.Mutex
	selected string
	delays   map[string]int
	order    []string
	srv      *httptest.Server
}

func newFakeMihomo(t *testing.T, order []string, delays map[string]int) *fakeMihomo {
	t.Helper()
	f := &fakeMihomo{selected: routes.OutboundAuto(config.GroupAI), delays: delays, order: order}
	sel := routes.OutboundSelector(config.GroupAI)
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		f.mu.Lock()
		defer f.mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/proxies":
			_ = json.NewEncoder(w).Encode(map[string]any{"proxies": map[string]any{
				sel: map[string]any{"name": sel, "type": "Selector", "now": f.selected,
					"all": []string{routes.OutboundAuto(config.GroupAI), routes.OutboundFallback(config.GroupAI)}},
				routes.OutboundAuto(config.GroupAI): map[string]any{"name": routes.OutboundAuto(config.GroupAI),
					"type": "URLTest", "now": f.order[0], "all": f.order},
			}})
		case r.Method == http.MethodGet && r.URL.Path == "/providers/proxies":
			var nodes []map[string]any
			for _, name := range f.order {
				n := map[string]any{"name": name, "type": "Shadowsocks"}
				if d, ok := f.delays[name]; ok {
					n["history"] = []map[string]any{{"time": time.Now().Format(time.RFC3339), "delay": d}}
				}
				nodes = append(nodes, n)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"providers": map[string]any{"p": map[string]any{"proxies": nodes}}})
		case r.Method == http.MethodPut && r.URL.Path == "/proxies/"+sel:
			var body struct {
				Name string `json:"name"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			f.selected = body.Name
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeMihomo) now() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.selected
}

func (f *fakeMihomo) set(node string) {
	f.mu.Lock()
	f.selected = node
	f.mu.Unlock()
}

// avHarness is an app wired to a fake engine and a scripted probe.
type avHarness struct {
	a    *App
	m    *fakeMihomo
	mu   sync.Mutex
	hits map[string]int
	note []string
}

// newAVHarness scripts each node's exit: a country code answers with that exit, "" fails.
func newAVHarness(t *testing.T, order []string, delays map[string]int, exits map[string]string) *avHarness {
	t.Helper()
	a, _, _, _ := testApp(t)
	h := &avHarness{a: a, m: newFakeMihomo(t, order, delays), hits: map[string]int{}}
	a.mu.Lock()
	a.controller = engine.NewController(strings.TrimPrefix(h.m.srv.URL, "http://"), "")
	a.mu.Unlock()
	a.av.probeFn = func(ctx context.Context, node string) (probe.ExitInfo, error) {
		h.mu.Lock()
		h.hits[node]++
		h.mu.Unlock()
		country := exits[node]
		if country == "" {
			return probe.ExitInfo{}, errors.New("unreachable")
		}
		return probe.ExitInfo{Country: country, Source: probe.SourceProbe, At: time.Now().UnixMilli()}, nil
	}

	events, stop := a.Subscribe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ev := range events {
			if ev.Type == api.EventNotice && ev.Notice != nil {
				h.mu.Lock()
				h.note = append(h.note, ev.Notice.Text)
				h.mu.Unlock()
			}
		}
	}()
	t.Cleanup(func() { stop(); _ = done })
	return h
}

func (h *avHarness) probes(node string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.hits[node]
}

// notices waits for the app to go quiet, then returns what it said.
func (h *avHarness) notices() []string {
	h.a.waitAutoVerify()
	time.Sleep(20 * time.Millisecond) // the subscriber goroutine drains asynchronously
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.note...)
}

func (h *avHarness) hasNotice(sub string) bool {
	for _, n := range h.notices() {
		if strings.Contains(n, sub) {
			return true
		}
	}
	return false
}

// tick runs what a tick does with the engine's current state.
func (h *avHarness) tick(t *testing.T) {
	t.Helper()
	proxies, err := h.a.controller.GetAllProxies(context.Background())
	if err != nil {
		t.Fatalf("GetAllProxies: %v", err)
	}
	h.a.observeActiveNodes(h.a.routeStats(proxies))
	h.a.waitAutoVerify()
}

func TestAutoVerifyCNPrefersSameRegionAndPinsFixedGroup(t *testing.T) {
	h := newAVHarness(t,
		[]string{"HK-01", "HK-02", "SG-01"},
		map[string]int{"HK-01": 50, "HK-02": 80, "SG-01": 30},
		map[string]string{"HK-01": "CN", "HK-02": "HK", "SG-01": "SG"})

	if err := h.a.SelectNode(config.GroupAI, "HK-01"); err != nil {
		t.Fatalf("SelectNode: %v", err)
	}
	if !h.hasNotice("已自动切换至 HK-02") {
		t.Fatalf("no switch notice: %v", h.notices())
	}
	// SG-01 is faster, but HK-02 promises the region the user asked for.
	if got := h.m.now(); got != "HK-02" {
		t.Fatalf("selector = %q, want HK-02", got)
	}
	if got := h.a.store.Local().FixedNodes[config.GroupAI]; got != "HK-02" {
		t.Fatalf("FixedNodes[ai] = %q, want HK-02", got)
	}
	if h.probes("SG-01") != 0 {
		t.Fatalf("SG-01 was probed although the same-region node answered")
	}
}

func TestAutoVerifySpoofKeepsAutomaticPolicyUntouched(t *testing.T) {
	h := newAVHarness(t,
		[]string{"HK-01", "HK-02"},
		map[string]int{"HK-01": 40, "HK-02": 90},
		map[string]string{"HK-01": "US", "HK-02": "HK"})
	before, _ := h.a.store.Shared().GroupByID(config.GroupAI)

	h.m.set("HK-01") // the automatic group drifted here
	h.tick(t)

	if got := h.m.now(); got != "HK-02" {
		t.Fatalf("selector = %q, want HK-02", got)
	}
	if !h.hasNotice("出口伪装 (HK→US)") {
		t.Fatalf("no spoof notice: %v", h.notices())
	}
	after, _ := h.a.store.Shared().GroupByID(config.GroupAI)
	if after.Policy != before.Policy {
		t.Fatalf("policy changed %q -> %q; a runtime avoidance must not rewrite shared config", before.Policy, after.Policy)
	}
	if pinned, ok := h.a.store.Local().FixedNodes[config.GroupAI]; ok {
		t.Fatalf("FixedNodes[ai] = %q, want unset", pinned)
	}
}

func TestAutoVerifyStopsAfterThreeHops(t *testing.T) {
	h := newAVHarness(t,
		[]string{"HK-01", "HK-02", "HK-03", "HK-04", "HK-05"},
		nil,
		map[string]string{"HK-01": "CN", "HK-02": "CN", "HK-03": "CN", "HK-04": "CN", "HK-05": "CN"})

	if err := h.a.SelectNode(config.GroupAI, "HK-01"); err != nil {
		t.Fatalf("SelectNode: %v", err)
	}
	if !h.hasNotice("已连续自动避险 3 次") {
		t.Fatalf("no give-up notice: %v", h.notices())
	}
	if got := h.m.now(); got != "HK-04" {
		t.Fatalf("selector = %q, want HK-04 after three switches", got)
	}
	if h.probes("HK-05") != 0 {
		t.Fatalf("a fourth switch was attempted")
	}
	// Ticks must not start another chain from the node it gave up on.
	h.tick(t)
	h.tick(t)
	if got := h.m.now(); got != "HK-04" {
		t.Fatalf("selector moved to %q after giving up", got)
	}
}

func TestAutoVerifyRespectsManualPickOfKnownBadNode(t *testing.T) {
	h := newAVHarness(t, []string{"HK-01", "HK-02"}, nil, map[string]string{"HK-02": "HK"})
	h.a.locator.Store("HK-01", probe.ExitInfo{Country: "CN", Source: probe.SourceProbe})

	if err := h.a.SelectNode(config.GroupAI, "HK-01"); err != nil {
		t.Fatalf("SelectNode: %v", err)
	}
	if !h.hasNotice("保持当前手动选择") {
		t.Fatalf("no keep notice: %v", h.notices())
	}
	h.tick(t)
	h.tick(t)
	if got := h.m.now(); got != "HK-01" {
		t.Fatalf("selector = %q; the manual choice was overridden", got)
	}
	if h.probes("HK-01")+h.probes("HK-02") != 0 {
		t.Fatalf("a cached node was probed again")
	}
}

func TestAutoVerifyUsesTheCache(t *testing.T) {
	h := newAVHarness(t, []string{"HK-01"}, nil, map[string]string{"HK-01": "HK"})
	h.a.locator.Store("HK-01", probe.ExitInfo{Country: "HK", Source: probe.SourceProbe})

	if err := h.a.SelectNode(config.GroupAI, "HK-01"); err != nil {
		t.Fatalf("SelectNode: %v", err)
	}
	h.tick(t)
	if n := h.probes("HK-01"); n != 0 {
		t.Fatalf("a fresh cache entry was probed %d times", n)
	}
}

func TestAutoVerifyProbesAnUnverifiedNodeSilently(t *testing.T) {
	h := newAVHarness(t, []string{"HK-01"}, nil, map[string]string{"HK-01": "HK"})

	if err := h.a.SelectNode(config.GroupAI, "HK-01"); err != nil {
		t.Fatalf("SelectNode: %v", err)
	}
	if n := len(h.notices()); n != 0 {
		t.Fatalf("a healthy exit produced %d notices: %v", n, h.notices())
	}
	if _, ok := h.a.locator.Cached("HK-01"); !ok {
		t.Fatalf("the measurement was not cached")
	}
}

func TestAutoVerifyFailureCooldownAndManualRetry(t *testing.T) {
	h := newAVHarness(t, []string{"HK-01"}, nil, map[string]string{})

	h.m.set("HK-01")
	h.tick(t)
	h.tick(t)
	if n := h.probes("HK-01"); n != 1 {
		t.Fatalf("probes during cooldown = %d, want 1", n)
	}
	if n := len(h.notices()); n != 0 {
		t.Fatalf("a failed probe was announced: %v", h.notices())
	}
	if err := h.a.SelectNode(config.GroupAI, "HK-01"); err != nil {
		t.Fatalf("SelectNode: %v", err)
	}
	h.a.waitAutoVerify()
	if n := h.probes("HK-01"); n != 2 {
		t.Fatalf("probes after a manual re-select = %d, want 2", n)
	}
}

func TestAutoVerifyCancelsAbandonedProbeAndReportsProbing(t *testing.T) {
	h := newAVHarness(t, []string{"HK-01", "HK-02"}, nil, map[string]string{})
	release := make(chan struct{})
	cancelled := make(chan struct{})
	h.a.av.probeFn = func(ctx context.Context, node string) (probe.ExitInfo, error) {
		if node == "HK-01" {
			<-ctx.Done()
			close(cancelled)
			return probe.ExitInfo{}, ctx.Err()
		}
		<-release
		return probe.ExitInfo{Country: "HK", Source: probe.SourceProbe, At: time.Now().UnixMilli()}, nil
	}

	if err := h.a.SelectNode(config.GroupAI, "HK-01"); err != nil {
		t.Fatalf("SelectNode HK-01: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for !h.a.isExitProbing("HK-01") {
		if time.Now().After(deadline) {
			t.Fatalf("HK-01 never reported as being probed")
		}
		time.Sleep(5 * time.Millisecond)
	}

	if err := h.a.SelectNode(config.GroupAI, "HK-02"); err != nil {
		t.Fatalf("SelectNode HK-02: %v", err)
	}
	select {
	case <-cancelled:
	case <-time.After(2 * time.Second):
		t.Fatalf("the probe of the abandoned node was not cancelled")
	}
	close(release)
	h.a.waitAutoVerify()

	if h.a.isExitProbing("HK-01") || h.a.isExitProbing("HK-02") {
		t.Fatalf("a finished probe is still reported as running")
	}
	h.a.av.lock()
	_, failed := h.a.av.failedAt["HK-01"]
	h.a.av.mu.Unlock()
	if failed {
		t.Fatalf("a cancelled probe was recorded as a node failure")
	}
}

func TestClassifyExitAndPickReplacement(t *testing.T) {
	probed := func(country string) probe.ExitInfo {
		return probe.ExitInfo{Country: country, Source: probe.SourceProbe}
	}

	cases := []struct {
		node string
		info probe.ExitInfo
		want string
	}{
		{"HK-01", probed("HK"), ""},
		{"HK-01", probed("cn"), "cn"},
		{"HK-01", probed("US"), "spoof"},
		{"X-7", probed("US"), ""},                                                 // the name promises nothing
		{"GCP-Reality · e6cc", probed("TW"), ""},                                  // "IT" is not a word of its own in "Reality"
		{"HK-01", probe.ExitInfo{Country: "US", Source: probe.SourceName}, ""},    // a guess is not evidence
		{"US-01", probe.ExitInfo{Country: "CN", Source: probe.SourceProbe}, "cn"}, // CN wins over a mismatch
	}
	for _, c := range cases {
		if got := classifyExit(c.node, c.info).kind; got != c.want {
			t.Errorf("classifyExit(%s, %+v) = %q, want %q", c.node, c.info, got, c.want)
		}
	}

	cache := map[string]probe.ExitInfo{
		"HK-03": probed("HK"), // verified fine
		"HK-04": probed("CN"), // known bad
	}
	cached := func(n string) (probe.ExitInfo, bool) { info, ok := cache[n]; return info, ok }
	cands := []avoidCandidate{
		{name: "HK-01", delay: 10},
		{name: "HK-02", delay: 20},
		{name: "HK-03", delay: 90},
		{name: "HK-04", delay: 5},
		{name: "HK-05", failed: true},
		{name: "SG-01", delay: 1},
	}
	if got := pickReplacement(cands, map[string]bool{"HK-01": true}, "HK", cached); got != "HK-03" {
		t.Errorf("pick = %q, want HK-03 (same region, verified beats faster unverified)", got)
	}
	if got := pickReplacement(cands, map[string]bool{"HK-01": true, "HK-02": true, "HK-03": true}, "HK", cached); got != "SG-01" {
		t.Errorf("pick = %q, want SG-01 (region exhausted, bad and failed nodes skipped)", got)
	}
	if got := pickReplacement(cands[:1], map[string]bool{"HK-01": true}, "HK", cached); got != "" {
		t.Errorf("pick = %q, want none", got)
	}
}
