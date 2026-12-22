package ipcclient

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

	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/sync"
	"github.com/vane-proxy/vane/core/sysproxy"
)

const maxIPCFrameBytes = 8 << 20

// Client speaks Vane 2.0 NDJSON RPC and 1Hz event stream over a Named Pipe.
type Client struct {
	pipeName    string
	dialTimeout time.Duration
	seq         atomic.Uint64
}

// NewClient constructs a Named Pipe client targeting pipeName.
func NewClient(pipeName string) *Client {
	return &Client{
		pipeName:    strings.TrimSpace(pipeName),
		dialTimeout: defaultDialTimeout,
	}
}

// PipeName returns the target Named Pipe path.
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

// Subscribe opens a persistent Named Pipe stream, verifies the immediate initial
// snapshot frame, and pushes subsequent 1Hz tick, snapshot, warnings, and error frames.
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

	_ = conn.SetReadDeadline(time.Now().Add(8 * time.Second))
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
	if firstEvent.Snapshot != nil {
		firstEvent.Snapshot.DecorateRedacted()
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
			if ev.Snapshot != nil {
				ev.Snapshot.DecorateRedacted()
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

// --- Typed RPC methods ---

func (c *Client) Snapshot(ctx context.Context) (SnapshotView, error) {
	var snap SnapshotView
	err := c.Call(ctx, MethodSnapshot, nil, &snap)
	if err == nil {
		snap.DecorateRedacted()
	}
	return snap, err
}

func (c *Client) SetTakeover(ctx context.Context, enabled bool, method string) (SnapshotView, error) {
	var snap SnapshotView
	err := c.Call(ctx, MethodTakeoverSet, map[string]any{
		"enabled": enabled,
		"method":  method,
	}, &snap)
	if err == nil {
		snap.DecorateRedacted()
	}
	return snap, err
}

func (c *Client) SetMode(ctx context.Context, mode string) (SnapshotView, error) {
	var snap SnapshotView
	err := c.Call(ctx, MethodModeSet, map[string]any{"mode": mode}, &snap)
	if err == nil {
		snap.DecorateRedacted()
	}
	return snap, err
}

func (c *Client) SelectOutbound(ctx context.Context, groupID, targetID string) (SnapshotView, error) {
	var snap SnapshotView
	err := c.Call(ctx, MethodOutboundSelect, map[string]any{
		"groupId":  groupID,
		"targetId": targetID,
	}, &snap)
	if err == nil {
		snap.DecorateRedacted()
	}
	return snap, err
}

func (c *Client) UpsertOutboundGroup(ctx context.Context, g config.OutboundGroupConfig) (SnapshotView, error) {
	var snap SnapshotView
	err := c.Call(ctx, MethodOutboundUpsert, g, &snap)
	if err == nil {
		snap.DecorateRedacted()
	}
	return snap, err
}

func (c *Client) RemoveOutboundGroup(ctx context.Context, id string) (SnapshotView, error) {
	var snap SnapshotView
	err := c.Call(ctx, MethodOutboundRemove, map[string]any{"id": id}, &snap)
	if err == nil {
		snap.DecorateRedacted()
	}
	return snap, err
}

func (c *Client) RefreshProviders(ctx context.Context, ids []string) ([]ProviderView, error) {
	var res struct {
		Providers    []ProviderView `json:"providers"`
		RefreshError string         `json:"refreshError,omitempty"`
	}
	if err := c.Call(ctx, MethodProviderRefresh, map[string]any{"ids": ids}, &res); err != nil {
		return nil, err
	}
	if len(res.Providers) > 0 {
		snap := SnapshotView{Providers: res.Providers}
		snap.DecorateRedacted()
		res.Providers = snap.Providers
	}
	if res.RefreshError != "" {
		return res.Providers, errors.New(res.RefreshError)
	}
	return res.Providers, nil
}

func (c *Client) SetProviderEnabled(ctx context.Context, id string, enabled bool) (SnapshotView, error) {
	var snap SnapshotView
	err := c.Call(ctx, MethodProviderSetEnabled, map[string]any{
		"id":      id,
		"enabled": enabled,
	}, &snap)
	if err == nil {
		snap.DecorateRedacted()
	}
	return snap, err
}

func (c *Client) UpsertProvider(ctx context.Context, p config.ProviderConfig) (SnapshotView, error) {
	var snap SnapshotView
	err := c.Call(ctx, MethodProviderUpsert, map[string]any{"provider": p}, &snap)
	if err == nil {
		snap.DecorateRedacted()
	}
	return snap, err
}

func (c *Client) RemoveProvider(ctx context.Context, id string) (SnapshotView, error) {
	var snap SnapshotView
	err := c.Call(ctx, MethodProviderRemove, map[string]any{"id": id}, &snap)
	if err == nil {
		snap.DecorateRedacted()
	}
	return snap, err
}

func (c *Client) SetRouteTarget(ctx context.Context, index int, to string) (SnapshotView, error) {
	var snap SnapshotView
	err := c.Call(ctx, MethodRouteSetTarget, map[string]any{
		"index": index,
		"to":    to,
	}, &snap)
	if err == nil {
		snap.DecorateRedacted()
	}
	return snap, err
}

func (c *Client) UpsertRoute(ctx context.Context, match config.MatchList, to string) (SnapshotView, error) {
	var snap SnapshotView
	err := c.Call(ctx, MethodRouteUpsert, map[string]any{
		"match": match,
		"to":    to,
	}, &snap)
	if err == nil {
		snap.DecorateRedacted()
	}
	return snap, err
}

func (c *Client) UpdateRouteRules(ctx context.Context, index int, match, exclude []string) (SnapshotView, error) {
	var snap SnapshotView
	err := c.Call(ctx, MethodRouteUpdateRules, map[string]any{
		"index":   index,
		"match":   match,
		"exclude": exclude,
	}, &snap)
	if err == nil {
		snap.DecorateRedacted()
	}
	return snap, err
}

func (c *Client) AddRouteRule(ctx context.Context, index int, token string) (SnapshotView, error) {
	var snap SnapshotView
	err := c.Call(ctx, MethodRouteRuleAdd, map[string]any{"index": index, "token": token}, &snap)
	if err == nil {
		snap.DecorateRedacted()
	}
	return snap, err
}

func (c *Client) RemoveRouteRule(ctx context.Context, index int, token string) (SnapshotView, error) {
	var snap SnapshotView
	err := c.Call(ctx, MethodRouteRuleRemove, map[string]any{"index": index, "token": token}, &snap)
	if err == nil {
		snap.DecorateRedacted()
	}
	return snap, err
}

func (c *Client) RouteRules(ctx context.Context, index int, query string, offset, limit int) (RouteRulesPage, error) {
	var page RouteRulesPage
	err := c.Call(ctx, MethodRouteRulesList, map[string]any{
		"index":  index,
		"query":  query,
		"offset": offset,
		"limit":  limit,
	}, &page)
	return page, err
}

func (c *Client) RuleTable(ctx context.Context, query, target string, offset, limit int) (RuleTablePage, error) {
	var page RuleTablePage
	err := c.Call(ctx, MethodRuleList, map[string]any{"query": query, "target": target, "offset": offset, "limit": limit}, &page)
	return page, err
}

func (c *Client) AddRule(ctx context.Context, value, to string) (SnapshotView, error) {
	var snap SnapshotView
	err := c.Call(ctx, MethodRuleAdd, map[string]any{"value": value, "to": to}, &snap)
	if err == nil {
		snap.DecorateRedacted()
	}
	return snap, err
}

func (c *Client) RemoveRule(ctx context.Context, index int, value string) (SnapshotView, error) {
	var snap SnapshotView
	err := c.Call(ctx, MethodRuleRemove, map[string]any{"index": index, "value": value}, &snap)
	if err == nil {
		snap.DecorateRedacted()
	}
	return snap, err
}

func (c *Client) SetRuleTarget(ctx context.Context, index int, to string) (SnapshotView, error) {
	var snap SnapshotView
	err := c.Call(ctx, MethodRuleSetTarget, map[string]any{"index": index, "to": to}, &snap)
	if err == nil {
		snap.DecorateRedacted()
	}
	return snap, err
}

func (c *Client) MoveRule(ctx context.Context, index, delta int) (SnapshotView, error) {
	var snap SnapshotView
	err := c.Call(ctx, MethodRuleMove, map[string]any{"index": index, "delta": delta}, &snap)
	if err == nil {
		snap.DecorateRedacted()
	}
	return snap, err
}

func (c *Client) InspectRoute(ctx context.Context, index int, query string, limit int) (RouteInspectView, error) {
	var view RouteInspectView
	err := c.Call(ctx, MethodRouteInspect, map[string]any{
		"index": index,
		"query": query,
		"limit": limit,
	}, &view)
	return view, err
}

func (c *Client) RemoveRoute(ctx context.Context, index int) (SnapshotView, error) {
	var snap SnapshotView
	err := c.Call(ctx, MethodRouteRemove, map[string]any{"index": index}, &snap)
	if err == nil {
		snap.DecorateRedacted()
	}
	return snap, err
}

func (c *Client) GetRawYAML(ctx context.Context) (string, error) {
	var res struct {
		YAML string `json:"yaml"`
	}
	if err := c.Call(ctx, MethodYAMLGetRaw, nil, &res); err != nil {
		return "", err
	}
	return res.YAML, nil
}

func (c *Client) ValidateYAML(ctx context.Context, raw string) error {
	var res struct {
		Valid bool `json:"valid"`
	}
	return c.Call(ctx, MethodYAMLValidate, map[string]any{"yaml": raw}, &res)
}

func (c *Client) SaveRawYAML(ctx context.Context, raw string) (SnapshotView, error) {
	var snap SnapshotView
	err := c.Call(ctx, MethodYAMLSaveRaw, map[string]any{"yaml": raw}, &snap)
	if err == nil {
		snap.DecorateRedacted()
	}
	return snap, err
}

func (c *Client) SetLocalPortAndLan(ctx context.Context, mixedPort uint16, allowLan bool) (SnapshotView, error) {
	var snap SnapshotView
	err := c.Call(ctx, MethodLocalSetPortLan, map[string]any{
		"mixedPort": mixedPort,
		"allowLan":  allowLan,
	}, &snap)
	if err == nil {
		snap.DecorateRedacted()
	}
	return snap, err
}

func (c *Client) SetMCPAllowWrite(ctx context.Context, allow bool) (SnapshotView, error) {
	var snap SnapshotView
	err := c.Call(ctx, MethodLocalSetMCPWrite, map[string]any{"allow": allow}, &snap)
	if err == nil {
		snap.DecorateRedacted()
	}
	return snap, err
}

func (c *Client) SetTheme(ctx context.Context, theme string) (SnapshotView, error) {
	var snap SnapshotView
	err := c.Call(ctx, MethodLocalSetTheme, map[string]any{"theme": theme}, &snap)
	if err == nil {
		snap.DecorateRedacted()
	}
	return snap, err
}

func (c *Client) ProbeLatency(ctx context.Context, target string) (map[string]uint16, error) {
	var res struct {
		Latencies map[string]uint16 `json:"latencies"`
	}
	if err := c.Call(ctx, MethodProbeLatency, map[string]any{"target": target}, &res); err != nil {
		return nil, err
	}
	return res.Latencies, nil
}

func (c *Client) ProbeExit(ctx context.Context, nodeID string) (ExitInfo, error) {
	var info ExitInfo
	err := c.Call(ctx, MethodProbeExit, map[string]any{"nodeId": nodeID}, &info)
	return info, err
}

func (c *Client) FlushDNSCache(ctx context.Context) (SnapshotView, error) {
	var snap SnapshotView
	err := c.Call(ctx, MethodDNSFlush, nil, &snap)
	if err == nil {
		snap.DecorateRedacted()
	}
	return snap, err
}

func (c *Client) Connections(ctx context.Context) (ConnectionsView, error) {
	var view ConnectionsView
	err := c.Call(ctx, MethodConnectionsList, nil, &view)
	return view, err
}

func (c *Client) CloseConnection(ctx context.Context, id string) (bool, error) {
	var res struct {
		Closed bool `json:"closed"`
	}
	if err := c.Call(ctx, MethodConnectionsClose, map[string]any{"id": id}, &res); err != nil {
		return false, err
	}
	return res.Closed, nil
}

func (c *Client) CloseAllConnections(ctx context.Context) (int, error) {
	var res struct {
		ClosedCount int `json:"closedCount"`
	}
	if err := c.Call(ctx, MethodConnectionsCloseAll, nil, &res); err != nil {
		return 0, err
	}
	return res.ClosedCount, nil
}

func (c *Client) ConfigureSync(ctx context.Context, cfg sync.Config, secrets sync.Secrets, autoSync bool) (SnapshotView, error) {
	var snap SnapshotView
	err := c.Call(ctx, MethodSyncConfigure, map[string]any{
		"config":   cfg,
		"secrets":  secrets,
		"autoSync": autoSync,
	}, &snap)
	if err == nil {
		snap.DecorateRedacted()
	}
	return snap, err
}

func (c *Client) TestSyncConnection(ctx context.Context) error {
	return c.Call(ctx, MethodSyncTest, nil, nil)
}

func (c *Client) RunSync(ctx context.Context, action string, force bool) (SyncOutcome, error) {
	var res sync.SyncResult
	err := c.Call(ctx, MethodSyncRun, map[string]any{
		"action": action,
		"force":  force,
	}, &res)
	if err != nil {
		var conflict *sync.ConflictError
		if errors.As(err, &conflict) {
			return SyncOutcome{Conflict: conflict}, nil
		}
		return SyncOutcome{}, err
	}
	return SyncOutcome{Result: &res}, nil
}

func (c *Client) UWPLoopbackStatus(ctx context.Context) (sysproxy.UWPStatus, error) {
	var st sysproxy.UWPStatus
	err := c.Call(ctx, MethodUWPStatus, nil, &st)
	return st, err
}

func (c *Client) ExemptAllUWP(ctx context.Context) (int, error) {
	var res struct {
		Exempted int `json:"exempted"`
	}
	if err := c.Call(ctx, MethodUWPExemptAll, nil, &res); err != nil {
		return 0, err
	}
	return res.Exempted, nil
}
