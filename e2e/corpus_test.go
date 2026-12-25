package e2e

// The corpus against the binary (docs/design/v3/07-conformance.md, "Corpus")
// and the release acceptance cases of 06-cutover.md that need no container.

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/dills122/kyn/internal/conformance"
	"github.com/dills122/kyn/internal/testrepo"
)

// TestInvalidCorpusBinary runs every invalid corpus case through the binary
// (exit criterion 6).
func TestInvalidCorpusBinary(t *testing.T) {
	cases := conformance.Invalid()

	for rule := 1; rule <= 11; rule++ {
		prefix := fmt.Sprintf("r%d-", rule)
		if !slices.ContainsFunc(cases, func(c conformance.InvalidCase) bool {
			return strings.HasPrefix(c.Name, prefix)
		}) {
			t.Errorf("no corpus case for rule %d", rule)
		}
	}

	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			writeTree(t, dir, c.Disk...)
			corpusWriteFile(t, filepath.Join(dir, "kyn.config.yaml"), c.Config)

			stdout, stderr, code := runKyn(t, dir, c.Args)
			first, _, _ := strings.Cut(stderr, "\n")
			if code != c.Exit || stdout != "" || first != c.Stderr {
				t.Fatalf("exit = %d, want %d\nstdout: %q\nstderr: %q\nwant:   %q",
					code, c.Exit, stdout, first, c.Stderr)
			}
		})
	}
}

// corpusSets is rule ID -> instance name -> sources. A rule without instances
// has an empty map.
type corpusSets map[string]map[string][]string

// corpusPreview runs the preview with args and decodes it.
func corpusPreview(t *testing.T, dir string, args []string, stdin string) jsonPreview {
	t.Helper()
	args = append(args, "--dry-run-resolve", "--format", "json")
	stdout, stderr, code := runKynStdin(t, dir, args, stdin)
	if code != 0 || stderr != "" {
		t.Fatalf("preview: exit = %d, want 0\nstderr: %s\nstdout: %s", code, stderr, stdout)
	}
	var preview jsonPreview
	decode(t, stdout, &preview)
	return preview
}

// corpusSourceSets projects a preview to its source sets and the related path
// of every instance, keyed "rule instance".
func corpusSourceSets(t *testing.T, preview jsonPreview) (corpusSets, map[string]string) {
	t.Helper()
	sets := corpusSets{}
	related := map[string]string{}
	total := 0
	for _, rule := range preview.Rules {
		instances := map[string][]string{}
		for _, in := range rule.Instances {
			if _, dup := instances[in.InstanceName]; dup {
				t.Errorf("rule %s: instance %q appears twice", rule.RuleID, in.InstanceName)
			}
			instances[in.InstanceName] = in.Sources
			if in.Related != nil {
				related[rule.RuleID+" "+in.InstanceName] = *in.Related
			}
		}
		sets[rule.RuleID] = instances
		if rule.MatchedInstances != len(rule.Instances) {
			t.Errorf("rule %s: matchedInstances = %d with %d instances",
				rule.RuleID, rule.MatchedInstances, len(rule.Instances))
		}
		if len(rule.SetAside) != 0 {
			t.Errorf("rule %s: setAside = %v, want none", rule.RuleID, rule.SetAside)
		}
		total += len(rule.Instances)
	}
	if preview.MatchedInstances != total {
		t.Errorf("matchedInstances = %d, want %d", preview.MatchedInstances, total)
	}
	return sets, related
}

// corpusPresetConfig writes a preset with kyn init into its own directory and
// returns the config's absolute path.
func corpusPresetConfig(t *testing.T, preset string) string {
	t.Helper()
	dir := t.TempDir()
	stdout, stderr, code := runKyn(t, dir, []string{"init", "--preset", preset})
	if code != 0 {
		t.Fatalf("init --preset %s: exit = %d\nstderr: %s\nstdout: %s", preset, code, stderr, stdout)
	}
	return filepath.Join(dir, "kyn.config.yaml")
}

