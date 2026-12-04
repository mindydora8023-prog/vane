//go:build windows

package engine

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/routes"
)

// engineBinary is the downloaded engine. The tests are skipped when it is not
// there, so a checkout without the assets still tests the rest.
func engineBinary(t *testing.T) string {
	t.Helper()
	exe := filepath.Join("..", "..", "resources", "bin", "mihomo.exe")
	if _, err := os.Stat(exe); err != nil {
		t.Skip("mihomo.exe not downloaded; run scripts/fetch-core.ps1")
	}
	return exe
}

// assetsDir is the downloaded rule data.
func assetsDir(t *testing.T) string {
	t.Helper()
	dir := filepath.Join("..", "..", "resources")
	if _, err := os.Stat(filepath.Join(dir, "geo", "geoip.metadb")); err != nil {
		t.Skip("rule data not downloaded; run scripts/fetch-core.ps1")
	}
	return dir
}

// testRunConfig compiles a real config with an ephemeral controller port and a
// mixed port that is not one of the ports other clients on this machine use.
//
// The work directory is placed beside the test binary rather than in the OS temp
// directory when the orphan helper runs: the helper exits without closing the
// engine's log, so t.TempDir's cleanup would fail on it.
func testRunConfig(t *testing.T) (RunConfig, *routes.CompileResult) {
	t.Helper()

	controllerAddr := os.Getenv("VANE_TEST_CONTROLLER")
	if controllerAddr == "" {
		var err error
		controllerAddr, err = PickFreeLoopbackAddr()
		if err != nil {
			t.Fatalf("pick controller port: %v", err)
		}
	}
	mixedPort := 17890
	if v := os.Getenv("VANE_TEST_MIXED"); v != "" {
		fmt.Sscanf(v, "%d", &mixedPort)
	} else if !portFree(mixedPort) {
		// The developer's own Vane may be running. Pick any free port instead of
		// taking theirs, so a test never steals a live proxy's port.
		addr, err := PickFreeLoopbackAddr()
		if err != nil {
			t.Fatalf("pick mixed port: %v", err)
		}
		fmt.Sscanf(addr[strings.LastIndex(addr, ":")+1:], "%d", &mixedPort)
	}

	workDir := t.TempDir()
	if os.Getenv("VANE_ENGINE_ORPHAN_HELPER") == "1" {
		// The helper exits holding the engine's log file open, so a temp directory
		// that cleans itself up would fail. Use a directory the parent test
		// removes instead.
		var err error
		workDir, err = os.MkdirTemp("", "vane-orphan-")
		if err != nil {
			t.Fatalf("create work dir: %v", err)
		}
	}
	local := config.NewLocal()
	local.MixedPort = mixedPort
	// No takeover: the test must not touch the machine's proxy, and the engine
	// only needs to load its config and answer its controller.
	local.TakeoverEnabled = false

	res, err := routes.Compile(routes.CompileInput{
		Shared:           config.DefaultShared(),
		Local:            local,
		AssetsDir:        assetsDir(t),
		WorkDir:          workDir,
		ControllerAddr:   controllerAddr,
		ControllerSecret: "test-secret-" + strings.ReplaceAll(controllerAddr, ":", "-"),
	})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}

	return RunConfig{
		ConfigBytes:      res.ConfigYAML,
		WorkDir:          workDir,
		ControllerAddr:   controllerAddr,
		ControllerSecret: "test-secret-" + strings.ReplaceAll(controllerAddr, ":", "-"),
		Mode:             ModeSystemProxy,
		BinaryPath:       engineBinary(t),
	}, res
}

// portFree reports whether a port can be listened on.
func portFree(port int) bool {
	l, err := listenLoopback(port)
	if err != nil {
		return false
	}
	l.Close()
	return true
}

// TestProcessDriverLifecycle starts a real engine, reads its proxy table,
// reloads it, stops it, and proves the process is gone.
func TestProcessDriverLifecycle(t *testing.T) {
	cfg, _ := testRunConfig(t)

	driver := NewProcessDriver()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	info, err := driver.Start(ctx, cfg)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if info.PID <= 0 {
		t.Fatalf("no pid: %+v", info)
	}
	pid := info.PID
	t.Cleanup(func() {
		// A failed assertion must not leave an engine running.
		_ = driver.Stop(context.Background())
	})

	if !pidIsRunning(pid) {
		t.Fatalf("engine %d is not running after a successful start", pid)
	}

	// The controller must answer, which is what "the engine is really up" means.
	controller := NewController(info.ControllerEndpoint, info.ControllerSecret)
	version, err := controller.Version(ctx)
	if err != nil {
		t.Fatalf("Version: %v", err)
	}
	if version.Version == "" {
		t.Fatal("the engine reported no version")
	}

	// Vane's own groups must exist in the engine, which proves the compiled
	// config was accepted rather than ignored.
	proxies, err := controller.GetProxies(ctx)
	if err != nil {
		t.Fatalf("GetProxies: %v", err)
	}
	for _, name := range []string{
		routes.OutboundSelector(config.GroupAI),
		routes.OutboundAuto(config.GroupAI),
	} {
		if _, ok := proxies[name]; !ok {
			t.Fatalf("group %q missing from the engine; got %d proxies", name, len(proxies))
		}
	}

	// A reload replaces the config in place. Changing the log level is enough to
	// prove the new bytes were read.
	reloaded := append([]byte{}, cfg.ConfigBytes...)
	reloaded = []byte(strings.Replace(string(reloaded), "log-level: warning", "log-level: info", 1))
	if err := driver.Reload(ctx, reloaded); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	if _, err := controller.Version(ctx); err != nil {
		t.Fatalf("the engine did not survive the reload: %v", err)
	}
	if !pidIsRunning(pid) {
		t.Fatal("the reload restarted the engine instead of reloading it")
	}

	status, err := driver.Status(ctx)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if !status.Running || status.PID != pid {
		t.Fatalf("status: %+v", status)
	}

	if err := driver.Stop(ctx); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if err := driver.Stop(ctx); err != nil {
		t.Fatalf("Stop twice: %v", err)
	}
	if err := driver.Reload(ctx, reloaded); err != ErrNotRunning {
		t.Fatalf("Reload after Stop: want ErrNotRunning, got %v", err)
	}

	// The child must be gone. This is the assertion the whole job-object design
	// exists for.
	waitGone(t, pid, 5*time.Second)
}

