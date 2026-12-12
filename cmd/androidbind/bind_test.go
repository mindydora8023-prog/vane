package androidbind_test

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"net"
	"os"
	"strings"
	"testing"

	"github.com/vane-proxy/vane/cmd/androidbind"
)

// TestGomobileExportedTypeBoundary strictly enforces via go/ast that EVERY
// exported type, interface method, parameter, and return value in package
// androidbind uses ONLY gomobile-safe primitive types:
// string, int32, int64, bool, []byte, error, or PlatformBridge.
func TestGomobileExportedTypeBoundary(t *testing.T) {
	fset := token.NewFileSet()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}

	allowedIdents := map[string]bool{
		"string":         true,
		"int32":          true,
		"int64":          true,
		"bool":           true,
		"error":          true,
		"PlatformBridge": true,
	}

	isAllowedExpr := func(expr ast.Expr) bool {
		switch e := expr.(type) {
		case *ast.Ident:
			return allowedIdents[e.Name]
		case *ast.ArrayType:
			if e.Len != nil {
				return false
			}
			elemIdent, ok := e.Elt.(*ast.Ident)
			return ok && elemIdent.Name == "byte"
		default:
			return false
		}
	}

	checkFuncType := func(owner string, ft *ast.FuncType) {
		if ft.TypeParams != nil && len(ft.TypeParams.List) > 0 {
			t.Errorf("%s uses generics (unsupported by gomobile bind)", owner)
		}
		if ft.Params != nil {
			for _, field := range ft.Params.List {
				if !isAllowedExpr(field.Type) {
					t.Errorf("%s has forbidden parameter type %T (%v)", owner, field.Type, field.Names)
				}
			}
		}
		if ft.Results != nil {
			var resultExprs []ast.Expr
			for _, field := range ft.Results.List {
				count := len(field.Names)
				if count == 0 {
					count = 1
				}
				for i := 0; i < count; i++ {
					resultExprs = append(resultExprs, field.Type)
				}
			}
			if len(resultExprs) > 2 {
				t.Errorf("%s returns %d values (gomobile allows at most (T, error))", owner, len(resultExprs))
			}
			for i, rExpr := range resultExprs {
				if !isAllowedExpr(rExpr) {
					t.Errorf("%s has forbidden return type[%d] %T", owner, i, rExpr)
				}
			}
			if len(resultExprs) == 2 {
				lastIdent, ok := resultExprs[1].(*ast.Ident)
				if !ok || lastIdent.Name != "error" {
					t.Errorf("%s 2-value return must end with error", owner)
				}
			}
		}
	}

	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		fileAST, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		for _, decl := range fileAST.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if !d.Name.IsExported() {
					continue
				}
				if d.Recv != nil && len(d.Recv.List) > 0 {
					recvType := d.Recv.List[0].Type
					if star, ok := recvType.(*ast.StarExpr); ok {
						recvType = star.X
					}
					if recvIdent, ok := recvType.(*ast.Ident); ok && !recvIdent.IsExported() {
						continue
					}
				}
				checkFuncType("func "+d.Name.Name, d.Type)

			case *ast.GenDecl:
				for _, spec := range d.Specs {
					switch s := spec.(type) {
					case *ast.TypeSpec:
						if !s.Name.IsExported() {
							continue
						}
						iface, isIface := s.Type.(*ast.InterfaceType)
						if !isIface {
							t.Errorf("exported non-interface type %s is forbidden in gomobile bind package", s.Name.Name)
							continue
						}
						for _, m := range iface.Methods.List {
							ft, ok := m.Type.(*ast.FuncType)
							if !ok || len(m.Names) == 0 {
								t.Errorf("embedded or non-method entry in %s is forbidden", s.Name.Name)
								continue
							}
							checkFuncType(s.Name.Name+"."+m.Names[0].Name, ft)
						}
					case *ast.ValueSpec:
						for _, vn := range s.Names {
							if vn.IsExported() {
								t.Errorf("exported var/const %s should be exposed via getter function instead", vn.Name)
							}
						}
					}
				}
			}
		}
	}
}

