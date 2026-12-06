package api

// The Phase 2B handlers: the sync setup and the MCP approval gate.
//
// Two of these can replace shared.json (a pull, and a resolve that chooses the remote),
// and both are explicit POSTs. A GET that silently replaced the user's routing would be a
// change nobody asked for, found the next time the UI refreshed.
//
// The MCP approval routes are the other side of the gate: the bridge in `vane mcp` calls
// /v1/mcp/call, that handler waits, and the window answers /v1/mcp/approvals/{id}/decide.

import (
	"errors"
	"net/http"
	"strings"
)

// handleSyncConfig reads, sets or clears the setup.
func (s *Server) handleSyncConfig(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, s.app.SyncConfigView())

	case http.MethodPut, http.MethodPost:
		var req SyncConfigRequest
		if !decode(w, r, &req) {
			return
		}
		view, err := s.app.UpdateSyncConfig(req)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, view)

	case http.MethodDelete:
		if err := s.app.ClearSyncConfig(); err != nil {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeJSON(w, OKResponse{OK: true})

	default:
		writeError(w, http.StatusMethodNotAllowed, "use GET, PUT or DELETE")
	}
}

// handleSyncTest checks the server without saving anything.
func (s *Server) handleSyncTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "use POST")
		return
	}
	// An empty body tests the saved configuration; a body tests the values on the page
	// before they are saved, which is what a "test" button next to unsaved fields means.
	var req *SyncConfigRequest
	var body SyncConfigRequest
	hasBody, ok := decodeOptional(w, r, &body)
	if !ok {
		return
	}
	if hasBody {
		req = &body
	}

	ctx, cancel := requestContext(r)
	defer cancel()

	if err := s.app.TestSync(ctx, req); err != nil {
		// 502 rather than 400: the request was well-formed and the server answered badly,
		// or did not answer.
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, OKResponse{OK: true})
}

// handleSyncNow exchanges the snapshot.
func (s *Server) handleSyncNow(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "use POST")
		return
	}
	ctx, cancel := requestContext(r)
	defer cancel()

	pulled, err := s.app.SyncNow(ctx)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	// Pulled says whether shared.json was replaced, which is what tells the UI that the
	// route list it is showing came from another device.
	writeJSON(w, SyncRunResponse{OK: true, Pulled: pulled})
}

// handleSyncResolve settles a conflict.
func (s *Server) handleSyncResolve(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "use POST")
		return
	}
	var req SyncResolveRequest
	if !decode(w, r, &req) {
		return
	}
	ctx, cancel := requestContext(r)
	defer cancel()

	pulled, err := s.app.ResolveSync(ctx, req.Choice)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, SyncRunResponse{OK: true, Pulled: pulled})
}

// handleSyncUndo restores the configuration a pull replaced.
func (s *Server) handleSyncUndo(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "use POST")
		return
	}
	ctx, cancel := requestContext(r)
	defer cancel()

	if err := s.app.UndoSync(ctx); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, OKResponse{OK: true})
}

// handleSyncBackup encrypts and uploads the local shared config to WebDAV.
func (s *Server) handleSyncBackup(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "use POST")
		return
	}
	ctx, cancel := requestContext(r)
	defer cancel()

	if err := s.app.BackupSync(ctx); err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, OKResponse{OK: true})
}

// handleSyncPreview downloads the remote backup and returns its diff against local.
func (s *Server) handleSyncPreview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "use GET")
		return
	}
	ctx, cancel := requestContext(r)
	defer cancel()

	preview, err := s.app.PreviewRestoreSync(ctx)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, preview)
}

// handleSyncRestore restores the remote backup in "merge" or "overwrite" mode.
func (s *Server) handleSyncRestore(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "use POST")
		return
	}
	var req SyncRestoreRequest
	if !decode(w, r, &req) {
		return
	}
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode != "merge" && mode != "overwrite" {
		writeError(w, http.StatusBadRequest, `mode must be "merge" or "overwrite"`)
		return
	}
	ctx, cancel := requestContext(r)
	defer cancel()

	applied, err := s.app.RestoreSync(ctx, mode)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, SyncRestoreResponse{OK: true, Applied: applied})
}

