package api

// The HTTP surface. It is deliberately boring: plain net/http with a small
// hand-written router, because the route table is fixed and small, and a
// framework would be more moving parts than the routes it describes.
//
// The security model is one bearer token, held in memory and published only in a
// file readable by this user. Nothing listens on anything but loopback. There is
// no CORS policy that allows a remote origin, and no endpoint that takes a URL to
// fetch on the caller's behalf: the one place a remote fetch happens is a
// subscription the user added, which is a deliberate act.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/websocket"

	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/engine"
	"github.com/vane-proxy/vane/core/monitor"
)

// maxBodyBytes caps a request body. Every request here is a small JSON document;
// a large one is a mistake or an attack, not a use case.
const maxBodyBytes = 1 << 20

// Server serves Vane's local API.
type Server struct {
	app   App
	// monitor is where the log ring lives. It is separate from App because the log
	// list is a viewer concern, not an operation.
	monitor *monitor.Monitor
	token   string
	http    *http.Server
	// listener is kept so the address can be read after binding, which is how a
	// port chosen by the OS is reported.
	listener net.Listener
}

// App is what the server needs from the application. It is an interface so the
// server's tests can drive it without an engine.
type App interface {
	Snapshot() *Snapshot
	Subscribe() (<-chan Event, func())
	Shutdown(ctx context.Context) error

	SetTakeover(enabled bool, method config.TakeoverMethod) error
	Repair() error
	SetMode(mode config.EngineMode) error
	SelectNode(groupID, target string) error
	SetPolicy(groupID string, policy config.Policy) error
	SetLock(groupID string, locked bool) (string, error)
	// PreviewRouteFilter measures a draft node filter against the current pool.
	PreviewRouteFilter(req RouteFilterPreviewRequest) RouteFilterPreview
	// SetRouteFilters saves a group's include/exclude node filters.
	SetRouteFilters(groupID string, req RouteFilterRequest) error
	Reorder(ids []string) error
	AddRule(groupID, text string, drop bool) (RuleView, error)
	RemoveRule(groupID, ruleID string) error
	// SetRuleDrop switches one rule of a reject group between REJECT and REJECT-DROP.
	SetRuleDrop(groupID, ruleID string, drop bool) error
	// SetRejectDrop switches a reject group between REJECT and REJECT-DROP.
	SetRejectDrop(groupID string, drop bool) error
	// SetRouteServices replaces the built-in services attached to one route group.
	SetRouteServices(groupID string, services []string) error
	// FlushCache clears the engine's DNS and fake-IP caches without closing connections.
	FlushCache(ctx context.Context) error
	// UpdateRuleAssets refreshes the rule data from the official source.
	UpdateRuleAssets(ctx context.Context) (RuleAssetsUpdateResult, error)
	// ProbeBandwidth measures download throughput of one node or one group, serially.
	ProbeBandwidth(ctx context.Context, req BandwidthProbeRequest) (BandwidthProbeResult, error)
	// CancelBandwidthProbe stops a running bandwidth test.
	CancelBandwidthProbe()
	TestAddress(host string) (RuleTestResult, error)
	// QueryDNS resolves a host through the engine's DNS resolver and reports Fake-IP hits.
	QueryDNS(ctx context.Context, name, qtype string) (DNSQueryResult, error)

	Store() *config.Store
	Controller() *engine.Controller
	// Reload recompiles and applies a config change the handler made through the
	// store, so the engine reflects it.
	Reload() error
	// BroadcastSnapshot pushes the new state to every connected UI.
	BroadcastSnapshot()
	// ScheduleAutoSync arms debounced WebDAV auto-sync after a user shared-config mutation.
	ScheduleAutoSync()

	// --- Phase 2A ------------------------------------------------------------
	// ProbeSpeed measures the nodes of one group, or of every proxy group.
	ProbeSpeed(ctx context.Context, groupID string) error
	// ProbeExit asks where one node appears from.
	ProbeExit(ctx context.Context, node string) (ExitProbeResult, error)
	// ProbeExitBatch probes exit locations for a group or explicit node list.
	ProbeExitBatch(ctx context.Context, req ExitBatchRequest) (ExitBatchResult, error)
	// DevNetView summarises the machine's own network overlay.
	DevNetView() DevNetView
	// RefreshDevNet re-reads the machine's network and rebuilds the overlay.
	RefreshDevNet(ctx context.Context) (DevNetView, error)
	// AddAppRule sends one program's traffic to one route group.
	AddAppRule(groupID, process string) error
	// DeleteAppRule removes a program's rule.
	DeleteAppRule(process string) error
	// ExemptUWPLoopback exempts the app containers that cannot reach loopback.
	ExemptUWPLoopback() (int, error)
	// ServiceStatus reports the elevated service's state.
	ServiceStatus() ServiceStatusView

	// --- Phase 2B ------------------------------------------------------------
	// SyncConfigView is the WebDAV setup, with every secret reduced to "is one stored".
	SyncConfigView() SyncConfigView
	// UpdateSyncConfig stores the server and the credentials.
	UpdateSyncConfig(req SyncConfigRequest) (SyncConfigView, error)
	// ClearSyncConfig forgets the server and the credentials.
	ClearSyncConfig() error
	// TestSync checks the server without changing anything.
	TestSync(ctx context.Context, req *SyncConfigRequest) error
	// SyncNow exchanges the encrypted snapshot with the remote.
	SyncNow(ctx context.Context) (bool, error)
	// ResolveSync settles a conflict by keeping one side.
	ResolveSync(ctx context.Context, choice string) (bool, error)
	// UndoSync restores the configuration a pull replaced.
	UndoSync(ctx context.Context) error
	// BackupSync encrypts and uploads local shared config to WebDAV.
	BackupSync(ctx context.Context) error
	// PreviewRestoreSync fetches remote backup and returns diff against local.
	PreviewRestoreSync(ctx context.Context) (SyncRestorePreview, error)
	// RestoreSync applies remote backup in "merge" or "overwrite" mode.
	RestoreSync(ctx context.Context, mode string) (bool, error)

	// MCPPolicyView is the tool policy table.
	MCPPolicyView() MCPPolicyView
	// UpdateMCPPolicy changes one tool's policy.
	UpdateMCPPolicy(tool, policy string) error
	// DecideMCPApproval answers a pending request.
	DecideMCPApproval(id string, approve bool) error
	// ExecuteMCPTool runs one tool through the policy gate.
	ExecuteMCPTool(ctx context.Context, tool string, args map[string]any) (any, error)

	// --- Phase 5C ------------------------------------------------------------
	// TailnetSummary is the built-in Tailscale switch, without asking the tailnet
	// anything. It is what the snapshot carries.
	TailnetSummary() TailnetSummary
	// TailnetStatus probes MagicDNS for this node's own address.
	TailnetStatus(ctx context.Context) TailnetView
	// SetTailnetPrefs sets the switch, the node name and the suffix.
	SetTailnetPrefs(enabled bool, hostname, suffix string) (TailnetView, error)
	// SetTailnetKey seals and stores an auth key.
	SetTailnetKey(authKey string) (TailnetView, error)
	// ClearTailnetKey removes the sealed key and keeps the node identity.
	ClearTailnetKey() (TailnetView, error)
	// ResetTailnetIdentity removes the key and the state directory.
	ResetTailnetIdentity() (TailnetView, error)
}

