package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/vane-proxy/vane/core/app"
	"github.com/vane-proxy/vane/core/buildinfo"
	"github.com/vane-proxy/vane/core/compiler"
	"github.com/vane-proxy/vane/core/ipc"
	vanesync "github.com/vane-proxy/vane/core/sync"
	"github.com/vane-proxy/vane/core/sysproxy"
)

func randomCLITestPipe(t *testing.T) string {
	t.Helper()
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatalf("rand: %v", err)
	}
	return fmt.Sprintf(`\\.\pipe\vane-cli-test-%s`, hex.EncodeToString(b[:]))
}

func freeCLITestPort(t *testing.T) uint16 {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	p := uint16(ln.Addr().(*net.TCPAddr).Port)
	_ = ln.Close()
	return p
}

func cliAssetsDir(t *testing.T) string {
	t.Helper()
	abs, err := filepath.Abs(filepath.Join("..", "..", "resources"))
	if err != nil {
		t.Fatalf("resolve resources: %v", err)
	}
	return abs
}

func TestCLIEndToEndCommandsAndMigrateV1(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	assetsDir := cliAssetsDir(t)
	pipeName := randomCLITestPipe(t)
	mixedPort := freeCLITestPort(t)

	subSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(strings.Join([]string{
			"ss://YWVzLTEyOC1nY206cGFzc3dvcmQ=@1.1.1.1:8388#HK-01",
			"ss://YWVzLTEyOC1nY206cGFzc3dvcmQ=@1.1.1.2:8388#US-01",
		}, "\n")))
	}))
	defer subSrv.Close()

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
		SecretBox:     vanesync.NewMemorySecretBox(),
		ListenAddr:    "127.0.0.1",
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	ipcSrv, err := ipc.NewServer(svc, ipc.ServerOptions{PipeName: pipeName})
	if err != nil {
		t.Fatalf("ipc.NewServer: %v", err)
	}
	ipcSrv.Start()
	defer ipcSrv.Close()

	execCLI := func(args ...string) (string, string) {
		t.Helper()
		var outBuf, errBuf bytes.Buffer
		cli := &CLI{
			Stdout: &outBuf,
			Stderr: &errBuf,
		}
		fullArgs := append([]string{"--pipe", pipeName}, args...)
		code := cli.Run(ctx, fullArgs)
		if code != 0 {
			t.Fatalf("vane %v exited %d; stderr=%s stdout=%s", args, code, errBuf.String(), outBuf.String())
		}
		return outBuf.String(), errBuf.String()
	}

	// 1. status (text and --json)
	statusTxt, _ := execCLI("status")
	if !strings.Contains(statusTxt, "运行中") {
		t.Fatalf("unexpected status output:\n%s", statusTxt)
	}
	statusJSON, _ := execCLI("status", "--json")
	var snap app.SnapshotView
	if err := json.Unmarshal([]byte(statusJSON), &snap); err != nil || !snap.Running {
		t.Fatalf("invalid status --json: err=%v running=%v", err, snap.Running)
	}

	// 2. sub add / refresh / list
	execCLI("sub", "add", "main", subSrv.URL+"/clash?token=CLI_SECRET", "--name", "主力", "--badge", "主力", "--update", "24h")
	execCLI("sub", "refresh", "main")
	subListTxt, _ := execCLI("sub", "list")
	if strings.Contains(subListTxt, "CLI_SECRET") || !strings.Contains(subListTxt, "nodes=2") {
		t.Fatalf("unexpected sub list output:\n%s", subListTxt)
	}

	// 3. switch & select
	execCLI("switch", "global")
	execCLI("switch", "rule")
	execCLI("switch", "on")
	execCLI("switch", "off")
	execCLI("select", "auto", "--group", "proxy")

	// 4. route add / set / list / explain / rm (DefaultYAML starts with explicit_routing and no routes)
	execCLI("route", "add", "domain:internal.mycorp.dev", "suffix:mycorp.dev", "--to", "auto")
	explainOut, _ := execCLI("explain", "api.mycorp.dev", "--json")
	var expRes compiler.ExplainResult
	if err := json.Unmarshal([]byte(explainOut), &expRes); err != nil {
		t.Fatalf("decode explain --json: %v", err)
	}
	if expRes.EffectiveTarget != "auto" {
		t.Fatalf("explain effectiveTarget = %q, want auto", expRes.EffectiveTarget)
	}

	execCLI("route", "set", "0", "main:HK-01")
	explainOut2, _ := execCLI("explain", "internal.mycorp.dev", "--json")
	_ = json.Unmarshal([]byte(explainOut2), &expRes)
	if expRes.EffectiveTarget != "main:HK-01" {
		t.Fatalf("after route set, effectiveTarget = %q, want main:HK-01", expRes.EffectiveTarget)
	}
	execCLI("route", "rm", "0")

	// 4b. route list with exclude & `vane route inspect <index> [query]`
	ipcCli := ipc.NewClient(pipeName)
	execCLI("route", "add", "ruleset:ads", "--to", "block")
	if _, err := ipcCli.UpdateRouteRules(ctx, 0, []string{"ruleset:ads"}, []string{"domain:addata.jd.com"}); err != nil {
		t.Fatalf("UpdateRouteRules via IPC: %v", err)
	}
	routeListTxt, _ := execCLI("route", "list")
	if !strings.Contains(routeListTxt, "豁免: domain:addata.jd.com") {
		t.Fatalf("expected `vane route list` to display r.Exclude, got:\n%s", routeListTxt)
	}
	inspectTxt, _ := execCLI("route", "inspect", "0", "addata.jd.com")
	if !strings.Contains(inspectTxt, "excluded") || !strings.Contains(inspectTxt, "豁免条目") {
		t.Fatalf("unexpected `vane route inspect` text output:\n%s", inspectTxt)
	}
	inspectJSON, _ := execCLI("route", "inspect", "0", "dsp-x.jd.com", "--limit", "20", "--json")
	var inspectView compiler.RouteInspectView
	if err := json.Unmarshal([]byte(inspectJSON), &inspectView); err != nil {
		t.Fatalf("decode `vane route inspect --json`: %v", err)
	}
	if inspectView.Probe == nil || inspectView.Probe.Status != "matched" {
		t.Fatalf("expected dsp-x.jd.com probe status=matched, got %+v", inspectView.Probe)
	}

	// 5. dns flush
	flushOut, _ := execCLI("dns", "flush")
	if !strings.Contains(flushOut, "cache.db") {
		t.Fatalf("unexpected dns flush output: %s", flushOut)
	}

	// 6. migrate-v1 preview, --out, and --apply (with .bak verification)
	v1Dir := t.TempDir()
	v1JSON := `{
  "schemaVersion": 1,
  "providers": [
    {
      "id": "airport",
      "name": "老主力",
      "kind": "subscription",
      "url": "https://legacy.airport.test/sub?token=V1_SECRET_TOKEN",
      "enabled": true,
      "updateHours": 24
    }
  ],
  "routeGroups": [
    {
      "id": "ai",
      "action": "proxy",
      "rules": [{"type": "DOMAIN-SUFFIX", "value": "openai.com"}]
    }
  ]
}`
	if err := os.WriteFile(filepath.Join(v1Dir, "shared.json"), []byte(v1JSON), 0o600); err != nil {
		t.Fatalf("write shared.json: %v", err)
	}

	previewTxt, _ := execCLI("migrate-v1", "--from", v1Dir)
	if strings.Contains(previewTxt, "V1_SECRET_TOKEN") {
		t.Fatalf("migrate-v1 stdout preview leaked raw token:\n%s", previewTxt)
	}

	exportedPath := filepath.Join(t.TempDir(), "exported-vane.yaml")
	execCLI("migrate-v1", "--from", v1Dir, "--out", exportedPath)
	if _, err := os.Stat(exportedPath); err != nil {
		t.Fatalf("expected exported vane.yaml at %s: %v", exportedPath, err)
	}

	execCLI("migrate-v1", "--from", v1Dir, "--apply")
	if _, err := os.Stat(filepath.Join(dataDir, "vane.yaml.bak")); err != nil {
		t.Fatalf("expected vane.yaml.bak to be written on migrate-v1 --apply: %v", err)
	}
	afterMigrate := svc.Snapshot()
	if len(afterMigrate.Providers) != 1 || afterMigrate.Providers[0].ID != "airport" {
		t.Fatalf("expected migrated provider 'airport' active on daemon, got: %+v", afterMigrate.Providers)
	}

	// 7. `vane mcp` entrypoint smoke over stdio
	mcpReq := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05"}}` + "\n"
	var mcpOut, mcpErr bytes.Buffer
	mcpCLI := &CLI{
		Stdin:  strings.NewReader(mcpReq),
		Stdout: &mcpOut,
		Stderr: &mcpErr,
	}
	if code := mcpCLI.Run(ctx, []string{"--pipe", pipeName, "mcp"}); code != 0 {
		t.Fatalf("vane mcp exited %d: %s", code, mcpErr.String())
	}
	if !strings.Contains(mcpOut.String(), `"protocolVersion":"2024-11-05"`) {
		t.Fatalf("unexpected vane mcp initialize output: %s", mcpOut.String())
	}
}

