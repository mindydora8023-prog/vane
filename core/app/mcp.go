// MCP approval gate broker, policy management, and tool execution wiring.
package app

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/vane-proxy/vane/core/api"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/mcp"
	"github.com/vane-proxy/vane/core/platform"
	vanesync "github.com/vane-proxy/vane/core/sync"
)

// mcpBroker is the approval gate. It is a field on App so a test can replace it.
type mcpBroker interface {
	Request(ctx context.Context, tool, summary string, arguments any) (mcp.Decision, error)
	Decide(id string, approve bool) error
	Pending() []mcp.Pending
	Count() int
}

// initPhase2B wires sync and the approval gate. It is called from New.
//
// The broker's window check is a method on App rather than a flag, because the answer
// changes: the window can be closed while a request waits, and a flag would need someone
// to keep it current.
func (a *App) initPhase2B() {
	box := a.opts.SecretBox
	if box == nil {
		box = platform.DefaultSecretBox()
	}
	a.secretBox = box
	a.syncMgr = vanesync.NewManager(a.opts.DataDir, a.store, box)
	// The fallback route for a WebDAV server that only the proxy can reach. On Android
	// Vane is excluded from its own tunnel, so its sockets leave the phone directly.
	a.syncMgr.SetProxyAddrFunc(a.syncProxyAddr)
	broker := mcp.NewApprovalBroker(a.HasActiveUI)
	broker.OnChange = a.broadcastSnapshot
	a.mcpBroker = broker
	a.autoSyncTimer = nil
}

// HasActiveUI reports whether a client is connected that could show a dialog.
//
// A WebSocket subscriber is the only thing that counts. The tray popover connects one
// too, so a request can be approved from there - which is the case that matters, because
// the main window is often closed while an agent is working.
func (a *App) HasActiveUI() bool {
	a.subMu.Lock()
	defer a.subMu.Unlock()
	return len(a.subscribers) > 0
}

// --- MCP --------------------------------------------------------------------

// MCPPolicyView is the tool policy table.
func (a *App) MCPPolicyView() api.MCPPolicyView {
	local := a.store.Local()
	overrides := local.MCPToolPolicy

	list := mcp.PolicyList(overrides)
	tools := make([]api.MCPToolPolicyView, 0, len(list))
	for _, entry := range list {
		tools = append(tools, api.MCPToolPolicyView{
			Name:        entry.Name,
			Default:     string(entry.Default),
			Effective:   string(entry.Effective),
			Summary:     entry.Summary,
			Description: entry.Description,
		})
	}
	return api.MCPPolicyView{Tools: tools, ActiveUI: a.HasActiveUI()}
}

// UpdateMCPPolicy changes one tool's policy.
func (a *App) UpdateMCPPolicy(tool, policy string) error {
	if _, ok := mcp.ToolByName(tool); !ok {
		return fmt.Errorf("app: no MCP tool named %q", tool)
	}
	candidate := mcp.Policy(policy)
	if !mcp.ValidPolicy(candidate) {
		// A value the server does not understand is refused here rather than ignored:
		// the UI has three buttons, and a fourth spelling means a bug worth reporting.
		return fmt.Errorf("app: %q is not a policy (want allow, ask or deny)", policy)
	}

	if err := a.store.UpdateLocal(func(c *config.LocalConfig) error {
		if c.MCPToolPolicy == nil {
			c.MCPToolPolicy = map[string]string{}
		}
		c.MCPToolPolicy[tool] = string(candidate)
		return nil
	}); err != nil {
		return err
	}
	a.broadcastSnapshot()
	return nil
}

// DecideMCPApproval answers a pending request.
func (a *App) DecideMCPApproval(id string, approve bool) error {
	a.mu.RLock()
	broker := a.mcpBroker
	a.mu.RUnlock()
	if broker == nil {
		return errors.New("app: no approval is being asked")
	}
	return broker.Decide(id, approve)
}

// MCPApprovalsView is the pending list, for the snapshot.
func (a *App) MCPApprovalsView() []api.MCPApprovalView {
	a.mu.RLock()
	broker := a.mcpBroker
	a.mu.RUnlock()
	if broker == nil {
		return []api.MCPApprovalView{}
	}
	pending := broker.Pending()
	out := make([]api.MCPApprovalView, 0, len(pending))
	for _, entry := range pending {
		out = append(out, api.MCPApprovalView{
			ID:        entry.ID,
			Tool:      entry.Tool,
			Summary:   entry.Summary,
			Arguments: entry.Arguments,
			CreatedAt: entry.CreatedAt,
			ExpiresAt: entry.ExpiresAt,
		})
	}
	return out
}

