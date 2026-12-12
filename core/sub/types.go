// Package sub converts Clash Meta YAML, multi-protocol share links (plaintext
// or Base64), and native sing-box outbound JSON into engine-validated NodeSpecs,
// and manages fault-tolerant local provider caches under <dataDir>/cache/providers/.
package sub

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"net/netip"
	"strconv"
	"strings"
	"unicode"

	"github.com/vane-proxy/vane/core/engine"
)

const (
	RegionHK    = "HK"
	RegionJP    = "JP"
	RegionUS    = "US"
	RegionSG    = "SG"
	RegionTW    = "TW"
	RegionKR    = "KR"
	RegionDE    = "DE"
	RegionGB    = "GB"
	RegionOther = "OTHER"
)

// NodeSpec is the normalized, engine-validated proxy node entry shared by
// subscription caches, inline nodes, and the routing compiler.
type NodeSpec struct {
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	SourceID     string          `json:"sourceId"`
	SourceBadge  string          `json:"sourceBadge"`
	Protocol     string          `json:"protocol"`
	Region       string          `json:"region"`   // HK, JP, US, SG, TW, KR, DE, GB, OTHER
	OutboundJSON json.RawMessage `json:"outbound"` // sing-box v1.12.25 outbound JSON verified via engine.UnmarshalOptions
}

// SkippedItem records a single unsupported or malformed node skipped without
// aborting the rest of a subscription payload.
type SkippedItem struct {
	Name     string `json:"name"`
	Protocol string `json:"protocol"`
	Reason   string `json:"reason"`
}

// UsageInfo holds parsed Subscription-Userinfo traffic and expiration counters.
type UsageInfo struct {
	Upload   int64 `json:"upload"`
	Download int64 `json:"download"`
	Total    int64 `json:"total"`
	Expire   int64 `json:"expire"`
}

// ParseResult contains the converted valid nodes, optional Clash Meta
// proxy-server-nameserver resolvers, and any gracefully skipped entries.
type ParseResult struct {
	Nodes                  []NodeSpec    `json:"nodes"`
	Skipped                []SkippedItem `json:"skipped,omitempty"`
	ProxyServerNameservers []string      `json:"proxyServerNameservers,omitempty"`
}

// ValidateOutboundJSON verifies that rawOutbound is a syntactically and
// structurally valid sing-box v1.12.25 outbound definition via engine.UnmarshalOptions.
func ValidateOutboundJSON(ctx context.Context, rawOutbound []byte) error {
	var wrapper struct {
		Outbounds []json.RawMessage `json:"outbounds"`
	}
	wrapper.Outbounds = []json.RawMessage{json.RawMessage(rawOutbound)}
	doc, err := json.Marshal(wrapper)
	if err != nil {
		return fmt.Errorf("sub: wrap outbound json: %w", err)
	}
	opts, err := engine.UnmarshalOptions(ctx, doc)
	if err != nil {
		return err
	}
	if len(opts.Outbounds) != 1 {
		return fmt.Errorf("sub: expected 1 decoded outbound, got %d", len(opts.Outbounds))
	}
	return nil
}

// ParseSubscription auto-detects native sing-box JSON, Clash Meta YAML,
// plaintext share-link lists, or Base64-encoded payloads and converts all
// supported proxy nodes into engine-validated NodeSpecs.
func ParseSubscription(ctx context.Context, raw []byte, sourceID, sourceBadge string) (ParseResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	cleaned := bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	cleaned = bytes.TrimSpace(cleaned)
	if len(cleaned) == 0 {
		return ParseResult{}, nil
	}

	// Reject captive-portal / CDN HTML error pages so embedded <a href="https://...">
	// links are never misparsed as HTTP proxy nodes.
	lowerHead := strings.ToLower(string(cleaned[:min(len(cleaned), 128)]))
	if strings.HasPrefix(lowerHead, "<!doctype html") || strings.HasPrefix(lowerHead, "<html") {
		return ParseResult{}, fmt.Errorf("sub: payload is an HTML document, not a subscription")
	}

	// 1. Native sing-box JSON: {"outbounds": [...]} or [...]
	if cleaned[0] == '[' || cleaned[0] == '{' {
		if res, handled, err := tryParseSingBoxJSON(ctx, cleaned, sourceID, sourceBadge); handled {
			return res, err
		}
	}

	// 2. Plaintext share links if lines start with <scheme>://
	text := string(cleaned)
	if looksLikeURIList(text) {
		return parseURIList(ctx, text, sourceID, sourceBadge), nil
	}

	// 3. Base64-encoded subscription (URIs, JSON, or Clash YAML)
	if !strings.Contains(text, "proxies:") {
		if decoded, ok := tryDecodeSubscriptionBase64(text); ok {
			trimmedDec := bytes.TrimSpace(decoded)
			if len(trimmedDec) > 0 {
				if trimmedDec[0] == '[' || trimmedDec[0] == '{' {
					if res, handled, err := tryParseSingBoxJSON(ctx, trimmedDec, sourceID, sourceBadge); handled {
						return res, err
					}
				}
				decStr := string(trimmedDec)
				if looksLikeURIList(decStr) {
					return parseURIList(ctx, decStr, sourceID, sourceBadge), nil
				}
				if strings.Contains(decStr, "proxies:") {
					return parseClashYAML(ctx, trimmedDec, sourceID, sourceBadge)
				}
			}
		}
	}

	// 4. Clash Meta / Mihomo YAML (extracts proxies: only)
	return parseClashYAML(ctx, cleaned, sourceID, sourceBadge)
}

