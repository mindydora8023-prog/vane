package engine_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vane-proxy/vane/core/engine"
)

func reserveFreeLoopbackPort(t *testing.T) uint16 {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve free port: %v", err)
	}
	port := uint16(ln.Addr().(*net.TCPAddr).Port)
	_ = ln.Close()
	return port
}

func startUpstreamSocksStub(t *testing.T) (uint16, func()) {
	t.Helper()
	port := reserveFreeLoopbackPort(t)
	cfgJSON := fmt.Sprintf(`{
		"log": { "disabled": true },
		"inbounds": [
			{
				"type": "socks",
				"tag": "socks-in",
				"listen": "127.0.0.1",
				"listen_port": %d
			}
		],
		"outbounds": [
			{ "type": "direct", "tag": "direct" }
		],
		"route": { "final": "direct" }
	}`, port)

	ctx := context.Background()
	opts, err := engine.UnmarshalOptions(ctx, []byte(cfgJSON))
	if err != nil {
		t.Fatalf("unmarshal upstream stub: %v", err)
	}
	b, err := engine.NewBox(ctx, opts)
	if err != nil {
		t.Fatalf("NewBox upstream stub: %v", err)
	}
	if err := b.Start(); err != nil {
		t.Fatalf("Start upstream stub: %v", err)
	}
	return port, func() { _ = b.Close() }
}

func buildTestManagerOptionsJSON(t *testing.T, mixedPort, nodeAPort, nodeBPort uint16, cacheDBPath string) []byte {
	t.Helper()
	doc := map[string]any{
		"log": map[string]any{"disabled": true},
		"dns": map[string]any{
			"servers": []map[string]any{
				{"type": "local", "tag": "dns-local"},
				{
					"type":        "fakeip",
					"tag":         "dns-fakeip",
					"inet4_range": "198.18.0.0/15",
					"inet6_range": "fc00::/18",
				},
			},
			"rules": []map[string]any{
				{
					"domain_suffix": []string{".fake.vane.test"},
					"query_type":    []string{"A", "AAAA"},
					"action":        "route",
					"server":        "dns-fakeip",
				},
			},
			"final": "dns-local",
		},
		"inbounds": []map[string]any{
			{
				"type":        "mixed",
				"tag":         "mixed-in",
				"listen":      "127.0.0.1",
				"listen_port": mixedPort,
			},
		},
		"outbounds": []map[string]any{
			{"type": "direct", "tag": "direct"},
			{
				"type":      "selector",
				"tag":       "proxy",
				"outbounds": []string{"node-a", "node-b", "direct"},
				"default":   "node-a",
			},
			{
				"type":        "socks",
				"tag":         "node-a",
				"server":      "127.0.0.1",
				"server_port": nodeAPort,
			},
			{
				"type":        "socks",
				"tag":         "node-b",
				"server":      "127.0.0.1",
				"server_port": nodeBPort,
			},
		},
		"route": map[string]any{
			"rules": []map[string]any{
				{"action": "sniff"},
				{"protocol": "dns", "action": "hijack-dns"},
			},
			"final":                   "proxy",
			"default_domain_resolver": "dns-local",
		},
		"experimental": map[string]any{
			"cache_file": map[string]any{
				"enabled":      true,
				"path":         cacheDBPath,
				"store_fakeip": true,
			},
		},
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("marshal test options: %v", err)
	}
	return raw
}

