package engine_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/dills122/kyn/internal/changeset"
	"github.com/dills122/kyn/internal/conformance"
	"github.com/dills122/kyn/internal/engine"
	"github.com/dills122/kyn/internal/policy"
)

// evaluate resolves p on set and evaluates the resolution, failing the test
// on a resolve error.
func evaluate(t *testing.T, p *policy.Policy, set changeset.Set, opt engine.Options) *engine.Run {
	t.Helper()
	res, err := engine.Resolve(p, set, opt)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	return engine.Evaluate(res, opt)
}

// sourcePaths lists a result's source paths.
func sourcePaths(r engine.Result) []string {
	out := []string{}
	for _, s := range r.Sources {
		out = append(out, s.Path)
	}
	return out
}

// only returns the run's one result, failing the test unless there is
// exactly one.
func only(t *testing.T, run *engine.Run) engine.Result {
	t.Helper()
	if len(run.Results) != 1 {
		t.Fatalf("%d results, want 1: %+v", len(run.Results), run.Results)
	}
	return run.Results[0]
}

// checkNonNil fails when a list a renderer prints is nil.
func checkNonNil(t *testing.T, run *engine.Run) {
	t.Helper()
	if run.Flags == nil || run.RulesWithoutInstances == nil || run.SetAside == nil || run.Results == nil || run.Rules == nil {
		t.Errorf("nil run list: flags %v, without %v, setAside %v, results %v, rules %v",
			run.Flags == nil, run.RulesWithoutInstances == nil, run.SetAside == nil, run.Results == nil, run.Rules == nil)
	}
	for i, r := range run.Results {
		if r.Flags == nil || r.Trace.Expect == nil {
			t.Errorf("result %d: nil flags %v, nil trace expect %v", i, r.Flags == nil, r.Trace.Expect == nil)
		}
	}
}

func TestReasonText(t *testing.T) {
	want := map[engine.Reason]string{
		engine.ReasonRelatedMissing: "related is missing",
		engine.ReasonRelatedExists:  "related exists",
		engine.ReasonRelatedAbsent:  "related is absent",
		engine.ReasonChangeType:     "no source has a listed changeType",
		engine.ReasonRemoved:        "removed by this change",
		engine.ReasonMissing:        "does not exist",
		engine.ReasonNotTouched:     "not touched",
		engine.ReasonTouched:        "was touched",
		engine.ReasonExists:         "exists but must not",
	}
	codes := map[engine.Reason]string{
		engine.ReasonRelatedMissing: "related_missing",
		engine.ReasonRelatedExists:  "related_exists",
		engine.ReasonRelatedAbsent:  "related_absent",
		engine.ReasonChangeType:     "change_type",
		engine.ReasonRemoved:        "removed",
		engine.ReasonMissing:        "missing",
		engine.ReasonNotTouched:     "not_touched",
		engine.ReasonTouched:        "touched",
		engine.ReasonExists:         "exists",
	}
	for r, text := range want {
		if got := r.Text(); got != text {
			t.Errorf("%s.Text() = %q, want %q", r, got, text)
		}
		if string(r) != codes[r] {
			t.Errorf("code %q, want %q", r, codes[r])
		}
	}
	if got := engine.Reason("").Text(); got != "" {
		t.Errorf(`Reason("").Text() = %q, want ""`, got)
	}
}

const paymentsConfig = `version: 3
rules:
  payments-review:
    match: "internal/payments/**"
    expect: none
    flags: [paymentsReviewRequired]
    message: "Payments code changed."
`

