package api

// Provider management over HTTP. Adding a provider is the one operation that
// reaches the network, and it does so through the provider package's controlled
// fetch, not through anything the caller chooses beyond a URL.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/provider"
)

// maxImportBodyBytes bounds the JSON body of a local file import. It is larger than
// maxBodyBytes because a 1 MB file arrives as a JSON string, whose escaping and
// envelope push it past the generic limit; anything above this is not a node file.
const maxImportBodyBytes = 3 << 20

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
// There are two routes and the choice between them is not cosmetic:
//
//   - Through Vane's own mixed port, with a direct fallback. That is for a device that is
//     already carrying traffic: on Android Vane is excluded from its own TUN device (a VPN
//     that carried its own outbound traffic would loop), so its sockets leave the phone
//     directly, and a subscription host blocked on that network is reachable only through
//     the tunnel. The tunnel's front door is the mixed port.
//
//   - Direct only. That is for a device that has nothing to route through yet: the engine
//     is stopped, or it is running but no provider is enabled. In that state the proxy
//     cannot work, and trying it means the user waits nine seconds for a connection the
//     engine was never going to make. Skipping it is not an optimisation; it is the honest
//     description of what the device can do.
//
// "At least one provider enabled" is the condition rather than the engine alone because an
// engine with no subscription has no nodes, and a mixed port with no nodes is a port that
// answers every request with an error. The engine is running in that state for reasons of
// its own - the UI is reading a snapshot - and that is not the same as being able to reach
// anything.
//
// The mixed port is read from the snapshot rather than assumed, because it is a user
// setting and the default is not the only value.
func (s *Server) fetchSubscription(rawURL string) ([]byte, provider.Usage, error) {
	snap := s.app.Snapshot()
	if snap != nil && snap.Takeover.EngineRunning && snap.Takeover.MixedPort > 0 && hasEnabledProvider(snap.Providers) {
		proxy := fmt.Sprintf("127.0.0.1:%d", snap.Takeover.MixedPort)
		return provider.FetchWithFallback(rawURL, proxy)
	}
	return provider.Fetch(rawURL)
}

// hasEnabledProvider reports whether any provider could give the engine a node.
func hasEnabledProvider(providers []ProviderView) bool {
	for _, p := range providers {
		if p.Enabled {
			return true
		}
	}
	return false
}

