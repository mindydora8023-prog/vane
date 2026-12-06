package sync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/vane-proxy/vane/core/config"
)

// DiffItem describes one concrete difference between local and remote shared config.
type DiffItem struct {
	Section       string `json:"section"`
	Kind          string `json:"kind"`
	Name          string `json:"name"`
	LocalSummary  string `json:"localSummary,omitempty"`
	RemoteSummary string `json:"remoteSummary,omitempty"`
}

// DiffSummary counts items by change kind.
type DiffSummary struct {
	Added   int `json:"added"`
	Changed int `json:"changed"`
	Removed int `json:"removed"`
}

// RestorePreview summarises what restoring from the remote backup would change.
type RestorePreview struct {
	Found        bool        `json:"found"`
	Same         bool        `json:"same"`
	RemoteDevice string      `json:"remoteDevice,omitempty"`
	RemoteTime   int64       `json:"remoteTime,omitempty"`
	LocalHash    string      `json:"localHash,omitempty"`
	RemoteHash   string      `json:"remoteHash,omitempty"`
	Summary      DiffSummary `json:"summary"`
	Items        []DiffItem  `json:"items"`
}

// DiffShared compares local and remote shared configurations by section.
func DiffShared(local, remote config.SharedConfig) ([]DiffItem, DiffSummary) {
	items := []DiffItem{}
	var summary DiffSummary
	add := func(item DiffItem) {
		switch item.Kind {
		case "added":
			summary.Added++
		case "changed":
			summary.Changed++
		case "removed":
			summary.Removed++
		}
		items = append(items, item)
	}

	diffProviders(local.Providers, remote.Providers, add)
	diffRoutes(local.RouteGroups, remote.RouteGroups, add)
	diffRuleSets(local.RuleSets, remote.RuleSets, add)

	if local.ImportedRoutingProviderID != remote.ImportedRoutingProviderID {
		add(DiffItem{
			Section:       "routing_mode",
			Kind:          "changed",
			Name:          "路由模式",
			LocalSummary:  routingModeSummary(local),
			RemoteSummary: routingModeSummary(remote),
		})
	}
	if local.General != remote.General {
		add(DiffItem{
			Section:       "general",
			Kind:          "changed",
			Name:          "通用偏好",
			LocalSummary:  generalSummary(local.General),
			RemoteSummary: generalSummary(remote.General),
		})
	}

	return items, summary
}

func diffProviders(local, remote []config.ProviderSpec, add func(DiffItem)) {
	matchedRemote := make([]bool, len(remote))
	byID := map[string]int{}
	bySubURL := map[string]int{}
	for idx, rp := range remote {
		byID[rp.ID] = idx
		if rp.Kind == config.ProviderSubscription && strings.TrimSpace(rp.URL) != "" {
			bySubURL[strings.TrimSpace(rp.URL)] = idx
		}
	}

	for _, lp := range local {
		rIdx, ok := byID[lp.ID]
		if !ok && lp.Kind == config.ProviderSubscription && strings.TrimSpace(lp.URL) != "" {
			rIdx, ok = bySubURL[strings.TrimSpace(lp.URL)]
		}
		if !ok {
			add(DiffItem{
				Section:      "provider",
				Kind:         "removed",
				Name:         providerLabel(lp),
				LocalSummary: providerSummary(lp),
			})
			continue
		}
		matchedRemote[rIdx] = true
		rp := remote[rIdx]
		if !providersEquivalent(lp, rp) {
			add(DiffItem{
				Section:       "provider",
				Kind:          "changed",
				Name:          providerLabel(rp),
				LocalSummary:  providerSummary(lp),
				RemoteSummary: providerSummary(rp),
			})
		}
	}

	for idx, rp := range remote {
		if matchedRemote[idx] {
			continue
		}
		add(DiffItem{
			Section:       "provider",
			Kind:          "added",
			Name:          providerLabel(rp),
			RemoteSummary: providerSummary(rp),
		})
	}
}

func providersEquivalent(a, b config.ProviderSpec) bool {
	return a.Name == b.Name &&
		a.Kind == b.Kind &&
		a.URL == b.URL &&
		a.Enabled == b.Enabled &&
		a.UpdateHours == b.UpdateHours &&
		a.Suffix == b.Suffix &&
		a.DialerProxy == b.DialerProxy &&
		reflect.DeepEqual(a.Links, b.Links) &&
		a.LocalPayload == b.LocalPayload
}

func providerLabel(p config.ProviderSpec) string {
	if strings.TrimSpace(p.Name) != "" {
		return p.Name
	}
	return p.ID
}

