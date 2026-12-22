package ipc

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/vane-proxy/vane/core/app"
	"github.com/vane-proxy/vane/core/compiler"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/engine"
	"github.com/vane-proxy/vane/core/sync"
	"github.com/vane-proxy/vane/core/sysproxy"
)

// Client speaks the Vane 2.0 NDJSON RPC and 1Hz event stream protocol over Named Pipe.
type Client struct {
	pipeName    string
	dialTimeout time.Duration
	seq         atomic.Uint64
}

// NewClient creates a Named Pipe IPC client targeting pipeName.
func NewClient(pipeName string) *Client {
	return &Client{
		pipeName:    strings.TrimSpace(pipeName),
		dialTimeout: defaultDialTimeout,
	}
}

// PipeName returns the client's target Named Pipe path.
func (c *Client) PipeName() string { return c.pipeName }

// SetDialTimeout overrides the maximum wait time when connecting to vaned.
func (c *Client) SetDialTimeout(d time.Duration) {
	if d > 0 {
		c.dialTimeout = d
	}
}

// Call executes one NDJSON RPC request against vaned and decodes the result into out.
func (c *Client) Call(ctx context.Context, method string, params any, out any) error {
	if ctx == nil {
		ctx = context.Background()
	}
	conn, err := DialPipe(ctx, c.pipeName, c.dialTimeout)
	if err != nil {
		return err
	}
	defer conn.Close()

	stopCancel := make(chan struct{})
	defer close(stopCancel)
	go func() {
		select {
		case <-ctx.Done():
			_ = conn.Close()
		case <-stopCancel:
		}
	}()

	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}

	reqID := strconv.FormatUint(c.seq.Add(1), 10)
	var rawParams json.RawMessage
	if params != nil {
		encoded, merr := json.Marshal(params)
		if merr != nil {
			return fmt.Errorf("ipc: encode %s params: %w", method, merr)
		}
		rawParams = encoded
	}

	reqBytes, err := json.Marshal(Request{
		ID:     reqID,
		Method: method,
		Params: rawParams,
	})
	if err != nil {
		return err
	}
	reqBytes = append(reqBytes, '\n')
	if _, err := conn.Write(reqBytes); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("ipc: write %s request: %w", method, err)
	}

	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 0, 64<<10), maxIPCFrameBytes)
	if !scanner.Scan() {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if serr := scanner.Err(); serr != nil {
			return fmt.Errorf("ipc: read %s response: %w", method, serr)
		}
		return fmt.Errorf("ipc: unexpected EOF waiting for %s response", method)
	}

	var resp Response
	if err := json.Unmarshal(bytes.TrimSpace(scanner.Bytes()), &resp); err != nil {
		return fmt.Errorf("ipc: decode %s response: %w", method, err)
	}
	if !resp.OK {
		if resp.Conflict != nil {
			return resp.Conflict
		}
		if resp.Error != "" {
			return errors.New(resp.Error)
		}
		return fmt.Errorf("ipc: %s failed", method)
	}
	if out != nil && len(resp.Result) > 0 {
		if err := json.Unmarshal(resp.Result, out); err != nil {
			return fmt.Errorf("ipc: decode %s result: %w", method, err)
		}
	}
	return nil
}

// Subscribe opens a persistent Named Pipe stream, sends "subscribe", verifies and
// enqueues the immediate initial "snapshot" frame, and pushes subsequent 1Hz "tick",
// "snapshot", "warnings", and "error" frames until ctx is cancelled or vaned closes.
func (c *Client) Subscribe(ctx context.Context) (<-chan StreamEvent, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	conn, err := DialPipe(ctx, c.pipeName, c.dialTimeout)
	if err != nil {
		return nil, err
	}

	reqBytes, err := json.Marshal(Request{
		ID:     "sub-" + strconv.FormatUint(c.seq.Add(1), 10),
		Method: MethodSubscribe,
	})
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	reqBytes = append(reqBytes, '\n')
	if _, err := conn.Write(reqBytes); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("ipc: send subscribe request: %w", err)
	}

	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 0, 64<<10), maxIPCFrameBytes)

	// Read the immediate initial snapshot event before returning so callers get
	// deterministic startup and immediate first-frame state.
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	if !scanner.Scan() {
		serr := scanner.Err()
		_ = conn.Close()
		if serr != nil {
			return nil, fmt.Errorf("ipc: read initial subscribe snapshot: %w", serr)
		}
		return nil, errors.New("ipc: pipe closed before initial subscribe snapshot")
	}
	_ = conn.SetReadDeadline(time.Time{})

	firstLine := bytes.TrimSpace(scanner.Bytes())
	var firstEvent StreamEvent
	if err := json.Unmarshal(firstLine, &firstEvent); err != nil || firstEvent.Type == "" {
		var errResp Response
		if json.Unmarshal(firstLine, &errResp) == nil && !errResp.OK && errResp.Error != "" {
			_ = conn.Close()
			return nil, errors.New(errResp.Error)
		}
		_ = conn.Close()
		return nil, fmt.Errorf("ipc: decode initial subscribe event: %w", err)
	}

	out := make(chan StreamEvent, 32)
	out <- firstEvent

	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = conn.Close()
		case <-done:
		}
	}()

	go func() {
		defer close(done)
		defer close(out)
		defer conn.Close()

		for scanner.Scan() {
			raw := bytes.TrimSpace(scanner.Bytes())
			if len(raw) == 0 {
				continue
			}
			var ev StreamEvent
			if err := json.Unmarshal(raw, &ev); err != nil {
				continue
			}
			select {
			case out <- ev:
			case <-ctx.Done():
				return
			}
		}
	}()

	return out, nil
}

