package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/vane-proxy/vane/core/app"
	"github.com/vane-proxy/vane/core/compiler"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/engine"
	"github.com/vane-proxy/vane/core/redact"
	"github.com/vane-proxy/vane/core/sysproxy"
)

// Tool names exposed by `vane mcp`.
// Raw YAML read/write tools are intentionally and permanently omitted.
const (
	// Read-only tools (always available):
	ToolStatus          = "vane_status"
	ToolListOutbounds   = "vane_list_outbounds"
	ToolListProviders   = "vane_list_providers"
	ToolListRoutes      = "vane_list_routes"
	ToolExplainRoute    = "vane_explain_route"
	ToolQueryDNS        = "vane_query_dns"
	ToolListConnections = "vane_list_connections"
	ToolProbeLatency    = "vane_probe_latency"
	ToolProbeExit       = "vane_probe_exit"

	// Structured write tools (gated by static local.json mcpAllowWrite):
	ToolSetTakeover      = "vane_set_takeover"
	ToolSetMode          = "vane_set_mode"
	ToolSelectOutbound   = "vane_select_outbound"
	ToolSetRoute         = "vane_set_route"
	ToolRemoveRoute      = "vane_remove_route"
	ToolRefreshProviders = "vane_refresh_providers"
	ToolToggleProvider   = "vane_toggle_provider"
	ToolFlushDNSCache    = "vane_flush_dns_cache"
	ToolCloseConnections = "vane_close_connections"
)

// ToolDefinition describes one MCP tool entry in `tools/list`.
type ToolDefinition struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// ToolContentBlock is a single content item inside an MCP `tools/call` result.
type ToolContentBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// ToolCallResult is the standard MCP `tools/call` response body.
type ToolCallResult struct {
	Content []ToolContentBlock `json:"content"`
	IsError bool               `json:"isError,omitempty"`
}

// ServerOptions configures a Vane MCP server instance.
type ServerOptions struct {
	Backend Backend
	// AlignUserSysProxy optionally overrides desktop WinINet alignment when
	// vane_set_takeover runs in the interactive user session and !snap.NoSystemProxy.
	// When nil, a default sysproxy.Manager aligns HKCU + InternetSetOptionW
	// automatically whenever !snap.NoSystemProxy.
	AlignUserSysProxy func(snap app.SnapshotView) error
}

// Server dispatches MCP tool listings and redacted, write-gated tool invocations.
type Server struct {
	backend           Backend
	alignUserSysProxy func(snap app.SnapshotView) error
}

// NewServer constructs an MCP Server backed by opts.Backend.
func NewServer(opts ServerOptions) *Server {
	alignFn := opts.AlignUserSysProxy
	if alignFn == nil {
		alignFn = defaultAlignUserSysProxy
	}
	return &Server{
		backend:           opts.Backend,
		alignUserSysProxy: alignFn,
	}
}

func defaultAlignUserSysProxy(snap app.SnapshotView) error {
	if snap.NoSystemProxy {
		return nil
	}
	mgr := sysproxy.NewManager(sysproxy.Options{NoSystemProxy: snap.NoSystemProxy})
	return mgr.AlignUserSession(
		snap.Local.TakeoverEnabled,
		snap.Local.TakeoverMethod,
		snap.Local.MixedPort,
		snap.HostNet,
	)
}

