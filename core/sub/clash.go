package sub

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

var reLeadingInt = regexp.MustCompile(`^\s*(\d+)`)

type clashDNSSpec struct {
	ProxyServerNameserver []any `yaml:"proxy-server-nameserver"`
}

type clashDocument struct {
	Hosts   map[string]any `yaml:"hosts"`
	DNS     clashDNSSpec   `yaml:"dns"`
	Proxies []yaml.Node    `yaml:"proxies"`
}

func parseClashYAML(ctx context.Context, raw []byte, sourceID, sourceBadge string) (ParseResult, error) {
	var doc clashDocument
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return ParseResult{}, fmt.Errorf("sub: decode clash yaml: %w", err)
	}
	if len(doc.Proxies) == 0 {
		return ParseResult{}, nil
	}

	namer := newNodeDisambiguator(sourceID)
	badge := effectiveBadge(sourceBadge, sourceID)
	staticHosts := extractClashHosts(doc.Hosts)
	echRes := newECHResolver()
	res := ParseResult{
		ProxyServerNameservers: extractProxyServerNameservers(doc.DNS.ProxyServerNameserver),
	}

	for i := range doc.Proxies {
		var m map[string]any
		if err := doc.Proxies[i].Decode(&m); err != nil || len(m) == 0 {
			res.Skipped = append(res.Skipped, SkippedItem{
				Name:     fmt.Sprintf("proxy-%d", i+1),
				Protocol: "unknown",
				Reason:   "malformed YAML proxy entry",
			})
			continue
		}

		name := strVal(m, "name")
		if name == "" {
			name = fmt.Sprintf("proxy-%d", i+1)
		}
		rawType := strings.ToLower(strVal(m, "type"))
		if rawType == "" {
			res.Skipped = append(res.Skipped, SkippedItem{
				Name:     name,
				Protocol: "unknown",
				Reason:   "missing proxy type",
			})
			continue
		}

		if len(staticHosts) > 0 {
			origSrv := strings.Trim(strings.TrimSpace(strVal(m, "server")), ".")
			if mappedIP, ok := staticHosts[strings.ToLower(origSrv)]; ok {
				if strVal(m, "sni") == "" && strVal(m, "servername") == "" {
					m["servername"] = origSrv
				}
				m["server"] = mappedIP
			}
		}

		proto, outMap, err := convertClashProxy(ctx, echRes, m, rawType)
		if err != nil {
			res.Skipped = append(res.Skipped, SkippedItem{
				Name:     name,
				Protocol: rawType,
				Reason:   err.Error(),
			})
			continue
		}

		nodeID := namer.nextID(name)
		outMap["tag"] = nodeID
		outBytes, err := json.Marshal(outMap)
		if err != nil {
			res.Skipped = append(res.Skipped, SkippedItem{
				Name:     name,
				Protocol: proto,
				Reason:   err.Error(),
			})
			continue
		}
		if err := ValidateOutboundJSON(ctx, outBytes); err != nil {
			res.Skipped = append(res.Skipped, SkippedItem{
				Name:     name,
				Protocol: proto,
				Reason:   err.Error(),
			})
			continue
		}

		udpDisabled := outboundMapDisablesUDP(outMap)
		if rawUDP, exists := m["udp"]; exists && !toBool(rawUDP) {
			udpDisabled = true
		}
		dialerProxy := strings.TrimSpace(strVal(m, "dialer-proxy"))

		res.Nodes = append(res.Nodes, NodeSpec{
			ID:           nodeID,
			Name:         name,
			SourceID:     sourceID,
			SourceBadge:  badge,
			Protocol:     proto,
			Region:       DetectRegion(name),
			UDPDisabled:  udpDisabled,
			DialerProxy:  dialerProxy,
			OutboundJSON: json.RawMessage(outBytes),
		})
	}
	return res, nil
}

