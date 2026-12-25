package policy

import (
	"fmt"
	"math/rand"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/dills122/kyn/internal/conformance"
)

// The metamorphic test generates valid policies, writes each one several
// equivalent ways, and checks that every rendering gives the same normalized
// policy, the one the generator predicts. It then injects one error into the
// policy and checks that every rendering gives the same error detail.

// vrule is a generated valid rule, before it is written as YAML.
type vrule struct {
	id             string
	match          []string
	exclude        []string
	related        string
	excludeRelated *bool
	expect         []string
	skipIf         string
	changeType     []string
	severity       string
	message, why   string
	flags          []string
}

// mval is a field value as the writer sees it.
type mval struct {
	kind  byte // 's' string, 'r' raw token (integer, boolean, null), 'l' list of strings
	s     string
	items []string
	set   bool // a set-valued list: order and duplicates do not matter
	one   bool // a one-item list may be written as a single string
}

type field struct {
	name string
	val  mval
}

type mrule struct {
	id     string
	fields []field
}

type mpolicy struct {
	version string  // raw token
	extra   []field // top-level keys other than version and rules
	rules   []mrule
}

// relatedShapes are match globs with a related template they compile with.
var relatedShapes = []struct {
	match   []string
	related string
}{
	{[]string{"internal/**/{name}.go"}, "{dir}/{name}_test.go"},
	{[]string{"src/**/{name}.component.ts", "lib/**/{name}.component.ts"}, "{dir}/{name}.stories.ts"},
	{[]string{"packages/{pkg}/**"}, "packages/{pkg}/CHANGELOG.md"},
	{[]string{"src/{**pkg}/{name}.py"}, "tests/{pkg}/test_{name}.py"},
	{[]string{"**"}, "CHANGELOG.md"},
	{[]string{"src/**/{name}.component.{ts,html}"}, "{dir}/figma.{name}.json"},
	{[]string{"cmd/*.go", "pkg/**/*.go"}, "docs/api.md"},
}

var (
	plainMatches = [][]string{{"internal/payments/**"}, {"docs/**/*.md", "README.md"}, {"**/*.sql"}, {"migrations/**"}}
	excludePool  = []string{"**/vendor/**", "**/testdata/**", "**/*_gen.go", "legacy/**"}
	messagePool  = []string{"Go file changed but its test did not.", "Payments code changed", "keep docs in sync", "it's fine", `say "hi"`, "a: b # c", "3"}
	whyPool      = []string{"Tests document behavior.", "review it", "why: because", "null"}
	flagPool     = []string{"needsStory", "paymentsReviewRequired", "a.b", "x-y", "z_1", "true"}
	idChars      = "abcXYZ019._-"
)

func pick[T any](rng *rand.Rand, s []T) T { return s[rng.Intn(len(s))] }

func subset(rng *rand.Rand, pool []string, min int) []string {
	var out []string
	for len(out) < min {
		out = out[:0]
		for _, s := range pool {
			if rng.Intn(2) == 0 {
				out = append(out, s)
			}
		}
	}
	return out
}

func genID(rng *rand.Rand, used map[string]bool) string {
	for {
		b := []byte{idChars[rng.Intn(9)]} // a letter or digit first
		for i := rng.Intn(5); i > 0; i-- {
			b = append(b, idChars[rng.Intn(len(idChars))])
		}
		if id := string(b); !used[id] {
			used[id] = true
			return id
		}
	}
}