// ExecuteMCPTool runs one tool, enforcing its policy.
//
// The order is the safety model:
//
//  1. An unknown tool is refused, so a typo cannot reach the executor.
//  2. A denied tool is refused without asking: the user said no once.
//  3. An allowed tool runs.
//  4. An ask tool asks, which is where a headless run fails immediately rather than
//     waiting for a window that is not there.
//
// The result is redacted before it is returned, so no caller can leak what the tool read.
func (a *App) ExecuteMCPTool(ctx context.Context, tool string, args map[string]any) (any, error) {
	definition, ok := mcp.ToolByName(tool)
	if !ok {
		return nil, fmt.Errorf("app: no MCP tool named %q", tool)
	}
	policy := mcp.EffectivePolicy(tool, a.store.Local().MCPToolPolicy)

	switch policy {
	case mcp.PolicyDeny:
		return nil, fmt.Errorf("app: the tool %q is denied by policy", tool)

	case mcp.PolicyAsk:
		a.mu.RLock()
		broker := a.mcpBroker
		a.mu.RUnlock()
		if broker == nil {
			return nil, errors.New("app: no approval gate is available")
		}
		// The arguments are redacted before they reach the dialog: a passphrase typed
		// into a form is not something a banner should display.
		decision, err := broker.Request(ctx, tool, definition.Summary, mcp.RedactValue(args))
		if err != nil {
			// The gate distinguishes "nothing could ask" from "a person refused". The
			// first is the case a headless run always hits, and the API maps it to a
			// status the caller can branch on, so it is wrapped rather than flattened.
			if errors.Is(err, mcp.ErrNoUI) {
				return nil, fmt.Errorf("%w: %v", api.ErrNoWindow, err)
			}
			return nil, err
		}
		if !decision.Approved {
			switch decision.Reason {
			case "timeout":
				return nil, fmt.Errorf("app: the request to run %q timed out; nobody answered", tool)
			case "cancelled":
				return nil, fmt.Errorf("app: the request to run %q was cancelled", tool)
			default:
				return nil, fmt.Errorf("app: the request to run %q was denied", tool)
			}
		}
	}

	result, err := a.runMCPTool(ctx, tool, args)
	if err != nil {
		return nil, err
	}
	return mcp.RedactValue(result), nil
}

