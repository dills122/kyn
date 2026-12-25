// Package enginegen generates small seeded policies and change sets for the
// engine's generated tests: the reference model, the metamorphic properties
// and the renderer properties. Only tests import it.
//
// The pools below are an oracle (docs/superpowers/plans/2026-12-24-v3-plan-5-engine.md,
// Task 9, and its Global Constraints): a change to them needs a human
// reviewer's approval and must be named in the PR description.
package enginegen

import (
	"fmt"
	"math/rand/v2"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/dills122/kyn/internal/changeset"
	"github.com/dills122/kyn/internal/engine"
	"github.com/dills122/kyn/internal/policy"
)

// RuleSpec is one generated rule, as written to the config.
type RuleSpec struct {
	ID, Related, SkipIf, Severity, Message    string
	Match, Exclude, Expect, ChangeType, Flags []string
	ExcludeRelated                            bool // the effective value; written only when false
}

// Case is one generated policy and change set.
type Case struct {
	Seed  uint64
	Rules []RuleSpec
	Set   changeset.Set // Dropped empty
	Disk  []string      // sorted paths present on disk
}

// Combo is one (skipIf, expect) combination; SkipIf "" means no skipIf.
type Combo struct {
	SkipIf string
	Expect []string // sorted
}

// accepted are the 19 accepted rows of conformance.RuleTable() (07 Layer 1).
// enginegen may not import internal/conformance; reference_test.go asserts
// that this list equals the table's accepted rows.
var accepted = []Combo{
	{"", []string{"touched"}},
	{"", []string{"untouched"}},
	{"", []string{"exists"}},
	{"", []string{"absent"}},
	{"", []string{"none"}},
	{"", []string{"exists", "touched"}},
	{"", []string{"exists", "untouched"}},
	{"", []string{"absent", "untouched"}},
	{"missing", []string{"touched"}},
	{"missing", []string{"untouched"}},
	{"missing", []string{"exists"}},
	{"missing", []string{"absent"}},
	{"missing", []string{"none"}},
	{"missing", []string{"exists", "touched"}},
	{"missing", []string{"exists", "untouched"}},
	{"exists", []string{"untouched"}},
	{"exists", []string{"none"}},
	{"exists", []string{"absent", "untouched"}},
	{"absent", []string{"none"}},
}

// AcceptedCombos returns a copy of the 19 combinations the generator draws from.
func AcceptedCombos() []Combo {
	out := make([]Combo, len(accepted))
	for i, c := range accepted {
		out[i] = Combo{c.SkipIf, append([]string(nil), c.Expect...)}
	}
	return out
}

// entry is one pool entry: match, then related.
type entry struct {
	match          []string
	related        string
	excludeRelated bool
}

// entries are the pool entries, numbered from 1 in the plan.
var entries = []entry{
	{[]string{"{n}.go"}, "{n}.txt", true},                                                                        // 1
	{[]string{"src/**/{name}.ts"}, "{dir}/{name}.spec.ts", true},                                                 // 2
	{[]string{"packages/{pkg}/**"}, "packages/{pkg}/CHANGELOG.md", true},                                         // 3
	{[]string{"**"}, "CHANGELOG.md", true},                                                                       // 4
	{[]string{"src/{**pkg}/{name}.py"}, "tests/{pkg}/test_{name}.py", true},                                      // 5
	{[]string{"src/{n}.ts"}, "src/{n}-{n}.ts", true},                                                             // 6
	{[]string{"internal/**/{name}_{handler,service}.go", "internal/**/{name}.go"}, "{dir}/{name}_test.go", true}, // 7: rule 9
	{[]string{"src/*.go"}, "src/main.go", false},                                                                 // 8: rule 10
	{[]string{"src/{n}x.go"}, "{n}/{n}/x.txt", true},                                                             // 9: rule 11
	{[]string{"app/**/{name}.{ts,tsx}"}, "docs/{name}.md", true},                                                 // 10
	{[]string{"internal/**"}, "", true},                                                                          // 11: related-less
}

// entryOf returns the 1-based pool entry a generated rule came from, or 0.
func entryOf(r RuleSpec) int {
	for i, e := range entries {
		if e.related == r.Related && strings.Join(e.match, "\x00") == strings.Join(r.Match, "\x00") {
			return i + 1
		}
	}
	return 0
}

