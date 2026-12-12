// Package compiler translates declarative vane.yaml, device-local local.json,
// cached subscription nodes, and host/platform network state into engine-verified
// sing-box v1.12.25 Options with fault-tolerant empty-group degradation and a
// pure-Go Explain route simulator.
package compiler

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// builtinRulesetCatalog maps logical ruleset:<name> aliases in vane.yaml to zero,
// one, or more binary .srs filenames under <assetsDir>/rules/.
// An empty slice indicates a pure inline built-in ruleset backed by
// builtinRulesetSupplements (such as "steam-cn").
var builtinRulesetCatalog = map[string][]string{
	"ads":       {"geosite-category-ads-all.srs"},
	"ai":        {"geosite-openai.srs", "geosite-anthropic.srs", "geosite-google-gemini.srs", "geosite-category-ai-!cn.srs"},
	"openai":    {"geosite-openai.srs"},
	"anthropic": {"geosite-anthropic.srs"},
	"gemini":    {"geosite-google-gemini.srs"},
	"steam-cn":  {},
	"telegram":  {"geosite-telegram.srs", "geoip-telegram.srs"},
	"youtube":   {"geosite-youtube.srs"},
	"netflix":   {"geosite-netflix.srs"},
	"disney":    {"geosite-disney.srs"},
	"spotify":   {"geosite-spotify.srs"},
	"github":    {"geosite-github.srs"},
	"google":    {"geosite-google.srs"},
	"steam":     {"geosite-steam.srs"},
	"apple":     {"geosite-apple.srs"},
	"microsoft": {"geosite-microsoft.srs"},
	"cn":        {"geosite-cn.srs", "geoip-cn.srs"},
	"private":   {"geosite-private.srs", "geoip-private.srs"},
}

type rulesetSupplement struct {
	Domains  []string
	Suffixes []string
	CIDRs    []string
}