// ListTools returns the complete catalog of read-only and structured write MCP tools.
func (s *Server) ListTools() []ToolDefinition {
	return []ToolDefinition{
		// --- Read-only tools ---
		{
			Name:        ToolStatus,
			Description: "获取 Vane 2.0 核心运行态摘要（已脱敏）：总开关、接入方式（system-proxy/tun）、路由模式、主出口、流量统计与编译告警。",
			InputSchema: objectSchema(nil, nil),
		},
		{
			Name:        ToolListOutbounds,
			Description: "列出当前所有策略出站组、选中节点以及统一节点池（含来源短标 sourceBadge、地区、延迟与按需探测的出口 IP 信息）。",
			InputSchema: objectSchema(map[string]any{
				"group":  map[string]any{"type": "string", "description": "可选：仅过滤指定出站组 ID"},
				"source": map[string]any{"type": "string", "description": "可选：按来源 ID 或来源短标过滤节点"},
				"region": map[string]any{"type": "string", "description": "可选：按地区码（如 HK/JP/US/SG）过滤节点"},
			}, nil),
		},
		{
			Name:        ToolListProviders,
			Description: "列出订阅节点源状态（URL 已强制脱敏为 scheme://host，包含启停状态、节点数、流量余量与脱敏错误摘要）。",
			InputSchema: objectSchema(nil, nil),
		},
		{
			Name:        ToolListRoutes,
			Description: "列出当前路由模式、例外分流规则及其编译生效状态与降级告警。",
			InputSchema: objectSchema(nil, nil),
		},
		{
			Name:        ToolExplainRoute,
			Description: "模拟查询指定域名、目标 IP 或进程/应用名命中哪条分流规则以及最终解析的出站链路。",
			InputSchema: objectSchema(map[string]any{
				"domain": map[string]any{"type": "string", "description": "待测域名（或直接填 IP）"},
				"ip":     map[string]any{"type": "string", "description": "待测目标 IPv4/IPv6 地址"},
				"app":    map[string]any{"type": "string", "description": "待测桌面进程名（如 Weixin.exe）或 Android 包名"},
			}, nil),
		},
		{
			Name:        ToolQueryDNS,
			Description: "通过当前运行中的 sing-box DNSRouter 实时解析域名 A/AAAA 记录并标注是否为 Fake-IP。",
			InputSchema: objectSchema(map[string]any{
				"domain": map[string]any{"type": "string", "description": "要查询的域名"},
			}, []string{"domain"}),
		},
		{
			Name:        ToolListConnections,
			Description: "列出活动连接与近期已关闭连接（支持关键字过滤与条数限制）。",
			InputSchema: objectSchema(map[string]any{
				"keyword":       map[string]any{"type": "string", "description": "可选：按域名、IP、应用名或出站名过滤"},
				"includeClosed": map[string]any{"type": "boolean", "description": "是否包含近期已关闭连接（默认 true）"},
				"limit":         map[string]any{"type": "integer", "description": "每类最多返回条数（默认 50，最大 200）"},
			}, nil),
		},
		{
			Name:        ToolProbeLatency,
			Description: "按需并发测试指定出站组、单节点或全池节点的 HTTP 往返延迟（毫秒）。",
			InputSchema: objectSchema(map[string]any{
				"target": map[string]any{"type": "string", "description": "可选：出站组 ID、节点 Tag，留空则测全部代理节点"},
			}, nil),
		},
		{
			Name:        ToolProbeExit,
			Description: "按需通过指定节点探测出口 IP 与国家/地区（不改变当前选点）。",
			InputSchema: objectSchema(map[string]any{
				"nodeTag": map[string]any{"type": "string", "description": "要探测的节点 Tag（留空默认探测主出口 proxy）"},
			}, nil),
		},

		// --- Structured write tools (require local.json mcpAllowWrite == true) ---
		{
			Name:        ToolSetTakeover,
			Description: "【写操作：需开启 mcpAllowWrite】开启或关闭系统流量接管，并可切换接入方式（system-proxy 或 tun）。",
			InputSchema: objectSchema(map[string]any{
				"enabled": map[string]any{"type": "boolean", "description": "是否开启流量接管"},
				"method":  map[string]any{"type": "string", "enum": []string{"system-proxy", "tun"}, "description": "可选：接管方式（system-proxy 或 tun）"},
			}, []string{"enabled"}),
		},
		{
			Name:        ToolSetMode,
			Description: "【写操作：需开启 mcpAllowWrite】切换全局路由模式（rule / global / direct）。",
			InputSchema: objectSchema(map[string]any{
				"mode": map[string]any{"type": "string", "enum": []string{"rule", "global", "direct"}, "description": "路由模式"},
			}, []string{"mode"}),
		},
		{
			Name:        ToolSelectOutbound,
			Description: "【写操作：需开启 mcpAllowWrite】在内存中无感切换指定 selector 出站组（默认主出口 proxy）的选定节点。",
			InputSchema: objectSchema(map[string]any{
				"target": map[string]any{"type": "string", "description": "目标节点或子出站组 Tag"},
				"group":  map[string]any{"type": "string", "description": "可选：selector 出站组 ID（默认 proxy）"},
			}, []string{"target"}),
		},
		{
			Name:        ToolSetRoute,
			Description: "【写操作：需开启 mcpAllowWrite】新增/更新例外分流规则（传 match + to），或按 0 基索引修改现有规则目标（传 index + to），完整保留 vane.yaml 手写注释。",
			InputSchema: objectSchema(map[string]any{
				"index": map[string]any{"type": "integer", "description": "可选：修改现有规则时的 0 基索引"},
				"match": map[string]any{
					"description": "可选：新增或覆盖规则时的匹配令牌数组，例如 [\"domain:claude.ai\", \"suffix:anthropic.com\"]",
					"items":       map[string]any{"type": "string"},
					"type":        "array",
				},
				"to": map[string]any{"type": "string", "description": "目标出站（如 auto、hk-auto、direct、block 或自定义组/节点 ID）"},
			}, []string{"to"}),
		},
		{
			Name:        ToolRemoveRoute,
			Description: "【写操作：需开启 mcpAllowWrite】按 0 基索引删除一条例外分流规则，保留其余注释。",
			InputSchema: objectSchema(map[string]any{
				"index": map[string]any{"type": "integer", "description": "要删除的分流规则 0 基索引"},
			}, []string{"index"}),
		},
		{
			Name:        ToolRefreshProviders,
			Description: "【写操作：需开启 mcpAllowWrite】立即刷新指定或全部已启用订阅源的节点缓存并重建实例。",
			InputSchema: objectSchema(map[string]any{
				"ids": map[string]any{
					"type":        "array",
					"items":       map[string]any{"type": "string"},
					"description": "可选：订阅源 ID 列表；留空则刷新全部已启用订阅源",
				},
			}, nil),
		},
		{
			Name:        ToolToggleProvider,
			Description: "【写操作：需开启 mcpAllowWrite】启用或停用指定订阅源（保留 vane.yaml 注释）并重建实例。",
			InputSchema: objectSchema(map[string]any{
				"id":      map[string]any{"type": "string", "description": "订阅源 ID"},
				"enabled": map[string]any{"type": "boolean", "description": "是否启用"},
			}, []string{"id", "enabled"}),
		},
		{
			Name:        ToolFlushDNSCache,
			Description: "【写操作：需开启 mcpAllowWrite】安全关闭实例、删除 DNS / Fake-IP cache.db 缓存文件并串行重建恢复选点。",
			InputSchema: objectSchema(nil, nil),
		},
		{
			Name:        ToolCloseConnections,
			Description: "【写操作：需开启 mcpAllowWrite】按连接 ID 断开单条活动连接，或设置 all=true 一键断开全部活动连接。",
			InputSchema: objectSchema(map[string]any{
				"id":  map[string]any{"type": "string", "description": "可选：要断开的单条连接 ID（如 c-12）"},
				"all": map[string]any{"type": "boolean", "description": "可选：设为 true 时断开全部当前活动连接"},
			}, nil),
		},
	}
}