// ConvertInlineNode converts a single vane.yaml InlineNodeConfig (either URI or
// raw sing-box outbound map) into an engine-validated NodeSpec whose ID and
// outbound tag equal id.
func ConvertInlineNode(ctx context.Context, id, name, badge, uri string, rawOutbound map[string]any) (NodeSpec, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return NodeSpec{}, fmt.Errorf("sub: inline node id cannot be empty")
	}
	if strings.TrimSpace(badge) == "" {
		badge = "自建"
	}

	var (
		displayName string
		proto       string
		outMap      map[string]any
	)

	if strings.TrimSpace(uri) != "" {
		parsedName, parsedProto, m, err := convertSingleURI(ctx, strings.TrimSpace(uri), newECHResolver())
		if err != nil {
			return NodeSpec{}, err
		}
		displayName = strings.TrimSpace(name)
		if displayName == "" {
			displayName = parsedName
		}
		proto = parsedProto
		outMap = m
	} else if len(rawOutbound) > 0 {
		outMap = make(map[string]any, len(rawOutbound)+1)
		for k, v := range rawOutbound {
			outMap[k] = v
		}
		proto, _ = outMap["type"].(string)
		proto = strings.ToLower(strings.TrimSpace(proto))
		if proto == "" {
			return NodeSpec{}, fmt.Errorf("sub: inline outbound %q missing type", id)
		}
		displayName = strings.TrimSpace(name)
	} else {
		return NodeSpec{}, fmt.Errorf("sub: inline node %q has neither uri nor outbound", id)
	}

	if displayName == "" {
		displayName = id
	}
	outMap["tag"] = id
	rawJSON, err := json.Marshal(outMap)
	if err != nil {
		return NodeSpec{}, fmt.Errorf("sub: encode inline outbound %q: %w", id, err)
	}
	if err := ValidateOutboundJSON(ctx, rawJSON); err != nil {
		return NodeSpec{}, fmt.Errorf("sub: invalid inline outbound %q: %w", id, err)
	}
	return NodeSpec{
		ID:           id,
		Name:         displayName,
		SourceID:     "inline",
		SourceBadge:  badge,
		Protocol:     proto,
		Region:       DetectRegion(displayName),
		OutboundJSON: json.RawMessage(rawJSON),
	}, nil
}

// ParseUserinfo parses a Clash/SIP008 Subscription-Userinfo HTTP header such as
// "upload=1234; download=5678; total=107374182400; expire=1798761600".
func ParseUserinfo(header string) UsageInfo {
	var info UsageInfo
	if strings.TrimSpace(header) == "" {
		return info
	}
	for _, part := range strings.FieldsFunc(header, func(r rune) bool {
		return r == ';' || r == ','
	}) {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(k))
		valStr := strings.TrimSpace(v)
		if valStr == "" {
			continue
		}
		val, err := strconv.ParseInt(valStr, 10, 64)
		if err != nil {
			if f, ferr := strconv.ParseFloat(valStr, 64); ferr == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
				val = int64(f)
			} else {
				continue
			}
		}
		if val < 0 {
			val = 0
		}
		switch key {
		case "upload":
			info.Upload = val
		case "download":
			info.Download = val
		case "total":
			info.Total = val
		case "expire":
			info.Expire = val
		}
	}
	return info
}