// TestProcessDriverKillsEngineWithCore proves the job object does its job: an
// engine whose parent disappears must not survive.
//
// The core is simulated by a short-lived helper process that starts the engine
// and then exits without stopping it. Since the helper holding the job handle
// dies, the engine must die with it.
func TestProcessDriverKillsEngineWithCore(t *testing.T) {
	if os.Getenv("VANE_ENGINE_ORPHAN_HELPER") != "1" {
		t.Skip("helper-only test; run via TestOrphanHelper")
	}
	cfg, _ := testRunConfig(t)
	driver := NewProcessDriver()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	info, err := driver.Start(ctx, cfg)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	// Deliberately no Stop: this process exits holding the job handle, and the
	// engine must go with it.
	fmt.Printf("ORPHAN_PID=%d\nORPHAN_WORKDIR=%s\n", info.PID, cfg.WorkDir)
}

// TestProcessDriverStopLeavesNoEngine is the guard rail's own test: after a
// normal start and stop, nothing named like the engine is left behind by this
// driver.
func TestProcessDriverStopLeavesNoEngine(t *testing.T) {
	cfg, _ := testRunConfig(t)
	driver := NewProcessDriver()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	info, err := driver.Start(ctx, cfg)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := driver.Stop(ctx); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	waitGone(t, info.PID, 5*time.Second)

	status, err := driver.Status(ctx)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if status.Running {
		t.Fatalf("engine still reported running: %+v", status)
	}
}

// TestStartFailureLeavesNoEngine checks that an engine which refuses its config
// does not stay running. A config asking for a TUN device on a machine that
// cannot give one is the realistic case.
func TestStartFailureLeavesNoEngine(t *testing.T) {
	cfg, _ := testRunConfig(t)
	// A TUN block with an impossible stack makes the engine refuse the config.
	cfg.ConfigBytes = []byte(strings.Replace(
		string(cfg.ConfigBytes), "log-level: warning",
		"log-level: warning\ntun:\n  enable: true\n  stack: not-a-stack\n", 1))

	driver := NewProcessDriver()
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()

	info, err := driver.Start(ctx, cfg)
	if err == nil {
		_ = driver.Stop(ctx)
		t.Fatal("an invalid config was accepted")
	}
	if info.PID != 0 {
		t.Fatalf("a failed start returned a pid: %+v", info)
	}
}

// TestProcessDriverSurvivesStartContextCancellation is the regression test for a
// bug that would have been invisible in every other test here.
//
// Start used to build the child with exec.CommandContext, so the engine's lifetime
// was tied to the caller's startup context. vane-core passes a 90-second
// WithTimeout and keeps a reference to nothing else, so the engine ran for exactly
// 90 seconds and then vanished - no exit log, no error, just a proxy port that was
// no longer listening. Cancelling the context here reproduces that in 300
// milliseconds instead of 90 seconds.
func TestProcessDriverSurvivesStartContextCancellation(t *testing.T) {
	cfg, _ := testRunConfig(t)

	driver := NewProcessDriver()
	startCtx, cancelStart := context.WithCancel(context.Background())
	defer cancelStart()

	info, err := driver.Start(startCtx, cfg)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = driver.Stop(context.Background()) })

	// The caller is done with its startup context, as vane-core is once the API is
	// listening. The engine must not notice.
	cancelStart()
	time.Sleep(300 * time.Millisecond)

	if !pidIsRunning(info.PID) {
		t.Fatalf("engine %d died when the start context was cancelled", info.PID)
	}
	controller := NewController(info.ControllerEndpoint, info.ControllerSecret)
	if _, err := controller.Version(context.Background()); err != nil {
		t.Fatalf("the engine stopped answering after the start context was cancelled: %v", err)
	}
}

// waitGone fails unless the process is gone within the timeout.
func waitGone(t *testing.T, pid int, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if !pidIsRunning(pid) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("engine process %d is still running after %s", pid, timeout)
}

var _ = exec.Command
