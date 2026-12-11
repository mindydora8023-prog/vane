package mcp_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/vane-proxy/vane/core/app"
	"github.com/vane-proxy/vane/core/buildinfo"
	"github.com/vane-proxy/vane/core/compiler"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/ipc"
	"github.com/vane-proxy/vane/core/mcp"
	"github.com/vane-proxy/vane/core/sync"
)

func randomMCPTestPipe(t *testing.T) string {
	t.Helper()
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatalf("rand: %v", err)
	}
	return fmt.Sprintf(`\\.\pipe\vane-mcp-test-%s`, hex.EncodeToString(b[:]))
}

func freeMCPTestPort(t *testing.T) uint16 {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	p := uint16(ln.Addr().(*net.TCPAddr).Port)
	_ = ln.Close()
	return p
}

func mcpAssetsDir(t *testing.T) string {
	t.Helper()
	abs, err := filepath.Abs(filepath.Join("..", "..", "resources"))
	if err != nil {
		t.Fatalf("resolve resources: %v", err)
	}
	return abs
}

func assertNoCanaries(t *testing.T, contextLabel string, data []byte) {
	t.Helper()
	s := string(data)
	forbidden := []string{
		"CANARY_",
		"deadbeef-1111-2222-3333-444444444444",
	}
	for _, secret := range forbidden {
		if strings.Contains(s, secret) {
			t.Fatalf("[%s] SECRET CANARY LEAKED (%q) in output:\n%s", contextLabel, secret, s)
		}
	}
}

