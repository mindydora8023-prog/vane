package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"testing"
	"time"

	"github.com/sagernet/sing-box/adapter"
	C "github.com/sagernet/sing-box/constant"
)

type stubOutbound struct {
	adapter.Outbound
	tag  string
	typ  string
}

func (o *stubOutbound) Tag() string  { return o.tag }
func (o *stubOutbound) Type() string { return o.typ }

type stubOutboundGroup struct {
	stubOutbound
	now string
	all []string
}

func (g *stubOutboundGroup) Selected(string) adapter.Outbound {
	if g.now == "" {
		return nil
	}
	return &stubOutbound{tag: g.now}
}
func (g *stubOutboundGroup) AttachConnection(io.Closer) func() { return func() {} }
func (g *stubOutboundGroup) All() []string { return g.all }

type stubOutboundManager struct {
	adapter.OutboundManager
	outbounds map[string]adapter.Outbound
	def       adapter.Outbound
}

func (m *stubOutboundManager) Outbound(tag string) (adapter.Outbound, bool) {
	ob, ok := m.outbounds[tag]
	return ob, ok
}

func (m *stubOutboundManager) Default() adapter.Outbound {
	return m.def
}

func TestResolveRuntimeChainFallbackWhenGroupNowEmpty(t *testing.T) {
	nodeA := &stubOutbound{tag: "p-a3aca93d:us-home-01", typ: "anytls"}
	nodeB := &stubOutbound{tag: "p-a3aca93d:us-home-02", typ: "anytls"}
	autoUnprobed := &stubOutboundGroup{
		stubOutbound: stubOutbound{tag: "auto", typ: C.TypeURLTest},
		now:          "",
		all:          []string{nodeA.tag, nodeB.tag},
	}
	aiUnprobed := &stubOutboundGroup{
		stubOutbound: stubOutbound{tag: "ai", typ: C.TypeURLTest},
		now:          "",
		all:          []string{"", nodeB.tag, nodeA.tag},
	}
	autoProbed := &stubOutboundGroup{
		stubOutbound: stubOutbound{tag: "auto-probed", typ: C.TypeURLTest},
		now:          nodeB.tag,
		all:          []string{nodeA.tag, nodeB.tag},
	}
	proxyToAuto := &stubOutboundGroup{
		stubOutbound: stubOutbound{tag: "proxy", typ: C.TypeSelector},
		now:          "auto",
		all:          []string{"auto", "ai", nodeA.tag, nodeB.tag},
	}
	emptyGroup := &stubOutboundGroup{
		stubOutbound: stubOutbound{tag: "empty-group", typ: C.TypeURLTest},
		now:          "",
		all:          nil,
	}
	cycleA := &stubOutboundGroup{
		stubOutbound: stubOutbound{tag: "cycle-a", typ: C.TypeURLTest},
		now:          "",
		all:          []string{"cycle-b"},
	}
	cycleB := &stubOutboundGroup{
		stubOutbound: stubOutbound{tag: "cycle-b", typ: C.TypeURLTest},
		now:          "",
		all:          []string{"cycle-a"},
	}

	mgr := &stubOutboundManager{
		def: proxyToAuto,
		outbounds: map[string]adapter.Outbound{
			nodeA.tag:        nodeA,
			nodeB.tag:        nodeB,
			autoUnprobed.tag: autoUnprobed,
			aiUnprobed.tag:   aiUnprobed,
			autoProbed.tag:   autoProbed,
			proxyToAuto.tag:  proxyToAuto,
			emptyGroup.tag:   emptyGroup,
			cycleA.tag:       cycleA,
			cycleB.tag:       cycleB,
		},
	}

	t.Run("selector_to_unprobed_urltest_falls_back_to_first_leaf", func(t *testing.T) {
		chains, leaf, leafType := resolveRuntimeChain(mgr, proxyToAuto)
		wantChains := []string{"proxy", "auto", nodeA.tag}
		if !reflect.DeepEqual(chains, wantChains) || leaf != nodeA.tag || leafType != "anytls" {
			t.Fatalf("got chains=%v leaf=%q type=%q; want chains=%v leaf=%q type=anytls",
				chains, leaf, leafType, wantChains, nodeA.tag)
		}
	})

	t.Run("custom_urltest_group_skips_empty_and_resolves_leaf", func(t *testing.T) {
		chains, leaf, leafType := resolveRuntimeChain(mgr, aiUnprobed)
		wantChains := []string{"ai", nodeB.tag}
		if !reflect.DeepEqual(chains, wantChains) || leaf != nodeB.tag || leafType != "anytls" {
			t.Fatalf("got chains=%v leaf=%q type=%q; want chains=%v leaf=%q type=anytls",
				chains, leaf, leafType, wantChains, nodeB.tag)
		}
	})

	t.Run("probed_urltest_prefers_now_over_first_member", func(t *testing.T) {
		chains, leaf, leafType := resolveRuntimeChain(mgr, autoProbed)
		wantChains := []string{"auto-probed", nodeB.tag}
		if !reflect.DeepEqual(chains, wantChains) || leaf != nodeB.tag || leafType != "anytls" {
			t.Fatalf("got chains=%v leaf=%q type=%q; want chains=%v leaf=%q type=anytls",
				chains, leaf, leafType, wantChains, nodeB.tag)
		}
	})

	t.Run("empty_group_terminates_cleanly", func(t *testing.T) {
		chains, leaf, _ := resolveRuntimeChain(mgr, emptyGroup)
		wantChains := []string{"empty-group"}
		if !reflect.DeepEqual(chains, wantChains) || leaf != "empty-group" {
			t.Fatalf("got chains=%v leaf=%q; want chains=%v leaf=empty-group", chains, leaf, wantChains)
		}
	})

	t.Run("cycle_in_fallback_breaks_cleanly", func(t *testing.T) {
		chains, leaf, _ := resolveRuntimeChain(mgr, cycleA)
		wantChains := []string{"cycle-a", "cycle-b"}
		if !reflect.DeepEqual(chains, wantChains) || leaf != "cycle-b" {
			t.Fatalf("got chains=%v leaf=%q; want chains=%v leaf=cycle-b", chains, leaf, wantChains)
		}
	})
}

