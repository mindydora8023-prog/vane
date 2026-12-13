package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vane-proxy/vane/core/buildinfo"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/ipc"
	"github.com/vane-proxy/vane/core/sysproxy"
)

func TestBuildServiceCommandLineAndInstallPlanValidation(t *testing.T) {
	const validSID = "S-1-5-21-100000001-200000002-300000003-1001"
	exePath := filepath.Join(`C:\Program Files\Vane`, "vaned.exe")
	dataDir := filepath.Join(`C:\Users\alice\AppData\Local`, "Vane")
	assetsDir := filepath.Join(`C:\Program Files\Vane`, "resources")

	cmdLine, err := BuildServiceCommandLine(exePath, validSID, dataDir, assetsDir)
	if err != nil {
		t.Fatalf("BuildServiceCommandLine failed: %v", err)
	}
	want := `"C:\Program Files\Vane\vaned.exe" run --user-sid "S-1-5-21-100000001-200000002-300000003-1001" --data-dir "C:\Users\alice\AppData\Local\Vane" --assets-dir "C:\Program Files\Vane\resources"`
	if cmdLine != want {
		t.Fatalf("BuildServiceCommandLine =\n  %s\nwant:\n  %s", cmdLine, want)
	}

	// Reject S-1-5-18 (LocalSystem).
	if _, err := BuildServiceCommandLine(exePath, "S-1-5-18", dataDir, assetsDir); err == nil {
		t.Fatal("expected BuildServiceCommandLine to reject LocalSystem SID S-1-5-18")
	}

	// Reject SDDL or argument injection SIDs.
	for _, badSID := range []string{
		"",
		`S-1-5-21-1-2" --no-system-proxy`,
		`S-1-5-21-1-2)(A;;GA;;;WD`,
		` S-1-5-21-1-2`,
	} {
		if _, err := BuildServiceCommandLine(exePath, badSID, dataDir, ""); err == nil {
			t.Fatalf("expected BuildServiceCommandLine to reject SID %q", badSID)
		}
	}

	// Reject relative --data-dir and relative exePath.
	if _, err := BuildServiceCommandLine(exePath, validSID, `.\VaneData`, ""); err == nil {
		t.Fatal("expected BuildServiceCommandLine to reject relative --data-dir")
	}
	if _, err := BuildServiceCommandLine(`vaned.exe`, validSID, dataDir, ""); err == nil {
		t.Fatal("expected BuildServiceCommandLine to reject relative executable path")
	}

	// Verify PrepareInstallPlan rejects implicit S-1-5-18 when --user-sid is omitted.
	_, err = PrepareInstallPlan(InstallInput{
		ExePath:      exePath,
		DataDir:      dataDir,
		CurrentSIDFunc: func() (string, error) { return "S-1-5-18", nil },
	})
	if err == nil || !strings.Contains(err.Error(), "S-1-5-18") {
		t.Fatalf("expected PrepareInstallPlan to reject implicit LocalSystem token, got: %v", err)
	}

	// Verify PrepareInstallPlan + ExecuteInstall against mock ACLSetter and mock SCMBackend.
	tmpRoot := t.TempDir()
	plan, err := PrepareInstallPlan(InstallInput{
		ExePath:        exePath,
		DataDir:        filepath.Join(tmpRoot, "VaneData"),
		AssetsDir:      assetsDir,
		CurrentSIDFunc: func() (string, error) { return validSID, nil },
	})
	if err != nil {
		t.Fatalf("PrepareInstallPlan failed: %v", err)
	}
	if plan.ServiceName != buildinfo.ProdServiceName || plan.ServiceName == "VaneService" {
		t.Fatalf("ServiceName = %q, want %q (must never collide with v1 VaneService)", plan.ServiceName, buildinfo.ProdServiceName)
	}

	aclMock := &mockACLSetter{}
	scmMock := &mockSCMBackend{}
	if err := ExecuteInstall(plan, aclMock, scmMock); err != nil {
		t.Fatalf("ExecuteInstall failed: %v", err)
	}
	if aclMock.dir != plan.DataDir || !strings.Contains(aclMock.sddl, validSID) {
		t.Fatalf("ACL not locked properly: dir=%q sddl=%q", aclMock.dir, aclMock.sddl)
	}
	if !scmMock.installed || scmMock.lastPlan.CommandLine != plan.CommandLine {
		t.Fatalf("SCM install plan mismatch: %+v", scmMock.lastPlan)
	}
}

