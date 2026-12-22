package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/vane-proxy/vane/core/app"
	"github.com/vane-proxy/vane/core/buildinfo"
	"github.com/vane-proxy/vane/core/compiler"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/ipc"
	"github.com/vane-proxy/vane/core/mcp"
	"github.com/vane-proxy/vane/core/redact"
	"github.com/vane-proxy/vane/core/sysproxy"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cli := &CLI{
		Stdin:  os.Stdin,
		Stdout: os.Stdout,
		Stderr: os.Stderr,
	}
	os.Exit(cli.Run(ctx, os.Args[1:]))
}

// CLI executes `vane` subcommands against a Named Pipe daemon and coordinates
// interactive user-session WinINet system proxy broadcasts.
type CLI struct {
	Stdin           io.Reader
	Stdout          io.Writer
	Stderr          io.Writer
	SysProxyBackend sysproxy.RegistryBackend // optional test override; nil uses live WinINet when !NoSystemProxy
}

type globalOpts struct {
	dev         bool
	pipeName    string
	jsonOut     bool
	showVersion bool
	showHelp    bool
}

func extractGlobalFlags(args []string) (globalOpts, []string, error) {
	var (
		g    globalOpts
		rest = make([]string, 0, len(args))
	)
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			rest = append(rest, args[i+1:]...)
			break
		}
		switch {
		case a == "--dev" || a == "-dev":
			g.dev = true
		case a == "--json" || a == "-json":
			g.jsonOut = true
		case a == "--version" || a == "-version" || a == "-v":
			g.showVersion = true
		case a == "--pipe" || a == "-pipe":
			if i+1 >= len(args) {
				return g, nil, errors.New("--pipe requires a pipe path argument")
			}
			i++
			g.pipeName = strings.TrimSpace(args[i])
		case strings.HasPrefix(a, "--pipe="):
			g.pipeName = strings.TrimSpace(strings.TrimPrefix(a, "--pipe="))
		case strings.HasPrefix(a, "-pipe="):
			g.pipeName = strings.TrimSpace(strings.TrimPrefix(a, "-pipe="))
		case (a == "--help" || a == "-help" || a == "-h") && len(rest) == 0:
			g.showHelp = true
		default:
			rest = append(rest, a)
		}
	}
	return g, rest, nil
}

// Run parses global flags and dispatches the requested `vane` subcommand.
func (c *CLI) Run(ctx context.Context, rawArgs []string) int {
	if ctx == nil {
		ctx = context.Background()
	}
	stdin := c.Stdin
	if stdin == nil {
		stdin = strings.NewReader("")
	}
	stdout := c.Stdout
	if stdout == nil {
		stdout = io.Discard
	}
	stderr := c.Stderr
	if stderr == nil {
		stderr = io.Discard
	}

	g, args, err := extractGlobalFlags(rawArgs)
	if err != nil {
		fmt.Fprintf(stderr, "vane: %v\n", err)
		return 2
	}

	if g.showVersion || (len(args) > 0 && args[0] == "version") {
		if g.jsonOut {
			_ = writeJSON(stdout, map[string]string{"version": buildinfo.Version})
		} else {
			fmt.Fprintf(stdout, "vane %s\n", buildinfo.Version)
		}
		return 0
	}

	if g.showHelp || len(args) == 0 || args[0] == "help" {
		printVaneUsage(stdout)
		return 0
	}

	prof := buildinfo.DefaultProfile(g.dev)
	pipeName := g.pipeName
	if pipeName == "" {
		pipeName = prof.PipeName
	}
	client := ipc.NewClient(pipeName)

	subcmd := strings.ToLower(strings.TrimSpace(args[0]))
	subArgs := args[1:]

	var runErr error
	switch subcmd {
	case "status":
		runErr = c.cmdStatus(ctx, client, g, stdout)
	case "switch":
		runErr = c.cmdSwitch(ctx, client, g, subArgs, stdout)
	case "select":
		runErr = c.cmdSelect(ctx, client, g, subArgs, stdout)
	case "sub":
		runErr = c.cmdSub(ctx, client, g, subArgs, stdout)
	case "route":
		runErr = c.cmdRoute(ctx, client, g, subArgs, stdout)
	case "rule", "rules":
		runErr = c.cmdRule(ctx, client, g, subArgs, stdout)
	case "explain":
		runErr = c.cmdExplain(ctx, client, g, subArgs, stdout)
	case "dns":
		runErr = c.cmdDNS(ctx, client, g, subArgs, stdout)
	case "probe":
		runErr = c.cmdProbe(ctx, client, g, subArgs, stdout)
	case "conn":
		runErr = c.cmdConn(ctx, client, g, subArgs, stdout)
	case "sync":
		runErr = c.cmdSync(ctx, client, g, subArgs, stdout)
	case "migrate-v1":
		runErr = c.cmdMigrateV1(ctx, client, g, subArgs, stdout)
	case "sysproxy":
		runErr = c.cmdSysProxy(ctx, client, g, subArgs, stdout)
	case "mcp":
		mcpSrv := mcp.NewServer(mcp.ServerOptions{
			Backend:           client,
			AlignUserSysProxy: c.alignUserSessionSysProxy,
		})
		runErr = mcpSrv.ServeStdio(ctx, stdin, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "vane: unknown command %q\n\n", subcmd)
		printVaneUsage(stderr)
		return 2
	}

	if runErr != nil {
		fmt.Fprintf(stderr, "vane %s: %v\n", subcmd, runErr)
		return 1
	}
	return 0
}

