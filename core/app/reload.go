package app

// One helper for the eight places a mutation reloads the engine without a request of its
// own, so none of them has to remember the cancel.
//
// Nothing clever: the point is that the rule is in a single place, which is what makes it
// possible to check there are no exceptions.

import (
	"context"
	"time"
)

// reloadBackground recompiles and applies the config with a bounded context.
//
// The 20-second bound is generous for a compile and an engine reload, and short enough
// that a wedged engine is reported rather than hanging whatever asked.
func (a *App) reloadBackground() error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return a.reload(ctx)
}

func (a *App) reloadBackgroundLocked() error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return a.reloadLocked(ctx)
}