func providerSummary(p config.ProviderSpec) string {
	state := "已启用"
	if !p.Enabled {
		state = "已停用"
	}
	kind := string(p.Kind)
	switch p.Kind {
	case config.ProviderSubscription:
		kind = "订阅"
	case config.ProviderInline:
		kind = fmt.Sprintf("自建节点(%d)", len(p.Links))
	case config.ProviderFile:
		kind = "本地文件"
	}
	if p.DialerProxy != "" {
		return fmt.Sprintf("%s · %s · 链式(%s)", kind, state, p.DialerProxy)
	}
	return fmt.Sprintf("%s · %s", kind, state)
}

func diffRoutes(local, remote []config.RouteGroupSpec, add func(DiffItem)) {
	remoteByID := map[string]config.RouteGroupSpec{}
	for _, rg := range remote {
		remoteByID[rg.ID] = rg
	}
	localByID := map[string]bool{}
	for _, lg := range local {
		localByID[lg.ID] = true
		rg, ok := remoteByID[lg.ID]
		if !ok {
			add(DiffItem{
				Section:      "route",
				Kind:         "removed",
				Name:         routeLabel(lg),
				LocalSummary: routeSummary(lg),
			})
			continue
		}
		if !routeGroupsEqual(lg, rg) {
			add(DiffItem{
				Section:       "route",
				Kind:          "changed",
				Name:          routeLabel(rg),
				LocalSummary:  routeSummary(lg),
				RemoteSummary: routeSummary(rg),
			})
		}
	}
	for _, rg := range remote {
		if localByID[rg.ID] {
			continue
		}
		add(DiffItem{
			Section:       "route",
			Kind:          "added",
			Name:          routeLabel(rg),
			RemoteSummary: routeSummary(rg),
		})
	}
}

func routeGroupsEqual(a, b config.RouteGroupSpec) bool {
	return a.Name == b.Name &&
		a.Action == b.Action &&
		a.Policy == b.Policy &&
		a.TargetURL == b.TargetURL &&
		a.ExpectedStatus == b.ExpectedStatus &&
		a.RefusedStatus == b.RefusedStatus &&
		a.SelectionMode == b.SelectionMode &&
		a.IncludeFilter == b.IncludeFilter &&
		a.ExcludeFilter == b.ExcludeFilter &&
		a.FilterRegex == b.FilterRegex &&
		a.Tolerance == b.Tolerance &&
		a.Locked == b.Locked &&
		reflect.DeepEqual(a.Services, b.Services) &&
		reflect.DeepEqual(a.Rules, b.Rules) &&
		reflect.DeepEqual(a.RegionFilter, b.RegionFilter) &&
		reflect.DeepEqual(a.ProviderFilter, b.ProviderFilter) &&
		reflect.DeepEqual(a.SelectedNodes, b.SelectedNodes)
}

func routeLabel(g config.RouteGroupSpec) string {
	if strings.TrimSpace(g.Name) != "" {
		return g.Name
	}
	return g.ID
}

func routeSummary(g config.RouteGroupSpec) string {
	action := string(g.Action)
	switch g.Action {
	case config.ActionProxy:
		policy := "自动"
		switch g.Policy {
		case config.PolicyFallback:
			policy = "故障转移"
		case config.PolicyFixed:
			policy = "固定"
		}
		action = "代理/" + policy
	case config.ActionDirect:
		action = "直连"
	case config.ActionReject:
		action = "拦截"
	}
	lock := ""
	if g.Locked {
		lock = " · 锁出口"
	}
	return fmt.Sprintf("%s · %d服务 %d规则%s", action, len(g.Services), len(g.Rules), lock)
}

func diffRuleSets(local, remote []config.RuleSetSpec, add func(DiffItem)) {
	remoteByID := map[string]config.RuleSetSpec{}
	for _, rs := range remote {
		remoteByID[rs.ID] = rs
	}
	localByID := map[string]bool{}
	for _, ls := range local {
		localByID[ls.ID] = true
		rs, ok := remoteByID[ls.ID]
		if !ok {
			add(DiffItem{
				Section:      "ruleset",
				Kind:         "removed",
				Name:         ruleSetLabel(ls),
				LocalSummary: ruleSetSummary(ls),
			})
			continue
		}
		if ls != rs {
			add(DiffItem{
				Section:       "ruleset",
				Kind:          "changed",
				Name:          ruleSetLabel(rs),
				LocalSummary:  ruleSetSummary(ls),
				RemoteSummary: ruleSetSummary(rs),
			})
		}
	}
	for _, rs := range remote {
		if localByID[rs.ID] {
			continue
		}
		add(DiffItem{
			Section:       "ruleset",
			Kind:          "added",
			Name:          ruleSetLabel(rs),
			RemoteSummary: ruleSetSummary(rs),
		})
	}
}