func (c *CLI) alignUserSessionSysProxy(snap app.SnapshotView) error {
	if snap.NoSystemProxy {
		return nil
	}
	mgr := sysproxy.NewManager(sysproxy.Options{
		NoSystemProxy: snap.NoSystemProxy,
		Backend:       c.SysProxyBackend,
	})
	return mgr.AlignUserSession(
		snap.Local.TakeoverEnabled,
		snap.Local.TakeoverMethod,
		snap.Local.MixedPort,
		snap.HostNet,
	)
}

func (c *CLI) cmdStatus(ctx context.Context, client *ipc.Client, g globalOpts, stdout io.Writer) error {
	snap, err := client.RedactedSnapshot(ctx)
	if err != nil {
		return err
	}
	if g.jsonOut {
		return writeJSON(stdout, snap)
	}
	renderStatusText(stdout, snap)
	return nil
}

func (c *CLI) cmdSwitch(ctx context.Context, client *ipc.Client, g globalOpts, args []string, stdout io.Writer) error {
	if len(args) != 1 {
		return errors.New("usage: vane switch <on|off|sysproxy|tun|rule|global|direct>")
	}
	target := strings.ToLower(strings.TrimSpace(args[0]))

	var (
		snap           app.SnapshotView
		err            error
		sysProxySynced bool
	)
	switch target {
	case "on":
		snap, err = client.SetTakeover(ctx, true, "")
		sysProxySynced = true
	case "off":
		snap, err = client.SetTakeover(ctx, false, "")
		sysProxySynced = true
	case "sysproxy", "system-proxy":
		snap, err = client.SetTakeover(ctx, true, config.TakeoverSystemProxy)
		sysProxySynced = true
	case "tun":
		snap, err = client.SetTakeover(ctx, true, config.TakeoverTUN)
		sysProxySynced = true
	case config.ModeRule, config.ModeGlobal, config.ModeDirect:
		snap, err = client.SetMode(ctx, target)
	default:
		return fmt.Errorf("unsupported switch target %q (expected on, off, sysproxy, tun, rule, global, or direct)", args[0])
	}
	if err != nil {
		return err
	}

	if sysProxySynced && !snap.NoSystemProxy {
		if aerr := c.alignUserSessionSysProxy(snap); aerr != nil {
			return fmt.Errorf("daemon updated, but user-session WinINet refresh failed: %w", aerr)
		}
	}

	red := snap.Redacted()
	if g.jsonOut {
		return writeJSON(stdout, red)
	}
	fmt.Fprintf(stdout, "已切换: 接管=%s  模式=%s  主出口=%s\n",
		formatTakeoverLabel(red), red.Local.Mode, formatMainSelection(red))
	return nil
}

func (c *CLI) cmdSelect(ctx context.Context, client *ipc.Client, g globalOpts, args []string, stdout io.Writer) error {
	groupID := "proxy"
	var targetID string

	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--group" || a == "-group" || a == "-g":
			if i+1 >= len(args) {
				return errors.New("--group requires a group ID")
			}
			i++
			groupID = strings.TrimSpace(args[i])
		case strings.HasPrefix(a, "--group="):
			groupID = strings.TrimSpace(strings.TrimPrefix(a, "--group="))
		case strings.HasPrefix(a, "-group="):
			groupID = strings.TrimSpace(strings.TrimPrefix(a, "-group="))
		case strings.HasPrefix(a, "-"):
			return fmt.Errorf("unknown flag %q", a)
		default:
			if targetID != "" {
				return errors.New("usage: vane select <target> [--group <groupID>]")
			}
			targetID = strings.TrimSpace(a)
		}
	}
	if targetID == "" {
		return errors.New("usage: vane select <target> [--group <groupID>]")
	}

	snap, err := client.SelectOutbound(ctx, groupID, targetID)
	if err != nil {
		return err
	}
	if g.jsonOut {
		return writeJSON(stdout, map[string]any{
			"group":    groupID,
			"selected": targetID,
		})
	}
	_ = snap
	fmt.Fprintf(stdout, "出站组 %s 已切换至 %s\n", groupID, targetID)
	return nil
}