func isWriteTool(name string) bool {
	switch name {
	case ToolSetTakeover,
		ToolSetMode,
		ToolSelectOutbound,
		ToolSetRoute,
		ToolRemoveRoute,
		ToolRefreshProviders,
		ToolToggleProvider,
		ToolFlushDNSCache,
		ToolCloseConnections:
		return true
	default:
		return false
	}
}

// CallTool executes toolName with rawArgs, enforcing static MCPAllowWrite gating
// for all write tools and scrubbing every output field via core/redact.
func (s *Server) CallTool(ctx context.Context, toolName string, rawArgs json.RawMessage) (ToolCallResult, error) {
	if s.backend == nil {
		return toolErrResult("MCP 后端未初始化"), nil
	}
	toolName = strings.TrimSpace(toolName)

	// Static local MCPAllowWrite gate — zero interactive approval bar, zero blocking!
	if isWriteTool(toolName) {
		snap, err := s.backend.RedactedSnapshot(ctx)
		if err != nil {
			return toolErrResult("读取 Vane 状态失败: " + err.Error()), nil
		}
		if !snap.Local.MCPAllowWrite {
			return toolErrResult("MCP 写权限未开启（mcpAllowWrite=false）：请在 Vane 配置页或 local.json 中将 mcpAllowWrite 设为 true 后再调用写工具。"), nil
		}
	}

	switch toolName {
	case ToolStatus:
		snap, err := s.backend.RedactedSnapshot(ctx)
		if err != nil {
			return toolErrResult(err.Error()), nil
		}
		snap = snap.Redacted()
		return toolOKResult(buildStatusSummary(snap))

	case ToolListOutbounds:
		var args struct {
			Group  string `json:"group"`
			Source string `json:"source"`
			Region string `json:"region"`
		}
		if err := parseToolArgs(rawArgs, &args); err != nil {
			return toolErrResult(err.Error()), nil
		}
		snap, err := s.backend.RedactedSnapshot(ctx)
		if err != nil {
			return toolErrResult(err.Error()), nil
		}
		snap = snap.Redacted()

		groups := snap.Groups
		if gFilter := strings.TrimSpace(args.Group); gFilter != "" {
			filtered := make([]compiler.GroupView, 0, 1)
			for _, g := range groups {
				if strings.EqualFold(g.ID, gFilter) {
					filtered = append(filtered, g)
				}
			}
			groups = filtered
		}

		nodes := snap.Nodes
		srcFilter := strings.TrimSpace(args.Source)
		regFilter := strings.ToUpper(strings.TrimSpace(args.Region))
		if srcFilter != "" || regFilter != "" {
			filtered := make([]app.NodeStatusView, 0, len(nodes))
			for _, n := range nodes {
				if srcFilter != "" && !strings.EqualFold(n.SourceID, srcFilter) && !strings.EqualFold(n.SourceBadge, srcFilter) {
					continue
				}
				if regFilter != "" && !strings.EqualFold(n.Region, regFilter) {
					continue
				}
				filtered = append(filtered, n)
			}
			nodes = filtered
		}

		return toolOKResult(map[string]any{
			"mainOutbound": snap.MainOutbound,
			"groups":       groups,
			"nodes":        nodes,
		})

	case ToolListProviders:
		snap, err := s.backend.RedactedSnapshot(ctx)
		if err != nil {
			return toolErrResult(err.Error()), nil
		}
		snap = snap.Redacted()
		return toolOKResult(map[string]any{
			"providers": scrubProviders(snap.Providers),
		})

	case ToolListRoutes:
		snap, err := s.backend.RedactedSnapshot(ctx)
		if err != nil {
			return toolErrResult(err.Error()), nil
		}
		snap = snap.Redacted()
		return toolOKResult(map[string]any{
			"mode":         snap.Local.Mode,
			"mainOutbound": snap.MainOutbound,
			"routes":       snap.Routes,
			"warnings":     snap.Warnings,
		})

	case ToolExplainRoute:
		var args struct {
			Domain string `json:"domain"`
			Host   string `json:"host"`
			IP     string `json:"ip"`
			App    string `json:"app"`
		}
		if err := parseToolArgs(rawArgs, &args); err != nil {
			return toolErrResult(err.Error()), nil
		}
		domain := strings.TrimSpace(args.Domain)
		if domain == "" {
			domain = strings.TrimSpace(args.Host)
		}
		ip := strings.TrimSpace(args.IP)
		appName := strings.TrimSpace(args.App)
		if domain == "" && ip == "" && appName == "" {
			return toolErrResult("vane_explain_route 需要至少提供 domain、ip 或 app 之一"), nil
		}
		res, err := s.backend.Explain(ctx, compiler.ExplainQuery{
			Domain: domain,
			IP:     ip,
			App:    appName,
		})
		if err != nil {
			return toolErrResult(err.Error()), nil
		}
		return toolOKResult(res)

	case ToolQueryDNS:
		var args struct {
			Domain string `json:"domain"`
		}
		if err := parseToolArgs(rawArgs, &args); err != nil {
			return toolErrResult(err.Error()), nil
		}
		if strings.TrimSpace(args.Domain) == "" {
			return toolErrResult("domain 参数不能为空"), nil
		}
		res, err := s.backend.QueryDNS(ctx, args.Domain)
		if err != nil {
			return toolErrResult(err.Error()), nil
		}
		return toolOKResult(res)

	case ToolListConnections:
		args := struct {
			Keyword       string `json:"keyword"`
			IncludeClosed *bool  `json:"includeClosed"`
			Limit         int    `json:"limit"`
		}{
			Limit: 50,
		}
		if err := parseToolArgs(rawArgs, &args); err != nil {
			return toolErrResult(err.Error()), nil
		}
		includeClosed := args.IncludeClosed == nil || *args.IncludeClosed
		limit := args.Limit
		if limit <= 0 {
			limit = 50
		} else if limit > 200 {
			limit = 200
		}

		view, err := s.backend.Connections(ctx)
		if err != nil {
			return toolErrResult(err.Error()), nil
		}
		kw := strings.ToLower(strings.TrimSpace(args.Keyword))
		active := filterConnections(view.Active, kw, limit)
		var closed []engine.ConnectionRecord
		if includeClosed {
			closed = filterConnections(view.Closed, kw, limit)
		}
		return toolOKResult(map[string]any{
			"totalActive": len(view.Active),
			"totalClosed": len(view.Closed),
			"active":      active,
			"closed":      closed,
		})

	case ToolProbeLatency:
		var args struct {
			Target string `json:"target"`
		}
		if err := parseToolArgs(rawArgs, &args); err != nil {
			return toolErrResult(err.Error()), nil
		}
		lats, err := s.backend.ProbeLatency(ctx, args.Target)
		if err != nil {
			return toolErrResult(err.Error()), nil
		}
		return toolOKResult(map[string]any{
			"target":    strings.TrimSpace(args.Target),
			"latencies": lats,
		})

	case ToolProbeExit:
		var args struct {
			NodeTag string `json:"nodeTag"`
			NodeID  string `json:"nodeId"`
		}
		if err := parseToolArgs(rawArgs, &args); err != nil {
			return toolErrResult(err.Error()), nil
		}
		tag := strings.TrimSpace(args.NodeTag)
		if tag == "" {
			tag = strings.TrimSpace(args.NodeID)
		}
		info, err := s.backend.ProbeExit(ctx, tag)
		if err != nil {
			return toolErrResult(err.Error()), nil
		}
		return toolOKResult(info)

	// --- Write tools ---

	case ToolSetTakeover:
		var args struct {
			Enabled *bool  `json:"enabled"`
			Method  string `json:"method"`
		}
		if err := parseToolArgs(rawArgs, &args); err != nil {
			return toolErrResult(err.Error()), nil
		}
		if args.Enabled == nil {
			return toolErrResult("enabled 参数必填"), nil
		}
		snap, err := s.backend.SetTakeover(ctx, *args.Enabled, args.Method)
		if err != nil {
			return toolErrResult(err.Error()), nil
		}
		// Refresh interactive desktop session HKCU + InternetSetOptionW when !NoSystemProxy.
		if !snap.NoSystemProxy && s.alignUserSysProxy != nil {
			_ = s.alignUserSysProxy(snap)
		}
		return toolOKResult(buildStatusSummary(snap.Redacted()))

	case ToolSetMode:
		var args struct {
			Mode string `json:"mode"`
		}
		if err := parseToolArgs(rawArgs, &args); err != nil {
			return toolErrResult(err.Error()), nil
		}
		snap, err := s.backend.SetMode(ctx, args.Mode)
		if err != nil {
			return toolErrResult(err.Error()), nil
		}
		return toolOKResult(buildStatusSummary(snap.Redacted()))

	case ToolSelectOutbound:
		var args struct {
			Group    string `json:"group"`
			GroupID  string `json:"groupId"`
			Target   string `json:"target"`
			TargetID string `json:"targetId"`
		}
		if err := parseToolArgs(rawArgs, &args); err != nil {
			return toolErrResult(err.Error()), nil
		}
		grp := strings.TrimSpace(args.Group)
		if grp == "" {
			grp = strings.TrimSpace(args.GroupID)
		}
		if grp == "" {
			grp = "proxy"
		}
		target := strings.TrimSpace(args.Target)
		if target == "" {
			target = strings.TrimSpace(args.TargetID)
		}
		if target == "" {
			return toolErrResult("target 参数必填"), nil
		}
		snap, err := s.backend.SelectOutbound(ctx, grp, target)
		if err != nil {
			return toolErrResult(err.Error()), nil
		}
		red := snap.Redacted()
		return toolOKResult(map[string]any{
			"group":        grp,
			"selected":     target,
			"mainOutbound": red.MainOutbound,
			"groups":       red.Groups,
		})

	case ToolSetRoute:
		var args struct {
			Index *int             `json:"index"`
			Match config.MatchList `json:"match"`
			To    string           `json:"to"`
		}
		if err := parseToolArgs(rawArgs, &args); err != nil {
			return toolErrResult(err.Error()), nil
		}
		to := strings.TrimSpace(args.To)
		if to == "" {
			return toolErrResult("to 参数必填"), nil
		}
		var (
			snap app.SnapshotView
			err  error
		)
		switch {
		case len(args.Match) > 0:
			snap, err = s.backend.UpsertRoute(ctx, args.Match, to)
		case args.Index != nil:
			snap, err = s.backend.SetRouteTarget(ctx, *args.Index, to)
		default:
			return toolErrResult("vane_set_route 需要提供 match（新增/覆盖规则）或 index（修改指定索引目标）"), nil
		}
		if err != nil {
			return toolErrResult(err.Error()), nil
		}
		red := snap.Redacted()
		return toolOKResult(map[string]any{
			"routes":   red.Routes,
			"warnings": red.Warnings,
		})

	case ToolRemoveRoute:
		var args struct {
			Index *int `json:"index"`
		}
		if err := parseToolArgs(rawArgs, &args); err != nil {
			return toolErrResult(err.Error()), nil
		}
		if args.Index == nil {
			return toolErrResult("index 参数必填"), nil
		}
		snap, err := s.backend.RemoveRoute(ctx, *args.Index)
		if err != nil {
			return toolErrResult(err.Error()), nil
		}
		red := snap.Redacted()
		return toolOKResult(map[string]any{
			"routes":   red.Routes,
			"warnings": red.Warnings,
		})

	case ToolRefreshProviders:
		var args struct {
			IDs []string `json:"ids"`
		}
		if err := parseToolArgs(rawArgs, &args); err != nil {
			return toolErrResult(err.Error()), nil
		}
		views, err := s.backend.RefreshProviders(ctx, args.IDs)
		scrubbed := scrubProviders(views)
		if err != nil && len(scrubbed) == 0 {
			return toolErrResult(err.Error()), nil
		}
		res := map[string]any{
			"providers": scrubbed,
		}
		if err != nil {
			res["warning"] = SanitizeText(err.Error())
		}
		return toolOKResult(res)

	case ToolToggleProvider:
		var args struct {
			ID      string `json:"id"`
			Enabled *bool  `json:"enabled"`
		}
		if err := parseToolArgs(rawArgs, &args); err != nil {
			return toolErrResult(err.Error()), nil
		}
		if strings.TrimSpace(args.ID) == "" || args.Enabled == nil {
			return toolErrResult("id 与 enabled 参数均必填"), nil
		}
		snap, err := s.backend.SetProviderEnabled(ctx, args.ID, *args.Enabled)
		if err != nil {
			return toolErrResult(err.Error()), nil
		}
		red := snap.Redacted()
		return toolOKResult(map[string]any{
			"providers": scrubProviders(red.Providers),
			"warnings":  red.Warnings,
		})

	case ToolFlushDNSCache:
		snap, err := s.backend.FlushDNSCache(ctx)
		if err != nil {
			return toolErrResult(err.Error()), nil
		}
		return toolOKResult(map[string]any{
			"flushed": true,
			"running": snap.Running,
		})

	case ToolCloseConnections:
		var args struct {
			ID  string `json:"id"`
			All bool   `json:"all"`
		}
		if err := parseToolArgs(rawArgs, &args); err != nil {
			return toolErrResult(err.Error()), nil
		}
		id := strings.TrimSpace(args.ID)
		if args.All {
			n, err := s.backend.CloseAllConnections(ctx)
			if err != nil {
				return toolErrResult(err.Error()), nil
			}
			return toolOKResult(map[string]any{"closedCount": n})
		}
		if id == "" {
			return toolErrResult("请提供连接 id，或设置 all=true 断开全部活动连接"), nil
		}
		closed, err := s.backend.CloseConnection(ctx, id)
		if err != nil {
			return toolErrResult(err.Error()), nil
		}
		return toolOKResult(map[string]any{"id": id, "closed": closed})

	default:
		return ToolCallResult{}, fmt.Errorf("unknown tool %q", toolName)
	}
}

