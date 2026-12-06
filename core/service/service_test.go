package service

// Every test here is pure. The supervisor's driver is a fake, the caller watcher is a
// channel, and the SCM backend is a mock that records calls instead of making them.
//
// That is not tidiness: the real versions need administrator rights and change the
// machine's service database, routing table or TUN devices. A test suite that ran them
// would either fail on a normal account or, far worse, succeed.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vane-proxy/vane/core/engine"
)

// --- SDDL -------------------------------------------------------------------

func TestBuildPipeSDDLGrantsTheUserAndNobodyElse(t *testing.T) {
	sddl, err := BuildPipeSDDL("S-1-5-21-111-222-333-1001")
	if err != nil {
		t.Fatalf("build: %v", err)
	}

	// A protected DACL cannot be widened by inheritance, which is the point of D:P.
	if !strings.HasPrefix(sddl, "D:P") {
		t.Errorf("the DACL must be protected, got %q", sddl)
	}
	for _, want := range []string{"(A;;GA;;;SY)", "(A;;GA;;;BA)", "(A;;GRGW;;;S-1-5-21-111-222-333-1001)"} {
		if !strings.Contains(sddl, want) {
			t.Errorf("the descriptor is missing %q: %s", want, sddl)
		}
	}
	// The absences are the security property. Everyone and Authenticated Users are the
	// two the default ACL would include.
	for _, refuse := range []string{"WD", "AU", "BU", "S-1-1-0", "S-1-5-11"} {
		if strings.Contains(sddl, refuse) {
			t.Errorf("the descriptor grants %q, which it must not: %s", refuse, sddl)
		}
	}
}

func TestBuildPipeSDDLRefusesBadSIDs(t *testing.T) {
	cases := []string{
		"",                                  // no user
		"S-1-5-21-1-2-3-1001)",              // a stray paren would inject an ACE
		"S-1-5-21-1-2-3-1001)(A;;GA;;;WD",   // the injection itself
		"everyone",                          // a name, not a SID
		"S-1-1-0",                           // a well-known group, not a user SID of this shape
		"S-1-5-",                            // truncated
	}
	for _, sid := range cases {
		if _, err := BuildPipeSDDL(sid); err == nil {
			t.Errorf("BuildPipeSDDL(%q) should have refused", sid)
		}
	}
}

// --- protected binary -------------------------------------------------------