func (c *CLI) cmdSub(ctx context.Context, client *ipc.Client, g globalOpts, args []string, stdout io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: vane sub <list|refresh [id...]|enable <id>|disable <id>|add <id> <url> [--name ...] [--badge ...] [--update 24h]|rm <id>>")
	}
	action := strings.ToLower(strings.TrimSpace(args[0]))
	rest := args[1:]

	switch action {
	case "list", "ls":
		snap, err := client.RedactedSnapshot(ctx)
		if err != nil {
			return err
		}
		if g.jsonOut {
			return writeJSON(stdout, snap.Providers)
		}
		renderProvidersText(stdout, snap.Providers)
		return nil

	case "refresh":
		views, err := client.RefreshProviders(ctx, rest)
		for i := range views {
			views[i].URL = redact.RedactURL(views[i].URL)
			views[i].LastError = redact.RedactText(views[i].LastError)
		}
		if err != nil && len(views) == 0 {
			return err
		}
		if g.jsonOut {
			payload := map[string]any{"providers": views}
			if err != nil {
				payload["warning"] = redact.RedactText(err.Error())
			}
			return writeJSON(stdout, payload)
		}
		renderProvidersText(stdout, views)
		if err != nil {
			fmt.Fprintf(stdout, "告警（已保留上次可用本地缓存）: %s\n", redact.RedactText(err.Error()))
		}
		return nil

	case "enable", "disable":
		if len(rest) != 1 {
			return fmt.Errorf("usage: vane sub %s <id>", action)
		}
		enabled := action == "enable"
		snap, err := client.SetProviderEnabled(ctx, rest[0], enabled)
		if err != nil {
			return err
		}
		if g.jsonOut {
			return writeJSON(stdout, snap.Redacted().Providers)
		}
		fmt.Fprintf(stdout, "订阅源 %s enabled=%v\n", rest[0], enabled)
		return nil

	case "add":
		var (
			pos    []string
			name   string
			badge  string
			update string
		)
		for i := 0; i < len(rest); i++ {
			a := rest[i]
			switch {
			case a == "--name" || a == "-name":
				if i+1 >= len(rest) {
					return errors.New("--name requires a value")
				}
				i++
				name = rest[i]
			case strings.HasPrefix(a, "--name="):
				name = strings.TrimPrefix(a, "--name=")
			case a == "--badge" || a == "-badge":
				if i+1 >= len(rest) {
					return errors.New("--badge requires a value")
				}
				i++
				badge = rest[i]
			case strings.HasPrefix(a, "--badge="):
				badge = strings.TrimPrefix(a, "--badge=")
			case a == "--update" || a == "-update":
				if i+1 >= len(rest) {
					return errors.New("--update requires a duration (e.g. 24h)")
				}
				i++
				update = rest[i]
			case strings.HasPrefix(a, "--update="):
				update = strings.TrimPrefix(a, "--update=")
			case strings.HasPrefix(a, "-"):
				return fmt.Errorf("unknown flag %q", a)
			default:
				pos = append(pos, a)
			}
		}
		if len(pos) != 2 {
			return errors.New("usage: vane sub add <id> <url> [--name ...] [--badge ...] [--update 24h]")
		}
		p := config.ProviderConfig{
			ID:      strings.TrimSpace(pos[0]),
			URL:     strings.TrimSpace(pos[1]),
			Name:    strings.TrimSpace(name),
			Badge:   strings.TrimSpace(badge),
			Update:  strings.TrimSpace(update),
			Enabled: config.BoolPtr(true),
		}
		snap, err := client.UpsertProvider(ctx, p)
		if err != nil {
			return err
		}
		if g.jsonOut {
			return writeJSON(stdout, snap.Redacted().Providers)
		}
		fmt.Fprintf(stdout, "已写入订阅源 %s (%s)\n", p.ID, redact.RedactURL(p.URL))
		return nil

	case "rm", "remove":
		if len(rest) != 1 {
			return errors.New("usage: vane sub rm <id>")
		}
		snap, err := client.RemoveProvider(ctx, rest[0])
		if err != nil {
			return err
		}
		if g.jsonOut {
			return writeJSON(stdout, snap.Redacted().Providers)
		}
		fmt.Fprintf(stdout, "已移除订阅源 %s\n", rest[0])
		return nil

	default:
		return fmt.Errorf("unknown sub action %q", action)
	}
}