func TestMCPCanaryRedactionDualFramingAndStaticWriteGate(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	assetsDir := mcpAssetsDir(t)
	pipeName := randomMCPTestPipe(t)
	mixedPort := freeMCPTestPort(t)

	// Local subscription server returning an error that intentionally embeds a
	// Tailscale auth key canary and a token query URL canary on provider "broken",
	// and valid nodes on provider "vip".
	subSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "broken") {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte("upstream auth failed: tskey-auth-CANARY_TSKEY and https://vip.airport.test/reauth?token=CANARY_ERR_TOKEN"))
			return
		}
		_, _ = w.Write([]byte("ss://YWVzLTEyOC1nY206Q0FOQVJZX1NTX1BBU1M=@1.1.1.1:8388#HK-Canary\n"))
	}))
	defer subSrv.Close()

	// Seed vane.yaml with every high-risk credential canary specified in requirements:
	// 1. Subscription URL with ?token=CANARY_TOKEN_SECRET
	// 2. Inline VLESS URI with UUID deadbeef-1111-2222-3333-444444444444 and pbk=CANARY_PBK
	// 3. Inline structured SS outbound with password=CANARY_STRUCT_PASS
	canaryYAML := fmt.Sprintf(`# 用户手写安全注释
providers:
  - id: vip
    name: 主力机场
    badge: 主力
    url: %s/api/v1/sub?token=CANARY_TOKEN_SECRET
    enabled: true
    update: 24h
  - id: broken
    name: 故障源
    badge: 故障
    url: %s/broken/sub?token=CANARY_BROKEN_SECRET
    enabled: true

nodes:
  - id: self-vless
    name: 美西自建
    uri: vless://deadbeef-1111-2222-3333-444444444444@1.2.3.4:443?encryption=none&security=reality&sni=example.com&fp=chrome&pbk=CANARY_PBK_1234567890123456789012345678901A&sid=01234567#US-Node
  - id: self-ss
    name: 狮城结构化
    outbound:
      type: shadowsocks
      server: 5.6.7.8
      server_port: 8388
      method: aes-128-gcm
      password: CANARY_STRUCT_PASS

outbounds: []

routes:
  - match: ruleset:ads
    to: block
  - match: suffix:anthropic.com
    to: auto
`, subSrv.URL, subSrv.URL)

	if err := os.WriteFile(filepath.Join(dataDir, config.YAMLFileName), []byte(canaryYAML), 0o600); err != nil {
		t.Fatalf("write canary vane.yaml: %v", err)
	}

	prof := buildinfo.ResolveProfile(true, dataDir)
	prof.DataDir = dataDir
	prof.PipeName = pipeName
	prof.MixedPort = mixedPort
	prof.NoSystemProxy = true

	svc, err := app.NewService(ctx, app.Options{
		Profile:       prof,
		DataDir:       dataDir,
		AssetsDir:     assetsDir,
		Platform:      compiler.PlatformWindows,
		NoSystemProxy: true,
		SecretBox:     sync.NewMemorySecretBox(),
		ListenAddr:    "127.0.0.1",
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	// Trigger initial refresh so provider "vip" populates nodes and "broken" records a canary-bearing LastError.
	_, _ = svc.RefreshProviders(ctx, nil)

	// Also configure WebDAV sync with canary credentials.
	_ = svc.ConfigureSync(sync.Config{
		BaseURL:  "https://dav.airport.test/remote.php/dav/files/user?token=CANARY_WEBDAV_TOKEN",
		Username: "alice",
	}, sync.Secrets{
		Password:   "CANARY_WEBDAV_PASSWORD",
		Passphrase: "CANARY_SYNC_PASSPHRASE",
	}, false)

	ipcSrv, err := ipc.NewServer(svc, ipc.ServerOptions{PipeName: pipeName})
	if err != nil {
		t.Fatalf("ipc.NewServer: %v", err)
	}
	ipcSrv.Start()
	defer ipcSrv.Close()

	var alignCallbackCalls int
	ipcClient := ipc.NewClient(pipeName)
	mcpSrv := mcp.NewServer(mcp.ServerOptions{
		Backend: ipcClient,
		AlignUserSysProxy: func(_ app.SnapshotView) error {
			alignCallbackCalls++
			return nil
		},
	})

	// --- Phase A: NDJSON Framing — initialize, tools/list, all read-only tools, and MCPAllowWrite=false rejection ---
	readOnlyCalls := []struct {
		name string
		args map[string]any
	}{
		{mcp.ToolStatus, nil},
		{mcp.ToolListOutbounds, nil},
		{mcp.ToolListProviders, nil},
		{mcp.ToolListRoutes, nil},
		{mcp.ToolExplainRoute, map[string]any{"domain": "claude.ai"}},
		{mcp.ToolQueryDNS, map[string]any{"domain": "localhost"}},
		{mcp.ToolListConnections, map[string]any{"limit": 10}},
		{mcp.ToolProbeLatency, map[string]any{"target": "nonexistent-for-fast-return"}},
		{mcp.ToolProbeExit, map[string]any{"nodeTag": "nonexistent-for-fast-return"}},
	}

	writeCallsWhenDisabled := []struct {
		name string
		args map[string]any
	}{
		{mcp.ToolSetTakeover, map[string]any{"enabled": true, "method": "system-proxy"}},
		{mcp.ToolSetMode, map[string]any{"mode": "global"}},
		{mcp.ToolSelectOutbound, map[string]any{"target": "auto"}},
		{mcp.ToolSetRoute, map[string]any{"match": []string{"domain:openai.com"}, "to": "auto"}},
		{mcp.ToolRemoveRoute, map[string]any{"index": 0}},
		{mcp.ToolRefreshProviders, map[string]any{}},
		{mcp.ToolToggleProvider, map[string]any{"id": "vip", "enabled": false}},
		{mcp.ToolFlushDNSCache, map[string]any{}},
		{mcp.ToolCloseConnections, map[string]any{"all": true}},
	}

	var ndjsonIn bytes.Buffer
	writeNDJSONReq := func(id int, method string, params any) {
		msg := map[string]any{"jsonrpc": "2.0", "method": method}
		if id > 0 {
			msg["id"] = id
		}
		if params != nil {
			msg["params"] = params
		}
		raw, _ := json.Marshal(msg)
		ndjsonIn.Write(raw)
		ndjsonIn.WriteByte('\n')
	}

	reqID := 1
	writeNDJSONReq(reqID, "initialize", map[string]any{"protocolVersion": "2024-11-05"})
	reqID++
	writeNDJSONReq(0, "notifications/initialized", map[string]any{})
	writeNDJSONReq(reqID, "ping", nil)
	reqID++
	listReqID := reqID
	writeNDJSONReq(reqID, "tools/list", nil)
	reqID++

	firstReadID := reqID
	for _, rc := range readOnlyCalls {
		writeNDJSONReq(reqID, "tools/call", map[string]any{"name": rc.name, "arguments": rc.args})
		reqID++
	}
	firstDeniedWriteID := reqID
	for _, wc := range writeCallsWhenDisabled {
		writeNDJSONReq(reqID, "tools/call", map[string]any{"name": wc.name, "arguments": wc.args})
		reqID++
	}

	var ndjsonOut, errOut bytes.Buffer
	if err := mcpSrv.ServeStdio(ctx, &ndjsonIn, &ndjsonOut, &errOut); err != nil {
		t.Fatalf("ServeStdio (NDJSON): %v", err)
	}

	// Assert ZERO canary leaks in both stdout and stderr!
	assertNoCanaries(t, "NDJSON stdout", ndjsonOut.Bytes())
	assertNoCanaries(t, "NDJSON stderr", errOut.Bytes())

	responses := parseNDJSONResponses(t, ndjsonOut.Bytes())

	// Verify tools/list never exposes any raw YAML read/write tool.
	listResp, ok := responses[listReqID]
	if !ok {
		t.Fatalf("missing tools/list response (id=%d)", listReqID)
	}
	var listBody struct {
		Tools []mcp.ToolDefinition `json:"tools"`
	}
	if err := json.Unmarshal(listResp.Result, &listBody); err != nil {
		t.Fatalf("decode tools/list: %v", err)
	}
	if len(listBody.Tools) != 18 {
		t.Fatalf("tools/list count = %d, want 18", len(listBody.Tools))
	}
	for _, td := range listBody.Tools {
		lowerName := strings.ToLower(td.Name)
		if strings.Contains(lowerName, "yaml") || strings.Contains(lowerName, "raw") {
			t.Fatalf("FORBIDDEN raw YAML tool exposed in tools/list: %s", td.Name)
		}
	}

	// Verify the core read-only tools succeeded (first 7 read-only tools must have IsError == false).
	for i := 0; i < 7; i++ {
		id := firstReadID + i
		r, exists := responses[id]
		if !exists {
			t.Fatalf("missing read-only response id=%d (%s)", id, readOnlyCalls[i].name)
		}
		var tr mcp.ToolCallResult
		if err := json.Unmarshal(r.Result, &tr); err != nil {
			t.Fatalf("decode read-only tool %s result: %v", readOnlyCalls[i].name, err)
		}
		if tr.IsError {
			t.Fatalf("read-only tool %s returned unexpected error: %+v", readOnlyCalls[i].name, tr.Content)
		}
	}

	// Verify EVERY write tool returned isError: true when MCPAllowWrite == false, and state did not change!
	for i, wc := range writeCallsWhenDisabled {
		id := firstDeniedWriteID + i
		r, exists := responses[id]
		if !exists {
			t.Fatalf("missing denied write response id=%d (%s)", id, wc.name)
		}
		var tr mcp.ToolCallResult
		if err := json.Unmarshal(r.Result, &tr); err != nil {
			t.Fatalf("decode denied write tool %s: %v", wc.name, err)
		}
		if !tr.IsError || len(tr.Content) == 0 || !strings.Contains(tr.Content[0].Text, "mcpAllowWrite") {
			t.Fatalf("write tool %s should be blocked with mcpAllowWrite hint, got: %+v", wc.name, tr)
		}
	}
	if snap := svc.Snapshot(); snap.Local.Mode != config.ModeRule || len(snap.Routes) != 2 {
		t.Fatalf("state mutated while MCPAllowWrite==false! mode=%s routes=%d", snap.Local.Mode, len(snap.Routes))
	}

	// --- Phase B: Enable MCPAllowWrite == true and verify Content-Length header framing + write execution + redaction ---
	if err := svc.SetMCPAllowWrite(true); err != nil {
		t.Fatalf("SetMCPAllowWrite(true): %v", err)
	}

	var clIn bytes.Buffer
	writeCLReq := func(id int, method string, params any) {
		raw, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      id,
			"method":  method,
			"params":  params,
		})
		fmt.Fprintf(&clIn, "Content-Length: %d\r\n\r\n", len(raw))
		clIn.Write(raw)
	}

	writeCLReq(101, "tools/call", map[string]any{
		"name":      mcp.ToolSetMode,
		"arguments": map[string]any{"mode": "global"},
	})
	writeCLReq(102, "tools/call", map[string]any{
		"name":      mcp.ToolSetRoute,
		"arguments": map[string]any{"match": []string{"domain:openai.com"}, "to": "auto"},
	})
	writeCLReq(103, "tools/call", map[string]any{
		"name":      mcp.ToolRefreshProviders,
		"arguments": map[string]any{},
	})
	writeCLReq(104, "tools/call", map[string]any{
		"name":      mcp.ToolSetMode,
		"arguments": map[string]any{"mode": "rule"},
	})
	writeCLReq(105, "tools/call", map[string]any{
		"name":      mcp.ToolSelectOutbound,
		"arguments": map[string]any{"target": "hk-auto"},
	})
	writeCLReq(106, "tools/call", map[string]any{
		"name":      mcp.ToolToggleProvider,
		"arguments": map[string]any{"id": "broken", "enabled": false},
	})
	writeCLReq(107, "tools/call", map[string]any{
		"name":      mcp.ToolSetTakeover,
		"arguments": map[string]any{"enabled": true, "method": "system-proxy"},
	})
	writeCLReq(108, "tools/call", map[string]any{
		"name":      mcp.ToolFlushDNSCache,
		"arguments": map[string]any{},
	})
	writeCLReq(109, "tools/call", map[string]any{
		"name":      mcp.ToolCloseConnections,
		"arguments": map[string]any{"all": true},
	})
	writeCLReq(110, "tools/call", map[string]any{
		"name":      mcp.ToolRemoveRoute,
		"arguments": map[string]any{"index": 1},
	})

	var clOut, clErr bytes.Buffer
	if err := mcpSrv.ServeStdio(ctx, &clIn, &clOut, &clErr); err != nil {
		t.Fatalf("ServeStdio (Content-Length): %v", err)
	}

	assertNoCanaries(t, "Content-Length stdout", clOut.Bytes())
	assertNoCanaries(t, "Content-Length stderr", clErr.Bytes())

	if !bytes.HasPrefix(clOut.Bytes(), []byte("Content-Length: ")) {
		t.Fatalf("expected Content-Length framed output, got:\n%s", clOut.String())
	}
	clResps := parseContentLengthResponses(t, clOut.Bytes())
	for _, id := range []int{101, 102, 103, 104, 105, 106, 107, 108, 109, 110} {
		r, ok := clResps[id]
		if !ok {
			t.Fatalf("missing Content-Length response id=%d", id)
		}
		var tr mcp.ToolCallResult
		if err := json.Unmarshal(r.Result, &tr); err != nil {
			t.Fatalf("decode Content-Length tool result id=%d: %v", id, err)
		}
		if tr.IsError {
			t.Fatalf("write tool id=%d failed after MCPAllowWrite=true: %+v", id, tr.Content)
		}
	}
	// Under NoSystemProxy: true, AlignUserSysProxy must NOT fire on the host!
	if alignCallbackCalls != 0 {
		t.Fatalf("AlignUserSysProxy fired %d times while NoSystemProxy==true; want 0", alignCallbackCalls)
	}

	// Verify route addition persisted and preserved top-level user comment in vane.yaml!
	rawYAML, err := svc.GetRawYAML()
	if err != nil {
		t.Fatalf("GetRawYAML: %v", err)
	}
	if !strings.Contains(string(rawYAML), "# 用户手写安全注释") || !strings.Contains(string(rawYAML), "domain:openai.com") {
		t.Fatalf("expected comment preservation and new route in vane.yaml, got:\n%s", string(rawYAML))
	}
}

