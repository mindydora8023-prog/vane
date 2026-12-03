package mcp

// Asking a person, without ever hanging on one.
//
// An approval gate has three ways to go wrong, and each is a choice made here:
//
//	It can hang. An agent waiting for a dialog in a window that is not open waits
//	forever, and the caller has no way to tell that from a slow decision. So a request
//	asks first whether a window exists at all, and fails immediately when it does not.
//
//	It can hang differently. A window can exist and be ignored. So a request has a
//	deadline, after which it is refused, and the refusal is reported as a timeout rather
//	than as the user saying no: they are different, and the caller should know which.
//
//	It can leave debris. A decision that arrives after the timeout must not be applied to
//	a request that is gone, so the pending entry is removed when the request ends, by
//	whichever path.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"
)

// DefaultApprovalTimeout is how long a window has to answer.
//
// 45 seconds: long enough for a person to read the summary and decide, short enough that
// an agent is not idling for minutes. A caller's own context can shorten it, never
// lengthen it.
const DefaultApprovalTimeout = 45 * time.Second

// ErrNoUI is returned when there is no window to ask.
//
// It is its own error because it is the answer a headless run always gets, and the message
// it carries is the one a user needs: nothing is going to ask, so the call cannot proceed.
var ErrNoUI = errors.New("vane: no Vane window is open, so this change cannot be approved; " +
	"open Vane's main window and ask again, or change the tool's policy to allow")

// Pending is one request waiting for a decision.
type Pending struct {
	ID        string `json:"id"`
	Tool      string `json:"tool"`
	Summary   string `json:"summary"`
	Arguments any    `json:"arguments,omitempty"`
	// CreatedAt and ExpiresAt are Unix milliseconds.
	CreatedAt int64 `json:"createdAt"`
	ExpiresAt int64 `json:"expiresAt"`
}

// Decision is an answer, and why.
type Decision struct {
	Approved bool
	// Reason is "approved", "denied", "timeout", "no-ui" or "cancelled".
	Reason string
}

// ApprovalBroker holds the requests waiting for a person.
type ApprovalBroker struct {
	// Timeout is how long a request may wait. Zero means DefaultApprovalTimeout.
	Timeout time.Duration
	// HasActiveUI reports whether there is a window that could show the request.
	//
	// It is a function rather than a flag because the answer changes: the window can be
	// closed while a request is waiting, and a flag would need someone to keep it current.
	HasActiveUI func() bool
	// OnChange is called when the pending list changes, so the UI repaints. Optional.
	OnChange func()

	mu sync.Mutex
	// pending is keyed by id, and holds the channel the request waits on.
	pending map[string]*waiting
	// order preserves arrival order for the UI.
	order []string
}

// waiting is one request's rendezvous with its decision.
type waiting struct {
	info   Pending
	result chan Decision
}

// NewApprovalBroker returns a broker with the given window check.
func NewApprovalBroker(hasUI func() bool) *ApprovalBroker {
	return &ApprovalBroker{
		Timeout:     DefaultApprovalTimeout,
		HasActiveUI: hasUI,
		pending:     map[string]*waiting{},
	}
}

// Request asks for approval, and returns the answer.
//
// The three outcomes are distinct on purpose: no window (the call cannot even be asked),
// a timeout (it was asked and nobody answered), and a decision.
func (b *ApprovalBroker) Request(ctx context.Context, tool, summary string, arguments any) (Decision, error) {
	// The fast path is the important one. Checking before creating any state means a
	// headless caller does not even appear in the pending list, so nothing waits and
	// nothing has to be cleaned up.
	if b.HasActiveUI == nil || !b.HasActiveUI() {
		return Decision{Approved: false, Reason: "no-ui"}, ErrNoUI
	}

	timeout := b.Timeout
	if timeout <= 0 {
		timeout = DefaultApprovalTimeout
	}
	now := time.Now()
	info := Pending{
		ID:        newID(),
		Tool:      tool,
		Summary:   summary,
		Arguments: arguments,
		CreatedAt: now.UnixMilli(),
		ExpiresAt: now.Add(timeout).UnixMilli(),
	}

	entry := &waiting{info: info, result: make(chan Decision, 1)}
	b.mu.Lock()
	b.pending[info.ID] = entry
	b.order = append(b.order, info.ID)
	b.mu.Unlock()
	b.changed()

	// Whatever happens, the entry is removed exactly once: a decision that arrives after
	// the timeout must not be applied to a request that has gone.
	defer func() {
		b.mu.Lock()
		delete(b.pending, info.ID)
		for i, id := range b.order {
			if id == info.ID {
				b.order = append(b.order[:i], b.order[i+1:]...)
				break
			}
		}
		b.mu.Unlock()
		b.changed()
	}()

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case decision := <-entry.result:
		return decision, nil

	case <-timer.C:
		return Decision{Approved: false, Reason: "timeout"}, nil

	case <-ctx.Done():
		// The caller gave up. That is not a denial, and reporting it as one would put a
		// decision in the log that nobody made.
		return Decision{Approved: false, Reason: "cancelled"}, ctx.Err()
	}
}

// Decide delivers an answer for one request.
func (b *ApprovalBroker) Decide(id string, approve bool) error {
	b.mu.Lock()
	entry, ok := b.pending[id]
	b.mu.Unlock()
	if !ok {
		return fmt.Errorf("vane: no approval request %q is waiting; it may have expired", id)
	}

	reason := "denied"
	if approve {
		reason = "approved"
	}
	decision := Decision{Approved: approve, Reason: reason}

	// A buffered channel and a non-blocking send: if the request has already given up,
	// the decision is dropped rather than blocking this call.
	select {
	case entry.result <- decision:
	default:
		return fmt.Errorf("vane: the approval request %q has already been answered or expired", id)
	}
	return nil
}

// Pending returns the requests waiting, oldest first.
func (b *ApprovalBroker) Pending() []Pending {
	b.mu.Lock()
	defer b.mu.Unlock()

	out := make([]Pending, 0, len(b.order))
	for _, id := range b.order {
		if entry, ok := b.pending[id]; ok {
			out = append(out, entry.info)
		}
	}
	return out
}

// Count is how many requests are waiting.
func (b *ApprovalBroker) Count() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.pending)
}

// changed notifies the UI. It is called without the lock held, because a notifier that
// re-entered the broker would deadlock on the lock it is notifying about.
func (b *ApprovalBroker) changed() {
	if b.OnChange != nil {
		b.OnChange()
	}
}

// newID returns a short random id, which is all a UI needs to answer one request.
func newID() string {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		// A crypto failure here is not worth failing a call over: the id only has to be
		// unique among the few requests in flight.
		return fmt.Sprintf("req-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(raw[:])
}