func (c *CLI) cmdRule(ctx context.Context, client *ipc.Client, g globalOpts, args []string, stdout io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: vane rule <list|add|remove|set-target|move> ...")
	}
	action := strings.ToLower(strings.TrimSpace(args[0]))
	rest := args[1:]
	printSnapSummary := func(snap app.SnapshotView) error {
		if g.jsonOut {
			return writeJSON(stdout, snap.RuleTable)
		}
		if snap.RuleTable != nil {
			fmt.Fprintf(stdout, "规则表：%d 条（启用 %d）\n", snap.RuleTable.Total, snap.RuleTable.Enabled)
		}
		return nil
	}
	switch action {
	case "list", "ls":
		query, target := "", ""
		offset, limit := 0, 80
		for i := 0; i < len(rest); i++ {
			a := rest[i]
			switch {
			case a == "--target" || a == "-target" || a == "--offset" || a == "-offset" || a == "--limit" || a == "-limit":
				if i+1 >= len(rest) {
					return fmt.Errorf("%s requires a value", a)
				}
				if strings.Contains(a, "target") {
					target = rest[i+1]
				} else {
					n, err := strconv.Atoi(rest[i+1])
					if err != nil || n < 0 {
						return fmt.Errorf("invalid %s value %q", a, rest[i+1])
					}
					if strings.Contains(a, "offset") {
						offset = n
					} else {
						limit = n
					}
				}
				i++
			case strings.HasPrefix(a, "--target=") || strings.HasPrefix(a, "--offset=") || strings.HasPrefix(a, "--limit="):
				key, raw, _ := strings.Cut(strings.TrimPrefix(a, "--"), "=")
				if key == "target" {
					target = raw
					continue
				}
				n, err := strconv.Atoi(raw)
				if err != nil || n < 0 {
					return fmt.Errorf("invalid --%s value %q", key, raw)
				}
				if key == "offset" {
					offset = n
				} else {
					limit = n
				}
			case strings.HasPrefix(a, "-"):
				return fmt.Errorf("unknown flag %q", a)
			default:
				if query != "" {
					return errors.New("usage: vane rule list [query] [--target <target>] [--offset <n>] [--limit <n>]")
				}
				query = a
			}
		}
		page, err := client.RuleTable(ctx, query, target, offset, limit)
		if err != nil {
			return err
		}
		if g.jsonOut {
			return writeJSON(stdout, page)
		}
		fmt.Fprintf(stdout, "有序规则表：共 %d 条", page.Total)
		if page.Query != "" || page.Target != "" {
			fmt.Fprintf(stdout, "，筛选后 %d 条", page.Matched)
		}
		fmt.Fprintf(stdout, "（从 %d 开始显示 %d 条；靠前者优先）\n", page.Offset, len(page.Rules))
		for _, row := range page.Rules {
			state := ""
			if row.Disabled {
				state = " [停用]"
			}
			fmt.Fprintf(stdout, "  [%d] %-60s -> %s%s\n", row.Index, row.Value, row.To, state)
		}
		if page.Truncated {
			fmt.Fprintf(stdout, "  … 使用 --offset %d 继续\n", page.Offset+len(page.Rules))
		}
		return nil
	case "add":
		value, to := "", ""
		for i := 0; i < len(rest); i++ {
			a := rest[i]
			switch {
			case a == "--to" || a == "-to":
				if i+1 >= len(rest) {
					return errors.New("--to requires a target")
				}
				i++
				to = strings.TrimSpace(rest[i])
			case strings.HasPrefix(a, "--to="):
				to = strings.TrimSpace(strings.TrimPrefix(a, "--to="))
			case strings.HasPrefix(a, "-"):
				return fmt.Errorf("unknown flag %q", a)
			default:
				if value != "" {
					return errors.New("usage: vane rule add <value> --to <target>")
				}
				value = strings.TrimSpace(a)
			}
		}
		if value == "" || to == "" {
			return errors.New("usage: vane rule add <value> --to <target>")
		}
		snap, err := client.AddRule(ctx, value, to)
		if err != nil {
			return err
		}
		if !g.jsonOut {
			fmt.Fprintf(stdout, "已追加 %s -> %s；规则集引用只在此刻展开为独立规则\n", value, to)
		}
		return printSnapSummary(snap)
	case "remove", "rm", "delete":
		if len(rest) < 1 || len(rest) > 2 {
			return errors.New("usage: vane rule remove <index> [expected-value]")
		}
		idx, err := strconv.Atoi(rest[0])
		if err != nil {
			return fmt.Errorf("invalid rule index %q", rest[0])
		}
		expected := ""
		if len(rest) == 2 {
			expected = rest[1]
		}
		snap, err := client.RemoveRule(ctx, idx, expected)
		if err != nil {
			return err
		}
		if !g.jsonOut {
			fmt.Fprintf(stdout, "已删除规则行 #%d\n", idx)
		}
		return printSnapSummary(snap)
	case "set-target", "target":
		if len(rest) != 2 {
			return errors.New("usage: vane rule set-target <index> <target>")
		}
		idx, err := strconv.Atoi(rest[0])
		if err != nil {
			return fmt.Errorf("invalid rule index %q", rest[0])
		}
		snap, err := client.SetRuleTarget(ctx, idx, rest[1])
		if err != nil {
			return err
		}
		if !g.jsonOut {
			fmt.Fprintf(stdout, "规则行 #%d 的目标已改为 %s\n", idx, rest[1])
		}
		return printSnapSummary(snap)
	case "move":
		if len(rest) != 2 {
			return errors.New("usage: vane rule move <index> <up|down|earlier|later>")
		}
		idx, err := strconv.Atoi(rest[0])
		if err != nil {
			return fmt.Errorf("invalid rule index %q", rest[0])
		}
		delta := 0
		switch strings.ToLower(rest[1]) {
		case "up", "earlier", "-1":
			delta = -1
		case "down", "later", "+1", "1":
			delta = 1
		default:
			return errors.New("move direction must be up/earlier or down/later")
		}
		snap, err := client.MoveRule(ctx, idx, delta)
		if err != nil {
			return err
		}
		if !g.jsonOut {
			fmt.Fprintf(stdout, "已移动规则行 #%d\n", idx)
		}
		return printSnapSummary(snap)
	default:
		return fmt.Errorf("unknown rule action %q", action)
	}
}