// corpusProjectConfig is the absolute path of an example project's config.
func corpusProjectConfig(t *testing.T, project string) string {
	t.Helper()
	path, err := filepath.Abs(filepath.Join("projects", project, "kyn.config.yaml"))
	if err != nil {
		t.Fatalf("resolve %s config: %v", project, err)
	}
	return path
}

// TestSourceSets pins which files each preset and example project takes as
// sources, and how they group (06, "Compatibility, by source set"). The source
// sets are read from the preview, before any result.
func TestSourceSets(t *testing.T) {
	iacFiles := []string{"terraform/net/main.tf", "terraform/net/vars.tf", "terraform/root.tf"}
	iacSets := map[string][]string{
		"terraform/net": {"terraform/net/main.tf", "terraform/net/vars.tf"},
		"terraform":     {"terraform/root.tf"},
	}
	webSets := map[string][]string{
		"src/button":  {"src/button.component.ts"},
		"src/ui/card": {"src/ui/card.component.html", "src/ui/card.component.ts"},
	}

	rows := []struct {
		name    string
		preset  string // a preset, or else
		project string
		files   []string
		want    corpusSets
		related map[string]string // checked when set
	}{
		{
			name:   "preset api",
			preset: "api",
			files: []string{
				"internal/orders/handler.go",
				"internal/orders/userhandler.go",
				"internal/orders/order_handler.go",
				"internal/orders/service.go",
				"internal/orders/order_service.go",
				"internal/orders/order.go",
				"internal/orders/handler_test.go",
			},
			want: corpusSets{
				"handler-test": {
					"internal/orders/user":   {"internal/orders/userhandler.go"},
					"internal/orders/order_": {"internal/orders/order_handler.go"},
				},
				"handler-test-bare": {"internal/orders": {"internal/orders/handler.go"}},
				"service-test":      {"internal/orders/order_": {"internal/orders/order_service.go"}},
				"service-test-bare": {"internal/orders": {"internal/orders/service.go"}},
			},
		},
		{
			name:   "preset web-ui",
			preset: "web-ui",
			files: []string{
				"src/button.component.ts",
				"src/ui/card.component.html",
				"src/ui/card.component.ts",
				"src/.component.ts",
				"src/ui/card.component.css",
			},
			want: corpusSets{"story-sync": webSets, "tests-sync": webSets},
		},
		{
			name:   "preset proto",
			preset: "proto",
			files:  []string{"proto/a/b.proto", "proto/c.proto", "proto/.proto"},
			want: corpusSets{"proto-gen": {
				"proto/a/b": {"proto/a/b.proto"},
				"proto/c":   {"proto/c.proto"},
			}},
			related: map[string]string{
				"proto-gen proto/a/b": "gen/proto/a/b.pb.go",
				"proto-gen proto/c":   "gen/proto/c.pb.go",
			},
		},
		{
			name:   "preset iac",
			preset: "iac",
			files:  iacFiles,
			want:   corpusSets{"module-readme": iacSets},
		},
		{
			name:    "project go-api",
			project: "go-api",
			files: []string{
				"internal/order/order_handler.go",
				"internal/order/order_service.go",
				"internal/_handler.go",
			},
			want: corpusSets{
				"handler-tests-sync": {"internal/order/order": {"internal/order/order_handler.go"}},
				"service-tests-sync": {"internal/order/order": {"internal/order/order_service.go"}},
			},
		},
		{
			name:    "project frontend-recipe",
			project: "frontend-recipe",
			files:   []string{"src/ui/x.component.ts", "src/.component.ts"},
			want: corpusSets{
				"story-sync":           {"src/ui/x": {"src/ui/x.component.ts"}},
				"design-review-signal": {"src/ui/x": {"src/ui/x.component.ts"}},
			},
		},
		{
			name:    "project terraform-iac",
			project: "terraform-iac",
			files:   iacFiles,
			want:    corpusSets{"terraform-docs-sync": iacSets},
		},
	}

	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			var config string
			if row.preset != "" {
				config = corpusPresetConfig(t, row.preset)
			} else {
				config = corpusProjectConfig(t, row.project)
			}
			dir := t.TempDir()
			writeTree(t, dir, row.files...)

			preview := corpusPreview(t, dir,
				[]string{"check", "-c", config, "--files-from", "-"},
				strings.Join(row.files, "\n")+"\n")

			// Every candidate was read, so a missing source is the rule's doing.
			wantChanged := slices.Clone(row.files)
			slices.Sort(wantChanged)
			if !slices.Equal(preview.ChangedFiles, wantChanged) || len(preview.DroppedFiles) != 0 {
				t.Fatalf("changedFiles = %v, droppedFiles = %v; want %v and none",
					preview.ChangedFiles, preview.DroppedFiles, wantChanged)
			}

			sets, related := corpusSourceSets(t, preview)
			if !reflect.DeepEqual(sets, row.want) {
				t.Errorf("source sets\n got: %v\nwant: %v", sets, row.want)
			}
			if row.related != nil && !reflect.DeepEqual(related, row.related) {
				t.Errorf("related paths\n got: %v\nwant: %v", related, row.related)
			}
		})
	}
}

