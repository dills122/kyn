package engine_test

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/dills122/kyn/internal/changeset"
	"github.com/dills122/kyn/internal/engine"
)

// inst is an Instance with the rule reduced to its ID, for comparison.
type inst struct {
	Rule, Name, Related string
	State               engine.State
	Touched             bool
	Sources             []changeset.Change
}

func summarize(r *engine.Resolution) []inst {
	out := []inst{}
	for _, in := range r.Instances {
		out = append(out, inst{in.Rule.ID, in.Name, in.Related, in.State, in.Touched, in.Sources})
	}
	return out
}

const r9Config = `version: 3
rules:
  go-test:
    match:
      - "internal/**/{name}_{handler,service}.go"
      - "internal/**/{name}.go"
    related: "{dir}/{name}_test.go"
    expect: exists
`

const r11Config = `version: 3
rules:
  r:
    match: "src/{n}x.go"
    related: "{n}/{n}/x.txt"
    expect: exists
`

// ruleOrderConfig: rule b hits rule 11 on src/..x.go and rule a hits rule 9 on
// zz/order_handler.go. b's path sorts first, a's rule sorts first.
const ruleOrderConfig = `version: 3
rules:
  b:
    match: "src/{n}x.go"
    related: "{n}/{n}/x.txt"
    expect: exists
  a:
    match:
      - "zz/**/{name}_{handler,service}.go"
      - "zz/**/{name}.go"
    related: "{dir}/{name}_test.go"
    expect: exists
`

const ruleOrderError = `invalid config: kyn.config.yaml:8:5: rule "a": match: "zz/order_handler.go" matches two match globs with different bindings: "zz/**/{name}_{handler,service}.go" binds name=order, "zz/**/{name}.go" binds name=order_handler; make the globs not overlap`

const cleanError = `rule "r": match: "src/ a.go" is selected as a source but is not a clean path (segment " a.go" has leading or trailing whitespace); rename the file, or exclude it from that rule`

const stateConfig = `version: 3
rules:
  r:
    match: "src/*.go"
    related: "a.txt"
    expect: touched
`

// linkSrcOutside makes cwd/src a symlink to a directory outside cwd that
// holds a.go and README.md.
func linkSrcOutside(t *testing.T, cwd string) {
	t.Helper()
	outside := t.TempDir()
	writeFile(t, filepath.Join(outside, "a.go"))
	writeFile(t, filepath.Join(outside, "README.md"))
	symlink(t, outside, filepath.Join(cwd, "src"))
}

