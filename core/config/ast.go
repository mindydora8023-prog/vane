package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

// ErrNotFound indicates the target provider or route index does not exist in vane.yaml.
var ErrNotFound = errors.New("config: target not found")

// SetProviderEnabled updates providers[id].enabled in-place on the yaml.Node AST
// while preserving 100% of user comments and unrelated YAML sections.
func SetProviderEnabled(raw []byte, id string, enabled bool) ([]byte, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("config: provider id cannot be empty")
	}
	doc, root, err := parseYAMLRoot(raw)
	if err != nil {
		return nil, err
	}
	seq := findMappingValue(root, "providers")
	if seq == nil || seq.Kind != yaml.SequenceNode {
		return nil, fmt.Errorf("%w: provider %q", ErrNotFound, id)
	}
	for _, item := range seq.Content {
		if item.Kind != yaml.MappingNode {
			continue
		}
		if scalarFieldValue(item, "id") == id {
			upsertMappingScalar(item, "enabled", "!!bool", strconv.FormatBool(enabled))
			return encodeAndValidateAST(doc)
		}
	}
	return nil, fmt.Errorf("%w: provider %q", ErrNotFound, id)
}

// UpsertProvider updates an existing provider matching p.ID in-place or appends
// a new provider entry to providers:, preserving all comments and unrelated sections.
func UpsertProvider(raw []byte, p ProviderConfig) ([]byte, error) {
	p.ID = strings.TrimSpace(p.ID)
	p.Name = strings.TrimSpace(p.Name)
	p.Badge = strings.TrimSpace(p.Badge)
	p.URL = strings.TrimSpace(p.URL)
	p.Update = strings.TrimSpace(p.Update)
	if p.ID == "" {
		return nil, fmt.Errorf("config: provider id cannot be empty")
	}
	if p.URL == "" {
		return nil, fmt.Errorf("config: provider %q url cannot be empty", p.ID)
	}

	doc, root, err := parseYAMLRoot(raw)
	if err != nil {
		return nil, err
	}
	seq, err := ensureSequenceField(root, "providers")
	if err != nil {
		return nil, err
	}

	for _, item := range seq.Content {
		if item.Kind == yaml.MappingNode && scalarFieldValue(item, "id") == p.ID {
			if p.Name != "" {
				upsertMappingScalar(item, "name", "!!str", p.Name)
			}
			if p.Badge != "" {
				upsertMappingScalar(item, "badge", "!!str", p.Badge)
			}
			upsertMappingScalar(item, "url", "!!str", p.URL)
			upsertMappingScalar(item, "enabled", "!!bool", strconv.FormatBool(p.IsEnabled()))
			if p.Update != "" {
				upsertMappingScalar(item, "update", "!!str", p.Update)
			} else {
				removeMappingKey(item, "update")
			}
			return encodeAndValidateAST(doc)
		}
	}

	newItem := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	appendMappingScalar(newItem, "id", "!!str", p.ID)
	if p.Name != "" {
		appendMappingScalar(newItem, "name", "!!str", p.Name)
	}
	if p.Badge != "" {
		appendMappingScalar(newItem, "badge", "!!str", p.Badge)
	}
	appendMappingScalar(newItem, "url", "!!str", p.URL)
	appendMappingScalar(newItem, "enabled", "!!bool", strconv.FormatBool(p.IsEnabled()))
	if p.Update != "" {
		appendMappingScalar(newItem, "update", "!!str", p.Update)
	}

	appendSequenceItemPreservingFootComment(seq, newItem)
	return encodeAndValidateAST(doc)
}

// RemoveProvider deletes the provider with matching id from providers:,
// preserving surrounding comments and unrelated sections.
func RemoveProvider(raw []byte, id string) ([]byte, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("config: provider id cannot be empty")
	}
	doc, root, err := parseYAMLRoot(raw)
	if err != nil {
		return nil, err
	}
	seq := findMappingValue(root, "providers")
	if seq == nil || seq.Kind != yaml.SequenceNode {
		return nil, fmt.Errorf("%w: provider %q", ErrNotFound, id)
	}
	for i, item := range seq.Content {
		if item.Kind == yaml.MappingNode && scalarFieldValue(item, "id") == id {
			removeSequenceIndexPreservingFootComment(seq, i)
			return encodeAndValidateAST(doc)
		}
	}
	return nil, fmt.Errorf("%w: provider %q", ErrNotFound, id)
}

