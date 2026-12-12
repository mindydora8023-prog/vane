package main

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/vane-proxy/vane/core/buildinfo"
	"github.com/vane-proxy/vane/desktop/internal/ipcclient"
)

// TestLiveVanedDevPipe runs when VANE_LIVE_PIPE is set to an active isolated
// `vaned --dev` Named Pipe, verifying real end-to-end DesktopApp <-> vaned IPC,
// 1Hz tick streaming, and comment-preserving vane.yaml mutations.
func TestLiveVanedDevPipe(t *testing.T) {
	pipeName := strings.TrimSpace(os.Getenv("VANE_LIVE_PIPE"))
	if pipeName == "" {
		t.Skip("set VANE_LIVE_PIPE to run live vaned --dev integration test")
	}

	flags, prof, err := ParseDesktopFlags([]string{"--dev", "--pipe", pipeName})
	if err != nil {
		t.Fatalf("ParseDesktopFlags: %v", err)
	}
	prof.DataDir = t.TempDir()

	snapCh := make(chan ipcclient.SnapshotView, 8)
	tickCh := make(chan ipcclient.TickView, 8)

	app := NewDesktopApp(DesktopAppOptions{
		Flags:       flags,
		Profile:     prof,
		DisableTray: true,
		EmitEvent: func(eventName string, data any) {
			switch eventName {
			case "vane:snapshot":
				if s, ok := data.(ipcclient.SnapshotView); ok {
					select {
					case snapCh <- s:
					default:
					}
				}
			case "vane:tick":
				if tk, ok := data.(ipcclient.TickView); ok {
					select {
					case tickCh <- tk:
					default:
					}
				}
			}
		},
	})

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	app.StartStream(ctx)

	// 1. Wait for real initial snapshot frame
	select {
	case initSnap := <-snapCh:
		if initSnap.Version != buildinfo.Version || !initSnap.NoSystemProxy {
			t.Fatalf("unexpected initial live snapshot: version=%s noSysProxy=%v", initSnap.Version, initSnap.NoSystemProxy)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for initial snapshot from live vaned --dev")
	}

	// 2. Wait for real 1Hz tick frame
	select {
	case <-tickCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for 1Hz tick from live vaned --dev")
	}

	// 3. Verify comment-preserving route upsert & raw YAML check
	afterRoute, err := app.UpsertRoute([]string{"domain:claude.ai", "suffix:anthropic.com"}, "direct")
	if err != nil {
		t.Fatalf("UpsertRoute against live vaned: %v", err)
	}
	if len(afterRoute.Routes) < 2 {
		t.Fatalf("expected >= 2 routes after UpsertRoute, got %d", len(afterRoute.Routes))
	}

	rawYAML, err := app.GetRawYAML()
	if err != nil {
		t.Fatalf("GetRawYAML: %v", err)
	}
	if !strings.Contains(rawYAML, "# Vane 2.0 声明式路由与节点池配置") || !strings.Contains(rawYAML, "domain:claude.ai") {
		t.Fatalf("raw vane.yaml lost comments or new route:\n%s", rawYAML)
	}
	if chk := app.ValidateYAML(rawYAML); !chk.Valid {
		t.Fatalf("ValidateYAML failed on live YAML: %+v", chk)
	}

	// 4. Verify DNS cache flush, MCP write switch, theme update, and connections query
	if _, err := app.SetMCPAllowWrite(true); err != nil {
		t.Fatalf("SetMCPAllowWrite: %v", err)
	}
	if eff, err := app.SetTheme("dark"); err != nil || eff != "dark" {
		t.Fatalf("SetTheme: eff=%q err=%v", eff, err)
	}
	if _, err := app.FlushDNSCache(); err != nil {
		t.Fatalf("FlushDNSCache: %v", err)
	}
	if _, err := app.GetConnections(); err != nil {
		t.Fatalf("GetConnections: %v", err)
	}
}
