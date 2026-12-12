package sub

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
)

var recognizedURISchemes = map[string]struct{}{
	"vless":     {},
	"vmess":     {},
	"trojan":    {},
	"hy2":       {},
	"hysteria2": {},
	"tuic":      {},
	"ss":        {},
	"ssr":       {},
	"snell":     {},
	"anytls":    {},
	"wireguard": {},
	"wg":        {},
	"socks":     {},
	"socks5":    {},
	"socks5h":   {},
	"http":      {},
	"https":     {},
	"hysteria":  {},
}

func looksLikeURIList(text string) bool {
	found := 0
	for _, rawLine := range strings.Split(text, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
			continue
		}
		idx := strings.Index(line, "://")
		if idx <= 0 {
			return false
		}
		scheme := strings.ToLower(line[:idx])
		if _, ok := recognizedURISchemes[scheme]; !ok {
			return false
		}
		found++
	}
	return found > 0
}

func parseURIList(ctx context.Context, text, sourceID, sourceBadge string) ParseResult {
	namer := newNodeDisambiguator(sourceID)
	badge := effectiveBadge(sourceBadge, sourceID)
	echRes := newECHResolver()
	var res ParseResult

	lineNum := 0
	for _, rawLine := range strings.Split(text, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
			continue
		}
		lineNum++
		name, proto, outMap, err := convertSingleURI(ctx, line, echRes)
		if err != nil {
			if name == "" {
				name = fmt.Sprintf("uri-%d", lineNum)
			}
			if proto == "" {
				proto = extractScheme(line)
			}
			res.Skipped = append(res.Skipped, SkippedItem{
				Name:     name,
				Protocol: proto,
				Reason:   err.Error(),
			})
			continue
		}
		if name == "" {
			name = fmt.Sprintf("%s-%d", proto, lineNum)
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

		res.Nodes = append(res.Nodes, NodeSpec{
			ID:           nodeID,
			Name:         name,
			SourceID:     sourceID,
			SourceBadge:  badge,
			Protocol:     proto,
			Region:       DetectRegion(name),
			OutboundJSON: json.RawMessage(outBytes),
		})
	}
	return res
}

