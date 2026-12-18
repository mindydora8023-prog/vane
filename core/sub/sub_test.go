package sub_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/engine"
	"github.com/vane-proxy/vane/core/sub"
)

func TestDetectRegionAndWordBoundaries(t *testing.T) {
	cases := []struct {
		name string
		want string
	}{
		{"🇭🇰 香港 IEPL 01", sub.RegionHK},
		{"[HK] BGP-02", sub.RegionHK},
		{"主力HK01专线", sub.RegionHK},
		{"Hong Kong Premium", sub.RegionHK},
		{"🇯🇵 东京 01", sub.RegionJP},
		{"JP_Osaka_03", sub.RegionJP},
		{"🇺🇸 美国硅谷 01", sub.RegionUS},
		{"US-West Los Angeles", sub.RegionUS},
		{"🇸🇬 狮城 BGP", sub.RegionSG},
		{"SG01-Direct", sub.RegionSG},
		{"🇹🇼 台北 Hinet", sub.RegionTW},
		{"TW-02", sub.RegionTW},
		{"🇰🇷 首尔 KT", sub.RegionKR},
		{"KR_ICN_01", sub.RegionKR},
		{"🇩🇪 法兰克福 01", sub.RegionDE},
		{"DE-FRA-02", sub.RegionDE},
		{"🇬🇧 伦敦 01", sub.RegionGB},
		{"UK-London-01", sub.RegionGB},
		{"GB_02", sub.RegionGB},
		{"🇦🇺 悉尼 Sydney 01", "AU"},
		{"🇲🇴 澳门 01", "MO"},
		{"🇨🇦 加拿大 01", "CA"},
		{"🇹🇭 泰国 01", "TH"},
		{"🇫🇷 法国 01", "FR"},
		{"🇲🇾 马来西亚 01", "MY"},
		{"🇻🇳 越南 01", "VN"},
		{"🇮🇩 印度尼西亚 01", "ID"},
		{"印度尼西亚 雅加达 01", "ID"},
		{"🇮🇳 印度 01", "IN"},
		{"🇳🇱 荷兰 01", "NL"},
		{"🇲🇽 墨西哥 01", "MX"},
		{"🇵🇭 菲律宾 01", "PH"},
		{"🇮🇹 意大利 01", "IT"},
		{"🇹🇷 土耳其 01", "TR"},
		{"🇦🇷 阿根廷 01", "AR"},
		{"🇳🇿 新西兰 01", "NZ"},
		{"新西兰 奥克兰 01", "NZ"},
		{"🇵🇰 巴基斯坦 01", "PK"},
		{"🇧🇷 巴西 01", "BR"},
		{"🇲🇻 马尔代夫 01", "MV"},
		{"🇬🇺 关岛 01", "GU"},
		// Anti-false-positive word boundary traps ("us", "de", "uk", "tw", "in", "it", "my" inside English words):
		{"Plus Status Bonus Focus Custom User", sub.RegionOther},
		{"Node Mode Code Debug Default Detour", sub.RegionOther},
		{"Ukulele Bulk Network Between", sub.RegionOther},
		{"Built In My Fast Proxy", sub.RegionOther},
		{"专线 BGP 高速 01", sub.RegionOther},
	}

	for _, tc := range cases {
		if got := sub.DetectRegion(tc.name); got != tc.want {
			t.Fatalf("DetectRegion(%q) = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestParseUserinfo(t *testing.T) {
	u := sub.ParseUserinfo("upload=1073741824; download=5368709120; total=107374182400; expire=1798761600")
	if u.Upload != 1073741824 || u.Download != 5368709120 || u.Total != 107374182400 || u.Expire != 1798761600 {
		t.Fatalf("unexpected UsageInfo: %+v", u)
	}
}

func TestClashYAMLAllProtocolsAndGracefulSkips(t *testing.T) {
	// Real 32-byte keys encoded for sing-box NewBox cryptographic validation:
	key32A := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	key32B := base64.StdEncoding.EncodeToString([]byte("fedcba9876543210fedcba9876543210"))
	key16 := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef"))
	realityPub := base64.RawURLEncoding.EncodeToString([]byte("abcdef0123456789abcdef0123456789"))

	clashYAML := `
port: 7890
proxies:
  - name: "🇭🇰 香港 VLESS Reality"
    type: vless
    server: hk.vless.example.com
    port: 443
    uuid: 11111111-2222-3333-4444-555555555555
    tls: true
    flow: xtls-rprx-vision
    servername: www.microsoft.com
    client-fingerprint: chrome
    reality-opts:
      public-key: ` + realityPub + `
      short-id: 0123456789abcdef

  - name: "🇯🇵 东京 VLESS WS"
    type: vless
    server: jp.vless.example.com
    port: 443
    uuid: 11111111-2222-3333-4444-555555555555
    tls: true
    servername: jp.vless.example.com
    network: ws
    ws-opts:
      path: "/ws?ed=2048"
      headers:
        Host: jp.vless.example.com

  - name: "🇺🇸 美西 Hysteria2"
    type: hysteria2
    server: us.hy2.example.com
    port: 443
    ports: "20000-20010,30000"
    password: hy2-strong-password
    up: "100 Mbps"
    down: "500 Mbps"
    obfs: salamander
    obfs-password: salamander-secret
    sni: us.hy2.example.com
    alpn: [h3]

  - name: "🇸🇬 新加坡 TUIC v5"
    type: tuic
    server: sg.tuic.example.com
    port: 8443
    uuid: 22222222-3333-4444-5555-666666666666
    password: tuic-password
    congestion-controller: bbr
    udp-relay-mode: native
    reduce-rtt: true
    heartbeat-interval: 10000
    sni: sg.tuic.example.com
    alpn: [h3]

  - name: "🇹🇼 台北 Trojan gRPC"
    type: trojan
    server: tw.trojan.example.com
    port: 443
    password: trojan-password
    sni: tw.trojan.example.com
    network: grpc
    grpc-opts:
      grpc-service-name: gunService

  - name: "🇰🇷 首尔 SS AEAD Obfs"
    type: ss
    server: kr.ss.example.com
    port: 8388
    cipher: aes-256-gcm
    password: ss-aead-password
    plugin: obfs
    plugin-opts:
      mode: tls
      host: www.bing.com

  - name: "🇩🇪 法兰克福 SS 2022"
    type: ss
    server: de.ss2022.example.com
    port: 9388
    cipher: 2022-blake3-aes-128-gcm
    password: "` + key16 + `"

  - name: "🇬🇧 伦敦 VMess HTTPUpgrade"
    type: vmess
    server: uk.vmess.example.com
    port: 443
    uuid: 33333333-4444-5555-6666-777777777777
    alterId: 0
    cipher: auto
    tls: true
    servername: uk.vmess.example.com
    network: httpupgrade
    httpupgrade-opts:
      host: uk.vmess.example.com
      path: /upgrade

  - name: "香港 AnyTLS"
    type: anytls
    server: hk.anytls.example.com
    port: 443
    password: anytls-password
    client-fingerprint: chrome
    sni: hk.anytls.example.com
    idle-session-check-interval: 30
    idle-session-timeout: 60
    min-idle-session: 2

  - name: "美西 WireGuard"
    type: wireguard
    server: 198.51.100.20
    port: 51820
    ip: 10.0.0.2
    ipv6: fd00::2
    private-key: "` + key32A + `"
    public-key: "` + key32B + `"
    pre-shared-key: "` + key32A + `"
    reserved: [1, 2, 3]
    mtu: 1408

  - name: "Plus Socks5"
    type: socks5
    server: 198.51.100.30
    port: 1080
    username: u1
    password: p1

  - name: "Status HTTPS Proxy"
    type: http
    server: http.proxy.example.com
    port: 8443
    username: u2
    password: p2
    tls: true
    sni: http.proxy.example.com

  # --- Unsupported / broken entries that MUST be skipped without failing ---
  - name: "Legacy Snell"
    type: snell
    server: snell.example.com
    port: 4433
    psk: secret

  - name: "Legacy SSR"
    type: ssr
    server: ssr.example.com
    port: 8388
    cipher: aes-256-cfb
    password: pw

  - name: "Xray XHTTP Node"
    type: vless
    server: xhttp.example.com
    port: 443
    uuid: 11111111-2222-3333-4444-555555555555
    network: xhttp

  - name: "SplitHTTP Node"
    type: vless
    server: split.example.com
    port: 443
    uuid: 11111111-2222-3333-4444-555555555555
    network: splithttp

  - name: "Broken Node Missing Server"
    type: trojan
    port: 443
    password: pw

proxy-groups:
  - name: IgnoredAirportGroup
    type: select
    proxies: ["Legacy Snell"]
rules:
  - MATCH,IgnoredAirportGroup
`

	ctx := context.Background()
	res, err := sub.ParseSubscription(ctx, []byte(clashYAML), "main", "主力")
	if err != nil {
		t.Fatalf("ParseSubscription Clash YAML failed: %v", err)
	}
	if len(res.Nodes) != 12 {
		t.Fatalf("got %d valid nodes, want 12; skipped=%+v", len(res.Nodes), res.Skipped)
	}
	if len(res.Skipped) != 5 {
		t.Fatalf("got %d skipped nodes, want 5: %+v", len(res.Skipped), res.Skipped)
	}

	assertAllOutboundsInstantiateInSingBox(t, ctx, res.Nodes)
}

func TestShareLinksPlainAndBase64AndSingBoxJSON(t *testing.T) {
	key32A := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	key32B := base64.StdEncoding.EncodeToString([]byte("fedcba9876543210fedcba9876543210"))
	key16 := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef"))
	realityPub := base64.RawURLEncoding.EncodeToString([]byte("abcdef0123456789abcdef0123456789"))

	ssSIP002 := "ss://" + base64.RawURLEncoding.EncodeToString([]byte("aes-256-gcm:sspass")) + "@203.0.113.1:8388/?plugin=obfs-local%3Bobfs%3Dhttp%3Bobfs-host%3Dexample.com#HK-01"
	ss2022 := "ss://2022-blake3-aes-128-gcm:" + key16 + "@203.0.113.2:8389#HK-01"
	vmessB64 := "vmess://" + base64.StdEncoding.EncodeToString([]byte(`{"v":"2","ps":"US-VMess","add":"vmess.example.com","port":"443","id":"11111111-2222-3333-4444-555555555555","aid":"0","scy":"auto","net":"ws","host":"vmess.example.com","path":"/v2","tls":"tls","sni":"vmess.example.com"}`))
	vmessXHTTP := "vmess://" + base64.StdEncoding.EncodeToString([]byte(`{"v":"2","ps":"Bad-VMess-XHTTP","add":"vmess.example.com","port":443,"id":"11111111-2222-3333-4444-555555555555","net":"xhttp"}`))

	uriLines := strings.Join([]string{
		"vless://11111111-2222-3333-4444-555555555555@vless.example.com:443?security=reality&flow=xtls-rprx-vision&sni=www.apple.com&fp=chrome&pbk=" + realityPub + "&sid=01ab#JP-VLESS",
		"hy2://hy2pw@hy2.example.com:8443/?sni=hy2.example.com&obfs=salamander&obfs-password=obfspw&mport=21000-21005#US-Hy2",
		"tuic://22222222-3333-4444-5555-666666666666:tuicpw@tuic.example.com:443?congestion_control=bbr&udp_relay_mode=native&sni=tuic.example.com&alpn=h3#SG-TUIC",
		"trojan://trojanpw@trojan.example.com:443?sni=trojan.example.com&type=ws&path=%2Ftj&host=trojan.example.com#TW-Trojan",
		ssSIP002,
		ss2022,
		vmessB64,
		"anytls://anypw@any.example.com:443?sni=any.example.com&fp=chrome&idle_session_timeout=45s&min_idle_session=1#KR-AnyTLS",
		"wireguard://" + urlQueryEscape(key32A) + "@198.51.100.40:51820?address=10.0.0.5%2F32&publickey=" + urlQueryEscape(key32B) + "&mtu=1400&reserved=0,0,0#DE-WG",
		"socks5://suser:spass@198.51.100.50:1080#GB-Socks",
		"https://huser:hpass@proxy.example.com:8443?sni=proxy.example.com#HK-HTTPS",
		// Skipped URIs:
		"vless://11111111-2222-3333-4444-555555555555@xhttp.example.com:443?type=xhttp&security=tls#XHTTP-Skip",
		vmessXHTTP,
		"ssr://dGVzdC1zc3I=#SSR-Skip",
		"snell://psk@1.2.3.4:4433#Snell-Skip",
	}, "\n")

	ctx := context.Background()

	// 1. Plaintext URI list
	plainRes, err := sub.ParseSubscription(ctx, []byte(uriLines), "subA", "A")
	if err != nil {
		t.Fatalf("ParseSubscription plaintext URIs: %v", err)
	}
	if len(plainRes.Nodes) != 11 || len(plainRes.Skipped) != 4 {
		t.Fatalf("plaintext URIs got %d nodes / %d skipped, want 11 / 4; skipped=%+v", len(plainRes.Nodes), len(plainRes.Skipped), plainRes.Skipped)
	}
	// Duplicate "HK-01" names must be disambiguated in ID & outbound tag:
	if plainRes.Nodes[4].ID != "subA:HK-01" || plainRes.Nodes[5].ID != "subA:HK-01#2" {
		t.Fatalf("duplicate node name disambiguation failed: %q vs %q", plainRes.Nodes[4].ID, plainRes.Nodes[5].ID)
	}
	assertAllOutboundsInstantiateInSingBox(t, ctx, plainRes.Nodes)

	// 2. Base64-encoded URI list
	b64Payload := base64.StdEncoding.EncodeToString([]byte(uriLines))
	b64Res, err := sub.ParseSubscription(ctx, []byte(b64Payload), "subB", "B")
	if err != nil || len(b64Res.Nodes) != 11 {
		t.Fatalf("ParseSubscription base64 URIs got %d nodes, err=%v", len(b64Res.Nodes), err)
	}

	// 3. Native sing-box JSON subscription
	singJSON := `{
		"outbounds": [
			{"type": "direct", "tag": "direct"},
			{"type": "selector", "tag": "proxy", "outbounds": ["HK-Trojan"]},
			{"type": "trojan", "tag": "HK-Trojan", "server": "tj.example.com", "server_port": 443, "password": "secret", "tls": {"enabled": true, "server_name": "tj.example.com"}},
			{"type": "shadowsocksr", "tag": "Old-SSR", "server": "1.2.3.4", "server_port": 8388}
		]
	}`
	jsonRes, err := sub.ParseSubscription(ctx, []byte(singJSON), "native", "原生")
	if err != nil {
		t.Fatalf("ParseSubscription sing-box JSON: %v", err)
	}
	if len(jsonRes.Nodes) != 1 || jsonRes.Nodes[0].Region != sub.RegionHK || len(jsonRes.Skipped) != 1 {
		t.Fatalf("unexpected sing-box JSON parse result: nodes=%+v skipped=%+v", jsonRes.Nodes, jsonRes.Skipped)
	}

	// 4. Inline node helper
	inlineNode, err := sub.ConvertInlineNode(ctx, "self-us-vps", "美西自建落地", "", "trojan://pw@us.self.example.com:443?sni=us.self.example.com#ignored", nil)
	if err != nil {
		t.Fatalf("ConvertInlineNode: %v", err)
	}
	if inlineNode.ID != "self-us-vps" || inlineNode.Region != sub.RegionUS || inlineNode.SourceBadge != "自建" {
		t.Fatalf("unexpected inline NodeSpec: %+v", inlineNode)
	}
}

func TestCacheStoreTraversalAndFaultTolerantRefresh(t *testing.T) {
	dir := t.TempDir()
	store, err := sub.NewCacheStore(dir)
	if err != nil {
		t.Fatalf("NewCacheStore: %v", err)
	}

	for _, badID := range []string{"", ".", "..", "../escape", `a\b`, "a/b", "a:b"} {
		if _, err := store.CachePath(badID); err == nil {
			t.Fatalf("CachePath(%q) unexpectedly succeeded", badID)
		}
	}

	var mode atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mode.Load() {
		case 0:
			w.Header().Set("Subscription-Userinfo", "upload=100; download=200; total=1000; expire=1900000000")
			w.Header().Set("ETag", `"v1-etag"`)
			_, _ = w.Write([]byte("trojan://pw1@hk.example.com:443?sni=hk.example.com#香港-01\nsocks5://198.51.100.10:1080#US-01\n"))
		case 1:
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("upstream timeout"))
		case 2:
			// HTTP 200 but 0 valid nodes (only unsupported SSR)
			_, _ = w.Write([]byte("ssr://dGVzdA==#OnlySSR\n"))
		case 3:
			// HTTP 200 captive portal HTML error page
			_, _ = w.Write([]byte("<!DOCTYPE html><html><body><a href=\"https://portal.example.com:8443/\">Login</a></body></html>"))
		}
	}))
	defer srv.Close()

	fetcher := sub.NewFetcher(store, srv.Client())
	prov := config.ProviderConfig{
		ID:    "main",
		Name:  "主力专线",
		Badge: "主力",
		URL:   srv.URL + "/api/v1/subscribe?token=SUPER_SECRET_SUB_TOKEN",
	}

	ctx := context.Background()

	// Step 1: Dead local proxy ("http://127.0.0.1:1") automatically falls back to direct and succeeds!
	cache1, err := fetcher.RefreshProvider(ctx, prov, "http://127.0.0.1:1")
	if err != nil {
		t.Fatalf("initial RefreshProvider with proxy fallback failed: %v", err)
	}
	if len(cache1.Nodes) != 2 || cache1.Usage.Total != 1000 {
		t.Fatalf("unexpected initial cache: %+v", cache1)
	}

	// Step 2: HTTP 502 failure MUST preserve cached 2 nodes on disk and redact token in error!
	mode.Store(1)
	preserved, err := fetcher.RefreshProvider(ctx, prov, "")
	if err == nil {
		t.Fatal("expected error on HTTP 502")
	}
	if strings.Contains(err.Error(), "SUPER_SECRET_SUB_TOKEN") {
		t.Fatalf("RefreshProvider error leaked secret token: %v", err)
	}
	if preserved == nil || len(preserved.Nodes) != 2 {
		t.Fatalf("RefreshProvider did not return preserved nodes on HTTP 502: %+v", preserved)
	}

	reloadedStore, err := sub.NewCacheStore(dir)
	if err != nil {
		t.Fatalf("reopen CacheStore: %v", err)
	}
	diskCache, err := reloadedStore.Load("main")
	if err != nil {
		t.Fatalf("Load from disk after HTTP 502: %v", err)
	}
	if len(diskCache.Nodes) != 2 {
		t.Fatalf("on-disk cache lost nodes after HTTP 502: got %d, want 2", len(diskCache.Nodes))
	}

	// Step 3: HTTP 200 with 0 valid nodes MUST also preserve cached 2 nodes on disk!
	mode.Store(2)
	if _, err := fetcher.RefreshProvider(ctx, prov, ""); err == nil {
		t.Fatal("expected error when subscription yields 0 valid nodes")
	}
	// Step 4: HTTP 200 HTML portal page MUST also preserve cached 2 nodes on disk!
	mode.Store(3)
	if _, err := fetcher.RefreshProvider(ctx, prov, ""); err == nil {
		t.Fatal("expected error when subscription returns HTML page")
	}

	diskCacheAfterZero, err := store.Load("main")
	if err != nil {
		t.Fatalf("Load after 0-node refreshes: %v", err)
	}
	if len(diskCacheAfterZero.Nodes) != 2 {
		t.Fatalf("on-disk cache lost nodes after 0-node refresh: got %d, want 2", len(diskCacheAfterZero.Nodes))
	}
	if diskCacheAfterZero.LastError == "" || strings.Contains(diskCacheAfterZero.LastError, "SUPER_SECRET_SUB_TOKEN") {
		t.Fatalf("unexpected LastError metadata: %q", diskCacheAfterZero.LastError)
	}
}