func convertClashProxy(ctx context.Context, echRes *echResolver, m map[string]any, rawType string) (string, map[string]any, error) {
	switch rawType {
	case "snell", "ssr", "hysteria":
		return rawType, nil, fmt.Errorf("unsupported protocol %q", rawType)
	}

	server := strVal(m, "server")
	if server == "" {
		return rawType, nil, fmt.Errorf("missing server host")
	}
	server = strings.TrimPrefix(strings.TrimSuffix(server, "]"), "[")
	port := uint16Val(m, "port")

	switch rawType {
	case "vless":
		if port == 0 {
			return "vless", nil, fmt.Errorf("missing or invalid server port")
		}
		uuid := strVal(m, "uuid")
		if uuid == "" {
			return "vless", nil, fmt.Errorf("vless requires uuid")
		}
		out := map[string]any{
			"type":        "vless",
			"server":      server,
			"server_port": port,
			"uuid":        uuid,
		}
		if flow := strVal(m, "flow"); flow != "" {
			out["flow"] = flow
		}
		if pe := clashPacketEncoding(m); pe != "" {
			out["packet_encoding"] = pe
		}
		tlsObj, err := clashTLSOptionsWithUTLS(ctx, echRes, m, false, true)
		if err != nil {
			return "vless", nil, err
		}
		if tlsObj != nil {
			out["tls"] = tlsObj
		}
		tr, err := clashV2RayTransport(m)
		if err != nil {
			return "vless", nil, err
		}
		if tr != nil {
			out["transport"] = tr
		}
		applyClashDialerFlags(m, out)
		return "vless", out, nil

	case "hysteria2", "hy2":
		portsRaw := strVal(m, "ports")
		ranges, firstHopPort, err := normalizeHy2Ports(portsRaw)
		if err != nil {
			return "hysteria2", nil, err
		}
		if port == 0 {
			port = firstHopPort
		}
		if port == 0 && len(ranges) == 0 {
			return "hysteria2", nil, fmt.Errorf("hysteria2 missing port and ports")
		}
		password := strVal(m, "password")
		if password == "" {
			password = strVal(m, "auth-str")
		}
		if password == "" {
			return "hysteria2", nil, fmt.Errorf("hysteria2 requires password")
		}
		out := map[string]any{
			"type":        "hysteria2",
			"server":      server,
			"server_port": port,
			"password":    password,
		}
		if len(ranges) > 0 {
			out["server_ports"] = ranges
		}
		if hopInt := intVal(m, "hop-interval"); hopInt > 0 {
			out["hop_interval"] = fmt.Sprintf("%ds", hopInt)
		}
		if up := parseMbps(m["up"]); up > 0 {
			out["up_mbps"] = up
		}
		if down := parseMbps(m["down"]); down > 0 {
			out["down_mbps"] = down
		}
		if obfs := strings.ToLower(strVal(m, "obfs")); obfs != "" && obfs != "none" {
			if obfs != "salamander" {
				return "hysteria2", nil, fmt.Errorf("unsupported hysteria2 obfs %q", obfs)
			}
			obfsPw := strVal(m, "obfs-password")
			if obfsPw == "" {
				return "hysteria2", nil, fmt.Errorf("hysteria2 salamander requires obfs-password")
			}
			out["obfs"] = map[string]any{
				"type":     "salamander",
				"password": obfsPw,
			}
		}
		tlsObj, err := clashTLSOptionsWithUTLS(ctx, echRes, m, true, false)
		if err != nil {
			return "hysteria2", nil, err
		}
		out["tls"] = tlsObj
		return "hysteria2", out, nil

	case "tuic":
		if port == 0 {
			return "tuic", nil, fmt.Errorf("missing or invalid server port")
		}
		uuid := strVal(m, "uuid")
		if uuid == "" {
			return "tuic", nil, fmt.Errorf("tuic v5 requires uuid (tuic v4 token is unsupported)")
		}
		out := map[string]any{
			"type":        "tuic",
			"server":      server,
			"server_port": port,
			"uuid":        uuid,
		}
		if pw := strVal(m, "password"); pw != "" {
			out["password"] = pw
		}
		if cc := normalizeCongestionControl(firstNonEmpty(strVal(m, "congestion-controller"), strVal(m, "congestion_control"))); cc != "" {
			out["congestion_control"] = cc
		}
		if mode := strings.ToLower(firstNonEmpty(strVal(m, "udp-relay-mode"), strVal(m, "udp_relay_mode"))); mode != "" {
			if mode != "native" && mode != "quic" {
				return "tuic", nil, fmt.Errorf("unsupported tuic udp-relay-mode %q", mode)
			}
			out["udp_relay_mode"] = mode
		}
		if boolVal(m, "udp-over-stream") {
			out["udp_over_stream"] = true
		}
		if boolVal(m, "reduce-rtt") || boolVal(m, "fast-open") {
			out["zero_rtt_handshake"] = true
		}
		if hbMs := intVal(m, "heartbeat-interval"); hbMs > 0 {
			out["heartbeat"] = fmt.Sprintf("%dms", hbMs)
		}
		tlsObj, err := clashTLSOptionsWithUTLS(ctx, echRes, m, true, false)
		if err != nil {
			return "tuic", nil, err
		}
		out["tls"] = tlsObj
		return "tuic", out, nil

	case "trojan":
		if port == 0 {
			return "trojan", nil, fmt.Errorf("missing or invalid server port")
		}
		pw := strVal(m, "password")
		if pw == "" {
			return "trojan", nil, fmt.Errorf("trojan requires password")
		}
		out := map[string]any{
			"type":        "trojan",
			"server":      server,
			"server_port": port,
			"password":    pw,
		}
		tlsObj, err := clashTLSOptionsWithUTLS(ctx, echRes, m, true, true)
		if err != nil {
			return "trojan", nil, err
		}
		if tlsObj != nil {
			out["tls"] = tlsObj
		}
		tr, err := clashV2RayTransport(m)
		if err != nil {
			return "trojan", nil, err
		}
		if tr != nil {
			out["transport"] = tr
		}
		applyClashDialerFlags(m, out)
		return "trojan", out, nil

	case "ss", "shadowsocks":
		if port == 0 {
			return "shadowsocks", nil, fmt.Errorf("missing or invalid server port")
		}
		method, err := normalizeSSCipher(firstNonEmpty(strVal(m, "cipher"), strVal(m, "method")))
		if err != nil {
			return "shadowsocks", nil, err
		}
		pw := strVal(m, "password")
		if pw == "" && method != "none" {
			return "shadowsocks", nil, fmt.Errorf("shadowsocks requires password")
		}
		out := map[string]any{
			"type":        "shadowsocks",
			"server":      server,
			"server_port": port,
			"method":      method,
			"password":    pw,
		}
		pluginName, pluginOpts, err := clashSSPlugin(m)
		if err != nil {
			return "shadowsocks", nil, err
		}
		if pluginName != "" {
			out["plugin"] = pluginName
			if pluginOpts != "" {
				out["plugin_opts"] = pluginOpts
			}
		}
		if boolVal(m, "udp-over-tcp") {
			uot := map[string]any{"enabled": true}
			if v := intVal(m, "udp-over-tcp-version"); v == 1 || v == 2 {
				uot["version"] = v
			}
			out["udp_over_tcp"] = uot
		}
		applyClashDialerFlags(m, out)
		return "shadowsocks", out, nil

	case "vmess":
		if port == 0 {
			return "vmess", nil, fmt.Errorf("missing or invalid server port")
		}
		uuid := strVal(m, "uuid")
		if uuid == "" {
			return "vmess", nil, fmt.Errorf("vmess requires uuid")
		}
		security := strings.ToLower(strVal(m, "cipher"))
		if security == "" {
			security = "auto"
		}
		out := map[string]any{
			"type":        "vmess",
			"server":      server,
			"server_port": port,
			"uuid":        uuid,
			"security":    security,
		}
		if aid := intVal(m, "alterId"); aid > 0 {
			out["alter_id"] = aid
		}
		if boolVal(m, "global-padding") {
			out["global_padding"] = true
		}
		if boolVal(m, "authenticated-length") {
			out["authenticated_length"] = true
		}
		if pe := clashPacketEncoding(m); pe != "" {
			out["packet_encoding"] = pe
		}
		tlsObj, err := clashTLSOptionsWithUTLS(ctx, echRes, m, false, true)
		if err != nil {
			return "vmess", nil, err
		}
		if tlsObj != nil {
			out["tls"] = tlsObj
		}
		tr, err := clashV2RayTransport(m)
		if err != nil {
			return "vmess", nil, err
		}
		if tr != nil {
			out["transport"] = tr
		}
		applyClashDialerFlags(m, out)
		return "vmess", out, nil

	case "anytls":
		if port == 0 {
			return "anytls", nil, fmt.Errorf("missing or invalid server port")
		}
		pw := strVal(m, "password")
		if pw == "" {
			return "anytls", nil, fmt.Errorf("anytls requires password")
		}
		out := map[string]any{
			"type":        "anytls",
			"server":      server,
			"server_port": port,
			"password":    pw,
		}
		if iv := parseSecondsOrDuration(m["idle-session-check-interval"]); iv != "" {
			out["idle_session_check_interval"] = iv
		}
		if to := parseSecondsOrDuration(m["idle-session-timeout"]); to != "" {
			out["idle_session_timeout"] = to
		}
		if minIdle := intVal(m, "min-idle-session"); minIdle > 0 {
			out["min_idle_session"] = minIdle
		}
		tlsObj, err := clashTLSOptionsWithUTLS(ctx, echRes, m, true, true)
		if err != nil {
			return "anytls", nil, err
		}
		if tlsObj != nil {
			out["tls"] = tlsObj
		}
		// Note: sing-box v1.12.25 AnyTLSOutboundOptions has no "network" field, and
		// anytls.NewOutbound explicitly forbids tcp_fast_open.
		return "anytls", out, nil

	case "wireguard", "wg":
		privKey := firstNonEmpty(strVal(m, "private-key"), strVal(m, "private_key"))
		if privKey == "" {
			return "wireguard", nil, fmt.Errorf("wireguard requires private-key")
		}
		var localAddrs []string
		for _, field := range []string{"ip", "ipv6"} {
			if rawIP := strVal(m, field); rawIP != "" {
				for _, part := range strings.Split(rawIP, ",") {
					if strings.TrimSpace(part) == "" {
						continue
					}
					pfx, err := normalizeCIDRPrefix(part)
					if err != nil {
						return "wireguard", nil, err
					}
					localAddrs = append(localAddrs, pfx)
				}
			}
		}
		if len(localAddrs) == 0 {
			return "wireguard", nil, fmt.Errorf("wireguard requires local ip or ipv6 address")
		}

		pubKey := firstNonEmpty(strVal(m, "public-key"), strVal(m, "peer-public-key"), strVal(m, "peer_public_key"))
		psk := firstNonEmpty(strVal(m, "pre-shared-key"), strVal(m, "preshared-key"), strVal(m, "pre_shared_key"))
		reserved, err := parseWGReserved(m["reserved"])
		if err != nil {
			return "wireguard", nil, err
		}

		// Support Clash Meta multi-peer syntax if top-level public-key is omitted.
		if pubKey == "" {
			if peersSlice, ok := m["peers"].([]any); ok && len(peersSlice) > 0 {
				if firstPeer, ok := peersSlice[0].(map[string]any); ok {
					if ps := strVal(firstPeer, "server"); ps != "" {
						server = strings.TrimPrefix(strings.TrimSuffix(ps, "]"), "[")
					}
					if pp := uint16Val(firstPeer, "port"); pp != 0 {
						port = pp
					}
					pubKey = firstNonEmpty(strVal(firstPeer, "public-key"), strVal(firstPeer, "public_key"))
					if psk == "" {
						psk = firstNonEmpty(strVal(firstPeer, "pre-shared-key"), strVal(firstPeer, "preshared-key"))
					}
					if len(reserved) == 0 {
						reserved, err = parseWGReserved(firstPeer["reserved"])
						if err != nil {
							return "wireguard", nil, err
						}
					}
				}
			}
		}
		if port == 0 {
			return "wireguard", nil, fmt.Errorf("wireguard missing server port")
		}
		if pubKey == "" {
			return "wireguard", nil, fmt.Errorf("wireguard requires public-key")
		}

		out := map[string]any{
			"type":            "wireguard",
			"server":          server,
			"server_port":     port,
			"local_address":   localAddrs,
			"private_key":     privKey,
			"peer_public_key": pubKey,
		}
		if psk != "" {
			out["pre_shared_key"] = psk
		}
		if len(reserved) > 0 {
			out["reserved"] = reserved
		}
		if mtu := intVal(m, "mtu"); mtu > 0 {
			out["mtu"] = uint32(mtu)
		}
		return "wireguard", out, nil

	case "socks5", "socks":
		if port == 0 {
			return "socks", nil, fmt.Errorf("missing or invalid server port")
		}
		if boolVal(m, "tls") {
			return "socks", nil, fmt.Errorf("socks5 with tls is unsupported by sing-box")
		}
		out := map[string]any{
			"type":        "socks",
			"server":      server,
			"server_port": port,
			"version":     "5",
		}
		if u := strVal(m, "username"); u != "" {
			out["username"] = u
		}
		if p := strVal(m, "password"); p != "" {
			out["password"] = p
		}
		applyClashDialerFlags(m, out)
		return "socks", out, nil

	case "http":
		if port == 0 {
			return "http", nil, fmt.Errorf("missing or invalid server port")
		}
		out := map[string]any{
			"type":        "http",
			"server":      server,
			"server_port": port,
		}
		if u := strVal(m, "username"); u != "" {
			out["username"] = u
		}
		if p := strVal(m, "password"); p != "" {
			out["password"] = p
		}
		if hdrs := mapStrSliceVal(m["headers"]); len(hdrs) > 0 {
			out["headers"] = hdrs
		}
		if boolVal(m, "tls") {
			tlsObj, err := clashTLSOptionsWithUTLS(ctx, echRes, m, true, true)
			if err != nil {
				return "http", nil, err
			}
			if tlsObj != nil {
				out["tls"] = tlsObj
			}
		}
		// HTTPOutboundOptions has no "network" field (TCP-only); apply TFO only.
		applyClashTFOFlag(m, out)
		return "http", out, nil

	default:
		return rawType, nil, fmt.Errorf("unsupported proxy protocol %q", rawType)
	}
}

