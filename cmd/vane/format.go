package main

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/vane-proxy/vane/core/app"
	"github.com/vane-proxy/vane/core/compiler"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/engine"
	"github.com/vane-proxy/vane/core/redact"
)

func formatTakeoverLabel(snap app.SnapshotView) string {
	if !snap.Local.TakeoverEnabled {
		return "未开启"
	}
	if snap.Local.TakeoverMethod == config.TakeoverTUN {
		return "已开启 (TUN)"
	}
	if snap.NoSystemProxy {
		return fmt.Sprintf("已开启 (系统代理 127.0.0.1:%d [NoSystemProxy隔离])", snap.Local.MixedPort)
	}
	return fmt.Sprintf("已开启 (系统代理 127.0.0.1:%d)", snap.Local.MixedPort)
}

func formatMainSelection(snap app.SnapshotView) string {
	selected := snap.MainOutbound
	if strings.EqualFold(strings.TrimSpace(selected), "block") {
		return "拦截（代理不可用）"
	}
	for _, g := range snap.Groups {
		if g.ID == "proxy" && g.Selected != "" {
			selected = g.Selected
			break
		}
	}
	// Resolve second-hop group selection (e.g. proxy -> auto -> HK-01) and latency if available.
	leaf := selected
	for _, g := range snap.Groups {
		if g.ID == selected && g.Selected != "" {
			leaf = g.Selected
			break
		}
	}
	var lat uint16
	for _, n := range snap.Nodes {
		if n.Tag == leaf {
			lat = n.LatencyMs
			break
		}
	}
	if leaf != "" && leaf != selected {
		if lat > 0 {
			return fmt.Sprintf("%s -> %s (%d ms)", selected, leaf, lat)
		}
		return fmt.Sprintf("%s -> %s", selected, leaf)
	}
	if lat > 0 {
		return fmt.Sprintf("%s (%d ms)", selected, lat)
	}
	return selected
}

func formatBytes(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit && exp < 3; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(b)/float64(div), "KMGT"[exp])
}

func renderStatusText(w io.Writer, snap app.SnapshotView) {
	runLabel := "已停止"
	if snap.Running {
		runLabel = "运行中"
	}
	devTag := ""
	if snap.Dev {
		devTag = " [dev]"
	}
	fmt.Fprintf(w, "Vane %s%s — %s (端口 127.0.0.1:%d)\n",
		snap.Version, devTag, runLabel, snap.Local.MixedPort)
	fmt.Fprintf(w, "接入方式: %s\n", formatTakeoverLabel(snap))
	fmt.Fprintf(w, "路由模式: %s\n", snap.Local.Mode)
	fmt.Fprintf(w, "主出口:   %s (节点池 %d 个)\n", formatMainSelection(snap), len(snap.Nodes))
	fmt.Fprintf(w, "实时速率: ↑ %s/s  ↓ %s/s  (活动连接 %d)\n",
		formatBytes(snap.Traffic.UpBps), formatBytes(snap.Traffic.DownBps), snap.Traffic.ActiveConns)
	fmt.Fprintf(w, "流量累计: 本次 ↑ %s / ↓ %s  |  今日 ↑ %s / ↓ %s\n",
		formatBytes(snap.Traffic.SessionUp), formatBytes(snap.Traffic.SessionDown),
		formatBytes(snap.Traffic.TodayUp), formatBytes(snap.Traffic.TodayDown))

	if len(snap.Providers) > 0 {
		fmt.Fprintln(w, "订阅节点源:")
		for _, p := range snap.Providers {
			state := "启用"
			if !p.Enabled {
				state = "停用"
			}
			quota := ""
			if p.Usage.Total > 0 {
				used := p.Usage.Upload + p.Usage.Download
				rem := max(p.Usage.Total-used, 0)
				quota = fmt.Sprintf(" 余量 %s/%s", formatBytes(rem), formatBytes(p.Usage.Total))
			}
			if p.Usage.Expire > 0 {
				quota += fmt.Sprintf(" 到期 %s", time.Unix(p.Usage.Expire, 0).Format("2006-01-02"))
			}
			fmt.Fprintf(w, "  - [%s] %s (%s): %s, %d 节点%s\n",
				p.Badge, p.Name, p.ID, state, p.NodeCount, quota)
			if p.LastError != "" {
				fmt.Fprintf(w, "    上次错误: %s\n", redact.RedactText(p.LastError))
			}
		}
	}

	if len(snap.Warnings) > 0 {
		fmt.Fprintln(w, "编译告警:")
		for _, warn := range snap.Warnings {
			fmt.Fprintf(w, "  ! %s\n", redact.RedactText(warn))
		}
	}
}

