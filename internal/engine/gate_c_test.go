package engine_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/dills122/kyn/internal/changeset"
	"github.com/dills122/kyn/internal/conformance"
	"github.com/dills122/kyn/internal/engine"
	"github.com/dills122/kyn/internal/policy"
)

// oneRule is a config with one rule "r". match is written as a YAML scalar,
// or as a flow list when it has several globs.
func oneRule(related string, match ...string) string {
	quoted := make([]string, len(match))
	for i, m := range match {
		quoted[i] = strconv.Quote(m)
	}
	m := quoted[0]
	if len(quoted) > 1 {
		m = "[" + strings.Join(quoted, ", ") + "]"
	}
	return "version: 3\nrules:\n  r:\n    match: " + m + "\n    related: " + strconv.Quote(related) + "\n    expect: touched\n"
}

func TestInstanceNames(t *testing.T) {
	type want struct {
		name, related string
		sources       []string
	}
	tests := []struct {
		row     string
		match   string
		related string
		sources []string
		want    []want // in Instances order
	}{
		{
			row: "dir and name", match: "src/**/{name}.component.ts", related: "{dir}/{name}.stories.ts",
			sources: []string{"src/ui/button.component.ts"},
			want:    []want{{"src/ui/button", "src/ui/button.stories.ts", []string{"src/ui/button.component.ts"}}},
		},
		{
			row: "dir only", match: "terraform/**/*.tf", related: "{dir}/README.md",
			sources: []string{"terraform/vpc/main.tf"},
			want:    []want{{"terraform/vpc", "terraform/vpc/README.md", []string{"terraform/vpc/main.tf"}}},
		},
		{
			row: "root dir", match: "**/package.json", related: "{dir}/package-lock.json",
			sources: []string{"package.json"},
			want:    []want{{".", "package-lock.json", []string{"package.json"}}},
		},
		{
			row: "root file with a name", match: "**/{name}.tsx", related: "{dir}/{name}.test.tsx",
			sources: []string{"page.tsx"},
			want:    []want{{"page", "page.test.tsx", []string{"page.tsx"}}},
		},
		{
			row: "empty multi-segment capture", match: "src/{**pkg}/{name}.py", related: "tests/{pkg}/test_{name}.py",
			sources: []string{"src/app.py"},
			want:    []want{{"app", "tests/test_app.py", []string{"src/app.py"}}},
		},
		{
			row: "java package", match: "src/main/java/{**pkg}/{name}.java", related: "src/test/java/{pkg}/{name}Test.java",
			sources: []string{"src/main/java/com/acme/billing/Invoice.java"},
			want: []want{{"com/acme/billing/Invoice", "src/test/java/com/acme/billing/InvoiceTest.java",
				[]string{"src/main/java/com/acme/billing/Invoice.java"}}},
		},
		{
			row: "no variables", match: "**", related: "CHANGELOG.md",
			sources: []string{"a.go", "b/c.go"},
			want:    []want{{"(all)", "CHANGELOG.md", []string{"a.go", "b/c.go"}}},
		},
		{
			// 03 §3: names sort byte-wise, and '(' (0x28) sorts before '.'
			// (0x2E), so (root) comes first. package.json is named ".", and
			// (root)/package.json "(root)".
			row: "root next to a (root) directory", match: "**/package.json", related: "{dir}/package-lock.json",
			sources: []string{"package.json", "(root)/package.json"},
			want: []want{
				{"(root)", "(root)/package-lock.json", []string{"(root)/package.json"}},
				{".", "package-lock.json", []string{"package.json"}},
			},
		},
		{
			row: "name capture of a dot", match: "{name}.component.ts", related: "stories/{name}.stories.ts",
			sources: []string{"..component.ts"},
			want:    []want{{".", "stories/..stories.ts", []string{"..component.ts"}}},
		},
	}
	for _, tc := range tests {
		t.Run(tc.row, func(t *testing.T) {
			p := parse(t, oneRule(tc.related, tc.match))
			res, err := engine.Resolve(p, gitSet(modified(tc.sources...), nil), engine.Options{Cwd: t.TempDir(), Exists: diskSet()})
			if err != nil {
				t.Fatalf("Resolve: %v", err)
			}
			var got []want
			for _, in := range res.Instances {
				var srcs []string
				for _, s := range in.Sources {
					srcs = append(srcs, s.Path)
				}
				got = append(got, want{in.Name, in.Related, srcs})
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("instances = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// resolveTimeCases returns the corpus cases of rules 9, 10 and 11, failing
// the test unless each group has at least one.
func resolveTimeCases(t *testing.T) []conformance.InvalidCase {
	t.Helper()
	groups := map[string]int{}
	var out []conformance.InvalidCase
	for _, c := range conformance.Invalid() {
		for _, g := range []string{"r9-", "r10-", "r11-"} {
			if strings.HasPrefix(c.Name, g) {
				groups[g]++
				out = append(out, c)
			}
		}
	}
	for _, g := range []string{"r9-", "r10-", "r11-"} {
		if groups[g] == 0 {
			t.Fatalf("the corpus has no %s* case", g)
		}
	}
	return out
}

// runCorpusCase builds the case's disk and change set and resolves config.
func runCorpusCase(t *testing.T, c conformance.InvalidCase, config []byte) error {
	t.Helper()
	dir := t.TempDir()
	for _, f := range c.Disk {
		full := filepath.Join(dir, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(full, nil, 0o600); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	set, err := changeset.FromSupplied(changeset.Input{Cwd: dir, Files: strings.Join(c.Files, ","), Source: "--files"})
	if err != nil {
		t.Fatalf("FromSupplied: %v", err)
	}
	p, err := policy.Parse(configPath, config)
	if err != nil {
		t.Fatalf("policy.Parse: %v", err)
	}
	res, err := engine.Resolve(p, set, engine.Options{Cwd: dir})
	if err == nil {
		t.Fatalf("Resolve succeeded with %d instances, want an error", len(res.Instances))
	}
	return err
}

func TestResolveTimeCorpus(t *testing.T) {
	for _, c := range resolveTimeCases(t) {
		t.Run(c.Name, func(t *testing.T) {
			err := runCorpusCase(t, c, c.Config)
			if err.Error() != c.Stderr {
				t.Errorf("error =\n%s\nwant\n%s", err, c.Stderr)
			}
			if got := engine.ExitCode(err); got != c.Exit {
				t.Errorf("exit = %d, want %d", got, c.Exit)
			}
		})
	}
}

// TestResolveTimeBeforeSkips: rules 9 to 11 fire where changeType (the source
// is modified) or skipIf (the related path is missing) would skip.
func TestResolveTimeBeforeSkips(t *testing.T) {
	for _, c := range resolveTimeCases(t) {
		t.Run(c.Name, func(t *testing.T) {
			config := string(c.Config)
			if !strings.HasSuffix(config, "\n") {
				t.Fatalf("config does not end in a newline")
			}
			config += "    changeType: [added]\n"
			if strings.HasPrefix(c.Name, "r9-") {
				config += "    skipIf: missing\n"
			}
			err := runCorpusCase(t, c, []byte(config))
			if err.Error() != c.Stderr {
				t.Errorf("error =\n%s\nwant\n%s", err, c.Stderr)
			}
			if got := engine.ExitCode(err); got != c.Exit {
				t.Errorf("exit = %d, want %d", got, c.Exit)
			}
		})
	}
}

func TestRule10OverlappingMatchList(t *testing.T) {
	config := "version: 3\nrules:\n  r:\n    match: [\"src/*.go\", \"lib/*.go\"]\n    related: \"src/main.go\"\n    expect: touched\n    excludeRelated: false\n"
	p := parse(t, config)
	opt := engine.Options{Cwd: t.TempDir(), Exists: diskSet("lib/a.go", "src/main.go")}

	_, err := engine.Resolve(p, plainSet("src/main.go"), opt)
	const want = `invalid config: kyn.config.yaml:5:5: rule "r": related "src/main.go" resolves to "src/main.go" for the source "src/main.go", so a file would be related to itself; exclude that path from match or change related`
	if err == nil || err.Error() != want {
		t.Fatalf("error = %v, want\n%s", err, want)
	}
	if got := engine.ExitCode(err); got != 2 {
		t.Errorf("exit = %d, want 2", got)
	}

	res, err := engine.Resolve(p, plainSet("lib/a.go"), opt)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if len(res.Instances) != 1 || res.Instances[0].Related != "src/main.go" {
		t.Fatalf("instances = %+v, want one with related src/main.go", res.Instances)
	}
}

func TestSetAsideNeverReachesRule9(t *testing.T) {
	config := "version: 3\nrules:\n  r:\n    match:\n      - \"internal/**/{name}_{handler,service}.go\"\n      - \"internal/**/{name}.go\"\n    related: \"{dir}/{name}_handler.go\"\n    expect: exists\n"
	p := parse(t, config)
	opt := engine.Options{Cwd: t.TempDir(), Exists: diskSet()}

	res, err := engine.Resolve(p, gitSet(modified("internal/order_handler.go"), nil), opt)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	wantAside := []engine.SetAside{{RuleID: "r", Path: "internal/order_handler.go", Template: "{dir}/{name}_handler.go"}}
	if !reflect.DeepEqual(res.SetAside, wantAside) {
		t.Errorf("SetAside = %+v, want %+v", res.SetAside, wantAside)
	}
	if len(res.Instances) != 0 {
		t.Errorf("instances = %+v, want none", res.Instances)
	}

	// The positive control: a path that is not related-shaped reaches rule 9.
	_, err = engine.Resolve(p, gitSet(modified("internal/order_service.go"), nil), opt)
	const want = `invalid config: kyn.config.yaml:4:5: rule "r": match: "internal/order_service.go" matches two match globs with different bindings: "internal/**/{name}_{handler,service}.go" binds name=order, "internal/**/{name}.go" binds name=order_service; make the globs not overlap`
	if err == nil || err.Error() != want {
		t.Fatalf("error = %v, want\n%s", err, want)
	}
}
