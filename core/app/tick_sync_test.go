package app

import (
	"strings"
	"testing"
	"time"

	"github.com/vane-proxy/vane/core/api"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/engine"
)

func (f *fakeMihomo) setDelay(name string, delay int) {
	f.mu.Lock()
	f.delays[name] = delay
	f.mu.Unlock()
}

// drainSnapshots empties an event channel and returns the snapshots that were in it.
func drainSnapshots(ch <-chan api.Event) []*api.Snapshot {
	var out []*api.Snapshot
	for {
		select {
		case ev := <-ch:
			if ev.Type == api.EventSnapshot && ev.Snapshot != nil {
				out = append(out, ev.Snapshot)
			}
		default:
			return out
		}
	}
}

// The node grid is drawn from the snapshot, so when the engine moves a group to another
// node or refreshes delays on its own, a tick has to rebuild the snapshot - and only
// then, or every second would cost a rebuild.
func TestTickRebuildsSnapshotWhenTheEngineMovesOnItsOwn(t *testing.T) {
	a, _, _, _ := testApp(t)
	m := newFakeMihomo(t, []string{"US-01", "US-02"}, map[string]int{"US-01": 323, "US-02": 0})
	m.set("US-01")
	a.mu.Lock()
	a.controller = engine.NewController(strings.TrimPrefix(m.srv.URL, "http://"), "")
	a.mu.Unlock()

	events, stop := a.Subscribe()
	defer stop()
	_ = a.Snapshot() // what a client sees first; its state is what ticks compare against
	drainSnapshots(events)

	a.tick(time.Now())
	if got := drainSnapshots(events); len(got) != 0 {
		t.Fatalf("a tick with nothing changed rebuilt the snapshot %d time(s)", len(got))
	}

	// url-test moves the group to US-02 and its health check measures it.
	m.set("US-02")
	m.setDelay("US-02", 298)
	a.tick(time.Now())
	got := drainSnapshots(events)
	if len(got) != 1 {
		t.Fatalf("a tick after the engine moved produced %d snapshot(s), want 1", len(got))
	}
	var ai *api.RouteView
	for i := range got[0].Routes {
		if got[0].Routes[i].ID == config.GroupAI {
			ai = &got[0].Routes[i]
		}
	}
	if ai == nil || ai.CurrentNode != "US-02" {
		t.Fatalf("ai route in the rebuilt snapshot = %+v, want current node US-02", ai)
	}
	for _, n := range ai.Nodes {
		switch n.Name {
		case "US-02":
			if !n.Selected || n.Delay != 298 || n.Failed {
				t.Errorf("US-02 = %+v, want selected, 298ms, not failed", n)
			}
		case "US-01":
			if n.Selected {
				t.Errorf("US-01 is still marked selected")
			}
		}
	}

	a.tick(time.Now())
	if got := drainSnapshots(events); len(got) != 0 {
		t.Fatalf("a quiet tick after the rebuild produced %d snapshot(s)", len(got))
	}
}