// genPolicy generates 1 to 4 valid rules, each with one of the accepted
// skipIf/expect combinations and fields consistent with rules 2 to 8. A rule
// may copy the combination, severity and changeType of an earlier one, so
// that rules share values the writer can share with anchors.
func genPolicy(rng *rand.Rand, accepted []conformance.Combo) []vrule {
	used := map[string]bool{}
	var rules []vrule
	for n := 1 + rng.Intn(4); n > 0; n-- {
		r := vrule{id: genID(rng, used)}
		if len(rules) > 0 && rng.Intn(3) == 0 {
			prev := rules[rng.Intn(len(rules))]
			r.expect, r.skipIf, r.severity, r.changeType = prev.expect, prev.skipIf, prev.severity, prev.changeType
		} else {
			c := pick(rng, accepted)
			r.expect, r.skipIf = c.Expect, c.SkipIf
			if rng.Intn(3) == 0 {
				r.changeType = subset(rng, []string{"added", "modified", "renamed"}, 1)
			}
		}
		none := len(r.expect) == 1 && r.expect[0] == "none"
		if !none || r.skipIf != "" || rng.Intn(2) == 0 {
			s := pick(rng, relatedShapes)
			r.match, r.related = s.match, s.related
			if rng.Intn(4) == 0 {
				b := rng.Intn(2) == 0
				r.excludeRelated = &b
			}
		} else {
			r.match = pick(rng, plainMatches)
		}
		if rng.Intn(3) == 0 {
			r.exclude = subset(rng, excludePool, 1)
		}
		if r.severity == "" && rng.Intn(3) == 0 {
			r.severity = pick(rng, []string{"info", "warn", "error"})
		}
		if none && r.severity != "" {
			r.severity = "info"
		}
		if rng.Intn(2) == 0 {
			r.message = pick(rng, messagePool)
		}
		if rng.Intn(3) == 0 {
			r.why = pick(rng, whyPool)
		}
		if rng.Intn(2) == 0 {
			r.flags = subset(rng, flagPool, 1)
		}
		if none && r.message == "" && len(r.flags) == 0 {
			r.message = pick(rng, messagePool)
		}
		rules = append(rules, r)
	}
	return rules
}

// expectedNorm is normalize's output for the rules, without the captures and
// vars lines, which come from the compiled globs.
func expectedNorm(rules []vrule) string {
	rules = append([]vrule(nil), rules...)
	sort.Slice(rules, func(i, j int) bool { return rules[i].id < rules[j].id })
	var b strings.Builder
	for _, r := range rules {
		er := true
		if r.excludeRelated != nil {
			er = *r.excludeRelated
		}
		skip := r.skipIf
		if skip == "" {
			skip = "never"
		}
		sev := r.severity
		if sev == "" {
			sev = "error"
			if len(r.expect) == 1 && r.expect[0] == "none" {
				sev = "info"
			}
		}
		fmt.Fprintf(&b, "rule %q\n", r.id)
		fmt.Fprintf(&b, "  match %q\n  exclude %q\n  excludeRelated %v\n", r.match, sortedSet(r.exclude), er)
		fmt.Fprintf(&b, "  related %q template %v\n", r.related, r.related != "")
		fmt.Fprintf(&b, "  expect %q\n  skipIf %q\n  changeType %q\n", sortedSet(r.expect), skip, sortedSet(r.changeType))
		fmt.Fprintf(&b, "  severity %q\n  message %q\n  why %q\n  flags %q\n", sev, r.message, r.why, sortedSet(r.flags))
	}
	return b.String()
}

func withoutCompiled(norm string) string {
	var out []string
	for _, l := range strings.SplitAfter(norm, "\n") {
		if !strings.HasPrefix(l, "  captures ") && !strings.HasPrefix(l, "  vars ") {
			out = append(out, l)
		}
	}
	return strings.Join(out, "")
}

