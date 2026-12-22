package ipc

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	gosync "sync"
	"time"

	"github.com/vane-proxy/vane/core/app"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/sync"
)

const maxIPCFrameBytes = 8 << 20 // 8 MiB max NDJSON request line

// ServerOptions configures a Named Pipe IPC Server.
type ServerOptions struct {
	PipeName string
	// UserSID explicitly specifies the desktop user SID granted access in the
	// pipe's protected SDDL DACL. When empty (e.g., --dev foreground mode),
	// CurrentUserSID() is resolved automatically from the process token.
	UserSID string
}

// Server exposes an *app.Service over a user-SID-protected Named Pipe.
type Server struct {
	svc      *app.Service
	pipeName string
	userSID  string
	sddl     string
	ln       net.Listener

	mu        gosync.Mutex
	conns     map[net.Conn]struct{}
	closeOnce gosync.Once
	stopCh    chan struct{}
	wg        gosync.WaitGroup
}

// NewServer validates UserSID, builds the protected pipe SDDL DACL, binds the
// Named Pipe with FILE_FLAG_FIRST_PIPE_INSTANCE, and returns a ready Server.
func NewServer(svc *app.Service, opts ServerOptions) (*Server, error) {
	if svc == nil {
		return nil, errors.New("ipc: app.Service is required")
	}
	pipeName := strings.TrimSpace(opts.PipeName)
	if pipeName == "" {
		return nil, errors.New("ipc: PipeName is required")
	}
	userSID, err := ResolveUserSID(opts.UserSID)
	if err != nil {
		return nil, err
	}
	sddl, err := BuildPipeSDDL(userSID)
	if err != nil {
		return nil, err
	}
	ln, err := ListenPipe(pipeName, sddl)
	if err != nil {
		return nil, err
	}
	return &Server{
		svc:      svc,
		pipeName: pipeName,
		userSID:  userSID,
		sddl:     sddl,
		ln:       ln,
		conns:    make(map[net.Conn]struct{}),
		stopCh:   make(chan struct{}),
	}, nil
}

// PipeName returns the bound Named Pipe path.
func (s *Server) PipeName() string { return s.pipeName }

// UserSID returns the resolved user SID granted access in the pipe's SDDL DACL.
func (s *Server) UserSID() string { return s.userSID }

// SDDL returns the active SDDL security descriptor string applied to the pipe.
func (s *Server) SDDL() string { return s.sddl }

// Serve accepts client pipe connections until Close() is called.
func (s *Server) Serve() error {
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			select {
			case <-s.stopCh:
				return nil
			default:
			}
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}

		s.mu.Lock()
		select {
		case <-s.stopCh:
			s.mu.Unlock()
			_ = conn.Close()
			return nil
		default:
			s.conns[conn] = struct{}{}
			s.wg.Add(1)
		}
		s.mu.Unlock()

		go s.serveConn(conn)
	}
}

// Start launches Serve() in a background goroutine.
func (s *Server) Start() {
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		_ = s.Serve()
	}()
}

// Close stops accepting new pipe connections, closes all active RPC and
// subscription streams, and waits for connection goroutines to exit.
func (s *Server) Close() error {
	var closeErr error
	s.closeOnce.Do(func() {
		close(s.stopCh)
		closeErr = s.ln.Close()

		s.mu.Lock()
		active := make([]net.Conn, 0, len(s.conns))
		for c := range s.conns {
			active = append(active, c)
		}
		s.mu.Unlock()

		for _, c := range active {
			_ = c.Close()
		}
		s.wg.Wait()
	})
	return closeErr
}

func (s *Server) untrackConn(conn net.Conn) {
	s.mu.Lock()
	delete(s.conns, conn)
	s.mu.Unlock()
	_ = conn.Close()
}

