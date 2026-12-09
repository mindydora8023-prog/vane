// Command vane is the command line: it talks to a running vane-core over the local
// API so a script, a test or an agent can read state and make one change at a time.
//
// It holds no product logic. Every command is one HTTP call, and its output is either
// a short table for a person or the API's own JSON with --json. That is deliberate: a
// CLI that reimplemented routing would be a third copy of the rules the core and the
// UI already share.
//
// It never starts a core. Two reasons, and both matter: a script that ran `vane status`
// would leave a proxy running, and `vane mcp` would start a proxy as a side effect of an
// agent asking a question. So a missing core is exit code 3 and a sentence, not a spawn.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/vane-proxy/vane/core/api"
	"github.com/vane-proxy/vane/core/mcp"
	"github.com/vane-proxy/vane/core/runtimeinfo"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "0.0.0-dev"

func main() {
	if err := run(); err != nil {
		// stderr, always: stdout is a machine's channel (a table, or the JSON of --json),
		// and a failure is a thing to read.
		fmt.Fprintln(os.Stderr, "vane:", err)
		os.Exit(codeOf(err))
	}
}

// client calls a running core.
type client struct {
	endpoint string
	token    string
	http     *http.Client
}

// discover finds the running core through runtime.json.
//
// A missing file, a stale file and a refused connection are all the same answer to the
// user - there is no core - so all three become ExitCoreNotRunning. Distinguishing them
// would be a distinction without a difference: the fix is the same.
func discover(dataDir string) (*client, error) {
	info, err := runtimeinfo.Read(dataDir)
	if err != nil {
		if errors.Is(err, runtimeinfo.ErrNotFound) {
			return nil, coreNotRunning("no running core in %s (start vane-core first)", dataDir)
		}
		return nil, err
	}
	if strings.TrimSpace(info.APIEndpoint) == "" {
		return nil, coreNotRunning("%s names no API endpoint (the core is still starting, or it exited)", dataDir)
	}
	return &client{
		endpoint: info.APIEndpoint,
		token:    info.APIToken,
		http:     &http.Client{Timeout: 15 * time.Second},
	}, nil
}

// errNoCore marks a transport failure that means the core is not there.
var errNoCore = errors.New("vane: the core is not accepting connections")

// do performs one request and returns the body.
func (c *client) do(method, path string, body any) ([]byte, error) {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(encoded)
	}
	req, err := http.NewRequest(method, "http://"+c.endpoint+path, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		// A refused connection is the core having exited after writing runtime.json. It
		// is reported as "no core" rather than as a transport error, because that is what
		// it is, and the exit code is what a script branches on.
		return nil, coreNotRunning("the core is not accepting connections at %s (it may have exited): %v",
			c.endpoint, err)
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(payload, &e) == nil && e.Error != "" {
			return nil, apiError(errors.New(e.Error))
		}
		return nil, apiError(fmt.Errorf("HTTP %d", resp.StatusCode))
	}
	return payload, nil
}

// get decodes a GET into out.
func (c *client) get(path string, out any) error {
	body, err := c.do("GET", path, nil)
	if err != nil {
		return err
	}
	return json.Unmarshal(body, out)
}

// post sends a body and returns the reply's bytes.
func (c *client) post(path string, body any) ([]byte, error) {
	return c.do("POST", path, body)
}

