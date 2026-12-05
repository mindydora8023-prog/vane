package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// File names inside the data directory.
const (
	SharedFileName = "shared.json"
	LocalFileName  = "local.json"
)

// Store is the two files, loaded once and written atomically. It is safe for
// concurrent use: the API server reads snapshots from many goroutines while a
// mutation writes.
type Store struct {
	dir string

	mu     sync.RWMutex
	shared SharedConfig
	local  LocalConfig
}

// OpenStore loads both files from dir, creating them from their defaults when
// absent. A file that exists but cannot be parsed is an error: silently
// replacing a user's routing with defaults would be worse than failing.
func OpenStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("config: create data dir: %w", err)
	}
	s := &Store{dir: dir, shared: DefaultShared(), local: NewLocal()}

	sharedFound, err := readJSON(filepath.Join(dir, SharedFileName), &s.shared)
	if err != nil {
		return nil, err
	}
	localFound, err := readJSON(filepath.Join(dir, LocalFileName), &s.local)
	if err != nil {
		return nil, err
	}

	// Fill in anything a hand-edited or older file left out, and enforce the
	// invariants the compiler relies on.
	if err := s.shared.Validate(); err != nil {
		return nil, err
	}
	if err := s.local.Validate(); err != nil {
		return nil, err
	}

	s.mu.Lock()
	shared, local := s.shared, s.local
	s.mu.Unlock()

	if !sharedFound {
		if err := writeJSON(filepath.Join(dir, SharedFileName), shared); err != nil {
			return nil, err
		}
	}
	if !localFound {
		if err := writeJSON(filepath.Join(dir, LocalFileName), local); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// Dir is the data directory the store was opened from.
func (s *Store) Dir() string { return s.dir }

// Shared returns a copy of the shared configuration. A copy, not a pointer, so
// a caller cannot mutate the store's state without going through Update.
func (s *Store) Shared() SharedConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.shared.clone()
}

// Local returns a copy of the local configuration.
func (s *Store) Local() LocalConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.local.clone()
}

// UpdateShared applies fn to the shared config and writes it. If fn returns an
// error, or the validation that follows fails, nothing is written and the
// in-memory state is left as it was.
func (s *Store) UpdateShared(fn func(*SharedConfig) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	next := s.shared.clone()
	if err := fn(&next); err != nil {
		return err
	}
	if err := next.Validate(); err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(s.dir, SharedFileName), next); err != nil {
		return err
	}
	s.shared = next
	return nil
}

// ReplaceShared writes a whole shared configuration, as a sync pull does.
//
// It exists next to UpdateShared because the two are different operations: Update
// applies a change to what is here, and a pull replaces it with what another device has.
// Expressing a pull as an update would mean diffing the two configurations, and a diff
// that got a removal wrong would leave the user's own rule behind.
func (s *Store) ReplaceShared(next SharedConfig) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	// A snapshot written by a newer build may use fields this one does not know, and
	// applying it would silently drop them on the next save. Refusing is honest.
	if next.SchemaVersion > SchemaVersion {
		return fmt.Errorf("config: the snapshot is schema version %d, this build writes %d",
			next.SchemaVersion, SchemaVersion)
	}
	if err := next.Validate(); err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(s.dir, SharedFileName), next); err != nil {
		return err
	}
	s.shared = next
	return nil
}

// UpdateLocal applies fn to the local config and writes it.
func (s *Store) UpdateLocal(fn func(*LocalConfig) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	next := s.local.clone()
	if err := fn(&next); err != nil {
		return err
	}
	if err := next.Validate(); err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(s.dir, LocalFileName), next); err != nil {
		return err
	}
	s.local = next
	return nil
}

// SharedHash is the canonical hash of the shared config as it now stands. Phase
// 2's sync compares these.
func (s *Store) SharedHash() (string, error) {
	return s.Shared().CanonicalHash()
}

// readJSON decodes path into v, reporting whether the file was there. A missing
// file is not an error: the defaults are already in v.
func readJSON(path string, v any) (bool, error) {
	body, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("config: read %s: %w", filepath.Base(path), err)
	}
	if err := json.Unmarshal(body, v); err != nil {
		return true, fmt.Errorf("config: %s is not valid JSON: %w", filepath.Base(path), err)
	}
	return true, nil
}

// writeJSON writes v atomically: a temp file in the same directory, then a
// rename, so a crash mid-write cannot leave a truncated config behind.
func writeJSON(path string, v any) error {
	body, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("config: encode %s: %w", filepath.Base(path), err)
	}
	body = append(body, '\n')

	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*")
	if err != nil {
		return fmt.Errorf("config: temp file for %s: %w", filepath.Base(path), err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	if _, err := tmp.Write(body); err != nil {
		tmp.Close()
		return fmt.Errorf("config: write %s: %w", filepath.Base(path), err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("config: sync %s: %w", filepath.Base(path), err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("config: close %s: %w", filepath.Base(path), err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("config: replace %s: %w", filepath.Base(path), err)
	}
	return nil
}

// clone deep-copies the slices and maps, so a caller given a copy cannot reach
// into the store's state through a shared backing array.
func (c SharedConfig) clone() SharedConfig {
	out := c
	out.Providers = append([]ProviderSpec(nil), c.Providers...)
	for i := range out.Providers {
		out.Providers[i].Links = append([]string(nil), c.Providers[i].Links...)
		out.Providers[i].ImportedGroupNames = append([]string(nil), c.Providers[i].ImportedGroupNames...)
	}
	out.RouteGroups = append([]RouteGroupSpec(nil), c.RouteGroups...)
	for i := range out.RouteGroups {
		out.RouteGroups[i].Services = append([]ServiceRef(nil), c.RouteGroups[i].Services...)
		out.RouteGroups[i].Rules = append([]UserRule(nil), c.RouteGroups[i].Rules...)
		out.RouteGroups[i].RegionFilter = append([]string(nil), c.RouteGroups[i].RegionFilter...)
		out.RouteGroups[i].ProviderFilter = append([]string(nil), c.RouteGroups[i].ProviderFilter...)
		out.RouteGroups[i].SelectedNodes = append([]string(nil), c.RouteGroups[i].SelectedNodes...)
	}
	out.RuleSets = append([]RuleSetSpec(nil), c.RuleSets...)
	return out
}

func (c LocalConfig) clone() LocalConfig {
	out := c
	out.AppRules = append([]AppRule(nil), c.AppRules...)
	out.ExcludedApps = append([]string(nil), c.ExcludedApps...)
	out.IncludedApps = append([]string(nil), c.IncludedApps...)
	out.DevNetDisabled = append([]string(nil), c.DevNetDisabled...)
	out.DevNetExtra = append([]string(nil), c.DevNetExtra...)
	if c.FixedNodes != nil {
		out.FixedNodes = make(map[string]string, len(c.FixedNodes))
		for k, v := range c.FixedNodes {
			out.FixedNodes[k] = v
		}
	}
	if c.MCPToolPolicy != nil {
		out.MCPToolPolicy = make(map[string]string, len(c.MCPToolPolicy))
		for k, v := range c.MCPToolPolicy {
			out.MCPToolPolicy[k] = v
		}
	}
	return out
}
