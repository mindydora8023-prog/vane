// Package routes turns a SharedConfig into one complete mihomo configuration.
//
// Everything here is offline by construction. Rule providers are `type: file`
// pointing at the .mrs files shipped beside the app and staged into the engine's
// working directory; none is `type: http`, so mihomo never reaches for GitHub
// when it starts. That matters most where it is least visible: on a fresh
// machine, behind a network that cannot reach the release host, a config whose
// rule providers download themselves hangs or fails at exactly the moment the
// user needs the proxy to come up. Vane downloads rule data itself, on demand,
// and replaces it atomically; mihomo only ever reads what is already on disk.
package routes

// Behavior is a rule provider's match kind, as mihomo spells it.
type Behavior string

const (
	// BehaviorDomain matches domain names.
	BehaviorDomain Behavior = "domain"
	// BehaviorIPCIDR matches addresses.
	BehaviorIPCIDR Behavior = "ipcidr"
)

// Asset is one rule data file Vane ships and stages for the engine.
type Asset struct {
	// File is the file's name inside the asset directory, e.g.
	// "geosite-openai.mrs".
	File string
	// Behavior is how mihomo should read it.
	Behavior Behavior
}

// Service is one built-in rule set from the catalog: a name the user sees in a
// route group, and the assets that recognise it. A service usually needs one
// domain list; "cn" and "private" need a domain list and an address list, which
// is why Assets is a slice.
type Service struct {
	ID   string
	Name string
	// Assets are the rule data files this service matches with.
	Assets []Asset
}

// catalog is the built-in services. The order inside a group is the order the
// rules are written, so services that are cheap to test come first: a domain
// suffix match costs less than an address lookup.
var catalog = []Service{
	{
		ID:   "ads",
		Name: "广告与追踪",
		Assets: []Asset{
			{File: "geosite-category-ads-all.mrs", Behavior: BehaviorDomain},
		},
	},
	{
		ID:   "openai",
		Name: "OpenAI",
		Assets: []Asset{
			{File: "geosite-openai.mrs", Behavior: BehaviorDomain},
		},
	},
	{
		ID:   "anthropic",
		Name: "Anthropic",
		Assets: []Asset{
			{File: "geosite-anthropic.mrs", Behavior: BehaviorDomain},
		},
	},
	{
		ID:   "gemini",
		Name: "Gemini",
		Assets: []Asset{
			{File: "geosite-google-gemini.mrs", Behavior: BehaviorDomain},
		},
	},
	{
		ID:   "ai-other",
		Name: "其他 AI 服务",
		Assets: []Asset{
			{File: "geosite-category-ai-!cn.mrs", Behavior: BehaviorDomain},
		},
	},
	{
		ID:   "youtube",
		Name: "YouTube",
		Assets: []Asset{
			{File: "geosite-youtube.mrs", Behavior: BehaviorDomain},
		},
	},
	{
		ID:   "netflix",
		Name: "Netflix",
		Assets: []Asset{
			{File: "geosite-netflix.mrs", Behavior: BehaviorDomain},
		},
	},
	{
		ID:   "disney",
		Name: "Disney+",
		Assets: []Asset{
			{File: "geosite-disney.mrs", Behavior: BehaviorDomain},
		},
	},
	{
		ID:   "spotify",
		Name: "Spotify",
		Assets: []Asset{
			{File: "geosite-spotify.mrs", Behavior: BehaviorDomain},
		},
	},
	{
		ID:   "github",
		Name: "GitHub",
		Assets: []Asset{
			{File: "geosite-github.mrs", Behavior: BehaviorDomain},
		},
	},
	{
		ID:   "google",
		Name: "Google",
		Assets: []Asset{
			{File: "geosite-google.mrs", Behavior: BehaviorDomain},
		},
	},
	{
		ID:   "telegram",
		Name: "Telegram",
		Assets: []Asset{
			{File: "geosite-telegram.mrs", Behavior: BehaviorDomain},
			{File: "geoip-telegram.mrs", Behavior: BehaviorIPCIDR},
		},
	},
	{
		ID:   "steam",
		Name: "Steam",
		Assets: []Asset{
			{File: "geosite-steam.mrs", Behavior: BehaviorDomain},
		},
	},
	{
		ID:   "apple",
		Name: "Apple",
		Assets: []Asset{
			{File: "geosite-apple.mrs", Behavior: BehaviorDomain},
		},
	},
	{
		ID:   "microsoft",
		Name: "Microsoft",
		Assets: []Asset{
			{File: "geosite-microsoft.mrs", Behavior: BehaviorDomain},
		},
	},
	{
		ID:   "private",
		Name: "局域网与私有地址",
		Assets: []Asset{
			{File: "geosite-private.mrs", Behavior: BehaviorDomain},
			{File: "geoip-private.mrs", Behavior: BehaviorIPCIDR},
		},
	},
	{
		ID:   "cn",
		Name: "中国大陆网站",
		Assets: []Asset{
			{File: "geosite-cn.mrs", Behavior: BehaviorDomain},
			{File: "geoip-cn.mrs", Behavior: BehaviorIPCIDR},
		},
	},
}

// Catalog returns the built-in services.
func Catalog() []Service { return catalog }

// ServiceByID returns the service with that id.
func ServiceByID(id string) (Service, bool) {
	for _, s := range catalog {
		if s.ID == id {
			return s, true
		}
	}
	return Service{}, false
}

// KnownService reports whether id names a built-in service. Config validation
// uses it to refuse a group that asks for a rule set Vane does not ship.
func KnownService(id string) bool {
	_, ok := ServiceByID(id)
	return ok
}
