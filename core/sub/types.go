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
	Region       string          `json:"region"`                // HK, JP, US, SG, TW, KR, DE, GB, OTHER
	UDPDisabled  bool            `json:"udpDisabled,omitempty"` // true when outbound explicitly disables UDP (e.g. Clash udp: false)
	DialerProxy  string          `json:"dialerProxy,omitempty"` // Clash dialer-proxy target name within the same provider
	Endpoint     bool            `json:"endpoint,omitempty"`    // true when OutboundJSON is an endpoint (WireGuard) instead of an outbound
	OutboundJSON json.RawMessage `json:"outbound"`              // sing-box v1.14.9 outbound/endpoint JSON verified via engine.UnmarshalOptions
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

// ValidateNodeJSON verifies that rawNode is a syntactically and structurally
// valid sing-box v1.14.9 outbound or endpoint definition.
func ValidateNodeJSON(ctx context.Context, rawNode []byte, endpoint bool) error {
	key := "outbounds"
	if endpoint {
		key = "endpoints"
	}
	doc, err := json.Marshal(map[string][]json.RawMessage{
		key: {json.RawMessage(rawNode)},
	})
	if err != nil {
		return fmt.Errorf("sub: wrap node json: %w", err)
	}
	opts, err := engine.UnmarshalOptions(ctx, doc)
	if err != nil {
		return err
	}
	count := len(opts.Outbounds)
	if endpoint {
		count = len(opts.Endpoints)
	}
	if count != 1 {
		kind := "outbound"
		if endpoint {
			kind = "endpoint"
		}
		return fmt.Errorf("sub: expected 1 decoded %s, got %d", kind, count)
	}
	return nil
}

// ValidateOutboundJSON verifies that rawOutbound is a valid sing-box v1.14.9
// outbound definition via engine.UnmarshalOptions.
func ValidateOutboundJSON(ctx context.Context, rawOutbound []byte) error {
	return ValidateNodeJSON(ctx, rawOutbound, false)
}

