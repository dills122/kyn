package engine_test

// Metamorphic properties (plan 5, Task 10). Each property quotes the spec line
// it comes from. Each transforms a generated case and checks that the engine's
// observable output changes only as that line allows.
//
// The properties are oracles: a change to one needs a human reviewer's
// approval (plan 5, Global Constraints). A failure is a bug in the engine or a
// property that misreads the spec, and the second is fixed only with a
// reviewer.

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/dills122/kyn/internal/changeset"
	"github.com/dills122/kyn/internal/engine"
	"github.com/dills122/kyn/internal/engine/enginegen"
	"github.com/dills122/kyn/internal/glob"
	"github.com/dills122/kyn/internal/policy"
	"github.com/dills122/kyn/internal/render"
)

// propOutcome is one run of a case: the resolution and run, or the
// run-stopping error.
type propOutcome struct {
	res *engine.Resolution
	run *engine.Run
	err error
}

// String is the projection on success, else the error and its exit code.
func (o propOutcome) String() string {
	if o.err != nil {
		return fmt.Sprintf("error (exit %d): %v\n", engine.ExitCode(o.err), o.err)
	}
	return enginegen.Project(o.res, o.run)
}

// propParse parses the case's config.
func propParse(c enginegen.Case) (*policy.Policy, error) {
	return policy.Parse("kyn.config.yaml", c.Config())
}

// propRun parses, resolves and evaluates c with the options refOptions gives
// its seed. A config the generator wrote is always accepted, so a rejection
// stops the test.
func propRun(t *testing.T, c enginegen.Case) propOutcome {
	t.Helper()
	p, err := propParse(c)
	if err != nil {
		t.Fatalf("generated config rejected: %v\n%s", err, c)
	}
	return propEval(p, c)
}

func propEval(p *policy.Policy, c enginegen.Case) propOutcome {
	failOn, failOnEmpty := refOptions(c.Seed)
	opt := engine.Options{Cwd: "/", Exists: c.Exists, FailOn: failOn, FailOnEmpty: failOnEmpty}
	res, err := engine.Resolve(p, copySet(c.Set), opt)
	if err != nil {
		return propOutcome{err: err}
	}
	return propOutcome{res: res, run: engine.Evaluate(res, opt)}
}

// cloneCase deep-copies a case so a transform cannot alias the original.
func cloneCase(c enginegen.Case) enginegen.Case {
	out := enginegen.Case{Seed: c.Seed, Set: copySet(c.Set), Disk: append([]string(nil), c.Disk...)}
	cp := func(vs []string) []string {
		if vs == nil {
			return nil
		}
		return append([]string(nil), vs...)
	}
	for _, r := range c.Rules {
		r.Match, r.Exclude, r.Expect, r.ChangeType, r.Flags = cp(r.Match), cp(r.Exclude), cp(r.Expect), cp(r.ChangeType), cp(r.Flags)
		out.Rules = append(out.Rules, r)
	}
	return out
}

// rule9 reports the rule and path a rule 9 error names (04 "Several globs in
// one rule": "the config is rejected at resolve time, naming the path").
func rule9(err error) (ruleID, path string, ok bool) {
	var pe *policy.Error
	if !errors.As(err, &pe) || pe.Field != "match" || !strings.Contains(pe.Text, " matches two match globs ") {
		return "", "", false
	}
	q, qerr := strconv.QuotedPrefix(pe.Text)
	if qerr != nil {
		return "", "", false
	}
	p, uerr := strconv.Unquote(q)
	if uerr != nil {
		return "", "", false
	}
	return pe.Rule, p, true
}

// propContext is the failure context: the seeds, both cases and a rerun line.
func propContext(test string, orig, transformed enginegen.Case) string {
	return fmt.Sprintf("--- original case\n%s--- transformed case\n%s--- options\n%s\nrerun: KYN_GEN_SEED=%d go test ./internal/engine -run %s",
		orig, transformed, propOptions(orig.Seed), orig.Seed, test)
}

func propOptions(seed uint64) string {
	failOn, failOnEmpty := refOptions(seed)
	return fmt.Sprintf("failOn=%s failOnEmpty=%t", failOn, failOnEmpty)
}

// requireExercised fails when a full run (not a KYN_GEN_SEED replay or a
// lowered KYN_GEN_ITERATIONS) exercised a transform fewer than floor times,
// so a generator change cannot make a property pass vacuously.
func requireExercised(t *testing.T, seeds []uint64, def int, what string, got, floor int) {
	t.Helper()
	t.Logf("%s: %d over %d cases", what, got, len(seeds))
	if len(seeds) >= def && got < floor {
		t.Fatalf("%s: only %d over %d cases, want at least %d; the property is not exercised", what, got, len(seeds), floor)
	}
}

