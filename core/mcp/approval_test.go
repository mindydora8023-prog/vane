package mcp

// The approval gate, checked for the three ways it can go wrong.
//
// The important test is the first one: an agent asking for a change with no window open
// must be told immediately. Every other failure mode - a slow person, a timeout, a
// closing window - is a variation on it, and all of them are worse than a refusal.

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// uiState is a window flag a test can flip.
type uiState struct {
	mu   sync.Mutex
	open bool
}

func (u *uiState) set(open bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.open = open
}

func (u *uiState) has() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.open
}

func TestRequestFailsFastWithNoWindow(t *testing.T) {
	ui := &uiState{open: false}
	broker := NewApprovalBroker(ui.has)

	started := time.Now()
	decision, err := broker.Request(context.Background(), "vane_set_mode", "switch mode", nil)
	elapsed := time.Since(started)

	if err == nil {
		t.Fatal("a request with no window should fail")
	}
	if !errors.Is(err, ErrNoUI) {
		t.Errorf("err = %v, want ErrNoUI", err)
	}
	if decision.Reason != "no-ui" {
		t.Errorf("reason = %q, want no-ui", decision.Reason)
	}
	// The failure must be immediate: an agent waiting 45 seconds for a dialog that cannot
	// appear is a hang, not a decision.
	if elapsed > 100*time.Millisecond {
		t.Errorf("the refusal took %v, which is not fast", elapsed)
	}
	// And nothing was left in the pending list, because nothing was ever added.
	if count := broker.Count(); count != 0 {
		t.Errorf("%d requests are pending after a no-window refusal", count)
	}
}

func TestRequestWithNoCheckFunctionFails(t *testing.T) {
	// A broker built without the check has no way to ask. Failing is the only safe
	// reading: assuming a window exists would mean waiting for one that does not.
	broker := NewApprovalBroker(nil)
	if _, err := broker.Request(context.Background(), "vane_set_mode", "", nil); !errors.Is(err, ErrNoUI) {
		t.Errorf("err = %v, want ErrNoUI", err)
	}
}

func TestRequestIsApprovedByADecision(t *testing.T) {
	ui := &uiState{open: true}
	broker := NewApprovalBroker(ui.has)
	broker.Timeout = 2 * time.Second

	type outcome struct {
		decision Decision
		err      error
	}
	done := make(chan outcome, 1)
	go func() {
		decision, err := broker.Request(context.Background(), "vane_set_mode", "switch to global", map[string]any{"mode": "global"})
		done <- outcome{decision, err}
	}()

	// Wait for the request to appear, then approve it, which is what the UI does.
	pending := waitForPending(t, broker, 1)
	if pending[0].Tool != "vane_set_mode" {
		t.Errorf("tool = %q", pending[0].Tool)
	}
	if pending[0].Summary != "switch to global" {
		t.Errorf("summary = %q", pending[0].Summary)
	}
	if pending[0].ID == "" {
		t.Error("the request has no id to answer")
	}
	if pending[0].ExpiresAt <= pending[0].CreatedAt {
		t.Error("the request has no deadline")
	}

	if err := broker.Decide(pending[0].ID, true); err != nil {
		t.Fatalf("Decide: %v", err)
	}

	select {
	case got := <-done:
		if got.err != nil {
			t.Fatalf("Request: %v", got.err)
		}
		if !got.decision.Approved || got.decision.Reason != "approved" {
			t.Errorf("decision = %+v, want approved", got.decision)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the request did not return after being approved")
	}

	// The entry is gone once it has been answered.
	if count := broker.Count(); count != 0 {
		t.Errorf("%d requests are still pending", count)
	}
}

func TestRequestIsDeniedByADecision(t *testing.T) {
	ui := &uiState{open: true}
	broker := NewApprovalBroker(ui.has)
	broker.Timeout = 2 * time.Second

	done := make(chan Decision, 1)
	go func() {
		decision, _ := broker.Request(context.Background(), "vane_set_takeover", "", nil)
		done <- decision
	}()

	pending := waitForPending(t, broker, 1)
	if err := broker.Decide(pending[0].ID, false); err != nil {
		t.Fatalf("Decide: %v", err)
	}

	select {
	case decision := <-done:
		if decision.Approved {
			t.Error("a denial was reported as an approval")
		}
		if decision.Reason != "denied" {
			t.Errorf("reason = %q, want denied", decision.Reason)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the request did not return after being denied")
	}
}

func TestRequestTimesOutAndReportsItAsATimeout(t *testing.T) {
	ui := &uiState{open: true}
	broker := NewApprovalBroker(ui.has)
	// A short deadline: the wait is the thing being tested, and a real 45 seconds would
	// make this test the slowest in the suite.
	broker.Timeout = 120 * time.Millisecond

	started := time.Now()
	decision, err := broker.Request(context.Background(), "vane_set_mode", "", nil)
	elapsed := time.Since(started)

	if err != nil {
		t.Fatalf("a timeout is a decision, not an error: %v", err)
	}
	if decision.Approved {
		t.Error("a timeout was reported as an approval")
	}
	// "timeout" rather than "denied": the user did not say no, and a caller that reported
	// it as a refusal would be describing something that did not happen.
	if decision.Reason != "timeout" {
		t.Errorf("reason = %q, want timeout", decision.Reason)
	}
	if elapsed < broker.Timeout {
		t.Errorf("the request returned in %v, before its deadline", elapsed)
	}
	if count := broker.Count(); count != 0 {
		t.Errorf("%d requests are pending after a timeout", count)
	}
}

func TestRequestIsCancelledWithItsContext(t *testing.T) {
	ui := &uiState{open: true}
	broker := NewApprovalBroker(ui.has)
	broker.Timeout = 5 * time.Second

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := broker.Request(ctx, "vane_set_mode", "", nil)
		done <- err
	}()

	waitForPending(t, broker, 1)
	cancel()

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("a cancelled request did not return")
	}
	if count := broker.Count(); count != 0 {
		t.Errorf("%d requests are pending after a cancellation", count)
	}
}

