package api

// Rule set management: an external list Vane fetches, sanitises and hands to the
// engine as a local file. The point of doing it here rather than letting the
// engine fetch is that Vane can say how many rules a list holds, drop what the
// engine would refuse, and keep the last good copy when an update fails.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/ruleset"
)

func (s *Server) fetchRuleSet(ctx context.Context, rawURL string) ([]byte, error) {
	snap := s.app.Snapshot()
	if snap != nil && snap.Takeover.EngineRunning && snap.Takeover.MixedPort > 0 && hasEnabledProvider(snap.Providers) {
		proxy := fmt.Sprintf("127.0.0.1:%d", snap.Takeover.MixedPort)
		return ruleset.FetchWithFallback(ctx, rawURL, proxy)
	}
	return ruleset.FetchContext(ctx, rawURL)
}

// handleRuleSets lists and adds rule sets.
func (s *Server) handleRuleSets(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case "GET":
		writeJSON(w, allRuleSets(s.app.Store().Dir(), s.app.Store().Shared()))

	case "POST":
		var req RuleSetRequest
		if !decode(w, r, &req) {
			return
		}
		view, err := s.addRuleSet(req)
		if err != nil {
			writeError(w, 400, err.Error())
			return
		}
		writeJSON(w, view)

	default:
		writeError(w, 405, "use GET or POST")
	}
}

// addRuleSet fetches or ingests one list and stores it.
func (s *Server) addRuleSet(req RuleSetRequest) (RuleSetView, error) {
	groupID := strings.TrimSpace(req.GroupID)
	if groupID == "" {
		return RuleSetView{}, errors.New("a rule set needs a groupId")
	}
	if _, ok := s.app.Store().Shared().GroupByID(groupID); !ok {
		return RuleSetView{}, fmt.Errorf("unknown route group %q", groupID)
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = "规则集"
	}
	id := "rs-" + shortToken(name+req.URL+req.Content)
	fileName := id + ".yaml"

	var lines []string
	skipped := 0
	switch {
	case strings.TrimSpace(req.URL) != "":
		body, err := s.fetchRuleSet(context.Background(), req.URL)
		if err != nil {
			return RuleSetView{}, err
		}
		parsed, dropped, err := ruleset.Parse(body)
		if err != nil {
			return RuleSetView{}, err
		}
		lines, skipped = parsed, dropped
	case strings.TrimSpace(req.Content) != "":
		parsed, dropped, err := ruleset.Parse([]byte(req.Content))
		if err != nil {
			return RuleSetView{}, err
		}
		lines, skipped = parsed, dropped
	default:
		return RuleSetView{}, errors.New("a rule set needs a URL or a list")
	}

	storeDir := s.app.Store().Dir()
	dir := filepath.Join(storeDir, "rulesets")
	if err := ruleset.Save(dir, fileName, lines); err != nil {
		return RuleSetView{}, err
	}

	spec := config.RuleSetSpec{
		ID: id, Name: name, URL: req.URL, FileName: fileName,
		GroupID: groupID, Enabled: req.Enabled,
	}
	if err := s.app.Store().UpdateShared(func(c *config.SharedConfig) error {
		if _, ok := c.GroupByID(groupID); !ok {
			return fmt.Errorf("unknown route group %q", groupID)
		}
		for i := range c.RuleSets {
			if c.RuleSets[i].ID == id {
				c.RuleSets[i] = spec
				return nil
			}
		}
		c.RuleSets = append(c.RuleSets, spec)
		return nil
	}); err != nil {
		return RuleSetView{}, err
	}

	now := nowTime()
	metas, _ := ruleset.LoadMeta(storeDir)
	metas[id] = ruleset.Meta{ID: id, RuleCount: len(lines), Skipped: skipped, UpdatedAt: now}
	if err := ruleset.SaveMeta(storeDir, metas); err != nil {
		return RuleSetView{}, err
	}

	s.app.ScheduleAutoSync()
	if err := s.app.Reload(); err != nil {
		s.app.BroadcastSnapshot()
		return RuleSetView{}, err
	}
	s.app.BroadcastSnapshot()

	return RuleSetView{
		ID: id, Name: name, GroupID: groupID, Enabled: req.Enabled,
		URL: req.URL, RuleCount: len(lines), Skipped: skipped, UpdatedAt: now.UnixMilli(),
	}, nil
}