// serviceTree makes a service directory with an engine-shaped file in place.
func serviceTree(t *testing.T) (serviceDir, enginePath string) {
	t.Helper()
	serviceDir = t.TempDir()
	bin := filepath.Join(serviceDir, "resources", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	enginePath = filepath.Join(bin, "mihomo.exe")
	if err := os.WriteFile(enginePath, []byte("not really mihomo"), 0o755); err != nil {
		t.Fatalf("write: %v", err)
	}
	return serviceDir, enginePath
}

func TestValidateProtectedBinaryAcceptsTheEngineInPlace(t *testing.T) {
	serviceDir, enginePath := serviceTree(t)

	got, err := ValidateProtectedBinary(serviceDir, "")
	if err != nil {
		t.Fatalf("the default path should be accepted: %v", err)
	}
	if !strings.EqualFold(got, enginePath) {
		t.Errorf("resolved %q, want %q", got, enginePath)
	}

	if _, err := ValidateProtectedBinary(serviceDir, enginePath); err != nil {
		t.Errorf("an explicit engine path should be accepted: %v", err)
	}
}

func TestValidateProtectedBinaryRefusesEscapes(t *testing.T) {
	serviceDir, _ := serviceTree(t)

	// An executable beside the tree, reachable by a relative path from it.
	outside := filepath.Join(filepath.Dir(serviceDir), "evil.exe")
	if err := os.WriteFile(outside, []byte("evil"), 0o755); err != nil {
		t.Fatalf("write: %v", err)
	}
	defer os.Remove(outside)

	cases := []string{
		outside,
		`..\..\evil.exe`,
		`resources\..\..\evil.exe`,
		`resources\bin-evil\x.exe`,
		`C:\Windows\System32\cmd.exe`,
	}
	for _, candidate := range cases {
		if _, err := ValidateProtectedBinary(serviceDir, candidate); err == nil {
			t.Errorf("ValidateProtectedBinary(%q) should have refused", candidate)
		}
	}
}

func TestValidateProtectedBinaryRefusesANonExecutable(t *testing.T) {
	serviceDir := t.TempDir()
	bin := filepath.Join(serviceDir, "resources", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	script := filepath.Join(bin, "mihomo.bat")
	if err := os.WriteFile(script, []byte("echo hi"), 0o755); err != nil {
		t.Fatalf("write: %v", err)
	}

	if _, err := ValidateProtectedBinary(serviceDir, script); err == nil {
		t.Fatal("a .bat inside the protected folder should still be refused")
	}
}

func TestValidateProtectedBinaryRefusesAMissingEngine(t *testing.T) {
	serviceDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(serviceDir, "resources", "bin"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if _, err := ValidateProtectedBinary(serviceDir, ""); err == nil {
		t.Fatal("a missing engine should be refused, not started later")
	}
}

// --- digest -----------------------------------------------------------------

func TestVerifyBinarySHA256(t *testing.T) {
	_, enginePath := serviceTree(t)
	body, err := os.ReadFile(enginePath)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	sum := sha256.Sum256(body)
	good := hex.EncodeToString(sum[:])

	if digest, err := VerifyBinarySHA256(enginePath, good); err != nil {
		t.Fatalf("a matching digest should be accepted: %v", err)
	} else if digest != good {
		t.Errorf("digest = %q, want %q", digest, good)
	}

	wrong := strings.Repeat("0", 64)
	if _, err := VerifyBinarySHA256(enginePath, wrong); err == nil {
		t.Fatal("a wrong digest must be refused")
	}
	if _, err := VerifyBinarySHA256(enginePath, "short"); err == nil {
		t.Fatal("a digest of the wrong length must be refused")
	}
	if _, err := VerifyBinarySHA256(filepath.Join(t.TempDir(), "absent.exe"), good); err == nil {
		t.Fatal("a missing file must be refused")
	}
}

func TestExpectedEngineSHA256FromManifest(t *testing.T) {
	digest := strings.Repeat("a", 64)
	path := filepath.Join(t.TempDir(), "manifest.json")
	body := `{
	  "mihomoVersion": "v1.19.33",
	  "files": [
	    {"name": "geoip.metadb", "kind": "geoip", "sha256": "` + strings.Repeat("b", 64) + `"},
	    {"name": "mihomo.exe", "kind": "engine", "sha256": "` + digest + `"}
	  ]
	}`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	got, err := ExpectedEngineSHA256FromManifest(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if got != digest {
		t.Errorf("digest = %q, want %q", got, digest)
	}
}

func TestExpectedEngineSHA256RefusesAManifestWithoutAnEngine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "manifest.json")
	body := `{"files": [{"name": "geoip.metadb", "kind": "geoip", "sha256": "` + strings.Repeat("b", 64) + `"}]}`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, err := ExpectedEngineSHA256FromManifest(path); err == nil {
		t.Fatal("a manifest with no engine entry should be refused")
	}
	if _, err := ExpectedEngineSHA256FromManifest(filepath.Join(t.TempDir(), "absent.json")); err == nil {
		t.Fatal("a missing manifest should be refused")
	}
}

// --- install path -----------------------------------------------------------

func TestValidateInstallPath(t *testing.T) {
	// Built from the working directory rather than a literal: a path starting with a
	// separator but no drive letter is not absolute on Windows, and a test that got
	// that wrong would be testing its own fixture.
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	abs := filepath.Join(dir, "vane-service.exe")
	if err := ValidateInstallPath(abs); err != nil {
		t.Errorf("an absolute .exe should be accepted: %v", err)
	}
	for _, bad := range []string{"", `vane-service.exe`, `.\vane-service.exe`, filepath.Join(dir, "vane-service.dll")} {
		if err := ValidateInstallPath(bad); err == nil {
			t.Errorf("ValidateInstallPath(%q) should have refused", bad)
		}
	}
}

// --- supervisor -------------------------------------------------------------

// fakeDriver records what it was asked to do.
type fakeDriver struct {
	mu sync.Mutex
	// starts counts Start calls; configs keeps the bytes of each.
	starts  int
	configs [][]byte
	binary  string
	workDir string
	stopped int
	// startErr makes Start fail, for the refusal tests.
	startErr error
	// running is what Status and Reload assume.
	running bool
}

func (f *fakeDriver) Start(_ context.Context, cfg engine.RunConfig) (engine.RunningInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.startErr != nil {
		return engine.RunningInfo{}, f.startErr
	}
	f.starts++
	f.configs = append(f.configs, cfg.ConfigBytes)
	f.binary = cfg.BinaryPath
	f.workDir = cfg.WorkDir
	f.running = true
	return engine.RunningInfo{
		ControllerEndpoint: "127.0.0.1:4321",
		PID:                4242,
		Mode:               cfg.Mode,
		StartedAt:          time.Now(),
	}, nil
}

func (f *fakeDriver) Reload(_ context.Context, configBytes []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.running {
		return engine.ErrNotRunning
	}
	f.configs = append(f.configs, configBytes)
	return nil
}

func (f *fakeDriver) Stop(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopped++
	f.running = false
	return nil
}

func (f *fakeDriver) Status(context.Context) (engine.DriverStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return engine.DriverStatus{Running: f.running}, nil
}

func (f *fakeDriver) snapshot() (starts, stopped int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.starts, f.stopped
}

// fakeWatcher hands out a channel the test closes to simulate a caller dying.
type fakeWatcher struct {
	mu      sync.Mutex
	watched []uint32
	exited  chan struct{}
	// err is returned instead of a channel, for the "already gone" path.
	err error
}

func newFakeWatcher() *fakeWatcher {
	return &fakeWatcher{exited: make(chan struct{})}
}

func (f *fakeWatcher) WatchExit(pid uint32) (<-chan struct{}, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.watched = append(f.watched, pid)
	if f.err != nil {
		return nil, f.err
	}
	return f.exited, nil
}

func (f *fakeWatcher) watchedPIDs() []uint32 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]uint32{}, f.watched...)
}