func TestAndroidBindServiceLifecycleAndInvokeJSON(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	freePort := int32(ln.Addr().(*net.TCPAddr).Port)
	_ = ln.Close()

	dataDir := t.TempDir()
	if err := androidbind.StartServiceWithOptions(dataDir, "", true, freePort, false, nil); err != nil {
		t.Fatalf("StartServiceWithOptions failed: %v", err)
	}
	defer func() {
		if err := androidbind.StopService(); err != nil {
			t.Errorf("StopService failed: %v", err)
		}
	}()

	if !androidbind.IsRunning() {
		t.Fatal("expected IsRunning() == true")
	}

	snapStr, err := androidbind.SnapshotJSON(true)
	if err != nil {
		t.Fatalf("SnapshotJSON: %v", err)
	}
	var snap map[string]any
	if err := json.Unmarshal([]byte(snapStr), &snap); err != nil {
		t.Fatalf("unmarshal snapshot json: %v", err)
	}
	if snap["platform"] != "android" {
		t.Fatalf("expected platform=android, got %v", snap["platform"])
	}

	if _, err := androidbind.InvokeJSON("setMode", `{"mode":"global"}`); err != nil {
		t.Fatalf("InvokeJSON(setMode): %v", err)
	}
	expStr, err := androidbind.InvokeJSON("explain", `{"domain":"openai.com"}`)
	if err != nil {
		t.Fatalf("InvokeJSON(explain): %v", err)
	}
	if !strings.Contains(expStr, `"mode:global"`) {
		t.Fatalf("expected mode:global in explain output: %s", expStr)
	}

	// Test Tailscale configure + resetTailscale wiping sealed key & credentialStored flag.
	if _, err := androidbind.InvokeJSON("configureTailscale", `{"enabled":false,"hostname":"fold-18","magicDnsSuffix":"tail.ts.net","authKey":"tskey-auth-test12345"}`); err != nil {
		t.Fatalf("InvokeJSON(configureTailscale): %v", err)
	}
	snapAfterTS, err := androidbind.SnapshotJSON(true)
	if err != nil {
		t.Fatalf("SnapshotJSON after configureTailscale: %v", err)
	}
	if !strings.Contains(snapAfterTS, `"credentialStored":true`) {
		t.Fatalf("expected credentialStored:true, got: %s", snapAfterTS)
	}
	if _, err := androidbind.InvokeJSON("resetTailscale", `{}`); err != nil {
		t.Fatalf("InvokeJSON(resetTailscale): %v", err)
	}
	snapAfterReset, err := androidbind.SnapshotJSON(true)
	if err != nil {
		t.Fatalf("SnapshotJSON after resetTailscale: %v", err)
	}
	if !strings.Contains(snapAfterReset, `"credentialStored":false`) {
		t.Fatalf("expected credentialStored:false after reset, got: %s", snapAfterReset)
	}

	if _, err := androidbind.InvokeJSON("rebuildTunnel", `{}`); err != nil {
		t.Fatalf("InvokeJSON(rebuildTunnel): %v", err)
	}

	// Test outbound.upsert (auto ID generation + include mode) and outbound.remove via InvokeJSON.
	if _, err := androidbind.InvokeJSON("outbound.upsert", `{"name":"AI 服务","type":"auto","mode":"include","nodes":["US-01"]}`); err != nil {
		t.Fatalf("InvokeJSON(outbound.upsert): %v", err)
	}
	rawAfterUpsert, err := androidbind.InvokeJSON("getRawYAML", `{}`)
	if err != nil || !strings.Contains(rawAfterUpsert, "id: ai") || !strings.Contains(rawAfterUpsert, "mode: include") {
		t.Fatalf("expected id: ai and mode: include in vane.yaml, err=%v raw=%s", err, rawAfterUpsert)
	}
	if _, err := androidbind.InvokeJSON("outbound.remove", `{"id":"ai"}`); err != nil {
		t.Fatalf("InvokeJSON(outbound.remove): %v", err)
	}
}

func TestStandbyBootResetsStaleTakeoverFlag(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	freePort := int32(ln.Addr().(*net.TCPAddr).Port)
	_ = ln.Close()

	dataDir := t.TempDir()
	androidbind.SetTickForwarding(false)
	if err := androidbind.StartStandbyService(dataDir, "", true, freePort, nil); err != nil {
		t.Fatalf("StartStandbyService failed: %v", err)
	}
	defer func() { _ = androidbind.StopService() }()

	if androidbind.IsTunnelActive() {
		t.Fatal("expected IsTunnelActive() == false in standby mode")
	}
}

type stubPlatformBridge struct{}

func (stubPlatformBridge) ProtectSocket(fd int32) error                             { return nil }
func (stubPlatformBridge) OpenTun(optionsJSON string) (int32, error)                { return -1, nil }
func (stubPlatformBridge) FindConnectionOwner(int32, string, int32, string, int32) (int32, error) {
	return 10418, nil
}
func (stubPlatformBridge) PackageNameByUID(uid int32) (string, error) { return "com.android.chrome", nil }
func (stubPlatformBridge) SealSecret(plain []byte) ([]byte, error)    { return append([]byte(nil), plain...), nil }
func (stubPlatformBridge) OpenSecret(sealed []byte) ([]byte, error)   { return append([]byte(nil), sealed...), nil }
func (stubPlatformBridge) OnEvent(eventType, payloadJSON string)      {}
func (stubPlatformBridge) WriteLog(message string)                    {}

func TestStandbyServiceWithNonNilPlatformBridge(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	freePort := int32(ln.Addr().(*net.TCPAddr).Port)
	_ = ln.Close()

	dataDir := t.TempDir()
	if err := androidbind.StartStandbyService(dataDir, "", true, freePort, stubPlatformBridge{}); err != nil {
		t.Fatalf("StartStandbyService with PlatformBridge failed: %v", err)
	}
	defer func() { _ = androidbind.StopService() }()

	if !androidbind.IsRunning() {
		t.Fatal("expected IsRunning() == true with PlatformBridge")
	}
	if androidbind.IsTunnelActive() {
		t.Fatal("expected IsTunnelActive() == false in standby mode")
	}
	androidbind.UpdateDefaultInterface("wlan0", 32, false, false)
	snapStr, err := androidbind.SnapshotJSON(true)
	if err != nil || !strings.Contains(snapStr, `"platform":"android"`) {
		t.Fatalf("unexpected snapshot after bridge start: err=%v snap=%s", err, snapStr)
	}
}