// --- Shared protocol builders (used by both Clash YAML and URI converters) ---

type tlsParams struct {
	enabled            bool
	sni                string
	insecure           bool
	disableSNI         bool
	alpn               []string
	fingerprint        string
	realityEnabled     bool
	realityPubKey      string
	realityShortID     string
	echEnabled         bool
	echConfig          string
	echQueryServerName string
}

func buildTLSOptions(ctx context.Context, echRes *echResolver, p tlsParams) (map[string]any, error) {
	if !p.enabled && !p.realityEnabled && p.realityPubKey == "" && !p.echEnabled {
		return nil, nil
	}
	tlsMap := map[string]any{
		"enabled": true,
	}
	sni := strings.TrimSpace(p.sni)
	if sni != "" {
		tlsMap["server_name"] = sni
	}
	if p.insecure {
		tlsMap["insecure"] = true
	}
	if p.disableSNI {
		tlsMap["disable_sni"] = true
	}
	if len(p.alpn) > 0 {
		tlsMap["alpn"] = p.alpn
	}

	fp := strings.TrimSpace(p.fingerprint)
	hasReality := p.realityEnabled || strings.TrimSpace(p.realityPubKey) != ""
	if hasReality {
		pbk := normalizeRealityPublicKey(p.realityPubKey)
		if pbk == "" {
			return nil, fmt.Errorf("reality enabled without public_key")
		}
		reality := map[string]any{
			"enabled":    true,
			"public_key": pbk,
		}
		if sid := strings.TrimSpace(p.realityShortID); sid != "" {
			reality["short_id"] = sid
		}
		tlsMap["reality"] = reality
		if fp == "" {
			fp = "chrome"
		}
	} else if p.echEnabled {
		rawCfg := strings.TrimSpace(p.echConfig)
		if rawCfg != "" {
			pemStr, err := normalizeECHConfigPEM(rawCfg)
			if err != nil {
				return nil, err
			}
			tlsMap["ech"] = map[string]any{
				"enabled": true,
				"config":  []string{pemStr},
			}
		} else {
			qsn := strings.TrimSpace(p.echQueryServerName)
			lookupDomain := firstNonEmpty(qsn, sni)
			var resolvedPEM string
			if lookupDomain != "" && echRes != nil {
				resolvedPEM, _ = echRes.lookupPEM(ctx, lookupDomain)
			}
			if resolvedPEM != "" {
				tlsMap["ech"] = map[string]any{
					"enabled": true,
					"config":  []string{resolvedPEM},
				}
			} else if qsn == "" || strings.EqualFold(qsn, sni) {
				tlsMap["ech"] = map[string]any{
					"enabled": true,
				}
			}
		}
	}
	if fp != "" {
		tlsMap["utls"] = map[string]any{
			"enabled":     true,
			"fingerprint": fp,
		}
	}
	return tlsMap, nil
}