func TestResolveOrderAndChecks(t *testing.T) {
	srcGo := oneRule("{dir}/README.md", "src/*.go")
	twoSrcRules := `version: 3
rules:
  a:
    match: "src/*.go"
    related: "{dir}/README.md"
    expect: touched
  b:
    match: "src/*.go"
    related: "{dir}/CHANGES.md"
    expect: touched
`
	tests := []struct {
		name   string
		config string
		set    changeset.Set
		exists func(string) (bool, error) // nil: Lstat over a temp dir prepared by setup
		setup  func(t *testing.T, cwd string)

		wantErr  string
		wantExit int
		inst     []inst
		aside    []engine.SetAside
		dropped  []string
	}{
		{
			name: "clean check, git", config: srcGo,
			set: gitSet(modified("src/ a.go"), nil), exists: diskSet("src/ a.go"),
			wantErr: cleanError, wantExit: 3,
		},
		{
			name: "clean check, paths", config: srcGo,
			set: plainSet("src/ a.go"), exists: diskSet("src/ a.go"),
			wantErr: cleanError, wantExit: 2,
		},
		{
			// The brief's exclude "src/ *" is not a legal glob (a segment may
			// not start with a blank), so "src/?a.go" covers the same path.
			name:   "clean check, excluded",
			config: "version: 3\nrules:\n  r:\n    match: \"src/*.go\"\n    exclude: [\"src/?a.go\"]\n    related: \"{dir}/README.md\"\n    expect: touched\n",
			set:    gitSet(modified("src/ a.go"), nil), exists: diskSet("src/ a.go"),
		},
		{
			name: "clean before rule 9", config: r9Config,
			set: plainSet("internal/ x_handler.go"), exists: diskSet("internal/ x_handler.go"),
			wantErr:  `rule "go-test": match: "internal/ x_handler.go" is selected as a source but is not a clean path (segment " x_handler.go" has leading or trailing whitespace); rename the file, or exclude it from that rule`,
			wantExit: 2,
		},
		{
			name: "rule order", config: ruleOrderConfig,
			set: gitSet(modified("src/..x.go", "zz/order_handler.go"), nil), exists: diskSet(),
			wantErr: ruleOrderError, wantExit: 2,
		},
		{
			name: "path order within a rule", config: r11Config,
			set: gitSet(modified("src/.x.go", "src/..x.go"), nil), exists: diskSet(),
			wantErr:  `invalid config: kyn.config.yaml:5:5: rule "r": related "{n}/{n}/x.txt" resolves to "../../x.txt" for the source "src/..x.go", which is not a clean path (a segment is ".."); change match or related so that every value a capture can take resolves to a clean path`,
			wantExit: 2,
		},
		{
			name: "drop", config: srcGo,
			set: plainSet("src/gone.go"), exists: diskSet(),
			dropped: []string{"src/gone.go"},
		},
		{
			name: "drop before rule 9", config: r9Config,
			set: plainSet("internal/order_handler.go"), exists: diskSet(),
			dropped: []string{"internal/order_handler.go"},
		},
		{
			name: "drop by two rules", config: twoSrcRules,
			set: plainSet("src/gone.go"), exists: diskSet(),
			dropped: []string{"src/gone.go"},
		},
		{
			name: "no drop without a rule", config: srcGo,
			set: plainSet("docs/x.md", "src/gone.go"), exists: diskSet(),
			dropped: []string{"src/gone.go"},
		},
		{
			// Ruling R18: the drop step names a source as a source.
			name: "source path leaves cwd, paths", config: srcGo,
			set: plainSet("src/a.go"), setup: linkSrcOutside,
			wantErr: `source path "src/a.go" leaves --cwd through a symbolic link`, wantExit: 3,
		},
		{
			name: "related path leaves cwd, git", config: srcGo,
			set: gitSet(modified("src/a.go"), nil), setup: linkSrcOutside,
			wantErr: `related path "src/README.md" leaves --cwd through a symbolic link`, wantExit: 3,
		},
		{
			name: "no drop in git mode", config: srcGo,
			set: gitSet(modified("src/a.go"), nil), exists: diskSet(),
			inst: []inst{{"r", "src", "src/README.md", engine.StateMissing, false, modified("src/a.go")}},
		},
		{
			name: "set aside needs a match glob", config: oneRule("{dir}/{name}_test.go", "internal/**/{name}.go"),
			set: gitSet(modified("docs/a_test.go"), nil), exists: diskSet(),
		},
		{
			name:   "set aside before exclude",
			config: "version: 3\nrules:\n  r:\n    match: \"**/{name}.go\"\n    exclude: [\"**/*_test.go\"]\n    related: \"{dir}/{name}_test.go\"\n    expect: touched\n",
			set:    gitSet(modified("a_test.go"), nil), exists: diskSet(),
			aside: []engine.SetAside{{RuleID: "r", Path: "a_test.go", Template: "{dir}/{name}_test.go"}},
		},
		{
			name: "state removed wins over disk", config: stateConfig,
			set: gitSet(modified("src/x.go"), []string{"a.txt"}), exists: diskSet("src/x.go", "a.txt"),
			inst: []inst{{"r", "(all)", "a.txt", engine.StateRemoved, false, modified("src/x.go")}},
		},
		{
			name: "state exists", config: stateConfig,
			set: gitSet(modified("src/x.go"), nil), exists: diskSet("a.txt"),
			inst: []inst{{"r", "(all)", "a.txt", engine.StateExists, false, modified("src/x.go")}},
		},
		{
			name: "state missing", config: stateConfig,
			set: gitSet(modified("src/x.go"), nil), exists: diskSet(),
			inst: []inst{{"r", "(all)", "a.txt", engine.StateMissing, false, modified("src/x.go")}},
		},
		{
			name: "state touched", config: stateConfig,
			set: gitSet(modified("a.txt", "src/x.go"), nil), exists: diskSet("a.txt", "src/x.go"),
			inst: []inst{{"r", "(all)", "a.txt", engine.StateExists, true, modified("src/x.go")}},
		},
		{
			name: "state of a directory", config: stateConfig,
			set: gitSet(modified("src/x.go"), nil),
			setup: func(t *testing.T, cwd string) {
				if err := os.MkdirAll(filepath.Join(cwd, "a.txt", "inner"), 0o700); err != nil {
					t.Fatalf("mkdir: %v", err)
				}
			},
			inst: []inst{{"r", "(all)", "a.txt", engine.StateExists, false, modified("src/x.go")}},
		},
		{
			name: "several sources, sorted by rule then name",
			config: `version: 3
rules:
  x:
    match: "**/{name}.go"
    related: "docs/{name}.md"
    expect: touched
  w:
    match: "**/*.go"
    related: "{dir}/README.md"
    expect: touched
`,
			set: gitSet([]changeset.Change{
				{Path: "a/z.go", Status: changeset.Renamed},
				{Path: "d/b.go", Status: changeset.Added},
				{Path: "d/a.go", Status: changeset.Modified},
			}, nil),
			exists: diskSet("docs/b.md"),
			inst: []inst{
				{"w", "a", "a/README.md", engine.StateMissing, false, []changeset.Change{{Path: "a/z.go", Status: changeset.Renamed}}},
				{"w", "d", "d/README.md", engine.StateMissing, false, []changeset.Change{
					{Path: "d/a.go", Status: changeset.Modified}, {Path: "d/b.go", Status: changeset.Added},
				}},
				{"x", "a", "docs/a.md", engine.StateMissing, false, []changeset.Change{{Path: "d/a.go", Status: changeset.Modified}}},
				{"x", "b", "docs/b.md", engine.StateExists, false, []changeset.Change{{Path: "d/b.go", Status: changeset.Added}}},
				{"x", "z", "docs/z.md", engine.StateMissing, false, []changeset.Change{{Path: "a/z.go", Status: changeset.Renamed}}},
			},
		},
		{
			name: "cross-rule roles",
			config: `version: 3
rules:
  go-test:
    match: "**/{name}.go"
    related: "{dir}/{name}_test.go"
    expect: touched
  test-source:
    match: "**/{name}_test.go"
    related: "{dir}/{name}.go"
    expect: exists
    excludeRelated: false
`,
			set: gitSet(modified("a.go", "a_test.go"), nil), exists: diskSet("a.go", "a_test.go"),
			inst: []inst{
				{"go-test", "a", "a_test.go", engine.StateExists, true, modified("a.go")},
				{"test-source", "a", "a.go", engine.StateExists, true, modified("a_test.go")},
			},
			aside: []engine.SetAside{{RuleID: "go-test", Path: "a_test.go", Template: "{dir}/{name}_test.go"}},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cwd := t.TempDir()
			if tc.setup != nil {
				tc.setup(t, cwd)
			}
			res, err := engine.Resolve(parse(t, tc.config), tc.set, engine.Options{Cwd: cwd, Exists: tc.exists})
			if tc.wantErr != "" {
				if err == nil || err.Error() != tc.wantErr {
					t.Fatalf("error = %v, want\n%s", err, tc.wantErr)
				}
				if got := engine.ExitCode(err); got != tc.wantExit {
					t.Errorf("exit = %d, want %d", got, tc.wantExit)
				}
				return
			}
			if err != nil {
				t.Fatalf("Resolve: %v", err)
			}
			if res.Instances == nil || res.SetAside == nil || res.Set.Dropped == nil || res.Set.Touched == nil || res.Set.Removed == nil {
				t.Errorf("nil list in %+v", res)
			}
			want := tc.inst
			if want == nil {
				want = []inst{}
			}
			if got := summarize(res); !reflect.DeepEqual(got, want) {
				t.Errorf("instances =\n%+v\nwant\n%+v", got, want)
			}
			aside := tc.aside
			if aside == nil {
				aside = []engine.SetAside{}
			}
			if !reflect.DeepEqual(res.SetAside, aside) {
				t.Errorf("SetAside = %+v, want %+v", res.SetAside, aside)
			}
			dropped := tc.dropped
			if dropped == nil {
				dropped = []string{}
			}
			if !reflect.DeepEqual(res.Set.Dropped, dropped) {
				t.Errorf("Dropped = %q, want %q", res.Set.Dropped, dropped)
			}
		})
	}
}