func convertSingleURI(ctx context.Context, rawURI string, echRes *echResolver) (name string, protocol string, outbound map[string]any, err error) {
	scheme := extractScheme(rawURI)
	if scheme == "" {
		return "", "unknown", nil, fmt.Errorf("missing URI scheme")
	}

	switch scheme {
	case "ssr", "snell", "hysteria":
		return extractFragmentName(rawURI), scheme, nil, fmt.Errorf("unsupported protocol %q", scheme)
	case "vmess":
		return parseVMessURI(ctx, rawURI, echRes)
	case "ss":
		return parseShadowsocksURI(rawURI)
	}

	u, parseErr := url.Parse(rawURI)
	if parseErr != nil {
		return extractFragmentName(rawURI), scheme, nil, fmt.Errorf("invalid %s URI", scheme)
	}
	name = strings.TrimSpace(u.Fragment)
	if unescaped, uerr := url.QueryUnescape(name); uerr == nil && strings.TrimSpace(unescaped) != "" {
		name = strings.TrimSpace(unescaped)
	}

	host := strings.TrimSpace(u.Hostname())
	if host == "" {
		return name, scheme, nil, fmt.Errorf("missing server host")
	}
	var port uint16
	if pStr := u.Port(); pStr != "" {
		p, perr := parsePortUint16(pStr)
		if perr != nil {
			return name, scheme, nil, perr
		}
		port = p
	}
	q := u.Query()

	switch scheme {
	case "vless":
		if port == 0 {
			return name, "vless", nil, fmt.Errorf("vless missing port")
		}
		uuid := uriUsername(u)
		if uuid == "" {
			return name, "vless", nil, fmt.Errorf("vless requires uuid")
		}
		out := map[string]any{
			"type":        "vless",
			"server":      host,
			"server_port": port,
			"uuid":        uuid,
		}
		if flow := strings.TrimSpace(q.Get("flow")); flow != "" {
			out["flow"] = flow
		}
		if pe := strings.ToLower(strings.TrimSpace(firstQuery(q, "packetEncoding", "packet_encoding"))); pe == "xudp" || pe == "packetaddr" {
			out["packet_encoding"] = pe
		}
		sec := strings.ToLower(strings.TrimSpace(q.Get("security")))
		echOn, echCfg, echQSN := parseURIQueryECH(q.Get("ech"))
		tlsObj, terr := buildTLSOptions(ctx, echRes, tlsParams{
			enabled:            sec == "tls" || sec == "xtls" || sec == "reality" || echOn,
			sni:                firstQuery(q, "sni", "peer"),
			insecure:           queryBool(q, "allowInsecure", "insecure"),
			alpn:               splitCSV(q.Get("alpn")),
			fingerprint:        firstQuery(q, "fp", "fingerprint"),
			realityEnabled:     sec == "reality",
			realityPubKey:      firstQuery(q, "pbk", "publicKey", "public_key"),
			realityShortID:     firstQuery(q, "sid", "shortId", "short_id"),
			echEnabled:         echOn,
			echConfig:          echCfg,
			echQueryServerName: echQSN,
		})
		if terr != nil {
			return name, "vless", nil, terr
		}
		if tlsObj != nil {
			out["tls"] = tlsObj
		}
		tr, trErr := buildV2RayTransport(transportParams{
			network:     firstQuery(q, "type", "net"),
			headerType:  firstQuery(q, "headerType", "header_type"),
			path:        q.Get("path"),
			host:        firstQuery(q, "host", "authority"),
			serviceName: firstQuery(q, "serviceName", "service_name"),
		})
		if trErr != nil {
			return name, "vless", nil, trErr
		}
		if tr != nil {
			out["transport"] = tr
		}
		return defaultNodeName(name, host, port), "vless", out, nil

	case "hy2", "hysteria2":
		mport := firstQuery(q, "mport", "ports")
		ranges, firstHopPort, herr := normalizeHy2Ports(mport)
		if herr != nil {
			return name, "hysteria2", nil, herr
		}
		if port == 0 {
			port = firstHopPort
		}
		if port == 0 && len(ranges) == 0 {
			port = 443
		}
		pw := uriFullUserpass(u)
		if pw == "" {
			pw = firstQuery(q, "auth", "password")
		}
		if pw == "" {
			return name, "hysteria2", nil, fmt.Errorf("hysteria2 requires password")
		}
		out := map[string]any{
			"type":        "hysteria2",
			"server":      host,
			"server_port": port,
			"password":    pw,
		}
		if len(ranges) > 0 {
			out["server_ports"] = ranges
		}
		if up := parseMbps(firstQuery(q, "upmbps", "up")); up > 0 {
			out["up_mbps"] = up
		}
		if down := parseMbps(firstQuery(q, "downmbps", "down")); down > 0 {
			out["down_mbps"] = down
		}
		if obfs := strings.ToLower(strings.TrimSpace(q.Get("obfs"))); obfs != "" && obfs != "none" {
			if obfs != "salamander" {
				return name, "hysteria2", nil, fmt.Errorf("unsupported hysteria2 obfs %q", obfs)
			}
			obfsPw := firstQuery(q, "obfs-password", "obfs_password")
			if obfsPw == "" {
				return name, "hysteria2", nil, fmt.Errorf("hysteria2 salamander requires obfs-password")
			}
			out["obfs"] = map[string]any{
				"type":     "salamander",
				"password": obfsPw,
			}
		}
		echOn, echCfg, echQSN := parseURIQueryECH(q.Get("ech"))
		tlsObj, terr := buildTLSOptions(ctx, echRes, tlsParams{
			enabled:            true,
			sni:                firstQuery(q, "sni", "peer"),
			insecure:           queryBool(q, "insecure", "allowInsecure"),
			alpn:               splitCSV(q.Get("alpn")),
			echEnabled:         echOn,
			echConfig:          echCfg,
			echQueryServerName: echQSN,
		})
		if terr != nil {
			return name, "hysteria2", nil, terr
		}
		out["tls"] = tlsObj
		return defaultNodeName(name, host, port), "hysteria2", out, nil

	case "tuic":
		if port == 0 {
			return name, "tuic", nil, fmt.Errorf("tuic missing port")
		}
		uuid := uriUsername(u)
		pw := uriPassword(u)
		if pw == "" {
			pw = q.Get("password")
		}
		if uuid == "" {
			return name, "tuic", nil, fmt.Errorf("tuic v5 requires uuid")
		}
		out := map[string]any{
			"type":        "tuic",
			"server":      host,
			"server_port": port,
			"uuid":        uuid,
		}
		if pw != "" {
			out["password"] = pw
		}
		if cc := normalizeCongestionControl(firstQuery(q, "congestion_control", "congestion-control")); cc != "" {
			out["congestion_control"] = cc
		}
		if mode := strings.ToLower(firstQuery(q, "udp_relay_mode", "udp-relay-mode")); mode != "" {
			if mode != "native" && mode != "quic" {
				return name, "tuic", nil, fmt.Errorf("unsupported tuic udp_relay_mode %q", mode)
			}
			out["udp_relay_mode"] = mode
		}
		if queryBool(q, "udp_over_stream") {
			out["udp_over_stream"] = true
		}
		if queryBool(q, "zero_rtt", "allow_rtt", "reduce_rtt") {
			out["zero_rtt_handshake"] = true
		}
		echOn, echCfg, echQSN := parseURIQueryECH(q.Get("ech"))
		tlsObj, terr := buildTLSOptions(ctx, echRes, tlsParams{
			enabled:            true,
			sni:                firstQuery(q, "sni", "peer"),
			insecure:           queryBool(q, "allow_insecure", "insecure", "allowInsecure"),
			alpn:               splitCSV(q.Get("alpn")),
			disableSNI:         queryBool(q, "disable_sni"),
			echEnabled:         echOn,
			echConfig:          echCfg,
			echQueryServerName: echQSN,
		})
		if terr != nil {
			return name, "tuic", nil, terr
		}
		out["tls"] = tlsObj
		return defaultNodeName(name, host, port), "tuic", out, nil

	case "trojan":
		if port == 0 {
			port = 443
		}
		pw := uriFullUserpass(u)
		if pw == "" {
			return name, "trojan", nil, fmt.Errorf("trojan requires password")
		}
		out := map[string]any{
			"type":        "trojan",
			"server":      host,
			"server_port": port,
			"password":    pw,
		}
		sec := strings.ToLower(strings.TrimSpace(q.Get("security")))
		echOn, echCfg, echQSN := parseURIQueryECH(q.Get("ech"))
		tlsEnabled := sec != "none" || echOn
		tlsObj, terr := buildTLSOptions(ctx, echRes, tlsParams{
			enabled:            tlsEnabled,
			sni:                firstQuery(q, "sni", "peer"),
			insecure:           queryBool(q, "allowInsecure", "insecure"),
			alpn:               splitCSV(q.Get("alpn")),
			fingerprint:        firstQuery(q, "fp", "fingerprint"),
			realityEnabled:     sec == "reality",
			realityPubKey:      firstQuery(q, "pbk", "publicKey"),
			realityShortID:     firstQuery(q, "sid", "shortId"),
			echEnabled:         echOn,
			echConfig:          echCfg,
			echQueryServerName: echQSN,
		})
		if terr != nil {
			return name, "trojan", nil, terr
		}
		if tlsObj != nil {
			out["tls"] = tlsObj
		}
		tr, trErr := buildV2RayTransport(transportParams{
			network:     firstQuery(q, "type", "net"),
			headerType:  q.Get("headerType"),
			path:        q.Get("path"),
			host:        firstQuery(q, "host", "authority"),
			serviceName: firstQuery(q, "serviceName", "service_name"),
		})
		if trErr != nil {
			return name, "trojan", nil, trErr
		}
		if tr != nil {
			out["transport"] = tr
		}
		return defaultNodeName(name, host, port), "trojan", out, nil

	case "anytls":
		if port == 0 {
			port = 443
		}
		pw := uriFullUserpass(u)
		if pw == "" {
			pw = q.Get("password")
		}
		if pw == "" {
			return name, "anytls", nil, fmt.Errorf("anytls requires password")
		}
		out := map[string]any{
			"type":        "anytls",
			"server":      host,
			"server_port": port,
			"password":    pw,
		}
		if iv := parseSecondsOrDuration(firstQuery(q, "idle_session_check_interval", "idle-session-check-interval")); iv != "" {
			out["idle_session_check_interval"] = iv
		}
		if to := parseSecondsOrDuration(firstQuery(q, "idle_session_timeout", "idle-session-timeout")); to != "" {
			out["idle_session_timeout"] = to
		}
		if minIdle, err := strconv.Atoi(firstQuery(q, "min_idle_session", "min-idle-session")); err == nil && minIdle > 0 {
			out["min_idle_session"] = minIdle
		}
		echOn, echCfg, echQSN := parseURIQueryECH(q.Get("ech"))
		tlsObj, terr := buildTLSOptions(ctx, echRes, tlsParams{
			enabled:            true,
			sni:                firstQuery(q, "sni", "peer"),
			insecure:           queryBool(q, "insecure", "allowInsecure"),
			alpn:               splitCSV(q.Get("alpn")),
			fingerprint:        firstQuery(q, "fp", "fingerprint"),
			echEnabled:         echOn,
			echConfig:          echCfg,
			echQueryServerName: echQSN,
		})
		if terr != nil {
			return name, "anytls", nil, terr
		}
		out["tls"] = tlsObj
		return defaultNodeName(name, host, port), "anytls", out, nil

	case "wireguard", "wg":
		if port == 0 {
			return name, "wireguard", nil, fmt.Errorf("wireguard missing port")
		}
		privKey := uriFullUserpass(u)
		if privKey == "" {
			privKey = firstQuery(q, "privatekey", "privateKey", "private_key")
		}
		if privKey == "" {
			return name, "wireguard", nil, fmt.Errorf("wireguard requires private_key")
		}
		pubKey := firstQuery(q, "publickey", "publicKey", "public_key", "peer_public_key")
		if pubKey == "" {
			return name, "wireguard", nil, fmt.Errorf("wireguard requires public_key")
		}
		rawAddr := firstQuery(q, "address", "ip")
		if rawAddr == "" {
			return name, "wireguard", nil, fmt.Errorf("wireguard requires local address")
		}
		var localAddrs []string
		for _, part := range strings.Split(rawAddr, ",") {
			if strings.TrimSpace(part) == "" {
				continue
			}
			pfx, perr := normalizeCIDRPrefix(part)
			if perr != nil {
				return name, "wireguard", nil, perr
			}
			localAddrs = append(localAddrs, pfx)
		}
		out := map[string]any{
			"type":            "wireguard",
			"server":          host,
			"server_port":     port,
			"local_address":   localAddrs,
			"private_key":     privKey,
			"peer_public_key": pubKey,
		}
		if psk := firstQuery(q, "presharedkey", "presharedKey", "pre_shared_key", "psk"); psk != "" {
			out["pre_shared_key"] = psk
		}
		if resStr := q.Get("reserved"); resStr != "" {
			resBytes, rerr := parseWGReserved(resStr)
			if rerr != nil {
				return name, "wireguard", nil, rerr
			}
			if len(resBytes) > 0 {
				out["reserved"] = resBytes
			}
		}
		if mtu, merr := strconv.Atoi(q.Get("mtu")); merr == nil && mtu > 0 {
			out["mtu"] = uint32(mtu)
		}
		return defaultNodeName(name, host, port), "wireguard", out, nil

	case "socks", "socks5", "socks5h":
		if port == 0 {
			return name, "socks", nil, fmt.Errorf("socks missing port")
		}
		user := uriUsername(u)
		pass := uriPassword(u)
		// Support socks://base64(user:pass)@host:port
		if user != "" && pass == "" && u.User != nil {
			if _, hasPw := u.User.Password(); !hasPw {
				if dec, ok := tryDecodeSubscriptionBase64(user); ok && strings.Contains(string(dec), ":") {
					user, pass, _ = strings.Cut(string(dec), ":")
				}
			}
		}
		out := map[string]any{
			"type":        "socks",
			"server":      host,
			"server_port": port,
			"version":     "5",
		}
		if user != "" {
			out["username"] = user
		}
		if pass != "" {
			out["password"] = pass
		}
		return defaultNodeName(name, host, port), "socks", out, nil

	case "http", "https":
		// Require an explicit port on http(s):// share links so ordinary web URLs
		// without proxy ports are never misclassified as proxy outbounds.
		if port == 0 {
			return name, "http", nil, fmt.Errorf("http proxy URI requires an explicit port")
		}
		if u.Path != "" && u.Path != "/" {
			return name, "http", nil, fmt.Errorf("http proxy URI has unexpected path")
		}
		out := map[string]any{
			"type":        "http",
			"server":      host,
			"server_port": port,
		}
		if user := uriUsername(u); user != "" {
			out["username"] = user
		}
		if pass := uriPassword(u); pass != "" {
			out["password"] = pass
		}
		if scheme == "https" {
			echOn, echCfg, echQSN := parseURIQueryECH(q.Get("ech"))
			tlsObj, terr := buildTLSOptions(ctx, echRes, tlsParams{
				enabled:            true,
				sni:                firstQuery(q, "sni", "peer"),
				insecure:           queryBool(q, "insecure", "allowInsecure"),
				echEnabled:         echOn,
				echConfig:          echCfg,
				echQueryServerName: echQSN,
			})
			if terr != nil {
				return name, "http", nil, terr
			}
			out["tls"] = tlsObj
		}
		return defaultNodeName(name, host, port), "http", out, nil

	default:
		return name, scheme, nil, fmt.Errorf("unsupported URI scheme %q", scheme)
	}
}