// UpsertOutboundGroup updates an existing outbound group matching g.ID in-place
// or appends a new group entry to outbounds: (inserting outbounds: before routes:
// when top-level outbounds: does not exist yet), preserving 100% of user comments.
// If g.ID is empty, a non-conflicting short ID (safe ASCII slug or g-<hash6>) is
// derived automatically from g.Name.
func UpsertOutboundGroup(raw []byte, g OutboundGroupConfig) ([]byte, error) {
	g.ID = strings.TrimSpace(g.ID)
	g.Name = strings.TrimSpace(g.Name)
	g.Type = strings.ToLower(strings.TrimSpace(g.Type))
	if g.Type == "" {
		g.Type = OutboundTypeAuto
	}
	g.Mode = strings.ToLower(strings.TrimSpace(g.Mode))
	g.Filter = strings.TrimSpace(g.Filter)
	g.Exclude = strings.TrimSpace(g.Exclude)
	g.Node = strings.TrimSpace(g.Node)
	g.Via = strings.TrimSpace(g.Via)
	g.Nodes = trimNonEmptyStrings(g.Nodes)
	g.Providers = trimNonEmptyStrings(g.Providers)
	g.Regions = trimNonEmptyStrings(g.Regions)
	for i := range g.Regions {
		g.Regions[i] = strings.ToUpper(g.Regions[i])
	}

	doc, root, err := parseYAMLRoot(raw)
	if err != nil {
		return nil, err
	}

	if g.ID == "" {
		if g.Name == "" {
			return nil, fmt.Errorf("config: outbound group id or name cannot be empty")
		}
		g.ID = deriveUniqueOutboundGroupID(root, g.Name)
	}

	seq, err := ensureSequenceFieldBefore(root, "outbounds", "routes")
	if err != nil {
		return nil, err
	}

	for _, item := range seq.Content {
		if item.Kind == yaml.MappingNode && strings.EqualFold(scalarFieldValue(item, "id"), g.ID) {
			applyOutboundGroupFields(item, g, true)
			return encodeAndValidateAST(doc)
		}
	}

	newItem := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	applyOutboundGroupFields(newItem, g, false)
	appendSequenceItemPreservingFootComment(seq, newItem)
	return encodeAndValidateAST(doc)
}

// RemoveOutboundGroup deletes the outbound group with matching id from outbounds:,
// preserving surrounding comments and unrelated YAML sections.
func RemoveOutboundGroup(raw []byte, id string) ([]byte, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("config: outbound group id cannot be empty")
	}
	doc, root, err := parseYAMLRoot(raw)
	if err != nil {
		return nil, err
	}
	seq := findMappingValue(root, "outbounds")
	if seq == nil || seq.Kind != yaml.SequenceNode {
		return nil, fmt.Errorf("%w: outbound group %q", ErrNotFound, id)
	}
	for i, item := range seq.Content {
		if item.Kind == yaml.MappingNode && strings.EqualFold(scalarFieldValue(item, "id"), id) {
			removeSequenceIndexPreservingFootComment(seq, i)
			return encodeAndValidateAST(doc)
		}
	}
	return nil, fmt.Errorf("%w: outbound group %q", ErrNotFound, id)
}

// SetRouteTarget updates routes[index].to in-place while preserving all comments.
func SetRouteTarget(raw []byte, index int, to string) ([]byte, error) {
	to = strings.TrimSpace(to)
	if to == "" {
		return nil, fmt.Errorf("config: route target 'to' cannot be empty")
	}
	doc, root, err := parseYAMLRoot(raw)
	if err != nil {
		return nil, err
	}
	seq := findMappingValue(root, "routes")
	if seq == nil || seq.Kind != yaml.SequenceNode || index < 0 || index >= len(seq.Content) {
		return nil, fmt.Errorf("%w: route index %d", ErrNotFound, index)
	}
	item := seq.Content[index]
	if item.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("config: routes[%d] is not a YAML mapping", index)
	}
	upsertMappingScalar(item, "to", "!!str", to)
	return encodeAndValidateAST(doc)
}

// SetMainOutbound updates the synced top-level main_outbound preference while
// preserving all existing comments and unrelated YAML sections.
func SetMainOutbound(raw []byte, target string) ([]byte, error) {
	target = strings.TrimSpace(target)
	if target == "" {
		return nil, fmt.Errorf("config: main_outbound cannot be empty")
	}
	doc, root, err := parseYAMLRoot(raw)
	if err != nil {
		return nil, err
	}
	upsertMappingScalar(root, "main_outbound", "!!str", target)
	return encodeAndValidateAST(doc)
}