// assertAllOutboundsInstantiateInSingBox verifies not only engine.UnmarshalOptions,
// but also full engine.NewBox instantiation across all converted outbounds (without
// starting any inbound listener or touching host networking).
func assertAllOutboundsInstantiateInSingBox(t *testing.T, ctx context.Context, nodes []sub.NodeSpec) {
	t.Helper()
	outbounds := make([]json.RawMessage, 0, len(nodes)+1)
	outbounds = append(outbounds, json.RawMessage(`{"type":"direct","tag":"direct"}`))
	var endpoints []json.RawMessage
	for _, n := range nodes {
		if err := sub.ValidateNodeJSON(ctx, n.OutboundJSON, n.Endpoint); err != nil {
			t.Fatalf("node %q (%s, endpoint=%v) failed ValidateNodeJSON: %v\njson=%s", n.ID, n.Protocol, n.Endpoint, err, string(n.OutboundJSON))
		}
		if n.Endpoint {
			endpoints = append(endpoints, n.OutboundJSON)
			continue
		}
		outbounds = append(outbounds, n.OutboundJSON)
	}

	doc := map[string]any{
		"log": map[string]any{"disabled": true},
		"dns": map[string]any{
			"servers": []map[string]any{
				{"type": "local", "tag": "dns-local"},
			},
			"final": "dns-local",
		},
		"outbounds": outbounds,
		"route": map[string]any{
			"final":                   "direct",
			"default_domain_resolver": "dns-local",
		},
	}
	if len(endpoints) > 0 {
		doc["endpoints"] = endpoints
	}
	fullDoc, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("marshal full sing-box options: %v", err)
	}
	opts, err := engine.UnmarshalOptions(ctx, fullDoc)
	if err != nil {
		t.Fatalf("engine.UnmarshalOptions fullDoc failed: %v", err)
	}
	boxInstance, err := engine.NewBox(ctx, opts)
	if err != nil {
		t.Fatalf("engine.NewBox instantiation failed across converted outbounds: %v", err)
	}
	if err := boxInstance.Close(); err != nil {
		t.Fatalf("boxInstance.Close: %v", err)
	}
}