// sameOutcomeUpToGlobOrder is the check the two glob-order properties share:
// an equal projection, or, when the original fails with rule 9, rule 9 for the
// same rule naming the same path ("the only place the authored order shows is
// the rule 9 message"). Any other error is unchanged.
func sameOutcomeUpToGlobOrder(orig, got propOutcome) string {
	if id, p, ok := rule9(orig.err); ok {
		gid, gp, gok := rule9(got.err)
		if !gok || gid != id || gp != p {
			return fmt.Sprintf("original fails with rule 9 for rule %q on %q; transformed gives:\n%s", id, p, got)
		}
		return ""
	}
	if a, b := orig.String(), got.String(); a != b {
		return fmt.Sprintf("outcomes differ at %s\n--- original\n%s--- transformed\n%s", firstDiff(a, b), a, b)
	}
	return ""
}

// reverseAlternations reverses the alternatives of every {a,b} group in a
// glob. Captures ({name}, {**name}) hold no comma and are left as they are.
func reverseAlternations(g string) string {
	var b strings.Builder
	for {
		i := strings.IndexByte(g, '{')
		if i < 0 {
			b.WriteString(g)
			return b.String()
		}
		j := strings.IndexByte(g[i:], '}')
		if j < 0 {
			b.WriteString(g)
			return b.String()
		}
		j += i
		body := g[i+1 : j]
		if strings.Contains(body, ",") {
			alts := strings.Split(body, ",")
			for l, r := 0, len(alts)-1; l < r; l, r = l+1, r-1 {
				alts[l], alts[r] = alts[r], alts[l]
			}
			body = strings.Join(alts, ",")
		}
		b.WriteString(g[:i] + "{" + body + "}")
		g = g[j+1:]
	}
}

// 04-grammar.md, Binding: "Nothing else has a preference: `*`, `**` and the
// choice of alternative do not influence which way is chosen, and the order of
// alternatives and of globs never matters."
func TestPropGlobAndAlternativeOrder(t *testing.T) {
	const def = 300
	seeds := enginegen.Seeds(31000000, enginegen.Iterations(def))
	exercised, rule9s := 0, 0
	for _, seed := range seeds {
		c := enginegen.Generate(seed)
		orig := propRun(t, c)

		tc := cloneCase(c)
		for i := range tc.Rules {
			r := &tc.Rules[i]
			for l, h := 0, len(r.Match)-1; l < h; l, h = l+1, h-1 {
				r.Match[l], r.Match[h] = r.Match[h], r.Match[l]
			}
			for k, g := range r.Match {
				r.Match[k] = reverseAlternations(g)
			}
			for k, g := range r.Exclude {
				r.Exclude[k] = reverseAlternations(g)
			}
		}
		if bytes.Equal(tc.Config(), c.Config()) {
			continue // no rule has an alternation or more than one glob
		}
		exercised++
		if _, _, ok := rule9(orig.err); ok {
			rule9s++
		}
		if msg := sameOutcomeUpToGlobOrder(orig, propRun(t, tc)); msg != "" {
			t.Fatalf("reversing alternations and match lists changed the outcome: %s\n%s", msg, propContext("TestPropGlobAndAlternativeOrder", c, tc))
		}
	}
	requireExercised(t, seeds, def, "cases whose alternations or match lists were reversed", exercised, 40)
	requireExercised(t, seeds, def, "of those, cases failing with rule 9", rule9s, 3)
}

// permutations returns every ordering of n indexes, identity first.
func permutations(n int) [][]int {
	if n == 0 {
		return [][]int{{}}
	}
	var out [][]int
	for _, p := range permutations(n - 1) {
		for at := len(p); at >= 0; at-- {
			q := append(append(append([]int{}, p[:at]...), n-1), p[at:]...)
			out = append(out, q)
		}
	}
	return out
}

