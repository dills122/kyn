package policy

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"testing"
	"unicode"

	"github.com/dills122/kyn/internal/conformance"
	"gopkg.in/yaml.v3"
)

const testPath = "kyn.config.yaml"

// FuzzParse checks the properties every Parse call has, whatever the input:
// see checkParse. The seeds are every config the repository holds: the
// invalid corpus, the scenario, the headline cases and the 04 examples.
func FuzzParse(f *testing.F) {
	for _, c := range conformance.Invalid() {
		f.Add(c.Config)
	}
	var scenario struct {
		Config string `yaml:"config"`
	}
	if err := yaml.Unmarshal(conformance.Scenario(), &scenario); err != nil {
		f.Fatal(err)
	}
	f.Add([]byte(scenario.Config))
	for _, h := range conformance.Headlines() {
		f.Add(h.Config)
	}
	for _, name := range sortedKeys(grammarExamples) {
		f.Add([]byte("version: 3\nrules:" + grammarExamples[name]))
	}
	// Merge shapes: a diamond whose shared mapping merges again (expanded
	// twice without memoization), a self merge, a cycle through a nested
	// anchor.
	f.Add([]byte("version: 3\nrules:\n  a: &a\n    <<: {why: w}\n    match: x\n    expect: none\n    message: m\n  b: &b {<<: *a}\n  c: &c {<<: *a}\n  d: {<<: [*b, *c]}\n"))
	f.Add([]byte("version: 3\nrules:\n  a: &a\n    <<: *a\n    match: x\n"))
	f.Add([]byte("version: 3\nrules:\n  a: &a {<<: [&b {<<: *a}], match: x, expect: none, flags: f}\n"))
	f.Fuzz(func(t *testing.T, src []byte) {
		_, _ = checkParse(t, src) // checkParse checks the result itself
	})
}

var errorHead = regexp.MustCompile(`^invalid config: ` + regexp.QuoteMeta(testPath) + `:([0-9]+):([0-9]+): `)

// checkParse parses src and checks the properties of the result:
//
//   - Parse does not panic, and returns exactly one of a policy and an error;
//   - a non-nil error is an *Error whose message is one printable line,
//     "invalid config: <path>:<line>:<column>: <detail>" with line and
//     column at least 1, a non-empty detail and no space at its end;
//   - merge expansion is linear: mappingPairs on any mapping of the document
//     makes at most one expandPairs call for itself plus one for each merge
//     source written in the document (mergeSources), and Parse makes at most
//     one mappingPairs call per YAML node plus four, each within that bound;
//   - a second Parse of the same bytes gives the same result;
//   - an accepted policy is normalized (checkPolicy).
//
// It returns the policy or the error.
func checkParse(t testing.TB, src []byte) (*Policy, *Error) {
	t.Helper()
	calls0, steps0 := mergeCalls.Load(), expandCalls.Load()
	p, err := Parse(testPath, src)
	calls, steps := mergeCalls.Load()-calls0, expandCalls.Load()-steps0

	sources, nodes, mappings := mergeSources(src)
	for _, m := range mappings {
		s0 := expandCalls.Load()
		// Only the step count matters here: an error (a cycle, a bad merge)
		// is a valid outcome, and Parse's own error is checked below.
		_, _, _ = mappingPairs(m)
		if steps := expandCalls.Load() - s0; steps > int64(1+sources) {
			t.Fatalf("expanding the mapping at %d:%d took %d steps; %d merge sources allow %d\n%s",
				m.Line, m.Column, steps, sources, 1+sources, src)
		}
	}
	if calls > int64(nodes)+4 {
		t.Fatalf("%d mappingPairs calls for %d YAML nodes\n%s", calls, nodes, src)
	}
	if budget := calls * int64(1+sources); steps > budget {
		t.Fatalf("merge expansion took %d steps; %d mappingPairs calls over %d merge sources allow %d\n%s",
			steps, calls, sources, budget, src)
	}

	var e *Error
	switch {
	case p != nil && err != nil:
		t.Fatalf("both a policy and an error: %v\n%s", err, src)
	case p == nil && err == nil:
		t.Fatalf("neither a policy nor an error\n%s", src)
	case err != nil:
		var ok bool
		if e, ok = err.(*Error); !ok {
			t.Fatalf("error is %T, not *Error: %v\n%s", err, err, src)
		}
		checkMessage(t, e, src)
	default:
		checkPolicy(t, p, src)
	}

	p2, err2 := Parse(testPath, src)
	if a, b := describe(p, err), describe(p2, err2); a != b {
		t.Fatalf("Parse is not deterministic:\nfirst:  %s\nsecond: %s\n%s", a, b, src)
	}
	return p, e
}

func checkMessage(t testing.TB, e *Error, src []byte) {
	t.Helper()
	msg := e.Error()
	m := errorHead.FindStringSubmatch(msg)
	if m == nil {
		t.Fatalf("message does not start %q: %q\n%s", "invalid config: "+testPath+":<line>:<column>: ", msg, src)
	}
	if e.Pos.Line < 1 || e.Pos.Column < 1 || m[1] == "0" || m[2] == "0" {
		t.Fatalf("position %d:%d in %q\n%s", e.Pos.Line, e.Pos.Column, msg, src)
	}
	for _, r := range msg {
		if !unicode.IsPrint(r) {
			t.Fatalf("message has the non-printable rune %U: %q\n%s", r, msg, src)
		}
	}
	if strings.TrimSpace(e.Detail()) == "" || strings.TrimSpace(msg) != msg {
		t.Fatalf("message has no detail, or space at its end: %q\n%s", msg, src)
	}
}