// NewServer returns a server for app. The token is required: an API with no token
// would let any program on this machine drive the proxy.
//
// mon may be nil, in which case the log view is empty; the server's tests use that
// to avoid the monitor.
func NewServer(app App, mon *monitor.Monitor, token string) (*Server, error) {
	if token == "" {
		return nil, errors.New("api: a token is required")
	}
	return &Server{app: app, monitor: mon, token: token}, nil
}

// Listen binds the loopback port and serves in the background.
func (s *Server) Listen(addr string) error {
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("api: listen: %w", err)
	}
	s.listener = listener
	s.http = &http.Server{
		Handler:           s.handler(),
		ReadHeaderTimeout: 5 * time.Second,
		// No write timeout: the WebSocket stream is long-lived by design.
	}
	go func() {
		// A closed listener is the normal end of a shutdown.
		_ = s.http.Serve(listener)
	}()
	return nil
}

// Addr is the address actually bound, which is what callers need when they asked
// for port 0.
func (s *Server) Addr() string {
	if s.listener == nil {
		return ""
	}
	return s.listener.Addr().String()
}

// Close stops the server.
func (s *Server) Close(ctx context.Context) error {
	if s.http == nil {
		return nil
	}
	return s.http.Shutdown(ctx)
}

// handler builds the router.
func (s *Server) handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("/v1/snapshot", s.auth(s.handleSnapshot))
	mux.HandleFunc("/v1/events", s.auth(s.handleEvents))
	mux.HandleFunc("/v1/takeover", s.auth(s.handleTakeover))
	mux.HandleFunc("/v1/takeover/repair", s.auth(s.handleRepair))
	mux.HandleFunc("/v1/mode", s.auth(s.handleMode))
	mux.HandleFunc("/v1/providers", s.auth(s.handleProviders))
	// Registered before the /v1/providers/ prefix so "import" is not read as a
	// provider id. ServeMux prefers the longer literal, but explicit is clearer.
	mux.HandleFunc("/v1/providers/import", s.auth(s.handleProviderImport))
	mux.HandleFunc("/v1/providers/", s.auth(s.handleProviderByID))
	mux.HandleFunc("/v1/routes", s.auth(s.handleRoutes))
	// Registered before /v1/routes/ so that "/v1/routes/reorder" and
	// "/v1/routes/filter-preview" are not read as a group named "reorder" or
	// "filter-preview". ServeMux prefers the longer pattern, but being explicit
	// keeps the intent visible.
	mux.HandleFunc("/v1/routes/reorder", s.auth(s.handleRouteReorder))
	mux.HandleFunc("/v1/routes/filter-preview", s.auth(s.handleRouteFilterPreview))
	mux.HandleFunc("/v1/routes/", s.auth(s.handleRouteByID))
	mux.HandleFunc("/v1/rules", s.auth(s.handleRules))
	mux.HandleFunc("/v1/rules/test", s.auth(s.handleRuleTest))
	mux.HandleFunc("/v1/rules/", s.auth(s.handleRuleByID))
	mux.HandleFunc("/v1/rulesets", s.auth(s.handleRuleSets))
	mux.HandleFunc("/v1/rulesets/", s.auth(s.handleRuleSetByID))
	mux.HandleFunc("/v1/connections/history", s.auth(s.handleConnectionHistory))
	mux.HandleFunc("/v1/connections", s.auth(s.handleConnections))
	mux.HandleFunc("/v1/connections/", s.auth(s.handleConnectionByID))
	mux.HandleFunc("/v1/logs", s.auth(s.handleLogs))
	mux.HandleFunc("/v1/settings", s.auth(s.handleSettings))
	mux.HandleFunc("/v1/settings/", s.auth(s.handleSettingsByScope))
	mux.HandleFunc("/v1/shutdown", s.auth(s.handleShutdown))
	mux.HandleFunc("/v1/cache/flush", s.auth(s.handleCacheFlush))
	mux.HandleFunc("/v1/dns/query", s.auth(s.handleDNSQuery))
	mux.HandleFunc("/v1/assets/update", s.auth(s.handleAssetsUpdate))
	mux.HandleFunc("/v1/probe/bandwidth", s.auth(s.handleProbeBandwidth))

	// Phase 2A: probing, the machine's own network, per-app routing, UWP loopback and
	// the elevated service's state.
	mux.HandleFunc("/v1/probe/speed", s.auth(s.handleProbeSpeed))
	mux.HandleFunc("/v1/probe/exit/batch", s.auth(s.handleProbeExitBatch))
	mux.HandleFunc("/v1/probe/exit", s.auth(s.handleProbeExit))
	mux.HandleFunc("/v1/devnet", s.auth(s.handleDevNet))
	mux.HandleFunc("/v1/devnet/refresh", s.auth(s.handleDevNetRefresh))
	mux.HandleFunc("/v1/app-rules", s.auth(s.handleAppRules))
	mux.HandleFunc("/v1/app-rules/", s.auth(s.handleAppRuleByProcess))
	mux.HandleFunc("/v1/uwp/loopback/exempt", s.auth(s.handleExemptLoopback))
	mux.HandleFunc("/v1/service/status", s.auth(s.handleServiceStatus))

	// Phase 2B: the encrypted snapshot exchange and the MCP approval gate.
	mux.HandleFunc("/v1/sync/config", s.auth(s.handleSyncConfig))
	mux.HandleFunc("/v1/sync/test", s.auth(s.handleSyncTest))
	mux.HandleFunc("/v1/sync/now", s.auth(s.handleSyncNow))
	mux.HandleFunc("/v1/sync/backup", s.auth(s.handleSyncBackup))
	mux.HandleFunc("/v1/sync/preview", s.auth(s.handleSyncPreview))
	mux.HandleFunc("/v1/sync/restore", s.auth(s.handleSyncRestore))
	mux.HandleFunc("/v1/sync/resolve", s.auth(s.handleSyncResolve))
	mux.HandleFunc("/v1/sync/undo", s.auth(s.handleSyncUndo))
	mux.HandleFunc("/v1/mcp/policy", s.auth(s.handleMCPPolicy))
	mux.HandleFunc("/v1/mcp/call", s.auth(s.handleMCPCall))
	mux.HandleFunc("/v1/mcp/approvals/", s.auth(s.handleMCPApprovalByID))

	// Phase 5C: the phone's built-in Tailscale client. The key has its own endpoint so
	// the state read and the credential write can never be the same request.
	mux.HandleFunc("/v1/tailnet", s.auth(s.handleTailnet))
	mux.HandleFunc("/v1/tailnet/key", s.auth(s.handleTailnetKey))
	mux.HandleFunc("/v1/tailnet/reset", s.auth(s.handleTailnetReset))

	// CORS wraps the whole router: a preflight must be answered before auth, and
	// every response to a local page needs the origin header.
	return s.cors(mux)
}