// 04-grammar.md, Several globs in one rule: "Order never decides a binding or a
// result, so reordering the list cannot change a policy".
func TestPropMatchListOrder(t *testing.T) {
	const def = 300
	seeds := enginegen.Seeds(32000000, enginegen.Iterations(def))
	cases, orderings, rule9s := 0, 0, 0
	for _, seed := range seeds {
		c := enginegen.Generate(seed)
		var multi []int // rules with more than one match glob
		for i, r := range c.Rules {
			if len(r.Match) > 1 {
				multi = append(multi, i)
			}
		}
		if len(multi) == 0 {
			continue
		}
		cases++
		orig := propRun(t, c)
		if _, _, ok := rule9(orig.err); ok {
			rule9s++
		}

		// Every combination of one permutation per multi-glob rule, except
		// the all-identity one.
		perms := make([][][]int, len(multi))
		for k, i := range multi {
			perms[k] = permutations(len(c.Rules[i].Match))
		}
		idx := make([]int, len(multi))
		for {
			k := len(idx) - 1
			for k >= 0 {
				idx[k]++
				if idx[k] < len(perms[k]) {
					break
				}
				idx[k] = 0
				k--
			}
			if k < 0 {
				break
			}
			tc := cloneCase(c)
			for k, i := range multi {
				for to, from := range perms[k][idx[k]] {
					tc.Rules[i].Match[to] = c.Rules[i].Match[from]
				}
			}
			orderings++
			if msg := sameOutcomeUpToGlobOrder(orig, propRun(t, tc)); msg != "" {
				t.Fatalf("permuting match lists changed the outcome: %s\n%s", msg, propContext("TestPropMatchListOrder", c, tc))
			}
		}
	}
	requireExercised(t, seeds, def, "cases with a multi-glob match list", cases, 20)
	requireExercised(t, seeds, def, "non-identity orderings checked", orderings, 20)
	requireExercised(t, seeds, def, "of those cases, cases failing with rule 9", rule9s, 3)
}

// renameEntry returns the pool entry (2, 3 or 10) a rule came from and the
// number of leading literal-or-capture segments before its `**`, or 0.
func renameEntry(r enginegen.RuleSpec) (entry, fixed int) {
	switch {
	case reflect.DeepEqual(r.Match, []string{"src/**/{name}.ts"}) && r.Related == "{dir}/{name}.spec.ts":
		return 2, 1
	case reflect.DeepEqual(r.Match, []string{"packages/{pkg}/**"}) && r.Related == "packages/{pkg}/CHANGELOG.md":
		return 3, 2
	case reflect.DeepEqual(r.Match, []string{"app/**/{name}.{ts,tsx}"}) && r.Related == "docs/{name}.md":
		return 10, 1
	}
	return 0, 0
}

// globSegments is every literal path segment the case's globs and templates
// name. A directory with one of these names is not unrelated to the policy.
func globSegments(c enginegen.Case) map[string]bool {
	out := map[string]bool{}
	for _, r := range c.Rules {
		for _, g := range append(append(append([]string{}, r.Match...), r.Exclude...), r.Related) {
			for _, s := range strings.Split(g, "/") {
				out[s] = true
			}
		}
	}
	return out
}

// renameDir moves every path under dir to the same place under to.
func renameDir(p, dir, to string) string {
	if strings.HasPrefix(p, dir+"/") {
		return to + p[len(dir):]
	}
	return p
}

// renamedCase applies the directory rename to touched, removed and disk
// paths, or reports false when a renamed path would collide with another.
func renamedCase(c enginegen.Case, dir, to string) (enginegen.Case, bool) {
	tc := cloneCase(c)
	seen := map[string]bool{}
	all := map[string]bool{}
	for _, t := range c.Set.Touched {
		all[t.Path] = true
	}
	for _, p := range append(append([]string{}, c.Set.Removed...), c.Disk...) {
		all[p] = true
	}
	for p := range all {
		q := renameDir(p, dir, to)
		if seen[q] {
			return tc, false
		}
		seen[q] = true
	}
	for i := range tc.Set.Touched {
		tc.Set.Touched[i].Path = renameDir(tc.Set.Touched[i].Path, dir, to)
	}
	for i := range tc.Set.Removed {
		tc.Set.Removed[i] = renameDir(tc.Set.Removed[i], dir, to)
	}
	for i := range tc.Disk {
		tc.Disk[i] = renameDir(tc.Disk[i], dir, to)
	}
	sort.Slice(tc.Set.Touched, func(i, j int) bool { return tc.Set.Touched[i].Path < tc.Set.Touched[j].Path })
	sort.Strings(tc.Set.Removed)
	sort.Strings(tc.Disk)
	return tc, true
}

