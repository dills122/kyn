package engine_test

// The reference model (plan 5, Task 9). It is written from
// docs/design/v3/07-conformance.md "Reference algorithm" steps 3 to 6,
// 03-instances-and-reports.md §1 to §3, §5 and §6, 02-semantics.md §2 to §7
// and §9, 04-grammar.md "At resolve time", and the plan's Decisions 2, 3 and 4,
// not from the engine's code. It never calls an engine function: it builds
// *engine.Resolution and *engine.Run values as struct literals, so both sides
// are compared through enginegen.Project. Every skip, status, cause and
// generated message comes from the layer 1 oracle in internal/conformance.
//
// The model is an oracle: a change to it needs a human reviewer's approval
// (plan 5, Global Constraints).

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/dills122/kyn/internal/changeset"
	"github.com/dills122/kyn/internal/conformance"
	"github.com/dills122/kyn/internal/engine"
	"github.com/dills122/kyn/internal/engine/enginegen"
	"github.com/dills122/kyn/internal/glob"
	"github.com/dills122/kyn/internal/policy"
)

// refFailure is the reference's run-stopping error: the one-line message and
// its exit code.
type refFailure struct {
	msg  string
	exit int
}

// refGroup is one instance under construction: the sources that share the
// values of exactly the variables related uses (03 §1).
type refGroup struct {
	name, related string
	sources       []changeset.Change
}

