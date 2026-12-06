package routes

import (
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vane-proxy/vane/core/config"
)

// assetsDir is where fetch-core.ps1 put the rule data. The tests that run the
// real engine are skipped when it is missing, so a checkout without the
// downloaded assets still tests everything else.
func assetsDir(t *testing.T) string {
	t.Helper()
	dir := filepath.Join("..", "..", "resources")
	if _, err := os.Stat(filepath.Join(dir, "geo", "geoip.metadb")); err != nil {
		t.Skip("rule data not downloaded; run scripts/fetch-core.ps1")
	}
	return dir
}

// mihomoExe is the engine the integration tests run.
func mihomoExe(t *testing.T) string {
	t.Helper()
	exe := filepath.Join("..", "..", "resources", "bin", "mihomo.exe")
	if _, err := os.Stat(exe); err != nil {
		t.Skip("mihomo.exe not downloaded; run scripts/fetch-core.ps1")
	}
	return exe
}

// baseInput is a compile input with the default config and a work directory.
func baseInput(t *testing.T) CompileInput {
	t.Helper()
	return CompileInput{
		Shared:           config.DefaultShared(),
		Local:            config.NewLocal(),
		AssetsDir:        assetsDir(t),
		WorkDir:          t.TempDir(),
		ControllerAddr:   "127.0.0.1:51321",
		ControllerSecret: "test-secret",
	}
}

// runMihomoTest runs `mihomo -t` on the compiled config and fails on a non-zero
// exit, quoting what the engine said.
func runMihomoTest(t *testing.T, in CompileInput, res *CompileResult) {
	t.Helper()
	exe := mihomoExe(t)
	cfgPath := filepath.Join(in.WorkDir, "config.yaml")
	if err := os.WriteFile(cfgPath, res.ConfigYAML, 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	cmd := exec.Command(exe, "-t", "-d", in.WorkDir, "-f", cfgPath)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("mihomo -t failed: %v\nconfig:\n%s\noutput:\n%s",
			err, res.ConfigYAML, out)
	}
	if !strings.Contains(string(out), "test is successful") {
		t.Fatalf("mihomo -t did not report success:\n%s", out)
	}
}

func TestCompileDefaultConfig(t *testing.T) {
	in := baseInput(t)
	res, err := Compile(in)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}

	if len(res.Groups) != 6 {
		t.Fatalf("want 6 groups, got %d", len(res.Groups))
	}
	if res.Groups[5].ID != config.GroupDefault {
		t.Fatalf("default group is not last: %+v", res.Groups)
	}

	yaml := string(res.ConfigYAML)
	// The catch-all must be present and last.
	if !strings.Contains(yaml, "MATCH,vane-default") {
		t.Fatalf("no catch-all to the default group:\n%s", yaml)
	}
	// Nothing may be fetched at startup.
	if strings.Contains(yaml, "type: http") {
		t.Fatalf("config contains a remote provider:\n%s", yaml)
	}
	if !strings.Contains(yaml, "geodata-mode: false") {
		t.Fatalf("geodata-mode is not disabled")
	}
	if !strings.Contains(yaml, "geo-auto-update: false") {
		t.Fatalf("geo-auto-update is not disabled")
	}
	// Rule providers are local files in the work directory.
	if !strings.Contains(yaml, "path: ./rules/geosite-openai.mrs") {
		t.Fatalf("openai rule provider is not a staged local file:\n%s", yaml)
	}
	if !strings.Contains(yaml, "format: mrs") {
		t.Fatalf("rule providers are not .mrs")
	}

	runMihomoTest(t, in, res)
}

func TestCompileWithNoProvidersStillLoads(t *testing.T) {
	// A fresh install has no providers. Every automatic group must still name an
	// outbound, or mihomo refuses the config.
	in := baseInput(t)
	in.Shared.Providers = nil
	res, err := Compile(in)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	runMihomoTest(t, in, res)
}

func TestCompileRuleProviderForEveryUsedService(t *testing.T) {
	in := baseInput(t)
	res, err := Compile(in)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	yaml := string(res.ConfigYAML)
	// Every service named by a group must appear as a rule provider.
	for _, g := range config.DefaultShared().RouteGroups {
		for _, ref := range g.Services {
			svc, ok := ServiceByID(string(ref))
			if !ok {
				t.Fatalf("default config names unknown service %q", ref)
			}
			for _, asset := range svc.Assets {
				name := ProviderNameFor(asset.File)
				if !strings.Contains(yaml, name+":") {
					t.Fatalf("rule provider %q missing for service %q:\n%s", name, ref, yaml)
				}
			}
		}
	}
}

