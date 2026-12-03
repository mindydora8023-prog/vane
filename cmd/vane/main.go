// Command vane is the command line: it talks to a running vane-core over the local
// API so a script, a test or an agent can read state and make one change at a time.
//
// It holds no product logic. Every command is one HTTP call, and its output is
// either a short table for a person or the API's own JSON with --json. That is
// deliberate: a CLI that reimplemented routing would be a third copy of the rules
// the core and the UI already share.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/vane-proxy/vane/core/runtimeinfo"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "vane:", err)
		os.Exit(1)
	}
}

// client calls a running core.
type client struct {
	endpoint string
	token    string
	http     *http.Client
}

// discover finds the running core through runtime.json.
func discover(dataDir string) (*client, error) {
	info, err := runtimeinfo.Read(dataDir)
	if err != nil {
		if err == runtimeinfo.ErrNotFound {
			return nil, fmt.Errorf("no running core in %s (start vane-core first)", dataDir)
		}
		return nil, err
	}
	return &client{
		endpoint: info.APIEndpoint,
		token:    info.APIToken,
		http:     &http.Client{Timeout: 15 * time.Second},
	}, nil
}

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
		return nil, err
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
			return nil, fmt.Errorf("%s", e.Error)
		}
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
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

// post sends a body and discards the reply's content.
func (c *client) post(path string, body any) ([]byte, error) {
	return c.do("POST", path, body)
}

func run() error {
	// Global flags come before the command, so `vane --json status` reads the way
	// it is typed.
	var (
		dataDir = flag.String("data-dir", "", "data directory of the running core")
		asJSON  = flag.Bool("json", false, "print the API's JSON instead of a table")
	)
	flag.Usage = usage
	flag.Parse()

	args := flag.Args()
	if len(args) == 0 {
		usage()
		return fmt.Errorf("no command given")
	}

	dir := *dataDir
	if dir == "" {
		dir = defaultDataDir()
	}

	command := args[0]
	rest := args[1:]

	// `stop` and `status` need the core; every command does. A single discovery
	// here keeps each command short.
	c, err := discover(dir)
	if err != nil {
		return err
	}

	switch command {
	case "status":
		return cmdStatus(c, *asJSON)

	case "on", "off":
		_, err := c.post("/v1/takeover", map[string]any{"enabled": command == "on"})
		if err != nil {
			return err
		}
		fmt.Println("takeover", command)
		return nil

	case "mode":
		if len(rest) != 1 {
			return fmt.Errorf("usage: vane mode <rule|global|direct>")
		}
		if _, err := c.post("/v1/mode", map[string]string{"mode": rest[0]}); err != nil {
			return err
		}
		fmt.Println("mode", rest[0])
		return nil

	case "routes":
		return cmdRoutes(c, *asJSON)

	case "route":
		return cmdRoute(c, rest)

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

	case "stop":
		// The core answers before it shuts down, so the reply is expected.
		if _, err := c.post("/v1/shutdown", map[string]any{}); err != nil {
			return err
		}
		fmt.Println("stopping")
		return nil

	case "help", "-h", "--help":
		usage()
		return nil
	}

	return fmt.Errorf("unknown command %q", command)
}

func usage() {
	fmt.Fprint(os.Stderr, `vane — operate a running Vane core

usage: vane [--data-dir DIR] [--json] <command> [args]

commands:
  status                     the status light, takeover and routes at a glance
  on | off                   turn takeover on or off
  mode <rule|global|direct>  switch the engine's mode
  routes                     list route groups and their exits
  route use <group> <node>   point a group at a node, or at "auto"/"fallback"
  route lock <group> <on|off>  turn a group's exit lock on or off
  providers list             list providers
  providers add <name> <url> add a subscription
  providers refresh <id>     re-download one provider
  providers remove <id>      forget one provider
  rules add <group> <rule>   add a rule to a group
  rules test <host>          show where a host would go
  conns                      list live connections
  logs [level]               show the engine's log
  stop                       shut the core down

flags:
  --json                     print the API's JSON instead of a table
  --data-dir DIR             where the core keeps runtime.json
`)
}

func cmdStatus(c *client, asJSON bool) error {
	var snap struct {
		Version  string `json:"version"`
		Health   string `json:"health"`
		Mode     string `json:"mode"`
		Takeover struct {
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
		Routes []struct {
			ID          string `json:"id"`
			Name        string `json:"name"`
			Action      string `json:"action"`
			CurrentNode string `json:"currentNode"`
			CurrentDelay int   `json:"currentDelay"`
			Locked      bool   `json:"locked"`
			LockEffective bool `json:"lockEffective"`
		} `json:"routes"`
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
	for _, alert := range snap.Alerts {
		fmt.Printf("  ! [%s] %s\n", alert.Severity, alert.Message)
	}
	return nil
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
				// The lock is written but cannot be kept, which is the boundary the
				// CLI must show too.
				lock = " [锁定未生效]"
			}
		}
		fmt.Printf("%-10s %-12s %-8s %-22s %6s%s\n", r.ID, r.Name, r.Action, node, delay, lock)
	}
	return nil
}