// 04-grammar.md, Binding: "Sliding also makes the binding depend on
// directory-name length, so renaming an unrelated directory could move a file
// to another instance." The load-time rule that follows exists so that it
// cannot.
func TestPropUnrelatedDirectoryRename(t *testing.T) {
	const def = 300
	seeds := enginegen.Seeds(33000000, enginegen.Iterations(def))
	cases, renames, moved := 0, 0, 0
	for _, seed := range seeds {
		c := enginegen.Generate(seed)
		orig := propRun(t, c)
		if orig.err != nil {
			continue // the candidate directories come from the original's instances
		}
		entryOfRule := map[string]int{}
		fixedOf := map[string]int{}
		for _, r := range c.Rules {
			if e, f := renameEntry(r); e != 0 {
				entryOfRule[r.ID], fixedOf[r.ID] = e, f
			}
		}
		// The directories `**` matched in a source of an entry 2, 3 or 10
		// rule: the segments after the fixed prefix, before the file name.
		// A capture's segment is in the fixed prefix and is never renamed.
		named := globSegments(c)
		dirs := map[string]bool{}
		for _, res := range orig.run.Results {
			fixed, ok := fixedOf[res.Rule.ID]
			if !ok {
				continue
			}
			for _, s := range res.Sources {
				segs := strings.Split(s.Path, "/")
				for i := fixed; i < len(segs)-1; i++ {
					if !named[segs[i]] {
						dirs[strings.Join(segs[:i+1], "/")] = true
					}
				}
			}
		}
		if len(dirs) == 0 {
			continue
		}
		cases++
		var dirList []string
		for d := range dirs {
			dirList = append(dirList, d)
		}
		sort.Strings(dirList)

		for _, dir := range dirList {
			cut := strings.LastIndexByte(dir, '/') // dir is below a fixed prefix, so it has one
			parent, seg := dir[:cut+1], dir[cut+1:]
			for _, name := range []string{"q", "renamed-dir"} {
				if len(name) == len(seg) || named[name] {
					continue
				}
				to := parent + name
				tc, ok := renamedCase(c, dir, to)
				if !ok {
					continue
				}
				renames++
				got := propRun(t, tc)
				if got.err != nil {
					t.Fatalf("renaming %q to %q makes the run fail: %v\n%s", dir, to, got.err, propContext("TestPropUnrelatedDirectoryRename", c, tc))
				}
				// Each entry 2, 3 or 10 rule's instances, as name, sources,
				// status and reason. The original's are renamed: the sources
				// moved with the directory, and an entry 2 name (it includes
				// {dir}) changes only in the renamed component.
				for id, e := range entryOfRule {
					describe := func(r engine.Result, rename bool) string {
						name := r.Name
						if rename && e == 2 {
							name = renameDir(name, dir, to)
						}
						var srcs []string
						for _, s := range r.Sources {
							p := s.Path
							if rename {
								p = renameDir(p, dir, to)
							}
							srcs = append(srcs, strconv.Quote(p)+":"+string(s.Status))
						}
						sort.Strings(srcs)
						return fmt.Sprintf("name=%q sources=%s status=%s reason=%q", name, strings.Join(srcs, " "), r.Status, r.Reason)
					}
					var want, have []string
					for _, r := range orig.run.Results {
						if r.Rule.ID == id {
							want = append(want, describe(r, true))
							if renameDir(r.Sources[0].Path, dir, to) != r.Sources[0].Path {
								moved++
							}
						}
					}
					for _, r := range got.run.Results {
						if r.Rule.ID == id {
							have = append(have, describe(r, false))
						}
					}
					sort.Strings(want)
					sort.Strings(have)
					if w, h := strings.Join(want, "\n"), strings.Join(have, "\n"); w != h {
						t.Fatalf("renaming %q to %q changed rule %s (pool entry %d):\n--- want\n%s\n--- got\n%s\n%s",
							dir, to, id, e, w, h, propContext("TestPropUnrelatedDirectoryRename", c, tc))
					}
				}
			}
		}
	}
	requireExercised(t, seeds, def, "cases with a renameable `**` directory", cases, 15)
	requireExercised(t, seeds, def, "renames checked", renames, 30)
	requireExercised(t, seeds, def, "entry 2, 3 or 10 instances whose source moved", moved, 30)
}

// setAsideOf is Decision 2's listing rule: r keeps excludeRelated: true, p is
// related-shaped, and some match glob selects p. It is the glob package's
// predicates, not the engine's resolve loop.
func setAsideOf(t *testing.T, r *policy.Rule, p string) bool {
	t.Helper()
	if !r.Selector.SetAside(p) {
		return false
	}
	for _, m := range r.Match {
		g, err := glob.Compile(m, true)
		if err != nil {
			t.Fatalf("rule %s: a parsed match glob does not compile: %v", r.ID, err)
		}
		if _, ok := g.Bind(p); ok {
			return true
		}
	}
	return false
}