// newTestSupervisor builds one over a fake driver and watcher.
func newTestSupervisor(t *testing.T) (*Supervisor, *fakeDriver, *fakeWatcher) {
	t.Helper()
	serviceDir, enginePath := serviceTree(t)
	body, err := os.ReadFile(enginePath)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	sum := sha256.Sum256(body)

	driver := &fakeDriver{}
	watcher := newFakeWatcher()
	svc := NewSupervisor(Config{
		ServiceDir:     serviceDir,
		ExpectedSHA256: hex.EncodeToString(sum[:]),
		Version:        "test",
		Driver:         driver,
		Watcher:        watcher,
		VerifyDigest:   true,
	})
	return svc, driver, watcher
}

func tunStartRequest(pid uint32) Request {
	return Request{
		Op:             OpStart,
		ConfigBytes:    []byte("mixed-port: 17890\n"),
		Mode:           string(engine.ModeTUN),
		CallerPID:      pid,
		ControllerAddr: "127.0.0.1:4321",
	}
}

func TestSupervisorStartsTheEngineAndReportsIt(t *testing.T) {
	svc, driver, watcher := newTestSupervisor(t)

	resp := svc.Handle(context.Background(), tunStartRequest(1234))
	if !resp.OK {
		t.Fatalf("start was refused: %+v", resp)
	}
	if !resp.Running || resp.PID != 4242 || resp.ControllerEndpoint != "127.0.0.1:4321" {
		t.Errorf("response does not describe the engine: %+v", resp)
	}
	if resp.BinarySHA256 == "" {
		t.Error("the response should say which binary was started")
	}

	starts, _ := driver.snapshot()
	if starts != 1 {
		t.Errorf("starts = %d, want 1", starts)
	}
	if pids := watcher.watchedPIDs(); len(pids) != 1 || pids[0] != 1234 {
		t.Errorf("the caller was not watched: %+v", pids)
	}

	status := svc.Handle(context.Background(), Request{Op: OpStatus})
	if !status.OK || !status.Running || status.PID != 4242 {
		t.Errorf("status does not describe the engine: %+v", status)
	}
}

