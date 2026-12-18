package compiler_test

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vane-proxy/vane/core/compiler"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/engine"
)

func closedLoopbackPort(t *testing.T) uint16 {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve loopback port: %v", err)
	}
	port := uint16(ln.Addr().(*net.TCPAddr).Port)
	_ = ln.Close()
	return port
}

func freeMixedPort(t *testing.T) uint16 {
	t.Helper()
	// MixedPort is uint16 and DefaultLocalConfig normalizes zero; reserve one
	// fresh port then let the kernel pick again for the actual listener.
	return closedLoopbackPort(t)
}

func TestProxyFailClosedDeadProxyNeverFallsBackToReachableDirectTarget(t *testing.T) {
	ctx := context.Background()
	var hits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer target.Close()

	deadPort := closedLoopbackPort(t)
	node := config.InlineNodeConfig{
		ID:   "dead-node",
		Name: "Dead Node",
		URI:  fmt.Sprintf("ss://YWVzLTEyOC1nY206cGFzc3dvcmQ=@127.0.0.1:%d#dead", deadPort),
	}

	run := func(t *testing.T, cfg *config.Config, wantHit bool) {
		t.Helper()
		mixedPort := freeMixedPort(t)
		local := config.DefaultLocalConfig(mixedPort)
		local.Mode = config.ModeRule
		local.TakeoverEnabled = false
		plan, err := compiler.Compile(ctx, compiler.CompileInput{
			Config:     cfg,
			Local:      local,
			Platform:   compiler.PlatformWindows,
			AssetsDir:  repoResourcesDir(t),
			ListenAddr: "127.0.0.1",
		})
		if err != nil {
			t.Fatalf("Compile: %v", err)
		}
		inst, err := engine.NewBox(ctx, plan.Options)
		if err != nil {
			t.Fatalf("engine.NewBox: %v\n%s", err, string(plan.RawJSON))
		}
		if err := inst.Start(); err != nil {
			_ = inst.Close()
			t.Fatalf("engine.Start: %v", err)
		}
		defer func() { _ = inst.Close() }()
		waitForLoopbackListener(t, mixedPort)

		proxyURL, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", mixedPort))
		client := &http.Client{
			Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL), DisableKeepAlives: true},
			Timeout:   4 * time.Second,
		}
		before := hits.Load()
		resp, err := client.Get(target.URL)
		if err == nil {
			_ = resp.Body.Close()
			if wantHit && resp.StatusCode != http.StatusNoContent {
				t.Fatalf("status=%d want %d", resp.StatusCode, http.StatusNoContent)
			}
		} else if wantHit {
			t.Fatalf("request via mixed port failed: %v", err)
		}
		after := hits.Load()
		if wantHit && after != before+1 {
			t.Fatalf("target hits=%d want %d", after, before+1)
		}
		if !wantHit && after != before {
			t.Fatalf("target was reached directly despite dead proxy: hits=%d before=%d", after, before)
		}
	}

	t.Run("nonempty_pool_dead_proxy_blocks_default_proxy_flow", func(t *testing.T) {
		cfg := &config.Config{
			ExplicitRouting: true,
			Nodes:           []config.InlineNodeConfig{node},
			Routes:          []config.RouteRuleConfig{},
		}
		run(t, cfg, false)
	})

	t.Run("nonempty_pool_dead_proxy_direct_rule_still_reaches_target", func(t *testing.T) {
		cfg := &config.Config{
			ExplicitRouting: true,
			Nodes:           []config.InlineNodeConfig{node},
			Routes: []config.RouteRuleConfig{
				{Match: config.MatchList{"cidr:127.0.0.1/32"}, To: "direct"},
			},
		}
		run(t, cfg, true)
	})

	t.Run("empty_pool_direct_rule_still_reaches_target", func(t *testing.T) {
		cfg := &config.Config{
			ExplicitRouting: true,
			Routes: []config.RouteRuleConfig{
				{Match: config.MatchList{"cidr:127.0.0.1/32"}, To: "direct"},
			},
		}
		run(t, cfg, true)
	})

	t.Run("empty_pool_proxy_intent_is_blocked", func(t *testing.T) {
		cfg := &config.Config{
			ExplicitRouting: true,
			Routes:          []config.RouteRuleConfig{},
		}
		run(t, cfg, false)
	})
}

func waitForLoopbackListener(t *testing.T, port uint16) {
	t.Helper()
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	deadline := time.Now().Add(3 * time.Second)
	for {
		conn, err := net.DialTimeout("tcp", addr, 150*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("mixed inbound did not start listening on %s", addr)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