func ruleByID(p *policy.Policy, id string) *policy.Rule {
	for _, r := range p.Rules {
		if r.ID == id {
			return r
		}
	}
	return nil
}

// 07-conformance.md, Gate C: "a set-aside path never reaches rule 9".
func TestPropSetAsideNeverReachesRule9(t *testing.T) {
	const def = 300
	seeds := enginegen.Seeds(34000000, enginegen.Iterations(def))
	rule9s, listed, added, addedRule9s := 0, 0, 0, 0
	for _, seed := range seeds {
		c := enginegen.Generate(seed)
		p, err := propParse(c)
		if err != nil {
			t.Fatalf("generated config rejected: %v\n%s", err, c)
		}
		orig := propEval(p, c)
		ctx := fmt.Sprintf("%s--- options\n%s\nrerun: KYN_GEN_SEED=%d go test ./internal/engine -run TestPropSetAsideNeverReachesRule9", c, propOptions(seed), seed)

		// A rule 9 error for r never names a path r sets aside.
		if id, path, ok := rule9(orig.err); ok {
			rule9s++
			if setAsideOf(t, ruleByID(p, id), path) {
				t.Fatalf("rule 9 for rule %q names %q, which that rule sets aside: %v\n%s", id, path, orig.err, ctx)
			}
		}
		if orig.err != nil {
			continue
		}
		// The predicate agrees with the run's own set-aside list, so it is a
		// fair stand-in for Run.SetAside when a run stops with an error.
		for _, a := range orig.run.SetAside {
			listed++
			if !setAsideOf(t, ruleByID(p, a.RuleID), a.Path) {
				t.Fatalf("Run.SetAside lists %q for rule %q, which the shape predicates do not set aside\n%s", a.Path, a.RuleID, ctx)
			}
		}

		// Adding a set-aside path of r to a successful case never introduces
		// a rule 9 error for r.
		inCase := map[string]bool{}
		for _, ch := range c.Set.Touched {
			inCase[ch.Path] = true
		}
		for _, rm := range c.Set.Removed {
			inCase[rm] = true
		}
		for _, cand := range candidatePaths() {
			if inCase[cand] {
				continue
			}
			var asideFor []string
			for _, r := range p.Rules {
				if setAsideOf(t, r, cand) {
					asideFor = append(asideFor, r.ID)
				}
			}
			if len(asideFor) == 0 {
				continue
			}
			tc := cloneCase(c)
			tc.Set.Touched = append(tc.Set.Touched, changeset.Change{Path: cand, Status: changeset.Modified})
			sort.Slice(tc.Set.Touched, func(i, j int) bool { return tc.Set.Touched[i].Path < tc.Set.Touched[j].Path })
			if tc.Set.Mode != changeset.ModePaths {
				if ok, _ := tc.Exists(cand); !ok {
					tc.Disk = append(tc.Disk, cand) // a git or name-status touched path is on disk
					sort.Strings(tc.Disk)
				}
			}
			added++
			got := propEval(p, tc)
			if id, path, ok := rule9(got.err); ok {
				addedRule9s++
				for _, a := range asideFor {
					if a == id {
						t.Fatalf("adding %q, which rule %q sets aside, introduced rule 9 for that rule on %q: %v\n%s",
							cand, id, path, got.err, propContext("TestPropSetAsideNeverReachesRule9", c, tc))
					}
				}
			}
		}
	}
	requireExercised(t, seeds, def, "rule 9 errors checked against the set-aside predicate", rule9s, 5)
	requireExercised(t, seeds, def, "Run.SetAside entries checked against the predicate", listed, 20)
	requireExercised(t, seeds, def, "set-aside paths added to successful cases", added, 200)
	t.Logf("rule 9 errors after an addition (each for a rule that does not set the path aside): %d", addedRule9s)
}

// candidatePaths is the set of paths a property may add to a case: every path
// the generator's cases contain. It is read from generated cases, so it
// follows the generator's pool without copying it.
var candidatePathsCache []string

func candidatePaths() []string {
	if candidatePathsCache != nil {
		return candidatePathsCache
	}
	seen := map[string]bool{}
	for s := uint64(0); s < 400; s++ {
		c := enginegen.Generate(s)
		for _, ch := range c.Set.Touched {
			seen[ch.Path] = true
		}
		for _, p := range c.Set.Removed {
			seen[p] = true
		}
		for _, p := range c.Disk {
			seen[p] = true
		}
	}
	for p := range seen {
		candidatePathsCache = append(candidatePathsCache, p)
	}
	sort.Strings(candidatePathsCache)
	return candidatePathsCache
}

