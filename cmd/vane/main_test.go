package main

// The CLI, driven as a real process.
//
// The tests run the compiled binary rather than calling run(), because the two things
// being checked - an exit code and a byte-for-byte stdout - only exist at the process
// boundary. A test that called run() would check neither.

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vane-proxy/vane/core/runtimeinfo"
)

// cliPath is the compiled binary, built once for the package.
var cliPath string

// buildOnce compiles the CLI into a temporary directory.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "vane-cli-test-*")
	if err != nil {
		fmt.Fprintln(os.Stderr, "mktemp:", err)
		os.Exit(1)
	}
	defer os.RemoveAll(dir)

	binary := filepath.Join(dir, "vane.exe")
	build := exec.Command("go", "build", "-o", binary, ".")
	build.Stderr = os.Stderr
	if err := build.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "build the CLI:", err)
		os.Exit(1)
	}
	cliPath = binary

	os.Exit(m.Run())
}

// runCLI runs the binary and returns its output and exit code.
func runCLI(t *testing.T, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	cmd := exec.Command(cliPath, args...)
	var out, errOut bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	err := cmd.Run()
	code = 0
	if exitErr, ok := err.(*exec.ExitError); ok {
		code = exitErr.ExitCode()
	} else if err != nil {
		t.Fatalf("run the CLI: %v", err)
	}
	return out.String(), errOut.String(), code
}

// --- exit codes --------------------------------------------------------------

func TestCLICoreNotRunningExitCode(t *testing.T) {
	// A data directory with no runtime.json. The CLI must say so and exit 3, and it must
	// not have started anything: that is the property a script depends on.
	dir := t.TempDir()
	stdout, stderr, code := runCLI(t, "--data-dir", dir, "status")

	if code != ExitCoreNotRunning {
		t.Fatalf("exit code = %d, want %d", code, ExitCoreNotRunning)
	}
	if stdout != "" {
		t.Errorf("nothing should be on stdout, got %q", stdout)
	}
	if !strings.Contains(stderr, "no running core") {
		t.Errorf("stderr should say there is no core: %q", stderr)
	}
	// And no runtime.json appeared: the CLI does not start a core.
	if _, err := os.Stat(filepath.Join(dir, runtimeinfo.FileName)); !os.IsNotExist(err) {
		t.Error("the CLI created a runtime file, so it started a core")
	}
}

func TestCLICoreNotAcceptingConnectionsExitCode(t *testing.T) {
	// A runtime.json naming a port nothing listens on: the core exited and left the file.
	// That is the same answer to a user as a missing file.
	dir := t.TempDir()
	info := runtimeinfo.Info{
		PID:         999999,
		APIEndpoint: "127.0.0.1:1",
		APIToken:    "token",
	}
	if err := runtimeinfo.Write(dir, info); err != nil {
		t.Fatalf("write runtime: %v", err)
	}

	_, stderr, code := runCLI(t, "--data-dir", dir, "status")
	if code != ExitCoreNotRunning {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, ExitCoreNotRunning, stderr)
	}
}

func TestCLIUsageExitCode(t *testing.T) {
	dir := t.TempDir()

	// No command: the usage goes to stderr and the code says the command line was wrong.
	_, _, code := runCLI(t, "--data-dir", dir)
	if code != ExitUsage {
		t.Errorf("no command: exit code = %d, want %d", code, ExitUsage)
	}

	// An unknown command, with a core absent. The usage error is what the user typed
	// wrong, so it wins over "no core": telling a person to start a core for a typo would
	// send them the wrong way.
	_, stderr, code := runCLI(t, "--data-dir", dir, "teleport")
	if code != ExitUsage {
		t.Errorf("unknown command: exit code = %d, want %d (stderr %q)", code, ExitUsage, stderr)
	}

	// A known command with a bad argument list, against a running core: the arity check
	// needs the core to be found first, so this case lives with the mock core below.
	_ = stderr
}

func TestCLIUsageExitCodeWithACore(t *testing.T) {
	dir := t.TempDir()
	mockCore(t, dir)

	// With a core to talk to, a missing argument is a usage error rather than "no core".
	_, stderr, code := runCLI(t, "--data-dir", dir, "mode")
	if code != ExitUsage {
		t.Fatalf("mode with no argument: exit code = %d, want %d (stderr %q)", code, ExitUsage, stderr)
	}
	if !strings.Contains(stderr, "usage: vane mode") {
		t.Errorf("stderr should show the usage: %q", stderr)
	}
}