func TestInProcessLifecycleSelectRebuildFlushAndProbes(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	cacheDBPath := filepath.Join(dataDir, "cache.db")

	// Start local HTTP target server (strictly loopback, zero external network dependency).
	mux := http.NewServeMux()
	mux.HandleFunc("/generate_204", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	var flakyHits atomic.Int32
	mux.HandleFunc("/flaky_204", func(w http.ResponseWriter, _ *http.Request) {
		if flakyHits.Add(1) == 1 {
			if hj, ok := w.(http.Hijacker); ok {
				if conn, _, herr := hj.Hijack(); herr == nil {
					_ = conn.Close()
					return
				}
			}
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/echo", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("vane-v2-ok-payload"))
	})
	mux.HandleFunc("/cdn-cgi/trace", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("fl=29f12\nh=www.cloudflare.com\nip=203.0.113.42\nloc=US\ncolo=SJC\nwarp=off\n"))
	})
	targetSrv := httptest.NewServer(mux)
	defer targetSrv.Close()

	nodeAPort, stopA := startUpstreamSocksStub(t)
	defer stopA()
	nodeBPort, stopB := startUpstreamSocksStub(t)
	defer stopB()

	mixedPort := reserveFreeLoopbackPort(t)
	rawCfg := buildTestManagerOptionsJSON(t, mixedPort, nodeAPort, nodeBPort, cacheDBPath)
	opts, err := engine.UnmarshalOptions(ctx, rawCfg)
	if err != nil {
		t.Fatalf("UnmarshalOptions: %v", err)
	}

	mgr := engine.NewManager(engine.ManagerOptions{
		DataDir: dataDir,
	})
	defer func() {
		if cerr := mgr.Close(); cerr != nil {
			t.Errorf("mgr.Close() error: %v", cerr)
		}
	}()

	// 1. Start via Rebuild on 127.0.0.1:<mixedPort>.
	if err := mgr.Rebuild(ctx, opts, map[string]string{"proxy": "node-a"}, false); err != nil {
		t.Fatalf("initial Rebuild failed: %v", err)
	}
	if !mgr.Running() {
		t.Fatal("expected mgr.Running() == true")
	}
	if got := mgr.GroupStates()["proxy"]; got != "node-a" {
		t.Fatalf("expected initial proxy=node-a, got %q", got)
	}

	// 2. Direct in-memory Selector switch to node-b (no restart).
	if err := mgr.SelectOutbound("proxy", "node-b"); err != nil {
		t.Fatalf("SelectOutbound(proxy, node-b) failed: %v", err)
	}
	if got := mgr.GroupStates()["proxy"]; got != "node-b" {
		t.Fatalf("expected proxy=node-b after SelectOutbound, got %q", got)
	}

	// Route real HTTP traffic through mixed inbound on 127.0.0.1:<mixedPort>.
	proxyURL, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", mixedPort))
	proxyHTTP := &http.Client{
		Transport: &http.Transport{
			Proxy:             http.ProxyURL(proxyURL),
			DisableKeepAlives: true,
		},
		Timeout: 5 * time.Second,
	}
	resp, err := proxyHTTP.Get(targetSrv.URL + "/echo")
	if err != nil {
		t.Fatalf("HTTP GET through mixed inbound failed: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	proxyHTTP.CloseIdleConnections()

	if string(body) != "vane-v2-ok-payload" {
		t.Fatalf("unexpected proxied body %q", string(body))
	}

	// Verify Tracker recorded bytes & closed connection entry with chain proxy -> node-b.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if len(mgr.Tracker().Connections().Closed) > 0 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	snap := mgr.Tracker().Snapshot()
	if snap.SessionUp <= 0 || snap.SessionDown <= 0 || snap.TodayDown <= 0 {
		t.Fatalf("expected positive tracked traffic, got %+v", snap)
	}
	conns := mgr.Tracker().Connections()
	if len(conns.Closed) == 0 {
		t.Fatalf("expected closed connection record in Tracker, active=%d", len(conns.Active))
	}
	if conns.Closed[0].Outbound != "node-b" {
		t.Fatalf("expected connection routed via node-b, got %+v", conns.Closed[0])
	}

	// 3. ProbeLatency (including 1-shot transient retry + progress callback), ProbeExitURL, and QueryDNS (Fake-IP).
	delays, err := mgr.ProbeLatency(ctx, "proxy", targetSrv.URL+"/generate_204")
	if err != nil {
		t.Fatalf("ProbeLatency failed: %v", err)
	}
	if delays["node-a"] == 0 || delays["node-b"] == 0 {
		t.Fatalf("expected latency > 0ms for node-a and node-b, got %v", delays)
	}
	var progressCount atomic.Int32
	flakyDelays, err := mgr.ProbeLatencyWithProgress(ctx, "node-a", targetSrv.URL+"/flaky_204", func(_ string, _ uint16, _ error) {
		progressCount.Add(1)
	})
	if err != nil || flakyDelays["node-a"] == 0 || flakyHits.Load() < 2 || progressCount.Load() != 1 {
		t.Fatalf("expected 1-shot retry on flaky_204 to succeed: err=%v delays=%v hits=%d progress=%d", err, flakyDelays, flakyHits.Load(), progressCount.Load())
	}

	exitInfo, err := mgr.ProbeExitURL(ctx, "node-b", targetSrv.URL+"/cdn-cgi/trace")
	if err != nil {
		t.Fatalf("ProbeExitURL failed: %v", err)
	}
	if exitInfo.IP != "203.0.113.42" || exitInfo.Country != "US" || exitInfo.Colo != "SJC" {
		t.Fatalf("unexpected ExitInfo: %+v", exitInfo)
	}

	dnsRes, err := mgr.QueryDNS(ctx, "api.fake.vane.test")
	if err != nil {
		t.Fatalf("QueryDNS failed: %v", err)
	}
	if !dnsRes.IsFakeIP || len(dnsRes.Addresses) != 2 {
		t.Fatalf("expected dual-stack Fake-IP response for api.fake.vane.test, got %+v", dnsRes)
	}

	// Regression guard (-race): concurrent QueryDNS calls allocating new & shared
	// Fake-IP records must be serialized cleanly without racing fakeip.Store.
	var dnsWG sync.WaitGroup
	dnsErrCh := make(chan error, 16)
	for i := 0; i < 16; i++ {
		host := fmt.Sprintf("race-%d.fake.vane.test", i%6)
		dnsWG.Add(1)
		go func(domain string) {
			defer dnsWG.Done()
			res, qerr := mgr.QueryDNS(ctx, domain)
			if qerr != nil {
				dnsErrCh <- qerr
				return
			}
			if !res.IsFakeIP || len(res.Addresses) != 2 {
				dnsErrCh <- fmt.Errorf("unexpected Fake-IP result for %s: %+v", domain, res)
			}
		}(host)
	}
	dnsWG.Wait()
	close(dnsErrCh)
	for qerr := range dnsErrCh {
		t.Fatalf("concurrent QueryDNS race regression failed: %v", qerr)
	}

	// 4. Serial Rebuild restores selections ("proxy": "node-b") even though default in JSON is "node-a"!
	opts2, err := engine.UnmarshalOptions(ctx, rawCfg)
	if err != nil {
		t.Fatalf("UnmarshalOptions #2: %v", err)
	}
	if err := mgr.Rebuild(ctx, opts2, map[string]string{"proxy": "node-b"}, false); err != nil {
		t.Fatalf("second Rebuild failed: %v", err)
	}
	if got := mgr.GroupStates()["proxy"]; got != "node-b" {
		t.Fatalf("expected selection proxy=node-b restored after Rebuild, got %q", got)
	}

	// 5. FlushCacheDB deletes cache.db under mutex, recreates it on restart, and preserves selections.
	if _, err := os.Stat(cacheDBPath); err != nil {
		t.Fatalf("expected cache.db to exist before flush: %v", err)
	}
	opts3, err := engine.UnmarshalOptions(ctx, rawCfg)
	if err != nil {
		t.Fatalf("UnmarshalOptions #3: %v", err)
	}
	if err := mgr.FlushCacheDB(ctx, cacheDBPath, opts3, map[string]string{"proxy": "node-b"}, false); err != nil {
		t.Fatalf("FlushCacheDB failed: %v", err)
	}
	if got := mgr.GroupStates()["proxy"]; got != "node-b" {
		t.Fatalf("expected selection proxy=node-b restored after FlushCacheDB, got %q", got)
	}
	if _, err := os.Stat(cacheDBPath); err != nil {
		t.Fatalf("expected fresh cache.db after FlushCacheDB restart: %v", err)
	}

	// 6. Close cleanly and verify traffic.json was flushed to disk.
	if err := mgr.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, engine.TrafficFileName)); err != nil {
		t.Fatalf("expected persisted traffic.json on Close: %v", err)
	}
}