type regionKeyword struct {
	token  string
	region string
}

var flagRegions = []regionKeyword{
	{"🇭🇰", RegionHK},
	{"🇯🇵", RegionJP},
	{"🇺🇸", RegionUS},
	{"🇸🇬", RegionSG},
	{"🇹🇼", RegionTW},
	{"🇰🇷", RegionKR},
	{"🇩🇪", RegionDE},
	{"🇬🇧", RegionGB},
}

var cjkRegions = []regionKeyword{
	{"香港", RegionHK}, {"深港", RegionHK}, {"沪港", RegionHK}, {"广港", RegionHK}, {"京港", RegionHK}, {"九龙", RegionHK},
	{"日本", RegionJP}, {"东京", RegionJP}, {"大阪", RegionJP}, {"名古屋", RegionJP}, {"埼玉", RegionJP}, {"沪日", RegionJP}, {"深日", RegionJP}, {"京日", RegionJP},
	{"美国", RegionUS}, {"美西", RegionUS}, {"美东", RegionUS}, {"洛杉矶", RegionUS}, {"圣何塞", RegionUS}, {"西雅图", RegionUS}, {"硅谷", RegionUS}, {"芝加哥", RegionUS}, {"纽约", RegionUS}, {"达拉斯", RegionUS}, {"凤凰城", RegionUS},
	{"新加坡", RegionSG}, {"狮城", RegionSG},
	{"台湾", RegionTW}, {"台北", RegionTW}, {"新北", RegionTW}, {"台中", RegionTW}, {"高雄", RegionTW}, {"彰化", RegionTW},
	{"韩国", RegionKR}, {"首尔", RegionKR}, {"仁川", RegionKR}, {"釜山", RegionKR}, {"春川", RegionKR},
	{"德国", RegionDE}, {"法兰克福", RegionDE}, {"慕尼黑", RegionDE}, {"柏林", RegionDE},
	{"英国", RegionGB}, {"伦敦", RegionGB}, {"曼彻斯特", RegionGB},
}

var asciiWordRegions = map[string]string{
	"hk": RegionHK, "hkg": RegionHK, "hongkong": RegionHK,
	"jp": RegionJP, "jpn": RegionJP, "japan": RegionJP, "tokyo": RegionJP, "osaka": RegionJP, "tyo": RegionJP, "osa": RegionJP, "nrt": RegionJP, "kix": RegionJP,
	"us": RegionUS, "usa": RegionUS, "america": RegionUS, "lax": RegionUS, "sjc": RegionUS, "sea": RegionUS, "nyc": RegionUS, "ord": RegionUS, "dfw": RegionUS, "seattle": RegionUS,
	"sg": RegionSG, "sgp": RegionSG, "sin": RegionSG, "singapore": RegionSG,
	"tw": RegionTW, "twn": RegionTW, "tpe": RegionTW, "taiwan": RegionTW, "taipei": RegionTW,
	"kr": RegionKR, "kor": RegionKR, "icn": RegionKR, "sel": RegionKR, "korea": RegionKR, "seoul": RegionKR,
	"de": RegionDE, "deu": RegionDE, "fra": RegionDE, "germany": RegionDE, "frankfurt": RegionDE,
	"gb": RegionGB, "gbr": RegionGB, "uk": RegionGB, "lon": RegionGB, "lhr": RegionGB, "britain": RegionGB, "england": RegionGB, "london": RegionGB,
}

var asciiPhraseRegions = map[string]string{
	"hong kong":      RegionHK,
	"united states":  RegionUS,
	"los angeles":    RegionUS,
	"san jose":       RegionUS,
	"silicon valley": RegionUS,
	"south korea":    RegionKR,
	"united kingdom": RegionGB,
	"great britain":  RegionGB,
}