func (s *Server) serveConn(conn net.Conn) {
	defer s.wg.Done()
	defer s.untrackConn(conn)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go func() {
		select {
		case <-s.stopCh:
			cancel()
		case <-ctx.Done():
		}
	}()

	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 0, 64<<10), maxIPCFrameBytes)

	var writeMu gosync.Mutex
	writeLine := func(v any) error {
		raw, err := json.Marshal(v)
		if err != nil {
			return err
		}
		raw = append(raw, '\n')
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		_, werr := conn.Write(raw)
		_ = conn.SetWriteDeadline(time.Time{})
		return werr
	}

	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}

		var req Request
		if err := json.Unmarshal(line, &req); err != nil {
			if werr := writeLine(Response{
				OK:    false,
				Error: fmt.Sprintf("ipc: invalid JSON request: %v", err),
			}); werr != nil {
				return
			}
			continue
		}

		if strings.TrimSpace(req.Method) == MethodSubscribe {
			s.streamEvents(ctx, conn, writeLine)
			return
		}

		resp := s.dispatch(ctx, req)
		if werr := writeLine(resp); werr != nil {
			return
		}
	}
}

func (s *Server) streamEvents(ctx context.Context, conn net.Conn, writeLine func(v any) error) {
	// Subscribe BEFORE taking the initial snapshot so no intermediate event is missed.
	eventsCh, unsub := s.svc.Subscribe()
	defer unsub()

	initialSnap := s.svc.Snapshot()
	if err := writeLine(StreamEvent{
		Type:      app.EventSnapshot,
		Timestamp: time.Now().Unix(),
		Snapshot:  &initialSnap,
	}); err != nil {
		return
	}

	peerClosed := make(chan struct{})
	go func() {
		defer close(peerClosed)
		var buf [64]byte
		for {
			if _, err := conn.Read(buf[:]); err != nil {
				return
			}
		}
	}()

	for {
		select {
		case <-ctx.Done():
			return
		case <-s.stopCh:
			return
		case <-peerClosed:
			return
		case ev, ok := <-eventsCh:
			if !ok {
				return
			}
			frame := StreamEvent{
				Type:      ev.Type,
				Timestamp: ev.Timestamp,
				Tick:      ev.Tick,
				Message:   ev.Message,
			}
			if ev.Type == app.EventSnapshot {
				snap := s.svc.Snapshot()
				frame.Snapshot = &snap
			}
			if err := writeLine(frame); err != nil {
				return
			}
		}
	}
}