// UpsertRoute updates an existing route's target if an identical normalized
// MatchList already exists, or appends a new route rule to the end of routes:.
func UpsertRoute(raw []byte, match MatchList, to string) ([]byte, error) {
	normMatch, err := NormalizeMatchList(match)
	if err != nil {
		return nil, err
	}
	to = strings.TrimSpace(to)
	if to == "" {
		return nil, fmt.Errorf("config: route target 'to' cannot be empty")
	}

	doc, root, err := parseYAMLRoot(raw)
	if err != nil {
		return nil, err
	}
	seq, err := ensureSequenceField(root, "routes")
	if err != nil {
		return nil, err
	}

	for _, item := range seq.Content {
		if item.Kind != yaml.MappingNode {
			continue
		}
		matchNode := findMappingValue(item, "match")
		if matchNode == nil {
			continue
		}
		var existing MatchList
		if err := existing.UnmarshalYAML(matchNode); err == nil && slices.Equal(existing, normMatch) {
			upsertMappingScalar(item, "to", "!!str", to)
			return encodeAndValidateAST(doc)
		}
	}

	newItem := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	newItem.Content = append(newItem.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "match"},
		buildMatchYAMLNode(normMatch),
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "to"},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: to},
	)
	appendSequenceItemPreservingFootComment(seq, newItem)
	return encodeAndValidateAST(doc)
}

// UpdateRouteRules updates routes[index].match and routes[index].exclude in-place
// (omitting exclude: from YAML when empty) while preserving 100% of user comments.
func UpdateRouteRules(raw []byte, index int, match MatchList, exclude MatchList) ([]byte, error) {
	normMatch, err := dedupeNormalizedMatchList(match, false)
	if err != nil {
		return nil, err
	}
	normExclude, err := dedupeNormalizedMatchList(exclude, true)
	if err != nil {
		return nil, fmt.Errorf("config: route exclude: %w", err)
	}

	doc, root, err := parseYAMLRoot(raw)
	if err != nil {
		return nil, err
	}
	seq := findMappingValue(root, "routes")
	if seq == nil || seq.Kind != yaml.SequenceNode || index < 0 || index >= len(seq.Content) {
		return nil, fmt.Errorf("%w: route index %d", ErrNotFound, index)
	}
	item := seq.Content[index]
	if item.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("config: routes[%d] is not a YAML mapping", index)
	}

	upsertRouteMatchYAMLNode(item, "match", normMatch, "")
	if len(normExclude) > 0 {
		upsertRouteMatchYAMLNode(item, "exclude", normExclude, "to")
	} else {
		removeMappingKey(item, "exclude")
	}
	return encodeAndValidateAST(doc)
}

// AppendRouteRule adds one individual rule token to routes[index].match. It is
// the same persisted field for imported snapshots and manually entered rules;
// adding an existing token is a no-op. Ruleset references must be materialized
// by the caller before they reach this storage-layer function.
func AppendRouteRule(raw []byte, index int, token string) ([]byte, error) {
	return AppendRouteRules(raw, index, []string{token})
}

// AppendRouteRules appends a batch of individual rules with one YAML encode
// and validation pass. It is used when an explicit import materializes a large
// rule-set snapshot and by the single-rule add path.
func AppendRouteRules(raw []byte, index int, tokens []string) ([]byte, error) {
	doc, root, current, err := loadRouteMatchForEdit(raw, index)
	if err != nil {
		return nil, err
	}
	next := append(MatchList(nil), current...)
	seen := make(map[string]struct{}, len(current)+len(tokens))
	for _, existing := range current {
		key := strings.ToLower(existing)
		if strings.HasPrefix(strings.ToLower(existing), MatchRegex+":") {
			key = existing
		}
		seen[key] = struct{}{}
	}
	changed := false
	for _, token := range tokens {
		kind, val, perr := ParseMatchToken(token)
		if perr != nil {
			return nil, perr
		}
		if kind == MatchRuleset {
			return nil, fmt.Errorf("config: ruleset references must be imported as individual rules")
		}
		canon := kind + ":" + val
		key := strings.ToLower(canon)
		if kind == MatchRegex {
			key = canon
		}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		next = append(next, canon)
		changed = true
	}
	if !changed {
		return raw, nil
	}
	item := findMappingValue(root, "routes").Content[index]
	upsertRouteMatchYAMLNode(item, "match", next, "")
	return encodeAndValidateAST(doc)
}