func urlQueryEscape(s string) string {
	r := strings.NewReplacer("+", "%2B", "/", "%2F", "=", "%3D")
	return r.Replace(s)
}

// buildTestECHConfigList constructs a valid RFC draft-ietf-tls-esni (0xfe0d)
// ECHConfigList wire payload accepted by Go 1.24 crypto/tls, uTLS, and sing-box.
func buildTestECHConfigList(publicName string) []byte {
	pubKey := make([]byte, 32)
	for i := range pubKey {
		pubKey[i] = byte(i + 1)
	}
	nameBytes := []byte(publicName)
	// ECHConfigContents:
	// config_id(1) + kem_id(2: 0x0020) + pubkey_len(2: 32) + pubkey(32) +
	// cipher_suites_len(2: 4) + kdf_id(2: 0x0001) + aead_id(2: 0x0001) +
	// maximum_name_length(1: 0) + public_name_len(1) + public_name + extensions_len(2: 0)
	var contents []byte
	contents = append(contents, 0x01)                   // config_id
	contents = append(contents, 0x00, 0x20)             // DHKEM_X25519_HKDF_SHA256
	contents = append(contents, 0x00, 0x20)             // pubkey len = 32
	contents = append(contents, pubKey...)              // 32-byte X25519 key
	contents = append(contents, 0x00, 0x04)             // cipher_suites len = 4
	contents = append(contents, 0x00, 0x01, 0x00, 0x01) // HKDF-SHA256 + AES-128-GCM
	contents = append(contents, 0x00)                   // max_name_len
	contents = append(contents, byte(len(nameBytes)))   // public_name len
	contents = append(contents, nameBytes...)
	contents = append(contents, 0x00, 0x00) // extensions len = 0

	var echConfig []byte
	echConfig = append(echConfig, 0xfe, 0x0d) // version 0xfe0d
	echConfig = append(echConfig, byte(len(contents)>>8), byte(len(contents)))
	echConfig = append(echConfig, contents...)

	var list []byte
	list = append(list, byte(len(echConfig)>>8), byte(len(echConfig)))
	list = append(list, echConfig...)
	return list
}