// addProvider validates and stores one provider, fetching its nodes once so the
// row can show a count and a quota straight away.
func (s *Server) addProvider(req ProviderRequest) (ProviderView, error) {
	if req.UpdateHours < 0 {
		return ProviderView{}, errors.New("updateHours must be >= 0")
	}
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
		DialerProxy: strings.TrimSpace(req.DialerProxy),
	}
	if spec.Kind == "" {
		spec.Kind = config.ProviderSubscription
	}
	if spec.Kind == config.ProviderFile && req.FileName != "" {
		trimmed := strings.TrimSpace(req.FileName)
		if trimmed == "." || trimmed == ".." || strings.ContainsAny(trimmed, `/\`) || filepath.Base(trimmed) != trimmed {
			return ProviderView{}, fmt.Errorf("invalid fileName %q", req.FileName)
		}
		spec.FileName = trimmed
		fileName = trimmed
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

	default:
		return ProviderView{}, fmt.Errorf("unknown provider kind %q", spec.Kind)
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

	// The store now has a provider the engine does not. Without the reload its nodes
	// never reach the proxy, and without the broadcast every open window keeps showing
	// the list it had before the user pressed Add. Both failures look identical from
	// the outside - "I added it and nothing happened" - which is why they happen
	// together here rather than at the next poll that happens to carry a snapshot.
	s.app.ScheduleAutoSync()
	if err := s.reloadAfterChange(); err != nil {
		s.app.BroadcastSnapshot()
		return ProviderView{}, err
	}
	s.app.BroadcastSnapshot()

	return providerViewFrom(spec, meta), nil
}

// handleProviderByID serves /v1/providers/{id}/{action}.
func (s *Server) handleProviderByID(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/v1/providers/")
	parts := strings.Split(rest, "/")
	if len(parts) > 2 || parts[0] == "" || (len(parts) == 2 && parts[1] == "") {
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
		// Locate the current provider first so URL/Links changes can be fetched and
		// validated before mutating stored config (keeping the old copy intact on error).
		var current config.ProviderSpec
		found := false
		for _, p := range s.app.Store().Shared().Providers {
			if p.ID == id {
				current, found = p, true
				break
			}
		}
		if !found {
			writeError(w, http.StatusBadRequest, "no such provider")
			return
		}

		var nextName *string
		if patch.Name != nil {
			trimmed := strings.TrimSpace(*patch.Name)
			if trimmed == "" {
				writeError(w, http.StatusBadRequest, "provider name cannot be empty")
				return
			}
			nextName = &trimmed
		}
		if patch.UpdateHours != nil && *patch.UpdateHours < 0 {
			writeError(w, http.StatusBadRequest, "updateHours must be >= 0")
			return
		}

		var newMeta *provider.Meta
		var nextURL *string
		var nextLinks *[]string
		var nextHasImported *bool
		var nextImportedGroups []string

		if patch.URL != nil {
			if current.Kind != config.ProviderSubscription {
				writeError(w, http.StatusBadRequest, "only subscription providers have a URL")
				return
			}
			trimmedURL := strings.TrimSpace(*patch.URL)
			if trimmedURL == "" {
				writeError(w, http.StatusBadRequest, "a subscription needs a URL")
				return
			}
			if trimmedURL != current.URL {
				body, usage, err := s.fetchSubscription(trimmedURL)
				if err != nil {
					writeError(w, http.StatusBadGateway, err.Error())
					return
				}
				inspected, err := provider.Inspect(body)
				if err != nil {
					writeError(w, http.StatusBadRequest, err.Error())
					return
				}
				fileName := current.FileName
				if fileName == "" {
					fileName = id + ".yaml"
				}
				if err := provider.Save(filepath.Join(s.app.Store().Dir(), "providers"), fileName, body); err != nil {
					writeError(w, http.StatusInternalServerError, err.Error())
					return
				}
				hasImp := inspected.HasImportedRouting
				nextHasImported = &hasImp
				nextImportedGroups = inspected.ImportedGroupNames
				m := provider.Meta{
					ID:                 id,
					Usage:              usage,
					NodeCount:          inspected.NodeCount,
					HasImportedRouting: inspected.HasImportedRouting,
					ImportedGroupNames: inspected.ImportedGroupNames,
					Fetched:            nowTime(),
				}
				newMeta = &m
			}
			nextURL = &trimmedURL
		}

		if patch.Links != nil {
			if current.Kind != config.ProviderInline {
				writeError(w, http.StatusBadRequest, "only inline providers have node links")
				return
			}
			cleaned := make([]string, 0, len(*patch.Links))
			for _, line := range *patch.Links {
				if t := strings.TrimSpace(line); t != "" {
					cleaned = append(cleaned, t)
				}
			}
			wrapped, count, err := provider.WrapLinks(cleaned)
			if err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			fileName := current.FileName
			if fileName == "" {
				fileName = id + ".yaml"
			}
			if err := provider.Save(filepath.Join(s.app.Store().Dir(), "providers"), fileName, wrapped); err != nil {
				writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
			m := provider.Meta{ID: id, NodeCount: count, Fetched: nowTime()}
			newMeta = &m
			nextLinks = &cleaned
		}

		if err := s.app.Store().UpdateShared(func(c *config.SharedConfig) error {
			for i := range c.Providers {
				if c.Providers[i].ID != id {
					continue
				}
				if nextName != nil {
					c.Providers[i].Name = *nextName
				}
				if nextURL != nil {
					c.Providers[i].URL = *nextURL
				}
				if nextLinks != nil {
					c.Providers[i].Links = *nextLinks
				}
				if nextHasImported != nil {
					c.Providers[i].HasImportedRouting = *nextHasImported
					c.Providers[i].ImportedGroupNames = nextImportedGroups
				}
				if patch.Enabled != nil {
					c.Providers[i].Enabled = *patch.Enabled
				}
				if patch.UpdateHours != nil {
					c.Providers[i].UpdateHours = *patch.UpdateHours
				}
				if patch.DialerProxy != nil {
					c.Providers[i].DialerProxy = strings.TrimSpace(*patch.DialerProxy)
				}
				return nil
			}
			return errors.New("no such provider")
		}); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if newMeta != nil {
			metas, _ := provider.LoadMeta(s.app.Store().Dir())
			metas[id] = *newMeta
			_ = provider.SaveMeta(s.app.Store().Dir(), metas)
		}
		// Enabling, disabling, renaming or editing a provider changes what the engine
		// compiles, and the window that sent the request is the one showing the stale row.
		s.app.ScheduleAutoSync()
		if err := s.reloadAfterChange(); err != nil {
			s.app.BroadcastSnapshot()
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.app.BroadcastSnapshot()
		writeJSON(w, OKResponse{OK: true})

	case http.MethodDelete:
		var removedFile string
		if err := s.app.Store().UpdateShared(func(c *config.SharedConfig) error {
			for i := range c.Providers {
				if c.Providers[i].ID == id {
					removedFile = c.Providers[i].FileName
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
		// Clean up cached provider YAML and metadata so deleted providers leave no orphans.
		storeDir := s.app.Store().Dir()
		if removedFile != "" {
			_ = os.Remove(filepath.Join(storeDir, "providers", removedFile))
		}
		if metas, err := provider.LoadMeta(storeDir); err == nil {
			delete(metas, id)
			_ = provider.SaveMeta(storeDir, metas)
		}
		// Removing a provider removes its nodes from the compiled config.
		s.app.ScheduleAutoSync()
		if err := s.reloadAfterChange(); err != nil {
			s.app.BroadcastSnapshot()
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.app.BroadcastSnapshot()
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
			// The row is the only place this error is shown, so the window has to hear
			// about it now rather than at the next tick that happens to carry a snapshot.
			s.app.BroadcastSnapshot()
			return providerViewFrom(spec, meta), nil
		}
		inspected, err := provider.Inspect(body)
		if err != nil {
			meta.LastError = err.Error()
			metas[id] = meta
			_ = provider.SaveMeta(s.app.Store().Dir(), metas)
			s.app.BroadcastSnapshot()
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
		if spec.HasImportedRouting != inspected.HasImportedRouting {
			spec.HasImportedRouting = inspected.HasImportedRouting
			_ = s.app.Store().UpdateShared(func(c *config.SharedConfig) error {
				for i := range c.Providers {
					if c.Providers[i].ID == id {
						c.Providers[i].HasImportedRouting = inspected.HasImportedRouting
						break
					}
				}
				return nil
			})
		}
	}

	metas[id] = meta
	if err := provider.SaveMeta(s.app.Store().Dir(), metas); err != nil {
		return ProviderView{}, err
	}
	// A refresh replaces the provider's nodes, so the engine recompiles and the
	// windows redraw with the new count.
	if err := s.reloadAfterChange(); err != nil {
		s.app.BroadcastSnapshot()
		return ProviderView{}, err
	}
	s.app.BroadcastSnapshot()
	return providerViewFrom(spec, meta), nil
}

func providerViewFrom(spec config.ProviderSpec, meta provider.Meta) ProviderView {
	var fetchedAt int64
	if !meta.Fetched.IsZero() {
		fetchedAt = meta.Fetched.UnixMilli()
	}
	usage := UsageView{
		Used:      meta.Usage.Used(),
		Total:     meta.Usage.Total,
		Remaining: meta.Usage.Remaining(),
	}
	if !meta.Usage.Expire.IsZero() {
		usage.ExpireAt = meta.Usage.Expire.UnixMilli()
	}
	hasImported := spec.HasImportedRouting || meta.HasImportedRouting
	return ProviderView{
		ID: spec.ID, Name: spec.Name, Kind: spec.Kind, Enabled: spec.Enabled,
		URL: spec.URL, Links: append([]string(nil), spec.Links...), NodeCount: meta.NodeCount, FetchedAt: fetchedAt,
		Usage:              usage,
		LastError:          meta.LastError,
		HasImportedRouting: hasImported,
		UpdateHours:        spec.UpdateHours,
		DialerProxy:        spec.DialerProxy,
	}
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
	// The routing change is a whole new config, so the engine reloads and every
	// window is told, or the routes page keeps showing the groups it had before.
	s.app.ScheduleAutoSync()
	if err := s.reloadAfterChange(); err != nil {
		s.app.BroadcastSnapshot()
		return err
	}
	s.app.BroadcastSnapshot()
	return nil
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

// handleProviderImport imports a local file as a file provider.
//
// The body carries the file's UTF-8 text, read by the picker. Validation is the
// core's job, not the picker's: the Windows webview and the Android SAF flow both
// send the same shape, and the answer (a provider view or the reason it was
// refused) is the same on both.
func (s *Server) handleProviderImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "use POST")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxImportBodyBytes+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "could not read the body")
		return
	}
	if len(body) > maxImportBodyBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "导入内容过大")
		return
	}
	var req ProviderImportRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	view, err := s.importProvider(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, view)
}

// importProvider validates a picked file, stores it under the providers directory,
// and records a file provider whose payload travels with the sync snapshot.
func (s *Server) importProvider(req ProviderImportRequest) (ProviderView, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		stem := strings.TrimSuffix(filepath.Base(req.FileName), filepath.Ext(req.FileName))
		if stem != "" {
			name = stem
		} else {
			name = "本地导入"
		}
	}

	normalized, count, err := provider.ImportFile(req.FileName, []byte(req.Content))
	if err != nil {
		return ProviderView{}, err
	}
	// The normalised bytes travel inside every sync snapshot, so they must respect
	// the payload cap even if the raw input did (a link list re-encodes larger).
	if len(normalized) > config.MaxLocalPayloadBytes {
		return ProviderView{}, fmt.Errorf("provider: the normalised file is larger than the %d KB sync limit", config.MaxLocalPayloadBytes>>10)
	}

	// The id is derived from the source name and the normalised bytes, so importing
	// the same file twice is an update rather than a duplicate.
	sum := sha256.Sum256([]byte(req.FileName + "\x00" + string(normalized)))
	id := "p-" + hex.EncodeToString(sum[:6])
	fileName := id + ".yaml"

	if err := provider.Save(filepath.Join(s.app.Store().Dir(), "providers"), fileName, normalized); err != nil {
		return ProviderView{}, err
	}

	spec := config.ProviderSpec{
		ID: id, Name: name, Kind: config.ProviderFile,
		FileName: fileName, Enabled: true,
		DialerProxy: strings.TrimSpace(req.DialerProxy),
		// The payload travels inside shared.json so the other device can stage the
		// file without a source to re-fetch it from. Only in the encrypted envelope.
		LocalPayload: string(normalized),
	}
	if err := s.app.Store().UpdateShared(func(c *config.SharedConfig) error {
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

	metas, _ := provider.LoadMeta(s.app.Store().Dir())
	metas[id] = provider.Meta{ID: id, NodeCount: count, Fetched: nowTime()}
	if err := provider.SaveMeta(s.app.Store().Dir(), metas); err != nil {
		return ProviderView{}, err
	}

	// A new provider the engine does not yet know must be reloaded into it and the
	// windows told, or "I imported it and nothing happened".
	s.app.ScheduleAutoSync()
	if err := s.reloadAfterChange(); err != nil {
		s.app.BroadcastSnapshot()
		return ProviderView{}, err
	}
	s.app.BroadcastSnapshot()

	return ProviderView{
		ID: spec.ID, Name: spec.Name, Kind: spec.Kind, Enabled: spec.Enabled,
		NodeCount: count, FetchedAt: nowTime().UnixMilli(),
		DialerProxy: spec.DialerProxy,
	}, nil
}
