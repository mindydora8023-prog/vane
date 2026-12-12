// Package redact provides deterministic credential, subscription URL, share-URI,
// and diagnostic log sanitization across Vane CLI, MCP, sync, and cache errors.
package redact

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"regexp"
	"strings"
)

// RedactedPlaceholder is the canonical replacement token for scrubbed secrets.
const RedactedPlaceholder = "<redacted>"

var (
	reEmbeddedURL = regexp.MustCompile(`(?i)\b(https?|h3|http3|quic|tls|tcp|udp|doh|webdavs?|wss?|vless|vmess|trojan|hy2|hysteria2|tuic|ss|ssr|anytls|wireguard|wg|socks5h?|socks)://[^\s"'<>()\[\]{}]+`)
	reTailscale   = regexp.MustCompile(`\btskey-[A-Za-z0-9-]+`)
	reKeyValue    = regexp.MustCompile(`(?i)\b(token|password|passwd|auth_key|authkey|secret|private_key|pre_shared_key|preshared_key|pbk)(\s*=\s*)("[^"]*"|'[^']*'|[^\s&;,"')\]}]+)`)
	reJSONField   = regexp.MustCompile(`(?i)"(token|password|auth_key|secret|private_key|pre_shared_key|uuid)"(\s*:\s*)"([^"]*)"`)
)

// MaskSecret returns "" for an empty string and "<redacted>" for any non-empty value.
func MaskSecret(s string) string {
	if s == "" {
		return ""
	}
	return RedactedPlaceholder
}

// RedactURL scrubs a subscription URL, WebDAV URL, or proxy URI down to
// scheme://host (preserving an explicit non-default port while removing
// userinfo, path tokens, query parameters, and fragments).
//
// If raw is empty or whitespace-only, "" is returned. If raw cannot be parsed
// safely into a valid scheme://host, "<redacted>" is returned so malformed
// inputs never leak embedded credentials.
func RedactURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	scheme, _, host, port, ok := parseAuthority(s)
	if !ok || host == "" {
		return RedactedPlaceholder
	}
	return formatSchemeHostPort(scheme, host, port, false)
}

// RedactText scrubs embedded HTTP(S)/WebDAV URLs, proxy share URIs, Tailscale
// auth keys (tskey-...), key=value credential tokens, and quoted JSON secrets
// from diagnostic logs or error strings.
func RedactText(s string) string {
	if s == "" {
		return ""
	}

	out := reEmbeddedURL.ReplaceAllStringFunc(s, func(match string) string {
		clean, suffix := splitTrailingPunct(match)
		scheme, hadUser, host, port, ok := parseAuthority(clean)
		if !ok {
			idx := strings.Index(clean, "://")
			if idx > 0 {
				return strings.ToLower(clean[:idx]) + "://" + RedactedPlaceholder + suffix
			}
			return RedactedPlaceholder + suffix
		}
		if isShareScheme(scheme) {
			if host == "" {
				return scheme + "://" + RedactedPlaceholder + suffix
			}
			return formatSchemeHostPort(scheme, host, port, hadUser) + suffix
		}
		if host == "" {
			return scheme + "://" + RedactedPlaceholder + suffix
		}
		return formatSchemeHostPort(scheme, host, port, false) + suffix
	})

	out = reTailscale.ReplaceAllString(out, "tskey-"+RedactedPlaceholder)

	out = reKeyValue.ReplaceAllStringFunc(out, func(m string) string {
		sub := reKeyValue.FindStringSubmatch(m)
		if len(sub) < 4 {
			return m
		}
		return sub[1] + sub[2] + RedactedPlaceholder
	})

	out = reJSONField.ReplaceAllStringFunc(out, func(m string) string {
		sub := reJSONField.FindStringSubmatch(m)
		if len(sub) < 4 {
			return m
		}
		if sub[3] == "" {
			return m
		}
		return `"` + sub[1] + `"` + sub[2] + `"` + RedactedPlaceholder + `"`
	})

	return out
}

func isShareScheme(scheme string) bool {
	switch scheme {
	case "vless", "vmess", "trojan", "hy2", "hysteria2", "tuic", "ss", "ssr", "anytls", "wireguard", "wg", "socks", "socks5", "socks5h":
		return true
	default:
		return false
	}
}

func splitTrailingPunct(token string) (clean, suffix string) {
	end := len(token)
	for end > 0 {
		ch := token[end-1]
		if ch == ',' || ch == ';' || ch == '.' || ch == ':' || ch == '!' {
			end--
			continue
		}
		break
	}
	return token[:end], token[end:]
}

func formatSchemeHostPort(scheme, host, port string, includeRedactedUser bool) string {
	if isDefaultPort(scheme, port) {
		port = ""
	}
	var hostPart string
	if strings.Contains(host, ":") {
		if port != "" {
			hostPart = net.JoinHostPort(host, port)
		} else {
			hostPart = "[" + host + "]"
		}
	} else if port != "" {
		hostPart = host + ":" + port
	} else {
		hostPart = host
	}

	if includeRedactedUser {
		return scheme + "://" + RedactedPlaceholder + "@" + hostPart
	}
	return scheme + "://" + hostPart
}

func isDefaultPort(scheme, port string) bool {
	if port == "" {
		return false
	}
	switch scheme {
	case "http", "ws", "webdav":
		return port == "80"
	case "https", "wss", "webdavs":
		return port == "443"
	default:
		return false
	}
}