// --- High-level typed RPC wrappers matching *app.Service ---

func (c *Client) Snapshot(ctx context.Context) (app.SnapshotView, error) {
	var snap app.SnapshotView
	err := c.Call(ctx, MethodSnapshot, nil, &snap)
	return snap, err
}

func (c *Client) RedactedSnapshot(ctx context.Context) (app.SnapshotView, error) {
	var snap app.SnapshotView
	err := c.Call(ctx, MethodSnapshotRedacted, nil, &snap)
	return snap, err
}

func (c *Client) Tick(ctx context.Context) (app.TickView, error) {
	var tick app.TickView
	err := c.Call(ctx, MethodTick, nil, &tick)
	return tick, err
}

func (c *Client) SetTakeover(ctx context.Context, enabled bool, method string) (app.SnapshotView, error) {
	var snap app.SnapshotView
	err := c.Call(ctx, MethodTakeoverSet, TakeoverSetParams{Enabled: enabled, Method: method}, &snap)
	return snap, err
}

func (c *Client) AlignSystemProxy(ctx context.Context) (app.SnapshotView, error) {
	var snap app.SnapshotView
	err := c.Call(ctx, MethodSysProxyAlign, nil, &snap)
	return snap, err
}

func (c *Client) SetMode(ctx context.Context, mode string) (app.SnapshotView, error) {
	var snap app.SnapshotView
	err := c.Call(ctx, MethodModeSet, ModeSetParams{Mode: mode}, &snap)
	return snap, err
}

func (c *Client) SelectOutbound(ctx context.Context, groupID, targetID string) (app.SnapshotView, error) {
	var snap app.SnapshotView
	err := c.Call(ctx, MethodOutboundSelect, OutboundSelectParams{GroupID: groupID, TargetID: targetID}, &snap)
	return snap, err
}

func (c *Client) UpsertOutboundGroup(ctx context.Context, g config.OutboundGroupConfig) (app.SnapshotView, error) {
	var snap app.SnapshotView
	err := c.Call(ctx, MethodOutboundUpsert, g, &snap)
	return snap, err
}

func (c *Client) RemoveOutboundGroup(ctx context.Context, id string) (app.SnapshotView, error) {
	var snap app.SnapshotView
	err := c.Call(ctx, MethodOutboundRemove, OutboundRemoveParams{ID: id}, &snap)
	return snap, err
}

func (c *Client) RefreshProviders(ctx context.Context, ids []string) ([]app.ProviderView, error) {
	var res ProviderRefreshResult
	if err := c.Call(ctx, MethodProviderRefresh, ProviderRefreshParams{IDs: ids}, &res); err != nil {
		return nil, err
	}
	if res.RefreshError != "" {
		return res.Providers, errors.New(res.RefreshError)
	}
	return res.Providers, nil
}

func (c *Client) SetProviderEnabled(ctx context.Context, id string, enabled bool) (app.SnapshotView, error) {
	var snap app.SnapshotView
	err := c.Call(ctx, MethodProviderSetEnabled, ProviderSetEnabledParams{ID: id, Enabled: enabled}, &snap)
	return snap, err
}

func (c *Client) UpsertProvider(ctx context.Context, p config.ProviderConfig) (app.SnapshotView, error) {
	var snap app.SnapshotView
	err := c.Call(ctx, MethodProviderUpsert, ProviderUpsertParams{Provider: p}, &snap)
	return snap, err
}

func (c *Client) RemoveProvider(ctx context.Context, id string) (app.SnapshotView, error) {
	var snap app.SnapshotView
	err := c.Call(ctx, MethodProviderRemove, ProviderRemoveParams{ID: id}, &snap)
	return snap, err
}