var (
	openaiSupplement = rulesetSupplement{
		Suffixes: []string{
			"ai.com",
			"arkoselabs.com",
			"featuregates.org",
			"openaiapi-site.azureedge.net",
			"openaicom.imgix.net",
		},
		CIDRs: []string{
			"24.199.123.28/32",
			"64.23.132.171/32",
		},
	}

	anthropicSupplement = rulesetSupplement{
		CIDRs: []string{
			"160.79.104.0/21",
			"153.61.208.0/20",
			"153.61.224.0/22",
			"2607:6bc0::/48",
		},
	}

	aiCombinedSupplement = rulesetSupplement{
		Suffixes: []string{
			"ai.com",
			"arkoselabs.com",
			"featuregates.org",
			"openaiapi-site.azureedge.net",
			"openaicom.imgix.net",
			"v0.dev",
		},
		CIDRs: []string{
			"24.199.123.28/32",
			"64.23.132.171/32",
			"160.79.104.0/21",
			"153.61.208.0/20",
			"153.61.224.0/22",
			"2607:6bc0::/48",
		},
	}

	// Curated zero-false-positive domestic AdX/SSP/DSP SDKs, OEM ad endpoints, and
	// background PCDN upload-leeching domains absent from geosite-category-ads-all.srs.
	adsSupplement = rulesetSupplement{
		Suffixes: []string{
			"anythinktech.com",
			"toponad.com",
			"tradplusad.com",
			"pangolin-sdk-toutiao.com",
			"pangolin-sdk-toutiao-b.com",
			"pangolin-sdk-toutiao1.com",
			"pangolin-sdk-toutiao2.com",
			"pangolin-sdk-toutiao3.com",
			"pangolin-sdk-toutiao4.com",
			"pangolin-sdk-toutiao5.com",
			"pglstatp-toutiao.com",
			"csjplatform.com",
			"adkwai.com",
			"adsmoloco.com",
			"aiclk.com",
			"advlion.com",
			"adwangmai.com",
			"shenshiads.com",
			"medproad.com",
			"voiceads.cn",
			"adxsenmeng.com",
			"1rtb.com",
			"1rtb.net",
			"adintl.cn",
			"vlion.cn",
			"ubixioe.com",
			"ad-scope.com",
			"ad-scope.com.cn",
			"bianxian.com",
			"fancyapi.com",
			"fancydsp.com",
			"litchiads.com",
			"hanlanad.com",
			"adfunlink.com",
			"chinaliftoff.io",
			"chinaliftoff-creatives.io",
			"liftoff-creatives.io",
			"ads-pixiv.net",
			"teads.tv",
			"moatads.com",
			"outbrainimg.com",
			"ad.xiaomi.com",
			"ads.heytapmobi.com",
			"ads.oppomobile.com",
			"ad.gameley.com",
			"xycdn.com",
		},
		Domains: []string{
			// OEM & app splash/feed ad endpoints (strictly isolated from functional APIs)
			"adv.sec.miui.com",
			"adv.sec.intl.miui.com",
			"adsfs.oppomobile.com",
			"adsfs.heytapimage.com",
			"adsfs-sdkconfig.heytapimage.com",
			"bdapi-ads.realmemobile.com",
			"bdapi-in-ads.realmemobile.com",
			"adsdk.vivo.com.cn",
			"adxlog-adnet.vivo.com.cn",
			"ads-marketing-vivofs.vivo.com.cn",
			"wxsnsad.tc.qq.com",
			"ad.tencentmusic.com",
			"adcdn.tencentmusic.com",
			"adclick.tencentmusic.com",
			"adexpo.tencentmusic.com",
			"adstats.tencentmusic.com",
			"ad.toutiao.com",
			"dm.toutiao.com",
			"ad.zijieapi.com",
			"ads3-normal.zijieapi.com",
			"ads3-normal-hl.zijieapi.com",
			"ads3-normal-lf.zijieapi.com",
			"ads3-normal-lq.zijieapi.com",
			"ads5-normal.zijieapi.com",
			"ads5-normal-hl.zijieapi.com",
			"ads5-normal-lf.zijieapi.com",
			"ads5-normal-lq.zijieapi.com",
			"ads.tiktok.com",
			"ads-api.tiktok.com",
			"ads-jp.tiktok.com",
			"ads-sg.tiktok.com",
			"ads-api.twitter.com",
			"ads-img-al.xhscdn.com",
			"ads-img-qc.xhscdn.com",
			"ads-video-al.xhscdn.com",
			"ads-video-qc.xhscdn.com",
			"ali-ad.a.yximgs.com",
			"hw-ot-ad.a.yximgs.com",
			"tx-ad.a.yximgs.com",
			"v1-ad.video.yximgs.com",
			"v2-ad.video.yximgs.com",
			"v3-ad.video.yximgs.com",
			"ad.weibo.com",
			"adimg.uve.weibo.com",
			"adstrategy.biz.weibo.com",
			"ad.ximalaya.com",
			"adse.ximalaya.com",
			"adsebs.ximalaya.com",
			"mobilead.kuwo.cn",
			"ykad-gateway.youku.com",
			"adx-open-service.youku.com",
			"addata.jd.com",
			"dsp-x.jd.com",
			"ccc-x.jd.com",
			"t-dsp.pinduoduo.com",
			"video-dsp.pddpic.com",
			"optimus-ads.amap.com",
			"mobads.baidu.com",
			"mobads-logs.baidu.com",
			"cpro.baidustatic.com",
			// Background PCDN upload-leeching endpoints
			"apd-pcdnwxlogin.teg.tencent-cloud.net",
			"apd-pcdnwxnat.teg.tencent-cloud.net",
			"apd-pcdnwxstat.teg.tencent-cloud.net",
			"dyp2p-ali.douyucdn.cn",
			"dyp2p-hw.douyucdn.cn",
			"p2plive-ali.douyucdn.cn",
			"p2pchunk-table.douyucdn.cn",
			"pcdn.yximgs.com",
			"ali-p2p-v2.pull.yximgs.com",
			"hw-p2p.pull.yximgs.com",
			"ks-p2p.pull.yximgs.com",
			"ks-p2p-v2.pull.yximgs.com",
			"tx-p2p-v2.pull.yximgs.com",
			"pcdn.xmcdn.com",
			"tpa-hcdn.iqiyi.com",
			"slb-p2p.vcloud.ks-live.com",
			"qn-cdnfile1pcdn.msstatic.com",
			"livewebbs2pcdn.msstatic.com",
			"p2pupdate.gamedl.qq.com",
			"p2pupgrade.gamedl.qq.com",
		},
	}

	// Domestic & unblocked Steam content/workshop download CDNs (keeping Steam Store
	// and Community domains out so store/community browsing still routes via proxy).
	steamCNSupplement = rulesetSupplement{
		Suffixes: []string{
			"steamcontent.com",
			"steamserver.net",
			"steamcdn-a.akamaihd.net",
			"steamchina.com",
			"wmsjsteam.com",
			"dl.steam.clngaa.com",
			"st.dl.eccdnx.com",
			"st.dl.pinyuncloud.com",
			"st.dl.bscstorage.net",
			"cdn.steam.tools",
		},
		Domains: []string{
			"steampipe.steamcontent.tnkjmec.com",
		},
	}

	builtinRulesetSupplements = map[string]rulesetSupplement{
		"ads":       adsSupplement,
		"ai":        aiCombinedSupplement,
		"openai":    openaiSupplement,
		"anthropic": anthropicSupplement,
		"steam-cn":  steamCNSupplement,
	}
)