// templateMutations are literal-text replacements in a related template. Each
// keeps every {variable} as it is and changes only the text between them.
var templateMutations = []struct {
	name string
	f    func(string) string
}{
	// The last literal run gets "-x" before its last ".", or at its end.
	{"suffix", func(tpl string) string {
		end := strings.LastIndexByte(tpl, '}')
		lit := tpl[end+1:]
		if dot := strings.LastIndexByte(lit, '.'); dot >= 0 {
			return tpl[:end+1] + lit[:dot] + "-x" + lit[dot:]
		}
		return tpl + "-x"
	}},
	// The leading literal run gets an "alt/" directory in front.
	{"prefix", func(tpl string) string { return "alt/" + tpl }},
}

// 03-instances-and-reports.md §2: "Names are derived from source-side variables
// only, never from the resolved related path."
func TestPropNamesFromSourceVariables(t *testing.T) {
	const def = 300
	seeds := enginegen.Seeds(35000000, enginegen.Iterations(def))
	compared, instances, shapeSkips, errSkips := 0, 0, 0, 0
	for _, seed := range seeds {
		c := enginegen.Generate(seed)
		p, err := propParse(c)
		if err != nil {
			t.Fatalf("generated config rejected: %v\n%s", err, c)
		}
		orig := propEval(p, c)
		if orig.err != nil {
			continue
		}
		for ri, r := range c.Rules {
			if r.Related == "" {
				continue
			}
			for _, m := range templateMutations {
				tc := cloneCase(c)
				tc.Rules[ri].Related = m.f(r.Related)
				tp, err := propParse(tc)
				if err != nil {
					t.Fatalf("mutation %s of %q gives %q, which the config rejects: %v\n%s",
						m.name, r.Related, tc.Rules[ri].Related, err, propContext("TestPropNamesFromSourceVariables", c, tc))
				}
				// The precondition: no touched path changes whether the rule
				// sets it aside, so the rule's sources are the same paths. The
				// plan says "no touched path becomes newly related-shaped"; a
				// path that stops being shaped also changes the sources (04
				// "Related-shaped paths are not sources"), so both directions
				// are excluded. Named for the human reviewer in the Task 10
				// report.
				oldRule, newRule := ruleByID(p, r.ID), ruleByID(tp, r.ID)
				same := true
				for _, ch := range c.Set.Touched {
					if oldRule.Selector.SetAside(ch.Path) != newRule.Selector.SetAside(ch.Path) {
						same = false
						break
					}
				}
				if !same {
					shapeSkips++
					continue
				}
				got := propEval(tp, tc)
				if got.err != nil {
					// Only rules 10 and 11 read the resolved related path;
					// any other failure is not explained by the mutation.
					var pe *policy.Error
					if !errors.As(got.err, &pe) || pe.Field != "related" || pe.Rule != r.ID {
						t.Fatalf("mutation %s of rule %s's related (%q -> %q) makes the run fail outside rules 10 and 11: %v\n%s",
							m.name, r.ID, r.Related, tc.Rules[ri].Related, got.err, propContext("TestPropNamesFromSourceVariables", c, tc))
					}
					errSkips++
					continue
				}
				compared++
				describe := func(run *engine.Run) string {
					var b strings.Builder
					for _, res := range run.Results {
						var srcs []string
						for _, s := range res.Sources {
							srcs = append(srcs, strconv.Quote(s.Path)+":"+string(s.Status))
						}
						fmt.Fprintf(&b, "rule=%s name=%q sources=[%s]\n", res.Rule.ID, res.Name, strings.Join(srcs, " "))
					}
					return b.String()
				}
				want, have := describe(orig.run), describe(got.run)
				if want != have {
					t.Fatalf("mutation %s of rule %s's related (%q -> %q) changed instance names or sources at %s\n--- original\n%s--- mutated\n%s%s",
						m.name, r.ID, r.Related, tc.Rules[ri].Related, firstDiff(want, have), want, have, propContext("TestPropNamesFromSourceVariables", c, tc))
				}
				for _, res := range orig.run.Results {
					if res.Rule.ID == r.ID {
						instances++
					}
				}
			}
		}
	}
	requireExercised(t, seeds, def, "related mutations compared", compared, 150)
	requireExercised(t, seeds, def, "instances of a mutated rule compared", instances, 100)
	t.Logf("mutations skipped: %d change which touched paths are set aside, %d end in rule 10 or 11", shapeSkips, errSkips)
}