func renderProvidersText(w io.Writer, providers []app.ProviderView) {
	if len(providers) == 0 {
		fmt.Fprintln(w, "暂无订阅节点源")
		return
	}
	for _, p := range providers {
		state := "enabled"
		if !p.Enabled {
			state = "disabled"
		}
		quota := ""
		if p.Usage.Total > 0 {
			used := p.Usage.Upload + p.Usage.Download
			rem := max(p.Usage.Total-used, 0)
			quota = fmt.Sprintf("  quota=%s/%s", formatBytes(rem), formatBytes(p.Usage.Total))
		}
		fmt.Fprintf(w, "[%s] %-12s %-10s nodes=%-3d url=%s%s\n",
			p.Badge, p.ID, state, p.NodeCount, redact.RedactURL(p.URL), quota)
		if p.LastError != "" {
			fmt.Fprintf(w, "     error: %s\n", redact.RedactText(p.LastError))
		}
	}
}

func renderRoutesText(w io.Writer, routes []compiler.RouteView) {
	if len(routes) == 0 {
		fmt.Fprintln(w, "暂无例外分流规则")
		return
	}
	for _, r := range routes {
		notes := []string{}
		if r.Disabled {
			notes = append(notes, "已停用")
		}
		if r.Skipped {
			notes = append(notes, "跳过:"+r.SkipReason)
		}
		if r.Degraded {
			notes = append(notes, fmt.Sprintf("降级自 %s", r.ConfiguredTarget))
		}
		suffix := ""
		if len(notes) > 0 {
			suffix = " (" + strings.Join(notes, ", ") + ")"
		}
		matchLabel := strings.Join(r.Match, ", ")
		if len(r.Match) > 6 {
			matchLabel = fmt.Sprintf("%s …（共 %d 条独立规则）", strings.Join(r.Match[:3], ", "), r.RuleCount)
		} else if len(r.Match) == 0 && r.RuleCount > 0 {
			matchLabel = fmt.Sprintf("%d 条独立规则", r.RuleCount)
		}
		if len(r.Exclude) > 0 {
			matchLabel += fmt.Sprintf(" [豁免: %s]", strings.Join(r.Exclude, ", "))
		}
		fmt.Fprintf(w, "[%d] %-36s -> %s%s\n",
			r.Index, matchLabel, r.EffectiveTarget, suffix)
	}
}

func renderRouteInspectText(w io.Writer, view compiler.RouteInspectView) {
	fmt.Fprintf(w, "规则 #%d: %s\n", view.Index, strings.Join(view.Match, ", "))
	if len(view.BaseRulesets) > 0 {
		var srcParts []string
		for _, s := range view.Sources {
			srcParts = append(srcParts, fmt.Sprintf("%s (%d)", s.Name, s.Count))
		}
		srcDetail := ""
		if len(srcParts) > 0 {
			srcDetail = " — " + strings.Join(srcParts, ", ")
		}
		fmt.Fprintf(w, "基础规则集: %s (内置条目 %d)%s\n",
			strings.Join(view.BaseRulesets, ", "), view.BuiltinTotal, srcDetail)
	}
	if len(view.AddedRules) > 0 {
		fmt.Fprintf(w, "手动补充 (%d): %s\n", len(view.AddedRules), strings.Join(view.AddedRules, ", "))
	}
	if len(view.ExcludedRules) > 0 {
		fmt.Fprintf(w, "豁免条目 (%d): %s\n", len(view.ExcludedRules), strings.Join(view.ExcludedRules, ", "))
	}
	if view.Probe != nil {
		line := fmt.Sprintf("探测判定: %s -> %s", view.Query, view.Probe.Status)
		if view.Probe.MatchedToken != "" {
			line += fmt.Sprintf(" (命中 %s)", view.Probe.MatchedToken)
		}
		if view.Probe.SuggestedToken != "" {
			line += fmt.Sprintf(" [建议令牌: %s]", view.Probe.SuggestedToken)
		}
		fmt.Fprintln(w, line)
	}
	if len(view.BuiltinItems) > 0 {
		fmt.Fprintf(w, "内置条目预览 (%d/%d):\n", len(view.BuiltinItems), view.FilteredTotal)
		for _, item := range view.BuiltinItems {
			exTag := ""
			if item.Excluded {
				exTag = " [已豁免]"
			}
			fmt.Fprintf(w, "  - %-34s (%s)%s\n", item.Token, item.Source, exTag)
		}
	}
}

func renderConnectionsText(w io.Writer, view engine.ConnectionsView) {
	fmt.Fprintf(w, "活动连接 (%d):\n", len(view.Active))
	for _, c := range view.Active {
		appTag := c.App
		if appTag == "" {
			appTag = "-"
		}
		fmt.Fprintf(w, "  %-6s %-4s %-28s %-16s -> %-16s ↑%s ↓%s\n",
			c.ID, c.Network, c.Destination, appTag, c.Outbound,
			formatBytes(c.Upload), formatBytes(c.Download))
	}
}
