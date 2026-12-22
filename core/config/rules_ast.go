package config

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

func buildRuleYAMLNode(rule IndividualRuleConfig) *yaml.Node {
	n := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	n.Content = append(n.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "value"},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: rule.Value},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "to"},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: rule.To},
	)
	if rule.Disabled {
		n.Content = append(n.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "disabled"},
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "true"},
		)
	}
	return n
}

func normalizeIndividualRule(rule IndividualRuleConfig) (IndividualRuleConfig, error) {
	kind, val, err := ParseMatchToken(rule.Value)
	if err != nil {
		return rule, err
	}
	if kind == MatchRuleset {
		return rule, fmt.Errorf("config: ruleset references are import syntax and cannot be stored as individual rules")
	}
	rule.Value = kind + ":" + val
	rule.To = strings.TrimSpace(rule.To)
	if rule.To == "" {
		return rule, fmt.Errorf("config: rule target cannot be empty")
	}
	return rule, nil
}

func loadRulesNode(raw []byte) (*yaml.Node, *yaml.Node, *yaml.Node, error) {
	doc, root, err := parseYAMLRoot(raw)
	if err != nil {
		return nil, nil, nil, err
	}
	seq := findMappingValue(root, "rules")
	if seq == nil || seq.Kind != yaml.SequenceNode {
		return nil, nil, nil, fmt.Errorf("config: rules table is missing or not a sequence")
	}
	return doc, root, seq, nil
}

// AppendRules appends individual rows to the single ordered rule table with
// one encode and validation pass.
func AppendRules(raw []byte, rows []IndividualRuleConfig) ([]byte, error) {
	if len(rows) == 0 {
		return raw, nil
	}
	doc, _, seq, err := loadRulesNode(raw)
	if err != nil {
		return nil, err
	}
	seq.Style = 0
	for _, r := range rows {
		norm, nerr := normalizeIndividualRule(r)
		if nerr != nil {
			return nil, nerr
		}
		seq.Content = append(seq.Content, buildRuleYAMLNode(norm))
	}
	return encodeAndValidateAST(doc)
}

// RemoveRuleAt deletes the row at a global zero-based position. When
// expectedValue is non-empty it must match the current row, guarding against
// stale UI indexes. Removing the last row is valid: the table becomes empty
// and all unmatched traffic uses the default exit.
func RemoveRuleAt(raw []byte, index int, expectedValue string) ([]byte, error) {
	doc, _, seq, err := loadRulesNode(raw)
	if err != nil {
		return nil, err
	}
	if index < 0 || index >= len(seq.Content) {
		return nil, fmt.Errorf("%w: rule index %d", ErrNotFound, index)
	}
	if expectedValue != "" {
		var current IndividualRuleConfig
		if derr := seq.Content[index].Decode(&current); derr != nil {
			return nil, fmt.Errorf("config: rules[%d]: %w", index, derr)
		}
		curKind, curVal, cerr := ParseMatchToken(current.Value)
		expKind, expVal, eerr := ParseMatchToken(expectedValue)
		if cerr != nil || eerr != nil || curKind != expKind || curVal != expVal {
			return nil, fmt.Errorf("config: rule index %d changed (current %q)", index, current.Value)
		}
	}
	seq.Content = append(seq.Content[:index], seq.Content[index+1:]...)
	return encodeAndValidateAST(doc)
}

// SetRuleTarget changes the target of one row without changing its order.
func SetRuleTarget(raw []byte, index int, to string) ([]byte, error) {
	to = strings.TrimSpace(to)
	if to == "" {
		return nil, fmt.Errorf("config: rule target cannot be empty")
	}
	doc, _, seq, err := loadRulesNode(raw)
	if err != nil {
		return nil, err
	}
	if index < 0 || index >= len(seq.Content) {
		return nil, fmt.Errorf("%w: rule index %d", ErrNotFound, index)
	}
	item := seq.Content[index]
	if item.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("config: rules[%d] is not a mapping", index)
	}
	upsertMappingScalar(item, "to", "!!str", to)
	return encodeAndValidateAST(doc)
}

// MoveRule swaps a row with its immediate neighbor. delta must be -1 (earlier,
// higher priority) or +1 (later, lower priority).
func MoveRule(raw []byte, index, delta int) ([]byte, error) {
	if delta != -1 && delta != 1 {
		return nil, fmt.Errorf("config: rule move delta must be -1 or +1")
	}
	doc, _, seq, err := loadRulesNode(raw)
	if err != nil {
		return nil, err
	}
	target := index + delta
	if index < 0 || index >= len(seq.Content) || target < 0 || target >= len(seq.Content) {
		return nil, fmt.Errorf("%w: cannot move rule %d by %d", ErrNotFound, index, delta)
	}
	seq.Content[index], seq.Content[target] = seq.Content[target], seq.Content[index]
	return encodeAndValidateAST(doc)
}

// ReplaceWithIndividualRules rewrites a legacy or current config into the
// canonical single-table schema. User top-level comments before routes/rules
// are preserved up to the routes: key; the generated rule block is canonical.
func ReplaceWithIndividualRules(raw []byte, rows []IndividualRuleConfig) ([]byte, error) {
	doc, root, err := parseYAMLRoot(raw)
	if err != nil {
		return nil, err
	}
	removeMappingKey(root, "routes")
	removeMappingKey(root, "routing")
	removeMappingKey(root, "rules")
	seq := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	for _, r := range rows {
		norm, nerr := normalizeIndividualRule(r)
		if nerr != nil {
			return nil, nerr
		}
		seq.Content = append(seq.Content, buildRuleYAMLNode(norm))
	}
	root.Content = append(root.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "rules"},
		seq,
	)
	return encodeAndValidateAST(doc)
}