// TestResolveRuleOrderStable: thirty identical runs report the same error.
func TestResolveRuleOrderStable(t *testing.T) {
	p := parse(t, ruleOrderConfig)
	set := gitSet(modified("src/..x.go", "zz/order_handler.go"), nil)
	for i := 0; i < 30; i++ {
		_, err := engine.Resolve(p, set, engine.Options{Cwd: t.TempDir(), Exists: diskSet()})
		if err == nil || err.Error() != ruleOrderError {
			t.Fatalf("run %d: error = %v, want\n%s", i, err, ruleOrderError)
		}
	}
}

// TestResolveReadsEachRelatedOnce: each distinct related path is read once.
func TestResolveReadsEachRelatedOnce(t *testing.T) {
	config := `version: 3
rules:
  a:
    match: "src/*.go"
    related: "CHANGELOG.md"
    expect: touched
  b:
    match: "src/*.go"
    related: "CHANGELOG.md"
    expect: touched
`
	calls := map[string]int{}
	exists := func(rel string) (bool, error) {
		calls[rel]++
		return false, nil
	}
	if _, err := engine.Resolve(parse(t, config), gitSet(modified("src/a.go", "src/b.go"), nil), engine.Options{Cwd: t.TempDir(), Exists: exists}); err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if !reflect.DeepEqual(calls, map[string]int{"CHANGELOG.md": 1}) {
		t.Errorf("presence calls = %v, want CHANGELOG.md once", calls)
	}
}