// auth requires the bearer token.
//
// The WebSocket route also accepts ?token=, because a browser's WebSocket API
// cannot set headers. Both are checked in constant time, so a timing attack on
// the token learns nothing.
func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := ""
		if header := r.Header.Get("Authorization"); header != "" {
			if after, ok := strings.CutPrefix(header, "Bearer "); ok {
				token = after
			}
		}
		if token == "" && r.URL.Path == "/v1/events" {
			token = r.URL.Query().Get("token")
		}
		if !constantTimeEqual(token, s.token) {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		next(w, r)
	}
}

// constantTimeEqual compares two strings without leaking their length through
// timing beyond the length itself, which is not secret here.
func constantTimeEqual(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	var diff byte
	for i := 0; i < len(a); i++ {
		diff |= a[i] ^ b[i]
	}
	return diff == 0
}

// handleSnapshot returns the whole state.
func (s *Server) handleSnapshot(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "use GET")
		return
	}
	writeJSON(w, s.app.Snapshot())
}

// handleEvents is the WebSocket stream: one snapshot, then a tick a second.
func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "use GET")
		return
	}

	upgrader := websocket.Upgrader{
		// Native clients (Android OkHttp, CLI, tests) send no Origin header.
		// Browser/webview clients always send Origin; enforce the same local
		// allowlist as HTTP CORS for defense in depth alongside bearer auth.
		CheckOrigin: func(r *http.Request) bool {
			origin := r.Header.Get("Origin")
			return origin == "" || IsAllowedOrigin(origin)
		},
		ReadBufferSize:  1024,
		WriteBufferSize: 4096,
	}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()

	const pongWait = 65 * time.Second
	conn.SetReadLimit(4096)
	_ = conn.SetReadDeadline(time.Now().Add(pongWait))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(pongWait))
	})

	events, unsubscribe := s.app.Subscribe()
	defer unsubscribe()

	// A reader is needed so a client disconnect is noticed, since a write alone
	// does not always fail promptly.
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}()

	ping := time.NewTicker(30 * time.Second)
	defer ping.Stop()

	for {
		select {
		case <-closed:
			return
		case <-r.Context().Done():
			return
		case <-ping.C:
			if err := conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)); err != nil {
				return
			}
		case event, ok := <-events:
			if !ok {
				return
			}
			payload, err := json.Marshal(event)
			if err != nil {
				continue
			}
			// A slow client must not stall the core, so the write has a deadline.
			_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err := conn.WriteMessage(websocket.TextMessage, payload); err != nil {
				return
			}
		}
	}
}

