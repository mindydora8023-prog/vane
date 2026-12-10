package mcp

// The tool catalogue and the policy that decides which of them may run.
//
// The split is the whole safety model:
//
//	read   changes nothing, so it is allowed.
//	write  changes the proxy a user is relying on, so it asks.
//	deny   is never run, and the policy list is how a user says so.
//
// A tool's default is part of its definition rather than a table somewhere else, because
// the two would drift: a tool added without a default would silently be allowed.

// Policy is how a tool call is treated.
type Policy string

const (
	// PolicyAllow runs the tool without asking.
	PolicyAllow Policy = "allow"
	// PolicyAsk asks the user to approve the call.
	PolicyAsk Policy = "ask"
	// PolicyDeny refuses the tool.
	PolicyDeny Policy = "deny"
)

// ValidPolicy reports whether p is one of the three.
func ValidPolicy(p Policy) bool {
	return p == PolicyAllow || p == PolicyAsk || p == PolicyDeny
}

// Tool is one callable tool.
type Tool struct {
	Name string `json:"name"`
	// Description is what a model reads to decide whether to call it.
	Description string `json:"description"`
	// InputSchema is JSON Schema, as MCP requires.
	InputSchema map[string]any `json:"inputSchema"`
	// Default is the policy when the user has not overridden it.
	Default Policy `json:"-"`
	// Summary is one line for the approval dialog: it names the effect, not the call.
	Summary string `json:"-"`
}