// refResolve is steps 3 to 5 of the reference algorithm, per rule in byte-wise
// ID order and per touched path in byte-wise order, each path finishing every
// step before the next (04 "At resolve time"; plan Global Constraints).
func refResolve(p *policy.Policy, set changeset.Set, exists func(string) (bool, error)) (*engine.Resolution, *refFailure) {
	rules := append([]*policy.Rule(nil), p.Rules...)
	sort.Slice(rules, func(i, j int) bool { return rules[i].ID < rules[j].ID })
	touched := append([]changeset.Change(nil), set.Touched...)
	sort.Slice(touched, func(i, j int) bool { return touched[i].Path < touched[j].Path })

	removed := map[string]bool{}
	for _, r := range set.Removed {
		removed[r] = true
	}
	inChange := map[string]bool{}
	for _, t := range set.Touched {
		inChange[t.Path] = true
	}
	onDisk := func(q string) bool {
		ok, err := exists(q)
		if err != nil {
			panic(err) // enginegen's Exists never fails
		}
		return ok
	}

	dropped := map[string]bool{}
	setAside := []engine.SetAside{}
	instances := []engine.Instance{}
	for _, r := range rules {
		var globs []*glob.Glob
		for _, m := range r.Match {
			g, err := glob.Compile(m, true)
			if err != nil {
				panic(fmt.Sprintf("rule %s: a parsed match glob does not compile: %v", r.ID, err))
			}
			globs = append(globs, g)
		}
		groups := map[string]*refGroup{}
		for _, ch := range touched {
			path := ch.Path
			// Step 3, set aside: a related-shaped path is not a source. It is
			// listed when some match glob selects it (03 §5, Decision 2),
			// whatever exclude says, since the shape step comes first.
			if r.Selector.SetAside(path) {
				for _, g := range globs {
					if _, ok := g.Bind(path); ok {
						setAside = append(setAside, engine.SetAside{RuleID: r.ID, Path: path, Template: r.RelatedText})
						break
					}
				}
				continue
			}
			// Exclude, then every match glob (04 "At resolve time").
			b, ok, bindErr := r.Selector.Bind(path)
			if bindErr == nil && !ok {
				continue
			}
			// Drop (02 §6 fact 3 and row 4, Decision 3): a plain-mode source
			// not on disk creates no instance and meets no resolve-time check.
			if set.Mode == changeset.ModePaths && !onDisk(path) {
				dropped[path] = true
				continue
			}
			// The clean check on a matched source comes before rule 9 (07 step 3).
			if why := glob.WhyNotClean(path); why != "" {
				exit := 2
				if set.Mode == changeset.ModeGit {
					exit = 3
				}
				return nil, &refFailure{
					msg:  fmt.Sprintf("rule %q: match: %q is selected as a source but is not a clean path (%s); rename the file, or exclude it from that rule", r.ID, path, why),
					exit: exit,
				}
			}
			// Rule 9 (04 "Several globs in one rule").
			if bindErr != nil {
				return nil, &refFailure{msg: r.Errorf("match", bindErr.Error()).Error(), exit: 2}
			}
			// Step 5: group by exactly the variables related uses (03 §1) and
			// name the instance (03 §2).
			key, name, related := "", "(all)", ""
			if r.Related != nil {
				vars := r.Related.Vars()
				vals := make([]string, len(vars))
				var shown []string
				for i, v := range vars {
					vals[i] = b[v]
					if b[v] != "" {
						shown = append(shown, b[v])
					}
				}
				key = strings.Join(vals, "\x00")
				if len(vars) > 0 {
					name = strings.Join(shown, "/")
					if name == "" {
						name = "."
					}
				}
				related = r.Related.Substitute(b)
				// Rule 11, then rule 10, for the path being processed (Decision 1).
				if why := glob.WhyNotClean(related); why != "" {
					return nil, &refFailure{
						msg:  r.Errorf("related", fmt.Sprintf("related %q resolves to %q for the source %q, which is not a clean path (%s); change match or related so that every value a capture can take resolves to a clean path", r.RelatedText, related, path, why)).Error(),
						exit: 2,
					}
				}
				if !r.ExcludeRelated && related == path {
					return nil, &refFailure{
						msg:  r.Errorf("related", fmt.Sprintf("related %q resolves to %q for the source %q, so a file would be related to itself; exclude that path from match or change related", r.RelatedText, related, path)).Error(),
						exit: 2,
					}
				}
			}
			g := groups[key]
			if g == nil {
				g = &refGroup{name: name, related: related}
				groups[key] = g
			}
			g.sources = append(g.sources, ch)
		}
		for _, g := range groups {
			in := engine.Instance{Rule: r, Name: g.name, Related: g.related}
			in.Sources = append([]changeset.Change(nil), g.sources...)
			sort.Slice(in.Sources, func(i, j int) bool { return in.Sources[i].Path < in.Sources[j].Path })
			// Step 4, state: removed wins, then the working tree (02 §2).
			if g.related != "" {
				switch {
				case removed[g.related]:
					in.State = engine.StateRemoved
				case onDisk(g.related):
					in.State = engine.StateExists
				default:
					in.State = engine.StateMissing
				}
				in.Touched = inChange[g.related]
			}
			instances = append(instances, in)
		}
	}
	sort.Slice(instances, func(i, j int) bool {
		if instances[i].Rule.ID != instances[j].Rule.ID {
			return instances[i].Rule.ID < instances[j].Rule.ID
		}
		return instances[i].Name < instances[j].Name
	})

	out := changeset.Set{
		Mode:        set.Mode,
		RemovalInfo: set.RemovalInfo,
		Touched:     append([]changeset.Change(nil), set.Touched...),
		Removed:     append([]string(nil), set.Removed...),
		Dropped:     []string{},
	}
	for d := range dropped {
		out.Dropped = append(out.Dropped, d)
	}
	sort.Strings(out.Dropped)
	return &engine.Resolution{Set: out, Rules: rules, Instances: instances, SetAside: setAside}, nil
}

// refSeverity orders severities: info < warn < error (02 §8).
var refSeverity = map[policy.Severity]int{"info": 0, "warn": 1, "error": 2}