func (c *CLI) cmdRoute(ctx context.Context, client *ipc.Client, g globalOpts, args []string, stdout io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: vane route <list|rules <index> [query] [--offset <n>] [--limit <n>]|rule-add <index> <token>|rule-remove <index> <token>|inspect <index> [query] [--limit <n>]|set <index> <to>|add <match...> --to <target>|rm <index>>")
	}
	action := strings.ToLower(strings.TrimSpace(args[0]))
	rest := args[1:]

	switch action {
	case "list", "ls":
		snap, err := client.RedactedSnapshot(ctx)
		if err != nil {
			return err
		}
		if g.jsonOut {
			return writeJSON(stdout, snap.Routes)
		}
		renderRoutesText(stdout, snap.Routes)
		return nil

	case "rules":
		if len(rest) < 1 {
			return errors.New("usage: vane route rules <index> [query] [--offset <n>] [--limit <n>]")
		}
		idx, err := strconv.Atoi(strings.TrimSpace(rest[0]))
		if err != nil {
			return fmt.Errorf("invalid route index %q: %w", rest[0], err)
		}
		query := ""
		offset, limit := 0, 80
		for i := 1; i < len(rest); i++ {
			a := rest[i]
			switch {
			case a == "--offset" || a == "-offset" || a == "--limit" || a == "-limit":
				if i+1 >= len(rest) {
					return fmt.Errorf("%s requires an integer", a)
				}
				n, perr := strconv.Atoi(rest[i+1])
				if perr != nil || n < 0 {
					return fmt.Errorf("invalid %s value %q", a, rest[i+1])
				}
				if strings.Contains(a, "offset") {
					offset = n
				} else {
					limit = n
				}
				i++
			case strings.HasPrefix(a, "--offset=") || strings.HasPrefix(a, "--limit="):
				key, raw, _ := strings.Cut(strings.TrimPrefix(a, "--"), "=")
				n, perr := strconv.Atoi(raw)
				if perr != nil || n < 0 {
					return fmt.Errorf("invalid --%s value %q", key, raw)
				}
				if key == "offset" {
					offset = n
				} else {
					limit = n
				}
			default:
				if strings.HasPrefix(a, "-") {
					return fmt.Errorf("unknown flag %q", a)
				}
				if query != "" {
					return errors.New("usage: vane route rules <index> [query] [--offset <n>] [--limit <n>]")
				}
				query = a
			}
		}
		page, err := client.RouteRules(ctx, idx, query, offset, limit)
		if err != nil {
			return err
		}
		if g.jsonOut {
			return writeJSON(stdout, page)
		}
		fmt.Fprintf(stdout, "规则 #%d → %s：共 %d 条独立规则", page.Index, page.Target, page.Total)
		if page.Query != "" {
			fmt.Fprintf(stdout, "，匹配 %q 的 %d 条", page.Query, page.Matched)
		}
		fmt.Fprintf(stdout, "（从 %d 开始显示 %d 条）\n", page.Offset, len(page.Rules))
		for i, tok := range page.Rules {
			fmt.Fprintf(stdout, "  [%d] %s\n", page.Offset+i, tok)
		}
		if page.Truncated {
			fmt.Fprintf(stdout, "  … 使用 --offset %d 继续\n", page.Offset+len(page.Rules))
		}
		return nil

	case "rule-add", "add-rule":
		if len(rest) != 2 {
			return errors.New("usage: vane route rule-add <index> <token>")
		}
		idx, err := strconv.Atoi(strings.TrimSpace(rest[0]))
		if err != nil {
			return fmt.Errorf("invalid route index %q: %w", rest[0], err)
		}
		snap, err := client.AddRouteRule(ctx, idx, strings.TrimSpace(rest[1]))
		if err != nil {
			return err
		}
		if g.jsonOut {
			return writeJSON(stdout, snap.Redacted().Routes)
		}
		fmt.Fprintf(stdout, "已向规则 #%d 添加 %s（规则集引用会立即展开为用户规则快照）\n", idx, rest[1])
		return nil

	case "rule-remove", "remove-rule", "rule-rm":
		if len(rest) != 2 {
			return errors.New("usage: vane route rule-remove <index> <token>")
		}
		idx, err := strconv.Atoi(strings.TrimSpace(rest[0]))
		if err != nil {
			return fmt.Errorf("invalid route index %q: %w", rest[0], err)
		}
		snap, err := client.RemoveRouteRule(ctx, idx, strings.TrimSpace(rest[1]))
		if err != nil {
			return err
		}
		if g.jsonOut {
			return writeJSON(stdout, snap.Redacted().Routes)
		}
		fmt.Fprintf(stdout, "已从规则 #%d 删除 %s\n", idx, rest[1])
		return nil

	case "inspect":
		var (
			pos   []string
			limit int
		)
		for i := 0; i < len(rest); i++ {
			a := rest[i]
			switch {
			case a == "--limit" || a == "-limit":
				if i+1 >= len(rest) {
					return errors.New("--limit requires an integer")
				}
				i++
				n, err := strconv.Atoi(strings.TrimSpace(rest[i]))
				if err != nil || n < 0 {
					return fmt.Errorf("invalid --limit %q", rest[i])
				}
				limit = n
			case strings.HasPrefix(a, "--limit="):
				rawLim := strings.TrimSpace(strings.TrimPrefix(a, "--limit="))
				n, err := strconv.Atoi(rawLim)
				if err != nil || n < 0 {
					return fmt.Errorf("invalid --limit %q", rawLim)
				}
				limit = n
			case strings.HasPrefix(a, "-limit="):
				rawLim := strings.TrimSpace(strings.TrimPrefix(a, "-limit="))
				n, err := strconv.Atoi(rawLim)
				if err != nil || n < 0 {
					return fmt.Errorf("invalid --limit %q", rawLim)
				}
				limit = n
			case strings.HasPrefix(a, "-"):
				return fmt.Errorf("unknown flag %q", a)
			default:
				pos = append(pos, strings.TrimSpace(a))
			}
		}
		if len(pos) < 1 || len(pos) > 2 {
			return errors.New("usage: vane route inspect <index> [query] [--limit <n>]")
		}
		idx, err := strconv.Atoi(pos[0])
		if err != nil {
			return fmt.Errorf("invalid route index %q: %w", pos[0], err)
		}
		var query string
		if len(pos) == 2 {
			query = pos[1]
		}
		view, err := client.InspectRoute(ctx, idx, query, limit)
		if err != nil {
			return err
		}
		if g.jsonOut {
			return writeJSON(stdout, view)
		}
		renderRouteInspectText(stdout, view)
		return nil

	case "set":
		if len(rest) != 2 {
			return errors.New("usage: vane route set <index> <to>")
		}
		idx, err := strconv.Atoi(strings.TrimSpace(rest[0]))
		if err != nil {
			return fmt.Errorf("invalid route index %q: %w", rest[0], err)
		}
		snap, err := client.SetRouteTarget(ctx, idx, strings.TrimSpace(rest[1]))
		if err != nil {
			return err
		}
		if g.jsonOut {
			return writeJSON(stdout, snap.Redacted().Routes)
		}
		fmt.Fprintf(stdout, "分流规则 #%d 目标已更新为 %s\n", idx, rest[1])
		return nil

	case "add":
		var (
			matches config.MatchList
			to      string
		)
		for i := 0; i < len(rest); i++ {
			a := rest[i]
			switch {
			case a == "--to" || a == "-to":
				if i+1 >= len(rest) {
					return errors.New("--to requires a target outbound")
				}
				i++
				to = strings.TrimSpace(rest[i])
			case strings.HasPrefix(a, "--to="):
				to = strings.TrimSpace(strings.TrimPrefix(a, "--to="))
			case strings.HasPrefix(a, "-to="):
				to = strings.TrimSpace(strings.TrimPrefix(a, "-to="))
			case strings.HasPrefix(a, "-"):
				return fmt.Errorf("unknown flag %q", a)
			default:
				matches = append(matches, strings.TrimSpace(a))
			}
		}
		if len(matches) == 0 || to == "" {
			return errors.New("usage: vane route add <match...> --to <target>")
		}
		snap, err := client.UpsertRoute(ctx, matches, to)
		if err != nil {
			return err
		}
		if g.jsonOut {
			return writeJSON(stdout, snap.Redacted().Routes)
		}
		fmt.Fprintf(stdout, "已写入分流规则 %v -> %s\n", []string(matches), to)
		return nil

	case "rm", "remove":
		if len(rest) != 1 {
			return errors.New("usage: vane route rm <index>")
		}
		idx, err := strconv.Atoi(strings.TrimSpace(rest[0]))
		if err != nil {
			return fmt.Errorf("invalid route index %q: %w", rest[0], err)
		}
		snap, err := client.RemoveRoute(ctx, idx)
		if err != nil {
			return err
		}
		if g.jsonOut {
			return writeJSON(stdout, snap.Redacted().Routes)
		}
		fmt.Fprintf(stdout, "已删除分流规则 #%d\n", idx)
		return nil

	default:
		return fmt.Errorf("unknown route action %q", action)
	}
}

