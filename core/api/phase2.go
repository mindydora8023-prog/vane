package api

// The Phase 2A handlers: probing, the machine's own network, per-app routing, UWP
// loopback and the elevated service's state.
//
// Two of these can change the machine - exempting UWP containers, and refreshing the
// overlay so the TUN device's exclusions change - and both are explicit POSTs rather than
// side effects of reading. That is deliberate: a GET that changes a machine-wide security
// setting is a bug waiting for a link preview to find it.

import (
	"context"
	"net/http"
	"strings"
	"time"
)

// handleProbeSpeed measures nodes.
//
// The work is synchronous and can take seconds: a speed test over a subscription is one
// request per node with a bounded number in flight. That is why it is a POST with an
// empty body rather than something the UI calls on a timer.
func (s *Server) handleProbeSpeed(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "use POST")
		return
	}
	var req SpeedProbeRequest
	// An empty body means "every proxy group", which is the useful default for a button
	// that says "test everything".
	if _, ok := decodeOptional(w, r, &req); !ok {
		return
	}

	parent := r.Context()
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, 3*time.Minute)
	defer cancel()

	if err := s.app.ProbeSpeed(ctx, req.GroupID); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, OKResponse{OK: true})
}

// handleCacheFlush clears the engine's DNS and fake-IP caches.
func (s *Server) handleCacheFlush(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "use POST")
		return
	}
	ctx, cancel := requestContext(r)
	defer cancel()
	if err := s.app.FlushCache(ctx); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, OKResponse{OK: true})
}

// handleAssetsUpdate refreshes the rule data. Synchronous: it is one explicit action.
func (s *Server) handleAssetsUpdate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "use POST")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()
	res, err := s.app.UpdateRuleAssets(ctx)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, res)
}

// handleProbeBandwidth runs (POST) or cancels (DELETE) a bandwidth test.
func (s *Server) handleProbeBandwidth(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		var req BandwidthProbeRequest
		if !decode(w, r, &req) {
			return
		}
		if (req.Node == "") == (req.GroupID == "") {
			writeError(w, http.StatusBadRequest, "name exactly one of node or groupId")
			return
		}
		// A group run is serial and each node takes up to a few seconds, so it gets a
		// far longer budget than a latency test; the user can cancel it at any time.
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Minute)
		defer cancel()
		res, err := s.app.ProbeBandwidth(ctx, req)
		if err != nil {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		res.Results = nonNil(res.Results)
		writeJSON(w, res)
	case http.MethodDelete:
		s.app.CancelBandwidthProbe()
		writeJSON(w, OKResponse{OK: true})
	default:
		writeError(w, http.StatusMethodNotAllowed, "use POST or DELETE")
	}
}

// handleProbeExit asks where one node appears from.
func (s *Server) handleProbeExit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "use POST")
		return
	}
	var req ExitProbeRequest
	if !decode(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Node) == "" {
		writeError(w, http.StatusBadRequest, "no node named")
		return
	}

	ctx, cancel := requestContext(r)
	defer cancel()

	result, err := s.app.ProbeExit(ctx, req.Node)
	if err != nil {
		// The result is still worth returning: it carries the name-based guess, labelled
		// as a guess, so the UI can show something rather than an empty cell.
		if result.Node != "" {
			w.Header().Set("X-Vane-Probe-Error", err.Error())
			writeJSON(w, result)
			return
		}
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, result)
}

// handleProbeExitBatch probes exit locations concurrently for a group or list of nodes.
func (s *Server) handleProbeExitBatch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "use POST")
		return
	}
	var req ExitBatchRequest
	if _, ok := decodeOptional(w, r, &req); !ok {
		return
	}
	ctx, cancel := requestContext(r)
	defer cancel()

	res, err := s.app.ProbeExitBatch(ctx, req)
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	res.Results = nonNil(res.Results)
	writeJSON(w, res)
}

// handleDevNet reports the machine's own network overlay.
func (s *Server) handleDevNet(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "use GET")
		return
	}
	writeJSON(w, s.app.DevNetView())
}

// handleDevNetRefresh re-reads the machine's network.
//
// A POST because it runs a program (`tailscale status`) and can reload the engine when
// the overlay changed. It is the "刷新" button, not something that happens on a read.
func (s *Server) handleDevNetRefresh(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "use POST")
		return
	}
	ctx, cancel := requestContext(r)
	defer cancel()

	view, err := s.app.RefreshDevNet(ctx)
	if err != nil {
		// The view is still returned: the overlay was rebuilt, and the error is about
		// the reload that would have applied it.
		w.Header().Set("X-Vane-Refresh-Error", err.Error())
	}
	writeJSON(w, view)
}

// handleAppRules lists and adds per-app rules.
func (s *Server) handleAppRules(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		// The same contract as the settings view: an empty list is [], never null.
		// A nil slice here became "null", and the routes page threw on
		// appRules.length the moment it mounted - a white window with no message.
		writeJSON(w, nonNil(s.app.Store().Local().AppRules))

	case http.MethodPost:
		var req AppRuleRequest
		if !decode(w, r, &req) {
			return
		}
		if err := s.app.AddAppRule(req.GroupID, req.Process); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, OKResponse{OK: true})

	default:
		writeError(w, http.StatusMethodNotAllowed, "use GET or POST")
	}
}

// handleAppRuleByProcess deletes one program's rule.
func (s *Server) handleAppRuleByProcess(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		writeError(w, http.StatusMethodNotAllowed, "use DELETE")
		return
	}
	process := strings.TrimPrefix(r.URL.Path, "/v1/app-rules/")
	if strings.Contains(process, "/") {
		writeError(w, http.StatusNotFound, "no such app rule")
		return
	}
	process = strings.TrimSpace(process)
	if process == "" {
		writeError(w, http.StatusBadRequest, "no process named")
		return
	}

	if err := s.app.DeleteAppRule(process); err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, OKResponse{OK: true})
}

// handleExemptLoopback exempts every app container that cannot reach loopback.
//
// Under --no-system-proxy the app refuses, and the refusal is a 409 rather than a 403:
// the caller is authorised and the request is well-formed, the run is simply not allowed
// to change this machine. The message says exactly that, because a user running a
// development build needs to know why the button did nothing.
func (s *Server) handleExemptLoopback(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "use POST")
		return
	}
	added, err := s.app.ExemptUWPLoopback()
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, OKResponse{OK: true, Added: added})
}

// handleServiceStatus reports the elevated service's state.
func (s *Server) handleServiceStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "use GET")
		return
	}
	writeJSON(w, s.app.ServiceStatus())
}