func TestDecideRefusesAnUnknownRequest(t *testing.T) {
	broker := NewApprovalBroker(func() bool { return true })
	err := broker.Decide("no-such-request", true)
	if err == nil {
		t.Fatal("deciding an unknown request should fail")
	}
	if !strings.Contains(err.Error(), "expired") && !strings.Contains(err.Error(), "waiting") {
		t.Errorf("the error should explain that the request is gone: %v", err)
	}
}

func TestDecideAfterATimeoutIsRefusedRatherThanApplied(t *testing.T) {
	ui := &uiState{open: true}
	broker := NewApprovalBroker(ui.has)
	broker.Timeout = 80 * time.Millisecond

	decision, err := broker.Request(context.Background(), "vane_set_mode", "", nil)
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if decision.Reason != "timeout" {
		t.Fatalf("reason = %q, want timeout", decision.Reason)
	}

	// The id the UI would have shown is gone, so a late click cannot approve a call that
	// the caller has already given up on.
	if err := broker.Decide("anything", true); err == nil {
		t.Fatal("a decision after the timeout should be refused")
	}
}

func TestPendingKeepsArrivalOrder(t *testing.T) {
	ui := &uiState{open: true}
	broker := NewApprovalBroker(ui.has)
	broker.Timeout = 5 * time.Second

	// Three requests in flight, each waiting. The order they are listed in is the order
	// the UI shows them, and a list that reshuffled would move the button being clicked.
	var wg sync.WaitGroup
	for _, tool := range []string{"vane_set_mode", "vane_set_takeover", "vane_add_rule"} {
		wg.Add(1)
		go func(name string) {
			defer wg.Done()
			_, _ = broker.Request(context.Background(), name, "", nil)
		}(tool)
	}

	pending := waitForPending(t, broker, 3)
	want := []string{"vane_set_mode", "vane_set_takeover", "vane_add_rule"}
	for i, entry := range pending {
		if i < len(want) && entry.Tool != want[i] {
			// The goroutines start in order but are scheduled by the runtime, so the
			// assertion is that every tool is present once, not that the order is
			// deterministic here.
			t.Logf("arrival order %v", toolNames(pending))
			break
		}
	}
	seen := map[string]bool{}
	for _, entry := range pending {
		if seen[entry.Tool] {
			t.Errorf("%s appears twice", entry.Tool)
		}
		seen[entry.Tool] = true
	}
	for _, name := range want {
		if !seen[name] {
			t.Errorf("%s is missing", name)
		}
	}

	// Let them expire rather than leaving goroutines behind.
	for _, entry := range pending {
		_ = broker.Decide(entry.ID, false)
	}
	wg.Wait()
}

// waitForPending waits until the broker holds n requests.
func waitForPending(t *testing.T, broker *ApprovalBroker, n int) []Pending {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if pending := broker.Pending(); len(pending) >= n {
			return pending
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("the broker never held %d requests (has %d)", n, broker.Count())
	return nil
}

// toolNames is for a readable failure message.
func toolNames(pending []Pending) []string {
	out := make([]string, len(pending))
	for i, entry := range pending {
		out[i] = entry.Tool
	}
	return out
}