func (c *CLI) cmdExplain(ctx context.Context, client *ipc.Client, g globalOpts, args []string, stdout io.Writer) error {
	var (
		hostOrIP string
		appName  string
	)
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--app" || a == "-app":
			if i+1 >= len(args) {
				return errors.New("--app requires a process or package name")
			}
			i++
			appName = strings.TrimSpace(args[i])
		case strings.HasPrefix(a, "--app="):
			appName = strings.TrimSpace(strings.TrimPrefix(a, "--app="))
		case strings.HasPrefix(a, "-app="):
			appName = strings.TrimSpace(strings.TrimPrefix(a, "-app="))
		case strings.HasPrefix(a, "-"):
			return fmt.Errorf("unknown flag %q", a)
		default:
			if hostOrIP != "" {
				return errors.New("usage: vane explain <host_or_ip> [--app <proc_or_pkg>]")
			}
			hostOrIP = strings.TrimSpace(a)
		}
	}
	if hostOrIP == "" && appName == "" {
		return errors.New("usage: vane explain <host_or_ip> [--app <proc_or_pkg>]")
	}

	res, err := client.Explain(ctx, compiler.ExplainQuery{
		Domain: hostOrIP,
		App:    appName,
	})
	if err != nil {
		return err
	}
	if g.jsonOut {
		return writeJSON(stdout, res)
	}
	chainStr := strings.Join(res.Chain, " -> ")
	degradedTag := ""
	if res.Degraded {
		degradedTag = fmt.Sprintf(" (由 %s 自动降级)", res.ConfiguredTarget)
	}
	fmt.Fprintf(stdout, "模式:     %s\n命中来源: %s (%s)\n动作:     %s\n生效出口: %s%s\n解析链路: %s\n",
		res.Mode, res.Source, res.MatchedRule, res.Action, res.EffectiveTarget, degradedTag, chainStr)
	return nil
}

func (c *CLI) cmdDNS(ctx context.Context, client *ipc.Client, g globalOpts, args []string, stdout io.Writer) error {
	if len(args) != 1 {
		return errors.New("usage: vane dns <domain|flush>")
	}
	arg := strings.TrimSpace(args[0])
	if strings.EqualFold(arg, "flush") {
		snap, err := client.FlushDNSCache(ctx)
		if err != nil {
			return err
		}
		if g.jsonOut {
			return writeJSON(stdout, map[string]any{
				"flushed": true,
				"running": snap.Running,
			})
		}
		fmt.Fprintln(stdout, "已清理 cache.db (DNS / Fake-IP) 并串行重建实例恢复选点")
		return nil
	}

	res, err := client.QueryDNS(ctx, arg)
	if err != nil {
		return err
	}
	if g.jsonOut {
		return writeJSON(stdout, res)
	}
	fmt.Fprintf(stdout, "域名:    %s\n结果:    %s\nFake-IP: %v\n",
		res.Domain, strings.Join(res.Addresses, ", "), res.IsFakeIP)
	return nil
}