func TestCLIHelpNeedsNoCore(t *testing.T) {
	// help must work in a terminal with no proxy running: it is what a user reads first.
	dir := t.TempDir()
	_, stderr, code := runCLI(t, "--data-dir", dir, "help")
	if code != ExitOK {
		t.Fatalf("help: exit code = %d, want 0", code)
	}
	for _, want := range []string{"usage: vane", "exit codes", "mcp"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("the help does not mention %q", want)
		}
	}

	// version too.
	stdout, _, code := runCLI(t, "version")
	if code != ExitOK || !strings.HasPrefix(stdout, "vane ") {
		t.Errorf("version: exit code = %d, stdout %q", code, stdout)
	}
}

// --- --json ------------------------------------------------------------------

// mockCore is a Core API stand-in that answers the endpoints the CLI reads.
func mockCore(t *testing.T, dir string) (baseURL string) {
	t.Helper()

	mux := http.NewServeMux()
	mux.HandleFunc("/v1/snapshot", func(w http.ResponseWriter, r *http.Request) {
		writeJSONForTest(w, map[string]any{
			"version": "1.2.3",
			"health":  "ok",
			"mode":    "rule",
			"takeover": map[string]any{
				"enabled": true, "method": "system-proxy",
				"engineRunning": true, "mixedPort": 17890, "noSystemProxy": false,
			},
			"alerts":        []any{},
			"routes":        []any{},
			"lockEffective": true,
			"sync": map[string]any{
				"configured": true, "status": "pulled", "lastSyncAt": 1,
				"baseHash": "abc", "remoteHash": "abc", "canUndo": true,
			},
		})
	})
	mux.HandleFunc("/v1/routes", func(w http.ResponseWriter, r *http.Request) {
		writeJSONForTest(w, []any{
			map[string]any{"id": "ai", "name": "AI 服务", "action": "proxy", "currentNode": "hk-01", "currentDelay": 42},
		})
	})
	mux.HandleFunc("/v1/mode", func(w http.ResponseWriter, r *http.Request) {
		writeJSONForTest(w, map[string]any{"ok": true})
	})
	mux.HandleFunc("/v1/cache/flush", func(w http.ResponseWriter, r *http.Request) {
		writeJSONForTest(w, map[string]any{"ok": true})
	})
	mux.HandleFunc("/v1/assets/update", func(w http.ResponseWriter, r *http.Request) {
		writeJSONForTest(w, map[string]any{"checked": 16, "updated": 1, "unchanged": 15, "failed": 0, "updatedAt": 1})
	})
	mux.HandleFunc("/v1/probe/bandwidth", func(w http.ResponseWriter, r *http.Request) {
		writeJSONForTest(w, map[string]any{
			"results":   []any{map[string]any{"node": "HK-01", "bytesPerSec": 10485760}},
			"cancelled": false,
			"failed":    0,
		})
	})

	server := httptest.NewServer(authForTest("test-token", mux))
	t.Cleanup(server.Close)
	base := strings.TrimPrefix(server.URL, "http://")

	info := runtimeinfo.Info{
		PID:         os.Getpid(),
		APIEndpoint: base,
		APIToken:    "test-token",
	}
	if err := runtimeinfo.Write(dir, info); err != nil {
		t.Fatalf("write runtime: %v", err)
	}
	return base
}

