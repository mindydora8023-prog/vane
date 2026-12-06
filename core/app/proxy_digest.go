package app

// Keeping the node grid in step with the engine.
//
// An automatic group moves on its own: mihomo's url-test switches node and refreshes
// delays in the background, and a tick reports that every second. The snapshot, which
// the node grid is drawn from, is only rebuilt when something asks for it, so without
// this the grid keeps showing a node and delays the engine abandoned minutes ago.
//
// proxyStateDigest reduces what the grid shows - which node each group uses, and every
// candidate's delay and failure - to one number, so a tick can tell "nothing changed"
// from "rebuild the snapshot" without storing or comparing the whole table.

import (
	"hash/fnv"
	"strconv"
	"sync"

	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/engine"
	"github.com/vane-proxy/vane/core/routes"
)

// proxyDigestState remembers the digest of the last state a snapshot was built from.
// Its mutex is a leaf lock.
type proxyDigestState struct {
	mu   sync.Mutex
	last uint64
	has  bool
}

func (s *proxyDigestState) store(digest uint64) {
	s.mu.Lock()
	s.last, s.has = digest, true
	s.mu.Unlock()
}

func (s *proxyDigestState) reset() {
	s.mu.Lock()
	s.has = false
	s.mu.Unlock()
}

// changed records digest and reports whether it differs from the one before. With no
// earlier digest there is nothing to differ from, so it reports false: the first
// snapshot of a run is built by whoever asked for it.
func (s *proxyDigestState) changed(digest uint64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	was := s.has && s.last != digest
	s.last, s.has = digest, true
	return was
}

// proxyStateDigest hashes what a route's node grid displays. The walk matches routeView
// so the two cannot drift: the same candidates, the same delay resolution.
func (a *App) proxyStateDigest(proxies engine.Proxies) uint64 {
	h := fnv.New64a()
	put := func(s string) {
		_, _ = h.Write([]byte(s))
		_, _ = h.Write([]byte{0})
	}
	for _, g := range a.store.Shared().RouteGroups {
		if g.Action != config.ActionProxy {
			continue
		}
		put(g.ID)
		for _, c := range a.groupCandidates(proxies, g) {
			put(c.name)
			put(strconv.Itoa(c.delay))
			if c.failed {
				put("x")
			}
		}
		if selector, ok := proxies[routes.OutboundSelector(g.ID)]; ok {
			node, delay, failed := a.routeLiveNode(proxies, g, selector.Now)
			put(selector.Now)
			put(node)
			put(strconv.Itoa(delay))
			if failed {
				put("x")
			}
		}
	}
	return h.Sum64()
}

// routeLiveNode resolves the node a group is using and its delay, as a tick and the
// snapshot both report them.
func (a *App) routeLiveNode(proxies engine.Proxies, g config.RouteGroupSpec, now string) (node string, delay int, failed bool) {
	targetURL := routeTargetURL(g)
	node, _, _ = resolveCurrentNode(proxies, now, targetURL)
	delay, failed = a.resolveRouteNodeDelay(proxies, g.ID, node, targetURL)
	return node, delay, failed
}