func TestRelatedLessInfo(t *testing.T) {
	opt := engine.Options{Cwd: t.TempDir(), Exists: diskSet("internal/payments/a.go", "internal/payments/b.go")}
	set := plainSet("internal/payments/b.go", "internal/payments/a.go")

	run := evaluate(t, parse(t, paymentsConfig), set, opt)
	checkNonNil(t, run)
	if len(run.Results) != 1 {
		t.Fatalf("results = %+v, want 1", run.Results)
	}
	r := run.Results[0]
	if r.Rule.ID != "payments-review" || r.Name != "(all)" || r.Related != "" || r.State != "" || r.Touched {
		t.Errorf("instance = %s %q related %q state %q touched %v, want payments-review (all), empty related and state",
			r.Rule.ID, r.Name, r.Related, r.State, r.Touched)
	}
	if got := sourcePaths(r); !reflect.DeepEqual(got, []string{"internal/payments/a.go", "internal/payments/b.go"}) {
		t.Errorf("sources = %v", got)
	}
	if r.Status != engine.StatusInfo || r.Reason != "" || r.Message != "Payments code changed." {
		t.Errorf("result = %s/%q/%q, want info, no reason, the authored message", r.Status, r.Reason, r.Message)
	}
	if !reflect.DeepEqual(r.Flags, []string{"paymentsReviewRequired"}) || !reflect.DeepEqual(run.Flags, []string{"paymentsReviewRequired"}) {
		t.Errorf("flags = %v, run flags = %v, want [paymentsReviewRequired]", r.Flags, run.Flags)
	}
	if r.Trace.ChangeType != nil || r.Trace.SkipIf != nil {
		t.Errorf("trace = %+v, want no changeType or skipIf clause", r.Trace)
	}
	// Ruling R7: the applied expect: none is traced as one passing entry.
	if want := []engine.ExpectTrace{{Value: "none", Passed: true}}; !reflect.DeepEqual(r.Trace.Expect, want) {
		t.Errorf("trace expect = %+v, want %+v", r.Trace.Expect, want)
	}
	if run.Summary != (engine.Summary{Evaluated: 1, Info: 1}) || run.Headline != "PASS" || run.HeadlineText != "PASS" || run.Exit != 0 || !run.OK {
		t.Errorf("summary %+v, headline %s %q, exit %d, ok %v", run.Summary, run.Headline, run.HeadlineText, run.Exit, run.OK)
	}

	excluded := parse(t, paymentsConfig+"    changeType: [added]\n")
	run = evaluate(t, excluded, set, opt)
	checkNonNil(t, run)
	r = only(t, run)
	if r.Status != engine.StatusSkipped || r.Reason != engine.ReasonChangeType || r.Message != "" {
		t.Errorf("changeType [added]: %s/%s %q, want skipped/change_type, no message", r.Status, r.Reason, r.Message)
	}
	if len(r.Flags) != 0 || len(run.Flags) != 0 {
		t.Errorf("changeType [added]: flags %v / %v, want none", r.Flags, run.Flags)
	}
	if r.Trace.ChangeType == nil || r.Trace.ChangeType.Matched || len(r.Trace.Expect) != 0 {
		t.Errorf("changeType [added]: trace %+v", r.Trace)
	}
	if run.HeadlineText != "PASS (nothing evaluated: 1 skipped)" {
		t.Errorf("headline text = %q", run.HeadlineText)
	}
}

const changelogConfig = `version: 3
rules:
  changelog:
    match: "packages/{pkg}/**"
    related: "packages/{pkg}/CHANGELOG.md"
    expect: touched
    changeType: [added]
`

func TestChangeTypeMixed(t *testing.T) {
	p := parse(t, changelogConfig)
	opt := engine.Options{Cwd: t.TempDir(), Exists: diskSet("packages/ui/a.ts", "packages/ui/b.ts", "packages/ui/CHANGELOG.md")}

	mixed := gitSet([]changeset.Change{
		{Path: "packages/ui/b.ts", Status: changeset.Modified},
		{Path: "packages/ui/a.ts", Status: changeset.Added},
	}, nil)
	run := evaluate(t, p, mixed, opt)
	checkNonNil(t, run)
	if len(run.Results) != 1 {
		t.Fatalf("results = %+v, want one result for the instance", run.Results)
	}
	r := run.Results[0]
	if got := sourcePaths(r); !reflect.DeepEqual(got, []string{"packages/ui/a.ts", "packages/ui/b.ts"}) {
		t.Errorf("sources = %v", got)
	}
	if r.Sources[0].Status != changeset.Added || r.Sources[1].Status != changeset.Modified {
		t.Errorf("source statuses = %v", r.Sources)
	}
	if r.Status != engine.StatusFail || r.Reason != engine.ReasonNotTouched || r.Message != "changelog: packages/ui/CHANGELOG.md was not touched" {
		t.Errorf("result = %s/%s %q", r.Status, r.Reason, r.Message)
	}
	if r.Trace.ChangeType == nil || !reflect.DeepEqual(*r.Trace.ChangeType, engine.ChangeTypeTrace{Value: []policy.ChangeType{"added"}, Matched: true}) {
		t.Errorf("changeType trace = %+v, want {[added] true}", r.Trace.ChangeType)
	}
	wantExpect := []engine.ExpectTrace{{Value: "touched", Passed: false, Cause: engine.ReasonNotTouched}}
	if !reflect.DeepEqual(r.Trace.Expect, wantExpect) {
		t.Errorf("expect trace = %+v, want %+v", r.Trace.Expect, wantExpect)
	}
	if run.Exit != 1 || run.Headline != "FAIL" {
		t.Errorf("exit %d, headline %s, want 1, FAIL", run.Exit, run.Headline)
	}

	run = evaluate(t, p, gitSet(modified("packages/ui/a.ts", "packages/ui/b.ts"), nil), opt)
	checkNonNil(t, run)
	r = only(t, run)
	if r.Status != engine.StatusSkipped || r.Reason != engine.ReasonChangeType || r.Message != "" || len(r.Flags) != 0 {
		t.Errorf("all modified: %s/%s %q flags %v, want skipped/change_type", r.Status, r.Reason, r.Message, r.Flags)
	}
	if r.Trace.SkipIf != nil || r.Trace.Expect == nil || len(r.Trace.Expect) != 0 {
		t.Errorf("all modified: trace %+v, want no skipIf and empty expect", r.Trace)
	}
	if r.Trace.ChangeType == nil || r.Trace.ChangeType.Matched {
		t.Errorf("all modified: changeType trace %+v, want not matched", r.Trace.ChangeType)
	}
}