// 02-semantics.md §5: "`flags` are added whenever the rule applies, pass or
// fail, and never when it is skipped."
func TestPropFlagsOnlyWhenApplied(t *testing.T) {
	const def = 300
	seeds := enginegen.Seeds(36000000, enginegen.Iterations(def))
	applied, skipped := 0, 0
	for _, seed := range seeds {
		c := enginegen.Generate(seed)
		o := propRun(t, c)
		if o.err != nil {
			continue
		}
		ctx := fmt.Sprintf("%s--- options\n%s\n--- run\n%s\nrerun: KYN_GEN_SEED=%d go test ./internal/engine -run TestPropFlagsOnlyWhenApplied", c, propOptions(seed), o, seed)
		union := map[string]bool{}
		for _, r := range o.run.Results {
			hasFlags := len(r.Rule.Flags) > 0
			want := r.Status != engine.StatusSkipped && hasFlags
			if got := len(r.Flags) > 0; got != want {
				t.Fatalf("rule %s instance %q: status %s, rule flags %q, result flags %q\n%s", r.Rule.ID, r.Name, r.Status, r.Rule.Flags, r.Flags, ctx)
			}
			if hasFlags && r.Status == engine.StatusSkipped {
				skipped++
			}
			if want {
				applied++
				for _, f := range r.Flags {
					union[f] = true
				}
			}
		}
		wantFlags := []string{}
		for f := range union {
			wantFlags = append(wantFlags, f)
		}
		sort.Strings(wantFlags)
		if !reflect.DeepEqual(o.run.Flags, wantFlags) {
			t.Fatalf("Run.Flags = %q, want the sorted union over applied results %q\n%s", o.run.Flags, wantFlags, ctx)
		}
	}
	requireExercised(t, seeds, def, "applied results of a rule with flags", applied, 100)
	requireExercised(t, seeds, def, "skipped results of a rule with flags", skipped, 50)
}

// supplyLines serializes a case's change set as --stdin or --files-from lines.
// A rename's source is a fresh path under renamed-from/, since the case's
// removed list does not pair sources with destinations.
func supplyLines(c enginegen.Case, nameStatus bool) string {
	var b strings.Builder
	for _, ch := range c.Set.Touched {
		switch {
		case !nameStatus:
			b.WriteString(ch.Path)
		case ch.Status == changeset.Added:
			b.WriteString("A\t" + ch.Path)
		case ch.Status == changeset.Renamed:
			b.WriteString("R100\trenamed-from/" + ch.Path + "\t" + ch.Path)
		default:
			b.WriteString("M\t" + ch.Path)
		}
		b.WriteByte('\n')
	}
	if nameStatus {
		for _, p := range c.Set.Removed {
			b.WriteString("D\t" + p + "\n")
		}
	}
	return b.String()
}

// suppliedRun reads lines through changeset.FromSupplied and, when that
// succeeds, resolves and evaluates them against the working tree in cwd and
// writes check JSON and explain text.
type suppliedRun struct {
	set              changeset.Set
	readErr, runErr  error
	checkJSON, xtext []byte
}

func runSupplied(t *testing.T, p *policy.Policy, seed uint64, cwd string, in changeset.Input) suppliedRun {
	t.Helper()
	var out suppliedRun
	out.set, out.readErr = changeset.FromSupplied(in)
	if out.readErr != nil {
		return out
	}
	failOn, failOnEmpty := refOptions(seed)
	opt := engine.Options{Cwd: cwd, FailOn: failOn, FailOnEmpty: failOnEmpty}
	res, err := engine.Resolve(p, out.set, opt)
	if err != nil {
		out.runErr = err
		return out
	}
	run := engine.Evaluate(res, opt)
	var j, x bytes.Buffer
	if err := render.CheckJSON(&j, run, false); err != nil {
		t.Fatalf("CheckJSON: %v", err)
	}
	if err := render.ExplainText(&x, run); err != nil {
		t.Fatalf("ExplainText: %v", err)
	}
	out.checkJSON, out.xtext = j.Bytes(), x.Bytes()
	return out
}