// refEvaluate is step 6 of the reference algorithm and 03 §5 and §6.
func refEvaluate(res *engine.Resolution, failOn policy.Severity, failOnEmpty bool) *engine.Run {
	if failOn == "" {
		failOn = "error"
	}
	run := &engine.Run{
		Mode:                  res.Set.Mode,
		RemovalInfo:           res.Set.RemovalInfo,
		Rules:                 res.Rules,
		Flags:                 []string{},
		RulesWithoutInstances: []string{},
		SetAside:              append([]engine.SetAside{}, res.SetAside...),
		Results:               []engine.Result{},
		FailOnEmpty:           failOnEmpty,
	}
	flags := map[string]bool{}
	hasInstance := map[string]bool{}
	blocking := false
	for _, in := range res.Instances {
		r := in.Rule
		hasInstance[r.ID] = true
		skipIf := string(r.SkipIf)
		if skipIf == "never" {
			skipIf = ""
		}
		expect := make([]string, len(r.Expect))
		for i, v := range r.Expect {
			expect[i] = string(v)
		}
		state := string(in.State)
		result := engine.Result{Instance: in, Flags: []string{}, Trace: engine.Trace{Expect: []engine.ExpectTrace{}}}

		// changeType first: applies when any source has a listed status (02 §7).
		ctMatched := true
		if len(r.ChangeType) > 0 {
			ctMatched = false
			for _, s := range in.Sources {
				for _, ct := range r.ChangeType {
					if string(ct) == string(s.Status) {
						ctMatched = true
					}
				}
			}
			result.Trace.ChangeType = &engine.ChangeTypeTrace{Value: append([]policy.ChangeType(nil), r.ChangeType...), Matched: ctMatched}
		}
		// The skipIf trace is present whenever the rule has one (Decision 5).
		if skipIf != "" {
			result.Trace.SkipIf = &engine.SkipIfTrace{Value: r.SkipIf, State: in.State, Skipped: conformance.Skips(skipIf, state)}
		}
		if !ctMatched {
			result.Status, result.Reason = engine.StatusSkipped, engine.ReasonChangeType
		} else {
			status, reason := conformance.Outcome(skipIf, expect, state, in.Touched)
			result.Status, result.Reason = engine.Status(status), engine.Reason(reason)
			if status != "skipped" {
				for _, v := range expect {
					et := engine.ExpectTrace{Value: policy.Assertion(v), Passed: conformance.Holds(v, state, in.Touched)}
					if !et.Passed {
						et.Cause = engine.Reason(conformance.Cause(v, state))
					}
					result.Trace.Expect = append(result.Trace.Expect, et)
				}
				// Flags whenever the rule applies (02 §5).
				result.Flags = append(result.Flags, r.Flags...)
				for _, f := range r.Flags {
					flags[f] = true
				}
			}
			switch status {
			case "fail":
				result.Message = r.Message
				if result.Message == "" {
					result.Message = conformance.GeneratedMessage(r.ID, in.Related, reason)
				}
			case "info":
				result.Message = r.Message
			}
		}

		s := &run.Summary
		switch result.Status {
		case engine.StatusPass:
			s.Passed++
		case engine.StatusFail:
			s.Failed++
			switch r.Severity {
			case "error":
				s.Errors++
			case "warn":
				s.Warnings++
			}
			if refSeverity[r.Severity] >= refSeverity[failOn] {
				blocking = true
			}
		case engine.StatusInfo:
			s.Info++
		case engine.StatusSkipped:
			s.Skipped++
		}
		run.Results = append(run.Results, result)
	}
	run.Summary.Evaluated = run.Summary.Passed + run.Summary.Failed + run.Summary.Info
	run.Summary.Empty = len(res.Instances) == 0
	for f := range flags {
		run.Flags = append(run.Flags, f)
	}
	sort.Strings(run.Flags)
	for _, r := range res.Rules {
		if !hasInstance[r.ID] {
			run.RulesWithoutInstances = append(run.RulesWithoutInstances, r.ID)
		}
	}
	sort.Strings(run.RulesWithoutInstances)

	// 03 §6, in table order.
	s := run.Summary
	switch {
	case blocking:
		run.Headline, run.HeadlineText, run.Exit = "FAIL", "FAIL", 1
	case failOnEmpty && s.Empty:
		run.Headline, run.HeadlineText, run.Exit = "FAIL", "FAIL (nothing matched: --fail-on-empty)", 1
	case s.Failed > 0:
		run.Headline, run.HeadlineText = "NON-BLOCKING", "NON-BLOCKING"
	case s.Evaluated > 0:
		run.Headline, run.HeadlineText = "PASS", "PASS"
	case !s.Empty:
		run.Headline, run.HeadlineText = "PASS", fmt.Sprintf("PASS (nothing evaluated: %d skipped)", s.Skipped)
	default:
		run.Headline, run.HeadlineText = "PASS", "PASS (nothing matched)"
	}
	run.OK = run.Exit == 0
	return run
}

// refOptions varies --fail-on and --fail-on-empty with the seed, so the
// headline table is exercised too.
func refOptions(seed uint64) (policy.Severity, bool) {
	failOn := policy.Severity("error")
	if seed&1 == 1 {
		failOn = "warn"
	}
	return failOn, seed&2 == 2
}