func TestCLIUserSessionSysProxySyncWithMockBackend(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	assetsDir := cliAssetsDir(t)
	pipeName := randomCLITestPipe(t)
	mixedPort := freeCLITestPort(t)

	daemonReg := &cliMockRegistry{}
	cliReg := &cliMockRegistry{}

	prof := buildinfo.ResolveProfile(false, dataDir)
	prof.DataDir = dataDir
	prof.PipeName = pipeName
	prof.MixedPort = mixedPort
	prof.NoSystemProxy = false

	svc, err := app.NewService(ctx, app.Options{
		Profile:            prof,
		DataDir:            dataDir,
		AssetsDir:          assetsDir,
		Platform:           compiler.PlatformWindows,
		NoSystemProxy:      false,
		SysProxyBackend:    daemonReg,
		DisableEngineStart: true,
		SecretBox:          vanesync.NewMemorySecretBox(),
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	ipcSrv, err := ipc.NewServer(svc, ipc.ServerOptions{PipeName: pipeName})
	if err != nil {
		t.Fatalf("ipc.NewServer: %v", err)
	}
	ipcSrv.Start()
	defer ipcSrv.Close()

	var outBuf, errBuf bytes.Buffer
	cli := &CLI{
		Stdout:          &outBuf,
		Stderr:          &errBuf,
		SysProxyBackend: cliReg,
	}

	if code := cli.Run(ctx, []string{"--pipe", pipeName, "switch", "sysproxy"}); code != 0 {
		t.Fatalf("switch sysproxy failed: %s", errBuf.String())
	}
	cliReg.mu.Lock()
	if !cliReg.cur.Enabled || cliReg.cur.Server != fmt.Sprintf("127.0.0.1:%d", mixedPort) || cliReg.notifies == 0 {
		cliReg.mu.Unlock()
		t.Fatalf("expected user-session CLI WinINet Apply + NotifyChanged, got cur=%+v notifies=%d", cliReg.cur, cliReg.notifies)
	}
	cliReg.mu.Unlock()

	if code := cli.Run(ctx, []string{"--pipe", pipeName, "switch", "off"}); code != 0 {
		t.Fatalf("switch off failed: %s", errBuf.String())
	}
	cliReg.mu.Lock()
	enabledAfterOff := cliReg.cur.Enabled
	cliReg.mu.Unlock()
	if enabledAfterOff {
		t.Fatal("expected user-session CLI WinINet Disable on `vane switch off`")
	}
}

type cliMockRegistry struct {
	mu       sync.Mutex
	cur      sysproxy.ProxySetting
	notifies int
}

func (m *cliMockRegistry) Supported() bool { return true }
func (m *cliMockRegistry) ReadCurrentUser() (sysproxy.ProxySetting, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cur, nil
}
func (m *cliMockRegistry) WriteCurrentUser(s sysproxy.ProxySetting) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cur = s
	return nil
}
func (m *cliMockRegistry) ReadUserSID(_ string) (sysproxy.ProxySetting, error) {
	return sysproxy.ProxySetting{}, nil
}
func (m *cliMockRegistry) WriteUserSID(_ string, _ sysproxy.ProxySetting) error {
	return nil
}
func (m *cliMockRegistry) NotifyChanged() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.notifies++
	return nil
}
