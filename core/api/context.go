package api

// The one context helper the Phase 2A handlers share.
//
// Every one of them does bounded work that the caller might abandon: a speed test over a
// subscription, a tailscale read, an exit probe. The request's own context is the right
// bound, with a ceiling so a client that never disconnects cannot pin a handler forever.

import (
	"context"
	"net/http"
	"time"
)

// probeTimeout is the ceiling for one Phase 2A handler.
//
// Long enough for a speed test over a large subscription (the queue caps concurrency, so
// the work is serialised into waves), short enough that a wedged handler is noticed.
const probeTimeout = 90 * time.Second

// requestContext returns a context bounded by both the request and probeTimeout.
func requestContext(r *http.Request) (context.Context, context.CancelFunc) {
	ctx := r.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithTimeout(ctx, probeTimeout)
}