func (c *Client) SetRouteTarget(ctx context.Context, index int, to string) (app.SnapshotView, error) {
	var snap app.SnapshotView
	err := c.Call(ctx, MethodRouteSetTarget, RouteSetTargetParams{Index: index, To: to}, &snap)
	return snap, err
}

func (c *Client) UpsertRoute(ctx context.Context, match config.MatchList, to string) (app.SnapshotView, error) {
	var snap app.SnapshotView
	err := c.Call(ctx, MethodRouteUpsert, RouteUpsertParams{Match: match, To: to}, &snap)
	return snap, err
}

func (c *Client) UpdateRouteRules(ctx context.Context, index int, match, exclude []string) (app.SnapshotView, error) {
	var snap app.SnapshotView
	err := c.Call(ctx, MethodRouteUpdateRules, RouteUpdateRulesParams{
		Index:   index,
		Match:   match,
		Exclude: exclude,
	}, &snap)
	return snap, err
}

func (c *Client) AddRouteRule(ctx context.Context, index int, token string) (app.SnapshotView, error) {
	var snap app.SnapshotView
	err := c.Call(ctx, MethodRouteRuleAdd, RouteRuleParams{Index: index, Token: token}, &snap)
	return snap, err
}

func (c *Client) RemoveRouteRule(ctx context.Context, index int, token string) (app.SnapshotView, error) {
	var snap app.SnapshotView
	err := c.Call(ctx, MethodRouteRuleRemove, RouteRuleParams{Index: index, Token: token}, &snap)
	return snap, err
}

func (c *Client) RouteRules(ctx context.Context, index int, query string, offset, limit int) (app.RouteRulesPage, error) {
	var page app.RouteRulesPage
	err := c.Call(ctx, MethodRouteRulesList, RouteRulesListParams{Index: index, Query: query, Offset: offset, Limit: limit}, &page)
	return page, err
}

func (c *Client) RuleTable(ctx context.Context, query, target string, offset, limit int) (app.RuleTablePage, error) {
	var page app.RuleTablePage
	err := c.Call(ctx, MethodRuleList, RuleListParams{Query: query, Target: target, Offset: offset, Limit: limit}, &page)
	return page, err
}

func (c *Client) AddRule(ctx context.Context, value, to string) (app.SnapshotView, error) {
	var snap app.SnapshotView
	err := c.Call(ctx, MethodRuleAdd, RuleAddParams{Value: value, To: to}, &snap)
	return snap, err
}

func (c *Client) RemoveRule(ctx context.Context, index int, value string) (app.SnapshotView, error) {
	var snap app.SnapshotView
	err := c.Call(ctx, MethodRuleRemove, RuleRemoveParams{Index: index, Value: value}, &snap)
	return snap, err
}

func (c *Client) SetRuleTarget(ctx context.Context, index int, to string) (app.SnapshotView, error) {
	var snap app.SnapshotView
	err := c.Call(ctx, MethodRuleSetTarget, RuleSetTargetParams{Index: index, To: to}, &snap)
	return snap, err
}

func (c *Client) MoveRule(ctx context.Context, index, delta int) (app.SnapshotView, error) {
	var snap app.SnapshotView
	err := c.Call(ctx, MethodRuleMove, RuleMoveParams{Index: index, Delta: delta}, &snap)
	return snap, err
}

func (c *Client) InspectRoute(ctx context.Context, index int, query string, limit int) (compiler.RouteInspectView, error) {
	var view compiler.RouteInspectView
	err := c.Call(ctx, MethodRouteInspect, RouteInspectParams{
		Index: index,
		Query: query,
		Limit: limit,
	}, &view)
	return view, err
}

func (c *Client) RemoveRoute(ctx context.Context, index int) (app.SnapshotView, error) {
	var snap app.SnapshotView
	err := c.Call(ctx, MethodRouteRemove, RouteRemoveParams{Index: index}, &snap)
	return snap, err
}

func (c *Client) Explain(ctx context.Context, query compiler.ExplainQuery) (compiler.ExplainResult, error) {
	var res compiler.ExplainResult
	err := c.Call(ctx, MethodRouteExplain, query, &res)
	return res, err
}

func (c *Client) GetRawYAML(ctx context.Context) ([]byte, error) {
	var res YAMLPayload
	if err := c.Call(ctx, MethodYAMLGetRaw, nil, &res); err != nil {
		return nil, err
	}
	return []byte(res.YAML), nil
}

func (c *Client) ValidateYAML(ctx context.Context, raw []byte) error {
	var res YAMLValidateResult
	return c.Call(ctx, MethodYAMLValidate, YAMLPayload{YAML: string(raw)}, &res)
}

func (c *Client) SaveRawYAML(ctx context.Context, raw []byte) (app.SnapshotView, error) {
	var snap app.SnapshotView
	err := c.Call(ctx, MethodYAMLSaveRaw, YAMLPayload{YAML: string(raw)}, &snap)
	return snap, err
}