func parseShadowsocksURI(rawURI string) (name string, protocol string, outbound map[string]any, err error) {
	protocol = "shadowsocks"
	rest := strings.TrimPrefix(rawURI, rawURI[:len("ss://")])

	// Extract #fragment
	if hashIdx := strings.IndexByte(rest, '#'); hashIdx >= 0 {
		frag := rest[hashIdx+1:]
		rest = rest[:hashIdx]
		if unescaped, uerr := url.QueryUnescape(frag); uerr == nil && strings.TrimSpace(unescaped) != "" {
			name = strings.TrimSpace(unescaped)
		} else {
			name = strings.TrimSpace(frag)
		}
	}

	// Extract ?query
	var rawQuery string
	if qIdx := strings.IndexByte(rest, '?'); qIdx >= 0 {
		rawQuery = rest[qIdx+1:]
		rest = rest[:qIdx]
	}
	rest = strings.TrimSuffix(rest, "/")

	// Legacy full-base64 form: ss://base64(method:password@host:port)
	if !strings.Contains(rest, "@") {
		dec, ok := tryDecodeSubscriptionBase64(rest)
		if !ok {
			return name, protocol, nil, fmt.Errorf("invalid base64 shadowsocks URI")
		}
		decoded := strings.TrimSpace(string(dec))
		if qIdx := strings.IndexByte(decoded, '?'); qIdx >= 0 && rawQuery == "" {
			rawQuery = decoded[qIdx+1:]
			decoded = decoded[:qIdx]
		}
		rest = decoded
	}

	atIdx := strings.LastIndexByte(rest, '@')
	if atIdx <= 0 {
		return name, protocol, nil, fmt.Errorf("shadowsocks URI missing @host:port")
	}
	userPart := rest[:atIdx]
	hostPortPart := strings.TrimSuffix(rest[atIdx+1:], "/")

	var methodRaw, password string
	if strings.Contains(userPart, ":") {
		m, p, _ := strings.Cut(userPart, ":")
		if um, uerr := url.QueryUnescape(m); uerr == nil {
			m = um
		}
		if up, uerr := url.QueryUnescape(p); uerr == nil {
			p = up
		}
		methodRaw, password = m, p
	} else {
		if unescaped, uerr := url.QueryUnescape(userPart); uerr == nil {
			userPart = unescaped
		}
		dec, ok := tryDecodeSubscriptionBase64(userPart)
		if !ok || !strings.Contains(string(dec), ":") {
			return name, protocol, nil, fmt.Errorf("invalid shadowsocks userinfo encoding")
		}
		methodRaw, password, _ = strings.Cut(string(dec), ":")
	}

	method, merr := normalizeSSCipher(methodRaw)
	if merr != nil {
		return name, protocol, nil, merr
	}
	if password == "" && method != "none" {
		return name, protocol, nil, fmt.Errorf("shadowsocks requires password")
	}

	host, portStr, serr := net.SplitHostPort(hostPortPart)
	if serr != nil {
		return name, protocol, nil, fmt.Errorf("invalid shadowsocks host:port %q", hostPortPart)
	}
	port, perr := parsePortUint16(portStr)
	if perr != nil {
		return name, protocol, nil, perr
	}

	out := map[string]any{
		"type":        "shadowsocks",
		"server":      host,
		"server_port": port,
		"method":      method,
		"password":    password,
	}

	if rawQuery != "" {
		q, _ := url.ParseQuery(rawQuery)
		if rawPlugin := strings.TrimSpace(q.Get("plugin")); rawPlugin != "" {
			pName, pOpts, perr := parseSIP002Plugin(rawPlugin)
			if perr != nil {
				return name, protocol, nil, perr
			}
			out["plugin"] = pName
			if pOpts != "" {
				out["plugin_opts"] = pOpts
			}
		}
		if queryBool(q, "uot", "udp-over-tcp") {
			out["udp_over_tcp"] = map[string]any{"enabled": true}
		}
	}

	return defaultNodeName(name, host, port), protocol, out, nil
}