func TestCompileWithYAMLProvider(t *testing.T) {
	in := baseInput(t)
	provDir := filepath.Join(in.WorkDir, "providers")
	if err := os.MkdirAll(provDir, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	// A complete Clash config as the provider file.
	body := `proxies:
  - name: HK-01
    type: ss
    server: 192.0.2.10
    port: 443
    cipher: aes-128-gcm
    password: secret
  - name: JP-01
    type: ss
    server: 192.0.2.11
    port: 443
    cipher: aes-128-gcm
    password: secret
`
	if err := os.WriteFile(filepath.Join(provDir, "p-a1b2.yaml"), []byte(body), 0o600); err != nil {
		t.Fatalf("write provider: %v", err)
	}

	in.Shared.Providers = []config.ProviderSpec{{
		ID: "a1b2", Name: "test", Kind: config.ProviderSubscription,
		FileName: "p-a1b2.yaml", Enabled: true, Suffix: " · a1b2",
	}}
	res, err := Compile(in)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	yaml := string(res.ConfigYAML)
	if !strings.Contains(yaml, "p-a1b2:") {
		t.Fatalf("provider block missing:\n%s", yaml)
	}
	if !strings.Contains(yaml, "additional-suffix") {
		t.Fatalf("provider suffix not applied:\n%s", yaml)
	}
	runMihomoTest(t, in, res)
}

func TestCompileWithLinkListProvider(t *testing.T) {
	in := baseInput(t)
	provDir := filepath.Join(in.WorkDir, "providers")
	if err := os.MkdirAll(provDir, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	// A base64 link list, which is what WrapLinks writes for pasted nodes. One
	// real, minimal Shadowsocks link so mihomo's own converter has work to do.
	link := "ss://YWVzLTEyOC1nY206c2VjcmV0@192.0.2.12:443#HK-02"
	encoded := base64.StdEncoding.EncodeToString([]byte(link + "\n"))
	if err := os.WriteFile(filepath.Join(provDir, "p-c3d4.yaml"), []byte(encoded), 0o600); err != nil {
		t.Fatalf("write provider: %v", err)
	}

	in.Shared.Providers = []config.ProviderSpec{{
		ID: "c3d4", Name: "pasted", Kind: config.ProviderInline,
		FileName: "p-c3d4.yaml", Enabled: true, Suffix: " · c3d4",
	}}
	res, err := Compile(in)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	runMihomoTest(t, in, res)
}

func TestCompileLockedGroupFallsBackToReject(t *testing.T) {
	in := baseInput(t)
	// Lock AI, and take over through TUN so the lock can actually be kept.
	in.Shared.RouteGroups[1].Locked = true
	in.Local.TakeoverEnabled = true
	in.Local.TakeoverMethod = config.TakeoverTUN

	res, err := Compile(in)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	if !res.LockEffective {
		t.Fatalf("a TUN lock should be effective; warning: %q", res.LockWarning)
	}
	if res.LockWarning != "" {
		t.Fatalf("an effective lock must not warn: %q", res.LockWarning)
	}
	if !res.Groups[1].LockEffective {
		t.Fatal("the AI group's lock is not reported effective")
	}
	yaml := string(res.ConfigYAML)
	if !strings.Contains(yaml, "empty-fallback: REJECT") {
		t.Fatalf("a locked group must not fall back to DIRECT:\n%s", yaml)
	}
	// TUN's strict route is what stops DNS from slipping around the tunnel.
	if !strings.Contains(yaml, "strict-route: true") {
		t.Fatalf("TUN did not enable strict-route")
	}
	runMihomoTest(t, in, res)
}

func TestCompileLockUnderSystemProxyIsNotEffective(t *testing.T) {
	in := baseInput(t)
	in.Shared.RouteGroups[1].Locked = true
	// Default local config: system proxy, not taken over.
	res, err := Compile(in)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	if res.LockEffective {
		t.Fatal("a lock cannot be effective under a system proxy")
	}
	if res.LockWarning == "" {
		t.Fatal("an unenforceable lock must carry a warning")
	}
	if res.Groups[1].LockEffective {
		t.Fatal("the AI group's lock is reported effective under a system proxy")
	}
	// The lock is still written, so turning TUN on starts enforcing it.
	if !strings.Contains(string(res.ConfigYAML), "empty-fallback: REJECT") {
		t.Fatal("the lock should still be written into the config")
	}
}

func TestCompileImportedRouting(t *testing.T) {
	in := baseInput(t)
	provDir := filepath.Join(in.WorkDir, "providers")
	if err := os.MkdirAll(provDir, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	body := `proxies:
  - name: HK-01
    type: ss
    server: 192.0.2.10
    port: 443
    cipher: aes-128-gcm
    password: secret
proxy-groups:
  - name: Proxy
    type: select
    proxies:
      - HK-01
      - DIRECT
rules:
  - MATCH,Proxy
`
	if err := os.WriteFile(filepath.Join(provDir, "p-e5f6.yaml"), []byte(body), 0o600); err != nil {
		t.Fatalf("write provider: %v", err)
	}
	in.Shared.Providers = []config.ProviderSpec{{
		ID: "e5f6", Name: "full config", Kind: config.ProviderSubscription,
		FileName: "p-e5f6.yaml", Enabled: true, HasImportedRouting: true,
	}}
	in.Shared.ImportedRoutingProviderID = "e5f6"

	res, err := Compile(in)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	if res.ImportedRouting != "e5f6" {
		t.Fatalf("imported routing not reported: %q (warnings: %v)", res.ImportedRouting, res.Warnings)
	}
	yaml := string(res.ConfigYAML)
	if !strings.Contains(yaml, "MATCH,Proxy") {
		t.Fatalf("the config's own rules are not in use:\n%s", yaml)
	}
	if strings.Contains(yaml, "vane-ai") {
		t.Fatalf("Vane's own routing was not paused:\n%s", yaml)
	}
	// Vane's ports and controller must still be its own.
	if !strings.Contains(yaml, "external-controller: 127.0.0.1:51321") {
		t.Fatalf("the controller address was not Vane's:\n%s", yaml)
	}
	if !strings.Contains(yaml, "mixed-port: 17890") {
		t.Fatalf("the mixed port was not Vane's:\n%s", yaml)
	}
	runMihomoTest(t, in, res)
}

func TestCompileImportedRoutingWithoutContentFallsBack(t *testing.T) {
	in := baseInput(t)
	in.Shared.Providers = []config.ProviderSpec{{
		ID: "e5f6", Name: "empty", Kind: config.ProviderSubscription, Enabled: true,
	}}
	// Asks for routing that has no file behind it.
	in.Shared.ImportedRoutingProviderID = "e5f6"

	res, err := Compile(in)
	if err != nil {
		t.Fatalf("Compile should not fail: %v", err)
	}
	if res.ImportedRouting != "" {
		t.Fatal("imported routing was used without a file")
	}
	if !strings.Contains(string(res.ConfigYAML), "Vane 的路由") &&
		!strings.Contains(string(res.ConfigYAML), "vane-ai") {
		t.Fatalf("did not fall back to Vane's routing:\n%s", res.ConfigYAML)
	}
	if len(res.Warnings) == 0 {
		t.Fatalf("a failed import must be reported as a warning; imported=%q", res.ImportedRouting)
	}
	runMihomoTest(t, in, res)
}

func TestCompileUserRulesComeBeforeServices(t *testing.T) {
	in := baseInput(t)
	in.Shared.RouteGroups[1].Rules = []config.UserRule{
		{ID: "r1", Text: "DOMAIN,my.example.com", Type: "DOMAIN", Value: "my.example.com"},
	}
	res, err := Compile(in)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	yaml := string(res.ConfigYAML)
	userAt := strings.Index(yaml, "DOMAIN,my.example.com,vane-ai")
	svcAt := strings.Index(yaml, "RULE-SET,geosite-openai,vane-ai")
	if userAt < 0 || svcAt < 0 {
		t.Fatalf("rules missing:\n%s", yaml)
	}
	if userAt > svcAt {
		t.Fatal("the user's rule is written after the service's, so it can never match")
	}
}

func TestCompileOrderIsPriority(t *testing.T) {
	in := baseInput(t)
	res, err := Compile(in)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	yaml := string(res.ConfigYAML)
	// The default config's order is block, ai, streaming, dev, direct. A reject
	// group's rules target REJECT rather than a name of their own, so its order
	// is checked by the target of the first service rule it contributes.
	order := []string{"REJECT", "vane-ai", "vane-streaming", "vane-dev", "DIRECT"}
	last := -1
	for _, target := range order {
		idx := strings.Index(yaml, "RULE-SET,")
		_ = idx
		at := strings.Index(yaml, ","+target)
		if at < 0 {
			t.Fatalf("%s not found in rules:\n%s", target, yaml)
		}
		if at < last {
			t.Fatalf("%s is out of priority order:\n%s", target, yaml)
		}
		last = at
	}
}

func TestCompileAppRulesGoFirst(t *testing.T) {
	in := baseInput(t)
	in.Local.AppRules = []config.AppRule{{GroupID: config.GroupDev, Process: "chrome.exe"}}
	res, err := Compile(in)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	yaml := string(res.ConfigYAML)
	line := "PROCESS-NAME,chrome.exe,vane-dev"
	if !strings.Contains(yaml, line) {
		t.Fatalf("per-app rule missing:\n%s", yaml)
	}
	idx := strings.Index(yaml, line)
	firstRule := strings.Index(yaml, "RULE-SET,")
	if firstRule >= 0 && idx > firstRule {
		t.Fatal("the per-app rule is not before the service rules")
	}
	runMihomoTest(t, in, res)
}

func TestCompileMissingAssetIsAnError(t *testing.T) {
	in := baseInput(t)
	in.AssetsDir = t.TempDir() // empty
	if _, err := Compile(in); err == nil {
		t.Fatal("a missing rule asset was accepted")
	}
}

func TestCompileStagedAssetsExist(t *testing.T) {
	in := baseInput(t)
	res, err := Compile(in)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	for _, name := range res.StagedAssets {
		path := filepath.Join(in.WorkDir, "rules", name)
		if name == "geoip.metadb" {
			path = filepath.Join(in.WorkDir, "geoip.metadb")
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("staged asset %s missing: %v", name, err)
		}
		if info.Size() == 0 {
			t.Fatalf("staged asset %s is empty", name)
		}
	}
}

func TestCompileChainedDialerProxyAndProbeListeners(t *testing.T) {
	in := baseInput(t)
	in.ProbePorts = []int{17911, 17912}
	provDir := filepath.Join(in.WorkDir, "providers")
	if err := os.MkdirAll(provDir, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	relayYAML := `proxies:
  - { name: Relay-HK, type: ss, server: 192.0.2.10, port: 443, cipher: aes-128-gcm, password: secret }
`
	landingYAML := `proxies:
  - { name: Clean-US, type: ss, server: 192.0.2.11, port: 443, cipher: aes-128-gcm, password: secret }
`
	if err := os.WriteFile(filepath.Join(provDir, "p-relay.yaml"), []byte(relayYAML), 0o600); err != nil {
		t.Fatalf("write relay: %v", err)
	}
	if err := os.WriteFile(filepath.Join(provDir, "p-land.yaml"), []byte(landingYAML), 0o600); err != nil {
		t.Fatalf("write landing: %v", err)
	}

	in.Shared.Providers = []config.ProviderSpec{
		{
			ID: "p-relay", Name: "Relay", Kind: config.ProviderSubscription,
			FileName: "p-relay.yaml", Enabled: true,
		},
		{
			ID: "p-land", Name: "Landing", Kind: config.ProviderFile,
			FileName: "p-land.yaml", Enabled: true, Suffix: " · land",
			DialerProxy: "group:default",
		},
	}

	res, err := Compile(in)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	yaml := string(res.ConfigYAML)
	if !strings.Contains(yaml, "dialer-proxy: vane-default") {
		t.Fatalf("expected dialer-proxy: vane-default in compiled config:\n%s", yaml)
	}
	if !strings.Contains(yaml, "additional-suffix: ' · land'") && !strings.Contains(yaml, "additional-suffix: \" · land\"") && !strings.Contains(yaml, "additional-suffix:  · land") {
		t.Fatalf("expected additional-suffix preserved alongside dialer-proxy:\n%s", yaml)
	}
	if !strings.Contains(yaml, "vane-probe-sel-0") || !strings.Contains(yaml, "vane-probe-0") {
		t.Fatalf("expected probe listeners in compiled config:\n%s", yaml)
	}
	runMihomoTest(t, in, res)
}

func TestCompilePolicyFixedWithProviderNodePassesMihomo(t *testing.T) {
	in := baseInput(t)
	provDir := filepath.Join(in.WorkDir, "providers")
	if err := os.MkdirAll(provDir, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	body := `proxies:
  - name: HK-01
    type: ss
    server: 192.0.2.10
    port: 443
    cipher: aes-128-gcm
    password: secret
`
	if err := os.WriteFile(filepath.Join(provDir, "p-a1b2.yaml"), []byte(body), 0o600); err != nil {
		t.Fatalf("write provider: %v", err)
	}
	in.Shared.Providers = []config.ProviderSpec{{
		ID: "a1b2", Name: "test", Kind: config.ProviderSubscription,
		FileName: "p-a1b2.yaml", Enabled: true, Suffix: " · a1b2",
	}}
	for i := range in.Shared.RouteGroups {
		if in.Shared.RouteGroups[i].ID == config.GroupAI {
			in.Shared.RouteGroups[i].Policy = config.PolicyFixed
		}
	}
	in.PinnedNode = map[string]string{config.GroupAI: "HK-01 · a1b2"}

	res, err := Compile(in)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	yaml := string(res.ConfigYAML)
	if !strings.Contains(yaml, "name: vane-ai-auto") || !strings.Contains(yaml, "name: vane-ai-fallback") {
		t.Fatalf("expected auto and fallback groups even under PolicyFixed:\n%s", yaml)
	}
	runMihomoTest(t, in, res)
}