// TestChangeTypeBeforeSkipIf: an instance both exclude reports change_type,
// and the skipIf trace still reports what it saw (Decision 5).
func TestChangeTypeBeforeSkipIf(t *testing.T) {
	p := parse(t, layer1Config("missing", []string{"touched"})+"    changeType: [added]\n")
	opt := engine.Options{Cwd: t.TempDir(), Exists: diskSet("a.go")}
	run := evaluate(t, p, gitSet(modified("a.go"), nil), opt)
	r := only(t, run)
	if r.Status != engine.StatusSkipped || r.Reason != engine.ReasonChangeType {
		t.Errorf("result = %s/%s, want skipped/change_type", r.Status, r.Reason)
	}
	want := engine.SkipIfTrace{Value: "missing", State: engine.StateMissing, Skipped: true}
	if r.Trace.SkipIf == nil || *r.Trace.SkipIf != want {
		t.Errorf("skipIf trace = %+v, want %+v", r.Trace.SkipIf, want)
	}
	if len(r.Trace.Expect) != 0 || len(r.Flags) != 0 {
		t.Errorf("expect trace %+v, flags %v, want both empty", r.Trace.Expect, r.Flags)
	}
}

func TestHeadlines(t *testing.T) {
	cases := conformance.Headlines()
	if len(cases) != 6 {
		t.Fatalf("%d headline cases, want 6", len(cases))
	}
	for _, c := range cases {
		c := c
		t.Run(c.Name, func(t *testing.T) {
			dir, set := suppliedSet(t, c.Files, c.Disk)
			p, err := policy.Parse(configPath, c.Config)
			if err != nil {
				t.Fatalf("policy.Parse: %v", err)
			}
			opt := engine.Options{Cwd: dir, FailOnEmpty: slices.Contains(c.Args, "--fail-on-empty")}
			run := evaluate(t, p, set, opt)
			checkNonNil(t, run)
			if run.Headline != c.JSONHeadline || run.OK != c.OK || run.Exit != c.Exit || run.HeadlineText != c.TextHeadline {
				t.Errorf("headline %s, ok %v, exit %d, text %q; want %s, %v, %d, %q",
					run.Headline, run.OK, run.Exit, run.HeadlineText, c.JSONHeadline, c.OK, c.Exit, c.TextHeadline)
			}
			if run.FailOnEmpty != opt.FailOnEmpty {
				t.Errorf("FailOnEmpty = %v, want %v", run.FailOnEmpty, opt.FailOnEmpty)
			}
		})
	}
}