func applyBuiltinRulesetSupplement(cond *compiledCondition, logicalName string) {
	key := strings.ToLower(strings.TrimSpace(logicalName))
	sup, ok := builtinRulesetSupplements[key]
	if !ok {
		return
	}
	for _, d := range sup.Domains {
		cond.Domains = appendUniqueString(cond.Domains, d)
	}
	for _, s := range sup.Suffixes {
		cond.Suffixes = appendUniqueString(cond.Suffixes, s)
	}
	for _, c := range sup.CIDRs {
		cond.CIDRs = appendUniqueString(cond.CIDRs, c)
	}
}

// RuleSetView describes a local binary .srs rule-set actually referenced and
// verified on disk during compilation.
type RuleSetView struct {
	Tag  string `json:"tag"`
	Path string `json:"path"`
}

// LookupRulesetFiles resolves a logical ruleset name (e.g. "ai", "cn", "steam-cn")
// or an exact .srs stem/filename (e.g. "geosite-openai", "geoip-cn.srs") into zero
// or more .srs base filenames.
func LookupRulesetFiles(name string) ([]string, error) {
	key := strings.ToLower(strings.TrimSpace(name))
	if key == "" {
		return nil, fmt.Errorf("empty ruleset name")
	}
	if files, ok := builtinRulesetCatalog[key]; ok {
		out := make([]string, len(files))
		copy(out, files)
		return out, nil
	}
	if key == "." || key == ".." || strings.ContainsAny(key, `/\:`) || strings.Contains(key, "..") {
		return nil, fmt.Errorf("unsafe ruleset name %q", name)
	}
	fileName := key
	if !strings.HasSuffix(fileName, ".srs") {
		fileName += ".srs"
	}
	if !strings.HasPrefix(fileName, "geosite-") && !strings.HasPrefix(fileName, "geoip-") {
		return nil, fmt.Errorf("unknown ruleset %q", name)
	}
	return []string{fileName}, nil
}

type rulesetRegistry struct {
	assetsDir string
	ordered   []RuleSetView
	byTag     map[string]string
	warned    map[string]struct{}
	warnings  *[]string
}

func newRulesetRegistry(assetsDir string, warnings *[]string) *rulesetRegistry {
	return &rulesetRegistry{
		assetsDir: strings.TrimSpace(assetsDir),
		byTag:     make(map[string]string),
		warned:    make(map[string]struct{}),
		warnings:  warnings,
	}
}

// resolve resolves logicalName into existing on-disk rule_set tags (recording
// each verified .srs file for route.rule_set). Missing files or unknown names
// never abort compilation; when warnOnMissing is true they append a deduplicated
// warning to Plan.Warnings.
func (r *rulesetRegistry) resolve(logicalName string, warnOnMissing bool) []string {
	files, err := LookupRulesetFiles(logicalName)
	if err != nil {
		if warnOnMissing {
			r.warnOnce("invalid:"+strings.ToLower(strings.TrimSpace(logicalName)),
				fmt.Sprintf("ruleset:%s ignored (%v)", strings.TrimSpace(logicalName), err))
		}
		return nil
	}
	var tags []string
	for _, fileName := range files {
		tag := strings.TrimSuffix(fileName, ".srs")
		if _, ok := r.byTag[tag]; ok {
			tags = append(tags, tag)
			continue
		}
		absPath, ok := r.locateSRSFile(fileName)
		if !ok {
			if warnOnMissing {
				r.warnOnce("missing:"+fileName,
					fmt.Sprintf("ruleset %q missing file %s on disk; skipped", logicalName, fileName))
			}
			continue
		}
		r.byTag[tag] = absPath
		r.ordered = append(r.ordered, RuleSetView{
			Tag:  tag,
			Path: absPath,
		})
		tags = append(tags, tag)
	}
	return tags
}

// resolveDomainOnly returns only geosite-* tags for DNS rules (since geoip-*
// rule sets require IP resolution that would cause unnecessary upstream DNS
// lookups during DNS routing).
func (r *rulesetRegistry) resolveDomainOnly(logicalName string, warnOnMissing bool) []string {
	all := r.resolve(logicalName, warnOnMissing)
	var out []string
	for _, tag := range all {
		if strings.HasPrefix(tag, "geosite-") {
			out = append(out, tag)
		}
	}
	return out
}

func (r *rulesetRegistry) locateSRSFile(fileName string) (string, bool) {
	if r.assetsDir == "" {
		return "", false
	}
	candidates := []string{
		filepath.Join(r.assetsDir, "rules", fileName),
		filepath.Join(r.assetsDir, fileName),
	}
	for _, p := range candidates {
		info, err := os.Stat(p)
		if err == nil && !info.IsDir() {
			abs, aerr := filepath.Abs(p)
			if aerr == nil {
				return abs, true
			}
			return p, true
		}
	}
	return "", false
}

func (r *rulesetRegistry) warnOnce(key, msg string) {
	if _, seen := r.warned[key]; seen {
		return
	}
	r.warned[key] = struct{}{}
	*r.warnings = append(*r.warnings, msg)
}
