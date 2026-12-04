package api

// Provider management over HTTP. Adding a provider is the one operation that
// reaches the network, and it does so through the provider package's controlled
// fetch, not through anything the caller chooses beyond a URL.

import (
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/provider"
)

// handleProviders lists and adds providers.
func (s *Server) handleProviders(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, s.app.Snapshot().Providers)

	case http.MethodPost:
		var req ProviderRequest
		if !decode(w, r, &req) {
			return
		}
		view, err := s.addProvider(req)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, view)

	default:
		writeError(w, http.StatusMethodNotAllowed, "use GET or POST")
	}
}

// fetchSubscription downloads a subscription by the route this device needs.
//
// When the engine is running, the fetch goes through Vane's own mixed port with a direct
// fallback. That ordering is what makes the same code work in both places it runs:
//
//   - On Android, Vane is excluded from its own TUN device (a VPN that carried its own
//     outbound traffic would loop), so its sockets leave the phone directly. A
//     subscription host that is blocked on the phone's own network is reachable only
//     through the tunnel, and the tunnel's front door is the mixed port. Fetching
//     directly there fails with a network error the user cannot act on.
//
//   - On a desktop that is not taking over, or before the first node exists, the proxy is
//     not usable yet. The fallback keeps a first subscription - the one that has to
//     succeed before there is anything to route through - working.
//
// The engine's mixed port is read from the snapshot rather than assumed, because it is a
// user setting and the default is not the only value.
func (s *Server) fetchSubscription(rawURL string) ([]byte, provider.Usage, error) {
	if snap := s.app.Snapshot(); snap != nil && snap.Takeover.EngineRunning && snap.Takeover.MixedPort > 0 {
		proxy := fmt.Sprintf("127.0.0.1:%d", snap.Takeover.MixedPort)
		return provider.FetchWithFallback(rawURL, proxy)
	}
	return provider.Fetch(rawURL)
}

// addProvider validates and stores one provider, fetching its nodes once so the
// row can show a count and a quota straight away.
func (s *Server) addProvider(req ProviderRequest) (ProviderView, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = defaultProviderName(req)
	}

	// The id is derived from the name and a short hash of the source, so adding
	// the same subscription twice is a change rather than a duplicate.
	id := "p-" + shortToken(name+req.URL+strings.Join(req.Links, ","))
	fileName := id + ".yaml"

	spec := config.ProviderSpec{
		ID: id, Name: name, Kind: req.Kind, URL: strings.TrimSpace(req.URL),
		Links: req.Links, FileName: fileName,
		Enabled: req.Enabled, UpdateHours: req.UpdateHours,
	}
	if spec.Kind == "" {
		spec.Kind = config.ProviderSubscription
	}
	if spec.Kind == config.ProviderFile && req.FileName != "" {
		spec.FileName = req.FileName
		fileName = req.FileName
	}

	// Fetch now, so a bad URL is refused while the user is looking at it rather
	// than discovered later in the log.
	var meta provider.Meta
	switch spec.Kind {
	case config.ProviderSubscription:
		if spec.URL == "" {
			return ProviderView{}, errors.New("a subscription needs a URL")
		}
		body, usage, err := s.fetchSubscription(spec.URL)
		if err != nil {
			return ProviderView{}, err
		}
		inspected, err := provider.Inspect(body)
		if err != nil {
			return ProviderView{}, err
		}
		if err := provider.Save(filepath.Join(s.app.Store().Dir(), "providers"), fileName, body); err != nil {
			return ProviderView{}, err
		}
		spec.HasImportedRouting = inspected.HasImportedRouting
		spec.ImportedGroupNames = inspected.ImportedGroupNames
		meta = provider.Meta{
			ID: id, Usage: usage, NodeCount: inspected.NodeCount,
			HasImportedRouting: inspected.HasImportedRouting,
			ImportedGroupNames: inspected.ImportedGroupNames,
			Fetched:            nowTime(),
		}

	case config.ProviderInline:
		wrapped, count, err := provider.WrapLinks(spec.Links)
		if err != nil {
			return ProviderView{}, err
		}
		if err := provider.Save(filepath.Join(s.app.Store().Dir(), "providers"), fileName, wrapped); err != nil {
			return ProviderView{}, err
		}
		meta = provider.Meta{ID: id, NodeCount: count, Fetched: nowTime()}

	case config.ProviderFile:
		// A picked file is copied by the caller; here it only needs to exist.
		if spec.FileName == "" {
			return ProviderView{}, errors.New("a file provider needs a file")
		}
	}

	if err := s.app.Store().UpdateShared(func(c *config.SharedConfig) error {
		// Adding the same id again replaces the old row rather than duplicating it.
		for i := range c.Providers {
			if c.Providers[i].ID == id {
				c.Providers[i] = spec
				return nil
			}
		}
		c.Providers = append(c.Providers, spec)
		return nil
	}); err != nil {
		return ProviderView{}, err
	}

	// Record what the fetch found, so the row shows a count and a quota.
	metas, _ := provider.LoadMeta(s.app.Store().Dir())
	metas[id] = meta
	if err := provider.SaveMeta(s.app.Store().Dir(), metas); err != nil {
		return ProviderView{}, err
	}

	return ProviderView{
		ID: spec.ID, Name: spec.Name, Kind: spec.Kind, Enabled: spec.Enabled,
		URL: spec.URL, NodeCount: meta.NodeCount, FetchedAt: meta.Fetched.UnixMilli(),
		Usage: UsageView{
			Used: meta.Usage.Used(), Total: meta.Usage.Total, Remaining: meta.Usage.Remaining(),
		},
		HasImportedRouting: spec.HasImportedRouting,
		UpdateHours:        spec.UpdateHours,
	}, nil
}