// handleMCPPolicy reads or changes the tool policy table.
func (s *Server) handleMCPPolicy(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, s.app.MCPPolicyView())

	case http.MethodPut, http.MethodPost:
		var req MCPPolicyUpdateRequest
		if !decode(w, r, &req) {
			return
		}
		if strings.TrimSpace(req.Tool) == "" {
			writeError(w, http.StatusBadRequest, "no tool named")
			return
		}
		if err := s.app.UpdateMCPPolicy(req.Tool, req.Policy); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, s.app.MCPPolicyView())

	default:
		writeError(w, http.StatusMethodNotAllowed, "use GET or PUT")
	}
}

// handleMCPCall runs one tool.
//
// The failure classes are mapped on purpose:
//
//	no window to ask       409 Conflict         nothing could approve this
//	denied                 403 Forbidden        a person said no
//	timed out              504 Gateway Timeout  nobody answered
//	tool refused the input 400 Bad Request
//
// The bridge re-wraps any of them as a tool result, so a model sees the reason rather than
// a broken stream.
func (s *Server) handleMCPCall(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "use POST")
		return
	}
	var req MCPCallRequest
	if !decode(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Tool) == "" {
		writeError(w, http.StatusBadRequest, "no tool named")
		return
	}

	// The caller's own context is what bounds this: a bridge that gives up should not be
	// held by a server still waiting on a person.
	ctx, cancel := requestContext(r)
	defer cancel()

	result, err := s.app.ExecuteMCPTool(ctx, req.Tool, req.Arguments)
	if err != nil {
		writeError(w, mcpStatus(err), err.Error())
		return
	}
	writeJSON(w, MCPCallResponse{Result: result})
}

// mcpStatus maps a tool failure to an HTTP status.
//
// It reads the message because the failures come from core/mcp and core/app, which do not
// know about HTTP and should not: giving them a status type would put a transport concern
// in the executor.
func mcpStatus(err error) int {
	if errors.Is(err, ErrNoWindow) {
		return http.StatusConflict
	}
	message := strings.ToLower(err.Error())
	switch {
	case strings.Contains(message, "no vane window"):
		return http.StatusConflict
	case strings.Contains(message, "denied"):
		return http.StatusForbidden
	case strings.Contains(message, "timed out"):
		return http.StatusGatewayTimeout
	case strings.Contains(message, "was cancelled"):
		return http.StatusRequestTimeout
	case strings.Contains(message, "not implemented"):
		return http.StatusNotImplemented
	default:
		return http.StatusBadRequest
	}
}

// ErrNoWindow marks a refusal because nothing could ask a person.
//
// It is exported so core/app can return it rather than a string, and so this mapping does
// not depend on the wording of a message written for a user.
var ErrNoWindow = errors.New("api: no window to approve the request")

// handleMCPApprovalByID answers a pending request: /v1/mcp/approvals/{id}/decide.
func (s *Server) handleMCPApprovalByID(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/v1/mcp/approvals/")
	id, action, ok := strings.Cut(rest, "/")
	id = strings.TrimSpace(id)
	if !ok || id == "" || strings.TrimSpace(action) != "decide" {
		writeError(w, http.StatusNotFound, "use /v1/mcp/approvals/{id}/decide")
		return
	}
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "use POST")
		return
	}

	var req MCPApprovalDecisionRequest
	if !decode(w, r, &req) {
		return
	}
	if err := s.app.DecideMCPApproval(id, req.Approve); err != nil {
		// A request that expired between the page rendering and the click is a normal
		// outcome, not a bug, so it is a 409 rather than a 500.
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, OKResponse{OK: true})
}