func (s *Server) dispatch(ctx context.Context, req Request) Response {
	method := strings.TrimSpace(req.Method)
	okResp := func(v any) Response {
		if v == nil {
			return Response{ID: req.ID, OK: true, Result: json.RawMessage("{}")}
		}
		raw, err := json.Marshal(v)
		if err != nil {
			return Response{ID: req.ID, OK: false, Error: err.Error()}
		}
		return Response{ID: req.ID, OK: true, Result: raw}
	}
	errResp := func(err error) Response {
		var conflictErr *sync.ConflictError
		if errors.As(err, &conflictErr) {
			return Response{
				ID:       req.ID,
				OK:       false,
				Error:    err.Error(),
				Conflict: conflictErr,
			}
		}
		return Response{ID: req.ID, OK: false, Error: err.Error()}
	}

	switch method {
	case MethodSnapshot:
		return okResp(s.svc.Snapshot())

	case MethodSnapshotRedacted:
		return okResp(s.svc.RedactedSnapshot())

	case MethodTick:
		return okResp(s.svc.Tick())

	case MethodTakeoverSet:
		var p TakeoverSetParams
		if err := decodeParams(req.Params, &p); err != nil {
			return errResp(err)
		}
		if err := s.svc.SetTakeover(ctx, p.Enabled, p.Method); err != nil {
			return errResp(err)
		}
		return okResp(s.svc.Snapshot())

	case MethodSysProxyAlign:
		if err := s.svc.AlignSystemProxy(); err != nil {
			return errResp(err)
		}
		return okResp(s.svc.Snapshot())

	case MethodModeSet:
		var p ModeSetParams
		if err := decodeParams(req.Params, &p); err != nil {
			return errResp(err)
		}
		if err := s.svc.SetMode(ctx, p.Mode); err != nil {
			return errResp(err)
		}
		return okResp(s.svc.Snapshot())

	case MethodOutboundSelect:
		var p OutboundSelectParams
		if err := decodeParams(req.Params, &p); err != nil {
			return errResp(err)
		}
		if err := s.svc.SelectOutbound(ctx, p.GroupID, p.TargetID); err != nil {
			return errResp(err)
		}
		return okResp(s.svc.Snapshot())

	case MethodOutboundUpsert:
		var p OutboundUpsertParams
		if err := decodeParams(req.Params, &p); err != nil {
			return errResp(err)
		}
		if err := s.svc.UpsertOutboundGroup(ctx, p); err != nil {
			return errResp(err)
		}
		return okResp(s.svc.Snapshot())

	case MethodOutboundRemove:
		var p OutboundRemoveParams
		if err := decodeParams(req.Params, &p); err != nil {
			return errResp(err)
		}
		if err := s.svc.RemoveOutboundGroup(ctx, p.ID); err != nil {
			return errResp(err)
		}
		return okResp(s.svc.Snapshot())

	case MethodProviderRefresh:
		var p ProviderRefreshParams
		if len(req.Params) > 0 {
			if err := decodeParams(req.Params, &p); err != nil {
				return errResp(err)
			}
		}
		views, err := s.svc.RefreshProviders(ctx, p.IDs)
		if err != nil && len(views) == 0 {
			return errResp(err)
		}
		var errText string
		if err != nil {
			errText = err.Error()
		}
		return okResp(ProviderRefreshResult{
			Providers:    views,
			RefreshError: errText,
		})

	case MethodProviderSetEnabled:
		var p ProviderSetEnabledParams
		if err := decodeParams(req.Params, &p); err != nil {
			return errResp(err)
		}
		if err := s.svc.SetProviderEnabled(ctx, p.ID, p.Enabled); err != nil {
			return errResp(err)
		}
		return okResp(s.svc.Snapshot())

	case MethodProviderUpsert:
		var p ProviderUpsertParams
		if err := decodeParams(req.Params, &p); err != nil {
			return errResp(err)
		}
		if err := s.svc.UpsertProvider(ctx, p.Provider); err != nil {
			return errResp(err)
		}
		return okResp(s.svc.Snapshot())

	case MethodProviderRemove:
		var p ProviderRemoveParams
		if err := decodeParams(req.Params, &p); err != nil {
			return errResp(err)
		}
		if err := s.svc.RemoveProvider(ctx, p.ID); err != nil {
			return errResp(err)
		}
		return okResp(s.svc.Snapshot())

	case MethodRouteSetTarget:
		var p RouteSetTargetParams
		if err := decodeParams(req.Params, &p); err != nil {
			return errResp(err)
		}
		if err := s.svc.SetRouteTarget(ctx, p.Index, p.To); err != nil {
			return errResp(err)
		}
		return okResp(s.svc.Snapshot())

	case MethodRouteUpsert:
		var p RouteUpsertParams
		if err := decodeParams(req.Params, &p); err != nil {
			return errResp(err)
		}
		if err := s.svc.UpsertRoute(ctx, p.Match, p.To); err != nil {
			return errResp(err)
		}
		return okResp(s.svc.Snapshot())

	case MethodRouteUpdateRules:
		var p RouteUpdateRulesParams
		if err := decodeParams(req.Params, &p); err != nil {
			return errResp(err)
		}
		if err := s.svc.UpdateRouteRules(ctx, p.Index, config.MatchList(p.Match), config.MatchList(p.Exclude)); err != nil {
			return errResp(err)
		}
		return okResp(s.svc.Snapshot())

	case MethodRouteRuleAdd:
		var p RouteRuleParams
		if err := decodeParams(req.Params, &p); err != nil {
			return errResp(err)
		}
		if err := s.svc.AddRouteRule(ctx, p.Index, p.Token); err != nil {
			return errResp(err)
		}
		return okResp(s.svc.Snapshot())

	case MethodRouteRuleRemove:
		var p RouteRuleParams
		if err := decodeParams(req.Params, &p); err != nil {
			return errResp(err)
		}
		if err := s.svc.RemoveRouteRule(ctx, p.Index, p.Token); err != nil {
			return errResp(err)
		}
		return okResp(s.svc.Snapshot())

	case MethodRouteRulesList:
		var p RouteRulesListParams
		if err := decodeParams(req.Params, &p); err != nil {
			return errResp(err)
		}
		page, err := s.svc.RouteRules(p.Index, p.Query, p.Offset, p.Limit)
		if err != nil {
			return errResp(err)
		}
		return okResp(page)

	case MethodRuleList:
		var p RuleListParams
		if err := decodeParams(req.Params, &p); err != nil {
			return errResp(err)
		}
		page, err := s.svc.RuleTable(p.Query, p.Target, p.Offset, p.Limit)
		if err != nil {
			return errResp(err)
		}
		return okResp(page)

	case MethodRuleAdd:
		var p RuleAddParams
		if err := decodeParams(req.Params, &p); err != nil {
			return errResp(err)
		}
		if err := s.svc.AddRule(ctx, p.Value, p.To); err != nil {
			return errResp(err)
		}
		return okResp(s.svc.Snapshot())

	case MethodRuleRemove:
		var p RuleRemoveParams
		if err := decodeParams(req.Params, &p); err != nil {
			return errResp(err)
		}
		if err := s.svc.RemoveRule(ctx, p.Index, p.Value); err != nil {
			return errResp(err)
		}
		return okResp(s.svc.Snapshot())

	case MethodRuleSetTarget:
		var p RuleSetTargetParams
		if err := decodeParams(req.Params, &p); err != nil {
			return errResp(err)
		}
		if err := s.svc.SetRuleTarget(ctx, p.Index, p.To); err != nil {
			return errResp(err)
		}
		return okResp(s.svc.Snapshot())

	case MethodRuleMove:
		var p RuleMoveParams
		if err := decodeParams(req.Params, &p); err != nil {
			return errResp(err)
		}
		if err := s.svc.MoveRule(ctx, p.Index, p.Delta); err != nil {
			return errResp(err)
		}
		return okResp(s.svc.Snapshot())

	case MethodRouteInspect:
		var p RouteInspectParams
		if err := decodeParams(req.Params, &p); err != nil {
			return errResp(err)
		}
		view, err := s.svc.InspectRoute(p.Index, p.Query, p.Limit)
		if err != nil {
			return errResp(err)
		}
		return okResp(view)

	case MethodRouteRemove:
		var p RouteRemoveParams
		if err := decodeParams(req.Params, &p); err != nil {
			return errResp(err)
		}
		if err := s.svc.RemoveRoute(ctx, p.Index); err != nil {
			return errResp(err)
		}
		return okResp(s.svc.Snapshot())

	case MethodRouteExplain:
		var p RouteExplainParams
		if err := decodeParams(req.Params, &p); err != nil {
			return errResp(err)
		}
		return okResp(s.svc.Explain(p))

	case MethodYAMLGetRaw:
		raw, err := s.svc.GetRawYAML()
		if err != nil {
			return errResp(err)
		}
		return okResp(YAMLPayload{YAML: string(raw)})

	case MethodYAMLValidate:
		var p YAMLPayload
		if err := decodeParams(req.Params, &p); err != nil {
			return errResp(err)
		}
		if err := s.svc.ValidateYAML([]byte(p.YAML)); err != nil {
			return errResp(err)
		}
		return okResp(YAMLValidateResult{Valid: true})

	case MethodYAMLSaveRaw:
		var p YAMLPayload
		if err := decodeParams(req.Params, &p); err != nil {
			return errResp(err)
		}
		if err := s.svc.SaveRawYAML(ctx, []byte(p.YAML)); err != nil {
			return errResp(err)
		}
		return okResp(s.svc.Snapshot())

	case MethodLocalSetPortLan:
		var p LocalSetPortLanParams
		if err := decodeParams(req.Params, &p); err != nil {
			return errResp(err)
		}
		if err := s.svc.SetLocalPortAndLan(ctx, p.MixedPort, p.AllowLan); err != nil {
			return errResp(err)
		}
		return okResp(s.svc.Snapshot())

	case MethodLocalSetMCPWrite:
		var p LocalSetMCPWriteParams
		if err := decodeParams(req.Params, &p); err != nil {
			return errResp(err)
		}
		if err := s.svc.SetMCPAllowWrite(p.Allow); err != nil {
			return errResp(err)
		}
		return okResp(s.svc.Snapshot())

	case MethodLocalSetTheme:
		var p LocalSetThemeParams
		if err := decodeParams(req.Params, &p); err != nil {
			return errResp(err)
		}
		if err := s.svc.SetTheme(p.Theme); err != nil {
			return errResp(err)
		}
		return okResp(s.svc.Snapshot())

	case MethodProbeLatency:
		var p ProbeLatencyParams
		if len(req.Params) > 0 {
			if err := decodeParams(req.Params, &p); err != nil {
				return errResp(err)
			}
		}
		lats, err := s.svc.ProbeLatency(ctx, p.Target)
		if err != nil {
			return errResp(err)
		}
		return okResp(ProbeLatencyResult{Latencies: lats})

	case MethodProbeExit:
		var p ProbeExitParams
		if err := decodeParams(req.Params, &p); err != nil {
			return errResp(err)
		}
		info, err := s.svc.ProbeExit(ctx, p.NodeID)
		if err != nil {
			return errResp(err)
		}
		return okResp(info)

	case MethodDNSQuery:
		var p DNSQueryParams
		if err := decodeParams(req.Params, &p); err != nil {
			return errResp(err)
		}
		res, err := s.svc.QueryDNS(ctx, p.Domain)
		if err != nil {
			return errResp(err)
		}
		return okResp(res)

	case MethodDNSFlush:
		if err := s.svc.FlushDNSCache(ctx); err != nil {
			return errResp(err)
		}
		return okResp(s.svc.Snapshot())

	case MethodConnectionsList:
		return okResp(s.svc.Connections())

	case MethodConnectionsClose:
		var p ConnectionCloseParams
		if err := decodeParams(req.Params, &p); err != nil {
			return errResp(err)
		}
		return okResp(ConnectionCloseResult{Closed: s.svc.CloseConnection(p.ID)})

	case MethodConnectionsCloseAll:
		return okResp(ConnectionCloseAllResult{ClosedCount: s.svc.CloseAllConnections()})

	case MethodSyncConfigure:
		var p SyncConfigureParams
		if err := decodeParams(req.Params, &p); err != nil {
			return errResp(err)
		}
		if err := s.svc.ConfigureSync(p.Config, p.Secrets, p.AutoSync); err != nil {
			return errResp(err)
		}
		return okResp(s.svc.Snapshot())

	case MethodSyncTest:
		if err := s.svc.TestSyncConnection(ctx); err != nil {
			return errResp(err)
		}
		return okResp(nil)

	case MethodSyncRun:
		var p SyncRunParams
		if len(req.Params) > 0 {
			if err := decodeParams(req.Params, &p); err != nil {
				return errResp(err)
			}
		}
		res, err := s.svc.RunSync(ctx, p.Action, p.Force)
		if err != nil {
			return errResp(err)
		}
		return okResp(res)

	case MethodMigrateV1:
		var p MigrateV1Params
		if err := decodeParams(req.Params, &p); err != nil {
			return errResp(err)
		}
		report, yamlBytes, err := s.svc.MigrateV1(ctx, p.FromDir, p.Apply)
		if err != nil {
			return errResp(err)
		}
		return okResp(MigrateV1Result{
			Report: report,
			YAML:   string(yamlBytes),
		})

	case MethodUWPStatus:
		return okResp(s.svc.UWPLoopbackStatus())

	case MethodUWPExemptAll:
		n, err := s.svc.ExemptAllUWP()
		if err != nil {
			return errResp(err)
		}
		return okResp(UWPExemptAllResult{Exempted: n})

	default:
		return Response{
			ID:    req.ID,
			OK:    false,
			Error: fmt.Sprintf("ipc: unknown method %q", method),
		}
	}
}

func decodeParams(raw json.RawMessage, dst any) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	if err := json.Unmarshal(trimmed, dst); err != nil {
		return fmt.Errorf("ipc: invalid parameters: %w", err)
	}
	return nil
}