func run() error {
	// Global flags come before the command, so `vane --json status` reads the way it is
	// typed.
	var (
		dataDir = flag.String("data-dir", "", "data directory of the running core")
		asJSON  = flag.Bool("json", false, "print the API's JSON instead of a table")
		showVer = flag.Bool("version", false, "print the version and exit")
	)
	flag.Usage = usage
	flag.Parse()

	// help and version come before discovery: neither needs a core, and `vane --help` in a
	// terminal with no proxy running must print the help rather than an error.
	if *showVer {
		fmt.Println("vane", version)
		return nil
	}
	args := flag.Args()
	if len(args) == 0 {
		usage()
		return usagef("no command given")
	}

	command := args[0]
	rest := args[1:]
	switch command {
	case "help", "-h", "--help":
		usage()
		return nil
	case "version":
		fmt.Println("vane", version)
		return nil
	}

	dir := *dataDir
	if dir == "" {
		dir = defaultDataDir()
	}

	// The command is checked before the core is looked for, so a typo is reported as a
	// typo. Discovering first would answer "no running core" to `vane teleport`, which
	// sends a user to fix something that is not wrong.
	if !knownCommand(command) {
		return usagef("unknown command %q", command)
	}

	c, err := discover(dir)
	if err != nil {
		return err
	}

	switch command {
	case "status":
		return cmdStatus(c, *asJSON)
	case "on", "off":
		return cmdTakeover(c, command == "on", *asJSON)
	case "mode":
		return cmdMode(c, rest, *asJSON)
	case "routes":
		return cmdRoutes(c, *asJSON)
	case "route":
		return cmdRoute(c, rest, *asJSON)
	case "providers":
		return cmdProviders(c, rest, *asJSON)
	case "rules":
		return cmdRules(c, rest, *asJSON)
	case "conns":
		return cmdConns(c, *asJSON)
	case "logs":
		level := ""
		if len(rest) > 0 {
			level = rest[0]
		}
		return cmdLogs(c, level, *asJSON)
	case "probe":
		return cmdProbe(c, rest, *asJSON)
	case "flush-cache":
		return cmdFlushCache(c, *asJSON)
	case "dns":
		return cmdDNS(c, rest, *asJSON)
	case "assets":
		return cmdAssets(c, rest, *asJSON)
	case "devnet":
		return cmdDevNet(c, rest, *asJSON)
	case "sync":
		return cmdSync(c, rest, *asJSON)
	case "mcp":
		return cmdMCP(c)
	case "stop":
		return cmdStop(c, *asJSON)
	}

	return usagef("unknown command %q", command)
}

// knownCommand reports whether the CLI has a handler for a command name.
//
// The list exists so a typo is reported before the core is looked for: `vane teleport`
// should say the command is unknown, not that no core is running.
func knownCommand(command string) bool {
	switch command {
	case "status", "on", "off", "mode", "routes", "route", "providers", "rules",
		"conns", "logs", "probe", "flush-cache", "dns", "assets", "devnet", "sync", "mcp", "stop",
		"help", "-h", "--help", "version":
		return true
	}
	return false
}

func usage() {
	fmt.Fprint(os.Stderr, `vane — operate a running Vane core

usage: vane [--data-dir DIR] [--json] <command> [args]

commands:
  status                      the status light, takeover and routes at a glance
  on | off                    turn takeover on or off
  mode <rule|global|direct>   switch the engine's mode
  routes                      list route groups and their exits
  route use <group> <node>    point a group at a node, or at "auto"/"fallback"
  route lock <group> <on|off> turn a group's exit lock on or off
  providers list              list providers
  providers add <name> <url>  add a subscription
  providers refresh <id>      re-download one provider
  providers remove <id>       forget one provider
  rules add <group> <rule>    add a rule to a group
  rules test <host>           show where a host would go
  dns <host> [A|AAAA|...]     resolve a host through the engine's DNS resolver
  conns                       list live connections
  logs [level]                show the engine's log
  probe speed [group]         measure the nodes of one group, or all of them
  probe bandwidth [node | --group <id>]
                              measure download throughput (10 MiB / 5 s cap)
  probe exit <node>           ask where a node appears from
  flush-cache                 clear the DNS and fake-IP caches
  assets update               refresh .mrs rule sets and geoip.metadb
  devnet [refresh]            show the machine's own network, or re-read it
  sync [status|now|resolve <local|remote>|undo]
                              the encrypted settings snapshot on WebDAV
  mcp                         speak MCP on stdin/stdout, bridged to this core
  stop                        shut the core down
  version                     print the version

flags:
  --json                      print the API's JSON instead of a table
  --data-dir DIR              where the core keeps runtime.json

exit codes:
  0 ok   1 failed   2 usage   3 no running core (this CLI never starts one)   4 the core refused
`)
}

// --- commands ---------------------------------------------------------------