// handleTakeover turns takeover on or off.
func (s *Server) handleTakeover(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "use POST")
		return
	}
	var req TakeoverRequest
	if !decode(w, r, &req) {
		return
	}
	if err := s.app.SetTakeover(req.Enabled, req.Method); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, OKResponse{OK: true})
}

// handleRepair re-points the system proxy at Vane.
func (s *Server) handleRepair(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "use POST")
		return
	}
	if err := s.app.Repair(); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, OKResponse{OK: true})
}

// handleMode switches the engine's mode.
func (s *Server) handleMode(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "use POST")
		return
	}
	var req ModeRequest
	if !decode(w, r, &req) {
		return
	}
	if err := s.app.SetMode(config.EngineMode(req.Mode)); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, OKResponse{OK: true})
}

// handleRoutes lists the route groups.
func (s *Server) handleRoutes(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "use GET")
		return
	}
	writeJSON(w, s.app.Snapshot().Routes)
}

// handleRouteByID serves /v1/routes/{id}/{action}. The actions are selector moves,
// policy changes and the exit lock; all three are the same group, changed
// differently.
func (s *Server) handleRouteByID(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/v1/routes/")
	parts := strings.Split(rest, "/")
	if len(parts) > 2 || parts[0] == "" || (len(parts) == 2 && parts[1] == "") {
		writeError(w, http.StatusNotFound, "no route group named")
		return
	}
	groupID := parts[0]
	action := ""
	if len(parts) > 1 {
		action = parts[1]
	}

	switch action {
	case "":
		// The group itself.
		if r.Method != http.MethodGet {
			writeError(w, http.StatusMethodNotAllowed, "use GET")
			return
		}
		for _, group := range s.app.Snapshot().Routes {
			if group.ID == groupID {
				writeJSON(w, group)
				return
			}
		}
		writeError(w, http.StatusNotFound, "no such route group")

	case "select":
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "use POST")
			return
		}
		var req SelectNodeRequest
		if !decode(w, r, &req) {
			return
		}
		if err := s.app.SelectNode(groupID, req.Node); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, OKResponse{OK: true})

	case "policy":
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "use POST")
			return
		}
		var req PolicyRequest
		if !decode(w, r, &req) {
			return
		}
		if err := s.app.SetPolicy(groupID, req.Policy); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, OKResponse{OK: true})

	case "lock":
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "use POST")
			return
		}
		var req LockRequest
		if !decode(w, r, &req) {
			return
		}
		warning, err := s.app.SetLock(groupID, req.Locked)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		// The warning is the boundary made visible: the lock was accepted, and it
		// cannot be kept under a system proxy.
		writeJSON(w, WarningResponse{OK: true, Warning: warning})

	case "filters":
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "use POST")
			return
		}
		var req RouteFilterRequest
		if !decode(w, r, &req) {
			return
		}
		if err := s.app.SetRouteFilters(groupID, req); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, OKResponse{OK: true})

	case "reject-drop":
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "use POST")
			return
		}
		var req RejectDropRequest
		if !decode(w, r, &req) {
			return
		}
		if err := s.app.SetRejectDrop(groupID, req.RejectDrop); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, OKResponse{OK: true})

	case "services":
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "use POST")
			return
		}
		var req RouteServicesRequest
		if !decode(w, r, &req) {
			return
		}
		if err := s.app.SetRouteServices(groupID, req.Services); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, OKResponse{OK: true})

	case "reorder":
		// Handled by its own route, which is registered before this one.
		writeError(w, http.StatusMethodNotAllowed, "use POST /v1/routes/reorder")

	default:
		writeError(w, http.StatusNotFound, "unknown action "+action)
	}
}