func parseSIP002Plugin(spec string) (pluginName, pluginOpts string, err error) {
	rawName, opts, hasSemi := strings.Cut(spec, ";")
	pName := strings.ToLower(strings.TrimSpace(rawName))
	switch pName {
	case "obfs-local", "simple-obfs", "obfs":
		pName = "obfs-local"
	case "v2ray-plugin":
	default:
		return "", "", fmt.Errorf("unsupported shadowsocks plugin %q", rawName)
	}
	if !hasSemi {
		return pName, "", nil
	}
	return pName, strings.TrimSpace(opts), nil
}

type v2rayNVMessJSON struct {
	Ps   string `json:"ps"`
	Add  string `json:"add"`
	Port any    `json:"port"`
	ID   string `json:"id"`
	Aid  any    `json:"aid"`
	Scy  string `json:"scy"`
	Net  string `json:"net"`
	Type string `json:"type"`
	Host string `json:"host"`
	Path string `json:"path"`
	TLS  string `json:"tls"`
	SNI  string `json:"sni"`
	ALPN string `json:"alpn"`
	Fp   string `json:"fp"`
	Ech  string `json:"ech"`
}

func parseVMessURI(ctx context.Context, rawURI string, echRes *echResolver) (name string, protocol string, outbound map[string]any, err error) {
	protocol = "vmess"
	payload := strings.TrimSpace(rawURI[len("vmess://"):])

	// Standard URI form: vmess://uuid@host:port?...#name
	if strings.Contains(payload, "@") && !strings.HasPrefix(payload, "ey") {
		u, uerr := url.Parse(rawURI)
		if uerr != nil {
			return extractFragmentName(rawURI), protocol, nil, fmt.Errorf("invalid vmess URI")
		}
		name = strings.TrimSpace(u.Fragment)
		if unescaped, ferr := url.QueryUnescape(name); ferr == nil && strings.TrimSpace(unescaped) != "" {
			name = strings.TrimSpace(unescaped)
		}
		host := strings.TrimSpace(u.Hostname())
		port, perr := parsePortUint16(u.Port())
		if host == "" || perr != nil {
			return name, protocol, nil, fmt.Errorf("invalid vmess host or port")
		}
		uuid := uriUsername(u)
		if uuid == "" {
			return name, protocol, nil, fmt.Errorf("vmess requires uuid")
		}
		q := u.Query()
		secCipher := strings.ToLower(firstQuery(q, "encryption", "cipher", "scy"))
		if secCipher == "" {
			secCipher = "auto"
		}
		out := map[string]any{
			"type":        "vmess",
			"server":      host,
			"server_port": port,
			"uuid":        uuid,
			"security":    secCipher,
		}
		if aid, aerr := strconv.Atoi(firstQuery(q, "alterId", "aid")); aerr == nil && aid > 0 {
			out["alter_id"] = aid
		}
		tlsSec := strings.ToLower(q.Get("security"))
		echOn, echCfg, echQSN := parseURIQueryECH(q.Get("ech"))
		tlsObj, terr := buildTLSOptions(ctx, echRes, tlsParams{
			enabled:            tlsSec == "tls" || queryBool(q, "tls") || echOn,
			sni:                firstQuery(q, "sni", "peer"),
			insecure:           queryBool(q, "allowInsecure", "insecure"),
			alpn:               splitCSV(q.Get("alpn")),
			fingerprint:        firstQuery(q, "fp", "fingerprint"),
			echEnabled:         echOn,
			echConfig:          echCfg,
			echQueryServerName: echQSN,
		})
		if terr != nil {
			return name, protocol, nil, terr
		}
		if tlsObj != nil {
			out["tls"] = tlsObj
		}
		tr, trErr := buildV2RayTransport(transportParams{
			network:     firstQuery(q, "type", "net"),
			headerType:  q.Get("headerType"),
			path:        q.Get("path"),
			host:        firstQuery(q, "host", "authority"),
			serviceName: firstQuery(q, "serviceName", "service_name"),
		})
		if trErr != nil {
			return name, protocol, nil, trErr
		}
		if tr != nil {
			out["transport"] = tr
		}
		return defaultNodeName(name, host, port), protocol, out, nil
	}

	// V2RayN Base64 JSON form: vmess://<base64-json>
	if hashIdx := strings.IndexByte(payload, '#'); hashIdx >= 0 {
		frag := payload[hashIdx+1:]
		payload = payload[:hashIdx]
		if unescaped, ferr := url.QueryUnescape(frag); ferr == nil && strings.TrimSpace(unescaped) != "" {
			name = strings.TrimSpace(unescaped)
		}
	}
	dec, ok := tryDecodeSubscriptionBase64(payload)
	if !ok {
		return name, protocol, nil, fmt.Errorf("invalid vmess base64 payload")
	}
	var vm v2rayNVMessJSON
	if jerr := json.Unmarshal(dec, &vm); jerr != nil {
		return name, protocol, nil, fmt.Errorf("invalid vmess JSON payload")
	}
	if strings.TrimSpace(vm.Ps) != "" {
		name = strings.TrimSpace(vm.Ps)
	}
	host := strings.TrimPrefix(strings.TrimSuffix(strings.TrimSpace(vm.Add), "]"), "[")
	if host == "" {
		return name, protocol, nil, fmt.Errorf("vmess missing server add")
	}
	portInt, ok := toInt(vm.Port)
	if !ok || portInt <= 0 || portInt > 65535 {
		return name, protocol, nil, fmt.Errorf("vmess invalid port %v", vm.Port)
	}
	port := uint16(portInt)
	uuid := strings.TrimSpace(vm.ID)
	if uuid == "" {
		return name, protocol, nil, fmt.Errorf("vmess missing uuid")
	}
	scy := strings.ToLower(strings.TrimSpace(vm.Scy))
	if scy == "" {
		scy = "auto"
	}
	out := map[string]any{
		"type":        "vmess",
		"server":      host,
		"server_port": port,
		"uuid":        uuid,
		"security":    scy,
	}
	if aid, ok := toInt(vm.Aid); ok && aid > 0 {
		out["alter_id"] = aid
	}
	tlsEnabled := strings.EqualFold(strings.TrimSpace(vm.TLS), "tls") || vm.TLS == "1" || strings.EqualFold(vm.TLS, "true")
	sni := strings.TrimSpace(vm.SNI)
	if sni == "" && strings.TrimSpace(vm.Host) != "" && !strings.Contains(vm.Host, ",") {
		sni = strings.TrimSpace(vm.Host)
	}
	echOn, echCfg, echQSN := parseURIQueryECH(vm.Ech)
	tlsObj, terr := buildTLSOptions(ctx, echRes, tlsParams{
		enabled:            tlsEnabled || echOn,
		sni:                sni,
		alpn:               splitCSV(vm.ALPN),
		fingerprint:        strings.TrimSpace(vm.Fp),
		echEnabled:         echOn,
		echConfig:          echCfg,
		echQueryServerName: echQSN,
	})
	if terr != nil {
		return name, protocol, nil, terr
	}
	if tlsObj != nil {
		out["tls"] = tlsObj
	}

	netType := strings.ToLower(strings.TrimSpace(vm.Net))
	svcName := ""
	if netType == "grpc" {
		svcName = strings.TrimSpace(vm.Path)
	}
	tr, trErr := buildV2RayTransport(transportParams{
		network:     netType,
		headerType:  strings.TrimSpace(vm.Type),
		path:        strings.TrimSpace(vm.Path),
		host:        strings.TrimSpace(vm.Host),
		serviceName: svcName,
	})
	if trErr != nil {
		return name, protocol, nil, trErr
	}
	if tr != nil {
		out["transport"] = tr
	}
	return defaultNodeName(name, host, port), protocol, out, nil
}

