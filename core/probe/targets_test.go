package probe

// RunTargets is the per-target queue: the one ProbeSpeed uses, so that a route expecting
// a 401 is measured against its own site rather than against a generate_204.

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

func TestRunTargetsUsesEachTargetsOwnURLAndExpectation(t *testing.T) {
	// The probe function records what it was asked, which is the assertion: the queue
	// must not collapse the targets into one URL and one expectation.
	type call struct {
		node     string
		url      string
		expected string
	}
	var mu atomic.Int32
	calls := make(chan call, 8)

	targets := []Target{
		{Node: "ai-01", URL: "https://api.openai.com", Expected: "401"},
		{Node: "web-01", URL: "https://www.youtube.com/generate_204", Expected: ""},
		{Node: "dev-01", URL: "https://api.github.com", Expected: "200"},
	}

	results := RunTargets(context.Background(), targets, 3, func(_ context.Context, target Target) Result {
		mu.Add(1)
		calls <- call{node: target.Node, url: target.URL, expected: target.Expected}
		return Result{Node: target.Node, Status: StatusOK, DelayMs: 10, HTTPStatus: 200}
	})
	close(calls)

	if len(results) != 3 {
		t.Fatalf("got %d results, want 3", len(results))
	}

	// Order is preserved so the caller can zip results with targets.
	for i, result := range results {
		if result.Node != targets[i].Node {
			t.Errorf("slot %d is for %q, want %q", i, result.Node, targets[i].Node)
		}
	}

	seen := map[string]call{}
	for c := range calls {
		seen[c.node] = c
	}
	for _, target := range targets {
		got, ok := seen[target.Node]
		if !ok {
			t.Fatalf("%q was never probed", target.Node)
		}
		if got.url != target.URL {
			t.Errorf("%q probed %q, want %q", target.Node, got.url, target.URL)
		}
		if got.expected != target.Expected {
			t.Errorf("%q expected %q, want %q", target.Node, got.expected, target.Expected)
		}
	}
}

func TestRunTargetsRespectsItsConcurrencyLimit(t *testing.T) {
	var inFlight, peak atomic.Int32
	targets := make([]Target, 30)
	for i := range targets {
		targets[i] = Target{Node: "n" + string(rune('a'+i%26)), URL: "https://example.invalid"}
	}

	RunTargets(context.Background(), targets, 4, func(_ context.Context, target Target) Result {
		now := inFlight.Add(1)
		for {
			best := peak.Load()
			if now <= best || peak.CompareAndSwap(best, now) {
				break
			}
		}
		defer inFlight.Add(-1)
		time.Sleep(10 * time.Millisecond)
		return Result{Node: target.Node, Status: StatusOK}
	})

	if got := peak.Load(); got > 4 {
		t.Fatalf("peak concurrency = %d, want at most 4", got)
	}
}

func TestRunTargetsFillsEverySlotOnCancellation(t *testing.T) {
	// A cancelled test must not leave a blank row in the table: a missing result looks
	// like a measurement that never happened rather than one that was abandoned.
	targets := []Target{{Node: "a"}, {Node: "b"}, {Node: "c"}, {Node: "d"}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	results := RunTargets(ctx, targets, 1, func(_ context.Context, target Target) Result {
		return Result{Node: target.Node, Status: StatusOK}
	})

	if len(results) != len(targets) {
		t.Fatalf("got %d results, want %d", len(results), len(targets))
	}
	for i, result := range results {
		if result.Status == "" {
			t.Errorf("slot %d has no status", i)
		}
		if result.Node != targets[i].Node {
			t.Errorf("slot %d holds %q, want %q", i, result.Node, targets[i].Node)
		}
	}
}

func TestRunTargetsHandlesATargetWithNoNode(t *testing.T) {
	// The probe function may return a Result with no node; the queue fills it in, so the
	// caller's slice is never half-empty.
	results := RunTargets(context.Background(), []Target{{Node: "named"}}, 1, func(context.Context, Target) Result {
		return Result{Status: StatusOK}
	})
	if results[0].Node != "named" {
		t.Errorf("the queue did not fill in the node: %+v", results[0])
	}
	if results[0].TestedAt == 0 {
		t.Errorf("the queue did not timestamp the result: %+v", results[0])
	}
}