func clashTLSOptionsWithUTLS(ctx context.Context, echRes *echResolver, m map[string]any, defaultEnabled bool, allowUTLS bool) (map[string]any, error) {
	enabled := defaultEnabled || boolVal(m, "tls")
	var (
		realityEnabled bool
		pbk            string
		sid            string
		echEnabled     bool
		echCfg         string
		echQSN         string
	)
	if rMap, ok := m["reality-opts"].(map[string]any); ok && len(rMap) > 0 {
		realityEnabled = true
		enabled = true
		pbk = firstNonEmpty(strVal(rMap, "public-key"), strVal(rMap, "public_key"))
		sid = firstNonEmpty(strVal(rMap, "short-id"), strVal(rMap, "short_id"))
	}
	if eMap, ok := m["ech-opts"].(map[string]any); ok && len(eMap) > 0 {
		if boolVal(eMap, "enable") || boolVal(eMap, "enabled") {
			echEnabled = true
			enabled = true
			if lines, isSlice := eMap["config"].([]any); isSlice {
				var parts []string
				for _, it := range lines {
					if s := strings.TrimSpace(fmt.Sprint(it)); s != "" {
						parts = append(parts, s)
					}
				}
				echCfg = strings.Join(parts, "\n")
			} else {
				echCfg = strVal(eMap, "config")
			}
			echQSN = firstNonEmpty(strVal(eMap, "query-server-name"), strVal(eMap, "query_server_name"))
		}
	}
	var fp string
	if allowUTLS {
		fp = firstNonEmpty(strVal(m, "client-fingerprint"), strVal(m, "fingerprint"))
	}
	return buildTLSOptions(ctx, echRes, tlsParams{
		enabled:            enabled,
		sni:                firstNonEmpty(strVal(m, "servername"), strVal(m, "sni")),
		insecure:           boolVal(m, "skip-cert-verify"),
		disableSNI:         boolVal(m, "disable-sni"),
		alpn:               strSliceVal(m, "alpn"),
		fingerprint:        fp,
		realityEnabled:     realityEnabled,
		realityPubKey:      pbk,
		realityShortID:     sid,
		echEnabled:         echEnabled,
		echConfig:          echCfg,
		echQueryServerName: echQSN,
	})
}

