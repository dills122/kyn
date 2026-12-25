package policy

import (
	"strconv"
	"sync/atomic"
	"unicode"

	"gopkg.in/yaml.v3"
)

type pair struct{ key, value *yaml.Node }

// resolve follows aliases to the node they point at.
func resolve(n *yaml.Node) *yaml.Node {
	for n != nil && n.Kind == yaml.AliasNode {
		n = n.Alias
	}
	return n
}

// describeKind names a node's kind for error texts.
func describeKind(n *yaml.Node) string {
	n = resolve(n)
	switch {
	case n == nil:
		return "null"
	case n.Kind == yaml.MappingNode:
		return "a mapping"
	case n.Kind == yaml.SequenceNode:
		return "a list"
	case n.Kind == yaml.ScalarNode && n.Tag == "!!null":
		return "null"
	default:
		return "a scalar"
	}
}

func isMerge(k *yaml.Node) bool {
	return k.Kind == yaml.ScalarNode && k.Tag == "!!merge"
}

// mappingPairs returns the key/value pairs of a mapping node in document
// order. Aliases are followed. Explicit keys come first, every one of them
// even when repeated; then the keys of `<<` merges, skipping any key that is
// already present (an explicit key overrides a merged one, an earlier merge
// overrides a later one). dup is the second occurrence of the first explicit
// key written twice, or nil. A merge value that is not a mapping or a list of
// mappings gives an *Error with field `<<` and the merge key's position; the
// caller fills in Path and Rule.
func mappingPairs(n *yaml.Node) (pairs []pair, dup *yaml.Node, err *Error) {
	mergeCalls.Add(1)
	return expandPairs(n, map[*yaml.Node]bool{}, map[*yaml.Node]*expanded{})
}

// mergeCalls and expandCalls count calls of mappingPairs and expandPairs.
// They are a test hook and nothing else reads them: the fuzz and merge-graph
// tests use them as a step counter, to check that one mappingPairs call makes
// at most one expandPairs call per merge source in the document (merges are
// expanded once each, never exponentially).
var mergeCalls, expandCalls atomic.Int64

// expanded is a mapping's finished expansion, kept so a mapping reached by
// several merges is expanded once. Only successes are kept: an error ends the
// whole expansion, so it is never met a second time.
type expanded struct {
	pairs []pair
	dup   *yaml.Node
}

// expandPairs is mappingPairs with the set of mappings being expanded, so a
// merge that leads back to one of them is reported instead of recursing.
func expandPairs(n *yaml.Node, active map[*yaml.Node]bool, cache map[*yaml.Node]*expanded) (pairs []pair, dup *yaml.Node, err *Error) {
	expandCalls.Add(1)
	n = resolve(n)
	if n == nil || n.Kind != yaml.MappingNode {
		return nil, nil, nil
	}
	if c, ok := cache[n]; ok {
		return c.pairs, c.dup, nil
	}
	active[n] = true
	defer delete(active, n)
	seen := map[string]bool{}
	var merges []*yaml.Node
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		if isMerge(k) {
			merges = append(merges, k, v)
			continue
		}
		name := resolve(k).Value
		if seen[name] && dup == nil {
			dup = k
		}
		seen[name] = true
		pairs = append(pairs, pair{k, v})
	}
	for i := 0; i < len(merges); i += 2 {
		k, v := merges[i], resolve(merges[i+1])
		var sources []*yaml.Node
		switch {
		case v != nil && v.Kind == yaml.MappingNode:
			sources = []*yaml.Node{v}
		case v != nil && v.Kind == yaml.SequenceNode:
			for _, e := range v.Content {
				e = resolve(e)
				if e == nil || e.Kind != yaml.MappingNode {
					return nil, nil, mergeError(k, e)
				}
				sources = append(sources, e)
			}
		default:
			return nil, nil, mergeError(k, v)
		}
		for _, src := range sources {
			if active[src] {
				return nil, nil, &Error{
					Pos:   Position{k.Line, k.Column},
					Field: "<<",
					Text:  `a merge key refers to the mapping that contains it; remove the "<<" key`,
				}
			}
			sub, _, serr := expandPairs(src, active, cache)
			if serr != nil {
				return nil, nil, serr
			}
			for _, p := range sub {
				name := resolve(p.key).Value
				if seen[name] {
					continue
				}
				seen[name] = true
				pairs = append(pairs, p)
			}
		}
	}
	cache[n] = &expanded{pairs, dup}
	return pairs, dup, nil
}

func mergeError(k, v *yaml.Node) *Error {
	return &Error{
		Pos:   Position{k.Line, k.Column},
		Field: "<<",
		Text:  "a merge key takes a mapping or a list of mappings, not " + describeKind(v),
	}
}

// printable reports whether every rune of s can be shown on one line.
func printable(s string) bool {
	for _, r := range s {
		if !unicode.IsPrint(r) {
			return false
		}
	}
	return true
}

// quoteName shows a key name; a name with a non-printable rune is quoted.
func quoteName(s string) string {
	if printable(s) {
		return s
	}
	return strconv.Quote(s)
}

// written shows a node as it was written, on one line: quotes included, an
// explicit tag first, a value with a non-printable rune or an empty block
// scalar quoted with escapes, and a list or mapping by name.
func written(n *yaml.Node) string {
	n = resolve(n)
	if n == nil {
		return "null"
	}
	if n.Kind != yaml.ScalarNode {
		return describeKind(n)
	}
	var out string
	switch {
	case !printable(n.Value):
		out = strconv.Quote(n.Value)
	case n.Value == "" && n.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0:
		out = `""` // an empty block scalar, which would otherwise show as nothing
	case n.Tag == "!!null" && n.Value == "" && n.Style&yaml.TaggedStyle == 0:
		out = "null"
	case n.Style&yaml.DoubleQuotedStyle != 0:
		out = `"` + n.Value + `"`
	case n.Style&yaml.SingleQuotedStyle != 0:
		out = "'" + n.Value + "'"
	default:
		out = n.Value
	}
	if n.Style&yaml.TaggedStyle != 0 {
		if out == "" { // a tag with no value, written as just the tag
			return n.Tag
		}
		out = n.Tag + " " + out
	}
	return out
}
