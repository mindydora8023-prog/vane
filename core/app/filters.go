package app

// Route-group node selection: the primary mode (all / include / exclude) over exact
// node names, the advanced keyword/regex filters folded on top, the live preview the
// editor calls as a user ticks boxes, and the save that refuses an empty selection.
//
// The preview compiles the same filter the compiler writes, so "the preview says 12
// nodes" and "the engine kept 12 nodes" are one statement. An exact node list is
// never written into a group's `proxies:` (mihomo rejects provider nodes there); it
// becomes an anchored `^(A|B)$` on the group's `filter`/`exclude-filter`.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/vane-proxy/vane/core/api"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/engine"
	"github.com/vane-proxy/vane/core/routes"
)

// groupNodePoolFromTable is the fallback pool: the nodes a group's automatic
// outbound currently governs, read from the engine's proxy table.
func groupNodePoolFromTable(proxies engine.Proxies, groupID string) ([]string, bool) {
	if proxies == nil {
		return nil, false
	}
	auto, ok := proxies[routes.OutboundAuto(groupID)]
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(auto.All))
	for _, name := range auto.All {
		if name == "DIRECT" || name == "REJECT" {
			continue
		}
		out = append(out, name)
	}
	if len(out) == 0 {
		return nil, false
	}
	return out, true
}

// poolForGroup is a group's full node pool: every node its participating providers
// hold, before the group's selection narrows it. The per-provider cache is the
// unfiltered source; the proxy table's group list is the fallback.
func poolForGroup(shared config.SharedConfig, nodes map[string][]string, proxies engine.Proxies, g config.RouteGroupSpec) ([]string, bool) {
	if pool, known := routes.ProviderNodePool(shared, nodes, g.ProviderFilter); known {
		return pool, true
	}
	return groupNodePoolFromTable(proxies, g.ID)
}

// matchedNodeCount is how many of a pool the group's stored filter keeps.
func matchedNodeCount(g config.RouteGroupSpec, pool []string) int {
	filter, err := routes.NodeFilterFor(g)
	if err != nil {
		return 0
	}
	matched := 0
	for _, name := range pool {
		if filter.Matches(name) {
			matched++
		}
	}
	return matched
}

// draftGroup builds a RouteGroupSpec from a preview request plus the stored group's
// legacy region list, so the draft compiles exactly as it would be saved.
func draftGroup(shared config.SharedConfig, groupID string, req api.RouteFilterPreviewRequest) config.RouteGroupSpec {
	g := config.RouteGroupSpec{
		ID:            groupID,
		SelectionMode: req.SelectionMode,
		SelectedNodes: req.SelectedNodes,
		IncludeFilter: req.IncludeFilter,
		ExcludeFilter: req.ExcludeFilter,
		FilterRegex:   req.FilterRegex,
	}
	if groupID != "" {
		if stored, ok := shared.GroupByID(groupID); ok {
			g.RegionFilter = stored.RegionFilter
		}
	}
	return g
}

// PreviewRouteFilter reports what a draft selection would pick right now, and which
// of the ticked nodes no longer exist.
func (a *App) PreviewRouteFilter(req api.RouteFilterPreviewRequest) api.RouteFilterPreview {
	shared := a.store.Shared()
	g := draftGroup(shared, req.GroupID, req)

	filter, err := routes.BuildRouteFilter(g)
	if err != nil {
		return api.RouteFilterPreview{Sample: []string{}, Missing: []string{}, Error: err.Error()}
	}

	pool, known := a.previewPool(req.GroupID, req.ProviderFilter)
	sample := []string{}
	matched := 0
	present := make(map[string]bool, len(pool))
	for _, name := range pool {
		present[name] = true
		if filter.Matches(name) {
			matched++
			if len(sample) < 8 {
				sample = append(sample, name)
			}
		}
	}
	missing := []string{}
	for _, name := range req.SelectedNodes {
		if !present[name] {
			missing = append(missing, name)
		}
	}
	return api.RouteFilterPreview{
		Total:   len(pool),
		Matched: matched,
		Sample:  sample,
		Known:   known,
		Missing: missing,
	}
}