func (r vrule) model() mrule {
	m := mrule{id: r.id}
	add := func(name string, v mval) { m.fields = append(m.fields, field{name, v}) }
	add("match", mval{kind: 'l', items: r.match, one: true})
	if len(r.exclude) > 0 {
		add("exclude", mval{kind: 'l', items: r.exclude, set: true, one: true})
	}
	if r.related != "" {
		add("related", mval{kind: 's', s: r.related})
	}
	if r.excludeRelated != nil {
		add("excludeRelated", mval{kind: 'r', s: strconv.FormatBool(*r.excludeRelated)})
	}
	add("expect", mval{kind: 'l', items: r.expect, set: true, one: true})
	for _, f := range []struct{ name, val string }{
		{"skipIf", r.skipIf}, {"severity", r.severity}, {"message", r.message}, {"why", r.why},
	} {
		if f.val != "" {
			add(f.name, mval{kind: 's', s: f.val})
		}
	}
	if len(r.changeType) > 0 {
		add("changeType", mval{kind: 'l', items: r.changeType, set: true, one: true})
	}
	if len(r.flags) > 0 {
		add("flags", mval{kind: 'l', items: r.flags, set: true, one: true})
	}
	return m
}

func (m *mrule) get(name string) (mval, bool) {
	for _, f := range m.fields {
		if f.name == name {
			return f.val, true
		}
	}
	return mval{}, false
}

func (m *mrule) put(name string, v mval) {
	for i, f := range m.fields {
		if f.name == name {
			m.fields[i].val = v
			return
		}
	}
	m.fields = append(m.fields, field{name, v})
}

func (m *mrule) del(name string) {
	for i, f := range m.fields {
		if f.name == name {
			m.fields = append(m.fields[:i:i], m.fields[i+1:]...)
			return
		}
	}
}

func clonePolicy(p mpolicy) mpolicy {
	out := mpolicy{version: p.version, extra: append([]field(nil), p.extra...)}
	for _, r := range p.rules {
		out.rules = append(out.rules, mrule{id: r.id, fields: append([]field(nil), r.fields...)})
	}
	return out
}

// injectKinds is the number of kinds of error inject knows.
const injectKinds = 17

// docLevel reports whether an error kind is a document-level one: a bad
// version or top-level key.
func docLevel(kind int) bool { return kind == 11 || kind == 12 }