func buildStatusSummary(snap app.SnapshotView) map[string]any {
	selectedMain := snap.Local.MainOutbound
	for _, g := range snap.Groups {
		if g.ID == "proxy" && g.Selected != "" {
			selectedMain = g.Selected
			break
		}
	}
	return map[string]any{
		"version":         snap.Version,
		"platform":        snap.Platform,
		"dev":             snap.Dev,
		"noSystemProxy":   snap.NoSystemProxy,
		"running":         snap.Running,
		"startedAt":       snap.StartedAt,
		"takeoverEnabled": snap.Local.TakeoverEnabled,
		"takeoverMethod":  snap.Local.TakeoverMethod,
		"tunEnabled":      snap.TUNEnabled,
		"fakeIpEnabled":   snap.FakeIPEnabled,
		"mode":            snap.Local.Mode,
		"mainOutbound":    snap.MainOutbound,
		"selectedMain":    selectedMain,
		"mixedPort":       snap.Local.MixedPort,
		"allowLan":        snap.Local.AllowLan,
		"mcpAllowWrite":   snap.Local.MCPAllowWrite,
		"tailscaleMode":   snap.TailscaleMode,
		"sysProxy":        snap.SysProxy,
		"traffic": map[string]any{
			"upBps":       snap.Traffic.UpBps,
			"downBps":     snap.Traffic.DownBps,
			"sessionUp":   snap.Traffic.SessionUp,
			"sessionDown": snap.Traffic.SessionDown,
			"todayDate":   snap.Traffic.TodayDate,
			"todayUp":     snap.Traffic.TodayUp,
			"todayDown":   snap.Traffic.TodayDown,
			"activeConns": snap.Traffic.ActiveConns,
		},
		"providerCount": len(snap.Providers),
		"groupCount":    len(snap.Groups),
		"nodeCount":     len(snap.Nodes),
		"routeCount":    len(snap.Routes),
		"warnings":      snap.Warnings,
	}
}