// RemoveRouteRule deletes one individual rule token from routes[index].match.
// It applies identically to previously imported rules and later-added rules.
// Removing the final remaining matcher is refused so a route never becomes an
// implicit match-all; remove the route itself to drop the whole policy.
func RemoveRouteRule(raw []byte, index int, token string) ([]byte, error) {
	kind, val, err := ParseMatchToken(token)
	if err != nil {
		return nil, err
	}
	doc, root, current, err := loadRouteMatchForEdit(raw, index)
	if err != nil {
		return nil, err
	}
	canon := kind + ":" + val
	next := make(MatchList, 0, len(current))
	removed := false
	for _, existing := range current {
		if !removed && strings.EqualFold(existing, canon) {
			removed = true
			continue
		}
		next = append(next, existing)
	}
	if !removed {
		return nil, fmt.Errorf("%w: rule %q not found in route %d", ErrNotFound, canon, index)
	}
	if len(next) == 0 {
		return nil, fmt.Errorf("config: route %d cannot become empty; remove the route instead", index)
	}
	item := findMappingValue(root, "routes").Content[index]
	upsertRouteMatchYAMLNode(item, "match", next, "")
	return encodeAndValidateAST(doc)
}

func loadRouteMatchForEdit(raw []byte, index int) (*yaml.Node, *yaml.Node, MatchList, error) {
	doc, root, err := parseYAMLRoot(raw)
	if err != nil {
		return nil, nil, nil, err
	}
	seq := findMappingValue(root, "routes")
	if seq == nil || seq.Kind != yaml.SequenceNode || index < 0 || index >= len(seq.Content) {
		return nil, nil, nil, fmt.Errorf("%w: route index %d", ErrNotFound, index)
	}
	item := seq.Content[index]
	matchNode := findMappingValue(item, "match")
	if matchNode == nil {
		return nil, nil, nil, fmt.Errorf("config: routes[%d] has no match field", index)
	}
	var current MatchList
	if err := current.UnmarshalYAML(matchNode); err != nil {
		return nil, nil, nil, err
	}
	return doc, root, current, nil
}

func dedupeNormalizedMatchList(list MatchList, allowEmpty bool) (MatchList, error) {
	if len(list) == 0 {
		if allowEmpty {
			return nil, nil
		}
		return nil, fmt.Errorf("config: route match list cannot be empty")
	}
	norm, err := NormalizeMatchList(list)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]struct{}, len(norm))
	out := make(MatchList, 0, len(norm))
	for _, tok := range norm {
		lower := strings.ToLower(tok)
		if _, dup := seen[lower]; !dup {
			seen[lower] = struct{}{}
			out = append(out, tok)
		}
	}
	return out, nil
}

func upsertRouteMatchYAMLNode(m *yaml.Node, key string, list MatchList, insertBeforeKey string) {
	nextVal := buildMatchYAMLNode(list)
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			old := m.Content[i+1]
			nextVal.HeadComment = old.HeadComment
			nextVal.LineComment = old.LineComment
			nextVal.FootComment = old.FootComment
			m.Content[i+1] = nextVal
			return
		}
	}
	kNode := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}
	if insertBeforeKey != "" {
		for i := 0; i+1 < len(m.Content); i += 2 {
			if m.Content[i].Value == insertBeforeKey {
				inserted := make([]*yaml.Node, 0, len(m.Content)+2)
				inserted = append(inserted, m.Content[:i]...)
				inserted = append(inserted, kNode, nextVal)
				inserted = append(inserted, m.Content[i:]...)
				m.Content = inserted
				return
			}
		}
	}
	var trailingFoot string
	if n := len(m.Content); n >= 2 {
		trailingFoot = m.Content[n-1].FootComment
		m.Content[n-1].FootComment = ""
	}
	nextVal.FootComment = trailingFoot
	m.Content = append(m.Content, kNode, nextVal)
}

// RemoveRoute deletes routes[index] while preserving comments on remaining items.
func RemoveRoute(raw []byte, index int) ([]byte, error) {
	doc, root, err := parseYAMLRoot(raw)
	if err != nil {
		return nil, err
	}
	seq := findMappingValue(root, "routes")
	if seq == nil || seq.Kind != yaml.SequenceNode || index < 0 || index >= len(seq.Content) {
		return nil, fmt.Errorf("%w: route index %d", ErrNotFound, index)
	}
	removeSequenceIndexPreservingFootComment(seq, index)
	return encodeAndValidateAST(doc)
}

// YAMLFile provides mutex-serialized, atomic read/validate/write operations for vane.yaml.
type YAMLFile struct {
	path string
	mu   sync.RWMutex
}

// NewYAMLFile constructs a thread-safe handle to path (typically <dataDir>/vane.yaml).
func NewYAMLFile(path string) *YAMLFile {
	return &YAMLFile{path: path}
}