// corpusWriteFile writes one file whose content matters.
func corpusWriteFile(t *testing.T, path string, content []byte) {
	t.Helper()
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// firstRun is one preset in a repository holding one source and its related
// file.
type firstRun struct {
	preset   string
	source   string
	related  string
	rule     string // the rule that fails when only the source changes
	instance string
	severity string
	// preview is every rule of the preset with its instances' related paths
	// and states; a rule with no instance has an empty map.
	preview map[string]map[string][2]string
	skipped int // results when no related file exists
}

var firstRuns = []firstRun{
	{
		preset: "web-ui", source: "src/button.component.ts", related: "src/button.stories.ts",
		rule: "story-sync", instance: "src/button", severity: "error",
		preview: map[string]map[string][2]string{
			"story-sync": {"src/button": {"src/button.stories.ts", "exists"}},
			"tests-sync": {"src/button": {"src/button.spec.ts", "missing"}},
		},
		skipped: 2,
	},
	{
		preset: "api", source: "internal/orders/order_handler.go", related: "internal/orders/order_handler_test.go",
		rule: "handler-test", instance: "internal/orders/order_", severity: "error",
		preview: map[string]map[string][2]string{
			"handler-test":      {"internal/orders/order_": {"internal/orders/order_handler_test.go", "exists"}},
			"handler-test-bare": {},
			"service-test":      {},
			"service-test-bare": {},
		},
		skipped: 1,
	},
	{
		preset: "proto", source: "proto/a/b.proto", related: "gen/proto/a/b.pb.go",
		rule: "proto-gen", instance: "proto/a/b", severity: "error",
		preview: map[string]map[string][2]string{
			"proto-gen": {"proto/a/b": {"gen/proto/a/b.pb.go", "exists"}},
		},
		skipped: 1,
	},
	{
		preset: "iac", source: "terraform/net/main.tf", related: "terraform/net/README.md",
		rule: "module-readme", instance: "terraform/net", severity: "warn",
		preview: map[string]map[string][2]string{
			"module-readme": {"terraform/net": {"terraform/net/README.md", "exists"}},
		},
		skipped: 1,
	},
}

// TestPresetFirstRun is release acceptance 1 (06): kyn init, preview, and the
// outcomes of a first change, all in automatic git mode.
func TestPresetFirstRun(t *testing.T) {
	// Empty means unset: origin/main and HEAD, whatever CI exports.
	t.Setenv("KYN_BASE_REF", "")
	t.Setenv("KYN_HEAD_REF", "")

	for _, p := range firstRuns {
		t.Run(p.preset, func(t *testing.T) {
			t.Run("preview", func(t *testing.T) { firstRunPreview(t, p) })

			t.Run("source only", func(t *testing.T) {
				r := firstRunRepo(t, p.preset, p.source, p.related)
				firstRunModify(r, p.source)
				r.Commit("head")
				firstRunFails(t, r, p, "exists", "not touched")
			})

			t.Run("both touched", func(t *testing.T) {
				r := firstRunRepo(t, p.preset, p.source, p.related)
				firstRunModify(r, p.source)
				firstRunModify(r, p.related)
				r.Commit("head")
				out := firstRunCheck(t, r, 0, "PASS")
				if strings.Contains(out, "Instance:") {
					t.Errorf("a passing run lists a result:\n%s", out)
				}
			})

			t.Run("related deleted", func(t *testing.T) {
				r := firstRunRepo(t, p.preset, p.source, p.related)
				firstRunModify(r, p.source)
				r.Remove(p.related)
				r.Commit("head")
				firstRunFails(t, r, p, "removed", "removed by this change")
			})

			t.Run("no related file", func(t *testing.T) {
				r := firstRunRepo(t, p.preset, p.source)
				firstRunModify(r, p.source)
				r.Commit("head")
				firstRunCheck(t, r, 0, fmt.Sprintf("PASS (nothing evaluated: %d skipped)", p.skipped))
			})
		})
	}
}

// firstRunRepo runs kyn init in a repository holding files, then commits it all
// as origin/main.
func firstRunRepo(t *testing.T, preset string, files ...string) *testrepo.Repo {
	t.Helper()
	r := testrepo.New(t)
	for _, f := range files {
		r.Write(f, f+" base\n")
	}
	stdout, stderr, code := runKyn(t, r.Dir(), []string{"init", "--preset", preset})
	if code != 0 {
		t.Fatalf("init --preset %s: exit = %d\nstderr: %s\nstdout: %s", preset, code, stderr, stdout)
	}
	r.Ref("refs/remotes/origin/main", r.Commit("base"))
	return r
}

func firstRunModify(r *testrepo.Repo, path string) {
	r.Write(path, path+" head\n")
}

// firstRunCheck runs check with extra flags and requires its exit and headline.
func firstRunCheck(t *testing.T, r *testrepo.Repo, wantExit int, headline string, flags ...string) string {
	t.Helper()
	args := append([]string{"check"}, flags...)
	stdout, stderr, code := runKyn(t, r.Dir(), args)
	first, _, _ := strings.Cut(stdout, "\n")
	if code != wantExit || stderr != "" || first != headline {
		t.Fatalf("%v: exit = %d, want %d; headline = %q, want %q\nstderr: %s\nstdout: %s",
			args, code, wantExit, first, headline, stderr, stdout)
	}
	return stdout
}

// firstRunFails requires the preset's one failing result. An advisory rule
// blocks only under --fail-on warn.
func firstRunFails(t *testing.T, r *testrepo.Repo, p firstRun, state, reason string) {
	t.Helper()
	block := "Instance: " + p.rule + " " + p.instance + "\n" +
		"  Status:   fail (severity: " + p.severity + ")\n" +
		"  Source:   " + p.source + "\n" +
		"  Related:  " + p.related + " (" + state + ")\n" +
		"  Expected: touched\n" +
		"  Reason:   " + reason + "\n"

	require := func(out string) {
		t.Helper()
		// The one Instance: block: a second rule must not fail beside it.
		if !strings.Contains(out, block) || strings.Count(out, "Instance:") != 1 {
			t.Errorf("want exactly the block\n%s\n--- stdout ---\n%s", block, out)
		}
	}
	if p.severity == "warn" {
		require(firstRunCheck(t, r, 0, "NON-BLOCKING"))
		require(firstRunCheck(t, r, 1, "FAIL", "--fail-on", "warn"))
		return
	}
	require(firstRunCheck(t, r, 1, "FAIL"))
}

// firstRunPreview requires one instance for each rule that matches the source.
func firstRunPreview(t *testing.T, p firstRun) {
	r := firstRunRepo(t, p.preset, p.source, p.related)
	firstRunModify(r, p.source)
	r.Commit("head")

	preview := corpusPreview(t, r.Dir(), []string{"check"}, "")
	if preview.InputMode != "git" || !slices.Equal(preview.ChangedFiles, []string{p.source}) {
		t.Errorf("inputMode = %q, changedFiles = %v; want git, [%s]",
			preview.InputMode, preview.ChangedFiles, p.source)
	}
	got := map[string]map[string][2]string{}
	for _, rule := range preview.Rules {
		instances := map[string][2]string{}
		for _, in := range rule.Instances {
			if !slices.Equal(in.Sources, []string{p.source}) {
				t.Errorf("rule %s: sources = %v, want [%s]", rule.RuleID, in.Sources, p.source)
			}
			if in.Related == nil || in.RelatedState == nil {
				t.Fatalf("rule %s: instance %q has no related path or state", rule.RuleID, in.InstanceName)
			}
			instances[in.InstanceName] = [2]string{*in.Related, *in.RelatedState}
		}
		got[rule.RuleID] = instances
	}
	if !reflect.DeepEqual(got, p.preview) {
		t.Errorf("preview\n got: %v\nwant: %v", got, p.preview)
	}
}

// TestNaturalAndReverseRules is release acceptance 6 (06).
func TestNaturalAndReverseRules(t *testing.T) {
	t.Run("natural", naturalRules)
	t.Run("reverse", reverseRule)
}

// The natural Go and TypeScript rules, each with no exclude.
func naturalRules(t *testing.T) {
	const config = `version: 3
rules:
  go-test:
    match: "**/{name}.go"
    related: "{dir}/{name}_test.go"
    expect: touched
  ts-spec:
    match: "src/**/{name}.ts"
    related: "{dir}/{name}.spec.ts"
    expect: touched
`
	rows := []struct {
		rule, other, instance, source, test string
	}{
		{"go-test", "ts-spec", "pkg/order", "pkg/order.go", "pkg/order_test.go"},
		{"ts-spec", "go-test", "src/ui/button", "src/ui/button.ts", "src/ui/button.spec.ts"},
	}

	for _, row := range rows {
		t.Run(row.rule, func(t *testing.T) {
			cfg := writeConfig(t, config)
			run := func(t *testing.T, changed []string, wantExit int) (jsonReport, string) {
				t.Helper()
				r := testrepo.New(t)
				r.Write(row.source, row.source+" base\n")
				r.Write(row.test, row.test+" base\n")
				base := r.Commit("base")
				for _, p := range changed {
					r.Write(p, p+" head\n")
				}
				r.Commit("head")

				args := []string{"check", "-c", cfg, "--base", base, "--head", "HEAD"}
				text, stderr, code := runKyn(t, r.Dir(), args)
				if code != wantExit || stderr != "" {
					t.Fatalf("exit = %d, want %d\nstderr: %s\nstdout: %s", code, wantExit, stderr, text)
				}
				stdout, stderr, code := runKyn(t, r.Dir(), append(args, "--format", "json"))
				if code != wantExit || stderr != "" {
					t.Fatalf("json: exit = %d, want %d\nstderr: %s\nstdout: %s", code, wantExit, stderr, stdout)
				}
				var rep jsonReport
				decode(t, stdout, &rep)
				return rep, text
			}
			requireResult := func(t *testing.T, rep jsonReport, status, reason string) {
				t.Helper()
				if len(rep.Results) != 1 {
					t.Fatalf("%d results, want 1: %+v", len(rep.Results), rep.Results)
				}
				got := rep.Results[0]
				if got.RuleID != row.rule || got.InstanceName != row.instance || got.Status != status ||
					!slices.Equal(got.Sources, []string{row.source}) || deref(got.Related) != row.test {
					t.Errorf("result = %+v, related = %v", got, deref(got.Related))
				}
				if !reflect.DeepEqual(got.Reason, optional(reason)) {
					t.Errorf("reason = %v, want %q", deref(got.Reason), reason)
				}
				if !slices.Equal(rep.RulesWithoutInstances, []string{row.other}) || len(rep.SetAside) != 0 {
					t.Errorf("rulesWithoutInstances = %v, setAside = %v", rep.RulesWithoutInstances, rep.SetAside)
				}
			}

			t.Run("source only", func(t *testing.T) {
				rep, _ := run(t, []string{row.source}, 1)
				requireResult(t, rep, "fail", "not_touched")
			})
			t.Run("both", func(t *testing.T) {
				rep, _ := run(t, []string{row.source, row.test}, 0)
				// The test is set aside as a source of its own rule.
				if !reflect.DeepEqual(rep.SetAside, []jsonSetAside{{RuleID: row.rule, Path: row.test}}) {
					t.Errorf("setAside = %v", rep.SetAside)
				}
				rep.SetAside = nil
				requireResult(t, rep, "pass", "")
			})
			t.Run("test only", func(t *testing.T) {
				rep, text := run(t, []string{row.test}, 0)
				if len(rep.Results) != 0 {
					t.Errorf("results = %+v, want none", rep.Results)
				}
				if !reflect.DeepEqual(rep.SetAside, []jsonSetAside{{RuleID: row.rule, Path: row.test}}) {
					t.Errorf("setAside = %v", rep.SetAside)
				}
				if !strings.HasPrefix(text, "PASS (nothing matched)\n") ||
					!strings.Contains(text, "\nSet aside: "+row.rule+" "+row.test+"\n") ||
					strings.Contains(text, "Instance:") {
					t.Errorf("text:\n%s", text)
				}
			})
		})
	}
}

// The reverse rule needs excludeRelated: false, because every path its glob
// selects has the shape of its related path.
func reverseRule(t *testing.T) {
	const config = `version: 3
rules:
  notes-index:
    match: "docs/*.md"
    related: "docs/index.txt"
    expect: exists
  test-has-source:
    match: "**/{name}_test.go"
    related: "{dir}/{name}.go"
    expect: exists
`
	dir := t.TempDir()
	writeTree(t, dir, "src/a_test.go", "docs/guide.md", "docs/index.txt")
	args := []string{"check", "--files", "src/a_test.go,docs/guide.md", "-c"}

	t.Run("without the opt-out", func(t *testing.T) {
		stdout, stderr, code := runKyn(t, dir, append(args, writeConfig(t, config)))
		first, _, _ := strings.Cut(stderr, "\n")
		if code != 2 || stdout != "" ||
			!strings.HasPrefix(first, "invalid config: ") ||
			!strings.Contains(first, `rule "test-has-source": `) ||
			!strings.HasSuffix(first, "set excludeRelated: false") {
			t.Fatalf("exit = %d, want 2\nstdout: %q\nstderr: %q", code, stdout, stderr)
		}
	})

	t.Run("with the opt-out", func(t *testing.T) {
		cfg := writeConfig(t, config+"    excludeRelated: false\n")
		stdout, stderr, code := runKyn(t, dir, append(args, cfg, "--show-passes"))
		if code != 1 || stderr != "" {
			t.Fatalf("exit = %d, want 1\nstderr: %s\nstdout: %s", code, stderr, stdout)
		}
		for _, want := range []string{
			"FAIL\n",
			"Instance: notes-index (all)\n  Status:   pass (severity: error)\n",
			"Instance: test-has-source src/a\n" +
				"  Status:   fail (severity: error)\n" +
				"  Source:   src/a_test.go\n" +
				"  Related:  src/a.go (missing)\n" +
				"  Expected: exists\n" +
				"  Reason:   does not exist\n" +
				"  Message:  test-has-source: src/a.go does not exist\n",
			"\nInstances: 2 evaluated, 1 passed, 1 failed, 0 info; Skipped: 0\n",
		} {
			if !strings.Contains(stdout, want) {
				t.Errorf("stdout lacks %q:\n%s", want, stdout)
			}
		}
	})
}