func TestSeverityFailOn(t *testing.T) {
	for _, tc := range []struct {
		severity policy.Severity
		failOn   policy.Severity
		exit     int
		headline string
		errors   int
		warnings int
	}{
		{"error", "", 1, "FAIL", 1, 0},
		{"error", "error", 1, "FAIL", 1, 0},
		{"error", "warn", 1, "FAIL", 1, 0},
		{"warn", "", 0, "NON-BLOCKING", 0, 1},
		{"warn", "error", 0, "NON-BLOCKING", 0, 1},
		{"warn", "warn", 1, "FAIL", 0, 1},
		{"info", "error", 0, "NON-BLOCKING", 0, 0},
		{"info", "warn", 0, "NON-BLOCKING", 0, 0},
	} {
		name := string(tc.severity) + "/fail-on=" + string(tc.failOn)
		t.Run(name, func(t *testing.T) {
			p := parse(t, layer1Config("", []string{"touched"})+"    severity: "+string(tc.severity)+"\n")
			opt := engine.Options{Cwd: t.TempDir(), Exists: diskSet("a.go", "a.txt"), FailOn: tc.failOn}
			run := evaluate(t, p, gitSet(modified("a.go"), nil), opt)
			if r := only(t, run); r.Status != engine.StatusFail {
				t.Fatalf("status = %s, want fail", r.Status)
			}
			if run.Exit != tc.exit || run.OK != (tc.exit == 0) || run.Headline != tc.headline || run.HeadlineText != tc.headline {
				t.Errorf("exit %d, ok %v, headline %s %q; want %d, %s", run.Exit, run.OK, run.Headline, run.HeadlineText, tc.exit, tc.headline)
			}
			want := engine.Summary{Evaluated: 1, Failed: 1, Errors: tc.errors, Warnings: tc.warnings}
			if run.Summary != want {
				t.Errorf("summary = %+v, want %+v", run.Summary, want)
			}
		})
	}
}

func TestScenarioRun(t *testing.T) {
	p, set, exists := scenarioSet(t)
	opt := engine.Options{Cwd: t.TempDir(), Exists: exists}
	run := evaluate(t, p, set, opt)
	checkNonNil(t, run)

	want := engine.Summary{Evaluated: 1, Passed: 0, Failed: 1, Info: 0, Skipped: 1, Errors: 1, Warnings: 0, Empty: false}
	if run.Summary != want {
		t.Errorf("summary = %+v, want %+v", run.Summary, want)
	}
	if !reflect.DeepEqual(run.RulesWithoutInstances, []string{"changelog"}) {
		t.Errorf("RulesWithoutInstances = %v", run.RulesWithoutInstances)
	}
	wantAside := []engine.SetAside{{RuleID: "go-test", Path: "internal/orders/refund_handler_test.go", Template: "{dir}/{name}_test.go"}}
	if !reflect.DeepEqual(run.SetAside, wantAside) {
		t.Errorf("SetAside = %+v", run.SetAside)
	}
	if run.Mode != changeset.ModeGit || !run.RemovalInfo {
		t.Errorf("mode %s, removalInfo %v", run.Mode, run.RemovalInfo)
	}
	var ids []string
	for _, r := range run.Rules {
		ids = append(ids, r.ID)
	}
	if !reflect.DeepEqual(ids, []string{"changelog", "go-test", "story-sync"}) {
		t.Errorf("rules = %v", ids)
	}
	if len(run.Results) != 2 {
		t.Fatalf("results = %+v, want 2", run.Results)
	}
	g, s := run.Results[0], run.Results[1]
	if g.Rule.ID != "go-test" || g.Name != "internal/orders/order_handler" || g.Status != engine.StatusFail ||
		g.Reason != engine.ReasonRemoved || g.Message != "Go file changed but its test did not." {
		t.Errorf("go-test = %s %s %s/%s %q", g.Rule.ID, g.Name, g.Status, g.Reason, g.Message)
	}
	wantSkip := engine.SkipIfTrace{Value: "missing", State: engine.StateRemoved, Skipped: false}
	if g.Trace.SkipIf == nil || *g.Trace.SkipIf != wantSkip || g.Trace.ChangeType != nil {
		t.Errorf("go-test trace = %+v", g.Trace)
	}
	if !reflect.DeepEqual(g.Trace.Expect, []engine.ExpectTrace{{Value: "touched", Cause: engine.ReasonRemoved}}) {
		t.Errorf("go-test expect trace = %+v", g.Trace.Expect)
	}
	if s.Rule.ID != "story-sync" || s.Name != "src/ui/button" || s.Status != engine.StatusSkipped ||
		s.Reason != engine.ReasonRelatedMissing || s.Message != "" || len(s.Trace.Expect) != 0 {
		t.Errorf("story-sync = %s %s %s/%s %q", s.Rule.ID, s.Name, s.Status, s.Reason, s.Message)
	}
	if len(run.Flags) != 0 || run.Headline != "FAIL" || run.HeadlineText != "FAIL" || run.Exit != 1 || run.OK {
		t.Errorf("flags %v, headline %s %q, exit %d, ok %v", run.Flags, run.Headline, run.HeadlineText, run.Exit, run.OK)
	}
}