// OpenYAMLFile opens path, atomically writing DefaultYAML() if the file does
// not yet exist, and validates the file before returning.
func OpenYAMLFile(path string) (*YAMLFile, error) {
	f := NewYAMLFile(path)
	if err := f.EnsureDefault(); err != nil {
		return nil, err
	}
	if _, err := f.Load(); err != nil {
		return nil, err
	}
	return f, nil
}

// Path returns the underlying file path.
func (f *YAMLFile) Path() string { return f.path }

// EnsureDefault writes DefaultYAML() atomically if path does not exist yet.
func (f *YAMLFile) EnsureDefault() error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if _, err := os.Stat(f.path); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("config: stat %s: %w", f.path, err)
	}
	return writeBytesAtomic(f.path, DefaultYAML())
}

// LoadRaw reads the raw bytes of vane.yaml under a read lock.
func (f *YAMLFile) LoadRaw() ([]byte, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()

	raw, err := os.ReadFile(f.path)
	if err != nil {
		return nil, err
	}
	return raw, nil
}

// Load reads and validates vane.yaml into a structured Config.
func (f *YAMLFile) Load() (*Config, error) {
	raw, err := f.LoadRaw()
	if err != nil {
		return nil, err
	}
	return ParseAndValidate(raw)
}

// SaveRaw validates raw via ParseAndValidate and atomically writes it via .tmp + os.Rename.
func (f *YAMLFile) SaveRaw(raw []byte) error {
	if _, err := ParseAndValidate(raw); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return writeBytesAtomic(f.path, raw)
}

// Mutate applies an AST transformation function atomically to the on-disk YAML file
// (initializing from DefaultYAML() if the file does not exist yet).
func (f *YAMLFile) Mutate(fn func(raw []byte) ([]byte, error)) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	raw, err := os.ReadFile(f.path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		raw = DefaultYAML()
	}
	next, err := fn(raw)
	if err != nil {
		return err
	}
	if _, err := ParseAndValidate(next); err != nil {
		return err
	}
	return writeBytesAtomic(f.path, next)
}

// --- yaml.Node AST helpers ---

func parseYAMLRoot(raw []byte) (doc *yaml.Node, root *yaml.Node, err error) {
	var parsed yaml.Node
	if err := yaml.Unmarshal(raw, &parsed); err != nil {
		return nil, nil, fmt.Errorf("config: parse yaml AST: %w", err)
	}
	if parsed.Kind == 0 {
		rootMap := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		docNode := &yaml.Node{
			Kind:    yaml.DocumentNode,
			Content: []*yaml.Node{rootMap},
		}
		return docNode, rootMap, nil
	}
	if parsed.Kind != yaml.DocumentNode {
		return nil, nil, fmt.Errorf("config: unexpected root YAML node kind %d", parsed.Kind)
	}
	if len(parsed.Content) == 0 {
		rootMap := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		parsed.Content = []*yaml.Node{rootMap}
		return &parsed, rootMap, nil
	}
	first := parsed.Content[0]
	if first.Kind == yaml.ScalarNode && (first.Tag == "!!null" || first.Value == "") {
		first.Kind = yaml.MappingNode
		first.Tag = "!!map"
		first.Value = ""
		return &parsed, first, nil
	}
	if first.Kind != yaml.MappingNode {
		return nil, nil, fmt.Errorf("config: top-level YAML document must be a mapping")
	}
	return &parsed, first, nil
}

func encodeAndValidateAST(doc *yaml.Node) ([]byte, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		_ = enc.Close()
		return nil, fmt.Errorf("config: encode yaml AST: %w", err)
	}
	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("config: close yaml encoder: %w", err)
	}
	out := buf.Bytes()
	if _, err := ParseAndValidate(out); err != nil {
		return nil, err
	}
	return out, nil
}

func findMappingValue(m *yaml.Node, key string) *yaml.Node {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

func scalarFieldValue(m *yaml.Node, key string) string {
	v := findMappingValue(m, key)
	if v == nil || v.Kind != yaml.ScalarNode {
		return ""
	}
	return strings.TrimSpace(v.Value)
}

func ensureSequenceField(root *yaml.Node, key string) (*yaml.Node, error) {
	return ensureSequenceFieldBefore(root, key, "")
}

func ensureSequenceFieldBefore(root *yaml.Node, key string, beforeKey string) (*yaml.Node, error) {
	val := findMappingValue(root, key)
	if val != nil {
		if val.Kind == yaml.SequenceNode {
			// Switch empty flow sequence `providers: []` to block sequence when adding items.
			if len(val.Content) == 0 {
				val.Style = 0
			}
			return val, nil
		}
		if val.Kind == yaml.ScalarNode && (val.Tag == "!!null" || val.Value == "") {
			val.Kind = yaml.SequenceNode
			val.Tag = "!!seq"
			val.Value = ""
			val.Style = 0
			return val, nil
		}
		return nil, fmt.Errorf("config: top-level %q must be a sequence", key)
	}
	keyNode := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}
	seq := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	if beforeKey != "" {
		for i := 0; i+1 < len(root.Content); i += 2 {
			if root.Content[i].Value == beforeKey {
				inserted := make([]*yaml.Node, 0, len(root.Content)+2)
				inserted = append(inserted, root.Content[:i]...)
				inserted = append(inserted, keyNode, seq)
				inserted = append(inserted, root.Content[i:]...)
				root.Content = inserted
				return seq, nil
			}
		}
	}
	root.Content = append(root.Content, keyNode, seq)
	return seq, nil
}

func trimNonEmptyStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if t := strings.TrimSpace(s); t != "" {
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func deriveUniqueOutboundGroupID(root *yaml.Node, name string) string {
	taken := make(map[string]struct{})
	for _, section := range []string{"nodes", "outbounds"} {
		seq := findMappingValue(root, section)
		if seq == nil || seq.Kind != yaml.SequenceNode {
			continue
		}
		for _, item := range seq.Content {
			if item.Kind == yaml.MappingNode {
				if id := strings.ToLower(scalarFieldValue(item, "id")); id != "" {
					taken[id] = struct{}{}
				}
			}
		}
	}

	isFree := func(cand string) bool {
		if cand == "" || isReservedID(cand) || validateSafeID(cand, "outbound") != nil {
			return false
		}
		_, dup := taken[strings.ToLower(cand)]
		return !dup
	}

	var slugBuf strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			slugBuf.WriteRune(r)
			lastDash = false
		case (r == '-' || r == '_' || r == ' ') && slugBuf.Len() > 0 && !lastDash:
			slugBuf.WriteByte('-')
			lastDash = true
		}
	}
	slug := strings.Trim(slugBuf.String(), "-")
	if len(slug) > 24 {
		slug = strings.Trim(slug[:24], "-")
	}
	if len(slug) >= 2 && isFree(slug) {
		return slug
	}

	sum := sha256.Sum256([]byte(strings.TrimSpace(name)))
	base := "g-" + hex.EncodeToString(sum[:])[:6]
	if isFree(base) {
		return base
	}
	for n := 2; ; n++ {
		cand := fmt.Sprintf("%s-%d", base, n)
		if isFree(cand) {
			return cand
		}
	}
}

func upsertMappingStringSeq(m *yaml.Node, key string, values []string, defaultFlow bool) {
	style := yaml.Style(0)
	if defaultFlow {
		style = yaml.FlowStyle
	}
	buildContent := func() []*yaml.Node {
		nodes := make([]*yaml.Node, 0, len(values))
		for _, v := range values {
			nodes = append(nodes, &yaml.Node{
				Kind:  yaml.ScalarNode,
				Tag:   "!!str",
				Value: v,
			})
		}
		return nodes
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			vNode := m.Content[i+1]
			keepStyle := style
			if vNode.Kind == yaml.SequenceNode && len(vNode.Content) > 0 {
				keepStyle = vNode.Style
			}
			vNode.Kind = yaml.SequenceNode
			vNode.Tag = "!!seq"
			vNode.Value = ""
			vNode.Style = keepStyle
			vNode.Content = buildContent()
			return
		}
	}
	var trailingFoot string
	if n := len(m.Content); n >= 2 {
		trailingFoot = m.Content[n-1].FootComment
		m.Content[n-1].FootComment = ""
	}
	seqNode := &yaml.Node{
		Kind:        yaml.SequenceNode,
		Tag:         "!!seq",
		Style:       style,
		Content:     buildContent(),
		FootComment: trailingFoot,
	}
	m.Content = append(m.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		seqNode,
	)
}