func cmdStatus(c *client, asJSON bool) error {
	var snap struct {
		Version       string `json:"version"`
		Health        string `json:"health"`
		Mode          string `json:"mode"`
		LockEffective bool   `json:"lockEffective"`
		Takeover      struct {
			Enabled       bool   `json:"enabled"`
			Method        string `json:"method"`
			EngineRunning bool   `json:"engineRunning"`
			EngineError   string `json:"engineError"`
			MixedPort     int    `json:"mixedPort"`
			NoSystemProxy bool   `json:"noSystemProxy"`
		} `json:"takeover"`
		Alerts []struct {
			Severity string `json:"severity"`
			Message  string `json:"message"`
		} `json:"alerts"`
		Routes []routeRow `json:"routes"`
	}
	if err := c.get("/v1/snapshot", &snap); err != nil {
		return err
	}
	if asJSON {
		return printJSON(snap)
	}

	fmt.Printf("vane %s  健康: %s  模式: %s\n", snap.Version, snap.Health, snap.Mode)
	engine := "运行中"
	if !snap.Takeover.EngineRunning {
		engine = "未运行"
		if snap.Takeover.EngineError != "" {
			engine += "（" + snap.Takeover.EngineError + "）"
		}
	}
	taken := "未接管"
	if snap.Takeover.Enabled {
		taken = "已接管（" + snap.Takeover.Method + "）"
	}
	fmt.Printf("接管: %s  内核: %s  端口: %d", taken, engine, snap.Takeover.MixedPort)
	if snap.Takeover.NoSystemProxy {
		fmt.Print("  [--no-system-proxy]")
	}
	fmt.Println()
	if snap.Takeover.NoSystemProxy {
		// The one line a developer needs and a user must not be surprised by: this run
		// cannot change the machine's proxy, so a lock here is not enforcement.
		fmt.Println("  ! 安全调试模式：本次运行不会改写本机系统代理")
	}
	for _, alert := range snap.Alerts {
		fmt.Printf("  ! [%s] %s\n", alert.Severity, alert.Message)
	}
	return nil
}

func cmdTakeover(c *client, enabled, asJSON bool) error {
	body, err := c.post("/v1/takeover", map[string]any{"enabled": enabled})
	if err != nil {
		return err
	}
	if asJSON {
		return printRawJSON(body)
	}
	state := "off"
	if enabled {
		state = "on"
	}
	fmt.Println("takeover", state)
	return nil
}

func cmdMode(c *client, rest []string, asJSON bool) error {
	if len(rest) != 1 {
		return usagef("usage: vane mode <rule|global|direct>")
	}
	body, err := c.post("/v1/mode", map[string]string{"mode": rest[0]})
	if err != nil {
		return err
	}
	if asJSON {
		return printRawJSON(body)
	}
	fmt.Println("mode", rest[0])
	return nil
}

type routeRow struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Action        string `json:"action"`
	Policy        string `json:"policy"`
	CurrentNode   string `json:"currentNode"`
	CurrentDelay  int    `json:"currentDelay"`
	Locked        bool   `json:"locked"`
	LockEffective bool   `json:"lockEffective"`
	LockWarning   string `json:"lockWarning"`
}

func cmdRoutes(c *client, asJSON bool) error {
	var routes []routeRow
	if err := c.get("/v1/routes", &routes); err != nil {
		return err
	}
	if asJSON {
		return printJSON(routes)
	}
	fmt.Printf("%-10s %-12s %-8s %-22s %6s\n", "ID", "名称", "动作", "当前节点", "延迟")
	for _, r := range routes {
		node := r.CurrentNode
		if node == "" {
			node = "-"
		}
		delay := "-"
		if r.CurrentDelay > 0 {
			delay = fmt.Sprintf("%dms", r.CurrentDelay)
		}
		lock := ""
		if r.Locked {
			if r.LockEffective {
				lock = " [已锁定]"
			} else {
				// The lock is written but cannot be kept, which is the boundary the CLI
				// must show too.
				lock = " [锁定未生效]"
			}
		}
		fmt.Printf("%-10s %-12s %-8s %-22s %6s%s\n", r.ID, r.Name, r.Action, node, delay, lock)
	}
	return nil
}