// DetectRegion classifies a node display name into HK, JP, US, SG, TW, KR, DE,
// GB, or OTHER. ASCII codes are matched strictly on maximal [A-Za-z]+ token
// boundaries so words like "Plus", "Status", "Mode", "Debug", or "Ukulele"
// never trigger false region matches.
func DetectRegion(name string) string {
	if strings.TrimSpace(name) == "" {
		return RegionOther
	}

	bestPos := len(name) + 1
	bestRegion := ""

	for _, f := range flagRegions {
		if idx := strings.Index(name, f.token); idx >= 0 && idx < bestPos {
			bestPos = idx
			bestRegion = f.region
		}
	}
	if bestRegion != "" {
		return bestRegion
	}

	for _, kw := range cjkRegions {
		if idx := strings.Index(name, kw.token); idx >= 0 && idx < bestPos {
			bestPos = idx
			bestRegion = kw.region
		}
	}
	if bestRegion != "" {
		return bestRegion
	}

	// Tokenize maximal contiguous ASCII letter runs [A-Za-z]+ so "US01", "HK-01",
	// and "主力JP专线" yield exact tokens ("us", "hk", "jp") while "plus"/"status"
	// yield ("plus", "status") and do not match "us".
	words := extractASCIIWords(name)
	for i, w := range words {
		if i+1 < len(words) {
			phrase := w + " " + words[i+1]
			if reg, ok := asciiPhraseRegions[phrase]; ok {
				return reg
			}
		}
		if reg, ok := asciiWordRegions[w]; ok {
			return reg
		}
	}

	return RegionOther
}

func extractASCIIWords(s string) []string {
	var words []string
	start := -1
	for i := 0; i < len(s); i++ {
		c := s[i]
		isLetter := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
		if isLetter {
			if start < 0 {
				start = i
			}
		} else if start >= 0 {
			words = append(words, strings.ToLower(s[start:i]))
			start = -1
		}
	}
	if start >= 0 {
		words = append(words, strings.ToLower(s[start:]))
	}
	return words
}

// --- Native sing-box JSON & shared helpers ---

var structuralOutboundTypes = map[string]struct{}{
	"direct":   {},
	"block":    {},
	"dns":      {},
	"selector": {},
	"urltest":  {},
}

func tryParseSingBoxJSON(ctx context.Context, raw []byte, sourceID, sourceBadge string) (ParseResult, bool, error) {
	var list []map[string]any
	if raw[0] == '[' {
		if err := json.Unmarshal(raw, &list); err != nil {
			return ParseResult{}, false, nil
		}
	} else {
		var top map[string]any
		if err := json.Unmarshal(raw, &top); err != nil {
			return ParseResult{}, false, nil
		}
		if rawOutbounds, ok := top["outbounds"]; ok {
			arr, err := json.Marshal(rawOutbounds)
			if err != nil {
				return ParseResult{}, true, fmt.Errorf("sub: invalid sing-box outbounds field: %w", err)
			}
			if err := json.Unmarshal(arr, &list); err != nil {
				return ParseResult{}, true, fmt.Errorf("sub: outbounds must be a JSON array: %w", err)
			}
		} else if _, hasProxies := top["proxies"]; hasProxies {
			// JSON-formatted Clash configuration: delegate to Clash parser.
			return ParseResult{}, false, nil
		} else if _, hasType := top["type"]; hasType {
			list = []map[string]any{top}
		} else {
			return ParseResult{}, false, nil
		}
	}

	namer := newNodeDisambiguator(sourceID)
	var res ParseResult

	for i, item := range list {
		typ, _ := item["type"].(string)
		typ = strings.ToLower(strings.TrimSpace(typ))
		if _, isStructural := structuralOutboundTypes[typ]; isStructural {
			continue
		}
		rawTag, _ := item["tag"].(string)
		name := strings.TrimSpace(rawTag)
		if name == "" {
			if typ != "" {
				name = fmt.Sprintf("%s-%d", typ, i+1)
			} else {
				name = fmt.Sprintf("node-%d", i+1)
			}
		}
		if typ == "" {
			res.Skipped = append(res.Skipped, SkippedItem{Name: name, Protocol: "unknown", Reason: "missing outbound type"})
			continue
		}
		if typ == "shadowsocksr" || typ == "ssr" || typ == "snell" {
			res.Skipped = append(res.Skipped, SkippedItem{Name: name, Protocol: typ, Reason: "unsupported legacy protocol"})
			continue
		}

		nodeID := namer.nextID(name)
		cloned := make(map[string]any, len(item)+1)
		for k, v := range item {
			cloned[k] = v
		}
		cloned["tag"] = nodeID
		outBytes, err := json.Marshal(cloned)
		if err != nil {
			res.Skipped = append(res.Skipped, SkippedItem{Name: name, Protocol: typ, Reason: err.Error()})
			continue
		}
		if err := ValidateOutboundJSON(ctx, outBytes); err != nil {
			res.Skipped = append(res.Skipped, SkippedItem{Name: name, Protocol: typ, Reason: err.Error()})
			continue
		}

		res.Nodes = append(res.Nodes, NodeSpec{
			ID:           nodeID,
			Name:         name,
			SourceID:     sourceID,
			SourceBadge:  effectiveBadge(sourceBadge, sourceID),
			Protocol:     typ,
			Region:       DetectRegion(name),
			OutboundJSON: json.RawMessage(outBytes),
		})
	}
	return res, true, nil
}