func copySet(s changeset.Set) changeset.Set {
	return changeset.Set{
		Mode:        s.Mode,
		RemovalInfo: s.RemovalInfo,
		Touched:     append([]changeset.Change(nil), s.Touched...),
		Removed:     append([]string(nil), s.Removed...),
	}
}

// firstDiff names the first line where two projections differ.
func firstDiff(a, b string) string {
	al, bl := strings.Split(a, "\n"), strings.Split(b, "\n")
	for i := 0; i < len(al) || i < len(bl); i++ {
		var x, y string
		if i < len(al) {
			x = al[i]
		}
		if i < len(bl) {
			y = bl[i]
		}
		if x != y {
			return fmt.Sprintf("line %d:\n  reference: %s\n  engine:    %s", i+1, x, y)
		}
	}
	return "none"
}

func TestReferenceModel(t *testing.T) {
	seeds := enginegen.Seeds(20261224, enginegen.Iterations(1500))
	failures := 0
	for _, seed := range seeds {
		c := enginegen.Generate(seed)
		failOn, failOnEmpty := refOptions(seed)
		rerun := fmt.Sprintf("rerun: KYN_GEN_SEED=%d go test ./internal/engine -run TestReferenceModel", seed)
		ctx := fmt.Sprintf("%s--- options\nfailOn=%s failOnEmpty=%t\n%s", c, failOn, failOnEmpty, rerun)

		ep, err := policy.Parse("kyn.config.yaml", c.Config())
		if err != nil {
			t.Fatalf("generated config rejected: %v\n%s", err, ctx)
		}
		rp, err := policy.Parse("kyn.config.yaml", c.Config())
		if err != nil {
			t.Fatalf("generated config rejected: %v\n%s", err, ctx)
		}

		opt := engine.Options{Cwd: "/", Exists: c.Exists, FailOn: failOn, FailOnEmpty: failOnEmpty}
		eres, eerr := engine.Resolve(ep, copySet(c.Set), opt)
		rres, rfail := refResolve(rp, copySet(c.Set), c.Exists)

		switch {
		case eerr != nil && rfail != nil:
			failures++
			if eerr.Error() != rfail.msg || engine.ExitCode(eerr) != rfail.exit {
				t.Fatalf("both fail, differently\n reference (exit %d): %s\n engine    (exit %d): %s\n%s",
					rfail.exit, rfail.msg, engine.ExitCode(eerr), eerr, ctx)
			}
		case eerr != nil:
			t.Fatalf("engine fails (exit %d): %v\nreference succeeds:\n%s\n%s",
				engine.ExitCode(eerr), eerr, enginegen.Project(rres, refEvaluate(rres, failOn, failOnEmpty)), ctx)
		case rfail != nil:
			t.Fatalf("reference fails (exit %d): %s\nengine succeeds:\n%s\n%s",
				rfail.exit, rfail.msg, enginegen.Project(eres, engine.Evaluate(eres, opt)), ctx)
		default:
			want := enginegen.Project(rres, refEvaluate(rres, failOn, failOnEmpty))
			got := enginegen.Project(eres, engine.Evaluate(eres, opt))
			if got != want {
				t.Fatalf("projections differ at %s\n--- reference\n%s--- engine\n%s%s", firstDiff(want, got), want, got, ctx)
			}
		}
	}
	t.Logf("%d cases compared, %d ended in an error on both sides", len(seeds), failures)
}

// TestGeneratorCombosMatchRuleTable pins enginegen's hardcoded combinations to
// the accepted rows of the rule 6/7 table (controller ruling R1).
func TestGeneratorCombosMatchRuleTable(t *testing.T) {
	key := func(skipIf string, expect []string) string { return skipIf + "|" + strings.Join(expect, ",") }
	var want, got []string
	for _, c := range conformance.RuleTable() {
		if c.Accepted {
			want = append(want, key(c.SkipIf, c.Expect))
		}
	}
	for _, c := range enginegen.AcceptedCombos() {
		got = append(got, key(c.SkipIf, c.Expect))
	}
	sort.Strings(want)
	sort.Strings(got)
	if strings.Join(got, "\n") != strings.Join(want, "\n") || len(want) != 19 {
		t.Fatalf("enginegen combinations\n%s\nwant the %d accepted rows of RuleTable\n%s", strings.Join(got, "\n"), len(want), strings.Join(want, "\n"))
	}
}