func TestPreviewScenario(t *testing.T) {
	p, set, exists := scenarioSet(t)
	res, err := engine.Resolve(p, set, engine.Options{Cwd: t.TempDir(), Exists: exists})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	pv := engine.NewPreview(res, engine.Options{})
	if pv.Mode != changeset.ModeGit || !pv.RemovalInfo {
		t.Errorf("mode = %q, removalInfo = %v, want git, true", pv.Mode, pv.RemovalInfo)
	}
	check := func(field string, got, want []string) {
		t.Helper()
		if got == nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %#v, want %#v", field, got, want)
		}
	}
	check("ChangedFiles", pv.ChangedFiles, []string{"internal/orders/order_handler.go", "internal/orders/refund_handler_test.go", "src/ui/button.component.ts"})
	check("RemovedFiles", pv.RemovedFiles, []string{"internal/orders/order_handler_test.go"})
	check("DroppedFiles", pv.DroppedFiles, []string{})
	if pv.MatchedInstances != 2 || pv.Exit != 0 {
		t.Errorf("matchedInstances = %d, exit = %d, want 2, 0", pv.MatchedInstances, pv.Exit)
	}

	type rule struct {
		id      string
		aside   []string
		insts   int
		name    string
		sources []string
		related string
		state   engine.State
	}
	want := []rule{
		{id: "changelog", aside: []string{}},
		{id: "go-test", aside: []string{"internal/orders/refund_handler_test.go"}, insts: 1,
			name: "internal/orders/order_handler", sources: []string{"internal/orders/order_handler.go"},
			related: "internal/orders/order_handler_test.go", state: engine.StateRemoved},
		{id: "story-sync", aside: []string{}, insts: 1,
			name: "src/ui/button", sources: []string{"src/ui/button.component.ts"},
			related: "src/ui/button.stories.ts", state: engine.StateMissing},
	}
	if len(pv.Rules) != len(want) {
		t.Fatalf("rules = %+v, want %d", pv.Rules, len(want))
	}
	for i, w := range want {
		r := pv.Rules[i]
		if r.RuleID != w.id || len(r.Instances) != w.insts || r.Instances == nil {
			t.Errorf("rule %d = %s with %d instances, want %s with %d", i, r.RuleID, len(r.Instances), w.id, w.insts)
			continue
		}
		check(w.id+" SetAside", r.SetAside, w.aside)
		if w.insts == 0 {
			continue
		}
		in := r.Instances[0]
		var srcs []string
		for _, s := range in.Sources {
			srcs = append(srcs, s.Path)
		}
		if in.Name != w.name || !reflect.DeepEqual(srcs, w.sources) || in.Related != w.related || in.State != w.state || in.Touched {
			t.Errorf("%s instance = %+v, want %s %v -> %s (%s)", w.id, in, w.name, w.sources, w.related, w.state)
		}
	}

	res, err = engine.Resolve(p, plainSet("README.md"), engine.Options{Cwd: t.TempDir(), Exists: diskSet("README.md")})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	pv = engine.NewPreview(res, engine.Options{FailOnEmpty: true})
	if pv.MatchedInstances != 0 || pv.Exit != 1 {
		t.Errorf("empty: matchedInstances = %d, exit = %d, want 0, 1", pv.MatchedInstances, pv.Exit)
	}
	if len(pv.Rules) != 3 {
		t.Errorf("empty: %d rules, want every rule listed", len(pv.Rules))
	}
}