func TestClashAnyTLSUDPFalseECHProxyServerNameserverAndHosts(t *testing.T) {
	echWire := buildTestECHConfigList("public.ech.example.com")
	echB64 := base64.StdEncoding.EncodeToString(echWire)

	var lookupCalls atomic.Int32
	restore := sub.SetECHLookupFuncForTest(func(_ context.Context, domain string) ([]byte, error) {
		lookupCalls.Add(1)
		if domain == "cloudflare-ech.com" {
			return buildTestECHConfigList("cloudflare-ech.com"), nil
		}
		return nil, http.ErrMissingFile
	})
	defer restore()

	clashYAML := `
hosts:
  mapped.internal.sub: 198.51.100.77
dns:
  enable: true
  default-nameserver: [223.5.5.5, https://223.5.5.5/dns-query]
  proxy-server-nameserver:
    - udp://127.0.0.1:7874
    - 192.168.1.1
    - 223.5.5.5
    - https://223.5.5.5/dns-query
    - https://198.51.100.88:8446/dns-query/secret-sub-uuid
    - quic://dns.auth.example.com:8446/dns-query/secret-sub-uuid
proxies:
  - name: "🇹🇼 台湾 AnyTLS UDP-Disabled"
    type: anytls
    server: tw01.edge.example.com
    port: 27005
    password: anytls-secret-pw
    udp: false
    tfo: true
    sni: inner.sni.example.com
    alpn: [h2, http/1.1]
    client-fingerprint: chrome
    ech-opts:
      enable: true
      config: "` + echB64 + `"

  - name: "🇭🇰 香港 Hysteria2 PortHop ECH"
    type: hysteria2
    server: hk02.edge.example.com
    ports: "12001-13000"
    hop-interval: 30
    password: hy2-secret-pw
    up: "30 Mbps"
    down: "300 Mbps"
    sni: inner.hy2.example.com
    alpn: [h3]
    client-fingerprint: chrome
    ech-opts:
      enable: true
      config: "` + echB64 + `"

  - name: "🇩🇪 Cloudflare 德国 ECH QSN 01"
    type: vmess
    server: cf-de.edge.example.com
    port: 8443
    uuid: 11111111-2222-3333-4444-555555555555
    alterId: 0
    cipher: auto
    udp: true
    tls: true
    servername: nonexistent-inner-1.invalid.example
    network: ws
    ws-opts:
      path: /ws
      headers:
        Host: nonexistent-inner-1.invalid.example
    ech-opts:
      enable: true
      query-server-name: cloudflare-ech.com

  - name: "🇺🇸 Cloudflare 美国 ECH QSN 02"
    type: vmess
    server: cf-us.edge.example.com
    port: 8443
    uuid: 11111111-2222-3333-4444-555555555555
    alterId: 0
    cipher: auto
    udp: true
    tls: true
    servername: nonexistent-inner-2.invalid.example
    network: ws
    ech-opts:
      enable: true
      query-server-name: cloudflare-ech.com

  - name: "🇯🇵 静态Hosts映射 HTTPS Proxy"
    type: http
    server: mapped.internal.sub
    port: 8443
    udp: false
    tfo: true
    tls: true
`

	ctx := context.Background()
	res, err := sub.ParseSubscription(ctx, []byte(clashYAML), "yaoyao", "瑶瑶")
	if err != nil {
		t.Fatalf("ParseSubscription failed: %v", err)
	}
	if len(res.Skipped) != 0 || len(res.Nodes) != 5 {
		t.Fatalf("expected 5 valid nodes and 0 skipped, got %d valid / %d skipped: %+v", len(res.Nodes), len(res.Skipped), res.Skipped)
	}

	// Verify memoized ECH DNS lookup ran strictly once across both cloudflare-ech.com VMess nodes.
	if gotCalls := lookupCalls.Load(); gotCalls != 1 {
		t.Fatalf("expected memoized ECH lookup count = 1, got %d", gotCalls)
	}

	// Verify loopback (127.0.0.1:7874), private LAN (192.168.1.1), and redundant 223.5.5.5
	// were filtered out, retaining only the two external custom proxy-server-nameservers.
	if len(res.ProxyServerNameservers) != 2 ||
		!strings.HasPrefix(res.ProxyServerNameservers[0], "https://198.51.100.88:8446/dns-query/") ||
		!strings.HasPrefix(res.ProxyServerNameservers[1], "quic://dns.auth.example.com:8446/dns-query/") {
		t.Fatalf("unexpected ProxyServerNameservers: %+v", res.ProxyServerNameservers)
	}

	// Verify AnyTLS has tls.ech.config PEM and neither "network" nor "tcp_fast_open",
	// Hysteria2 has tls.ech.config PEM and NO "utls" (which would break QUIC),
	// and static hosts entry mapped server -> 198.51.100.77 while preserving server_name = mapped.internal.sub.
	var anyMap, hy2Map, httpMap map[string]any
	_ = json.Unmarshal(res.Nodes[0].OutboundJSON, &anyMap)
	_ = json.Unmarshal(res.Nodes[1].OutboundJSON, &hy2Map)
	_ = json.Unmarshal(res.Nodes[4].OutboundJSON, &httpMap)

	if _, hasNet := anyMap["network"]; hasNet {
		t.Fatalf("anytls outbound must not emit unknown network field: %s", string(res.Nodes[0].OutboundJSON))
	}
	if _, hasTFO := anyMap["tcp_fast_open"]; hasTFO {
		t.Fatalf("anytls outbound must not emit incompatible tcp_fast_open: %s", string(res.Nodes[0].OutboundJSON))
	}
	if !strings.Contains(string(res.Nodes[0].OutboundJSON), "-----BEGIN ECH CONFIGS-----") {
		t.Fatalf("anytls outbound missing ECH PEM config: %s", string(res.Nodes[0].OutboundJSON))
	}
	if strings.Contains(string(res.Nodes[1].OutboundJSON), `"utls"`) ||
		!strings.Contains(string(res.Nodes[1].OutboundJSON), "-----BEGIN ECH CONFIGS-----") {
		t.Fatalf("hysteria2 outbound must include ECH PEM without QUIC-incompatible utls: %s", string(res.Nodes[1].OutboundJSON))
	}
	if !strings.Contains(string(res.Nodes[2].OutboundJSON), "-----BEGIN ECH CONFIGS-----") {
		t.Fatalf("vmess query-server-name outbound missing resolved ECH PEM: %s", string(res.Nodes[2].OutboundJSON))
	}
	if httpMap["server"] != "198.51.100.77" || httpMap["tcp_fast_open"] != true {
		t.Fatalf("unexpected hosts-mapped http outbound: %s", string(res.Nodes[4].OutboundJSON))
	}
	if _, hasNet := httpMap["network"]; hasNet {
		t.Fatalf("http outbound must not emit unknown network field: %s", string(res.Nodes[4].OutboundJSON))
	}
	httpTLS, _ := httpMap["tls"].(map[string]any)
	if httpTLS["server_name"] != "mapped.internal.sub" {
		t.Fatalf("expected hosts-mapped node to preserve original hostname as TLS server_name, got %+v", httpTLS)
	}

	// Verify URI `?ech=` support across share links too!
	uriPayload := strings.Join([]string{
		"anytls://pw@any.example.com:443?sni=inner.example.com&fp=chrome&ech=" + urlQueryEscape(echB64) + "#HK-AnyTLS-URI",
		"vless://11111111-2222-3333-4444-555555555555@vl.example.com:443?security=tls&sni=inner.vl.example.com&ech=cloudflare-ech.com%2Bhttps%3A%2F%2F223.5.5.5%2Fdns-query#US-VLESS-ECH",
	}, "\n")
	uriRes, uerr := sub.ParseSubscription(ctx, []byte(uriPayload), "urisub", "URI")
	if uerr != nil || len(uriRes.Nodes) != 2 {
		t.Fatalf("URI ECH parse failed: err=%v nodes=%d skipped=%+v", uerr, len(uriRes.Nodes), uriRes.Skipped)
	}

	assertAllOutboundsInstantiateInSingBox(t, ctx, append(res.Nodes, uriRes.Nodes...))
}