// ValidateEndpointJSON verifies that rawEndpoint is a valid sing-box v1.14.9
// endpoint definition via engine.UnmarshalOptions.
func ValidateEndpointJSON(ctx context.Context, rawEndpoint []byte) error {
	return ValidateNodeJSON(ctx, rawEndpoint, true)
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
	endpoint := proto == "wireguard"
	if endpoint {
		normalized, nerr := normalizeWireGuardEndpointMap(outMap)
		if nerr != nil {
			return NodeSpec{}, fmt.Errorf("sub: invalid inline endpoint %q: %w", id, nerr)
		}
		outMap = normalized
	}
	outMap["tag"] = id
	rawJSON, err := json.Marshal(outMap)
	if err != nil {
		return NodeSpec{}, fmt.Errorf("sub: encode inline outbound %q: %w", id, err)
	}
	if err := ValidateNodeJSON(ctx, rawJSON, endpoint); err != nil {
		kind := "outbound"
		if endpoint {
			kind = "endpoint"
		}
		return NodeSpec{}, fmt.Errorf("sub: invalid inline %s %q: %w", kind, id, err)
	}
	return NodeSpec{
		ID:           id,
		Name:         displayName,
		SourceID:     "inline",
		SourceBadge:  badge,
		Protocol:     proto,
		Region:       DetectRegion(displayName),
		UDPDisabled:  outboundMapDisablesUDP(outMap),
		Endpoint:     endpoint,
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

// validISORegionCodes holds all standard ISO-3166-1 alpha-2 country and territory
// codes (plus EU/UN/XK) so any Unicode Regional Indicator flag emoji pair in a
// node name decodes directly to its canonical 2-letter region code.
var validISORegionCodes = map[string]struct{}{
	"AD": {}, "AE": {}, "AF": {}, "AG": {}, "AI": {}, "AL": {}, "AM": {}, "AO": {}, "AQ": {}, "AR": {},
	"AS": {}, "AT": {}, "AU": {}, "AW": {}, "AX": {}, "AZ": {}, "BA": {}, "BB": {}, "BD": {}, "BE": {},
	"BF": {}, "BG": {}, "BH": {}, "BI": {}, "BJ": {}, "BL": {}, "BM": {}, "BN": {}, "BO": {}, "BQ": {},
	"BR": {}, "BS": {}, "BT": {}, "BV": {}, "BW": {}, "BY": {}, "BZ": {}, "CA": {}, "CC": {}, "CD": {},
	"CF": {}, "CG": {}, "CH": {}, "CI": {}, "CK": {}, "CL": {}, "CM": {}, "CN": {}, "CO": {}, "CR": {},
	"CU": {}, "CV": {}, "CW": {}, "CX": {}, "CY": {}, "CZ": {}, "DE": {}, "DJ": {}, "DK": {}, "DM": {},
	"DO": {}, "DZ": {}, "EC": {}, "EE": {}, "EG": {}, "EH": {}, "ER": {}, "ES": {}, "ET": {}, "EU": {},
	"FI": {}, "FJ": {}, "FK": {}, "FM": {}, "FO": {}, "FR": {}, "GA": {}, "GB": {}, "GD": {}, "GE": {},
	"GF": {}, "GG": {}, "GH": {}, "GI": {}, "GL": {}, "GM": {}, "GN": {}, "GP": {}, "GQ": {}, "GR": {},
	"GS": {}, "GT": {}, "GU": {}, "GW": {}, "GY": {}, "HK": {}, "HM": {}, "HN": {}, "HR": {}, "HT": {},
	"HU": {}, "ID": {}, "IE": {}, "IL": {}, "IM": {}, "IN": {}, "IO": {}, "IQ": {}, "IR": {}, "IS": {},
	"IT": {}, "JE": {}, "JM": {}, "JO": {}, "JP": {}, "KE": {}, "KG": {}, "KH": {}, "KI": {}, "KM": {},
	"KN": {}, "KP": {}, "KR": {}, "KW": {}, "KY": {}, "KZ": {}, "LA": {}, "LB": {}, "LC": {}, "LI": {},
	"LK": {}, "LR": {}, "LS": {}, "LT": {}, "LU": {}, "LV": {}, "LY": {}, "MA": {}, "MC": {}, "MD": {},
	"ME": {}, "MF": {}, "MG": {}, "MH": {}, "MK": {}, "ML": {}, "MM": {}, "MN": {}, "MO": {}, "MP": {},
	"MQ": {}, "MR": {}, "MS": {}, "MT": {}, "MU": {}, "MV": {}, "MW": {}, "MX": {}, "MY": {}, "MZ": {},
	"NA": {}, "NC": {}, "NE": {}, "NF": {}, "NG": {}, "NI": {}, "NL": {}, "NO": {}, "NP": {}, "NR": {},
	"NU": {}, "NZ": {}, "OM": {}, "PA": {}, "PE": {}, "PF": {}, "PG": {}, "PH": {}, "PK": {}, "PL": {},
	"PM": {}, "PN": {}, "PR": {}, "PS": {}, "PT": {}, "PW": {}, "PY": {}, "QA": {}, "RE": {}, "RO": {},
	"RS": {}, "RU": {}, "RW": {}, "SA": {}, "SB": {}, "SC": {}, "SD": {}, "SE": {}, "SG": {}, "SH": {},
	"SI": {}, "SJ": {}, "SK": {}, "SL": {}, "SM": {}, "SN": {}, "SO": {}, "SR": {}, "SS": {}, "ST": {},
	"SV": {}, "SX": {}, "SY": {}, "SZ": {}, "TC": {}, "TD": {}, "TF": {}, "TG": {}, "TH": {}, "TJ": {},
	"TK": {}, "TL": {}, "TM": {}, "TN": {}, "TO": {}, "TR": {}, "TT": {}, "TV": {}, "TW": {}, "TZ": {},
	"UA": {}, "UG": {}, "UM": {}, "UN": {}, "US": {}, "UY": {}, "UZ": {}, "VA": {}, "VC": {}, "VE": {},
	"VG": {}, "VI": {}, "VN": {}, "VU": {}, "WF": {}, "WS": {}, "XK": {}, "YE": {}, "YT": {}, "ZA": {},
	"ZM": {}, "ZW": {},
}

var cjkRegions = []regionKeyword{
	{"香港", RegionHK}, {"深港", RegionHK}, {"沪港", RegionHK}, {"广港", RegionHK}, {"京港", RegionHK}, {"九龙", RegionHK},
	{"澳门", "MO"}, {"澳門", "MO"},
	{"台湾", RegionTW}, {"台灣", RegionTW}, {"台北", RegionTW}, {"新北", RegionTW}, {"台中", RegionTW}, {"高雄", RegionTW}, {"彰化", RegionTW},
	{"日本", RegionJP}, {"东京", RegionJP}, {"大阪", RegionJP}, {"名古屋", RegionJP}, {"埼玉", RegionJP}, {"福冈", RegionJP}, {"北海道", RegionJP}, {"沪日", RegionJP}, {"深日", RegionJP}, {"京日", RegionJP},
	{"韩国", RegionKR}, {"韓國", RegionKR}, {"首尔", RegionKR}, {"仁川", RegionKR}, {"釜山", RegionKR}, {"春川", RegionKR},
	{"新加坡", RegionSG}, {"狮城", RegionSG},
	{"美国", RegionUS}, {"美國", RegionUS}, {"美西", RegionUS}, {"美东", RegionUS}, {"洛杉矶", RegionUS}, {"圣何塞", RegionUS}, {"西雅图", RegionUS}, {"硅谷", RegionUS}, {"芝加哥", RegionUS}, {"纽约", RegionUS}, {"达拉斯", RegionUS}, {"凤凰城", RegionUS}, {"亚特兰大", RegionUS}, {"迈阿密", RegionUS}, {"波特兰", RegionUS}, {"丹佛", RegionUS}, {"费城", RegionUS},
	{"关岛", "GU"},
	{"加拿大", "CA"}, {"多伦多", "CA"}, {"温哥华", "CA"}, {"蒙特利尔", "CA"},
	{"墨西哥", "MX"},
	{"德国", RegionDE}, {"法兰克福", RegionDE}, {"慕尼黑", RegionDE}, {"柏林", RegionDE}, {"杜塞尔多夫", RegionDE},
	{"英国", RegionGB}, {"伦敦", RegionGB}, {"曼彻斯特", RegionGB},
	{"法国", "FR"}, {"巴黎", "FR"}, {"马赛", "FR"},
	{"荷兰", "NL"}, {"阿姆斯特丹", "NL"},
	{"澳大利亚", "AU"}, {"澳洲", "AU"}, {"悉尼", "AU"}, {"墨尔本", "AU"}, {"珀斯", "AU"},
	{"新西兰", "NZ"}, {"奥克兰", "NZ"},
	{"泰国", "TH"}, {"曼谷", "TH"},
	{"马来西亚", "MY"}, {"大马", "MY"}, {"吉隆坡", "MY"}, {"柔佛", "MY"},
	{"越南", "VN"}, {"胡志明", "VN"}, {"河内", "VN"},
	{"印度尼西亚", "ID"}, {"印尼", "ID"}, {"雅加达", "ID"},
	{"菲律宾", "PH"}, {"马尼拉", "PH"},
	{"印度", "IN"}, {"孟买", "IN"}, {"新德里", "IN"}, {"班加罗尔", "IN"},
	{"巴基斯坦", "PK"}, {"卡拉奇", "PK"},
	{"马尔代夫", "MV"},
	{"孟加拉", "BD"}, {"尼泊尔", "NP"}, {"斯里兰卡", "LK"}, {"柬埔寨", "KH"}, {"金边", "KH"}, {"缅甸", "MM"}, {"老挝", "LA"}, {"文莱", "BN"}, {"蒙古", "MN"}, {"哈萨克斯坦", "KZ"}, {"乌兹别克", "UZ"},
	{"意大利", "IT"}, {"米兰", "IT"}, {"罗马", "IT"},
	{"西班牙", "ES"}, {"马德里", "ES"}, {"巴塞罗那", "ES"},
	{"葡萄牙", "PT"}, {"里斯本", "PT"},
	{"瑞士", "CH"}, {"苏黎世", "CH"}, {"日内瓦", "CH"},
	{"奥地利", "AT"}, {"维也纳", "AT"},
	{"比利时", "BE"}, {"布鲁塞尔", "BE"},
	{"卢森堡", "LU"},
	{"爱尔兰", "IE"}, {"都柏林", "IE"},
	{"冰岛", "IS"},
	{"瑞典", "SE"}, {"斯德哥尔摩", "SE"},
	{"挪威", "NO"}, {"奥斯陆", "NO"},
	{"芬兰", "FI"}, {"赫尔辛基", "FI"},
	{"丹麦", "DK"}, {"哥本哈根", "DK"},
	{"波兰", "PL"}, {"华沙", "PL"},
	{"捷克", "CZ"}, {"布拉格", "CZ"},
	{"匈牙利", "HU"}, {"布达佩斯", "HU"},
	{"罗马尼亚", "RO"}, {"保加利亚", "BG"}, {"希腊", "GR"}, {"乌克兰", "UA"}, {"基辅", "UA"},
	{"俄罗斯", "RU"}, {"莫斯科", "RU"}, {"圣彼得堡", "RU"}, {"伯力", "RU"}, {"海参崴", "RU"},
	{"土耳其", "TR"}, {"伊斯坦布尔", "TR"},
	{"阿联酋", "AE"}, {"迪拜", "AE"}, {"阿布扎比", "AE"},
	{"沙特", "SA"}, {"以色列", "IL"}, {"卡塔尔", "QA"}, {"巴林", "BH"}, {"科威特", "KW"}, {"阿曼", "OM"},
	{"南非", "ZA"}, {"约翰内斯堡", "ZA"}, {"埃及", "EG"}, {"开罗", "EG"}, {"尼日利亚", "NG"}, {"肯尼亚", "KE"}, {"摩洛哥", "MA"},
	{"巴西", "BR"}, {"圣保罗", "BR"},
	{"阿根廷", "AR"}, {"布宜诺斯艾利斯", "AR"},
	{"智利", "CL"}, {"哥伦比亚", "CO"}, {"秘鲁", "PE"}, {"巴拿马", "PA"},
	{"南极", "AQ"},
}

// asciiWordRegions maps unambiguous lowercase [A-Za-z]+ tokens to ISO-3166-1
// alpha-2 codes (deliberately omitting common English 2-letter prepositions/words
// such as "in", "it", "id", "at", "is", "no", "my", "by", "to", "be", "do", "me", "am").
var asciiWordRegions = map[string]string{
	"hk": RegionHK, "hkg": RegionHK, "hongkong": RegionHK,
	"mo": "MO", "mac": "MO", "macau": "MO", "macao": "MO",
	"jp": RegionJP, "jpn": RegionJP, "japan": RegionJP, "tokyo": RegionJP, "osaka": RegionJP, "tyo": RegionJP, "osa": RegionJP, "nrt": RegionJP, "kix": RegionJP,
	"us": RegionUS, "usa": RegionUS, "america": RegionUS, "lax": RegionUS, "sjc": RegionUS, "sea": RegionUS, "nyc": RegionUS, "ord": RegionUS, "dfw": RegionUS, "seattle": RegionUS, "mia": RegionUS, "iad": RegionUS, "ewr": RegionUS,
	"gu": "GU", "gum": "GU", "guam": "GU",
	"ca": "CA", "can": "CA", "canada": "CA", "toronto": "CA", "vancouver": "CA", "yyz": "CA", "yvr": "CA",
	"mx": "MX", "mex": "MX", "mexico": "MX",
	"sg": RegionSG, "sgp": RegionSG, "sin": RegionSG, "singapore": RegionSG,
	"tw": RegionTW, "twn": RegionTW, "tpe": RegionTW, "taiwan": RegionTW, "taipei": RegionTW,
	"kr": RegionKR, "kor": RegionKR, "icn": RegionKR, "sel": RegionKR, "korea": RegionKR, "seoul": RegionKR,
	"de": RegionDE, "deu": RegionDE, "fra": RegionDE, "germany": RegionDE, "frankfurt": RegionDE,
	"gb": RegionGB, "gbr": RegionGB, "uk": RegionGB, "lon": RegionGB, "lhr": RegionGB, "britain": RegionGB, "england": RegionGB, "london": RegionGB,
	"fr": "FR", "france": "FR", "paris": "FR", "cdg": "FR",
	"nl": "NL", "nld": "NL", "ams": "NL", "netherlands": "NL", "amsterdam": "NL",
	"au": "AU", "aus": "AU", "australia": "AU", "sydney": "AU", "melbourne": "AU", "syd": "AU", "mel": "AU",
	"nz": "NZ", "nzl": "NZ", "auckland": "NZ", "akl": "NZ",
	"th": "TH", "tha": "TH", "thailand": "TH", "bangkok": "TH", "bkk": "TH",
	"mys": "MY", "malaysia": "MY", "kul": "MY",
	"vn": "VN", "vnm": "VN", "vietnam": "VN", "sgn": "VN", "han": "VN",
	"idn": "ID", "indonesia": "ID", "jakarta": "ID", "cgk": "ID",
	"ph": "PH", "phl": "PH", "philippines": "PH", "manila": "PH", "mnl": "PH",
	"ind": "IN", "india": "IN", "mumbai": "IN", "bom": "IN",
	"pk": "PK", "pak": "PK", "pakistan": "PK",
	"mv": "MV", "mdv": "MV", "maldives": "MV",
	"ita": "IT", "italy": "IT", "milan": "IT", "rome": "IT",
	"es": "ES", "esp": "ES", "spain": "ES", "madrid": "ES",
	"pt": "PT", "prt": "PT", "portugal": "PT", "lisbon": "PT",
	"ch": "CH", "che": "CH", "switzerland": "CH", "zurich": "CH", "zrh": "CH",
	"aut": "AT", "austria": "AT", "vienna": "AT",
	"bel": "BE", "belgium": "BE", "brussels": "BE",
	"ie": "IE", "irl": "IE", "ireland": "IE", "dublin": "IE",
	"se": "SE", "swe": "SE", "sweden": "SE", "stockholm": "SE",
	"nor": "NO", "norway": "NO", "oslo": "NO",
	"fi": "FI", "fin": "FI", "finland": "FI", "helsinki": "FI",
	"dk": "DK", "dnk": "DK", "denmark": "DK",
	"pl": "PL", "pol": "PL", "poland": "PL", "warsaw": "PL",
	"cz": "CZ", "cze": "CZ", "czech": "CZ", "prague": "CZ",
	"hu": "HU", "hun": "HU", "hungary": "HU", "budapest": "HU",
	"ro": "RO", "rou": "RO", "romania": "RO",
	"gr": "GR", "grc": "GR", "greece": "GR",
	"ua": "UA", "ukr": "UA", "ukraine": "UA",
	"ru": "RU", "rus": "RU", "russia": "RU", "moscow": "RU",
	"tr": "TR", "tur": "TR", "turkey": "TR", "turkiye": "TR", "istanbul": "TR", "ist": "TR",
	"ae": "AE", "uae": "AE", "dubai": "AE", "dxb": "AE",
	"il": "IL", "isr": "IL", "israel": "IL",
	"za": "ZA", "zaf": "ZA", "johannesburg": "ZA",
	"br": "BR", "bra": "BR", "brazil": "BR", "gru": "BR",
	"ar": "AR", "arg": "AR", "argentina": "AR", "eze": "AR",
	"cl": "CL", "chl": "CL", "chile": "CL",
	"co": "CO", "col": "CO", "colombia": "CO",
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
	"new zealand":    "NZ",
	"south africa":   "ZA",
	"saudi arabia":   "SA",
	"kuala lumpur":   "MY",
	"sao paulo":      "BR",
	"buenos aires":   "AR",
}

// extractFlagEmojiRegion scans s for the first valid ISO-3166-1 Unicode
// Regional Indicator pair ([U+1F1E6..U+1F1FF]{2}) and returns its 2-letter code.
func extractFlagEmojiRegion(s string) string {
	var prev rune
	for _, r := range s {
		if r >= 0x1F1E6 && r <= 0x1F1FF {
			if prev >= 0x1F1E6 && prev <= 0x1F1FF {
				code := string([]byte{
					byte('A' + (prev - 0x1F1E6)),
					byte('A' + (r - 0x1F1E6)),
				})
				if code == "UK" {
					code = RegionGB
				}
				if _, ok := validISORegionCodes[code]; ok {
					return code
				}
				prev = 0
				continue
			}
			prev = r
			continue
		}
		if r == 0xFE0F {
			continue
		}
		prev = 0
	}
	return ""
}

// DetectRegion classifies a node display name into a canonical 2-letter
// ISO-3166-1 alpha-2 country/region code (e.g. HK, JP, US, SG, TW, KR, DE, GB,
// MO, CA, AU, TH, FR, MY, VN, ID, NL, ...) or OTHER. ASCII codes are matched
// strictly on maximal [A-Za-z]+ token boundaries so words like "Plus",
// "Status", "Mode", "Debug", or "Ukulele" never trigger false region matches.
func DetectRegion(name string) string {
	if strings.TrimSpace(name) == "" {
		return RegionOther
	}

	if flagCode := extractFlagEmojiRegion(name); flagCode != "" {
		return flagCode
	}

	bestPos := len(name) + 1
	bestLen := 0
	bestRegion := ""

	for _, kw := range cjkRegions {
		if idx := strings.Index(name, kw.token); idx >= 0 {
			if idx < bestPos || (idx == bestPos && len(kw.token) > bestLen) {
				bestPos = idx
				bestLen = len(kw.token)
				bestRegion = kw.region
			}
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
		rawOutbounds, hasOutbounds := top["outbounds"]
		rawEndpoints, hasEndpoints := top["endpoints"]
		if hasOutbounds || hasEndpoints {
			appendItems := func(field string, value any) error {
				arr, err := json.Marshal(value)
				if err != nil {
					return fmt.Errorf("sub: invalid sing-box %s field: %w", field, err)
				}
				var items []map[string]any
				if err := json.Unmarshal(arr, &items); err != nil {
					return fmt.Errorf("sub: %s must be a JSON array: %w", field, err)
				}
				list = append(list, items...)
				return nil
			}
			if hasOutbounds {
				if err := appendItems("outbounds", rawOutbounds); err != nil {
					return ParseResult{}, true, err
				}
			}
			if hasEndpoints {
				if err := appendItems("endpoints", rawEndpoints); err != nil {
					return ParseResult{}, true, err
				}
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
		if _, isStructural := structuralOutboundTypes[typ]; isStructural || typ == "tailscale" {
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

		endpoint := typ == "wireguard"
		if endpoint {
			normalized, nerr := normalizeWireGuardEndpointMap(item)
			if nerr != nil {
				res.Skipped = append(res.Skipped, SkippedItem{Name: name, Protocol: typ, Reason: nerr.Error()})
				continue
			}
			item = normalized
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
		if err := ValidateNodeJSON(ctx, outBytes, endpoint); err != nil {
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
			UDPDisabled:  outboundMapDisablesUDP(cloned),
			Endpoint:     endpoint,
			OutboundJSON: json.RawMessage(outBytes),
		})
	}
	return res, true, nil
}

func outboundMapDisablesUDP(m map[string]any) bool {
	if len(m) == 0 {
		return false
	}
	netStr, _ := m["network"].(string)
	return strings.EqualFold(strings.TrimSpace(netStr), "tcp")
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