// basePaths is the path pool.
var basePaths = []string{
	"a.go", "a.txt", "b.go", "src/x.ts", "src/x.spec.ts", "src/ui/btn.ts", "src/ui/btn.spec.ts", "src/vendor/v.ts",
	"packages/ui/a.ts", "packages/ui/b.ts", "packages/ui/CHANGELOG.md", "packages/ui/docs/CHANGELOG.md", "CHANGELOG.md",
	"src/acme/b.py", "tests/acme/test_b.py", "src/app.py", "tests/test_app.py",
	"src/a.ts", "src/a-a.ts", "src/a-b.ts",
	"internal/order_handler.go", "internal/order_service.go", "internal/order_handler_test.go", "internal/payments/p.go",
	"src/main.go", "src/util.go",
	"app/r/page.tsx", "app/[slug]/page.ts", "docs/page.md",
	"src/<a&b>.ts", "src/<a&b>.spec.ts", "src/ü.ts",
}

// riskyPaths each join a case's pool with probability 1/10.
var riskyPaths = []string{"src/..x.go", "src/ x.go"}

// notClean reports whether p is the pool's one path that is not a clean path.
// The pool is fixed, so this is a lookup, not the clean-path predicate.
func notClean(p string) bool { return p == "src/ x.go" }

// poolPath reports whether p is a path of the pool, risky paths included.
func poolPath(p string) bool {
	for _, q := range basePaths {
		if q == p {
			return true
		}
	}
	for _, q := range riskyPaths {
		if q == p {
			return true
		}
	}
	return false
}

var modes = []changeset.Mode{changeset.ModeGit, changeset.ModeNameStatus, changeset.ModePaths}

var statuses = []changeset.Status{changeset.Added, changeset.Modified, changeset.Renamed}

var changeTypes = []string{"added", "modified", "renamed"}

// maxTouched bounds the number of touched paths in a case.
const maxTouched = 10

// Generate builds the case for seed. The same seed always gives the same case.
func Generate(seed uint64) Case {
	r := rand.New(rand.NewPCG(seed, 0))
	c := Case{Seed: seed}

	n := 1 + r.IntN(3)
	for i := 1; i <= n; i++ {
		c.Rules = append(c.Rules, genRule(r, i))
	}

	pool := append([]string(nil), basePaths...)
	for _, p := range riskyPaths {
		if r.IntN(10) == 0 {
			pool = append(pool, p)
		}
	}
	r.Shuffle(len(pool), func(i, j int) { pool[i], pool[j] = pool[j], pool[i] })
	k := 1 + r.IntN(maxTouched)
	touched, rest := pool[:k], pool[k:]

	mode := modes[r.IntN(len(modes))]
	c.Set.Mode = mode
	c.Set.RemovalInfo = mode != changeset.ModePaths
	disk := map[string]bool{}
	for _, p := range touched {
		st := changeset.Modified
		if mode == changeset.ModePaths {
			// Plain input: every status is modified, and a non-clean listed
			// path is on disk (02 §6 step 6 rejects it otherwise).
			if notClean(p) || r.IntN(2) == 0 {
				disk[p] = true
			}
		} else {
			st = statuses[r.IntN(len(statuses))]
			disk[p] = true // the presence check (02 §6) guarantees it
		}
		c.Set.Touched = append(c.Set.Touched, changeset.Change{Path: p, Status: st})
	}
	for _, p := range rest {
		if mode != changeset.ModePaths && r.IntN(6) == 0 {
			c.Set.Removed = append(c.Set.Removed, p)
		}
		if r.IntN(2) == 0 {
			disk[p] = true
		}
	}
	sort.Slice(c.Set.Touched, func(i, j int) bool { return c.Set.Touched[i].Path < c.Set.Touched[j].Path })
	sort.Strings(c.Set.Removed)
	for p := range disk {
		c.Disk = append(c.Disk, p)
	}
	sort.Strings(c.Disk)
	return c
}