func TestSupervisorRefusesANonTUNMode(t *testing.T) {
	svc, driver, _ := newTestSupervisor(t)

	req := tunStartRequest(1234)
	req.Mode = string(engine.ModeSystemProxy)
	resp := svc.Handle(context.Background(), req)
	if resp.OK {
		t.Fatal("a system-proxy start should be refused: there is no reason to elevate one")
	}
	if starts, _ := driver.snapshot(); starts != 0 {
		t.Errorf("the engine was started anyway: %d starts", starts)
	}
}

func TestSupervisorRefusesAStartWithNoConfig(t *testing.T) {
	svc, _, _ := newTestSupervisor(t)

	req := tunStartRequest(1234)
	req.ConfigBytes = nil
	if resp := svc.Handle(context.Background(), req); resp.OK {
		t.Fatal("a start with no config should be refused")
	}
}

func TestSupervisorRefusesAMismatchedDigest(t *testing.T) {
	svc, driver, _ := newTestSupervisor(t)

	// A different expectation is the shape of a replaced binary.
	svc.cfg.ExpectedSHA256 = strings.Repeat("0", 64)
	if resp := svc.Handle(context.Background(), tunStartRequest(1)); resp.OK {
		t.Fatal("a digest mismatch must refuse the start")
	}
	if starts, _ := driver.snapshot(); starts != 0 {
		t.Error("the engine was started despite the mismatch")
	}
}

func TestSupervisorStopsTheEngineWhenTheCallerDies(t *testing.T) {
	// This is the guarantee that keeps a crashed core from leaving a machine whose
	// traffic goes to a dead port.
	svc, driver, watcher := newTestSupervisor(t)

	if resp := svc.Handle(context.Background(), tunStartRequest(777)); !resp.OK {
		t.Fatalf("start was refused: %+v", resp)
	}

	close(watcher.exited)

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, stopped := driver.snapshot(); stopped > 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the engine was not stopped after its caller exited")
}

