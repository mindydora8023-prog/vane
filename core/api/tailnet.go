package api

// The built-in Tailscale client's endpoints.
//
// Its own file, and its own shapes, because of one asymmetry: the request that carries a
// credential is the only place a key exists in this package, and it is a different
// request from the one that reads the state. Keeping them apart is what lets the read
// path be reviewed as "returns no secret" rather than "returns no secret on this branch".
//
// Every mutating call answers with the view, so a settings page saves and re-renders from
// one round trip. The view's credential field is a boolean; there is no endpoint that
// returns a key, by design.

import (
	"net/http"
)

// handleTailnet routes GET /v1/tailnet and PUT /v1/tailnet.
func (s *Server) handleTailnet(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		ctx, cancel := requestContext(r)
		defer cancel()
		writeJSON(w, s.app.TailnetStatus(ctx))
	case http.MethodPut:
		var req TailnetPrefsRequest
		if !decode(w, r, &req) {
			return
		}
		view, err := s.app.SetTailnetPrefs(req.Enabled, req.Hostname, req.Suffix)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.app.BroadcastSnapshot()
		writeJSON(w, view)
	default:
		writeError(w, http.StatusMethodNotAllowed, "use GET or PUT")
	}
}

// handleTailnetKey stores or clears the auth key.
func (s *Server) handleTailnetKey(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPut:
		var req TailnetKeyRequest
		if !decode(w, r, &req) {
			return
		}
		view, err := s.app.SetTailnetKey(req.AuthKey)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.app.BroadcastSnapshot()
		writeJSON(w, view)
	case http.MethodDelete:
		view, err := s.app.ClearTailnetKey()
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.app.BroadcastSnapshot()
		writeJSON(w, view)
	default:
		writeError(w, http.StatusMethodNotAllowed, "use PUT or DELETE")
	}
}

// handleTailnetReset forgets the node identity as well as the key.
func (s *Server) handleTailnetReset(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "use POST")
		return
	}
	view, err := s.app.ResetTailnetIdentity()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.app.BroadcastSnapshot()
	writeJSON(w, view)
}