func cmdRoute(c *client, args []string, asJSON bool) error {
	if len(args) < 1 {
		return usagef("usage: vane route <use|lock> ...")
	}
	switch args[0] {
	case "use":
		if len(args) != 3 {
			return usagef("usage: vane route use <group> <node|auto|fallback>")
		}
		body, err := c.post("/v1/routes/"+url.PathEscape(args[1])+"/select", map[string]string{"node": args[2]})
		if err != nil {
			return err
		}
		if asJSON {
			return printRawJSON(body)
		}
		fmt.Printf("%s -> %s\n", args[1], args[2])
		return nil

	case "lock":
		if len(args) != 3 {
			return usagef("usage: vane route lock <group> <on|off>")
		}
		var locked bool
		switch args[2] {
		case "on":
			locked = true
		case "off":
			locked = false
		default:
			return usagef("usage: vane route lock <group> <on|off>")
		}
		body, err := c.post("/v1/routes/"+url.PathEscape(args[1])+"/lock", map[string]bool{"locked": locked})
		if err != nil {
			return err
		}
		if asJSON {
			return printRawJSON(body)
		}
		var reply struct {
			Warning string `json:"warning"`
		}
		if json.Unmarshal(body, &reply) == nil && reply.Warning != "" {
			// The lock was accepted and cannot be kept. Saying so is the point.
			fmt.Fprintln(os.Stderr, "注意:", reply.Warning)
		}
		state := "off"
		if locked {
			state = "on"
		}
		fmt.Printf("%s lock %s\n", args[1], state)
		return nil
	}
	return usagef("unknown route command %q", args[0])
}

func cmdProviders(c *client, args []string, asJSON bool) error {
	if len(args) == 0 || args[0] == "list" {
		body, err := c.do("GET", "/v1/providers", nil)
		if err != nil {
			return err
		}
		if asJSON {
			return printRawJSON(body)
		}
		var providers []struct {
			ID        string `json:"id"`
			Name      string `json:"name"`
			Enabled   bool   `json:"enabled"`
			NodeCount int    `json:"nodeCount"`
			LastError string `json:"lastError"`
		}
		if err := json.Unmarshal(body, &providers); err != nil {
			return err
		}
		if len(providers) == 0 {
			fmt.Println("(没有 Provider)")
			return nil
		}
		fmt.Printf("%-14s %-20s %-6s %-6s\n", "ID", "名称", "节点", "启用")
		for _, p := range providers {
			enabled := "否"
			if p.Enabled {
				enabled = "是"
			}
			fmt.Printf("%-14s %-20s %-6d %-6s", p.ID, p.Name, p.NodeCount, enabled)
			if p.LastError != "" {
				fmt.Printf("  ! %s", p.LastError)
			}
			fmt.Println()
		}
		return nil
	}

	switch args[0] {
	case "add":
		if len(args) != 3 {
			return usagef("usage: vane providers add <name> <url>")
		}
		body, err := c.post("/v1/providers", map[string]any{
			"name": args[1], "kind": "subscription", "url": args[2], "enabled": true,
		})
		if err != nil {
			return err
		}
		if asJSON {
			return printRawJSON(body)
		}
		var view struct {
			ID        string `json:"id"`
			NodeCount int    `json:"nodeCount"`
		}
		json.Unmarshal(body, &view)
		fmt.Printf("added %s (%d nodes)\n", view.ID, view.NodeCount)
		return nil

	case "refresh":
		if len(args) != 2 {
			return usagef("usage: vane providers refresh <id>")
		}
		body, err := c.post("/v1/providers/"+url.PathEscape(args[1])+"/refresh", map[string]any{})
		if err != nil {
			return err
		}
		if asJSON {
			return printRawJSON(body)
		}
		var view struct {
			NodeCount int    `json:"nodeCount"`
			LastError string `json:"lastError"`
		}
		json.Unmarshal(body, &view)
		if view.LastError != "" {
			fmt.Fprintln(os.Stderr, "refresh failed:", view.LastError)
			return nil
		}
		fmt.Printf("%s refreshed (%d nodes)\n", args[1], view.NodeCount)
		return nil

	case "remove":
		if len(args) != 2 {
			return usagef("usage: vane providers remove <id>")
		}
		body, err := c.do("DELETE", "/v1/providers/"+url.PathEscape(args[1]), nil)
		if err != nil {
			return err
		}
		if asJSON {
			return printRawJSON(body)
		}
		fmt.Println("removed", args[1])
		return nil
	}
	return usagef("unknown providers command %q", args[0])
}