func TestSupervisorStopsImmediatelyWhenTheCallerIsAlreadyGone(t *testing.T) {
	svc, _, watcher := newTestSupervisor(t)
	watcher.err = errors.New("process not found")

	resp := svc.Handle(context.Background(), tunStartRequest(999))
	// The start itself succeeded; the engine is stopped right after because there is
	// nobody for it to outlive.
	if !resp.OK {
		t.Fatalf("start was refused: %+v", resp)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		status := svc.Handle(context.Background(), Request{Op: OpStatus})
		if !status.Running {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("an engine whose caller was already gone should have been stopped")
}

func TestSupervisorStopIsIdempotent(t *testing.T) {
	svc, driver, _ := newTestSupervisor(t)

	if resp := svc.Handle(context.Background(), tunStartRequest(1)); !resp.OK {
		t.Fatalf("start was refused: %+v", resp)
	}

	first := svc.Handle(context.Background(), Request{Op: OpStop})
	if !first.OK || first.Running {
		t.Fatalf("stop should succeed and report not running: %+v", first)
	}
	second := svc.Handle(context.Background(), Request{Op: OpStop})
	if !second.OK {
		t.Fatalf("a second stop should not be an error: %+v", second)
	}
	if _, stopped := driver.snapshot(); stopped != 1 {
		t.Errorf("the driver was asked to stop %d times, want 1", stopped)
	}
}

func TestSupervisorReloadRefusesWithoutAnEngine(t *testing.T) {
	svc, _, _ := newTestSupervisor(t)
	resp := svc.Handle(context.Background(), Request{Op: OpReload, ConfigBytes: []byte("x")})
	if resp.OK {
		t.Fatal("a reload with no engine should be refused")
	}
}

func TestSupervisorReloadPassesTheConfig(t *testing.T) {
	svc, driver, _ := newTestSupervisor(t)
	if resp := svc.Handle(context.Background(), tunStartRequest(1)); !resp.OK {
		t.Fatalf("start was refused: %+v", resp)
	}

	if resp := svc.Handle(context.Background(), Request{Op: OpReload, ConfigBytes: []byte("mixed-port: 17891\n")}); !resp.OK {
		t.Fatalf("reload was refused: %+v", resp)
	}
	driver.mu.Lock()
	defer driver.mu.Unlock()
	if len(driver.configs) != 2 {
		t.Fatalf("the driver saw %d configs, want 2", len(driver.configs))
	}
	if !strings.Contains(string(driver.configs[1]), "17891") {
		t.Errorf("the reloaded config was not passed through: %q", driver.configs[1])
	}
}

func TestSupervisorUnknownOperationIsAnswered(t *testing.T) {
	svc, _, _ := newTestSupervisor(t)
	resp := svc.Handle(context.Background(), Request{Op: "rm -rf"})
	if resp.OK || !strings.Contains(resp.Error, "unknown operation") {
		t.Fatalf("an unknown operation should be answered plainly: %+v", resp)
	}
}

// --- service driver ---------------------------------------------------------

// fakeCaller answers from a queue, and records what it was asked.
type fakeCaller struct {
	mu       sync.Mutex
	requests []Request
	response Response
	err      error
}

func (f *fakeCaller) Call(_ context.Context, req Request) (Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, req)
	if f.err != nil {
		return Response{}, f.err
	}
	return f.response, nil
}

func TestServiceDriverSendsTheConfigNotAPath(t *testing.T) {
	// The service chooses the binary; a driver that sent a path would move that choice
	// back to the caller, which is the thing the design forbids.
	caller := &fakeCaller{response: Response{OK: true, Running: true, PID: 9, ControllerEndpoint: "127.0.0.1:1", Mode: "tun"}}
	driver := &ServiceDriver{Caller: caller, Version: "test", callerPID: 55}

	info, err := driver.Start(context.Background(), engine.RunConfig{
		ConfigBytes:      []byte("config"),
		Mode:             engine.ModeTUN,
		BinaryPath:       `C:\somewhere\else\mihomo.exe`,
		ControllerAddr:   "127.0.0.1:1",
		ControllerSecret: "secret",
	})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if info.PID != 9 || info.ControllerEndpoint != "127.0.0.1:1" {
		t.Errorf("info does not describe the engine: %+v", info)
	}

	caller.mu.Lock()
	defer caller.mu.Unlock()
	if len(caller.requests) != 1 {
		t.Fatalf("sent %d requests, want 1", len(caller.requests))
	}
	req := caller.requests[0]
	if req.Op != OpStart {
		t.Errorf("op = %q, want start", req.Op)
	}
	if string(req.ConfigBytes) != "config" {
		t.Errorf("the config was not sent: %q", req.ConfigBytes)
	}
	if req.CallerPID != 55 {
		t.Errorf("callerPid = %d, want 55", req.CallerPID)
	}
	if req.Mode != "tun" {
		t.Errorf("mode = %q, want tun", req.Mode)
	}
}

func TestServiceDriverRefusesANonTUNMode(t *testing.T) {
	caller := &fakeCaller{}
	driver := &ServiceDriver{Caller: caller}

	if _, err := driver.Start(context.Background(), engine.RunConfig{Mode: engine.ModeSystemProxy}); err == nil {
		t.Fatal("the service driver should refuse a system-proxy start before sending it")
	}
	caller.mu.Lock()
	defer caller.mu.Unlock()
	if len(caller.requests) != 0 {
		t.Errorf("a refused start still sent %d requests", len(caller.requests))
	}
}

func TestServiceDriverMapsARefusedReloadToNotRunning(t *testing.T) {
	caller := &fakeCaller{response: Response{OK: false, Running: false, Error: "no engine"}}
	driver := &ServiceDriver{Caller: caller}

	err := driver.Reload(context.Background(), []byte("x"))
	if !errors.Is(err, engine.ErrNotRunning) {
		t.Fatalf("a reload with no engine should be ErrNotRunning, got %v", err)
	}
}

func TestServiceDriverReportsNoServiceWithoutACaller(t *testing.T) {
	driver := &ServiceDriver{}
	if err := driver.Stop(context.Background()); !errors.Is(err, ErrNoService) {
		t.Errorf("Stop with no caller = %v, want ErrNoService", err)
	}
}

func TestPingReportsTheServiceState(t *testing.T) {
	if err := Ping(&fakeCaller{response: Response{OK: true}}); err != nil {
		t.Errorf("a healthy ping should succeed: %v", err)
	}
	if err := Ping(nil); !errors.Is(err, ErrNoService) {
		t.Errorf("Ping(nil) = %v, want ErrNoService", err)
	}
	if err := Ping(&fakeCaller{response: Response{OK: false, Error: "nope"}}); err == nil {
		t.Error("a refused ping should be an error")
	}
}

// --- scm mock ---------------------------------------------------------------

// mockSCM records install and uninstall calls.
type mockSCM struct {
	mu        sync.Mutex
	installed []string
	userSIDs  []string
	removed   int
	status    SCMStatus
	failWith  error
}

func (m *mockSCM) Install(opts InstallOptions) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failWith != nil {
		return m.failWith
	}
	m.installed = append(m.installed, opts.ExePath)
	m.userSIDs = append(m.userSIDs, opts.UserSID)
	return nil
}

