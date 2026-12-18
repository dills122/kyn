package policy

import (
	"sort"

	"gopkg.in/yaml.v3"
)

// Assertion is a value of expect.
type Assertion string

// Gate is a value of skipIf.
type Gate string

// ChangeType is a value of changeType. It uses the same strings as the
// changeset statuses: added, modified, renamed.
type ChangeType string

// Severity is a value of severity: info, warn or error.
type Severity string

// fieldPos records where a rule field's key is written.
type fieldPos struct {
	name string
	pos  Position
}

const ruleFieldsText = "unknown field; the rule fields are match, exclude, excludeRelated, related, expect, skipIf, changeType, severity, message, why, flags"

// Errorf builds a validation error for one of the rule's fields, positioned
// at that field's key, or at the rule ID when the field is absent.
func (r *Rule) Errorf(field, text string) *Error {
	pos := r.Origin
	switch {
	case field == "match" && r.MatchPos != (Position{}):
		pos = r.MatchPos
	case field == "related" && r.RelatedPos != (Position{}):
		pos = r.RelatedPos
	default:
		for _, f := range r.fields {
			if f.name == field {
				pos = f.pos
				break
			}
		}
	}
	return &Error{Path: r.path, Pos: pos, Rule: r.ID, Field: field, Text: text}
}

// decode reads the rule's fields from its YAML value: rule 1 and the field
// types. Defaults are applied; enum values are not checked here.
func (r *Rule) decode(n *yaml.Node) *Error {
	r.ExcludeRelated = true
	r.SkipIf = "never"
	v := resolve(n)
	if v == nil || v.Kind != yaml.MappingNode {
		return r.Errorf("", "must be a mapping of rule fields, not "+describeKind(v))
	}
	pairs, _, merr := mappingPairs(v)
	if merr != nil {
		merr.Path, merr.Rule = r.path, r.ID
		return merr
	}
	seen := map[string]bool{}
	hasSeverity := false
	for _, p := range pairs {
		k := resolve(p.key)
		if k.Kind != yaml.ScalarNode {
			return &Error{Path: r.path, Pos: at(p.key), Rule: r.ID, Field: "", Text: "a rule field name must be a string, not " + describeKind(k)}
		}
		name := k.Value
		pos := at(p.key)
		fail := func(text string) *Error {
			return &Error{Path: r.path, Pos: pos, Rule: r.ID, Field: name, Text: text}
		}
		switch name {
		case "match", "exclude", "excludeRelated", "related", "expect", "skipIf",
			"changeType", "severity", "message", "why", "flags":
		default:
			return fail(name + ": " + ruleFieldsText)
		}
		if seen[name] {
			return fail(name + ": appears twice in the rule; keep one")
		}
		seen[name] = true
		r.fields = append(r.fields, fieldPos{name, pos})
		val := resolve(p.value)
		if val == nil || (val.Kind == yaml.ScalarNode && val.Tag == "!!null") {
			return fail(name + ": has no value; remove the key or give it one")
		}
		switch name {
		case "match", "exclude", "expect", "changeType", "flags":
			items, text := stringList(val)
			if text != "" {
				return fail(name + ": " + text)
			}
			switch name {
			case "match":
				r.Match = items
				r.MatchPos = pos
			case "exclude":
				r.Exclude = sortedSet(items)
			case "expect":
				for _, s := range sortedSet(items) {
					r.Expect = append(r.Expect, Assertion(s))
				}
			case "changeType":
				for _, s := range sortedSet(items) {
					r.ChangeType = append(r.ChangeType, ChangeType(s))
				}
			case "flags":
				for _, s := range items {
					if s == "" {
						return fail("flags: a flag name cannot be empty")
					}
				}
				r.Flags = sortedSet(items)
			}
		case "excludeRelated":
			var b bool
			if val.Kind != yaml.ScalarNode || val.Tag != "!!bool" || val.Decode(&b) != nil {
				return fail("excludeRelated: must be true or false, not " + written(val))
			}
			r.ExcludeRelated = b
		default: // related, skipIf, severity, message, why
			if val.Kind != yaml.ScalarNode {
				if name == "related" && val.Kind == yaml.SequenceNode {
					return fail("related names exactly one path; either-or rules are a stated limit of v3.0; to require every path, write one rule for each")
				}
				return fail(name + ": must be a string, not " + describeKind(val))
			}
			switch name {
			case "related":
				r.RelatedText = val.Value
				r.RelatedPos = pos
			case "skipIf":
				r.SkipIf = Gate(val.Value)
			case "severity":
				r.Severity = Severity(val.Value)
				hasSeverity = true
			case "message":
				r.Message = val.Value
			case "why":
				r.Why = val.Value
			}
		}
	}
	if !hasSeverity {
		r.Severity = "error"
		if len(r.Expect) == 1 && r.Expect[0] == "none" {
			r.Severity = "info"
		}
	}
	return nil
}

// stringList reads a string or a list of strings. A non-empty text is the
// error text, without the field name.
func stringList(v *yaml.Node) ([]string, string) {
	switch v.Kind {
	case yaml.ScalarNode:
		return []string{v.Value}, ""
	case yaml.SequenceNode:
		out := make([]string, 0, len(v.Content))
		for _, e := range v.Content {
			e = resolve(e)
			if e == nil || e.Kind != yaml.ScalarNode || e.Tag == "!!null" {
				return nil, "every item must be a string, not " + describeKind(e)
			}
			out = append(out, e.Value)
		}
		return out, ""
	}
	return nil, "must be a string or a list of strings, not " + describeKind(v)
}

func sortedSet(in []string) []string {
	set := map[string]bool{}
	var out []string
	for _, s := range in {
		if !set[s] {
			set[s] = true
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

// written shows a value as it was written: quotes included.
func written(v *yaml.Node) string {
	if v.Kind != yaml.ScalarNode {
		return describeKind(v)
	}
	switch v.Style & (yaml.DoubleQuotedStyle | yaml.SingleQuotedStyle) {
	case yaml.DoubleQuotedStyle:
		return `"` + v.Value + `"`
	case yaml.SingleQuotedStyle:
		return "'" + v.Value + "'"
	}
	return v.Value
}