// objectSchema is the shape every tool's input shares: a JSON object, with properties.
func objectSchema(properties map[string]any, required ...string) map[string]any {
	schema := map[string]any{
		"type":       "object",
		"properties": properties,
	}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

// stringProp is a string property, with an optional description.
func stringProp(description string) map[string]any {
	return map[string]any{"type": "string", "description": description}
}

// boolProp is a boolean property.
func boolProp(description string) map[string]any {
	return map[string]any{"type": "boolean", "description": description}
}

// tools is the catalogue, in the order the list is returned.
//
// The order is by what a user reads first: state, then the things they change, then the
// diagnostics. It is not alphabetical, because an agent reads the list top to bottom and
// the state is what it needs before it decides anything.
var tools = []Tool{
	{
		Name:        "vane_status",
		Description: "Current health, takeover state, engine and mixed port. Read-only.",
		InputSchema: objectSchema(map[string]any{}),
		Default:     PolicyAllow,
		Summary:     "查看核心健康状态、接管方式与监听端口",
	},
	{
		Name:        "vane_list_routes",
		Description: "Route groups, their nodes and the node each is using. Read-only.",
		InputSchema: objectSchema(map[string]any{}),
		Default:     PolicyAllow,
		Summary:     "查看所有策略组、节点列表与当前选中节点",
	},
	{
		Name:        "vane_list_providers",
		Description: "Node providers and how many nodes each holds. Subscription URLs are redacted. Read-only.",
		InputSchema: objectSchema(map[string]any{}),
		Default:     PolicyAllow,
		Summary:     "查看订阅源与节点数量（订阅地址已脱敏）",
	},
	{
		Name:        "vane_test_rule",
		Description: "Show which route group a host would be sent to. Read-only.",
		InputSchema: objectSchema(map[string]any{
			"host": stringProp("The host to test, e.g. api.openai.com"),
		}, "host"),
		Default: PolicyAllow,
		Summary: "测试指定域名或 IP 命中的路由组与规则",
	},
	{
		Name:        "vane_list_connections",
		Description: "Live connections, with their process and outbound chain. Read-only.",
		InputSchema: objectSchema(map[string]any{}),
		Default:     PolicyAllow,
		Summary:     "查看当前活动连接、所属进程与出站链路",
	},
	{
		Name:        "vane_conn_history",
		Description: "Recent connection history ledger (up to 100 entries, including short-lived connections). Read-only.",
		InputSchema: objectSchema(map[string]any{}),
		Default:     PolicyAllow,
		Summary:     "查看近期连接历史记录（含短连接与失败）",
	},
	{
		Name:        "vane_query_dns",
		Description: "Resolve a domain through the running engine's DNS resolver and report whether Fake-IP answered. Read-only.",
		InputSchema: objectSchema(map[string]any{
			"host": stringProp("Domain name to resolve, e.g. api.openai.com"),
			"type": stringProp("DNS record type: A, AAAA, CNAME, TXT, HTTPS. Defaults to A."),
		}, "host"),
		Default: PolicyAllow,
		Summary: "通过内核 DNS 解析域名并检查 Fake-IP 命中",
	},
	{
		Name:        "vane_get_logs",
		Description: "The engine's recent log lines. Read-only.",
		InputSchema: objectSchema(map[string]any{
			"level": stringProp("Minimum level: debug, info, warn or error. Empty for all."),
		}),
		Default: PolicyAllow,
		Summary: "获取内核最近的运行日志",
	},
	{
		Name:        "vane_set_mode",
		Description: "Switch the engine between rule, global and direct. Changes where traffic goes.",
		InputSchema: objectSchema(map[string]any{
			"mode": map[string]any{
				"type":        "string",
				"enum":        []string{"rule", "global", "direct"},
				"description": "The engine mode.",
			},
		}, "mode"),
		Default: PolicyAsk,
		Summary: "切换引擎模式，这会改变所有流量走向",
	},
	{
		Name:        "vane_set_takeover",
		Description: "Turn takeover on or off, optionally choosing the method. Changes whether the machine's traffic is proxied.",
		InputSchema: objectSchema(map[string]any{
			"enabled": boolProp("Whether traffic should be taken over."),
			"method": map[string]any{
				"type":        "string",
				"enum":        []string{"system-proxy", "tun"},
				"description": "How to take traffic over. Empty keeps the current method.",
			},
		}, "enabled"),
		Default: PolicyAsk,
		Summary: "接管开关，这会改变本机所有程序的流量",
	},
	{
		Name:        "vane_select_node",
		Description: "Point a route group at one node, or at its automatic group. Changes where that route's traffic goes.",
		InputSchema: objectSchema(map[string]any{
			"groupId": stringProp("The route group id, e.g. ai or streaming."),
			"node":    stringProp("A node name, or auto or fallback."),
		}, "groupId", "node"),
		Default: PolicyAsk,
		Summary: "切换某条路由使用的节点",
	},
	{
		Name:        "vane_set_route_lock",
		Description: "Turn a route group's exit lock on or off. Under a system proxy the lock cannot be fully enforced.",
		InputSchema: objectSchema(map[string]any{
			"groupId": stringProp("The route group id."),
			"locked":  boolProp("Whether the route must never fall back to a direct connection."),
		}, "groupId", "locked"),
		Default: PolicyAsk,
		Summary: "出口锁定开关，可能影响该路由能否直连",
	},
	{
		Name:        "vane_add_rule",
		Description: "Add a rule to a route group, such as DOMAIN-SUFFIX,openai.com. Changes routing.",
		InputSchema: objectSchema(map[string]any{
			"groupId": stringProp("The route group id."),
			"text":    stringProp("The rule as written, e.g. DOMAIN-SUFFIX,openai.com or openai.com."),
			"drop":    boolProp("Reject groups only: discard silently (REJECT-DROP) instead of refusing (REJECT)."),
		}, "groupId", "text"),
		Default: PolicyAsk,
		Summary: "添加一条路由规则",
	},
	{
		Name:        "vane_flush_cache",
		Description: "Clear the engine's DNS and fake-IP caches. Open connections are kept; new lookups resolve afresh.",
		InputSchema: objectSchema(map[string]any{}),
		Default:     PolicyAsk,
		Summary:     "清理 DNS 与 FakeIP 缓存",
	},
	{
		Name:        "vane_probe_speed",
		Description: "Measure the nodes of a route group. Sends traffic through every node in it.",
		InputSchema: objectSchema(map[string]any{
			"groupId": stringProp("The route group id. Empty tests every proxy group."),
		}),
		Default: PolicyAsk,
		Summary: "对一组节点发起测速，会占用带宽",
	},
	{
		Name:        "vane_sync_now",
		Description: "Exchange the encrypted settings snapshot with the configured WebDAV server.",
		InputSchema: objectSchema(map[string]any{}),
		Default:     PolicyAsk,
		Summary:     "与 WebDAV 交换设置快照，可能覆盖本机设置",
	},
}

// Tools returns the catalogue. The slice is copied so a caller cannot reorder the
// server's own list.
func Tools() []Tool {
	return append([]Tool(nil), tools...)
}

// ToolByName finds a tool, reporting whether it exists.
func ToolByName(name string) (Tool, bool) {
	for _, tool := range tools {
		if tool.Name == name {
			return tool, true
		}
	}
	return Tool{}, false
}

// EffectivePolicy is the policy for a tool, after the user's overrides.
//
// An override that names a policy the server does not understand is ignored rather than
// treated as allow: a corrupted local.json must not become a permission grant.
func EffectivePolicy(tool string, overrides map[string]string) Policy {
	def, ok := ToolByName(tool)
	if !ok {
		// An unknown tool is never run, whatever the policy list says.
		return PolicyDeny
	}
	if raw, found := overrides[tool]; found {
		if candidate := Policy(raw); ValidPolicy(candidate) {
			return candidate
		}
	}
	return def.Default
}

// PolicyView is one tool and the policy in force, for the settings card.
type PolicyView struct {
	Name        string `json:"name"`
	Default     Policy `json:"default"`
	Effective   Policy `json:"effective"`
	Summary     string `json:"summary,omitempty"`
	Description string `json:"description"`
}

// PolicyList is every tool with its policy in force.
func PolicyList(overrides map[string]string) []PolicyView {
	out := make([]PolicyView, 0, len(tools))
	for _, tool := range tools {
		out = append(out, PolicyView{
			Name:        tool.Name,
			Default:     tool.Default,
			Effective:   EffectivePolicy(tool.Name, overrides),
			Summary:     tool.Summary,
			Description: tool.Description,
		})
	}
	return out
}
