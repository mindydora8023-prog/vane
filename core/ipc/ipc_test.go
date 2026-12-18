package ipc_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vane-proxy/vane/core/app"
	"github.com/vane-proxy/vane/core/buildinfo"
	"github.com/vane-proxy/vane/core/compiler"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/ipc"
	vanesync "github.com/vane-proxy/vane/core/sync"
)

func randomTestPipeName(t *testing.T) string {
	t.Helper()
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	return fmt.Sprintf(`\\.\pipe\vane-test-%s`, hex.EncodeToString(b[:]))
}

func freeLoopbackPort(t *testing.T) uint16 {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen 127.0.0.1:0: %v", err)
	}
	p := uint16(ln.Addr().(*net.TCPAddr).Port)
	_ = ln.Close()
	return p
}

func repoAssetsDir(t *testing.T) string {
	t.Helper()
	abs, err := filepath.Abs(filepath.Join("..", "..", "resources"))
	if err != nil {
		t.Fatalf("resolve resources: %v", err)
	}
	return abs
}

func TestValidateUserSIDAndSDDLGeneration(t *testing.T) {
	validSID := "S-1-5-21-11223344-55667788-99001122-1001"
	if err := ipc.ValidateUserSID(validSID); err != nil {
		t.Fatalf("expected valid SID %s, got: %v", validSID, err)
	}

	pipeSDDL, err := ipc.BuildPipeSDDL(validSID)
	if err != nil {
		t.Fatalf("BuildPipeSDDL failed: %v", err)
	}
	wantPipe := "D:P(A;;GA;;;SY)(A;;GA;;;BA)(A;;GA;;;" + validSID + ")"
	if pipeSDDL != wantPipe {
		t.Fatalf("BuildPipeSDDL = %q, want %q", pipeSDDL, wantPipe)
	}

	dirSDDL, err := ipc.BuildDataDirSDDL(validSID)
	if err != nil {
		t.Fatalf("BuildDataDirSDDL failed: %v", err)
	}
	wantDir := "D:P(A;OICI;GA;;;SY)(A;OICI;GA;;;BA)(A;OICI;GA;;;" + validSID + ")"
	if dirSDDL != wantDir {
		t.Fatalf("BuildDataDirSDDL = %q, want %q", dirSDDL, wantDir)
	}

	invalidCases := []struct {
		name string
		sid  string
		want error
	}{
		{"empty", "", ipc.ErrInvalidUserSID},
		{"local_system_S_1_5_18", "S-1-5-18", ipc.ErrSystemSIDNotAllowed},
		{"leading_space", " " + validSID, ipc.ErrInvalidUserSID},
		{"trailing_space", validSID + " ", ipc.ErrInvalidUserSID},
		{"sddl_injection_everyone", validSID + ")(A;;GA;;;WD", ipc.ErrInvalidUserSID},
		{"quote_arg_injection", validSID + `" --no-system-proxy`, ipc.ErrInvalidUserSID},
		{"single_subauth", "S-1-5", ipc.ErrInvalidUserSID},
		{"non_numeric", "S-1-5-21-abc-1001", ipc.ErrInvalidUserSID},
	}

	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			err := ipc.ValidateUserSID(tc.sid)
			if err == nil {
				t.Fatalf("expected error for SID %q, got nil", tc.sid)
			}
			if !errors.Is(err, tc.want) {
				t.Fatalf("ValidateUserSID(%q) = %v, want errors.Is %v", tc.sid, err, tc.want)
			}
			if _, perr := ipc.BuildPipeSDDL(tc.sid); perr == nil {
				t.Fatalf("BuildPipeSDDL(%q) succeeded unexpectedly", tc.sid)
			}
			if _, derr := ipc.BuildDataDirSDDL(tc.sid); derr == nil {
				t.Fatalf("BuildDataDirSDDL(%q) succeeded unexpectedly", tc.sid)
			}
		})
	}
}