func (m *mockSCM) Uninstall() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failWith != nil {
		return m.failWith
	}
	m.removed++
	return nil
}

func (m *mockSCM) Status() (SCMStatus, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.status, nil
}

func TestMockSCMCanBeDrivenWithoutTouchingTheMachine(t *testing.T) {
	// The mock's own test: it exists so the install path has a double, and proving the
	// double behaves keeps the rest of the suite honest.
	backend := &mockSCM{status: SCMStatus{Installed: true, Running: true}}
	exe := filepath.Join(string(filepath.Separator), "Vane", "vane-service.exe")

	if err := backend.Install(InstallOptions{ExePath: exe, Version: "test", UserSID: "S-1-5-21-1-2-3-1001"}); err != nil {
		t.Fatalf("install: %v", err)
	}
	status, _ := backend.Status()
	if !status.Installed || !status.Running {
		t.Errorf("status = %+v", status)
	}
	if err := backend.Uninstall(); err != nil {
		t.Fatalf("uninstall: %v", err)
	}

	backend.mu.Lock()
	defer backend.mu.Unlock()
	if len(backend.installed) != 1 || backend.installed[0] != exe {
		t.Errorf("installed %+v", backend.installed)
	}
	if backend.removed != 1 {
		t.Errorf("removed %d times, want 1", backend.removed)
	}
}

// --- protocol ---------------------------------------------------------------

func TestMessageRoundTrip(t *testing.T) {
	var buffer strings.Builder
	req := Request{Op: OpStart, ConfigBytes: []byte("yaml: true"), CallerPID: 42, Mode: "tun"}
	if err := writeMessage(&buffer, req); err != nil {
		t.Fatalf("write: %v", err)
	}

	var got Request
	if err := readMessage(newReader(strings.NewReader(buffer.String())), &got); err != nil {
		t.Fatalf("read: %v", err)
	}
	if got.Op != req.Op || string(got.ConfigBytes) != string(req.ConfigBytes) || got.CallerPID != 42 {
		t.Errorf("round trip lost data: %+v", got)
	}
}

func TestReadMessageRefusesJunk(t *testing.T) {
	var got Request
	if err := readMessage(newReader(strings.NewReader("not json\n")), &got); err == nil {
		t.Error("junk should be an error")
	}
	if err := readMessage(newReader(strings.NewReader("")), &got); !errors.Is(err, io.EOF) {
		t.Errorf("an empty stream should be EOF, got %v", err)
	}
}