func ruleSetLabel(rs config.RuleSetSpec) string {
	if strings.TrimSpace(rs.Name) != "" {
		return rs.Name
	}
	return rs.ID
}

func ruleSetSummary(rs config.RuleSetSpec) string {
	state := "启用"
	if !rs.Enabled {
		state = "停用"
	}
	return fmt.Sprintf("分组:%s · %s", rs.GroupID, state)
}

func routingModeSummary(c config.SharedConfig) string {
	if c.ImportedRoutingProviderID == "" {
		return "Vane 场景路由"
	}
	if p, ok := c.ProviderByID(c.ImportedRoutingProviderID); ok && p.Name != "" {
		return "跟随订阅(" + p.Name + ")"
	}
	return "跟随订阅(" + c.ImportedRoutingProviderID + ")"
}

func generalSummary(g config.GeneralPrefs) string {
	return fmt.Sprintf("测速间隔%ds · 并发%d · 日志:%s · 主题:%s",
		g.SpeedTestIntervalSec, g.SpeedTestConcurrency, g.LogLevel, g.Theme)
}

// MergeShared merges remote shared settings into local in compatible mode without
// discarding local-only providers, route groups, rules, or rule sets.
func MergeShared(local, remote config.SharedConfig) (config.SharedConfig, error) {
	body, err := json.Marshal(local)
	if err != nil {
		return config.SharedConfig{}, fmt.Errorf("sync: clone local config: %w", err)
	}
	var out config.SharedConfig
	if err := json.Unmarshal(body, &out); err != nil {
		return config.SharedConfig{}, fmt.Errorf("sync: clone local config: %w", err)
	}

	// 1. Providers: preserve all local providers; update matched metadata, append remote-only.
	localIdxByID := map[string]int{}
	localIdxBySubURL := map[string]int{}
	for i, lp := range out.Providers {
		localIdxByID[lp.ID] = i
		if lp.Kind == config.ProviderSubscription && strings.TrimSpace(lp.URL) != "" {
			localIdxBySubURL[strings.TrimSpace(lp.URL)] = i
		}
	}
	remoteProviderMap := map[string]string{}
	for _, rp := range remote.Providers {
		idx, ok := localIdxByID[rp.ID]
		if !ok && rp.Kind == config.ProviderSubscription && strings.TrimSpace(rp.URL) != "" {
			idx, ok = localIdxBySubURL[strings.TrimSpace(rp.URL)]
		}
		if ok {
			lp := &out.Providers[idx]
			remoteProviderMap[rp.ID] = lp.ID
			keepFileName := lp.FileName
			*lp = rp
			lp.ID = remoteProviderMap[rp.ID]
			if keepFileName != "" {
				lp.FileName = keepFileName
			}
			continue
		}
		remoteProviderMap[rp.ID] = rp.ID
		out.Providers = append(out.Providers, rp)
	}

	// 2. RouteGroups: merge matched groups and append remote-only groups.
	localRouteIdx := map[string]int{}
	for i, lg := range out.RouteGroups {
		localRouteIdx[lg.ID] = i
	}
	for _, rg := range remote.RouteGroups {
		idx, ok := localRouteIdx[rg.ID]
		if !ok {
			cloned := rg
			cloned.ProviderFilter = remapProviderIDs(rg.ProviderFilter, remoteProviderMap)
			out.RouteGroups = append(out.RouteGroups, cloned)
			continue
		}
		lg := &out.RouteGroups[idx]
		lg.Services = unionServices(lg.Services, rg.Services)
		lg.Rules = unionRules(lg.Rules, rg.Rules)
		lg.RegionFilter = unionStrings(lg.RegionFilter, rg.RegionFilter)
		lg.ProviderFilter = unionStrings(lg.ProviderFilter, remapProviderIDs(rg.ProviderFilter, remoteProviderMap))
		if lg.TargetURL == "" {
			lg.TargetURL = rg.TargetURL
		}
		if lg.ExpectedStatus == "" {
			lg.ExpectedStatus = rg.ExpectedStatus
		}
		if lg.RefusedStatus == "" {
			lg.RefusedStatus = rg.RefusedStatus
		}
		if (lg.SelectionMode == "" || lg.SelectionMode == config.SelectionAll) &&
			(rg.SelectionMode == config.SelectionInclude || rg.SelectionMode == config.SelectionExclude) {
			lg.SelectionMode = rg.SelectionMode
			lg.SelectedNodes = append([]string{}, rg.SelectedNodes...)
			lg.IncludeFilter = rg.IncludeFilter
			lg.ExcludeFilter = rg.ExcludeFilter
			lg.FilterRegex = rg.FilterRegex
		} else if lg.SelectionMode == rg.SelectionMode &&
			(lg.SelectionMode == config.SelectionInclude || lg.SelectionMode == config.SelectionExclude) {
			lg.SelectedNodes = unionStrings(lg.SelectedNodes, rg.SelectedNodes)
		}
	}

	// 3. RuleSets: keep all local rule sets, append remote-only.
	seenRS := map[string]bool{}
	seenRSKey := map[string]bool{}
	for _, ls := range out.RuleSets {
		seenRS[ls.ID] = true
		if ls.URL != "" {
			seenRSKey[ls.URL+"|"+ls.GroupID] = true
		}
	}
	for _, rs := range remote.RuleSets {
		key := rs.URL + "|" + rs.GroupID
		if seenRS[rs.ID] || (rs.URL != "" && seenRSKey[key]) {
			continue
		}
		seenRS[rs.ID] = true
		if rs.URL != "" {
			seenRSKey[key] = true
		}
		out.RuleSets = append(out.RuleSets, rs)
	}

	// 4. ImportedRoutingProviderID: keep local when set, otherwise adopt remote.
	if out.ImportedRoutingProviderID == "" && remote.ImportedRoutingProviderID != "" {
		if mapped, ok := remoteProviderMap[remote.ImportedRoutingProviderID]; ok {
			out.ImportedRoutingProviderID = mapped
		}
	}

	// 5. General: fill only missing local preferences.
	if out.General.SpeedTestIntervalSec <= 0 {
		out.General.SpeedTestIntervalSec = remote.General.SpeedTestIntervalSec
	}
	if out.General.SpeedTestConcurrency <= 0 {
		out.General.SpeedTestConcurrency = remote.General.SpeedTestConcurrency
	}
	if out.General.LogLevel == "" {
		out.General.LogLevel = remote.General.LogLevel
	}
	if out.General.Theme == "" {
		out.General.Theme = remote.General.Theme
	}
	if out.General.Language == "" {
		out.General.Language = remote.General.Language
	}

	if err := out.Validate(); err != nil {
		return config.SharedConfig{}, err
	}
	return out, nil
}