func TestSession0RunDaemonTargetsUserSIDHiveAndCleansUpOnShutdown(t *testing.T) {
	const targetSID = "S-1-5-21-987654321-123456789-111222333-1001"
	dataDir := t.TempDir()
	assetsDir, err := filepath.Abs(filepath.Join("..", "..", "resources"))
	if err != nil {
		t.Fatalf("resolve resources: %v", err)
	}

	var randBytes [8]byte
	_, _ = rand.Read(randBytes[:])
	pipeName := fmt.Sprintf(`\\.\pipe\vane-vaned-test-%s`, hex.EncodeToString(randBytes[:]))

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen 127.0.0.1:0: %v", err)
	}
	port := uint16(ln.Addr().(*net.TCPAddr).Port)
	_ = ln.Close()

	// Use current user SID for the real Windows Named Pipe ACL so this non-elevated
	// test process can connect, while verifying HKEY_USERS\<curSID> routing & cleanup
	// through an in-memory mock RegistryBackend (never touching the real registry!).
	curSID, err := ipc.CurrentUserSID()
	if err != nil {
		t.Fatalf("CurrentUserSID: %v", err)
	}
	_ = targetSID

	regMock := newMockRegistryBackend()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	prof := buildinfo.ResolveProfile(false, dataDir)
	prof.DataDir = dataDir
	prof.PipeName = pipeName
	prof.MixedPort = port
	prof.NoSystemProxy = false

	doneCh := make(chan error, 1)
	go func() {
		doneCh <- RunDaemon(ctx, DaemonConfig{
			Profile:             prof,
			UserSID:             curSID,
			DataDir:             dataDir,
			AssetsDir:           assetsDir,
			PipeName:            pipeName,
			MixedPort:           port,
			NoSystemProxy:       false,
			WindowsService:      true, // Simulate Session 0 LocalSystem service!
			DisableEngineStart:  true,
			SysProxyBaseBackend: regMock,
		})
	}()

	client := ipc.NewClient(pipeName)
	client.SetDialTimeout(3 * time.Second)

	// Wait for pipe to come online and enable system-proxy takeover.
	var snapErr error
	for attempt := 0; attempt < 20; attempt++ {
		if _, snapErr = client.Snapshot(ctx); snapErr == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if snapErr != nil {
		cancel()
		t.Fatalf("daemon pipe did not come online: %v", snapErr)
	}

	if _, err := client.SetTakeover(ctx, true, config.TakeoverSystemProxy); err != nil {
		cancel()
		t.Fatalf("SetTakeover(system-proxy): %v", err)
	}

	// Session 0 must NEVER write to LocalSystem's (S-1-5-18) HKCU; it must target HKEY_USERS\<curSID>.
	regMock.mu.Lock()
	hkcuWrites := regMock.hkcuWriteCount
	sidSetting := regMock.hku[curSID]
	regMock.mu.Unlock()

	if hkcuWrites != 0 {
		t.Fatalf("Session 0 daemon wrote to LocalSystem HKCU %d times; want 0", hkcuWrites)
	}
	wantServer := fmt.Sprintf("127.0.0.1:%d", port)
	if !sidSetting.Enabled || sidSetting.Server != wantServer {
		t.Fatalf("expected HKEY_USERS\\%s enabled on %s, got %+v", curSID, wantServer, sidSetting)
	}

	// Simulate Windows SCM Stop / Shutdown signal and verify HKEY_USERS\<curSID> proxy is reset to disabled!
	cancel()
	select {
	case derr := <-doneCh:
		if derr != nil {
			t.Fatalf("RunDaemon returned error on shutdown: %v", derr)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("RunDaemon timed out on shutdown")
	}

	regMock.mu.Lock()
	afterStop := regMock.hku[curSID]
	afterHKCU := regMock.hkcuWriteCount
	regMock.mu.Unlock()

	if afterHKCU != 0 {
		t.Fatalf("Session 0 daemon wrote to LocalSystem HKCU during shutdown (%d)", afterHKCU)
	}
	if afterStop.Enabled {
		t.Fatalf("Session 0 shutdown left dead proxy enabled in HKEY_USERS\\%s: %+v", curSID, afterStop)
	}
}

type mockACLSetter struct {
	dir  string
	sddl string
}

func (m *mockACLSetter) LockDir(dir, sddl string) error {
	if _, err := os.Stat(dir); err != nil {
		return err
	}
	m.dir = dir
	m.sddl = sddl
	return nil
}

type mockSCMBackend struct {
	installed bool
	lastPlan  InstallPlan
}

func (m *mockSCMBackend) Install(plan InstallPlan) error {
	m.installed = true
	m.lastPlan = plan
	return nil
}

func (m *mockSCMBackend) Uninstall(_ string) error {
	m.installed = false
	return nil
}

type mockRegistryBackend struct {
	mu             sync.Mutex
	hkcu           sysproxy.ProxySetting
	hkcuWriteCount int
	hku            map[string]sysproxy.ProxySetting
	notifyCount    int
}

func newMockRegistryBackend() *mockRegistryBackend {
	return &mockRegistryBackend{
		hku: make(map[string]sysproxy.ProxySetting),
	}
}

func (m *mockRegistryBackend) Supported() bool { return true }

func (m *mockRegistryBackend) ReadCurrentUser() (sysproxy.ProxySetting, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.hkcu, nil
}

func (m *mockRegistryBackend) WriteCurrentUser(s sysproxy.ProxySetting) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.hkcu = s
	m.hkcuWriteCount++
	return nil
}