func TestWriteMessageRefusesAnOversizedBody(t *testing.T) {
	var buffer strings.Builder
	huge := Request{Op: OpStart, ConfigBytes: make([]byte, maxMessageBytes+1)}
	if err := writeMessage(&buffer, huge); err == nil {
		t.Error("a body over the limit should be refused")
	}
}

func TestValidOperation(t *testing.T) {
	for _, op := range []Operation{OpPing, OpStart, OpReload, OpStop, OpStatus} {
		if !validOperation(op) {
			t.Errorf("%q should be valid", op)
		}
	}
	for _, op := range []Operation{"", "install", "elevate"} {
		if validOperation(op) {
			t.Errorf("%q should not be valid", op)
		}
	}
}

// TestServeAnswersOverAConnection proves the request loop with an in-memory pair rather
// than a pipe, so it runs on every platform and needs no elevation.
func TestServeAnswersOverAConnection(t *testing.T) {
	server, client := netPipe(t)
	defer client.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	answered := make(chan struct{})
	go func() {
		defer close(answered)
		_ = Serve(ctx, &singleListener{conn: server, closed: make(chan struct{})}, func(_ context.Context, req Request) Response {
			return Response{OK: true, Version: "v:" + string(req.Op)}
		})
	}()

	reader := newReader(client)
	if err := writeMessage(client, Request{Op: OpPing}); err != nil {
		t.Fatalf("write: %v", err)
	}
	var resp Response
	if err := readMessage(reader, &resp); err != nil {
		t.Fatalf("read: %v", err)
	}
	if !resp.OK || resp.Version != "v:ping" {
		t.Fatalf("answer = %+v", resp)
	}

	client.Close()
	cancel()
}

func TestBuildWorkDirSDDLRestrictsToSystemAndAdmins(t *testing.T) {
	sddl := BuildWorkDirSDDL()
	if !strings.HasPrefix(sddl, "D:P") {
		t.Fatalf("work dir SDDL must be protected, got %q", sddl)
	}
	for _, want := range []string{"(A;OICI;GA;;;SY)", "(A;OICI;GA;;;BA)"} {
		if !strings.Contains(sddl, want) {
			t.Errorf("work dir SDDL missing %q: %s", want, sddl)
		}
	}
	for _, forbid := range []string{"BU", "WD", "AU", "IU"} {
		if strings.Contains(sddl, forbid) {
			t.Errorf("work dir SDDL must not grant access to %q: %s", forbid, sddl)
		}
	}
}