// handleRouteReorder sets the route group order: the list is the priority.
func (s *Server) handleRouteReorder(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "use POST")
		return
	}
	var req ReorderRequest
	if !decode(w, r, &req) {
		return
	}
	if err := s.app.Reorder(req.IDs); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, OKResponse{OK: true})
}

// handleRouteFilterPreview measures a draft node filter against the current pool.
//
// A POST because it carries the draft filter rather than reading stored state; it
// changes nothing, so it is safe for a UI to call on every keystroke (debounced).
func (s *Server) handleRouteFilterPreview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "use POST")
		return
	}
	var req RouteFilterPreviewRequest
	if !decode(w, r, &req) {
		return
	}
	writeJSON(w, s.app.PreviewRouteFilter(req))
}

// handleRules adds a rule.
func (s *Server) handleRules(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "use POST")
		return
	}
	var req RuleRequest
	if !decode(w, r, &req) {
		return
	}
	rule, err := s.app.AddRule(req.GroupID, req.Text, req.Drop)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, rule)
}

// handleRuleByID serves /v1/rules/{groupID}/{ruleID}.
func (s *Server) handleRuleByID(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/v1/rules/reorder" {
		writeError(w, http.StatusNotFound, "use POST /v1/routes/reorder")
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/v1/rules/")
	parts := strings.Split(rest, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		writeError(w, http.StatusNotFound, "want /v1/rules/{group}/{rule}")
		return
	}
	if r.Method == http.MethodPatch {
		var req RulePatchRequest
		if !decode(w, r, &req) {
			return
		}
		if req.Drop == nil {
			writeError(w, http.StatusBadRequest, "nothing to change")
			return
		}
		if err := s.app.SetRuleDrop(parts[0], parts[1], *req.Drop); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, OKResponse{OK: true})
		return
	}
	if r.Method != http.MethodDelete {
		writeError(w, http.StatusMethodNotAllowed, "use DELETE or PATCH")
		return
	}
	if err := s.app.RemoveRule(parts[0], parts[1]); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, OKResponse{OK: true})
}