// parseAuthority extracts (scheme, hadCredentials, host, port, ok) without
// failing on malformed percent-escapes in userinfo, path, or query strings.
// It also decodes opaque Base64 share links (vmess://, ss://, ssr://) so
// Base64-encoded credentials are never mistaken for a hostname.
func parseAuthority(raw string) (scheme string, hadCreds bool, host string, port string, ok bool) {
	idx := strings.Index(raw, "://")
	if idx <= 0 {
		return "", false, "", "", false
	}
	scheme = strings.ToLower(raw[:idx])
	if !isValidScheme(scheme) {
		return "", false, "", "", false
	}
	rest := raw[idx+3:]
	if rest == "" {
		return scheme, false, "", "", false
	}

	if scheme == "ssr" {
		return scheme, true, "", "", true
	}

	// Cut authority before path, query, or fragment.
	auth := rest
	if cutIdx := strings.IndexAny(auth, "/?#"); cutIdx >= 0 {
		auth = auth[:cutIdx]
	}
	if auth == "" {
		return scheme, false, "", "", false
	}

	// Handle vmess://<base64-json> where there is no '@'.
	if scheme == "vmess" && !strings.Contains(auth, "@") {
		if h, p, decoded := decodeVMessBase64Host(auth); decoded {
			return scheme, true, h, p, h != ""
		}
		return scheme, true, "", "", true
	}

	// Handle legacy ss://<base64(method:pass@host:port)> where there is no '@'.
	if scheme == "ss" && !strings.Contains(auth, "@") {
		if decodedBytes, err := decodeFlexibleBase64(auth); err == nil {
			decoded := strings.TrimSpace(string(decodedBytes))
			if at := strings.LastIndex(decoded, "@"); at >= 0 {
				h, p, valid := splitHostPortStrict(decoded[at+1:])
				if valid {
					return scheme, true, h, p, true
				}
			}
		}
		return scheme, true, "", "", true
	}

	hostPort := auth
	if at := strings.LastIndex(auth, "@"); at >= 0 {
		hadCreds = true
		hostPort = auth[at+1:]
	}

	h, p, valid := splitHostPortStrict(hostPort)
	if !valid {
		return scheme, hadCreds, "", "", false
	}
	return scheme, hadCreds, h, p, true
}

func decodeVMessBase64Host(blob string) (host, port string, ok bool) {
	raw, err := decodeFlexibleBase64(blob)
	if err != nil {
		return "", "", false
	}
	var payload struct {
		Add  string `json:"add"`
		Port any    `json:"port"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return "", "", false
	}
	addr := strings.TrimSpace(payload.Add)
	if addr == "" {
		return "", "", true
	}
	var portStr string
	switch v := payload.Port.(type) {
	case string:
		portStr = strings.TrimSpace(v)
	case float64:
		if v > 0 && v <= 65535 {
			portStr = fmt.Sprintf("%d", int(v))
		}
	}
	// Strip brackets if IPv6 literal was bracketed inside JSON "add".
	addr = strings.TrimPrefix(strings.TrimSuffix(addr, "]"), "[")
	if !isSafeHost(addr) {
		return "", "", true
	}
	if portStr != "" && !isDigitsPort(portStr) {
		portStr = ""
	}
	return addr, portStr, true
}

func decodeFlexibleBase64(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "-", "+")
	s = strings.ReplaceAll(s, "_", "/")
	if rem := len(s) % 4; rem != 0 {
		s += strings.Repeat("=", 4-rem)
	}
	return base64.StdEncoding.DecodeString(s)
}

func splitHostPortStrict(hostPort string) (host, port string, ok bool) {
	if hostPort == "" {
		return "", "", false
	}
	if strings.HasPrefix(hostPort, "[") {
		closeIdx := strings.IndexByte(hostPort, ']')
		if closeIdx <= 1 {
			return "", "", false
		}
		host = hostPort[1:closeIdx]
		rem := hostPort[closeIdx+1:]
		if rem != "" {
			if !strings.HasPrefix(rem, ":") {
				return "", "", false
			}
			port = rem[1:]
			if !isDigitsPort(port) {
				return "", "", false
			}
		}
		if !isSafeHost(host) {
			return "", "", false
		}
		return host, port, true
	}

	if colon := strings.LastIndexByte(hostPort, ':'); colon >= 0 {
		if strings.IndexByte(hostPort, ':') != colon {
			// Unbracketed IPv6 literal without port.
			return "", "", false
		}
		host = hostPort[:colon]
		port = hostPort[colon+1:]
		if port != "" && !isDigitsPort(port) {
			return "", "", false
		}
	} else {
		host = hostPort
	}

	if !isSafeHost(host) {
		return "", "", false
	}
	return host, port, true
}

func isValidScheme(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isAlpha := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
		isDigit := c >= '0' && c <= '9'
		if i == 0 && !isAlpha {
			return false
		}
		if !isAlpha && !isDigit && c != '+' && c != '-' && c != '.' {
			return false
		}
	}
	return true
}

func isDigitsPort(p string) bool {
	if p == "" || len(p) > 5 {
		return false
	}
	val := 0
	for i := 0; i < len(p); i++ {
		if p[i] < '0' || p[i] > '9' {
			return false
		}
		val = val*10 + int(p[i]-'0')
	}
	return val >= 1 && val <= 65535
}

func isSafeHost(h string) bool {
	if h == "" {
		return false
	}
	for i := 0; i < len(h); i++ {
		c := h[i]
		if c <= ' ' || c >= 0x7f || strings.ContainsRune(`/?#@\"'<>`, rune(c)) {
			return false
		}
	}
	return true
}