type transportParams struct {
	network             string
	headerType          string
	path                string
	host                string
	hosts               []string
	headers             map[string][]string
	method              string
	serviceName         string
	maxEarlyData        int
	earlyDataHeaderName string
}

func buildV2RayTransport(p transportParams) (map[string]any, error) {
	netType := strings.ToLower(strings.TrimSpace(p.network))
	switch netType {
	case "", "tcp", "raw":
		if strings.EqualFold(strings.TrimSpace(p.headerType), "http") {
			netType = "http"
		} else {
			return nil, nil
		}
	case "xhttp", "splithttp":
		return nil, fmt.Errorf("unsupported transport network %q", netType)
	case "kcp", "mkcp":
		return nil, fmt.Errorf("unsupported transport network %q", netType)
	}

	switch netType {
	case "ws", "websocket":
		tr := map[string]any{"type": "ws"}
		cleanPath, ed := splitWSEarlyData(p.path)
		if cleanPath != "" {
			tr["path"] = cleanPath
		}
		hdrs := cloneHeaders(p.headers)
		if p.host != "" && len(hdrs["Host"]) == 0 && len(hdrs["host"]) == 0 {
			hdrs["Host"] = []string{p.host}
		}
		delete(hdrs, "host")
		if len(hdrs) > 0 {
			tr["headers"] = hdrs
		}
		maxED := p.maxEarlyData
		edHeader := p.earlyDataHeaderName
		if ed > 0 && maxED == 0 {
			maxED = ed
			if edHeader == "" {
				edHeader = "Sec-WebSocket-Protocol"
			}
		}
		if maxED > 0 {
			tr["max_early_data"] = uint32(maxED)
		}
		if edHeader != "" {
			tr["early_data_header_name"] = edHeader
		}
		return tr, nil

	case "grpc":
		tr := map[string]any{"type": "grpc"}
		svc := strings.TrimPrefix(strings.TrimSpace(p.serviceName), "/")
		if svc != "" {
			tr["service_name"] = svc
		}
		return tr, nil

	case "httpupgrade":
		tr := map[string]any{"type": "httpupgrade"}
		if p.host != "" {
			tr["host"] = p.host
		}
		if p.path != "" {
			tr["path"] = p.path
		}
		if len(p.headers) > 0 {
			tr["headers"] = p.headers
		}
		return tr, nil

	case "http", "h2":
		tr := map[string]any{"type": "http"}
		hosts := p.hosts
		if len(hosts) == 0 && p.host != "" {
			for _, h := range strings.Split(p.host, ",") {
				if th := strings.TrimSpace(h); th != "" {
					hosts = append(hosts, th)
				}
			}
		}
		if len(hosts) > 0 {
			tr["host"] = hosts
		}
		if p.path != "" {
			tr["path"] = p.path
		}
		if p.method != "" {
			tr["method"] = p.method
		}
		if len(p.headers) > 0 {
			tr["headers"] = p.headers
		}
		return tr, nil

	case "quic":
		return map[string]any{"type": "quic"}, nil

	default:
		return nil, fmt.Errorf("unsupported transport network %q", netType)
	}
}

