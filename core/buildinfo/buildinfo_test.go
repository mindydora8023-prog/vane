package buildinfo_test

import (
	"path/filepath"
	"testing"

	"github.com/vane-proxy/vane/core/buildinfo"
)

func TestVersionNonEmpty(t *testing.T) {
	if buildinfo.Version == "" {
		t.Fatal("buildinfo.Version must not be empty")
	}
}

func TestProdVsDevIsolation(t *testing.T) {
	const root = `C:\Users\tester\AppData\Local`
	prod := buildinfo.ResolveProfile(false, root)
	dev := buildinfo.ResolveProfile(true, root)

	if prod.MixedPort != 17890 {
		t.Fatalf("prod MixedPort = %d, want 17890", prod.MixedPort)
	}
	if dev.MixedPort != 17891 {
		t.Fatalf("dev MixedPort = %d, want 17891", dev.MixedPort)
	}
	if prod.MixedPort == dev.MixedPort {
		t.Fatal("prod and dev MixedPort must not collide")
	}

	if prod.PipeName != `\\.\pipe\vane` {
		t.Fatalf("prod PipeName = %q, want %q", prod.PipeName, `\\.\pipe\vane`)
	}
	if dev.PipeName != `\\.\pipe\vane-dev` {
		t.Fatalf("dev PipeName = %q, want %q", dev.PipeName, `\\.\pipe\vane-dev`)
	}
	if prod.PipeName == dev.PipeName {
		t.Fatal("prod and dev PipeName must not collide")
	}

	if prod.ServiceName == dev.ServiceName || prod.ServiceName == "VaneService" || dev.ServiceName == "VaneService" {
		t.Fatalf("service names must neither collide with each other nor active v1 VaneService: prod=%q dev=%q", prod.ServiceName, dev.ServiceName)
	}

	wantProdDir := filepath.Join(root, "Vane")
	wantDevDir := filepath.Join(root, "VaneDev")
	if prod.DataDir != wantProdDir {
		t.Fatalf("prod DataDir = %q, want %q", prod.DataDir, wantProdDir)
	}
	if dev.DataDir != wantDevDir {
		t.Fatalf("dev DataDir = %q, want %q", dev.DataDir, wantDevDir)
	}

	if prod.NoSystemProxy {
		t.Fatal("prod NoSystemProxy = true, want false")
	}
	if !dev.NoSystemProxy {
		t.Fatal("dev NoSystemProxy = false, want true")
	}

	if prod.AndroidAppID != "dev.vane.android" {
		t.Fatalf("prod AndroidAppID = %q, want dev.vane.android", prod.AndroidAppID)
	}
	if dev.AndroidAppID != "dev.vane.android.dev" {
		t.Fatalf("dev AndroidAppID = %q, want dev.vane.android.dev", dev.AndroidAppID)
	}
}