type routeRow struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Action       string `json:"action"`
	Policy       string `json:"policy"`
	CurrentNode  string `json:"currentNode"`
	CurrentDelay int    `json:"currentDelay"`
	Locked       bool   `json:"locked"`
	LockEffective bool  `json:"lockEffective"`
	LockWarning  string `json:"lockWarning"`
}

func cmdRoute(c *client, args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("usage: vane route <use|lock> ...")
	}
	switch args[0] {
	case "use":
		if len(args) != 3 {
			return fmt.Errorf("usage: vane route use <group> <node|auto|fallback>")
		}
		if _, err := c.post("/v1/routes/"+args[1]+"/select", map[string]string{"node": args[2]}); err != nil {
			return err
		}
		fmt.Printf("%s -> %s\n", args[1], args[2])
		return nil

	case "lock":
		if len(args) != 3 {
			return fmt.Errorf("usage: vane route lock <group> <on|off>")
		}
		locked := args[2] == "on"
		body, err := c.post("/v1/routes/"+args[1]+"/lock", map[string]bool{"locked": locked})
		if err != nil {
			return err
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
	return fmt.Errorf("unknown route command %q", args[0])
}

func cmdProviders(c *client, args []string, asJSON bool) error {
	if len(args) == 0 || args[0] == "list" {
		var providers []struct {
			ID        string `json:"id"`
			Name      string `json:"name"`
			Enabled   bool   `json:"enabled"`
			NodeCount int    `json:"nodeCount"`
			LastError string `json:"lastError"`
		}
		if err := c.get("/v1/providers", &providers); err != nil {
			return err
		}
		if asJSON {
			return printJSON(providers)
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
			return fmt.Errorf("usage: vane providers add <name> <url>")
		}
		body, err := c.post("/v1/providers", map[string]any{
			"name": args[1], "kind": "subscription", "url": args[2], "enabled": true,
		})
		if err != nil {
			return err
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
			return fmt.Errorf("usage: vane providers refresh <id>")
		}
		body, err := c.post("/v1/providers/"+args[1]+"/refresh", map[string]any{})
		if err != nil {
			return err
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
			return fmt.Errorf("usage: vane providers remove <id>")
		}
		if _, err := c.do("DELETE", "/v1/providers/"+args[1], nil); err != nil {
			return err
		}
		fmt.Println("removed", args[1])
		return nil
	}
	return fmt.Errorf("unknown providers command %q", args[0])
}

func cmdRules(c *client, args []string, asJSON bool) error {
	if len(args) < 1 {
		return fmt.Errorf("usage: vane rules <add|test> ...")
	}
	switch args[0] {
	case "add":
		if len(args) != 3 {
			return fmt.Errorf("usage: vane rules add <group> <rule>")
		}
		body, err := c.post("/v1/rules", map[string]string{"groupId": args[1], "text": args[2]})
		if err != nil {
			return err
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
			return fmt.Errorf("usage: vane rules test <host>")
		}
		body, err := c.post("/v1/rules/test", map[string]string{"host": args[1]})
		if err != nil {
			return err
		}
		if asJSON {
			var raw json.RawMessage = body
			return printJSON(raw)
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
	return fmt.Errorf("unknown rules command %q", args[0])
}

func cmdConns(c *client, asJSON bool) error {
	var conns struct {
		UpTotal   int64 `json:"upTotal"`
		DownTotal int64 `json:"downTotal"`
		Items     []struct {
			Host    string   `json:"host"`
			Network string   `json:"network"`
			Process string   `json:"process"`
			Chains  []string `json:"chains"`
			Upload  int64    `json:"upload"`
			Download int64   `json:"download"`
		} `json:"items"`
	}
	if err := c.get("/v1/connections", &conns); err != nil {
		return err
	}
	if asJSON {
		return printJSON(conns)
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
		path += "?level=" + level
	}
	body, err := c.do("GET", path, nil)
	if err != nil {
		return err
	}
	if asJSON {
		var raw json.RawMessage = body
		return printJSON(raw)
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

// printJSON writes v as indented JSON.
func printJSON(v any) error {
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(v)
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

var _ = sort.Strings