// TestFlagsSortedUnion: the run's flags are the sorted, de-duplicated union
// over applied results only; results keep the Instances order.
func TestFlagsSortedUnion(t *testing.T) {
	config := `version: 3
rules:
  b:
    match: "src/{n}.go"
    related: "src/{n}.txt"
    expect: touched
    flags: [zeta, alpha]
  a:
    match: "src/{n}.go"
    related: "src/{n}.md"
    expect: exists
    flags: [alpha, mid]
  c:
    match: "src/{n}.go"
    related: "src/{n}.txt"
    expect: touched
    skipIf: missing
    flags: [skippedFlag]
  d:
    match: "lib/*.go"
    related: "lib/x.txt"
    expect: touched
`
	opt := engine.Options{Cwd: t.TempDir(), Exists: diskSet("src/x.go", "src/y.go", "src/x.md", "src/y.md")}
	run := evaluate(t, parse(t, config), plainSet("src/y.go", "src/x.go"), opt)
	checkNonNil(t, run)
	if !reflect.DeepEqual(run.Flags, []string{"alpha", "mid", "zeta"}) {
		t.Errorf("flags = %v", run.Flags)
	}
	if !reflect.DeepEqual(run.RulesWithoutInstances, []string{"d"}) {
		t.Errorf("RulesWithoutInstances = %v", run.RulesWithoutInstances)
	}
	var order []string
	for _, r := range run.Results {
		order = append(order, r.Rule.ID+":"+r.Name+":"+string(r.Status))
	}
	want := []string{"a:x:pass", "a:y:pass", "b:x:fail", "b:y:fail", "c:x:skipped", "c:y:skipped"}
	if !reflect.DeepEqual(order, want) {
		t.Errorf("results = %v, want %v", order, want)
	}
	if run.Summary != (engine.Summary{Evaluated: 4, Passed: 2, Failed: 2, Skipped: 2, Errors: 2}) {
		t.Errorf("summary = %+v", run.Summary)
	}
}

// TestEmptyRun: no instance at all, with nil change-set lists.
func TestEmptyRun(t *testing.T) {
	res := &engine.Resolution{
		Set:   changeset.Set{Mode: changeset.ModePaths},
		Rules: parse(t, layer1Config("", []string{"touched"})).Rules,
	}
	for _, failOnEmpty := range []bool{false, true} {
		run := engine.Evaluate(res, engine.Options{FailOnEmpty: failOnEmpty})
		checkNonNil(t, run)
		if !run.Summary.Empty || len(run.Results) != 0 || !reflect.DeepEqual(run.RulesWithoutInstances, []string{"r"}) {
			t.Errorf("summary %+v, results %v, without %v", run.Summary, run.Results, run.RulesWithoutInstances)
		}
		wantText, wantExit := "PASS (nothing matched)", 0
		if failOnEmpty {
			wantText, wantExit = "FAIL (nothing matched: --fail-on-empty)", 1
		}
		if run.HeadlineText != wantText || run.Exit != wantExit || run.OK != (wantExit == 0) {
			t.Errorf("failOnEmpty %v: %q exit %d ok %v", failOnEmpty, run.HeadlineText, run.Exit, run.OK)
		}
	}
}

// TestPipelineResolveTimeBeforeSkips: end to end, the r9 to r11 corpus
// configs extended with changeType: [added] and skipIf: missing still stop
// with the exact corpus error, and never evaluate to a skipped result.
func TestPipelineResolveTimeBeforeSkips(t *testing.T) {
	for _, c := range resolveTimeCases(t) {
		c := c
		t.Run(c.Name, func(t *testing.T) {
			config := string(c.Config)
			if !strings.HasSuffix(config, "\n") {
				t.Fatalf("config does not end in a newline")
			}
			config += "    changeType: [added]\n    skipIf: missing\n"
			dir, set := suppliedSet(t, c.Files, c.Disk)
			p, err := policy.Parse(configPath, []byte(config))
			if err != nil {
				t.Fatalf("policy.Parse: %v", err)
			}
			opt := engine.Options{Cwd: dir}
			res, err := engine.Resolve(p, set, opt)
			if err == nil {
				run := engine.Evaluate(res, opt)
				for _, r := range run.Results {
					t.Errorf("evaluated %s %s: %s/%s, want the corpus error", r.Rule.ID, r.Name, r.Status, r.Reason)
				}
				t.Fatalf("Resolve succeeded, want %s", c.Stderr)
			}
			if err.Error() != c.Stderr || engine.ExitCode(err) != c.Exit {
				t.Errorf("error = %v (exit %d), want\n%s (exit %d)", err, engine.ExitCode(err), c.Stderr, c.Exit)
			}
		})
	}
}