// authForTest requires the bearer token, so a test proves the CLI sends it.
func authForTest(token string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// writeJSONForTest encodes v.
func writeJSONForTest(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func TestCLIJSONOutput(t *testing.T) {
	dir := t.TempDir()
	mockCore(t, dir)

	cases := []struct {
		name string
		args []string
		// check is what the decoded JSON must satisfy.
		check func(t *testing.T, value any)
	}{
		{
			name: "status",
			args: []string{"--json", "status"},
			check: func(t *testing.T, value any) {
				object, ok := value.(map[string]any)
				if !ok {
					t.Fatalf("status is %T", value)
				}
				if object["version"] != "1.2.3" {
					t.Errorf("version = %v", object["version"])
				}
			},
		},
		{
			name: "routes",
			args: []string{"--json", "routes"},
			check: func(t *testing.T, value any) {
				list, ok := value.([]any)
				if !ok || len(list) != 1 {
					t.Fatalf("routes = %v", value)
				}
				route := list[0].(map[string]any)
				if route["id"] != "ai" {
					t.Errorf("id = %v", route["id"])
				}
			},
		},
		{
			name: "mode",
			args: []string{"--json", "mode", "global"},
			check: func(t *testing.T, value any) {
				object, ok := value.(map[string]any)
				if !ok || object["ok"] != true {
					t.Fatalf("mode reply = %v", value)
				}
			},
		},
		{
			name: "sync status",
			args: []string{"--json", "sync", "status"},
			check: func(t *testing.T, value any) {
				object, ok := value.(map[string]any)
				if !ok {
					t.Fatalf("sync status is %T", value)
				}
				if object["status"] != "pulled" {
					t.Errorf("status = %v", object["status"])
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"--data-dir", dir}, tc.args...)
			stdout, stderr, code := runCLI(t, args...)
			if code != ExitOK {
				t.Fatalf("exit code = %d, want 0 (stderr %q)", code, stderr)
			}
			var value any
			if err := json.Unmarshal([]byte(stdout), &value); err != nil {
				t.Fatalf("--json output is not JSON (%v): %q", err, stdout)
			}
			tc.check(t, value)
		})
	}
}

func TestCLIAPIErrorExitCode(t *testing.T) {
	// The core answered, and the answer was a failure. That is exit 4, distinct from a
	// missing core, because the fix is different.
	dir := t.TempDir()
	mockCore(t, dir)

	_, stderr, code := runCLI(t, "--data-dir", dir, "route", "use", "ai", "hk-01")
	if code != ExitAPIError {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, ExitAPIError, stderr)
	}
}

// --- the MCP bridge ----------------------------------------------------------

// mcpCore is a core stand-in that answers the MCP endpoints, with the approval gate
// driven by the test.
type mcpCore struct {
	t    *testing.T
	dir  string
	base string

	mu       sync.Mutex
	approve  bool
	requests int
	// pending is the id of the request currently waiting, so the test can decide it.
	pending string
}