func (c *CLI) cmdProbe(ctx context.Context, client *ipc.Client, g globalOpts, args []string, stdout io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: vane probe <latency [target]|exit <nodeTag>>")
	}
	kind := strings.ToLower(strings.TrimSpace(args[0]))
	rest := args[1:]

	switch kind {
	case "latency":
		var target string
		if len(rest) > 1 {
			return errors.New("usage: vane probe latency [target]")
		}
		if len(rest) == 1 {
			target = strings.TrimSpace(rest[0])
		}
		lats, err := client.ProbeLatency(ctx, target)
		if err != nil {
			return err
		}
		if g.jsonOut {
			return writeJSON(stdout, lats)
		}
		if len(lats) == 0 {
			fmt.Fprintln(stdout, "无可用节点或全部探测超时")
			return nil
		}
		tags := make([]string, 0, len(lats))
		for k := range lats {
			tags = append(tags, k)
		}
		sort.Slice(tags, func(i, j int) bool {
			if lats[tags[i]] == lats[tags[j]] {
				return tags[i] < tags[j]
			}
			return lats[tags[i]] < lats[tags[j]]
		})
		for _, tag := range tags {
			fmt.Fprintf(stdout, "%-28s %4d ms\n", tag, lats[tag])
		}
		return nil

	case "exit":
		if len(rest) != 1 {
			return errors.New("usage: vane probe exit <nodeTag>")
		}
		info, err := client.ProbeExit(ctx, strings.TrimSpace(rest[0]))
		if err != nil {
			return err
		}
		if g.jsonOut {
			return writeJSON(stdout, info)
		}
		fmt.Fprintf(stdout, "节点: %s\nIP:   %s\n地区: %s  机房: %s  WARP: %s\n",
			info.NodeTag, info.IP, info.Country, info.Colo, info.Warp)
		return nil

	default:
		return fmt.Errorf("unknown probe kind %q (expected latency or exit)", kind)
	}
}

func (c *CLI) cmdConn(ctx context.Context, client *ipc.Client, g globalOpts, args []string, stdout io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: vane conn <list|close <id>|close-all>")
	}
	action := strings.ToLower(strings.TrimSpace(args[0]))
	rest := args[1:]

	switch action {
	case "list", "ls":
		view, err := client.Connections(ctx)
		if err != nil {
			return err
		}
		if g.jsonOut {
			return writeJSON(stdout, view)
		}
		renderConnectionsText(stdout, view)
		return nil

	case "close":
		if len(rest) != 1 {
			return errors.New("usage: vane conn close <id>")
		}
		closed, err := client.CloseConnection(ctx, rest[0])
		if err != nil {
			return err
		}
		if g.jsonOut {
			return writeJSON(stdout, map[string]any{"id": rest[0], "closed": closed})
		}
		if closed {
			fmt.Fprintf(stdout, "已断开连接 %s\n", rest[0])
		} else {
			fmt.Fprintf(stdout, "连接 %s 不存在或已关闭\n", rest[0])
		}
		return nil

	case "close-all":
		n, err := client.CloseAllConnections(ctx)
		if err != nil {
			return err
		}
		if g.jsonOut {
			return writeJSON(stdout, map[string]any{"closedCount": n})
		}
		fmt.Fprintf(stdout, "已断开 %d 条活动连接\n", n)
		return nil

	default:
		return fmt.Errorf("unknown conn action %q", action)
	}
}

func (c *CLI) cmdSync(ctx context.Context, client *ipc.Client, g globalOpts, args []string, stdout io.Writer) error {
	var (
		action string
		force  bool
	)
	for _, a := range args {
		if a == "--force" || a == "-force" || a == "-f" {
			force = true
			continue
		}
		if strings.HasPrefix(a, "-") {
			return fmt.Errorf("unknown flag %q", a)
		}
		if action != "" {
			return errors.New("usage: vane sync <status|push|pull|sync> [--force]")
		}
		action = strings.ToLower(strings.TrimSpace(a))
	}
	if action == "" {
		action = "status"
	}

	switch action {
	case "status":
		snap, err := client.RedactedSnapshot(ctx)
		if err != nil {
			return err
		}
		if g.jsonOut {
			return writeJSON(stdout, snap.Sync)
		}
		st := snap.Sync
		if !st.Configured {
			fmt.Fprintln(stdout, "WebDAV 同步: 未配置")
			return nil
		}
		lastSync := "从未"
		if st.LastSyncAt > 0 {
			lastSync = time.Unix(st.LastSyncAt, 0).Format(time.RFC3339)
		}
		fmt.Fprintf(stdout, "WebDAV 同步: 已配置 (%s)\n设备名:      %s\n上次同步:    %s (来源: %s)\n本地 SHA256: %s\n基线 SHA256: %s\n",
			redact.RedactURL(st.BaseURL), st.DeviceName, lastSync, st.LastRemoteDevice, st.LocalSHA256, st.LastBaseSHA256)
		return nil

	case "push", "pull", "sync":
		res, err := client.RunSync(ctx, action, force)
		if err != nil {
			return err
		}
		if g.jsonOut {
			return writeJSON(stdout, res)
		}
		fmt.Fprintf(stdout, "同步完成: action=%s local=%s remote=%s",
			res.Action, res.LocalSHA256, res.RemoteSHA256)
		if res.BackupWritten {
			fmt.Fprintf(stdout, " (已自动备份旧配置至 %s)", res.BackupPath)
		}
		fmt.Fprintln(stdout)
		return nil

	default:
		return fmt.Errorf("unknown sync action %q (expected status, push, pull, or sync)", action)
	}
}