// checkPolicy checks that an accepted policy is normalized: rules sorted by a
// valid, unique ID; set-valued fields sorted and de-duplicated; every field
// holding one of its allowed values, defaults applied; Selector set, and
// Related set exactly when the rule has a related.
func checkPolicy(t testing.TB, p *Policy, src []byte) {
	t.Helper()
	if len(p.Rules) == 0 {
		t.Fatalf("accepted a policy with no rules\n%s", src)
	}
	for i, r := range p.Rules {
		fail := func(format string, args ...any) {
			t.Helper()
			t.Fatalf("rule %q: "+format+"\n%s", append(append([]any{r.ID}, args...), src)...)
		}
		if i > 0 && p.Rules[i-1].ID >= r.ID {
			fail("rules are not sorted by ID: %q before it", p.Rules[i-1].ID)
		}
		if !ruleIDPattern.MatchString(r.ID) {
			fail("bad ID accepted")
		}
		if r.Origin.Line < 1 || r.Origin.Column < 1 || r.MatchPos.Line < 1 || r.MatchPos.Column < 1 {
			fail("positions %v %v", r.Origin, r.MatchPos)
		}
		if len(r.Match) == 0 || r.Selector == nil {
			fail("no match or no selector")
		}
		if (r.Related != nil) != (r.RelatedPos != Position{}) || (r.Related == nil && r.RelatedText != "") {
			fail("related %q, template %v, position %v", r.RelatedText, r.Related != nil, r.RelatedPos)
		}
		for name, set := range map[string][]string{
			"exclude": r.Exclude, "expect": toStrings(r.Expect),
			"changeType": toStrings(r.ChangeType), "flags": r.Flags,
		} {
			if !strictlySorted(set) {
				fail("%s is not sorted and de-duplicated: %q", name, set)
			}
		}
		if len(r.Expect) == 0 {
			fail("no expect")
		}
		for _, a := range r.Expect {
			if !oneOf(string(a), "touched", "untouched", "exists", "absent", "none") {
				fail("expect %q", a)
			}
		}
		if oneOf("none", toStrings(r.Expect)...) && len(r.Expect) != 1 {
			fail("none does not stand alone: %q", r.Expect)
		}
		if !oneOf(string(r.SkipIf), "never", "missing", "exists", "absent") {
			fail("skipIf %q", r.SkipIf)
		}
		for _, c := range r.ChangeType {
			if !oneOf(string(c), "added", "modified", "renamed") {
				fail("changeType %q", c)
			}
		}
		if !oneOf(string(r.Severity), "info", "warn", "error") || (r.isNone() && r.Severity != "info") {
			fail("severity %q with expect %q", r.Severity, r.Expect)
		}
		for _, f := range r.Flags {
			if f == "" {
				fail("empty flag")
			}
		}
	}
}

// describe is a result as text: the error message, or the normalized policy.
func describe(p *Policy, err error) string {
	if err != nil {
		return "error: " + err.Error()
	}
	return normalize(p)
}

// normalize writes every exported field of a policy except the positions.
// The compiled Selector and Template are written as the names they bind and
// use; their sources are Match, Exclude and RelatedText.
func normalize(p *Policy) string {
	var b strings.Builder
	for _, r := range p.Rules {
		fmt.Fprintf(&b, "rule %q\n", r.ID)
		fmt.Fprintf(&b, "  match %q\n  exclude %q\n  excludeRelated %v\n", r.Match, r.Exclude, r.ExcludeRelated)
		fmt.Fprintf(&b, "  related %q template %v\n", r.RelatedText, r.Related != nil)
		fmt.Fprintf(&b, "  expect %q\n  skipIf %q\n  changeType %q\n", r.Expect, r.SkipIf, r.ChangeType)
		fmt.Fprintf(&b, "  severity %q\n  message %q\n  why %q\n  flags %q\n", r.Severity, r.Message, r.Why, r.Flags)
		if r.Selector != nil {
			var caps []string
			for _, c := range r.Selector.Captures() {
				caps = append(caps, fmt.Sprintf("%+v", c))
			}
			fmt.Fprintf(&b, "  captures %q\n", caps)
		}
		if r.Related != nil {
			fmt.Fprintf(&b, "  vars %q\n", r.Related.Vars())
		}
	}
	return b.String()
}

// mergeSources counts, over the first YAML document of src, the merge sources
// written in it (a "<<" whose value is a mapping is one source, a list is one
// per item) and the nodes, and lists its mappings. An alias is one node and is
// not followed. When src does not decode, all are zero.
func mergeSources(src []byte) (sources, nodes int, mappings []*yaml.Node) {
	var doc yaml.Node
	if yaml.Unmarshal(src, &doc) != nil {
		return 0, 0, nil
	}
	var walk func(n *yaml.Node)
	walk = func(n *yaml.Node) {
		nodes++
		if n.Kind == yaml.AliasNode {
			return
		}
		if n.Kind == yaml.MappingNode {
			mappings = append(mappings, n)
			for i := 0; i+1 < len(n.Content); i += 2 {
				if !isMerge(n.Content[i]) {
					continue
				}
				switch v := resolve(n.Content[i+1]); {
				case v == nil:
				case v.Kind == yaml.MappingNode:
					sources++
				case v.Kind == yaml.SequenceNode:
					sources += len(v.Content)
				}
			}
		}
		for _, c := range n.Content {
			walk(c)
		}
	}
	walk(&doc)
	return sources, nodes, mappings
}

func toStrings[T ~string](in []T) []string {
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = string(s)
	}
	return out
}

func strictlySorted(s []string) bool {
	for i := 1; i < len(s); i++ {
		if s[i-1] >= s[i] {
			return false
		}
	}
	return true
}

func oneOf(s string, set ...string) bool {
	for _, x := range set {
		if s == x {
			return true
		}
	}
	return false
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
