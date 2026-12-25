// Package policy loads and validates a v3 kyn config.
package policy

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"

	"github.com/dills122/kyn/internal/glob"
	"gopkg.in/yaml.v3"
)

// Policy is the normalized config.
type Policy struct{ Rules []*Rule } // sorted by ID

// Rule is one normalized rule.
type Rule struct {
	ID             string
	Match          []string       // authored order, as written
	Exclude        []string       // sorted, de-duplicated
	Selector       *glob.Selector // set by the rule checks, not by decoding
	Related        *glob.Template // nil when the rule has no related
	RelatedText    string
	ExcludeRelated bool        // default true
	Expect         []Assertion // sorted, de-duplicated; exactly [none] for an informational rule
	SkipIf         Gate        // default "never"
	ChangeType     []ChangeType
	Severity       Severity // default error, or info with expect: none
	Message, Why   string
	Flags          []string // sorted, de-duplicated

	Origin               Position // the rule ID key
	MatchPos, RelatedPos Position // the field keys; zero when absent

	path   string
	fields []fieldPos
}

var ruleIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

var syntaxErrPattern = regexp.MustCompile(`^yaml: (?:unmarshal errors:\n\s*)?line (\d+): (.*)`)

// Parse reads a config file. path is used in error messages only. The error,
// when not nil, is always an *Error.
func Parse(path string, src []byte) (*Policy, error) {
	p, err := parse(path, src)
	if err != nil {
		if err.Path == "" {
			err.Path = path
		}
		return nil, err
	}
	return p, nil
}

func syntaxError(path string, err error) *Error {
	msg := err.Error()
	if m := syntaxErrPattern.FindStringSubmatch(msg); m != nil {
		line, _ := strconv.Atoi(m[1])
		return &Error{Path: path, Pos: Position{line, 1}, Text: m[2]}
	}
	return &Error{Path: path, Pos: Position{1, 1}, Text: trimYAMLPrefix(msg)}
}

func trimYAMLPrefix(s string) string {
	const prefix = "yaml: "
	if len(s) > len(prefix) && s[:len(prefix)] == prefix {
		return s[len(prefix):]
	}
	return s
}

func at(n *yaml.Node) Position { return Position{n.Line, n.Column} }