func TestClashYAMLRetainsDialerProxyReferences(t *testing.T) {
	ctx := context.Background()
	clashYAML := `
proxies:
  - name: "ISP-Exit-A"
    type: http
    server: 198.51.100.20
    port: 8080
    username: isp-user
    password: isp-pass
    dialer-proxy: "VPS-Relay-A"
  - name: "VPS-Relay-A"
    type: http
    server: 203.0.113.10
    port: 8080
    username: relay-user
    password: relay-pass
  - name: "Plain-Exit"
    type: http
    server: 192.0.2.30
    port: 8080
`
	res, err := sub.ParseSubscription(ctx, []byte(clashYAML), "private", "自用")
	if err != nil {
		t.Fatalf("ParseSubscription: %v", err)
	}
	if len(res.Skipped) != 0 || len(res.Nodes) != 3 {
		t.Fatalf("expected 3 valid nodes and no skips, got nodes=%d skipped=%+v", len(res.Nodes), res.Skipped)
	}
	wantDialer := map[string]string{
		"ISP-Exit-A":  "VPS-Relay-A",
		"VPS-Relay-A": "",
		"Plain-Exit":  "",
	}
	for _, node := range res.Nodes {
		want, ok := wantDialer[node.Name]
		if !ok {
			t.Fatalf("unexpected parsed node %q", node.Name)
		}
		if node.DialerProxy != want {
			t.Errorf("node %q DialerProxy = %q, want %q", node.Name, node.DialerProxy, want)
		}
		if strings.Contains(string(node.OutboundJSON), "dialer-proxy") {
			t.Errorf("node %q leaked Clash dialer-proxy into sing-box outbound: %s", node.Name, node.OutboundJSON)
		}
	}
	cacheBytes, err := json.Marshal(sub.ProviderCache{
		SchemaVersion: sub.CurrentCacheSchemaVersion,
		ProviderID:    "private",
		Nodes:         res.Nodes,
	})
	if err != nil {
		t.Fatalf("marshal provider cache: %v", err)
	}
	if !strings.Contains(string(cacheBytes), `"dialerProxy":"VPS-Relay-A"`) {
		t.Fatalf("provider cache lost dialer-proxy reference: %s", cacheBytes)
	}
	var restored sub.ProviderCache
	if err := json.Unmarshal(cacheBytes, &restored); err != nil {
		t.Fatalf("unmarshal provider cache: %v", err)
	}
	if len(restored.Nodes) != 3 || restored.Nodes[0].DialerProxy != "VPS-Relay-A" {
		t.Fatalf("provider cache round-trip lost dialer-proxy: %+v", restored.Nodes)
	}
	assertAllOutboundsInstantiateInSingBox(t, ctx, res.Nodes)
}