func clashV2RayTransport(m map[string]any) (map[string]any, error) {
	netType := strings.ToLower(strVal(m, "network"))
	p := transportParams{network: netType}

	switch netType {
	case "ws", "websocket":
		if opts, ok := m["ws-opts"].(map[string]any); ok {
			p.path = strVal(opts, "path")
			p.headers = mapStrSliceVal(opts["headers"])
			if h := firstHeaderHost(p.headers); h != "" {
				p.host = h
			}
			p.maxEarlyData = intVal(opts, "max-early-data")
			p.earlyDataHeaderName = strVal(opts, "early-data-header-name")
			if boolVal(opts, "v2ray-http-upgrade") {
				p.network = "httpupgrade"
			}
		} else {
			p.path = strVal(m, "ws-path")
			p.headers = mapStrSliceVal(m["ws-headers"])
		}

	case "grpc":
		if opts, ok := m["grpc-opts"].(map[string]any); ok {
			p.serviceName = firstNonEmpty(strVal(opts, "grpc-service-name"), strVal(opts, "service-name"))
		}

	case "httpupgrade":
		if opts, ok := m["httpupgrade-opts"].(map[string]any); ok {
			p.host = strVal(opts, "host")
			p.path = strVal(opts, "path")
			p.headers = mapStrSliceVal(opts["headers"])
		} else if opts, ok := m["ws-opts"].(map[string]any); ok {
			p.path = strVal(opts, "path")
			p.headers = mapStrSliceVal(opts["headers"])
			p.host = firstNonEmpty(strVal(opts, "host"), firstHeaderHost(p.headers))
		}

	case "h2":
		if opts, ok := m["h2-opts"].(map[string]any); ok {
			p.hosts = strSliceVal(opts, "host")
			p.path = strVal(opts, "path")
		}

	case "http":
		if opts, ok := m["http-opts"].(map[string]any); ok {
			p.method = strVal(opts, "method")
			paths := strSliceVal(opts, "path")
			if len(paths) > 0 {
				p.path = paths[0]
			}
			p.headers = mapStrSliceVal(opts["headers"])
			if hosts, ok := p.headers["Host"]; ok {
				p.hosts = hosts
				delete(p.headers, "Host")
			}
		}
	}
	return buildV2RayTransport(p)
}

func splitWSEarlyData(rawPath string) (cleanPath string, earlyData int) {
	if rawPath == "" {
		return "", 0
	}
	qIdx := strings.IndexByte(rawPath, '?')
	if qIdx < 0 {
		return rawPath, 0
	}
	base := rawPath[:qIdx]
	query := rawPath[qIdx+1:]
	var kept []string
	for _, part := range strings.Split(query, "&") {
		k, v, ok := strings.Cut(part, "=")
		if ok && strings.EqualFold(k, "ed") {
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				earlyData = n
				continue
			}
		}
		if part != "" {
			kept = append(kept, part)
		}
	}
	if len(kept) == 0 {
		if base == "" {
			return "/", earlyData
		}
		return base, earlyData
	}
	return base + "?" + strings.Join(kept, "&"), earlyData
}