func TestWindowsTUNBackoffRetryOnTransientBindHold(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()

	// Hold a loopback TCP port briefly for 80ms to simulate delayed Wintun handle release,
	// and verify isWindowsTUN=true automatically retries and succeeds.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	port := uint16(ln.Addr().(*net.TCPAddr).Port)
	go func() {
		time.Sleep(70 * time.Millisecond)
		_ = ln.Close()
	}()

	cfgJSON := fmt.Sprintf(`{
		"log": { "disabled": true },
		"inbounds": [
			{ "type": "mixed", "tag": "mixed-in", "listen": "127.0.0.1", "listen_port": %d }
		],
		"outbounds": [
			{ "type": "direct", "tag": "direct" }
		],
		"route": { "final": "direct" }
	}`, port)
	opts, err := engine.UnmarshalOptions(ctx, []byte(cfgJSON))
	if err != nil {
		t.Fatalf("UnmarshalOptions: %v", err)
	}

	mgr := engine.NewManager(engine.ManagerOptions{
		DataDir: dataDir,
		TUNRetryBackoffs: []time.Duration{
			50 * time.Millisecond,
			70 * time.Millisecond,
			100 * time.Millisecond,
			120 * time.Millisecond,
		},
	})
	defer mgr.Close()

	if err := mgr.Rebuild(ctx, opts, nil, true); err != nil {
		t.Fatalf("expected Rebuild with isWindowsTUN=true backoff retry to succeed, got: %v", err)
	}
}