// previewPool is the node names a preview measures against.
func (a *App) previewPool(groupID string, providerFilter []string) ([]string, bool) {
	a.mu.RLock()
	controller := a.controller
	nodes := a.providerNodes
	a.mu.RUnlock()

	g := config.RouteGroupSpec{ID: groupID, ProviderFilter: providerFilter}
	if pool, known := routes.ProviderNodePool(a.store.Shared(), nodes, providerFilter); known {
		return pool, true
	}
	if controller != nil && groupID != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if proxies, err := controller.GetProxies(ctx); err == nil {
			if pool, known := groupNodePoolFromTable(proxies, g.ID); known {
				return pool, true
			}
		}
	}
	return nil, false
}

// SetRouteFilters saves a group's node selection, refusing a config that would
// empty the group or an include list with nothing valid selected.
func (a *App) SetRouteFilters(groupID string, req api.RouteFilterRequest) error {
	g := config.RouteGroupSpec{
		ID:            groupID,
		SelectionMode: req.SelectionMode,
		SelectedNodes: req.SelectedNodes,
		IncludeFilter: req.IncludeFilter,
		ExcludeFilter: req.ExcludeFilter,
		FilterRegex:   req.FilterRegex,
	}
	// A bad regex is refused before the store is touched.
	if _, err := routes.BuildRouteFilter(g); err != nil {
		return err
	}

	preview := a.PreviewRouteFilter(api.RouteFilterPreviewRequest{
		GroupID:        groupID,
		SelectionMode:  req.SelectionMode,
		SelectedNodes:  req.SelectedNodes,
		IncludeFilter:  req.IncludeFilter,
		ExcludeFilter:  req.ExcludeFilter,
		FilterRegex:    req.FilterRegex,
		ProviderFilter: req.ProviderFilter,
	})
	if preview.Error != "" {
		return errors.New(preview.Error)
	}

	mode := req.SelectionMode
	if mode == "" {
		mode = config.SelectionAll
	}
	if mode == config.SelectionInclude && len(normaliseList(req.SelectedNodes)) == 0 {
		return errors.New("只选模式请至少勾选一个节点")
	}
	if preview.Known && preview.Total > 0 && preview.Matched == 0 {
		if mode == config.SelectionInclude {
			return errors.New("所勾选节点均已失效，请重新选择或清理后再保存")
		}
		if mode == config.SelectionExclude && len(req.SelectedNodes) >= preview.Total {
			return fmt.Errorf("排除后没有剩余节点（共 %d 个）", preview.Total)
		}
		if strings.TrimSpace(req.IncludeFilter) != "" || strings.TrimSpace(req.ExcludeFilter) != "" {
			return fmt.Errorf("筛选命中 0 个节点（共 %d 个），请调整后再保存", preview.Total)
		}
	}

	if err := a.store.UpdateShared(func(c *config.SharedConfig) error {
		for i := range c.RouteGroups {
			if c.RouteGroups[i].ID != groupID {
				continue
			}
			c.RouteGroups[i].SelectionMode = mode
			c.RouteGroups[i].SelectedNodes = normaliseList(req.SelectedNodes)
			c.RouteGroups[i].IncludeFilter = strings.TrimSpace(req.IncludeFilter)
			c.RouteGroups[i].ExcludeFilter = strings.TrimSpace(req.ExcludeFilter)
			c.RouteGroups[i].FilterRegex = req.FilterRegex
			c.RouteGroups[i].ProviderFilter = normaliseList(req.ProviderFilter)
			return nil
		}
		return fmt.Errorf("app: no route group %q", groupID)
	}); err != nil {
		return err
	}
	a.scheduleAutoSync()
	if err := a.reloadBackground(); err != nil {
		return err
	}
	a.broadcastSnapshot()
	return nil
}

// normaliseList trims, drops blanks and duplicates, preserving order.
func normaliseList(list []string) []string {
	out := make([]string, 0, len(list))
	seen := map[string]bool{}
	for _, item := range list {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" || seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		out = append(out, trimmed)
	}
	return out
}