var supportedSSCiphers = map[string]string{
	"none":                          "none",
	"plain":                         "none",
	"dummy":                         "none",
	"aes-128-gcm":                   "aes-128-gcm",
	"aes-192-gcm":                   "aes-192-gcm",
	"aes-256-gcm":                   "aes-256-gcm",
	"chacha20-ietf-poly1305":        "chacha20-ietf-poly1305",
	"chacha20-poly1305":             "chacha20-ietf-poly1305",
	"xchacha20-ietf-poly1305":       "xchacha20-ietf-poly1305",
	"xchacha20-poly1305":            "xchacha20-ietf-poly1305",
	"2022-blake3-aes-128-gcm":       "2022-blake3-aes-128-gcm",
	"2022-blake3-aes-256-gcm":       "2022-blake3-aes-256-gcm",
	"2022-blake3-chacha20-poly1305": "2022-blake3-chacha20-poly1305",
	"aes-128-ctr":                   "aes-128-ctr",
	"aes-192-ctr":                   "aes-192-ctr",
	"aes-256-ctr":                   "aes-256-ctr",
	"aes-128-cfb":                   "aes-128-cfb",
	"aes-192-cfb":                   "aes-192-cfb",
	"aes-256-cfb":                   "aes-256-cfb",
	"rc4-md5":                       "rc4-md5",
	"chacha20-ietf":                 "chacha20-ietf",
	"xchacha20":                     "xchacha20",
}

func normalizeSSCipher(raw string) (string, error) {
	key := strings.ToLower(strings.TrimSpace(raw))
	if key == "" {
		return "", fmt.Errorf("shadowsocks missing cipher")
	}
	if norm, ok := supportedSSCiphers[key]; ok {
		return norm, nil
	}
	return "", fmt.Errorf("unsupported shadowsocks cipher %q", raw)
}

func clashSSPlugin(m map[string]any) (pluginName, pluginOpts string, err error) {
	rawPlugin := strings.ToLower(strVal(m, "plugin"))
	if rawPlugin == "" {
		return "", "", nil
	}
	optsMap, _ := m["plugin-opts"].(map[string]any)

	switch rawPlugin {
	case "obfs", "obfs-local", "simple-obfs":
		mode := strings.ToLower(strVal(optsMap, "mode"))
		if mode == "" {
			mode = "http"
		}
		if mode != "http" && mode != "tls" {
			return "", "", fmt.Errorf("unsupported obfs-local mode %q", mode)
		}
		parts := []string{"obfs=" + mode}
		if host := strVal(optsMap, "host"); host != "" {
			parts = append(parts, "obfs-host="+host)
		}
		return "obfs-local", strings.Join(parts, ";"), nil

	case "v2ray-plugin":
		mode := strings.ToLower(strVal(optsMap, "mode"))
		if mode == "" {
			mode = "websocket"
		}
		if mode != "websocket" && mode != "quic" {
			return "", "", fmt.Errorf("unsupported v2ray-plugin mode %q", mode)
		}
		parts := []string{"mode=" + mode}
		if host := strVal(optsMap, "host"); host != "" {
			parts = append(parts, "host="+host)
		}
		if path := strVal(optsMap, "path"); path != "" {
			parts = append(parts, "path="+path)
		}
		if boolVal(optsMap, "tls") {
			parts = append(parts, "tls")
		}
		if _, hasMux := optsMap["mux"]; hasMux && !boolVal(optsMap, "mux") {
			parts = append(parts, "mux=0")
		}
		return "v2ray-plugin", strings.Join(parts, ";"), nil

	default:
		return "", "", fmt.Errorf("unsupported shadowsocks plugin %q", rawPlugin)
	}
}

func parseWGReserved(v any) ([]int, error) {
	if v == nil {
		return nil, nil
	}
	switch val := v.(type) {
	case string:
		s := strings.TrimSpace(val)
		if s == "" {
			return nil, nil
		}
		if strings.Contains(s, ",") {
			parts := strings.Split(s, ",")
			if len(parts) != 3 {
				return nil, fmt.Errorf("wireguard reserved expects 3 bytes, got %d", len(parts))
			}
			out := make([]int, 3)
			for i, p := range parts {
				b, err := strconv.Atoi(strings.TrimSpace(p))
				if err != nil || b < 0 || b > 255 {
					return nil, fmt.Errorf("invalid wireguard reserved byte %q", p)
				}
				out[i] = b
			}
			return out, nil
		}
		decoded, err := base64.StdEncoding.DecodeString(s)
		if err != nil {
			decoded, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(s, "="))
			if err != nil {
				return nil, fmt.Errorf("invalid wireguard reserved %q", s)
			}
		}
		if len(decoded) != 3 {
			return nil, fmt.Errorf("wireguard reserved base64 must decode to 3 bytes, got %d", len(decoded))
		}
		return []int{int(decoded[0]), int(decoded[1]), int(decoded[2])}, nil

	case []any:
		if len(val) == 0 {
			return nil, nil
		}
		if len(val) != 3 {
			return nil, fmt.Errorf("wireguard reserved expects 3 bytes, got %d", len(val))
		}
		out := make([]int, 3)
		for i, item := range val {
			b, ok := toInt(item)
			if !ok || b < 0 || b > 255 {
				return nil, fmt.Errorf("invalid wireguard reserved element %v", item)
			}
			out[i] = b
		}
		return out, nil

	default:
		return nil, fmt.Errorf("unsupported wireguard reserved type %T", v)
	}
}

func applyClashDialerFlags(m map[string]any, out map[string]any) {
	if rawUDP, exists := m["udp"]; exists && !toBool(rawUDP) {
		out["network"] = "tcp"
	}
	applyClashTFOFlag(m, out)
}

