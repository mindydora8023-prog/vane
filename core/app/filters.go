package app

// Route-group node filters: the preview the editor calls as a user types, the save
// that follows it, and the one number the two share.
//
// The preview compiles the same NodeFilter the compiler writes, so "the preview
// says 12 nodes" and "the engine kept 12 nodes" are the same statement. A known
// zero-hit selection is refused here as well as in the UI, because a client is not
// where a config that empties a group should be stopped.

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

// groupNodePool returns the node names a proxy group currently governs.
//
// The source is the group's automatic outbound in the engine's proxy table: for a
// `use` group its `all` list is exactly the provider nodes that passed the stored
// filter, with their suffixes. Reading it is more reliable than a per-provider map,
// whose suffix match can lag a reload, and it needs no live provider query.
func groupNodePool(proxies engine.Proxies, groupID string) ([]string, bool) {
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

// matchedNodeCount is how many of a group's pooled nodes its stored filter keeps.
func matchedNodeCount(g config.RouteGroupSpec, proxies engine.Proxies) int {
	filter, err := routes.NodeFilterFor(g)
	if err != nil {
		return 0
	}
	pool, known := groupNodePool(proxies, g.ID)
	if !known {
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

// PreviewRouteFilter reports what a draft filter would select right now.
func (a *App) PreviewRouteFilter(req api.RouteFilterPreviewRequest) api.RouteFilterPreview {
	shared := a.store.Shared()
	// The legacy region allow list on the group still narrows the include side, so
	// it is merged in exactly as the compiler does.
	var regions []string
	if req.GroupID != "" {
		if g, ok := shared.GroupByID(req.GroupID); ok {
			regions = g.RegionFilter
		}
	}

	filter, err := routes.BuildNodeFilter(regions, req.IncludeFilter, req.ExcludeFilter, req.FilterRegex)
	if err != nil {
		return api.RouteFilterPreview{Sample: []string{}, Error: err.Error()}
	}

	pool, known := a.previewPool(req.GroupID, req.ProviderFilter)
	sample := []string{}
	matched := 0
	for _, name := range pool {
		if filter.Matches(name) {
			matched++
			if len(sample) < 8 {
				sample = append(sample, name)
			}
		}
	}
	return api.RouteFilterPreview{
		Total:   len(pool),
		Matched: matched,
		Sample:  sample,
		Known:   known,
	}
}

// previewPool is the node names a preview measures against: the group's own nodes
// from the live proxy table, or the cached per-provider map when the engine cannot
// be read.
func (a *App) previewPool(groupID string, providerFilter []string) ([]string, bool) {
	a.mu.RLock()
	controller := a.controller
	nodes := a.providerNodes
	a.mu.RUnlock()

	if controller != nil && groupID != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if proxies, err := controller.GetProxies(ctx); err == nil {
			if pool, known := groupNodePool(proxies, groupID); known {
				return pool, true
			}
		}
	}
	return routes.ProviderNodePool(a.store.Shared(), nodes, providerFilter)
}

// SetRouteFilters saves a group's node filters, refusing a config that would empty
// the group when the pool is known.
func (a *App) SetRouteFilters(groupID string, req api.RouteFilterRequest) error {
	// A bad regex is refused before the store is touched; the compiler would only
	// warn and drop it, which is right for a config that already exists but wrong
	// for one a user is saved from.
	if _, err := routes.BuildNodeFilter(nil, req.IncludeFilter, req.ExcludeFilter, req.FilterRegex); err != nil {
		return err
	}

	preview := a.PreviewRouteFilter(api.RouteFilterPreviewRequest{
		GroupID:        groupID,
		IncludeFilter:  req.IncludeFilter,
		ExcludeFilter:  req.ExcludeFilter,
		FilterRegex:    req.FilterRegex,
		ProviderFilter: req.ProviderFilter,
	})
	if preview.Error != "" {
		return errors.New(preview.Error)
	}
	hasFilter := strings.TrimSpace(req.IncludeFilter) != "" || strings.TrimSpace(req.ExcludeFilter) != ""
	if hasFilter && preview.Known && preview.Total > 0 && preview.Matched == 0 {
		return fmt.Errorf("筛选命中 0 个节点（共 %d 个），请调整关键词后再保存", preview.Total)
	}

	if err := a.store.UpdateShared(func(c *config.SharedConfig) error {
		for i := range c.RouteGroups {
			if c.RouteGroups[i].ID != groupID {
				continue
			}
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