// runMCPTool is the executor: the tools themselves.
func (a *App) runMCPTool(ctx context.Context, tool string, args map[string]any) (any, error) {
	switch tool {
	case "vane_status":
		return a.mcpStatusView(), nil

	case "vane_list_routes":
		snap := a.Snapshot()
		return snap.Routes, nil

	case "vane_list_providers":
		snap := a.Snapshot()
		return snap.Providers, nil

	case "vane_test_rule":
		host := stringArg(args, "host")
		if host == "" {
			return nil, errors.New("app: vane_test_rule needs a host")
		}
		return a.mcpRuleTest(host)

	case "vane_list_connections":
		return a.mcpConnections(ctx)

	case "vane_conn_history":
		return map[string]any{"items": a.mon.ConnHistory(100)}, nil

	case "vane_query_dns":
		host := stringArg(args, "host")
		if host == "" {
			return nil, errors.New("app: vane_query_dns needs a host")
		}
		qtype := stringArg(args, "type")
		if qtype == "" {
			qtype = "A"
		}
		return a.QueryDNS(ctx, host, qtype)

	case "vane_get_logs":
		level := stringArg(args, "level")
		return a.mcpLogs(level)

	case "vane_set_mode":
		mode := stringArg(args, "mode")
		if err := a.SetMode(config.EngineMode(mode)); err != nil {
			return nil, err
		}
		return map[string]any{"mode": mode}, nil

	case "vane_set_takeover":
		enabled, ok := boolArg(args, "enabled")
		if !ok {
			return nil, errors.New("app: vane_set_takeover needs enabled")
		}
		method := config.TakeoverMethod(stringArg(args, "method"))
		if method == "" {
			method = a.store.Local().TakeoverMethod
		}
		if err := a.SetTakeover(enabled, method); err != nil {
			return nil, err
		}
		return map[string]any{"enabled": enabled, "method": string(method)}, nil

	case "vane_select_node":
		group, node := stringArg(args, "groupId"), stringArg(args, "node")
		if group == "" || node == "" {
			return nil, errors.New("app: vane_select_node needs groupId and node")
		}
		if err := a.SelectNode(group, node); err != nil {
			return nil, err
		}
		return map[string]any{"groupId": group, "node": node}, nil

	case "vane_set_route_lock":
		group := stringArg(args, "groupId")
		locked, ok := boolArg(args, "locked")
		if group == "" || !ok {
			return nil, errors.New("app: vane_set_route_lock needs groupId and locked")
		}
		warning, err := a.SetLock(group, locked)
		if err != nil {
			return nil, err
		}
		out := map[string]any{"groupId": group, "locked": locked}
		if warning != "" {
			// The lock was written and cannot be kept. Passing the warning on is the
			// point: a model that reported "locked" would be lying to its user.
			out["warning"] = warning
		}
		return out, nil

	case "vane_add_rule":
		group, text := stringArg(args, "groupId"), stringArg(args, "text")
		if group == "" || text == "" {
			return nil, errors.New("app: vane_add_rule needs groupId and text")
		}
		drop, _ := boolArg(args, "drop")
		rule, err := a.AddRule(group, text, drop)
		if err != nil {
			return nil, err
		}
		return rule, nil

	case "vane_flush_cache":
		if err := a.FlushCache(ctx); err != nil {
			return nil, err
		}
		return map[string]any{"flushed": true}, nil

	case "vane_probe_speed":
		group := stringArg(args, "groupId")
		if err := a.ProbeSpeed(ctx, group); err != nil {
			return nil, err
		}
		return map[string]any{"started": true}, nil

	case "vane_sync_now":
		pulled, err := a.SyncNow(ctx)
		if err != nil {
			return nil, err
		}
		return map[string]any{"pulled": pulled}, nil

	default:
		return nil, fmt.Errorf("app: the tool %q is not implemented", tool)
	}
}

// mcpStatusView is the status tool's answer.
//
// A summarised view rather than the whole snapshot: a model asking "what is the state"
// needs the health, the mode and the port, and sending the route matrix for it would be
// noise that costs tokens and hides the answer.
func (a *App) mcpStatusView() map[string]any {
	snap := a.Snapshot()
	return map[string]any{
		"version":       snap.Version,
		"health":        snap.Health,
		"mode":          snap.Mode,
		"takeover":      snap.Takeover.Enabled,
		"method":        snap.Takeover.Method,
		"engineRunning": snap.Takeover.EngineRunning,
		"mixedPort":     snap.Takeover.MixedPort,
		"lockEffective": snap.LockEffective,
		"routeCount":    len(snap.Routes),
		"providerCount": len(snap.Providers),
		"alertCount":    len(snap.Alerts),
	}
}

// mcpRuleTest answers where a host would go.
func (a *App) mcpRuleTest(host string) (any, error) {
	result, err := a.TestAddress(host)
	if err != nil {
		return nil, err
	}
	return result, nil
}

// mcpConnections reads the live connection list.
func (a *App) mcpConnections(ctx context.Context) (any, error) {
	a.mu.RLock()
	controller := a.controller
	a.mu.RUnlock()
	if controller == nil {
		return map[string]any{"items": []any{}, "note": "the engine is not running"}, nil
	}
	connections, err := controller.GetConnections(ctx)
	if err != nil {
		return nil, err
	}
	return connections, nil
}

// mcpLogs reads the log ring.
func (a *App) mcpLogs(level string) (any, error) {
	entries := a.mon.Logs(strings.TrimSpace(level))
	return map[string]any{"items": entries}, nil
}

// stringArg reads a string argument.
func stringArg(args map[string]any, name string) string {
	if args == nil {
		return ""
	}
	value, _ := args[name].(string)
	return strings.TrimSpace(value)
}

// boolArg reads a boolean argument, reporting whether it was there.
func boolArg(args map[string]any, name string) (bool, bool) {
	if args == nil {
		return false, false
	}
	value, ok := args[name].(bool)
	return value, ok
}