// handleRuleTest answers where a host would go.
func (s *Server) handleRuleTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "use POST")
		return
	}
	var req RuleTestRequest
	if !decode(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Host) == "" {
		writeError(w, http.StatusBadRequest, "no host given")
		return
	}
	result, err := s.app.TestAddress(req.Host)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, result)
}

// handleConnections lists the live connections.
func (s *Server) handleConnections(w http.ResponseWriter, r *http.Request) {
	controller := s.app.Controller()
	if controller == nil {
		writeJSON(w, ConnectionsView{Items: []ConnectionItem{}})
		return
	}
	switch r.Method {
	case http.MethodGet:
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		conns, err := controller.GetConnections(ctx)
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		view := ConnectionsView{
			UpTotal: conns.UploadTotal, DownTotal: conns.DownloadTotal,
			Items: make([]ConnectionItem, 0, len(conns.Connections)),
		}
		for _, c := range conns.Connections {
			view.Items = append(view.Items, connectionItem(c))
		}
		writeJSON(w, view)

	case http.MethodDelete:
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		if err := controller.CloseAllConnections(ctx); err != nil {
			writeError(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		writeJSON(w, OKResponse{OK: true})

	default:
		writeError(w, http.StatusMethodNotAllowed, "use GET or DELETE")
	}
}

// connectionItem maps the engine's connection onto the API's shape.
func connectionItem(c engine.Connection) ConnectionItem {
	chains := c.Chains
	if chains == nil {
		chains = []string{}
	}
	item := ConnectionItem{
		ID: c.ID, Upload: c.Upload, Download: c.Download,
		Chains: chains, Rule: c.Rule, RulePayload: c.RulePayload,
		Network: c.Metadata.Network, Host: c.Metadata.Host,
		DestIP: c.Metadata.DestinationIP, DestPort: c.Metadata.DestinationPort,
		Process: c.Metadata.Process, SourceIP: c.Metadata.SourceIP,
		RouteGroup: monitor.RouteGroupFromChains(chains),
	}
	if started, err := time.Parse(time.RFC3339, c.Start); err == nil {
		item.Started = started.UnixMilli()
	}
	return item
}

// handleConnectionHistory returns or clears the recent connection history ledger.
func (s *Server) handleConnectionHistory(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		if s.monitor == nil {
			writeJSON(w, ConnectionHistoryView{Items: []monitor.ConnRecord{}})
			return
		}
		writeJSON(w, ConnectionHistoryView{Items: nonNil(s.monitor.ConnHistory(0))})
	case http.MethodDelete:
		if s.monitor != nil {
			s.monitor.ClearConnHistory()
		}
		writeJSON(w, OKResponse{OK: true})
	default:
		writeError(w, http.StatusMethodNotAllowed, "use GET or DELETE")
	}
}

// handleConnectionByID closes one connection.
func (s *Server) handleConnectionByID(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		writeError(w, http.StatusMethodNotAllowed, "use DELETE")
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/v1/connections/")
	if strings.Contains(id, "/") {
		writeError(w, http.StatusNotFound, "no such connection")
		return
	}
	if id == "" {
		writeError(w, http.StatusBadRequest, "no connection id")
		return
	}
	controller := s.app.Controller()
	if controller == nil {
		writeError(w, http.StatusServiceUnavailable, "the engine is not running")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if err := controller.CloseConnection(ctx, id); err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	writeJSON(w, OKResponse{OK: true})
}

// handleLogs returns or clears the kept log lines.
func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		// The level filter is the query string, so a UI can ask for warnings only.
		level := r.URL.Query().Get("level")
		writeJSON(w, LogsView{Items: s.logLines(level)})
	case http.MethodDelete:
		if s.monitor != nil {
			s.monitor.ClearLogs()
		}
		writeJSON(w, OKResponse{OK: true})
	default:
		writeError(w, http.StatusMethodNotAllowed, "use GET or DELETE")
	}
}