// handleProviderByID serves /v1/providers/{id}/{action}.
func (s *Server) handleProviderByID(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/v1/providers/")
	parts := strings.Split(rest, "/")
	if len(parts) < 1 || parts[0] == "" {
		writeError(w, http.StatusNotFound, "no provider named")
		return
	}
	id := parts[0]
	action := ""
	if len(parts) > 1 {
		action = parts[1]
	}

	switch action {
	case "":
		s.providerItem(w, r, id)
	case "refresh":
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "use POST")
			return
		}
		view, err := s.refreshProvider(id)
		if err != nil {
			writeError(w, http.StatusBadGateway, err.Error())
			return
		}
		writeJSON(w, view)
	case "use-imported":
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "use POST")
			return
		}
		if err := s.setImportedRouting(id); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, OKResponse{OK: true})
	default:
		writeError(w, http.StatusNotFound, "unknown action "+action)
	}
}

// providerItem serves one provider: read it, change it, or remove it.
func (s *Server) providerItem(w http.ResponseWriter, r *http.Request, id string) {
	switch r.Method {
	case http.MethodGet:
		for _, p := range s.app.Snapshot().Providers {
			if p.ID == id {
				writeJSON(w, p)
				return
			}
		}
		writeError(w, http.StatusNotFound, "no such provider")

	case http.MethodPatch:
		var patch ProviderPatch
		if !decode(w, r, &patch) {
			return
		}
		if err := s.app.Store().UpdateShared(func(c *config.SharedConfig) error {
			for i := range c.Providers {
				if c.Providers[i].ID != id {
					continue
				}
				if patch.Name != nil {
					c.Providers[i].Name = *patch.Name
				}
				if patch.Enabled != nil {
					c.Providers[i].Enabled = *patch.Enabled
				}
				if patch.UpdateHours != nil {
					c.Providers[i].UpdateHours = *patch.UpdateHours
				}
				return nil
			}
			return errors.New("no such provider")
		}); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, OKResponse{OK: true})

	case http.MethodDelete:
		if err := s.app.Store().UpdateShared(func(c *config.SharedConfig) error {
			for i := range c.Providers {
				if c.Providers[i].ID == id {
					c.Providers = append(c.Providers[:i], c.Providers[i+1:]...)
					// A provider whose routing was in use takes that choice with it.
					if c.ImportedRoutingProviderID == id {
						c.ImportedRoutingProviderID = ""
					}
					return nil
				}
			}
			return errors.New("no such provider")
		}); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, OKResponse{OK: true})

	default:
		writeError(w, http.StatusMethodNotAllowed, "use GET, PATCH or DELETE")
	}
}