func applyOutboundGroupFields(m *yaml.Node, g OutboundGroupConfig, isUpdate bool) {
	if isUpdate {
		if existingID := scalarFieldValue(m, "id"); existingID != "" {
			upsertMappingScalar(m, "id", "!!str", existingID)
		} else {
			upsertMappingScalar(m, "id", "!!str", g.ID)
		}
	} else {
		appendMappingScalar(m, "id", "!!str", g.ID)
	}

	if g.Name != "" && g.Name != g.ID {
		upsertMappingScalar(m, "name", "!!str", g.Name)
	} else if g.Name != "" && findMappingValue(m, "name") != nil {
		upsertMappingScalar(m, "name", "!!str", g.Name)
	} else if isUpdate && g.Name == "" {
		removeMappingKey(m, "name")
	}

	upsertMappingScalar(m, "type", "!!str", g.Type)

	if g.Type == OutboundTypeDetour {
		removeMappingKey(m, "mode")
		removeMappingKey(m, "nodes")
		removeMappingKey(m, "providers")
		removeMappingKey(m, "regions")
		removeMappingKey(m, "filter")
		removeMappingKey(m, "exclude")
		upsertMappingScalar(m, "node", "!!str", g.Node)
		upsertMappingScalar(m, "via", "!!str", g.Via)
		return
	}

	removeMappingKey(m, "node")
	removeMappingKey(m, "via")

	if g.Mode != "" {
		upsertMappingScalar(m, "mode", "!!str", g.Mode)
	} else {
		removeMappingKey(m, "mode")
	}
	if len(g.Nodes) > 0 {
		upsertMappingStringSeq(m, "nodes", g.Nodes, false)
	} else {
		removeMappingKey(m, "nodes")
	}
	if len(g.Providers) > 0 {
		upsertMappingStringSeq(m, "providers", g.Providers, true)
	} else {
		removeMappingKey(m, "providers")
	}
	if len(g.Regions) > 0 {
		upsertMappingStringSeq(m, "regions", g.Regions, true)
	} else {
		removeMappingKey(m, "regions")
	}
	if g.Filter != "" {
		upsertMappingScalar(m, "filter", "!!str", g.Filter)
	} else {
		removeMappingKey(m, "filter")
	}
	if g.Exclude != "" {
		upsertMappingScalar(m, "exclude", "!!str", g.Exclude)
	} else {
		removeMappingKey(m, "exclude")
	}
}

func upsertMappingScalar(m *yaml.Node, key, tag, val string) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			vNode := m.Content[i+1]
			vNode.Kind = yaml.ScalarNode
			vNode.Tag = tag
			vNode.Value = val
			vNode.Style = 0
			vNode.Content = nil
			return
		}
	}
	// Preserve any trailing FootComment on the mapping's previous last value node.
	var trailingFoot string
	if n := len(m.Content); n >= 2 {
		trailingFoot = m.Content[n-1].FootComment
		m.Content[n-1].FootComment = ""
	}
	m.Content = append(m.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: val, FootComment: trailingFoot},
	)
}

func appendMappingScalar(m *yaml.Node, key, tag, val string) {
	m.Content = append(m.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: val},
	)
}

func removeMappingKey(m *yaml.Node, key string) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			foot := m.Content[i+1].FootComment
			m.Content = append(m.Content[:i], m.Content[i+2:]...)
			if foot != "" && len(m.Content) >= 2 {
				prev := m.Content[len(m.Content)-1]
				if prev.FootComment == "" {
					prev.FootComment = foot
				}
			}
			return
		}
	}
}

func buildMatchYAMLNode(match MatchList) *yaml.Node {
	if len(match) == 1 {
		return &yaml.Node{
			Kind:  yaml.ScalarNode,
			Tag:   "!!str",
			Value: match[0],
		}
	}
	seq := &yaml.Node{
		Kind:  yaml.SequenceNode,
		Tag:   "!!seq",
		Style: yaml.FlowStyle,
	}
	if len(match) > 8 {
		seq.Style = 0
	}
	for _, tok := range match {
		seq.Content = append(seq.Content, &yaml.Node{
			Kind:  yaml.ScalarNode,
			Tag:   "!!str",
			Value: tok,
		})
	}
	return seq
}

func tailNode(n *yaml.Node) *yaml.Node {
	cur := n
	for cur != nil && len(cur.Content) > 0 && cur.Style != yaml.FlowStyle {
		cur = cur.Content[len(cur.Content)-1]
	}
	return cur
}

// appendSequenceItemPreservingFootComment ensures a trailing section/EOF FootComment
// attached to the previous last sequence item stays at the bottom of the sequence.
func appendSequenceItemPreservingFootComment(seq *yaml.Node, newItem *yaml.Node) {
	if len(seq.Content) == 0 {
		seq.Style = 0
		if seq.FootComment != "" {
			if t := tailNode(newItem); t != nil && t.FootComment == "" {
				t.FootComment = seq.FootComment
				seq.FootComment = ""
			}
		}
		seq.Content = append(seq.Content, newItem)
		return
	}
	prevLast := seq.Content[len(seq.Content)-1]
	prevTail := tailNode(prevLast)
	newTail := tailNode(newItem)
	if prevTail != nil && newTail != nil && prevTail.FootComment != "" {
		newTail.FootComment = prevTail.FootComment
		prevTail.FootComment = ""
	}
	seq.Content = append(seq.Content, newItem)
}