func extractScheme(raw string) string {
	idx := strings.Index(raw, "://")
	if idx <= 0 {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(raw[:idx]))
}

func extractFragmentName(raw string) string {
	idx := strings.LastIndexByte(raw, '#')
	if idx < 0 || idx+1 >= len(raw) {
		return ""
	}
	frag := strings.TrimSpace(raw[idx+1:])
	if unescaped, err := url.QueryUnescape(frag); err == nil && strings.TrimSpace(unescaped) != "" {
		return strings.TrimSpace(unescaped)
	}
	return frag
}

func uriUsername(u *url.URL) string {
	if u.User == nil {
		return ""
	}
	raw := u.User.Username()
	if dec, err := url.QueryUnescape(raw); err == nil {
		return strings.TrimSpace(dec)
	}
	return strings.TrimSpace(raw)
}

func uriPassword(u *url.URL) string {
	if u.User == nil {
		return ""
	}
	pw, ok := u.User.Password()
	if !ok {
		return ""
	}
	if dec, err := url.QueryUnescape(pw); err == nil {
		return dec
	}
	return pw
}

func uriFullUserpass(u *url.URL) string {
	if u.User == nil {
		return ""
	}
	user := uriUsername(u)
	if pw, hasPw := u.User.Password(); hasPw {
		if dec, err := url.QueryUnescape(pw); err == nil {
			pw = dec
		}
		return user + ":" + pw
	}
	return user
}

func firstQuery(q url.Values, keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(q.Get(k)); v != "" {
			return v
		}
	}
	return ""
}

func queryBool(q url.Values, keys ...string) bool {
	for _, k := range keys {
		if v := strings.ToLower(strings.TrimSpace(q.Get(k))); v == "1" || v == "true" || v == "yes" {
			return true
		}
	}
	return false
}

func splitCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []string
	for _, p := range strings.Split(raw, ",") {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func defaultNodeName(name, host string, port uint16) string {
	if strings.TrimSpace(name) != "" {
		return strings.TrimSpace(name)
	}
	return fmt.Sprintf("%s:%d", host, port)
}