func (c *Client) SetLocalPortAndLan(ctx context.Context, mixedPort uint16, allowLan bool) (app.SnapshotView, error) {
	var snap app.SnapshotView
	err := c.Call(ctx, MethodLocalSetPortLan, LocalSetPortLanParams{MixedPort: mixedPort, AllowLan: allowLan}, &snap)
	return snap, err
}

func (c *Client) SetMCPAllowWrite(ctx context.Context, allow bool) (app.SnapshotView, error) {
	var snap app.SnapshotView
	err := c.Call(ctx, MethodLocalSetMCPWrite, LocalSetMCPWriteParams{Allow: allow}, &snap)
	return snap, err
}

func (c *Client) SetTheme(ctx context.Context, theme string) (app.SnapshotView, error) {
	var snap app.SnapshotView
	err := c.Call(ctx, MethodLocalSetTheme, LocalSetThemeParams{Theme: theme}, &snap)
	return snap, err
}

func (c *Client) ProbeLatency(ctx context.Context, target string) (map[string]uint16, error) {
	var res ProbeLatencyResult
	if err := c.Call(ctx, MethodProbeLatency, ProbeLatencyParams{Target: target}, &res); err != nil {
		return nil, err
	}
	return res.Latencies, nil
}

func (c *Client) ProbeExit(ctx context.Context, nodeID string) (engine.ExitInfo, error) {
	var info engine.ExitInfo
	err := c.Call(ctx, MethodProbeExit, ProbeExitParams{NodeID: nodeID}, &info)
	return info, err
}

func (c *Client) QueryDNS(ctx context.Context, domain string) (engine.DNSQueryResult, error) {
	var res engine.DNSQueryResult
	err := c.Call(ctx, MethodDNSQuery, DNSQueryParams{Domain: domain}, &res)
	return res, err
}

func (c *Client) FlushDNSCache(ctx context.Context) (app.SnapshotView, error) {
	var snap app.SnapshotView
	err := c.Call(ctx, MethodDNSFlush, nil, &snap)
	return snap, err
}

func (c *Client) Connections(ctx context.Context) (engine.ConnectionsView, error) {
	var view engine.ConnectionsView
	err := c.Call(ctx, MethodConnectionsList, nil, &view)
	return view, err
}

func (c *Client) CloseConnection(ctx context.Context, id string) (bool, error) {
	var res ConnectionCloseResult
	if err := c.Call(ctx, MethodConnectionsClose, ConnectionCloseParams{ID: id}, &res); err != nil {
		return false, err
	}
	return res.Closed, nil
}

func (c *Client) CloseAllConnections(ctx context.Context) (int, error) {
	var res ConnectionCloseAllResult
	if err := c.Call(ctx, MethodConnectionsCloseAll, nil, &res); err != nil {
		return 0, err
	}
	return res.ClosedCount, nil
}

func (c *Client) ConfigureSync(ctx context.Context, cfg sync.Config, secrets sync.Secrets, autoSync bool) (app.SnapshotView, error) {
	var snap app.SnapshotView
	err := c.Call(ctx, MethodSyncConfigure, SyncConfigureParams{
		Config:   cfg,
		Secrets:  secrets,
		AutoSync: autoSync,
	}, &snap)
	return snap, err
}

func (c *Client) TestSyncConnection(ctx context.Context) error {
	return c.Call(ctx, MethodSyncTest, nil, nil)
}

func (c *Client) RunSync(ctx context.Context, action string, force bool) (sync.SyncResult, error) {
	var res sync.SyncResult
	err := c.Call(ctx, MethodSyncRun, SyncRunParams{Action: action, Force: force}, &res)
	return res, err
}

func (c *Client) MigrateV1(ctx context.Context, fromDir string, apply bool) (config.MigrateReport, []byte, error) {
	var res MigrateV1Result
	if err := c.Call(ctx, MethodMigrateV1, MigrateV1Params{FromDir: fromDir, Apply: apply}, &res); err != nil {
		return config.MigrateReport{}, nil, err
	}
	return res.Report, []byte(res.YAML), nil
}

func (c *Client) UWPLoopbackStatus(ctx context.Context) (sysproxy.UWPStatus, error) {
	var st sysproxy.UWPStatus
	err := c.Call(ctx, MethodUWPStatus, nil, &st)
	return st, err
}

func (c *Client) ExemptAllUWP(ctx context.Context) (int, error) {
	var res UWPExemptAllResult
	if err := c.Call(ctx, MethodUWPExemptAll, nil, &res); err != nil {
		return 0, err
	}
	return res.Exempted, nil
}