func cmdRules(c *client, args []string, asJSON bool) error {
	if len(args) < 1 {
		return usagef("usage: vane rules <add|test> ...")
	}
	switch args[0] {
	case "add":
		if len(args) != 3 {
			return usagef("usage: vane rules add <group> <rule>")
		}
		body, err := c.post("/v1/rules", map[string]string{"groupId": args[1], "text": args[2]})
		if err != nil {
			return err
		}
		if asJSON {
			return printRawJSON(body)
		}
		var view struct {
			ID    string `json:"id"`
			Type  string `json:"type"`
			Value string `json:"value"`
		}
		json.Unmarshal(body, &view)
		fmt.Printf("added %s: %s,%s\n", view.ID, view.Type, view.Value)
		return nil

	case "test":
		if len(args) != 2 {
			return usagef("usage: vane rules test <host>")
		}
		body, err := c.post("/v1/rules/test", map[string]string{"host": args[1]})
		if err != nil {
			return err
		}
		if asJSON {
			return printRawJSON(body)
		}
		var result struct {
			Host      string `json:"host"`
			GroupID   string `json:"groupId"`
			GroupName string `json:"groupName"`
			Action    string `json:"action"`
			Outbound  string `json:"outbound"`
			Matched   *struct {
				Rule   string `json:"rule"`
				Source string `json:"source"`
			} `json:"matched"`
			Note string `json:"note"`
		}
		if err := json.Unmarshal(body, &result); err != nil {
			return err
		}
		if result.Matched == nil {
			fmt.Printf("%s -> 没有规则匹配，走「其他流量」\n", result.Host)
			return nil
		}
		fmt.Printf("%s -> %s（%s）\n", result.Host, result.GroupName, result.GroupID)
		fmt.Printf("  规则: %s（来自 %s）\n", result.Matched.Rule, result.Matched.Source)
		if result.Note != "" {
			fmt.Println("  注意:", result.Note)
		}
		return nil
	}
	return usagef("unknown rules command %q", args[0])
}