type parsedRPCResp struct {
	ID     int             `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  json.RawMessage `json:"error"`
}

func parseNDJSONResponses(t *testing.T, raw []byte) map[int]parsedRPCResp {
	t.Helper()
	out := make(map[int]parsedRPCResp)
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var r parsedRPCResp
		if err := json.Unmarshal(line, &r); err != nil {
			t.Fatalf("invalid NDJSON line %q: %v", string(line), err)
		}
		out[r.ID] = r
	}
	return out
}

func parseContentLengthResponses(t *testing.T, raw []byte) map[int]parsedRPCResp {
	t.Helper()
	out := make(map[int]parsedRPCResp)
	br := bufio.NewReader(bytes.NewReader(raw))
	for {
		line, err := br.ReadString('\n')
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("read Content-Length header: %v", err)
		}
		trimmed := strings.TrimRight(line, "\r\n")
		if trimmed == "" {
			continue
		}
		if !strings.HasPrefix(trimmed, "Content-Length:") {
			t.Fatalf("unexpected header %q", trimmed)
		}
		n, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(trimmed, "Content-Length:")))
		if err != nil {
			t.Fatalf("parse Content-Length: %v", err)
		}
		sep, err := br.ReadString('\n')
		if err != nil || strings.TrimRight(sep, "\r\n") != "" {
			t.Fatalf("expected CRLF blank line after Content-Length, got %q (%v)", sep, err)
		}
		body := make([]byte, n)
		if _, err := io.ReadFull(br, body); err != nil {
			t.Fatalf("read Content-Length body: %v", err)
		}
		var r parsedRPCResp
		if err := json.Unmarshal(body, &r); err != nil {
			t.Fatalf("invalid Content-Length JSON %q: %v", string(body), err)
		}
		out[r.ID] = r
	}
	return out
}

func TestFormatToolJSONRedactsAuthorizationAndNestedPeers(t *testing.T) {
	payload := map[string]any{
		"headers": map[string]any{
			"Authorization":       "Bearer CANARY_BEARER_HEADER",
			"Proxy-Authorization": "Basic CANARY_PROXY_AUTH_HEADER",
		},
		"peers": []any{
			map[string]any{
				"pre_shared_key": "CANARY_WG_PSK",
			},
		},
	}
	formatted, err := mcp.FormatToolJSON(payload)
	if err != nil {
		t.Fatalf("FormatToolJSON: %v", err)
	}
	assertNoCanaries(t, "FormatToolJSON", []byte(formatted))
}