// handleRuleSetByID serves /v1/rulesets/{id}/{action}.
func (s *Server) handleRuleSetByID(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/v1/rulesets/")
	parts := strings.Split(rest, "/")
	if len(parts) > 2 || parts[0] == "" || (len(parts) == 2 && parts[1] == "") {
		writeError(w, 404, "no rule set named")
		return
	}
	id := parts[0]
	action := ""
	if len(parts) > 1 {
		action = parts[1]
	}

	switch action {
	case "":
		switch r.Method {
		case http.MethodPatch:
			var patch RuleSetPatch
			if !decode(w, r, &patch) {
				return
			}
			if err := s.app.Store().UpdateShared(func(c *config.SharedConfig) error {
				for i := range c.RuleSets {
					if c.RuleSets[i].ID == id {
						if patch.Name != nil {
							if name := strings.TrimSpace(*patch.Name); name != "" {
								c.RuleSets[i].Name = name
							}
						}
						if patch.Enabled != nil {
							c.RuleSets[i].Enabled = *patch.Enabled
						}
						return nil
					}
				}
				return fmt.Errorf("no rule set %q", id)
			}); err != nil {
				writeError(w, 400, err.Error())
				return
			}
			s.app.ScheduleAutoSync()
			if err := s.app.Reload(); err != nil {
				s.app.BroadcastSnapshot()
				writeError(w, 500, err.Error())
				return
			}
			s.app.BroadcastSnapshot()
			writeJSON(w, OKResponse{OK: true})

		case http.MethodDelete:
			var removedFile string
			if err := s.app.Store().UpdateShared(func(c *config.SharedConfig) error {
				for i := range c.RuleSets {
					if c.RuleSets[i].ID == id {
						removedFile = c.RuleSets[i].FileName
						c.RuleSets = append(c.RuleSets[:i], c.RuleSets[i+1:]...)
						return nil
					}
				}
				return fmt.Errorf("no rule set %q", id)
			}); err != nil {
				writeError(w, 400, err.Error())
				return
			}
			storeDir := s.app.Store().Dir()
			if removedFile != "" {
				_ = os.Remove(filepath.Join(storeDir, "rulesets", removedFile))
			}
			if metas, err := ruleset.LoadMeta(storeDir); err == nil {
				delete(metas, id)
				_ = ruleset.SaveMeta(storeDir, metas)
			}
			s.app.ScheduleAutoSync()
			if err := s.app.Reload(); err != nil {
				s.app.BroadcastSnapshot()
				writeError(w, 500, err.Error())
				return
			}
			s.app.BroadcastSnapshot()
			writeJSON(w, OKResponse{OK: true})

		default:
			writeError(w, 405, "use PATCH or DELETE")
		}

	case "refresh":
		if r.Method != "POST" {
			writeError(w, 405, "use POST")
			return
		}
		view, err := s.refreshRuleSet(id)
		if err != nil {
			writeError(w, 502, err.Error())
			return
		}
		writeJSON(w, view)

	default:
		writeError(w, 404, "unknown action "+action)
	}
}

// refreshRuleSet re-fetches one list, keeping the old copy if the fetch fails.
func (s *Server) refreshRuleSet(id string) (RuleSetView, error) {
	var spec config.RuleSetSpec
	found := false
	for _, rs := range s.app.Store().Shared().RuleSets {
		if rs.ID == id {
			spec, found = rs, true
			break
		}
	}
	if !found {
		return RuleSetView{}, fmt.Errorf("no rule set %q", id)
	}
	if strings.TrimSpace(spec.URL) == "" {
		return RuleSetView{}, errors.New("this rule set has no URL to refresh from")
	}

	storeDir := s.app.Store().Dir()
	metas, _ := ruleset.LoadMeta(storeDir)
	meta := metas[id]
	meta.ID = id

	body, err := s.fetchRuleSet(context.Background(), spec.URL)
	if err != nil {
		// The last good list stays; persist and broadcast why it is stale.
		meta.LastError = err.Error()
		metas[id] = meta
		_ = ruleset.SaveMeta(storeDir, metas)
		s.app.BroadcastSnapshot()
		return ruleSetViewFrom(spec, meta), nil
	}
	lines, skipped, err := ruleset.Parse(body)
	if err != nil {
		meta.LastError = err.Error()
		metas[id] = meta
		_ = ruleset.SaveMeta(storeDir, metas)
		s.app.BroadcastSnapshot()
		return RuleSetView{}, err
	}
	dir := filepath.Join(storeDir, "rulesets")
	if err := ruleset.Save(dir, spec.FileName, lines); err != nil {
		return RuleSetView{}, err
	}
	now := nowTime()
	meta = ruleset.Meta{ID: id, RuleCount: len(lines), Skipped: skipped, UpdatedAt: now}
	metas[id] = meta
	if err := ruleset.SaveMeta(storeDir, metas); err != nil {
		return RuleSetView{}, err
	}
	if err := s.app.Reload(); err != nil {
		s.app.BroadcastSnapshot()
		return RuleSetView{}, err
	}
	s.app.BroadcastSnapshot()
	return ruleSetViewFrom(spec, meta), nil
}

func ruleSetViewFrom(rs config.RuleSetSpec, meta ruleset.Meta) RuleSetView {
	var updatedAt int64
	if !meta.UpdatedAt.IsZero() {
		updatedAt = meta.UpdatedAt.UnixMilli()
	}
	return RuleSetView{
		ID: rs.ID, Name: rs.Name, GroupID: rs.GroupID, Enabled: rs.Enabled, URL: rs.URL,
		RuleCount: meta.RuleCount, Skipped: meta.Skipped, UpdatedAt: updatedAt, LastError: meta.LastError,
	}
}

// allRuleSets lists every set with its persisted count, timestamp, and last error.
func allRuleSets(storeDir string, shared config.SharedConfig) []RuleSetView {
	metas, _ := ruleset.LoadMeta(storeDir)
	out := make([]RuleSetView, 0, len(shared.RuleSets))
	for _, rs := range shared.RuleSets {
		out = append(out, ruleSetViewFrom(rs, metas[rs.ID]))
	}
	return out
}