func parse(path string, src []byte) (*Policy, *Error) {
	dec := yaml.NewDecoder(bytes.NewReader(src))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil && !errors.Is(err, io.EOF) {
		return nil, syntaxError(path, err)
	}
	var second yaml.Node
	if err := dec.Decode(&second); err == nil {
		pos := Position{1, 1}
		if len(second.Content) > 0 {
			pos = at(second.Content[0])
		} else if second.Line > 0 {
			pos = at(&second)
		}
		return nil, &Error{Path: path, Pos: pos,
			Text: `a config file holds one YAML document; remove the "---" separator and what follows`}
	} else if !errors.Is(err, io.EOF) {
		return nil, syntaxError(path, err)
	}

	var root *yaml.Node
	if doc.Kind == yaml.DocumentNode && len(doc.Content) > 0 {
		root = resolve(doc.Content[0])
	}
	// version is read first: from the root's explicit keys, then, if it is
	// not there, from merged keys. A bad merge is reported after the version.
	var versionKey, versionVal *yaml.Node
	if root != nil && root.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(root.Content); i += 2 {
			if k := resolve(root.Content[i]); !isMerge(k) && k.Value == "version" {
				versionKey, versionVal = root.Content[i], root.Content[i+1]
				break
			}
		}
		if versionKey == nil {
			if merged, _, merr := mappingPairs(root); merr == nil {
				for _, p := range merged {
					if resolve(p.key).Value == "version" {
						versionKey, versionVal = p.key, p.value
						break
					}
				}
			}
		}
	}
	if versionKey == nil {
		return nil, &Error{Path: path, Pos: Position{1, 1}, Text: "this kyn reads config version 3; the file has no version"}
	}
	if verr := checkVersion(path, versionKey, versionVal); verr != nil {
		return nil, verr
	}

	pairs, _, perr := mappingPairs(root)
	if perr != nil {
		perr.Path = path
		return nil, perr
	}

	// Top-level keys, in document order.
	var rulesKey, rulesVal *yaml.Node
	seenVersion := false
	for _, p := range pairs {
		name := resolve(p.key).Value
		switch name {
		case "version":
			if seenVersion {
				return nil, &Error{Path: path, Pos: at(p.key), Field: "version", Text: "version: appears twice; keep one"}
			}
			seenVersion = true
		case "rules":
			if rulesKey != nil {
				return nil, &Error{Path: path, Pos: at(p.key), Field: "rules", Text: "rules: appears twice; keep one"}
			}
			rulesKey, rulesVal = p.key, p.value
		default:
			return nil, &Error{Path: path, Pos: at(p.key), Field: quoteName(name),
				Text: "unknown top-level key; a config has only version and rules"}
		}
	}

	if rulesKey == nil {
		return nil, &Error{Path: path, Pos: Position{1, 1}, Field: "rules",
			Text: "rules: is required; write a non-empty mapping of rule IDs to rules"}
	}
	rv := resolve(rulesVal)
	rulePairs, _, perr := mappingPairs(rv)
	if perr != nil {
		perr.Path = path
		return nil, perr
	}
	if rv == nil || rv.Kind != yaml.MappingNode || len(rulePairs) == 0 {
		kind := describeKind(rv)
		if rv != nil && rv.Kind == yaml.MappingNode {
			kind = "an empty mapping"
		}
		return nil, &Error{Path: path, Pos: at(rulesKey), Field: "rules",
			Text: "rules: must be a non-empty mapping of rule IDs to rules, not " + kind}
	}
	// Rule IDs are processed in byte-wise order (04, "Always"), including the
	// ID checks themselves, so the first error does not depend on where a rule
	// sits in the file. The sort is stable, so a repeated ID is reported at its
	// later occurrence.
	sort.SliceStable(rulePairs, func(i, j int) bool {
		return resolve(rulePairs[i].key).Value < resolve(rulePairs[j].key).Value
	})
	seen := map[string]bool{}
	var rules []*Rule
	nodes := map[*Rule]*yaml.Node{}
	for _, p := range rulePairs {
		id := resolve(p.key).Value
		if !ruleIDPattern.MatchString(id) {
			return nil, &Error{Path: path, Pos: at(p.key), Field: "rules",
				Text: fmt.Sprintf(`rules: rule ID %q is not allowed; use ASCII letters, digits, ".", "_" and "-", starting with a letter or digit`, id)}
		}
		if seen[id] {
			return nil, &Error{Path: path, Pos: at(p.key), Field: "rules",
				Text: fmt.Sprintf(`rules: rule ID %q appears twice; give each rule a unique ID`, id)}
		}
		seen[id] = true
		r := &Rule{ID: id, Origin: at(p.key), path: path}
		nodes[r] = p.value
		rules = append(rules, r)
	}
	sort.Slice(rules, func(i, j int) bool { return rules[i].ID < rules[j].ID })
	// Pass 1: decode every rule's fields, in ID order.
	for _, r := range rules {
		if derr := r.decode(nodes[r]); derr != nil {
			return nil, derr
		}
	}
	// Pass 2: rules 2 to 8, in ID order.
	for _, r := range rules {
		if verr := validate(r); verr != nil {
			return nil, verr
		}
	}
	return &Policy{Rules: rules}, nil
}

func checkVersion(path string, key, val *yaml.Node) *Error {
	v := resolve(val)
	if v != nil && v.Kind == yaml.ScalarNode && v.Tag == "!!int" {
		var n int
		if err := v.Decode(&n); err == nil && n == 3 {
			return nil
		}
	}
	text := "this kyn reads config version 3; the file says " + written(v)
	if v != nil && v.Kind == yaml.ScalarNode && v.Tag == "!!int" {
		var n int
		if err := v.Decode(&n); err == nil {
			switch {
			case n == 1 || n == 2:
				text += "; run a kyn release that reads version " + v.Value
			case n > 3:
				text += "; upgrade to a kyn release that reads version " + v.Value
			}
		}
	}
	return &Error{Path: path, Pos: at(key), Text: text}
}