// inject puts an error of the given kind into a copy of p, in rule ri, and
// returns it with a name for the kind and, when the generator can predict it,
// the exact detail.
func inject(rng *rand.Rand, p mpolicy, ri, kind int, rejected []conformance.Combo) (mpolicy, string, string) {
	p = clonePolicy(p)
	r := &p.rules[ri]
	_, hasRelated := r.get("related")
	q := strconv.Quote(r.id)
	switch kind {
	case 0:
		name := pick(rng, []string{"relatd", "Match", "skip_if", "expects"})
		i := rng.Intn(len(r.fields) + 1)
		r.fields = append(r.fields[:i:i], append([]field{{name, mval{kind: 's', s: "x"}}}, r.fields[i:]...)...)
		return p, "unknown field", fmt.Sprintf("rule %s: %s: %s", q, name, ruleFieldsText)
	case 1:
		f := &r.fields[rng.Intn(len(r.fields))]
		f.val = mval{kind: 'r', s: pick(rng, []string{"null", "~"})}
		return p, "null field", fmt.Sprintf("rule %s: %s: has no value; remove the key or give it one", q, f.name)
	case 2:
		r.put("severity", mval{kind: 's', s: "fatal"})
		return p, "bad severity", fmt.Sprintf(`rule %s: severity: "fatal" is not a severity; use info, warn or error`, q)
	case 3:
		r.put("skipIf", mval{kind: 's', s: "removed"})
		if !hasRelated {
			return p, "skipIf without related", fmt.Sprintf("rule %s: skipIf: requires related, because it looks at the related file; add related or remove skipIf", q)
		}
		return p, "skipIf removed", fmt.Sprintf("rule %s: skipIf: absent is allowed only with expect: none; a removal never skips a rule that asserts something", q)
	case 4:
		v, _ := r.get("changeType")
		r.put("changeType", mval{kind: 'l', items: append(append([]string(nil), v.items...), "deleted"), set: true, one: true})
		return p, "bad changeType", fmt.Sprintf(`rule %s: changeType: "deleted" is not a change type; use added, modified or renamed`, q)
	case 5:
		v, _ := r.get("expect")
		r.put("expect", mval{kind: 'l', items: append(append([]string(nil), v.items...), "missing"), set: true, one: true})
		return p, "expect missing", fmt.Sprintf("rule %s: expect: missing is a skipIf state, not an expect value; write absent to require that the related file does not exist", q)
	case 6:
		r.del("match")
		return p, "no match", fmt.Sprintf("rule %s: match: is required; write at least one glob that selects the rule's source files", q)
	case 7:
		r.del("expect")
		return p, "no expect", fmt.Sprintf("rule %s: expect: is required; write what must be true of the related file (touched, untouched, exists or absent), or none for a rule that only reports", q)
	case 8:
		r.put("match", mval{kind: 'l', items: []string{"src/**x"}, one: true})
		return p, "bad glob", ""
	case 9:
		if !hasRelated {
			r.put("match", mval{kind: 'l', items: []string{"src/**/{name}.go"}, one: true})
			r.put("related", mval{kind: 's', s: "{dir}/{name}_test.go"})
		}
		c := pick(rng, rejected)
		r.put("expect", mval{kind: 'l', items: c.Expect, set: true, one: true})
		r.del("skipIf")
		if c.SkipIf != "" {
			r.put("skipIf", mval{kind: 's', s: c.SkipIf})
		}
		return p, fmt.Sprintf("rule %d combination", c.Rule), fmt.Sprintf("rule %s: %s", q, c.Message)
	case 10:
		r.id = pick(rng, []string{"-bad", "has space", ".dot", "tab\there"})
		return p, "bad rule ID", fmt.Sprintf(`rules: rule ID %q is not allowed; use ASCII letters, digits, ".", "_" and "-", starting with a letter or digit`, r.id)
	case 11:
		p.version = pick(rng, []string{"1", "2", "4", "3.0", `"3"`, "null"})
		want := "this kyn reads config version 3; the file says " + p.version
		switch p.version {
		case "1", "2":
			want += "; run a kyn release that reads version " + p.version
		case "4":
			want += "; upgrade to a kyn release that reads version 4"
		}
		return p, "bad version", want
	case 12:
		p.extra = append(p.extra, field{"patterns", mval{kind: 's', s: "x"}})
		return p, "unknown top-level key", "patterns: unknown top-level key; a config has only version and rules"
	case 13:
		r.put("excludeRelated", mval{kind: 'r', s: "1"})
		return p, "excludeRelated not a bool", fmt.Sprintf("rule %s: excludeRelated: must be true or false, not 1", q)
	case 14:
		r.put("changeType", mval{kind: 'l', set: true})
		return p, "empty changeType", fmt.Sprintf("rule %s: changeType: is empty; remove the key to apply to every change type", q)
	case 15:
		v, _ := r.get("flags")
		r.put("flags", mval{kind: 'l', items: append(append([]string(nil), v.items...), ""), set: true, one: true})
		return p, "empty flag", fmt.Sprintf("rule %s: flags: a flag name cannot be empty", q)
	default:
		if rng.Intn(2) == 0 {
			r.put("related", mval{kind: 'l', items: []string{"a/x.md", "b/y.md"}})
			return p, "related list", fmt.Sprintf("rule %s: related names exactly one path; either-or rules are a stated limit of v3.0; to require every path, write one rule for each", q)
		}
		r.fields = []field{
			{"match", mval{kind: 'l', items: []string{"src/**/{name}.go"}, one: true}},
			{"expect", mval{kind: 'l', items: []string{"none"}, set: true, one: true}},
			{"message", mval{kind: 's', s: "m"}},
		}
		return p, "unused capture", fmt.Sprintf(`rule %s: match: glob "src/**/{name}.go": capture {name} is never used, because the rule has no related; write * in its place or add related`, q)
	}
}