// startMCPCore serves the endpoints the bridge uses.
func startMCPCore(t *testing.T, dir string) *mcpCore {
	t.Helper()
	core := &mcpCore{t: t, dir: dir}

	mux := http.NewServeMux()
	mux.HandleFunc("/v1/mcp/call", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Tool      string         `json:"tool"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		core.mu.Lock()
		core.requests++
		approve := core.approve
		core.mu.Unlock()

		switch req.Tool {
		case "vane_status":
			writeJSONForTest(w, map[string]any{"result": map[string]any{"health": "ok", "mode": "rule"}})

		case "vane_list_providers":
			// A subscription URL is a credential, and this is the shape the core sends
			// before redaction. The bridge must not let the token through.
			writeJSONForTest(w, map[string]any{"result": map[string]any{
				"providers": []any{
					map[string]any{
						"id":   "p-1",
						"name": "a subscription",
						"url":  "https://sub.example.com/api/v1/client/subscribe?token=" + fixtureToken,
					},
				},
			}})

		case "vane_set_mode":
			if !approve {
				// No window: the gate refused before asking. This is the fast path.
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"error":"vane: no Vane window is open, so this change cannot be approved"}`))
				return
			}
			writeJSONForTest(w, map[string]any{"result": map[string]any{"mode": "global"}})

		default:
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"unknown tool"}`))
		}
	})

	server := httptest.NewServer(authForTest("mcp-token", mux))
	t.Cleanup(server.Close)
	core.base = strings.TrimPrefix(server.URL, "http://")

	info := runtimeinfo.Info{PID: os.Getpid(), APIEndpoint: core.base, APIToken: "mcp-token"}
	if err := runtimeinfo.Write(dir, info); err != nil {
		t.Fatalf("write runtime: %v", err)
	}
	return core
}

// fixtureToken is the subscription token the redaction test looks for.
var fixtureToken = "0123456789abcdef0123456789abcdef"

// mcpSession is a running `vane mcp` with its pipes wired up.
type mcpSession struct {
	t      *testing.T
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout *bufio.Reader
	stderr *bytes.Buffer

	// mu guards the stdout collector.
	mu     sync.Mutex
	stdoutBytes []byte
}

// startMCP launches the bridge.
func startMCP(t *testing.T, dir string) *mcpSession {
	t.Helper()
	cmd := exec.Command(cliPath, "--data-dir", dir, "mcp")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatalf("stdin pipe: %v", err)
	}
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("stdout pipe: %v", err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	session := &mcpSession{t: t, cmd: cmd, stdin: stdin, stdout: bufio.NewReader(stdoutPipe), stderr: &stderr}
	t.Cleanup(func() {
		_ = stdin.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	return session
}

// send writes one JSON-RPC request.
func (s *mcpSession) send(line string) {
	s.t.Helper()
	if _, err := io.WriteString(s.stdin, line+"\n"); err != nil {
		s.t.Fatalf("write: %v", err)
	}
}

// read reads one reply line and records the raw bytes.
func (s *mcpSession) read() (map[string]any, string) {
	s.t.Helper()

	type result struct {
		line string
		err  error
	}
	done := make(chan result, 1)
	go func() {
		line, err := s.stdout.ReadString('\n')
		done <- result{line, err}
	}()

	select {
	case got := <-done:
		if got.err != nil && got.line == "" {
			s.t.Fatalf("read: %v (stderr %q)", got.err, s.stderr.String())
		}
		s.mu.Lock()
		s.stdoutBytes = append(s.stdoutBytes, got.line...)
		s.mu.Unlock()

		var decoded map[string]any
		if err := json.Unmarshal([]byte(got.line), &decoded); err != nil {
			s.t.Fatalf("a reply is not JSON (%v): %q\nstderr: %s", err, got.line, s.stderr.String())
		}
		if decoded["jsonrpc"] != "2.0" {
			s.t.Fatalf("a reply is not JSON-RPC 2.0: %q", got.line)
		}
		return decoded, got.line
	case <-time.After(20 * time.Second):
		s.t.Fatalf("no reply in 20s (stderr %q)", s.stderr.String())
		return nil, ""
	}
}

// raw returns everything read from stdout.
func (s *mcpSession) raw() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]byte(nil), s.stdoutBytes...)
}

// TestMCPSubprocessZeroStdoutPollution is the assertion the whole bridge exists for.
//
// An MCP client parses stdout as a protocol stream. One stray byte - a log line, a
// warning, a panic - breaks it for every later message, and the failure looks like a
// protocol bug rather than a logging one. So the test reads the raw bytes and checks that
// every single line is a JSON-RPC 2.0 message.
func TestMCPSubprocessZeroStdoutPollution(t *testing.T) {
	dir := t.TempDir()
	core := startMCPCore(t, dir)
	session := startMCP(t, dir)

	// initialize, then the notification the protocol requires, then a list.
	session.send(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{}}}`)
	init, _ := session.read()
	result, ok := init["result"].(map[string]any)
	if !ok {
		t.Fatalf("initialize returned no result: %v", init)
	}
	info, ok := result["serverInfo"].(map[string]any)
	if !ok || info["name"] != "vane" {
		t.Errorf("serverInfo = %v, want name vane", result["serverInfo"])
	}

	session.send(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	session.send(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	list, _ := session.read()
	listResult := list["result"].(map[string]any)
	tools, ok := listResult["tools"].([]any)
	if !ok || len(tools) == 0 {
		t.Fatalf("tools = %v", listResult["tools"])
	}

	// A read tool: allowed, so no approval is asked.
	session.send(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"vane_status","arguments":{}}}`)
	status, _ := session.read()
	if _, isError := status["error"]; isError {
		t.Fatalf("vane_status failed: %v", status)
	}

	// A provider list: the result carries a subscription URL, which is a credential. The
	// bridge must not let the token through.
	session.send(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"vane_list_providers","arguments":{}}}`)
	providers, raw := session.read()
	if strings.Contains(raw, fixtureToken) {
		t.Errorf("the subscription token reached stdout: %s", raw)
	}
	if !strings.Contains(raw, "[redacted]") {
		t.Errorf("nothing was redacted: %s", raw)
	}
	if _, isError := providers["error"]; isError {
		t.Fatalf("vane_list_providers failed: %v", providers)
	}

	// A write tool with no window: the gate must refuse immediately rather than wait.
	started := time.Now()
	session.send(`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"vane_set_mode","arguments":{"mode":"global"}}}`)
	refused, refusedRaw := session.read()
	elapsed := time.Since(started)
	if elapsed > 5*time.Second {
		t.Errorf("the refusal took %v, which is not a fast failure", elapsed)
	}
	resultMember, ok := refused["result"].(map[string]any)
	if !ok {
		t.Fatalf("a tool failure should be a result, got %v", refused)
	}
	if resultMember["isError"] != true {
		t.Errorf("isError = %v, want true (%s)", resultMember["isError"], refusedRaw)
	}
	if !strings.Contains(refusedRaw, "cannot be approved") {
		t.Errorf("the refusal does not explain itself: %s", refusedRaw)
	}

	// Now with a window: the same tool succeeds.
	core.mu.Lock()
	core.approve = true
	core.mu.Unlock()

	session.send(`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"vane_set_mode","arguments":{"mode":"global"}}}`)
	approved, approvedRaw := session.read()
	if isErr, hasErr := approved["error"]; hasErr && isErr != nil {
		t.Fatalf("the approved call failed: %v", approved)
	}
	resultMember, ok = approved["result"].(map[string]any)
	if !ok {
		t.Fatalf("the approved call has no result: %s", approvedRaw)
	}
	if resultMember["isError"] == true {
		t.Errorf("the approved call reported an error: %s", approvedRaw)
	}

	// And a message that is not JSON: the bridge answers with a parse error, and nothing
	// is written to stdout that is not a message.
	session.send(`this is not json`)
	parseErr, _ := session.read()
	errMember, ok := parseErr["error"].(map[string]any)
	if !ok {
		t.Fatalf("a malformed message should get a parse error: %v", parseErr)
	}
	if errMember["code"].(float64) != -32700 {
		t.Errorf("code = %v, want -32700", errMember["code"])
	}

	// The whole-session assertion: every byte on stdout parses as a JSON-RPC message.
	// This is the one that would fail on a single stray log line anywhere above.
	assertOnlyJSONRPC(t, session.raw(), session.stderr.String())

	// And the bridge never touched the network for anything but the core: the request
	// count is the four calls that reached it (status, providers, and the two set_mode
	// attempts - the refused one and the approved one).
	core.mu.Lock()
	count := core.requests
	core.mu.Unlock()
	if count != 4 {
		t.Errorf("the core saw %d tool calls, want 4", count)
	}
}