func TestSupervisorUsesServiceWorkDirAndStagesAssets(t *testing.T) {
	svc, driver, _ := newTestSupervisor(t)
	callerAssets := t.TempDir()
	for _, dir := range []string{"providers", "rules", "rulesets"} {
		if err := os.MkdirAll(filepath.Join(callerAssets, dir), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
	}
	if err := os.WriteFile(filepath.Join(callerAssets, "geoip.metadb"), []byte("geo"), 0o644); err != nil {
		t.Fatalf("write geoip: %v", err)
	}
	if err := os.WriteFile(filepath.Join(callerAssets, "providers", "p1.yaml"), []byte("v1"), 0o644); err != nil {
		t.Fatalf("write provider: %v", err)
	}
	if err := os.WriteFile(filepath.Join(callerAssets, "rules", "r1.mrs"), []byte("mrs"), 0o644); err != nil {
		t.Fatalf("write rule: %v", err)
	}
	if err := os.WriteFile(filepath.Join(callerAssets, "rulesets", "rs1.txt"), []byte("rs"), 0o644); err != nil {
		t.Fatalf("write ruleset: %v", err)
	}
	// Disallowed executable inside providers must not be staged.
	if err := os.WriteFile(filepath.Join(callerAssets, "providers", "evil.exe"), []byte("mz"), 0o644); err != nil {
		t.Fatalf("write evil.exe: %v", err)
	}

	req := tunStartRequest(1234)
	req.WorkDir = callerAssets
	resp := svc.Handle(context.Background(), req)
	if !resp.OK {
		t.Fatalf("start refused: %+v", resp)
	}

	wantWorkDir, err := ServiceWorkDir(svc.cfg.ServiceDir)
	if err != nil {
		t.Fatalf("ServiceWorkDir: %v", err)
	}
	driver.mu.Lock()
	gotWorkDir := driver.workDir
	driver.mu.Unlock()
	if !strings.EqualFold(gotWorkDir, wantWorkDir) {
		t.Fatalf("driver workDir = %q, want service-owned %q (not caller %q)", gotWorkDir, wantWorkDir, callerAssets)
	}

	if body, err := os.ReadFile(filepath.Join(wantWorkDir, "providers", "p1.yaml")); err != nil || string(body) != "v1" {
		t.Fatalf("staged provider = %q, %v", body, err)
	}
	if _, err := os.Stat(filepath.Join(wantWorkDir, "providers", "evil.exe")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("evil.exe should not have been staged, err=%v", err)
	}

	// Reload refreshes staged assets from the validated source directory.
	if err := os.WriteFile(filepath.Join(callerAssets, "providers", "p1.yaml"), []byte("v2"), 0o644); err != nil {
		t.Fatalf("update provider: %v", err)
	}
	if resp := svc.Handle(context.Background(), Request{Op: OpReload, ConfigBytes: []byte("mixed-port: 17892\n")}); !resp.OK {
		t.Fatalf("reload failed: %+v", resp)
	}
	if body, err := os.ReadFile(filepath.Join(wantWorkDir, "providers", "p1.yaml")); err != nil || string(body) != "v2" {
		t.Fatalf("re-staged provider = %q, %v", body, err)
	}
}

func TestSupervisorRefusesUnsafeWorkDir(t *testing.T) {
	svc, driver, _ := newTestSupervisor(t)
	cases := []string{
		`relative\path`,
		filepath.Join(t.TempDir(), "does-not-exist"),
	}
	if sysRoot := os.Getenv("SystemRoot"); sysRoot != "" {
		cases = append(cases, sysRoot)
	}
	for _, bad := range cases {
		req := tunStartRequest(1234)
		req.WorkDir = bad
		if resp := svc.Handle(context.Background(), req); resp.OK {
			t.Fatalf("unsafe WorkDir %q should have been refused", bad)
		}
	}
	if starts, _ := driver.snapshot(); starts != 0 {
		t.Fatalf("driver started %d times for unsafe WorkDir", starts)
	}
}

func TestServeExitsWhenContextCancelledWhileAccepting(t *testing.T) {
	server, client := netPipe(t)
	defer client.Close()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- Serve(ctx, &singleListener{conn: server, closed: make(chan struct{})}, func(_ context.Context, req Request) Response {
			return Response{OK: true}
		})
	}()

	// Trigger one connection so Serve advances to the second blocking Accept(), then cancel.
	if err := writeMessage(client, Request{Op: OpPing}); err != nil {
		t.Fatalf("write: %v", err)
	}
	var resp Response
	if err := readMessage(newReader(client), &resp); err != nil {
		t.Fatalf("read: %v", err)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Serve returned %v, want nil", err)
		}
	case <-time.After(1 * time.Second):
		t.Fatal("Serve stayed blocked in Accept after context cancellation")
	}
}

// singleListener hands out one connection and then blocks until it is closed, which is
// what an accept loop sees while its only client is still connected.
//
// `closed` is supplied by the caller rather than created lazily: creating it inside
// Accept would race with Close, and `go test -race` would say so.
type singleListener struct {
	conn   Conn
	gave   atomic.Bool
	closed chan struct{}
	once   sync.Once
}

func (l *singleListener) Accept() (Conn, error) {
	if !l.gave.Swap(true) {
		return l.conn, nil
	}
	<-l.closed
	return nil, io.EOF
}

func (l *singleListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}