// writer renders a policy one equivalent way, chosen by rng: rule, key and
// top-level order; block or flow style; scalar styles; a one-item list as a
// string; duplicates and any order in set-valued fields; anchors and aliases
// for values that rules share; and fields moved into "<<" merges (one mapping,
// a list, or two merge keys, shared through an anchor where possible, with
// decoy keys the rule overrides), the version merged into the root, and a
// rule merged into the rules mapping.
type writer struct {
	rng     *rand.Rand
	anchors int
	shared  map[string]string // value signature to anchor
}

func (w *writer) anchor() string {
	w.anchors++
	return fmt.Sprintf("a%d", w.anchors)
}

func (w *writer) style() scalarStyle {
	return scalarStyle(w.rng.Intn(4)) // plain, double, single or literal
}

func (w *writer) key(name string) *ynode {
	if w.rng.Intn(4) == 0 {
		return yscalar(name, styleDouble)
	}
	return yscalar(name, stylePlain)
}

func signature(name string, v mval) string {
	items := v.items
	if v.set {
		items = sortedSet(items)
	}
	return fmt.Sprintf("%s\x00%c\x00%s\x00%q", name, v.kind, v.s, items)
}

// value writes a field value, as an alias when an earlier equal value has an
// anchor and the dice say so.
func (w *writer) value(f field, shareable bool) *ynode {
	sig := signature(f.name, f.val)
	if a, ok := w.shared[sig]; ok && shareable && w.rng.Intn(2) == 0 {
		return yalias(a)
	}
	var n *ynode
	v := f.val
	switch v.kind {
	case 'r':
		n = yraw(v.s)
	case 's':
		n = yscalar(v.s, w.style())
	case 'l':
		items := append([]string(nil), v.items...)
		if v.set {
			for _, s := range v.items {
				if w.rng.Intn(3) == 0 {
					items = append(items, s)
				}
			}
			w.rng.Shuffle(len(items), func(i, j int) { items[i], items[j] = items[j], items[i] })
		}
		if v.one && len(items) == 1 && w.rng.Intn(2) == 0 {
			n = yscalar(items[0], w.style())
			break
		}
		n = &ynode{kind: 'q', flow: w.rng.Intn(2) == 0}
		for _, s := range items {
			n.items = append(n.items, yscalar(s, w.style()))
		}
	}
	if shareable && w.rng.Intn(2) == 0 {
		n.anchor = w.anchor()
		w.shared[sig] = n.anchor
	}
	return n
}

// entry is a key of a mapping being written: a field, or a merge of groups.
type entry struct {
	field  *field
	groups [][]field
	list   bool
}

func (w *writer) rule(r mrule) *ynode {
	fields := append([]field(nil), r.fields...)
	w.rng.Shuffle(len(fields), func(i, j int) { fields[i], fields[j] = fields[j], fields[i] })
	var explicit []field
	var groups [][]field
	merging := w.rng.Intn(2) == 0
	for _, f := range fields {
		if merging && w.rng.Intn(3) == 0 {
			if len(groups) == 0 || len(groups) < 3 && w.rng.Intn(2) == 0 {
				groups = append(groups, nil)
			}
			groups[len(groups)-1] = append(groups[len(groups)-1], f)
			continue
		}
		explicit = append(explicit, f)
	}
	var entries []entry
	for i := range explicit {
		entries = append(entries, entry{field: &explicit[i]})
	}
	// The merges: all groups under one key (a list), or one key each.
	if len(groups) > 0 {
		if len(groups) > 1 && w.rng.Intn(2) == 0 {
			for _, g := range groups {
				entries = append(entries, entry{groups: [][]field{g}, list: w.rng.Intn(2) == 0})
			}
		} else {
			entries = append(entries, entry{groups: groups, list: len(groups) > 1 || w.rng.Intn(2) == 0})
		}
	}
	w.rng.Shuffle(len(entries), func(i, j int) { entries[i], entries[j] = entries[j], entries[i] })

	// A decoy is a key whose merged value is overridden: by an explicit
	// key, or by the same key in an earlier merge source. Merge sources
	// are read in entry order, then list order.
	seen := map[string]bool{}
	for _, f := range explicit {
		seen[f.name] = true
	}
	m := &ynode{kind: 'm', flow: w.rng.Intn(4) == 0}
	for _, e := range entries {
		if e.field != nil {
			m.set(w.key(e.field.name), w.value(*e.field, true))
			continue
		}
		var srcs []*ynode
		for _, g := range e.groups {
			srcs = append(srcs, w.group(g, seen))
		}
		if e.list {
			m.set(yraw("<<"), &ynode{kind: 'q', flow: w.rng.Intn(2) == 0, items: srcs})
		} else {
			m.set(yraw("<<"), srcs[0])
		}
	}
	return m
}