func applyClashTFOFlag(m map[string]any, out map[string]any) {
	if boolVal(m, "tfo") || boolVal(m, "fast-open") {
		out["tcp_fast_open"] = true
	}
}

func clashPacketEncoding(m map[string]any) string {
	if pe := strings.ToLower(strVal(m, "packet-encoding")); pe == "xudp" || pe == "packetaddr" {
		return pe
	}
	if boolVal(m, "xudp") {
		return "xudp"
	}
	if boolVal(m, "packet-addr") {
		return "packetaddr"
	}
	return ""
}

func normalizeCongestionControl(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "bbr":
		return "bbr"
	case "cubic":
		return "cubic"
	case "new_reno", "new-reno", "newreno":
		return "new_reno"
	default:
		return ""
	}
}

func parseMbps(v any) int {
	if v == nil {
		return 0
	}
	if n, ok := toInt(v); ok && n > 0 {
		return n
	}
	if s, ok := v.(string); ok {
		if m := reLeadingInt.FindStringSubmatch(s); len(m) == 2 {
			if n, err := strconv.Atoi(m[1]); err == nil && n > 0 {
				return n
			}
		}
	}
	return 0
}

func parseSecondsOrDuration(v any) string {
	if v == nil {
		return ""
	}
	if n, ok := toInt(v); ok && n > 0 {
		return fmt.Sprintf("%ds", n)
	}
	if s, ok := v.(string); ok {
		ts := strings.TrimSpace(s)
		if ts == "" {
			return ""
		}
		if n, err := strconv.Atoi(ts); err == nil && n > 0 {
			return fmt.Sprintf("%ds", n)
		}
		if d, err := time.ParseDuration(ts); err == nil && d > 0 {
			return d.String()
		}
	}
	return ""
}

// --- Map value extraction helpers ---

func strVal(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	switch val := v.(type) {
	case string:
		return strings.TrimSpace(val)
	case int:
		return strconv.Itoa(val)
	case int64:
		return strconv.FormatInt(val, 10)
	case float64:
		return strconv.FormatInt(int64(val), 10)
	case bool:
		return strconv.FormatBool(val)
	default:
		return strings.TrimSpace(fmt.Sprint(val))
	}
}

func intVal(m map[string]any, key string) int {
	if m == nil {
		return 0
	}
	n, _ := toInt(m[key])
	return n
}

func uint16Val(m map[string]any, key string) uint16 {
	n := intVal(m, key)
	if n <= 0 || n > 65535 {
		return 0
	}
	return uint16(n)
}

func boolVal(m map[string]any, key string) bool {
	if m == nil {
		return false
	}
	return toBool(m[key])
}

func toInt(v any) (int, bool) {
	switch val := v.(type) {
	case int:
		return val, true
	case int64:
		return int(val), true
	case uint64:
		return int(val), true
	case float64:
		return int(val), true
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(val))
		return n, err == nil
	default:
		return 0, false
	}
}

func toBool(v any) bool {
	switch val := v.(type) {
	case bool:
		return val
	case int:
		return val != 0
	case string:
		s := strings.ToLower(strings.TrimSpace(val))
		return s == "true" || s == "1" || s == "yes"
	default:
		return false
	}
}

func strSliceVal(m map[string]any, key string) []string {
	if m == nil {
		return nil
	}
	raw, ok := m[key]
	if !ok || raw == nil {
		return nil
	}
	switch val := raw.(type) {
	case string:
		var out []string
		for _, p := range strings.Split(val, ",") {
			if t := strings.TrimSpace(p); t != "" {
				out = append(out, t)
			}
		}
		return out
	case []string:
		return append([]string(nil), val...)
	case []any:
		var out []string
		for _, item := range val {
			if s := strings.TrimSpace(fmt.Sprint(item)); s != "" {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

func mapStrSliceVal(raw any) map[string][]string {
	m, ok := raw.(map[string]any)
	if !ok || len(m) == 0 {
		return nil
	}
	out := make(map[string][]string, len(m))
	for k, v := range m {
		tk := strings.TrimSpace(k)
		if tk == "" || v == nil {
			continue
		}
		switch val := v.(type) {
		case string:
			if tv := strings.TrimSpace(val); tv != "" {
				out[tk] = []string{tv}
			}
		case []any:
			var list []string
			for _, item := range val {
				if tv := strings.TrimSpace(fmt.Sprint(item)); tv != "" {
					list = append(list, tv)
				}
			}
			if len(list) > 0 {
				out[tk] = list
			}
		default:
			if tv := strings.TrimSpace(fmt.Sprint(val)); tv != "" {
				out[tk] = []string{tv}
			}
		}
	}
	return out
}

func cloneHeaders(src map[string][]string) map[string][]string {
	out := make(map[string][]string, len(src))
	for k, v := range src {
		out[k] = append([]string(nil), v...)
	}
	return out
}

func firstHeaderHost(hdrs map[string][]string) string {
	for k, vals := range hdrs {
		if strings.EqualFold(k, "Host") && len(vals) > 0 {
			return vals[0]
		}
	}
	return ""
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}