func cmdConns(c *client, asJSON bool) error {
	body, err := c.do("GET", "/v1/connections", nil)
	if err != nil {
		return err
	}
	if asJSON {
		return printRawJSON(body)
	}
	var conns struct {
		UpTotal   int64 `json:"upTotal"`
		DownTotal int64 `json:"downTotal"`
		Items     []struct {
			Host     string   `json:"host"`
			Network  string   `json:"network"`
			Process  string   `json:"process"`
			Chains   []string `json:"chains"`
			Upload   int64    `json:"upload"`
			Download int64    `json:"download"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &conns); err != nil {
		return err
	}
	fmt.Printf("↑ %s  ↓ %s  （%d 条）\n", bytesHuman(conns.UpTotal), bytesHuman(conns.DownTotal), len(conns.Items))
	for _, item := range conns.Items {
		chain := "-"
		if len(item.Chains) > 0 {
			chain = item.Chains[0]
		}
		host := item.Host
		if host == "" {
			host = "(无主机名)"
		}
		fmt.Printf("%-9s %-32s -> %-18s  ↑%s ↓%s\n",
			item.Network, host, chain, bytesHuman(item.Upload), bytesHuman(item.Download))
	}
	return nil
}

func cmdLogs(c *client, level string, asJSON bool) error {
	path := "/v1/logs"
	if level != "" {
		path += "?level=" + url.QueryEscape(level)
	}
	body, err := c.do("GET", path, nil)
	if err != nil {
		return err
	}
	if asJSON {
		return printRawJSON(body)
	}
	var view struct {
		Items []struct {
			Level   string `json:"level"`
			Payload string `json:"payload"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &view); err != nil {
		return err
	}
	if len(view.Items) == 0 {
		fmt.Println("(没有日志)")
		return nil
	}
	for _, item := range view.Items {
		fmt.Printf("[%s] %s\n", item.Level, strings.TrimSpace(item.Payload))
	}
	return nil
}

func cmdProbe(c *client, args []string, asJSON bool) error {
	if len(args) < 1 {
		return usagef("usage: vane probe <speed [group]|bandwidth <node|--group id>|exit <node>>")
	}
	switch args[0] {
	case "speed":
		group := ""
		if len(args) > 1 {
			group = args[1]
		}
		// A speed test over a subscription takes seconds, and the core's own ceiling for
		// a probe request is longer than this client's default. So the client waits.
		c.http.Timeout = 180 * time.Second
		body, err := c.post("/v1/probe/speed", map[string]any{"groupId": group})
		if err != nil {
			return err
		}
		if asJSON {
			return printRawJSON(body)
		}
		if group == "" {
			fmt.Println("测速完成（全部代理组）")
		} else {
			fmt.Println("测速完成:", group)
		}
		return nil

	case "exit":
		if len(args) != 2 {
			return usagef("usage: vane probe exit <node>")
		}
		c.http.Timeout = 60 * time.Second
		body, err := c.post("/v1/probe/exit", map[string]string{"node": args[1]})
		if err != nil {
			return err
		}
		if asJSON {
			return printRawJSON(body)
		}
		var result struct {
			Node    string `json:"node"`
			Country string `json:"country"`
			Colo    string `json:"colo"`
			IP      string `json:"ip"`
			Source  string `json:"source"`
		}
		if err := json.Unmarshal(body, &result); err != nil {
			return err
		}
		kind := "实测"
		if result.Source == "name" {
			kind = "按名称推测"
		}
		fmt.Printf("%s: %s %s %s（%s）\n", result.Node, result.Country, result.Colo, result.IP, kind)
		return nil

	case "bandwidth":
		var req map[string]string
		switch {
		case len(args) == 3 && args[1] == "--group" && strings.TrimSpace(args[2]) != "":
			req = map[string]string{"groupId": strings.TrimSpace(args[2])}
		case len(args) == 2 && !strings.HasPrefix(args[1], "--") && strings.TrimSpace(args[1]) != "":
			req = map[string]string{"node": strings.TrimSpace(args[1])}
		default:
			return usagef("usage: vane probe bandwidth <node | --group <id>>")
		}
		c.http.Timeout = 15 * time.Minute
		body, err := c.post("/v1/probe/bandwidth", req)
		if err != nil {
			return err
		}
		if asJSON {
			return printRawJSON(body)
		}
		var result struct {
			Results []struct {
				Node        string `json:"node"`
				BytesPerSec int64  `json:"bytesPerSec"`
				Error       string `json:"error"`
			} `json:"results"`
			Cancelled bool `json:"cancelled"`
			Failed    int  `json:"failed"`
		}
		if err := json.Unmarshal(body, &result); err != nil {
			return err
		}
		for _, item := range result.Results {
			if item.Error != "" {
				fmt.Printf("%s: 失败 (%s)\n", item.Node, item.Error)
			} else {
				fmt.Printf("%s: %.2f MB/s\n", item.Node, float64(item.BytesPerSec)/(1024*1024))
			}
		}
		if result.Cancelled {
			fmt.Println("(已取消)")
		}
		return nil
	}
	return usagef("unknown probe command %q", args[0])
}

func cmdFlushCache(c *client, asJSON bool) error {
	body, err := c.post("/v1/cache/flush", map[string]any{})
	if err != nil {
		return err
	}
	if asJSON {
		return printRawJSON(body)
	}
	fmt.Println("已清理 DNS 与 FakeIP 缓存")
	return nil
}

func cmdAssets(c *client, args []string, asJSON bool) error {
	if len(args) != 1 || args[0] != "update" {
		return usagef("usage: vane assets update")
	}
	c.http.Timeout = 5 * time.Minute
	body, err := c.post("/v1/assets/update", map[string]any{})
	if err != nil {
		return err
	}
	if asJSON {
		return printRawJSON(body)
	}
	var res struct {
		Checked   int    `json:"checked"`
		Updated   int    `json:"updated"`
		Unchanged int    `json:"unchanged"`
		Failed    int    `json:"failed"`
		Error     string `json:"error"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		return err
	}
	fmt.Printf("规则库检查完成：更新 %d，未变 %d，失败 %d（共 %d）\n", res.Updated, res.Unchanged, res.Failed, res.Checked)
	if res.Error != "" {
		fmt.Println("错误:", res.Error)
	}
	return nil
}

func cmdDevNet(c *client, args []string, asJSON bool) error {
	refresh := len(args) > 0 && args[0] == "refresh"
	var (
		body []byte
		err  error
	)
	if refresh {
		body, err = c.post("/v1/devnet/refresh", map[string]any{})
	} else {
		body, err = c.do("GET", "/v1/devnet", nil)
	}
	if err != nil {
		return err
	}
	if asJSON {
		return printRawJSON(body)
	}
	var view struct {
		Enabled          bool   `json:"enabled"`
		TailscaleRunning bool   `json:"tailscaleRunning"`
		TailscaleSuffix  string `json:"tailscaleSuffix"`
		PeerCount        int    `json:"peerCount"`
		LanBypassCount   int    `json:"lanBypassCount"`
		RuleCount        int    `json:"ruleCount"`
	}
	if err := json.Unmarshal(body, &view); err != nil {
		return err
	}
	state := "关闭"
	if view.Enabled {
		state = "启用"
	}
	fmt.Printf("本机网络直连: %s  局域网条目 %d  规则 %d\n", state, view.LanBypassCount, view.RuleCount)
	if view.TailscaleRunning {
		suffix := view.TailscaleSuffix
		if suffix == "" {
			suffix = "(无 MagicDNS)"
		}
		fmt.Printf("Tailscale: 运行中  后缀 %s  对端 %d\n", suffix, view.PeerCount)
	} else {
		fmt.Println("Tailscale: 未运行")
	}
	if refresh {
		fmt.Println("已重新读取本机网络；若规则有变化，引擎已重载。")
	}
	return nil
}

func cmdSync(c *client, args []string, asJSON bool) error {
	action := "status"
	if len(args) > 0 {
		action = args[0]
	}
	switch action {
	case "status":
		body, err := c.do("GET", "/v1/snapshot", nil)
		if err != nil {
			return err
		}
		var snap struct {
			Sync struct {
				Configured  bool   `json:"configured"`
				Status      string `json:"status"`
				LastSyncAt  int64  `json:"lastSyncAt"`
				BaseHash    string `json:"baseHash"`
				RemoteHash  string `json:"remoteHash"`
				CanUndo     bool   `json:"canUndo"`
				LastMessage string `json:"lastMessage"`
				Conflict    *struct {
					RemoteDevice string `json:"remoteDevice"`
					RemoteTime   int64  `json:"remoteTime"`
				} `json:"conflict"`
			} `json:"sync"`
		}
		if err := json.Unmarshal(body, &snap); err != nil {
			return err
		}
		if asJSON {
			return printJSON(snap.Sync)
		}
		state := snap.Sync.Status
		if !snap.Sync.Configured {
			state = "未配置"
		}
		fmt.Printf("同步: %s", state)
		if snap.Sync.LastSyncAt > 0 {
			at := time.UnixMilli(snap.Sync.LastSyncAt).Format("2006-01-02 15:04:05")
			fmt.Printf("  上次 %s", at)
		}
		if snap.Sync.CanUndo {
			fmt.Print("  [可撤销]")
		}
		fmt.Println()
		if snap.Sync.LastMessage != "" {
			fmt.Println(" ", snap.Sync.LastMessage)
		}
		if snap.Sync.Conflict != nil {
			fmt.Printf("  冲突: %s · %s\n", snap.Sync.Conflict.RemoteDevice,
				time.UnixMilli(snap.Sync.Conflict.RemoteTime).Format("2006-01-02 15:04:05"))
			fmt.Println("  用 vane sync resolve local|remote 选择保留哪一份")
		}
		return nil

	case "now":
		body, err := c.post("/v1/sync/now", map[string]any{})
		if err != nil {
			return err
		}
		if asJSON {
			return printRawJSON(body)
		}
		var reply struct {
			Pulled bool `json:"pulled"`
		}
		json.Unmarshal(body, &reply)
		if reply.Pulled {
			fmt.Println("已应用远端设置；若不对，用 vane sync undo 撤销")
		} else {
			fmt.Println("同步完成（本机设置已上传，或两边一致）")
		}
		return nil

	case "resolve":
		if len(args) != 2 {
			return usagef("usage: vane sync resolve <local|remote>")
		}
		if args[1] != "local" && args[1] != "remote" {
			return usagef("choose \"local\" or \"remote\", not %q", args[1])
		}
		body, err := c.post("/v1/sync/resolve", map[string]string{"choice": args[1]})
		if err != nil {
			return err
		}
		if asJSON {
			return printRawJSON(body)
		}
		fmt.Println("已按", args[1], "解决冲突")
		return nil

	case "undo":
		body, err := c.post("/v1/sync/undo", map[string]any{})
		if err != nil {
			return err
		}
		if asJSON {
			return printRawJSON(body)
		}
		fmt.Println("已恢复上次同步前的设置")
		return nil
	}
	return usagef("usage: vane sync [status|now|resolve <local|remote>|undo]")
}

// cmdMCP speaks MCP on stdin/stdout, bridged to the running core.
//
// The bridge is the whole implementation: the protocol lives in core/mcp, and this command
// only supplies the transport. That is also why an agent cannot start a core by accident -
// the endpoint came from runtime.json, which means a core was already running.
func cmdMCP(c *client) error {
	caller := &mcp.HTTPToolCaller{
		Endpoint: c.endpoint,
		Token:    c.token,
		// Longer than the approval window so a person has time to answer, and bounded so
		// a wedged core is a failure rather than a hang.
		Timeout: mcp.DefaultApprovalTimeout + 15*time.Second,
	}

	// A signal ends the bridge cleanly: an agent's host may send SIGTERM, and a process
	// that ignored it would be one a test has to kill.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Everything the bridge writes goes to os.Stdout, and its diagnostics to os.Stderr.
	// One byte on stdout that is not a JSON-RPC message breaks the stream for every later
	// message, which is the failure this narrow signature is meant to prevent.
	return mcp.ServeStdio(ctx, os.Stdin, os.Stdout, os.Stderr, caller)
}

func cmdStop(c *client, asJSON bool) error {
	// The core answers before it shuts down, so the reply is expected.
	body, err := c.post("/v1/shutdown", map[string]any{})
	if err != nil {
		return err
	}
	if asJSON {
		return printRawJSON(body)
	}
	fmt.Println("stopping")
	return nil
}

func cmdDNS(c *client, args []string, asJSON bool) error {
	if len(args) < 1 || strings.TrimSpace(args[0]) == "" {
		return usagef("usage: vane dns <host> [A|AAAA|CNAME|TXT|HTTPS]")
	}
	host := strings.TrimSpace(args[0])
	qtype := "A"
	if len(args) >= 2 && strings.TrimSpace(args[1]) != "" {
		qtype = strings.ToUpper(strings.TrimSpace(args[1]))
	}
	path := "/v1/dns/query?name=" + url.QueryEscape(host) + "&type=" + url.QueryEscape(qtype)
	body, err := c.do("GET", path, nil)
	if err != nil {
		return err
	}
	if asJSON {
		return printRawJSON(body)
	}
	var res api.DNSQueryResult
	if err := json.Unmarshal(body, &res); err != nil {
		return err
	}
	if len(res.Answers) == 0 {
		fmt.Printf("%s (%s): no answers (status=%d)\n", res.Name, res.Type, res.Status)
		return nil
	}
	for _, a := range res.Answers {
		tag := ""
		if res.IsFakeIP {
			tag = " [fake-ip]"
		}
		fmt.Printf("%s  TTL=%ds  %s%s\n", a.Name, a.TTL, a.Data, tag)
	}
	return nil
}

// --- output -----------------------------------------------------------------

// printJSON writes v as indented JSON.
func printJSON(v any) error {
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(v)
}

// printRawJSON writes a reply's bytes, re-indented.
//
// Re-encoding rather than copying: a reply that is not JSON is still a reply, and it is
// printed as a JSON string so the output stays parseable, which is what --json promises.
func printRawJSON(body []byte) error {
	var value any
	if err := json.Unmarshal(body, &value); err != nil {
		return printJSON(string(body))
	}
	return printJSON(value)
}

// bytesHuman renders a byte count the way a person reads it.
func bytesHuman(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%dB", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f%cB", float64(n)/float64(div), "KMGTPE"[exp])
}

// defaultDataDir mirrors vane-core's default.
func defaultDataDir() string {
	if base := os.Getenv("LOCALAPPDATA"); base != "" {
		return base + `\Vane`
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ".vane"
	}
	return home + `\.vane`
}