// group writes one merge source mapping. Without decoys it may be shared
// through an anchor with an equal group of an earlier rule.
func (w *writer) group(g []field, seen map[string]bool) *ynode {
	var decoys []string
	for _, name := range sortedKeys(seen) { // sorted: the dice must not follow map order
		if w.rng.Intn(4) == 0 {
			decoys = append(decoys, name)
		}
	}
	var sigs []string
	for _, f := range g {
		sigs = append(sigs, signature(f.name, f.val))
	}
	sort.Strings(sigs)
	sig := "group\x00" + strings.Join(sigs, "\x01")
	if a, ok := w.shared[sig]; ok && len(decoys) == 0 && w.rng.Intn(2) == 0 {
		for _, f := range g {
			seen[f.name] = true
		}
		return yalias(a)
	}
	n := &ynode{kind: 'm', flow: w.rng.Intn(2) == 0}
	var keys []field
	keys = append(keys, g...)
	for _, d := range decoys {
		keys = append(keys, field{d, mval{kind: 's', s: "decoy"}})
	}
	w.rng.Shuffle(len(keys), func(i, j int) { keys[i], keys[j] = keys[j], keys[i] })
	for _, f := range keys {
		n.set(w.key(f.name), w.value(f, f.val.s != "decoy"))
	}
	for _, f := range g {
		seen[f.name] = true
	}
	if len(decoys) == 0 && w.rng.Intn(2) == 0 {
		n.anchor = w.anchor()
		w.shared[sig] = n.anchor
	}
	return n
}

func (w *writer) policy(p mpolicy) string {
	rulesMap := &ynode{kind: 'm', flow: w.rng.Intn(4) == 0}
	rules := append([]mrule(nil), p.rules...)
	w.rng.Shuffle(len(rules), func(i, j int) { rules[i], rules[j] = rules[j], rules[i] })
	mergedRule := -1
	if w.rng.Intn(5) == 0 {
		mergedRule = w.rng.Intn(len(rules))
	}
	for i, r := range rules {
		k, v := yscalar(r.id, w.style()), w.rule(r)
		switch {
		case k.style == styleLiteral:
			k.style = styleDouble
		case k.style == stylePlain && strings.Trim(r.id, "0123456789") == "":
			k.style = styleRaw // an integer key; its text is the ID
		}
		if i == mergedRule {
			holder := &ynode{kind: 'm', flow: true}
			holder.set(k, v)
			rulesMap.set(yraw("<<"), holder)
			continue
		}
		rulesMap.set(k, v)
	}

	root := &ynode{kind: 'm', flow: w.rng.Intn(8) == 0}
	type top struct{ k, v *ynode }
	var tops []top
	version := yraw(p.version)
	if w.rng.Intn(5) == 0 {
		holder := &ynode{kind: 'm', flow: true}
		holder.set(yraw("version"), version)
		tops = append(tops, top{yraw("<<"), holder})
	} else {
		tops = append(tops, top{w.key("version"), version})
	}
	tops = append(tops, top{w.key("rules"), rulesMap})
	for _, f := range p.extra {
		tops = append(tops, top{w.key(f.name), w.value(f, false)})
	}
	w.rng.Shuffle(len(tops), func(i, j int) { tops[i], tops[j] = tops[j], tops[i] })
	for _, t := range tops {
		root.set(t.k, t.v)
	}
	return render(root)
}