func scrubProviders(in []app.ProviderView) []app.ProviderView {
	out := make([]app.ProviderView, len(in))
	for i, p := range in {
		p.URL = redact.RedactURL(p.URL)
		p.LastError = SanitizeText(p.LastError)
		out[i] = p
	}
	return out
}

func filterConnections(list []engine.ConnectionRecord, kw string, limit int) []engine.ConnectionRecord {
	out := make([]engine.ConnectionRecord, 0, min(len(list), limit))
	for _, rec := range list {
		if kw != "" {
			match := strings.Contains(strings.ToLower(rec.Domain), kw) ||
				strings.Contains(strings.ToLower(rec.Destination), kw) ||
				strings.Contains(strings.ToLower(rec.IP), kw) ||
				strings.Contains(strings.ToLower(rec.App), kw) ||
				strings.Contains(strings.ToLower(rec.Outbound), kw) ||
				strings.Contains(strings.ToLower(rec.Rule), kw)
			if !match {
				continue
			}
		}
		rec.Rule = SanitizeText(rec.Rule)
		rec.Domain = SanitizeText(rec.Domain)
		rec.Destination = SanitizeText(rec.Destination)
		rec.ProcessPath = SanitizeText(rec.ProcessPath)
		out = append(out, rec)
		if len(out) >= limit {
			break
		}
	}
	return out
}

func parseToolArgs(raw json.RawMessage, dst any) error {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" || trimmed == "{}" {
		return nil
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return fmt.Errorf("参数格式错误: %w", err)
	}
	return nil
}

func objectSchema(props map[string]any, required []string) map[string]any {
	if props == nil {
		props = map[string]any{}
	}
	s := map[string]any{
		"type":                 "object",
		"properties":           props,
		"additionalProperties": false,
	}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func toolOKResult(payload any) (ToolCallResult, error) {
	txt, err := FormatToolJSON(payload)
	if err != nil {
		return toolErrResult(err.Error()), nil
	}
	return ToolCallResult{
		Content: []ToolContentBlock{{
			Type: "text",
			Text: txt,
		}},
	}, nil
}

func toolErrResult(msg string) ToolCallResult {
	return ToolCallResult{
		IsError: true,
		Content: []ToolContentBlock{{
			Type: "text",
			Text: SanitizeText(msg),
		}},
	}
}