func (c *CLI) cmdMigrateV1(ctx context.Context, client *ipc.Client, g globalOpts, args []string, stdout io.Writer) error {
	var (
		fromDir string
		outPath string
		apply   bool
	)
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--from" || a == "-from":
			if i+1 >= len(args) {
				return errors.New("--from requires a path")
			}
			i++
			fromDir = strings.TrimSpace(args[i])
		case strings.HasPrefix(a, "--from="):
			fromDir = strings.TrimSpace(strings.TrimPrefix(a, "--from="))
		case a == "--out" || a == "-out":
			if i+1 >= len(args) {
				return errors.New("--out requires an output yaml path")
			}
			i++
			outPath = strings.TrimSpace(args[i])
		case strings.HasPrefix(a, "--out="):
			outPath = strings.TrimSpace(strings.TrimPrefix(a, "--out="))
		case a == "--apply" || a == "-apply":
			apply = true
		default:
			return fmt.Errorf("unknown argument %q (usage: vane migrate-v1 [--from <v1DataDir>] [--out <yamlPath> | --apply])", a)
		}
	}
	if outPath != "" && apply {
		return errors.New("--out and --apply are mutually exclusive")
	}
	if fromDir == "" {
		localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
		if localAppData == "" {
			return errors.New("--from is required when %LOCALAPPDATA% is not set")
		}
		fromDir = filepath.Join(localAppData, "Vane")
	}
	absFrom, err := filepath.Abs(fromDir)
	if err != nil {
		return err
	}

	if apply {
		report, _, merr := client.MigrateV1(ctx, absFrom, true)
		if merr != nil {
			return merr
		}
		if g.jsonOut {
			return writeJSON(stdout, map[string]any{
				"applied": true,
				"report":  report,
			})
		}
		fmt.Fprintf(stdout, "已迁移并应用至守护进程 vane.yaml: 订阅源=%d 自建节点=%d 分流规则=%d 跳过项=%d\n",
			report.ProvidersMigrated, report.InlineNodesAdded, report.RoutesMigrated, len(report.SkippedItems))
		for _, sk := range report.SkippedItems {
			fmt.Fprintf(stdout, "  跳过: %s\n", redact.RedactText(sk))
		}
		return nil
	}

	// Read-only preview (or --out file export) directly from <absFrom>/shared.json.
	sharedPath := absFrom
	if info, statErr := os.Stat(sharedPath); statErr == nil && info.IsDir() {
		sharedPath = filepath.Join(sharedPath, "shared.json")
	}
	migratedYAML, report, err := config.MigrateV1File(sharedPath)
	if err != nil {
		return err
	}

	if outPath != "" {
		if err := os.MkdirAll(filepath.Dir(outPath), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(outPath, migratedYAML, 0o600); err != nil {
			return err
		}
		if g.jsonOut {
			return writeJSON(stdout, map[string]any{
				"out":    outPath,
				"report": report,
			})
		}
		fmt.Fprintf(stdout, "已导出迁移配置至 %s (订阅源=%d 自建节点=%d 分流规则=%d 跳过项=%d)\n",
			outPath, report.ProvidersMigrated, report.InlineNodesAdded, report.RoutesMigrated, len(report.SkippedItems))
		return nil
	}

	previewRedacted := redact.RedactText(string(migratedYAML))
	if g.jsonOut {
		return writeJSON(stdout, map[string]any{
			"report":  report,
			"preview": previewRedacted,
		})
	}
	fmt.Fprintf(stdout, "迁移预览 (%s): 订阅源=%d 自建节点=%d 分流规则=%d 跳过项=%d\n",
		sharedPath, report.ProvidersMigrated, report.InlineNodesAdded, report.RoutesMigrated, len(report.SkippedItems))
	for _, sk := range report.SkippedItems {
		fmt.Fprintf(stdout, "  跳过: %s\n", redact.RedactText(sk))
	}
	fmt.Fprintln(stdout, "--- 脱敏预览 (加 --apply 应用至守护进程，或 --out 导出完整文件) ---")
	fmt.Fprint(stdout, previewRedacted)
	return nil
}

func (c *CLI) cmdSysProxy(ctx context.Context, client *ipc.Client, g globalOpts, args []string, stdout io.Writer) error {
	if len(args) != 1 || !strings.EqualFold(strings.TrimSpace(args[0]), "align") {
		return errors.New("usage: vane sysproxy align")
	}
	snap, err := client.AlignSystemProxy(ctx)
	if err != nil {
		return err
	}
	if !snap.NoSystemProxy {
		if aerr := c.alignUserSessionSysProxy(snap); aerr != nil {
			return aerr
		}
	}
	red := snap.Redacted()
	if g.jsonOut {
		return writeJSON(stdout, map[string]any{
			"aligned":       true,
			"noSystemProxy": red.NoSystemProxy,
			"takeover":      red.Local.TakeoverEnabled,
			"method":        red.Local.TakeoverMethod,
			"mixedPort":     red.Local.MixedPort,
		})
	}
	fmt.Fprintf(stdout, "系统代理已对齐 (noSystemProxy=%v takeover=%v method=%s port=%d)\n",
		red.NoSystemProxy, red.Local.TakeoverEnabled, red.Local.TakeoverMethod, red.Local.MixedPort)
	return nil
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func printVaneUsage(w io.Writer) {
	fmt.Fprintf(w, `vane %s — Vane 2.0 command-line controller & redacted MCP server

Global flags:
  --dev           connect to isolated --dev pipe (%s)
  --pipe <path>   connect to explicit Named Pipe path
  --json          emit machine-readable JSON output
  --version       print version and exit

Commands:
  vane status
  vane switch <on|off|sysproxy|tun|rule|global|direct>
  vane select <target> [--group <groupID>]
  vane sub <list|refresh [id...]|enable <id>|disable <id>|add <id> <url> [--name ...] [--badge ...] [--update 24h]|rm <id>>
  vane route <list|inspect <index> [query] [--limit <n>]|set <index> <to>|add <match...> --to <target>|rm <index>>
  vane explain <host_or_ip> [--app <proc_or_pkg>]
  vane dns <domain|flush>
  vane probe <latency [target]|exit <nodeTag>>
  vane conn <list|close <id>|close-all>
  vane sync <status|push|pull|sync> [--force]
  vane migrate-v1 [--from <v1DataDir>] [--out <yamlPath> | --apply]
  vane sysproxy align
  vane mcp
`, buildinfo.Version, buildinfo.DevPipeName)
}