func removeSequenceIndexPreservingFootComment(seq *yaml.Node, idx int) {
	removed := seq.Content[idx]
	var rescuedFoot string
	if idx == len(seq.Content)-1 {
		if t := tailNode(removed); t != nil && t.FootComment != "" {
			rescuedFoot = t.FootComment
		} else if removed.FootComment != "" {
			rescuedFoot = removed.FootComment
		}
	}
	seq.Content = append(seq.Content[:idx], seq.Content[idx+1:]...)
	if rescuedFoot != "" {
		if len(seq.Content) > 0 {
			if t := tailNode(seq.Content[len(seq.Content)-1]); t != nil && t.FootComment == "" {
				t.FootComment = rescuedFoot
			}
		} else if seq.FootComment == "" {
			seq.FootComment = rescuedFoot
		}
	}
}

func writeBytesAtomic(path string, body []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("config: create dir %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return fmt.Errorf("config: create temp file for %s: %w", filepath.Base(path), err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	if _, err := tmp.Write(body); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("config: write temp %s: %w", filepath.Base(path), err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("config: sync temp %s: %w", filepath.Base(path), err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("config: close temp %s: %w", filepath.Base(path), err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("config: atomic replace %s: %w", filepath.Base(path), err)
	}
	return nil
}

// groupedRuleLocation resolves a flattened compiler route index back to the
// editable exit list and its position in YAML. Order: block, then direct.
func groupedRuleLocation(raw []byte, index int) (*yaml.Node, int, *yaml.Node, *yaml.Node, error) {
	cfg, err := ParseAndValidate(raw)
	if err != nil {
		return nil, 0, nil, nil, err
	}
	if cfg.Routing == nil {
		return nil, 0, nil, nil, fmt.Errorf("config: routing groups are not enabled")
	}
	group := "block"
	local := index
	if local >= len(cfg.Routing.Block) {
		group = "direct"
		local -= len(cfg.Routing.Block)
	}
	if local < 0 || (group == "direct" && local >= len(cfg.Routing.Direct)) {
		return nil, 0, nil, nil, fmt.Errorf("config: route index %d out of range", index)
	}
	doc, root, err := parseYAMLRoot(raw)
	if err != nil {
		return nil, 0, nil, nil, err
	}
	routing := findMappingValue(root, "routing")
	if routing == nil {
		return nil, 0, nil, nil, fmt.Errorf("config: routing mapping missing")
	}
	seq := findMappingValue(routing, group)
	if seq == nil || seq.Kind != yaml.SequenceNode {
		return nil, 0, nil, nil, fmt.Errorf("config: routing.%s list missing", group)
	}
	return seq, local, doc, root, nil
}

// AddGroupRule appends one atomic matcher to routing.block or routing.direct.
// Proxy is intentionally absent: it is the default exit and has no rule list.
func AddGroupRule(raw []byte, group string, rule GroupRuleConfig) ([]byte, error) {
	if group != "block" && group != "direct" {
		return nil, fmt.Errorf("config: only block and direct accept rules; proxy is the default exit")
	}
	if _, err := ParseAndValidate(raw); err != nil {
		return nil, err
	}
	doc, root, err := parseYAMLRoot(raw)
	if err != nil {
		return nil, err
	}
	routing := findMappingValue(root, "routing")
	if routing == nil {
		return nil, fmt.Errorf("config: routing groups are not enabled")
	}
	seq := findMappingValue(routing, group)
	if seq == nil || seq.Kind != yaml.SequenceNode {
		return nil, fmt.Errorf("config: routing.%s list missing", group)
	}
	node := &yaml.Node{}
	if err := node.Encode(rule); err != nil {
		return nil, err
	}
	appendSequenceItemPreservingFootComment(seq, node)
	return encodeAndValidateAST(doc)
}

func ReplaceGroupRule(raw []byte, index int, rule GroupRuleConfig) ([]byte, error) {
	seq, local, doc, _, err := groupedRuleLocation(raw, index)
	if err != nil {
		return nil, err
	}
	node := &yaml.Node{}
	if err := node.Encode(rule); err != nil {
		return nil, err
	}
	seq.Content[local] = node
	return encodeAndValidateAST(doc)
}

func RemoveGroupRule(raw []byte, index int) ([]byte, error) {
	seq, local, doc, _, err := groupedRuleLocation(raw, index)
	if err != nil {
		return nil, err
	}
	removeSequenceIndexPreservingFootComment(seq, local)
	return encodeAndValidateAST(doc)
}