// handleSettings returns both settings files.
func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "use GET")
		return
	}
	writeJSON(w, settingsView(s.app))
}

// handleSettingsByScope patches the shared or local settings.
func (s *Server) handleSettingsByScope(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPatch {
		writeError(w, http.StatusMethodNotAllowed, "use PATCH")
		return
	}
	scope := strings.TrimPrefix(r.URL.Path, "/v1/settings/")
	needsReload := false
	switch scope {
	case "local":
		var patch LocalSettingsPatch
		if !decode(w, r, &patch) {
			return
		}
		if err := patchLocal(s.app, patch); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		needsReload = patch.MixedPort != nil || patch.AllowLan != nil || patch.TUNStrictDNS != nil
	case "shared":
		var patch SharedSettingsPatch
		if !decode(w, r, &patch) {
			return
		}
		if err := patchShared(s.app, patch); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		needsReload = patch.SpeedTestIntervalSec != nil || patch.LogLevel != nil
	default:
		writeError(w, http.StatusNotFound, "unknown settings scope")
		return
	}
	if needsReload {
		if err := s.reloadAfterChange(); err != nil {
			s.app.BroadcastSnapshot()
			if scope == "shared" {
				s.app.ScheduleAutoSync()
			}
			writeError(w, http.StatusServiceUnavailable, err.Error())
			return
		}
	}
	s.app.BroadcastSnapshot()
	if scope == "shared" {
		s.app.ScheduleAutoSync()
	}
	writeJSON(w, settingsView(s.app))
}

// handleDNSQuery resolves a name through the running engine's DNS resolver.
func (s *Server) handleDNSQuery(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "use GET")
		return
	}
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	if name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	qtype := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("type")))
	if qtype == "" {
		qtype = "A"
	}
	switch qtype {
	case "A", "AAAA", "CNAME", "TXT", "HTTPS":
	default:
		writeError(w, http.StatusBadRequest, "unsupported query type")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	res, err := s.app.QueryDNS(ctx, name, qtype)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	writeJSON(w, res)
}

// handleShutdown stops the core. It answers before shutting down, so the caller
// sees a reply rather than a dropped connection.
func (s *Server) handleShutdown(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "use POST")
		return
	}
	writeJSON(w, OKResponse{OK: true})
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_ = s.app.Shutdown(ctx)
	}()
}

// --- small helpers ----------------------------------------------------------

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	// The API is for local clients only, and caching a snapshot in a browser would
	// show stale state.
	w.Header().Set("Cache-Control", "no-store")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		// Nothing useful is left to do: the status line is already sent.
		return
	}
}

func writeError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(ErrorResponse{Error: message})
}

// decode reads a JSON body, answering with a useful error. A body that is not what
// the caller meant is a bug worth reporting precisely, so the decoder's own
// message is kept.
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBodyBytes+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "could not read the body")
		return false
	}
	if len(body) > maxBodyBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "the body is too large")
		return false
	}
	if len(body) == 0 {
		// Every POST/PATCH of this API carries a body; an empty one means the
		// caller forgot it.
		writeError(w, http.StatusBadRequest, "an empty body is not a request")
		return false
	}
	if err := json.Unmarshal(body, v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return false
	}
	return true
}

// decodeOptional reads an optional JSON body (supporting chunked requests whose
// ContentLength is -1) and reports whether a non-empty body was present.
func decodeOptional(w http.ResponseWriter, r *http.Request, v any) (hasBody bool, ok bool) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBodyBytes+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "could not read the body")
		return false, false
	}
	if len(body) > maxBodyBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "the body is too large")
		return false, false
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return false, true
	}
	if err := json.Unmarshal(body, v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return false, false
	}
	return true, true
}