// TestMetamorphic checks that equivalent renderings of a generated valid
// policy all give the policy the generator predicts, and that with one
// injected error they all give the same error detail, the predicted one
// where the generator knows it. Positions are allowed to differ.
func TestMetamorphic(t *testing.T) {
	var accepted, rejected []conformance.Combo
	for _, c := range conformance.RuleTable() {
		if c.Accepted {
			accepted = append(accepted, c)
		} else {
			rejected = append(rejected, c)
		}
	}
	if len(accepted) != 19 {
		t.Fatalf("%d accepted combinations, want 19", len(accepted))
	}
	const renderings = 6
	base, n := genCases(t, 400)
	runCases(t, base, n, func(t *testing.T, rng *rand.Rand) string {
		rules := genPolicy(rng, accepted)
		want := expectedNorm(rules)
		model := mpolicy{version: "3"}
		for _, r := range rules {
			model.rules = append(model.rules, r.model())
		}

		var first string
		for i := 0; i < renderings; i++ {
			src := (&writer{rng: rng, shared: map[string]string{}}).policy(model)
			p, err := checkParse(t, []byte(src))
			if err != nil {
				t.Fatalf("rendering %d of a valid policy: %v\n%s", i, err, src)
			}
			got := normalize(p)
			if withoutCompiled(got) != want {
				t.Fatalf("rendering %d:\ngot\n%s\nwant\n%s\n%s", i, got, want, src)
			}
			if i == 0 {
				first = got
			} else if got != first {
				t.Fatalf("rendering %d differs from rendering 0:\n%s\nversus\n%s\n%s", i, got, first, src)
			}
		}

		// One error; or, in a third of the cases, a second one in another
		// rule. Rule IDs are processed in sorted order (04, "Always"), so the
		// first error must not depend on where the rules sit in the file,
		// which the renderings shuffle.
		ri, k1 := rng.Intn(len(model.rules)), rng.Intn(injectKinds)
		bad, kind, want := inject(rng, model, ri, k1, rejected)
		var wants []string // the possible details, or nil when not predicted
		if want != "" {
			wants = []string{want}
		}
		if len(model.rules) > 1 && !docLevel(k1) && rng.Intn(3) == 0 {
			// The same kind again, half the time: that is where the
			// order of the rules decides which error comes first.
			rj := (ri + 1 + rng.Intn(len(model.rules)-1)) % len(model.rules)
			k2 := k1
			for rng.Intn(2) == 0 || docLevel(k2) {
				k2 = rng.Intn(injectKinds)
			}
			var want2 string
			bad, _, want2 = inject(rng, bad, rj, k2, rejected)
			kind = "two errors"
			if k1 == k2 {
				kind = "two errors of a kind"
			}
			if wants != nil && want2 != "" {
				wants = append(wants, want2)
			} else {
				wants = nil
			}
		}
		var firstDetail, firstSrc string
		for i := 0; i < renderings; i++ {
			src := (&writer{rng: rng, shared: map[string]string{}}).policy(bad)
			p, err := checkParse(t, []byte(src))
			if p != nil {
				t.Fatalf("%s: rendering %d was accepted\n%s", kind, i, src)
			}
			d := err.Detail()
			if wants != nil && !oneOf(d, wants...) {
				t.Fatalf("%s: rendering %d:\ngot  %s\nwant one of %q\n%s", kind, i, d, wants, src)
			}
			if i == 0 {
				firstDetail, firstSrc = d, src
			} else if d != firstDetail {
				t.Fatalf("%s: rendering %d gives\n%s\nrendering 0 gives\n%s\n%s\nrendering 0:\n%s", kind, i, d, firstDetail, src, firstSrc)
			}
		}
		return kind
	})
}