func (m *mockRegistryBackend) ReadUserSID(sid string) (sysproxy.ProxySetting, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.hku[sid]
	if !ok {
		return sysproxy.ProxySetting{}, nil
	}
	return s, nil
}

func (m *mockRegistryBackend) WriteUserSID(sid string, s sysproxy.ProxySetting) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.hku[sid] = s
	return nil
}

func (m *mockRegistryBackend) NotifyChanged() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.notifyCount++
	return nil
}

type mockLegacyController struct {
	exists       bool
	running      bool
	stopCalls    int
	disableCalls int
	waitedPort   string
}

func (m *mockLegacyController) Exists(name string) (bool, error) {
	if name != LegacyV1ServiceName {
		return false, fmt.Errorf("unexpected legacy service name %q", name)
	}
	return m.exists, nil
}

func (m *mockLegacyController) StopIfRunning(_ string, _ time.Duration) (bool, error) {
	m.stopCalls++
	if !m.running {
		return false, nil
	}
	m.running = false
	return true, nil
}

func (m *mockLegacyController) DisableStart(_ string) error {
	m.disableCalls++
	return nil
}

func (m *mockLegacyController) WaitPortReleased(addr string, _ time.Duration) {
	m.waitedPort = addr
}

func TestRetireLegacyV1ServiceCutover(t *testing.T) {
	prodPlan := InstallPlan{ServiceName: buildinfo.ProdServiceName}
	devPlan := InstallPlan{ServiceName: buildinfo.DevServiceName}

	// 1. --dev service name MUST NEVER touch legacy VaneService!
	devCtrl := &mockLegacyController{exists: true, running: true}
	if err := RetireLegacyV1Service(devPlan, devCtrl); err != nil {
		t.Fatalf("RetireLegacyV1Service(--dev) failed: %v", err)
	}
	if devCtrl.stopCalls != 0 || devCtrl.disableCalls != 0 || !devCtrl.running {
		t.Fatalf("--dev install must never touch legacy VaneService: %+v", devCtrl)
	}

	// 2. Production VaneServiceV2 when VaneService is running: stop, disable, and wait for 127.0.0.1:17890 release.
	prodRunning := &mockLegacyController{exists: true, running: true}
	if err := RetireLegacyV1Service(prodPlan, prodRunning); err != nil {
		t.Fatalf("RetireLegacyV1Service(prod running) failed: %v", err)
	}
	wantAddr := fmt.Sprintf("127.0.0.1:%d", buildinfo.ProdMixedPort)
	if prodRunning.stopCalls != 1 || prodRunning.disableCalls != 1 || prodRunning.waitedPort != wantAddr {
		t.Fatalf("unexpected prod running retirement actions: %+v", prodRunning)
	}

	// 3. Production VaneServiceV2 when VaneService is already stopped: disable start without unnecessary port wait.
	prodStopped := &mockLegacyController{exists: true, running: false}
	if err := RetireLegacyV1Service(prodPlan, prodStopped); err != nil {
		t.Fatalf("RetireLegacyV1Service(prod stopped) failed: %v", err)
	}
	if prodStopped.stopCalls != 1 || prodStopped.disableCalls != 1 || prodStopped.waitedPort != "" {
		t.Fatalf("unexpected prod stopped retirement actions: %+v", prodStopped)
	}

	// 4. Production VaneServiceV2 when VaneService is not installed: clean no-op.
	prodAbsent := &mockLegacyController{exists: false}
	if err := RetireLegacyV1Service(prodPlan, prodAbsent); err != nil {
		t.Fatalf("RetireLegacyV1Service(prod absent) failed: %v", err)
	}
	if prodAbsent.stopCalls != 0 || prodAbsent.disableCalls != 0 {
		t.Fatalf("expected no stop/disable calls when VaneService is absent: %+v", prodAbsent)
	}
}