func TestNamedPipeEndToEndRPCSDDLAntiSquatAnd1HzStream(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	assetsDir := repoAssetsDir(t)
	pipeName := randomTestPipeName(t)
	mixedPort := freeLoopbackPort(t)

	subSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Subscription-Userinfo", "upload=100; download=200; total=1000000; expire=1999999999")
		_, _ = w.Write([]byte(strings.Join([]string{
			"ss://YWVzLTEyOC1nY206cGFzc3dvcmQ=@1.1.1.1:8388#HK-01",
			"ss://YWVzLTEyOC1nY206cGFzc3dvcmQ=@1.1.1.2:8388#JP-01",
		}, "\n")))
	}))
	defer subSrv.Close()

	prof := buildinfo.ResolveProfile(true, dataDir)
	prof.DataDir = dataDir
	prof.MixedPort = mixedPort
	prof.PipeName = pipeName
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
		t.Fatalf("app.NewService: %v", err)
	}
	defer svc.Close()

	srv, err := ipc.NewServer(svc, ipc.ServerOptions{
		PipeName: pipeName,
	})
	if err != nil {
		t.Fatalf("ipc.NewServer: %v", err)
	}
	srv.Start()
	defer srv.Close()

	// Verify current process user SID was embedded into the pipe's SDDL DACL.
	curSID, err := ipc.CurrentUserSID()
	if err != nil {
		t.Fatalf("CurrentUserSID: %v", err)
	}
	if !strings.Contains(srv.SDDL(), curSID) {
		t.Fatalf("server SDDL %q missing current user SID %q", srv.SDDL(), curSID)
	}

	// Verify FILE_FLAG_FIRST_PIPE_INSTANCE blocks a second server squatting the same pipe name.
	if dupSrv, dupErr := ipc.NewServer(svc, ipc.ServerOptions{PipeName: pipeName}); dupErr == nil {
		_ = dupSrv.Close()
		t.Fatalf("expected second ipc.NewServer on %s to fail via FILE_FLAG_FIRST_PIPE_INSTANCE", pipeName)
	}

	client := ipc.NewClient(pipeName)

	// 1. Subscribe to 1Hz telemetry & state event stream.
	subCtx, subCancel := context.WithTimeout(ctx, 5*time.Second)
	defer subCancel()

	stream, err := client.Subscribe(subCtx)
	if err != nil {
		t.Fatalf("client.Subscribe: %v", err)
	}

	firstEv, ok := <-stream
	if !ok {
		t.Fatal("stream closed before first frame")
	}
	if firstEv.Type != app.EventSnapshot || firstEv.Snapshot == nil {
		t.Fatalf("first stream event = %+v, want initial snapshot with non-nil Snapshot", firstEv)
	}

	// 2. Concurrent RPC burst while subscription stream is open.
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, serr := client.Snapshot(ctx); serr != nil {
				t.Errorf("concurrent Snapshot error: %v", serr)
			}
			if _, terr := client.Tick(ctx); terr != nil {
				t.Errorf("concurrent Tick error: %v", terr)
			}
		}()
	}
	wg.Wait()

	// 3. Upsert & refresh provider, switch outbound selection, and flush DNS cache.
	if _, err := client.UpsertProvider(ctx, config.ProviderConfig{
		ID:      "main",
		Name:    "主力",
		Badge:   "主力",
		URL:     subSrv.URL + "/sub?token=secret123",
		Enabled: config.BoolPtr(true),
	}); err != nil {
		t.Fatalf("UpsertProvider: %v", err)
	}
	pViews, err := client.RefreshProviders(ctx, []string{"main"})
	if err != nil {
		t.Fatalf("RefreshProviders: %v", err)
	}
	if len(pViews) != 1 || pViews[0].NodeCount != 2 {
		t.Fatalf("unexpected provider views: %+v", pViews)
	}

	snap, err := client.UpsertOutboundGroup(ctx, config.OutboundGroupConfig{
		ID:    "ai",
		Name:  "AI 服务",
		Type:  config.OutboundTypeAuto,
		Mode:  config.OutboundModeInclude,
		Nodes: []string{"main:JP-01"},
	})
	if err != nil {
		t.Fatalf("UpsertOutboundGroup: %v", err)
	}
	snap, err = client.SelectOutbound(ctx, "proxy", "ai")
	if err != nil {
		t.Fatalf("SelectOutbound: %v", err)
	}
	if snap.Local.MainOutbound != "ai" {
		t.Fatalf("MainOutbound = %q, want ai", snap.Local.MainOutbound)
	}

	// Verify RedactedSnapshot scrubs the provider token over IPC.
	redSnap, err := client.RedactedSnapshot(ctx)
	if err != nil {
		t.Fatalf("RedactedSnapshot: %v", err)
	}
	if len(redSnap.Providers) != 1 || strings.Contains(redSnap.Providers[0].URL, "secret123") {
		t.Fatalf("RedactedSnapshot leaked provider URL: %+v", redSnap.Providers)
	}

	// Flush DNS cache and ensure outbound selection persists across serial rebuild.
	afterFlush, err := client.FlushDNSCache(ctx)
	if err != nil {
		t.Fatalf("FlushDNSCache: %v", err)
	}
	if !afterFlush.Running || afterFlush.Local.MainOutbound != "ai" {
		t.Fatalf("unexpected state after FlushDNSCache: running=%v main=%s", afterFlush.Running, afterFlush.Local.MainOutbound)
	}
	afterRemove, err := client.RemoveOutboundGroup(ctx, "ai")
	if err != nil {
		t.Fatalf("RemoveOutboundGroup: %v", err)
	}
	if afterRemove.Local.MainOutbound != "auto" {
		t.Fatalf("expected MainOutbound fallback to auto after RemoveOutboundGroup, got %q", afterRemove.Local.MainOutbound)
	}

	// Verify UpdateRouteRules & InspectRoute typed client wrappers over Named Pipe IPC.
	if _, err := client.UpsertRoute(ctx, config.MatchList{"ruleset:ads"}, "block"); err != nil {
		t.Fatalf("UpsertRoute for explicit-routing fixture: %v", err)
	}
	afterRouteUpdate, err := client.UpdateRouteRules(
		ctx,
		0,
		[]string{"ruleset:ads", "suffix:custom-ad.example.com"},
		[]string{"domain:addata.jd.com"},
	)
	if err != nil {
		t.Fatalf("UpdateRouteRules: %v", err)
	}
	if len(afterRouteUpdate.Routes) == 0 || len(afterRouteUpdate.Routes[0].Exclude) != 1 || afterRouteUpdate.Routes[0].Exclude[0] != "domain:addata.jd.com" {
		t.Fatalf("unexpected Routes[0] after UpdateRouteRules: %+v", afterRouteUpdate.Routes)
	}
	inspectView, err := client.InspectRoute(ctx, 0, "addata.jd.com", 50)
	if err != nil {
		t.Fatalf("InspectRoute: %v", err)
	}
	if inspectView.Probe == nil || inspectView.Probe.Status != "excluded" {
		t.Fatalf("expected InspectRoute probe status=excluded for addata.jd.com, got %+v", inspectView.Probe)
	}

	// 4. Confirm the live subscription stream received both snapshot updates and >=1 1Hz tick.
	var (
		gotSnapshotUpdate bool
		gotTick           bool
	)
	deadline := time.After(2500 * time.Millisecond)
	for !(gotSnapshotUpdate && gotTick) {
		select {
		case ev, open := <-stream:
			if !open {
				t.Fatal("subscription stream closed prematurely")
			}
			if ev.Type == app.EventSnapshot && ev.Snapshot != nil {
				gotSnapshotUpdate = true
			}
			if ev.Type == app.EventTick && ev.Tick != nil {
				gotTick = true
			}
		case <-deadline:
			t.Fatalf("timed out waiting for stream events (gotSnapshotUpdate=%v gotTick=%v)", gotSnapshotUpdate, gotTick)
		}
	}
}