type nodeDisambiguator struct {
	sourceID string
	counts   map[string]int
}

func newNodeDisambiguator(sourceID string) *nodeDisambiguator {
	return &nodeDisambiguator{
		sourceID: strings.TrimSpace(sourceID),
		counts:   map[string]int{},
	}
}

func (d *nodeDisambiguator) nextID(name string) string {
	clean := strings.TrimSpace(name)
	if clean == "" {
		clean = "node"
	}
	d.counts[clean]++
	n := d.counts[clean]
	tag := clean
	if n > 1 {
		tag = fmt.Sprintf("%s#%d", clean, n)
	}
	if d.sourceID != "" {
		return d.sourceID + ":" + tag
	}
	return tag
}

func effectiveBadge(badge, sourceID string) string {
	if b := strings.TrimSpace(badge); b != "" {
		return b
	}
	return strings.TrimSpace(sourceID)
}

func tryDecodeSubscriptionBase64(s string) ([]byte, bool) {
	var compact strings.Builder
	compact.Grow(len(s))
	for _, r := range s {
		if unicode.IsSpace(r) {
			continue
		}
		compact.WriteRune(r)
	}
	b64 := compact.String()
	if len(b64) < 8 {
		return nil, false
	}
	b64 = strings.ReplaceAll(b64, "-", "+")
	b64 = strings.ReplaceAll(b64, "_", "/")
	b64 = strings.TrimRight(b64, "=")
	decoded, err := base64.RawStdEncoding.DecodeString(b64)
	if err != nil || len(decoded) == 0 {
		return nil, false
	}
	return decoded, true
}

func normalizeCIDRPrefix(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", fmt.Errorf("empty IP/CIDR")
	}
	if pfx, err := netip.ParsePrefix(s); err == nil {
		return pfx.String(), nil
	}
	addr, err := netip.ParseAddr(s)
	if err != nil {
		return "", fmt.Errorf("invalid IP or CIDR %q: %w", raw, err)
	}
	if addr.Is4() {
		return addr.String() + "/32", nil
	}
	return addr.String() + "/128", nil
}

func normalizeHy2Ports(raw string) ([]string, uint16, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, 0, nil
	}
	var (
		ranges    []string
		firstPort uint16
	)
	for _, item := range strings.Split(s, ",") {
		part := strings.TrimSpace(item)
		if part == "" {
			continue
		}
		normalized := strings.ReplaceAll(part, "-", ":")
		if strings.Contains(normalized, ":") {
			loStr, hiStr, _ := strings.Cut(normalized, ":")
			lo, err1 := parsePortUint16(loStr)
			hi, err2 := parsePortUint16(hiStr)
			if err1 != nil || err2 != nil || lo > hi {
				return nil, 0, fmt.Errorf("invalid hysteria2 port range %q", part)
			}
			if firstPort == 0 {
				firstPort = lo
			}
			ranges = append(ranges, fmt.Sprintf("%d:%d", lo, hi))
		} else {
			p, err := parsePortUint16(normalized)
			if err != nil {
				return nil, 0, fmt.Errorf("invalid hysteria2 port %q", part)
			}
			if firstPort == 0 {
				firstPort = p
			}
			ranges = append(ranges, fmt.Sprintf("%d:%d", p, p))
		}
	}
	return ranges, firstPort, nil
}

func parsePortUint16(s string) (uint16, error) {
	v, err := strconv.ParseUint(strings.TrimSpace(s), 10, 16)
	if err != nil || v == 0 {
		return 0, fmt.Errorf("invalid port %q", s)
	}
	return uint16(v), nil
}

func normalizeRealityPublicKey(pbk string) string {
	s := strings.TrimSpace(pbk)
	s = strings.ReplaceAll(s, "+", "-")
	s = strings.ReplaceAll(s, "/", "_")
	return strings.TrimRight(s, "=")
}