func genRule(r *rand.Rand, i int) RuleSpec {
	e := entries[r.IntN(len(entries))]
	s := RuleSpec{
		ID:             "r" + strconv.Itoa(i),
		Match:          append([]string(nil), e.match...),
		Related:        e.related,
		ExcludeRelated: e.excludeRelated,
	}
	informational := e.related == ""
	if informational {
		s.Expect = []string{"none"}
		s.Flags = []string{"f0"}
	} else {
		cb := accepted[r.IntN(len(accepted))]
		s.SkipIf = cb.SkipIf
		s.Expect = append([]string(nil), cb.Expect...)
	}
	none := s.Expect[0] == "none"
	if r.IntN(2) == 0 {
		mask := 1 + r.IntN(7)
		for b, ct := range changeTypes {
			if mask&(1<<b) != 0 {
				s.ChangeType = append(s.ChangeType, ct)
			}
		}
	}
	if none {
		s.Severity = []string{"", "info"}[r.IntN(2)]
	} else {
		s.Severity = []string{"", "warn", "error"}[r.IntN(3)]
	}
	if !informational && r.IntN(2) == 0 {
		s.Flags = []string{"f" + strconv.Itoa(r.IntN(3))}
	}
	if r.IntN(2) == 0 {
		s.Message = "m" + strconv.Itoa(r.IntN(3))
	}
	if none && len(s.Flags) == 0 && s.Message == "" {
		// Rule 8: expect: none needs a message or flags.
		s.Flags = []string{"f" + strconv.Itoa(r.IntN(3))}
	}
	if r.IntN(4) == 0 {
		s.Exclude = []string{"**/vendor/**"}
	}
	return s
}

func quote(s string) string { return strconv.Quote(s) }

func scalarOrList(vs []string) string {
	if len(vs) == 1 {
		return quote(vs[0])
	}
	return list(vs)
}

func list(vs []string) string {
	q := make([]string, len(vs))
	for i, v := range vs {
		q[i] = quote(v)
	}
	return "[" + strings.Join(q, ", ") + "]"
}

// Config writes the case's policy as a v3 config with every string value
// double-quoted.
func (c Case) Config() []byte {
	var b strings.Builder
	b.WriteString("version: 3\nrules:\n")
	for _, r := range c.Rules {
		fmt.Fprintf(&b, "  %s:\n", r.ID)
		fmt.Fprintf(&b, "    match: %s\n", scalarOrList(r.Match))
		if len(r.Exclude) > 0 {
			fmt.Fprintf(&b, "    exclude: %s\n", list(r.Exclude))
		}
		if r.Related != "" {
			fmt.Fprintf(&b, "    related: %s\n", quote(r.Related))
			if !r.ExcludeRelated {
				b.WriteString("    excludeRelated: false\n")
			}
		}
		fmt.Fprintf(&b, "    expect: %s\n", scalarOrList(r.Expect))
		if r.SkipIf != "" {
			fmt.Fprintf(&b, "    skipIf: %s\n", quote(r.SkipIf))
		}
		if len(r.ChangeType) > 0 {
			fmt.Fprintf(&b, "    changeType: %s\n", list(r.ChangeType))
		}
		if r.Severity != "" {
			fmt.Fprintf(&b, "    severity: %s\n", quote(r.Severity))
		}
		if r.Message != "" {
			fmt.Fprintf(&b, "    message: %s\n", quote(r.Message))
		}
		if len(r.Flags) > 0 {
			fmt.Fprintf(&b, "    flags: %s\n", list(r.Flags))
		}
	}
	return []byte(b.String())
}

// Exists reports whether rel is in Disk. It never fails.
func (c Case) Exists(rel string) (bool, error) {
	i := sort.SearchStrings(c.Disk, rel)
	return i < len(c.Disk) && c.Disk[i] == rel, nil
}

// String describes the case for a failure message: seed, config and change set.
func (c Case) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "seed: %d\nmode: %s\n--- config\n%s--- touched\n", c.Seed, c.Set.Mode, c.Config())
	for _, t := range c.Set.Touched {
		fmt.Fprintf(&b, "%s\t%q\n", t.Status, t.Path)
	}
	b.WriteString("--- removed\n")
	for _, p := range c.Set.Removed {
		fmt.Fprintf(&b, "%q\n", p)
	}
	b.WriteString("--- disk\n")
	for _, p := range c.Disk {
		fmt.Fprintf(&b, "%q\n", p)
	}
	return b.String()
}

// Iterations returns KYN_GEN_ITERATIONS when it is set to a positive integer,
// else def.
func Iterations(def int) int {
	if v, err := strconv.Atoi(os.Getenv("KYN_GEN_ITERATIONS")); err == nil && v > 0 {
		return v
	}
	return def
}

// Seeds returns the single seed KYN_GEN_SEED names when it is set, else the n
// seeds base, base+1, ..., base+n-1.
func Seeds(base uint64, n int) []uint64 {
	if v := os.Getenv("KYN_GEN_SEED"); v != "" {
		if s, err := strconv.ParseUint(v, 10, 64); err == nil {
			return []uint64{s}
		}
	}
	out := make([]uint64, n)
	for i := range out {
		out[i] = base + uint64(i)
	}
	return out
}