// refreshProvider re-downloads one subscription and updates its metadata.
func (s *Server) refreshProvider(id string) (ProviderView, error) {
	var spec config.ProviderSpec
	found := false
	for _, p := range s.app.Store().Shared().Providers {
		if p.ID == id {
			spec, found = p, true
			break
		}
	}
	if !found {
		return ProviderView{}, errors.New("no such provider")
	}

	metas, _ := provider.LoadMeta(s.app.Store().Dir())
	meta := metas[id]
	meta.ID = id

	if spec.Kind == config.ProviderSubscription && spec.URL != "" {
		body, usage, err := s.fetchSubscription(spec.URL)
		if err != nil {
			// A failed refresh keeps the last good copy and says so on the row.
			meta.LastError = err.Error()
			metas[id] = meta
			_ = provider.SaveMeta(s.app.Store().Dir(), metas)
			return ProviderView{
				ID: spec.ID, Name: spec.Name, Kind: spec.Kind, Enabled: spec.Enabled,
				URL: spec.URL, LastError: meta.LastError, NodeCount: meta.NodeCount,
			}, nil
		}
		inspected, err := provider.Inspect(body)
		if err != nil {
			meta.LastError = err.Error()
			metas[id] = meta
			_ = provider.SaveMeta(s.app.Store().Dir(), metas)
			return ProviderView{}, err
		}
		if err := provider.Save(filepath.Join(s.app.Store().Dir(), "providers"), spec.FileName, body); err != nil {
			return ProviderView{}, err
		}
		meta.Usage = usage
		meta.NodeCount = inspected.NodeCount
		meta.HasImportedRouting = inspected.HasImportedRouting
		meta.ImportedGroupNames = inspected.ImportedGroupNames
		meta.Fetched = nowTime()
		meta.LastError = ""
	}

	metas[id] = meta
	if err := provider.SaveMeta(s.app.Store().Dir(), metas); err != nil {
		return ProviderView{}, err
	}
	return ProviderView{
		ID: spec.ID, Name: spec.Name, Kind: spec.Kind, Enabled: spec.Enabled,
		URL: spec.URL, NodeCount: meta.NodeCount, FetchedAt: meta.Fetched.UnixMilli(),
		Usage: UsageView{
			Used: meta.Usage.Used(), Total: meta.Usage.Total, Remaining: meta.Usage.Remaining(),
		},
		HasImportedRouting: meta.HasImportedRouting,
		UpdateHours:        spec.UpdateHours,
	}, nil
}

// setImportedRouting puts one provider's own routing in use, or takes it out when
// id is empty.
func (s *Server) setImportedRouting(id string) error {
	var spec config.ProviderSpec
	if id != "" {
		found := false
		for _, p := range s.app.Store().Shared().Providers {
			if p.ID == id {
				spec, found = p, true
				break
			}
		}
		if !found {
			return errors.New("no such provider")
		}
		if !spec.HasImportedRouting {
			return errors.New("这份配置没有自带的路由组和规则")
		}
	}

	if err := s.app.Store().UpdateShared(func(c *config.SharedConfig) error {
		c.ImportedRoutingProviderID = id
		return nil
	}); err != nil {
		return err
	}
	// The routing change is a whole new config, so the engine reloads.
	return s.reloadAfterChange()
}

// defaultProviderName names a provider the user did not name.
func defaultProviderName(req ProviderRequest) string {
	if req.Kind == config.ProviderInline {
		return "粘贴的节点"
	}
	if host := hostOf(req.URL); host != "" {
		return host
	}
	return "订阅"
}

// hostOf extracts a host from a URL, for a provider name.
func hostOf(raw string) string {
	rest := raw
	if i := strings.Index(rest, "://"); i >= 0 {
		rest = rest[i+3:]
	}
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		rest = rest[:i]
	}
	if i := strings.LastIndex(rest, "@"); i >= 0 {
		rest = rest[i+1:]
	}
	if i := strings.Index(rest, ":"); i >= 0 {
		rest = rest[:i]
	}
	return rest
}