func remapProviderIDs(ids []string, mapping map[string]string) []string {
	if len(ids) == 0 {
		return nil
	}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if mapped, ok := mapping[id]; ok {
			out = append(out, mapped)
		} else {
			out = append(out, id)
		}
	}
	return out
}

func unionServices(local, remote []config.ServiceRef) []config.ServiceRef {
	seen := make(map[config.ServiceRef]bool, len(local))
	out := make([]config.ServiceRef, 0, len(local)+len(remote))
	for _, s := range local {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	for _, s := range remote {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

func unionRules(local, remote []config.UserRule) []config.UserRule {
	seenID := make(map[string]bool, len(local))
	seenSig := make(map[string]bool, len(local))
	out := make([]config.UserRule, 0, len(local)+len(remote))
	sig := func(r config.UserRule) string {
		if r.Type != "" && r.Value != "" {
			return strings.ToUpper(r.Type) + "|" + strings.ToLower(strings.TrimSpace(r.Value))
		}
		return strings.TrimSpace(r.Text)
	}
	for _, r := range local {
		if r.ID != "" {
			seenID[r.ID] = true
		}
		seenSig[sig(r)] = true
		out = append(out, r)
	}
	for _, r := range remote {
		k := sig(r)
		if (r.ID != "" && seenID[r.ID]) || (k != "" && seenSig[k]) {
			continue
		}
		if r.ID != "" {
			seenID[r.ID] = true
		}
		if k != "" {
			seenSig[k] = true
		}
		out = append(out, r)
	}
	return out
}

func unionStrings(local, remote []string) []string {
	seen := make(map[string]bool, len(local))
	out := make([]string, 0, len(local)+len(remote))
	for _, s := range local {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	for _, s := range remote {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

// Backup encrypts and uploads this device's shared configuration to WebDAV.
func (m *Manager) Backup(ctx context.Context) error {
	m.flow.Lock()
	defer m.flow.Unlock()

	proxyAddr := m.resolveProxyAddr()
	m.mu.Lock()
	client, err := m.client(proxyAddr)
	passphrase := m.secrets.Passphrase
	device := m.state.DeviceName
	if err == nil {
		m.state.Status = StatusSyncing
		m.state.LastMessage = ""
	}
	m.mu.Unlock()
	if err != nil {
		return err
	}

	local, err := m.store.Shared().CanonicalHash()
	if err != nil {
		m.fail(err)
		return err
	}
	if _, err := m.push(ctx, client, local, passphrase, device); err != nil {
		return err
	}
	m.mu.Lock()
	m.state.LastMessage = "已备份本机配置到云端"
	m.mu.Unlock()
	return m.saveState()
}

// PreviewRestore fetches and decrypts the remote backup without changing local state,
// returning a section-by-section diff against the current configuration.
func (m *Manager) PreviewRestore(ctx context.Context) (RestorePreview, error) {
	m.flow.Lock()
	defer m.flow.Unlock()

	proxyAddr := m.resolveProxyAddr()
	m.mu.Lock()
	client, err := m.client(proxyAddr)
	passphrase := m.secrets.Passphrase
	m.mu.Unlock()
	if err != nil {
		return RestorePreview{}, err
	}

	localHash, err := m.store.Shared().CanonicalHash()
	if err != nil {
		return RestorePreview{}, err
	}

	remoteBytes, found, err := client.Get(ctx)
	if err != nil {
		return RestorePreview{}, err
	}
	if !found {
		return RestorePreview{Found: false, LocalHash: localHash, Items: []DiffItem{}}, nil
	}

	payload, err := Open(remoteBytes, passphrase)
	if err != nil {
		return RestorePreview{}, err
	}

	items, summary := DiffShared(m.store.Shared(), payload.Shared)
	return RestorePreview{
		Found:        true,
		Same:         localHash == payload.ContentHash && len(items) == 0,
		RemoteDevice: payload.DeviceName,
		RemoteTime:   payload.UpdatedAt,
		LocalHash:    localHash,
		RemoteHash:   payload.ContentHash,
		Summary:      summary,
		Items:        items,
	}, nil
}

// Restore applies the remote backup in either "merge" (compatible) or "overwrite" mode,
// saving an undo copy of local shared.json beforehand.
func (m *Manager) Restore(ctx context.Context, mode string) (bool, error) {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode != "merge" && mode != "overwrite" {
		return false, fmt.Errorf("sync: restore mode must be \"merge\" or \"overwrite\", not %q", mode)
	}

	m.flow.Lock()
	defer m.flow.Unlock()

	proxyAddr := m.resolveProxyAddr()
	m.mu.Lock()
	client, err := m.client(proxyAddr)
	passphrase := m.secrets.Passphrase
	if err == nil {
		m.state.Status = StatusSyncing
		m.state.LastMessage = ""
	}
	m.mu.Unlock()
	if err != nil {
		return false, err
	}

	remoteBytes, found, err := client.Get(ctx)
	if err != nil {
		m.fail(err)
		return false, err
	}
	if !found {
		err := errors.New("sync: 远端尚无备份文件")
		m.fail(err)
		return false, err
	}

	payload, err := Open(remoteBytes, passphrase)
	if err != nil {
		m.fail(err)
		return false, err
	}

	if err := m.saveUndo(); err != nil {
		m.fail(err)
		return false, err
	}

	if mode == "overwrite" {
		if err := m.store.ReplaceShared(payload.Shared); err != nil {
			m.fail(err)
			return false, err
		}
		m.mu.Lock()
		m.state.BaseHash = payload.ContentHash
		m.state.RemoteHash = payload.ContentHash
		m.state.Status = StatusPulled
		m.state.LastSyncAt = time.Now().UnixMilli()
		m.state.Conflict = nil
		m.state.HasUndo = true
		m.state.LastMessage = "已用云端备份覆盖本机配置"
		m.mu.Unlock()
		return true, m.saveState()
	}

	merged, err := MergeShared(m.store.Shared(), payload.Shared)
	if err != nil {
		m.fail(err)
		return false, err
	}
	if err := m.store.ReplaceShared(merged); err != nil {
		m.fail(err)
		return false, err
	}
	m.mu.Lock()
	m.state.BaseHash = ""
	m.state.RemoteHash = payload.ContentHash
	m.state.Status = StatusPulled
	m.state.LastSyncAt = time.Now().UnixMilli()
	m.state.Conflict = nil
	m.state.HasUndo = true
	m.state.LastMessage = "已按兼容模式合并恢复云端配置"
	m.mu.Unlock()
	return true, m.saveState()
}