// Project writes every observable field of a resolution and its run as
// canonical text, one line each. A nil list the renderers would write is
// printed as nil, so it differs from an empty one.
func Project(res *engine.Resolution, run *engine.Run) string {
	var b strings.Builder
	line := func(format string, a ...any) { fmt.Fprintf(&b, format+"\n", a...) }

	line("set mode=%s removalInfo=%t", res.Set.Mode, res.Set.RemovalInfo)
	line("set touched=%s", changes(res.Set.Touched))
	line("set removed=%s", plain(res.Set.Removed))
	line("set dropped=%s", plain(res.Set.Dropped))
	line("resolution rules=%s", ruleIDs(res.Rules))
	for _, s := range res.SetAside {
		line("resolution setAside rule=%q path=%q template=%q", s.RuleID, s.Path, s.Template)
	}
	for _, in := range res.Instances {
		line("resolution instance %s", instance(in))
	}

	line("run mode=%s removalInfo=%t failOnEmpty=%t rules=%s", run.Mode, run.RemovalInfo, run.FailOnEmpty, ruleIDs(run.Rules))
	line("run results n=%d nil=%t", len(run.Results), run.Results == nil)
	for _, r := range run.Results {
		line("result %s", instance(r.Instance))
		line("  status=%s reason=%q message=%q flags=%s", r.Status, r.Reason, r.Message, strs(r.Flags))
		line("  trace %s", trace(r.Trace))
	}
	s := run.Summary
	line("summary evaluated=%d passed=%d failed=%d info=%d skipped=%d errors=%d warnings=%d empty=%t",
		s.Evaluated, s.Passed, s.Failed, s.Info, s.Skipped, s.Errors, s.Warnings, s.Empty)
	line("flags=%s", strs(run.Flags))
	line("rulesWithoutInstances=%s", strs(run.RulesWithoutInstances))
	line("run setAside n=%d nil=%t", len(run.SetAside), run.SetAside == nil)
	for _, a := range run.SetAside {
		line("run setAside rule=%q path=%q template=%q", a.RuleID, a.Path, a.Template)
	}
	line("headline=%s text=%q ok=%t exit=%d", run.Headline, run.HeadlineText, run.OK, run.Exit)
	return b.String()
}

// strs prints a list, nil as "nil".
func strs(vs []string) string {
	if vs == nil {
		return "nil"
	}
	return plain(vs)
}

// plain prints a list, nil and empty alike.
func plain(vs []string) string {
	q := make([]string, len(vs))
	for i, v := range vs {
		q[i] = strconv.Quote(v)
	}
	return "[" + strings.Join(q, " ") + "]"
}

func changes(cs []changeset.Change) string {
	q := make([]string, len(cs))
	for i, c := range cs {
		q[i] = strconv.Quote(c.Path) + ":" + string(c.Status)
	}
	return "[" + strings.Join(q, " ") + "]"
}

func ruleIDs(rs []*policy.Rule) string {
	ids := make([]string, len(rs))
	for i, r := range rs {
		ids[i] = r.ID
	}
	return plain(ids)
}

func instance(in engine.Instance) string {
	id, sev := "<nil>", ""
	if in.Rule != nil {
		id, sev = in.Rule.ID, string(in.Rule.Severity)
	}
	return fmt.Sprintf("rule=%q severity=%s name=%q sources=%s related=%q state=%q touched=%t",
		id, sev, in.Name, changes(in.Sources), in.Related, in.State, in.Touched)
}

func trace(t engine.Trace) string {
	ct := "nil"
	if t.ChangeType != nil {
		v := make([]string, len(t.ChangeType.Value))
		for i, c := range t.ChangeType.Value {
			v[i] = string(c)
		}
		ct = fmt.Sprintf("%s matched=%t", plain(v), t.ChangeType.Matched)
	}
	si := "nil"
	if t.SkipIf != nil {
		si = fmt.Sprintf("%s state=%q skipped=%t", t.SkipIf.Value, t.SkipIf.State, t.SkipIf.Skipped)
	}
	ex := "nil"
	if t.Expect != nil {
		v := make([]string, len(t.Expect))
		for i, e := range t.Expect {
			if e.Passed {
				v[i] = fmt.Sprintf("%s:pass", e.Value)
			} else {
				v[i] = fmt.Sprintf("%s:fail(%s)", e.Value, e.Cause)
			}
			if e.Passed && e.Cause != "" {
				v[i] += fmt.Sprintf("(cause %s)", e.Cause)
			}
		}
		ex = "[" + strings.Join(v, " ") + "]"
	}
	return fmt.Sprintf("changeType=%s skipIf=%s expect=%s", ct, si, ex)
}
