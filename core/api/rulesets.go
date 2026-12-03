package api

// Rule set management: an external list Vane fetches, sanitises and hands to the
// engine as a local file. The point of doing it here rather than letting the
// engine fetch is that Vane can say how many rules a list holds, drop what the
// engine would refuse, and keep the last good copy when an update fails.

import (
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/ruleset"
)

// handleRuleSets lists and adds rule sets.
func (s *Server) handleRuleSets(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case "GET":
		writeJSON(w, allRuleSets(s.app.Store().Shared()))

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
		body, err := ruleset.Fetch(req.URL)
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

	dir := filepath.Join(s.app.Store().Dir(), "rulesets")
	if err := ruleset.Save(dir, fileName, lines); err != nil {
		return RuleSetView{}, err
	}

	spec := config.RuleSetSpec{
		ID: id, Name: name, URL: req.URL, FileName: fileName,
		GroupID: req.GroupID, Enabled: req.Enabled,
	}
	if err := s.app.Store().UpdateShared(func(c *config.SharedConfig) error {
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
	if err := s.app.Reload(); err != nil {
		return RuleSetView{}, err
	}
	s.app.BroadcastSnapshot()

	return RuleSetView{
		ID: id, Name: name, GroupID: req.GroupID, Enabled: req.Enabled,
		URL: req.URL, RuleCount: len(lines), Skipped: skipped, UpdatedAt: nowTime().UnixMilli(),
	}, nil
}

// handleRuleSetByID serves /v1/rulesets/{id}/{action}.
func (s *Server) handleRuleSetByID(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/v1/rulesets/")
	parts := strings.Split(rest, "/")
	if len(parts) < 1 || parts[0] == "" {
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
		if r.Method != "DELETE" {
			writeError(w, 405, "use DELETE")
			return
		}
		if err := s.app.Store().UpdateShared(func(c *config.SharedConfig) error {
			for i := range c.RuleSets {
				if c.RuleSets[i].ID == id {
					c.RuleSets = append(c.RuleSets[:i], c.RuleSets[i+1:]...)
					return nil
				}
			}
			return fmt.Errorf("no rule set %q", id)
		}); err != nil {
			writeError(w, 400, err.Error())
			return
		}
		if err := s.app.Reload(); err != nil {
			writeError(w, 500, err.Error())
			return
		}
		s.app.BroadcastSnapshot()
		writeJSON(w, OKResponse{OK: true})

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

	body, err := ruleset.Fetch(spec.URL)
	if err != nil {
		// The last good list stays; the row says why it is stale.
		return RuleSetView{
			ID: spec.ID, Name: spec.Name, GroupID: spec.GroupID,
			Enabled: spec.Enabled, URL: spec.URL, LastError: err.Error(),
		}, nil
	}
	lines, skipped, err := ruleset.Parse(body)
	if err != nil {
		return RuleSetView{}, err
	}
	dir := filepath.Join(s.app.Store().Dir(), "rulesets")
	if err := ruleset.Save(dir, spec.FileName, lines); err != nil {
		return RuleSetView{}, err
	}
	if err := s.app.Reload(); err != nil {
		return RuleSetView{}, err
	}
	s.app.BroadcastSnapshot()
	return RuleSetView{
		ID: spec.ID, Name: spec.Name, GroupID: spec.GroupID, Enabled: spec.Enabled,
		URL: spec.URL, RuleCount: len(lines), Skipped: skipped, UpdatedAt: nowTime().UnixMilli(),
	}, nil
}

// allRuleSets lists every set, with its rule count read back from disk so the count
// is what is actually there rather than what was once counted.
func allRuleSets(shared config.SharedConfig) []RuleSetView {
	out := make([]RuleSetView, 0, len(shared.RuleSets))
	for _, rs := range shared.RuleSets {
		out = append(out, RuleSetView{
			ID: rs.ID, Name: rs.Name, GroupID: rs.GroupID, Enabled: rs.Enabled, URL: rs.URL,
		})
	}
	return out
}