// 07-conformance.md, Exit criterion 7: "`--stdin` and `--files-from -` give
// byte-identical output."
func TestPropStdinEqualsFilesFrom(t *testing.T) {
	const def = 50
	seeds := enginegen.Seeds(37000000, enginegen.Iterations(def))
	nameStatus, plain, readErrs, runErrs := 0, 0, 0, 0
	for _, seed := range seeds {
		c := enginegen.Generate(seed)
		// A git-mode case is read as name-status: the same statuses and the
		// same removal information.
		ns := c.Set.Mode != changeset.ModePaths
		if ns {
			nameStatus++
		} else {
			plain++
		}
		p, err := propParse(c)
		if err != nil {
			t.Fatalf("generated config rejected: %v\n%s", err, c)
		}

		cwd := t.TempDir()
		for _, d := range c.Disk {
			// Windows cannot hold these names. Both runs still see the same
			// tree, which is all the property needs.
			if runtime.GOOS == "windows" && strings.ContainsAny(d, `<>:"|?*`) {
				continue
			}
			f := filepath.Join(cwd, filepath.FromSlash(d))
			if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(f, []byte("x\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		lines := supplyLines(c, ns)
		listDir := t.TempDir()
		list := filepath.Join(listDir, "list.txt")
		if err := os.WriteFile(list, []byte(lines), 0o644); err != nil {
			t.Fatal(err)
		}
		stdin := runSupplied(t, p, seed, cwd, changeset.Input{Cwd: cwd, Stream: strings.NewReader(lines), Source: "stdin", NameStatus: ns})
		// The deferred Close runs even when runSupplied calls t.Fatalf, so
		// Windows can remove the temp dir.
		file, closeErr := func() (run suppliedRun, closeErr error) {
			f, err := os.Open(list)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { closeErr = f.Close() }()
			return runSupplied(t, p, seed, cwd, changeset.Input{Cwd: cwd, Stream: f, Source: "--files-from list.txt", NameStatus: ns}), nil
		}()
		if closeErr != nil {
			t.Fatalf("close %s: %v", list, closeErr)
		}

		ctx := fmt.Sprintf("%s--- options\n%s nameStatus=%t\n--- lines\n%s--- rerun: KYN_GEN_SEED=%d go test ./internal/engine -run TestPropStdinEqualsFilesFrom",
			c, propOptions(seed), ns, lines, seed)

		// Read errors are equal apart from the source prefix.
		if (stdin.readErr == nil) != (file.readErr == nil) {
			t.Fatalf("stdin read error %v, --files-from read error %v\n%s", stdin.readErr, file.readErr, ctx)
		}
		if stdin.readErr != nil {
			readErrs++
			var se, fe *changeset.Error
			if !errors.As(stdin.readErr, &se) || !errors.As(file.readErr, &fe) {
				t.Fatalf("read errors are not *changeset.Error: %v / %v\n%s", stdin.readErr, file.readErr, ctx)
			}
			sm := strings.TrimPrefix(se.Error(), "stdin")
			fm := strings.TrimPrefix(fe.Error(), "--files-from list.txt")
			if se.Exit != fe.Exit || se.Line != fe.Line || se.Path != fe.Path || sm != fm {
				t.Fatalf("read errors differ apart from the source:\n stdin:        %+v\n --files-from: %+v\n%s", *se, *fe, ctx)
			}
			continue
		}
		if !reflect.DeepEqual(stdin.set, file.set) {
			t.Fatalf("sets differ:\n stdin:        %+v\n --files-from: %+v\n%s", stdin.set, file.set, ctx)
		}
		if (stdin.runErr == nil) != (file.runErr == nil) {
			t.Fatalf("stdin run error %v, --files-from run error %v\n%s", stdin.runErr, file.runErr, ctx)
		}
		if stdin.runErr != nil {
			runErrs++
			if stdin.runErr.Error() != file.runErr.Error() || engine.ExitCode(stdin.runErr) != engine.ExitCode(file.runErr) {
				t.Fatalf("run errors differ:\n stdin:        (exit %d) %v\n --files-from: (exit %d) %v\n%s",
					engine.ExitCode(stdin.runErr), stdin.runErr, engine.ExitCode(file.runErr), file.runErr, ctx)
			}
			continue
		}
		if !bytes.Equal(stdin.checkJSON, file.checkJSON) {
			t.Fatalf("check JSON differs:\n--- stdin\n%s--- --files-from\n%s%s", stdin.checkJSON, file.checkJSON, ctx)
		}
		if !bytes.Equal(stdin.xtext, file.xtext) {
			t.Fatalf("explain text differs:\n--- stdin\n%s--- --files-from\n%s%s", stdin.xtext, file.xtext, ctx)
		}
	}
	requireExercised(t, seeds, def, "name-status cases", nameStatus, 15)
	requireExercised(t, seeds, def, "plain-path cases", plain, 8)
	t.Logf("read errors: %d, run errors: %d", readErrs, runErrs)
}