// assertOnlyJSONRPC fails on a single byte on stdout that is not a complete message.
func assertOnlyJSONRPC(t *testing.T, raw []byte, stderr string) {
	t.Helper()
	if len(raw) == 0 {
		t.Fatalf("the bridge wrote nothing (stderr %q)", stderr)
	}
	text := string(raw)
	if !strings.HasSuffix(text, "\n") {
		t.Errorf("stdout does not end with a newline: %q", text)
	}
	for index, line := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
		if strings.TrimSpace(line) == "" {
			t.Errorf("stdout line %d is blank, which is a stray byte", index+1)
			continue
		}
		var message map[string]any
		if err := json.Unmarshal([]byte(line), &message); err != nil {
			t.Errorf("stdout line %d is not JSON (%v): %q", index+1, err, line)
			continue
		}
		if message["jsonrpc"] != "2.0" {
			t.Errorf("stdout line %d is not JSON-RPC 2.0: %q", index+1, line)
		}
	}
}

// TestMCPSubprocessExitsWhenNoCore: the bridge must not start a core, and must say why.
func TestMCPSubprocessExitsWhenNoCore(t *testing.T) {
	dir := t.TempDir()
	_, stderr, code := runCLI(t, "--data-dir", dir, "mcp")
	if code != ExitCoreNotRunning {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, ExitCoreNotRunning, stderr)
	}
	if !strings.Contains(stderr, "no running core") {
		t.Errorf("stderr should say there is no core: %q", stderr)
	}
}

// randomHex is used where a name must be unique, so two tests cannot collide.
func randomHex(n int) string {
	raw := make([]byte, n)
	if _, err := rand.Read(raw); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(raw)
}

func TestCLIDailyExperienceCommands(t *testing.T) {
	dir := t.TempDir()
	mockCore(t, dir)

	for _, args := range [][]string{
		{"--data-dir", dir, "flush-cache"},
		{"--data-dir", dir, "assets", "update"},
		{"--data-dir", dir, "probe", "bandwidth", "HK-01"},
		{"--data-dir", dir, "probe", "bandwidth", "--group", "ai"},
	} {
		stdout, stderr, code := runCLI(t, args...)
		if code != 0 {
			t.Fatalf("%v failed (%d): stdout=%q stderr=%q", args, code, stdout, stderr)
		}
	}
	if _, _, code := runCLI(t, "--data-dir", dir, "probe", "bandwidth"); code != ExitUsage {
		t.Fatalf("missing arg want ExitUsage, got %d", code)
	}
}