func TestLiveURLTestBeforeProbeResolvesLeafOutbound(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve upstream port: %v", err)
	}
	upstreamPort := uint16(ln.Addr().(*net.TCPAddr).Port)
	_ = ln.Close()

	upCfg := fmt.Sprintf(`{
		"log": { "disabled": true },
		"inbounds": [{ "type": "socks", "tag": "socks-in", "listen": "127.0.0.1", "listen_port": %d }],
		"outbounds": [{ "type": "direct", "tag": "direct" }],
		"route": { "final": "direct" }
	}`, upstreamPort)
	upOpts, err := UnmarshalOptions(ctx, []byte(upCfg))
	if err != nil {
		t.Fatalf("unmarshal upstream: %v", err)
	}
	upBox, err := NewBox(ctx, upOpts)
	if err != nil {
		t.Fatalf("NewBox upstream: %v", err)
	}
	if err := upBox.Start(); err != nil {
		t.Fatalf("Start upstream: %v", err)
	}
	defer upBox.Close()

	releaseProbe := make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("/slow_probe_204", func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-releaseProbe:
		case <-r.Context().Done():
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/payload", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("leaf-ok"))
	})
	targetSrv := httptest.NewServer(mux)
	defer targetSrv.Close()
	defer close(releaseProbe)

	ln2, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve mixed port: %v", err)
	}
	mixedPort := uint16(ln2.Addr().(*net.TCPAddr).Port)
	_ = ln2.Close()

	doc := map[string]any{
		"log": map[string]any{"disabled": true},
		"inbounds": []map[string]any{
			{"type": "mixed", "tag": "mixed-in", "listen": "127.0.0.1", "listen_port": mixedPort},
		},
		"outbounds": []map[string]any{
			{"type": "direct", "tag": "direct"},
			{
				"type":      "selector",
				"tag":       "proxy",
				"outbounds": []string{"auto", "leaf-node-1"},
				"default":   "auto",
			},
			{
				"type":      "urltest",
				"tag":       "auto",
				"outbounds": []string{"leaf-node-1"},
				"url":       targetSrv.URL + "/slow_probe_204",
				"interval":  "10m",
			},
			{
				"type":        "socks",
				"tag":         "leaf-node-1",
				"server":      "127.0.0.1",
				"server_port": upstreamPort,
			},
		},
		"route": map[string]any{
			"final": "proxy",
		},
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("marshal config: %v", err)
	}
	opts, err := UnmarshalOptions(ctx, raw)
	if err != nil {
		t.Fatalf("UnmarshalOptions: %v", err)
	}

	mgr := NewManager(ManagerOptions{DataDir: dataDir})
	defer mgr.Close()
	if err := mgr.Rebuild(ctx, opts, nil, false); err != nil {
		t.Fatalf("Rebuild: %v", err)
	}

	proxyURL, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", mixedPort))
	client := &http.Client{
		Transport: &http.Transport{
			Proxy:             http.ProxyURL(proxyURL),
			DisableKeepAlives: true,
		},
		Timeout: 5 * time.Second,
	}
	resp, err := client.Get(targetSrv.URL + "/payload")
	if err != nil {
		t.Fatalf("GET /payload via unprobed urltest failed: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	client.CloseIdleConnections()
	if string(body) != "leaf-ok" {
		t.Fatalf("unexpected body %q", string(body))
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if len(mgr.Tracker().Connections().Closed) > 0 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	conns := mgr.Tracker().Connections()
	var payloadRec *ConnectionRecord
	for i := range conns.Closed {
		if conns.Closed[i].Outbound != "" {
			rec := conns.Closed[i]
			payloadRec = &rec
			break
		}
	}
	if payloadRec == nil {
		for i := range conns.Active {
			rec := conns.Active[i]
			payloadRec = &rec
			break
		}
	}
	if payloadRec == nil {
		t.Fatal("expected tracked connection record")
	}
	if payloadRec.Outbound != "leaf-node-1" {
		t.Fatalf("expected Outbound=leaf-node-1 when urltest Now()==\"\", got Outbound=%q Chains=%v",
			payloadRec.Outbound, payloadRec.Chains)
	}
	wantChains := []string{"proxy", "auto", "leaf-node-1"}
	if !reflect.DeepEqual(payloadRec.Chains, wantChains) {
		t.Fatalf("expected Chains=%v, got %v", wantChains, payloadRec.Chains)
	}
}
