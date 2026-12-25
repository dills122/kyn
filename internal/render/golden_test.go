package render

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"testing"

	"github.com/dills122/kyn/internal/changeset"
	"github.com/dills122/kyn/internal/conformance"
	"github.com/dills122/kyn/internal/engine"
	"github.com/dills122/kyn/internal/policy"
	"gopkg.in/yaml.v3"
)

// goldenOpt is what a golden's Args select.
type goldenOpt struct {
	Command     string   // "check" or "explain"
	Config      string   // -c / --config
	Format      string   // --format; "" means text
	ShowPasses  bool     // --show-passes
	DryRun      bool     // --dry-run-resolve
	FailOnEmpty bool     // --fail-on-empty
	Files       []string // --files, split on commas; nil means the git scenario
}

// goldenOpts reads a golden's Args (the subcommand first, then its flags).
func goldenOpts(args []string) (goldenOpt, error) {
	if len(args) == 0 {
		return goldenOpt{}, fmt.Errorf("empty args")
	}
	opt := goldenOpt{Command: args[0]}
	if opt.Command != "check" && opt.Command != "explain" {
		return goldenOpt{}, fmt.Errorf("unknown subcommand %q", opt.Command)
	}
	for i := 1; i < len(args); i++ {
		a := args[i]
		value := func() (string, error) {
			if i+1 >= len(args) {
				return "", fmt.Errorf("%s needs a value", a)
			}
			i++
			return args[i], nil
		}
		var err error
		switch a {
		case "-c", "--config":
			opt.Config, err = value()
		case "--base", "--head":
			_, err = value() // the git scenario is fixed by scenario.yaml
		case "--format":
			opt.Format, err = value()
		case "--files":
			var v string
			v, err = value()
			opt.Files = strings.Split(v, ",")
		case "--show-passes":
			opt.ShowPasses = true
		case "--dry-run-resolve":
			opt.DryRun = true
		case "--fail-on-empty":
			opt.FailOnEmpty = true
		default:
			return goldenOpt{}, fmt.Errorf("unknown argument %q", a)
		}
		if err != nil {
			return goldenOpt{}, err
		}
	}
	return opt, nil
}

// scenarioRun builds the 03 §8 scenario (or, with opt.Files, the plain
// empty-run set over the same policy), resolves it and returns both the
// evaluated run and the preview. explain evaluates with FailOnEmpty false
// (Decision 7).
func scenarioRun(t *testing.T, opt goldenOpt) (*engine.Run, *engine.Preview) {
	t.Helper()
	p, set, exists := scenarioSet(t)
	if opt.Files != nil {
		set, exists = plainSet(opt.Files...), diskSet(opt.Files...)
	}
	eo := engine.Options{Exists: exists, FailOnEmpty: opt.FailOnEmpty && opt.Command == "check"}
	res, err := engine.Resolve(p, set, eo)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	return engine.Evaluate(res, eo), engine.NewPreview(res, eo)
}

// errNoRenderer is dispatch's error for an argument combination no renderer
// writes.
var errNoRenderer = errors.New("no renderer")

// render writes the output the arguments select and returns it with the
// exit the command would have: Run.Exit for check, Preview.Exit for the
// preview, 0 for explain.
func render(t *testing.T, args []string) (out []byte, exit int) {
	t.Helper()
	opt, err := goldenOpts(args)
	if err != nil {
		t.Fatalf("goldenOpts(%q): %v", args, err)
	}
	run, pv := scenarioRun(t, opt)
	var buf bytes.Buffer
	exit, err = dispatch(&buf, opt, run, pv)
	if err != nil {
		t.Fatalf("render %q: %v", args, err)
	}
	return buf.Bytes(), exit
}

// dispatch writes the rendering opt selects and returns the command's exit.
// An argument combination no renderer writes gives errNoRenderer.
func dispatch(w io.Writer, opt goldenOpt, run *engine.Run, pv *engine.Preview) (exit int, err error) {
	text := opt.Format == "" || opt.Format == "text"
	switch {
	case opt.Command == "explain" && text && !opt.DryRun:
		return 0, ExplainText(w, run)
	case opt.Command == "check" && opt.DryRun && text:
		return pv.Exit, PreviewText(w, pv, false)
	case opt.Command == "check" && !opt.DryRun && text:
		return run.Exit, CheckText(w, run, opt.ShowPasses)
	case opt.Command == "explain" && opt.Format == "json" && !opt.DryRun:
		return 0, ExplainJSON(w, run)
	case opt.Command == "check" && opt.DryRun && opt.Format == "json":
		return pv.Exit, PreviewJSON(w, pv)
	case opt.Command == "check" && !opt.DryRun && opt.Format == "json":
		return run.Exit, CheckJSON(w, run, false)
	case opt.Command == "check" && !opt.DryRun && opt.Format == "sarif":
		return run.Exit, SARIF(w, run)
	case opt.Command == "check" && !opt.DryRun && opt.Format == "rdjson":
		return run.Exit, RDJSON(w, run)
	case opt.Command == "check" && !opt.DryRun && opt.Format == "checkstyle":
		return run.Exit, Checkstyle(w, run, opt.Config)
	}
	return 0, fmt.Errorf("%w for %+v", errNoRenderer, opt)
}

// goldens returns the named renderings from Renderings() and Empty(),
// failing when one is missing.
func goldens(t *testing.T, names ...string) []conformance.Rendering {
	t.Helper()
	all := map[string]conformance.Rendering{}
	for _, g := range append(conformance.Renderings(), conformance.Empty()...) {
		all[g.Name] = g
	}
	var out []conformance.Rendering
	for _, n := range names {
		g, ok := all[n]
		if !ok {
			t.Fatalf("golden %q not found", n)
		}
		out = append(out, g)
	}
	return out
}

// checkGolden renders g's args and compares stdout byte for byte and the
// exit, printing a line diff on mismatch.
func checkGolden(t *testing.T, g conformance.Rendering) {
	t.Helper()
	out, exit := render(t, g.Args)
	if !bytes.Equal(out, g.Stdout) {
		t.Errorf("%s: stdout differs from the golden (- golden, + got):\n%s", g.Name, lineDiff(string(g.Stdout), string(out)))
	}
	if exit != g.Exit {
		t.Errorf("%s: exit = %d, want %d", g.Name, exit, g.Exit)
	}
}

// lineDiff is a longest-common-subsequence line diff of want and got: common
// lines prefixed "  ", lines only in want "- ", lines only in got "+ ". A
// missing trailing newline is shown as its own marker line.
func lineDiff(want, got string) string {
	split := func(s string) []string {
		lines := strings.SplitAfter(s, "\n")
		if lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}
		for i, l := range lines {
			if strings.HasSuffix(l, "\n") {
				lines[i] = strings.TrimSuffix(l, "\n")
			} else {
				lines[i] = l + "\\ (no newline at end)"
			}
		}
		return lines
	}
	a, b := split(want), split(got)
	lcs := make([][]int, len(a)+1)
	for i := range lcs {
		lcs[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}
	var sb strings.Builder
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		switch {
		case i < len(a) && j < len(b) && a[i] == b[j]:
			sb.WriteString("  " + a[i] + "\n")
			i, j = i+1, j+1
		case j < len(b) && (i == len(a) || lcs[i][j+1] >= lcs[i+1][j]):
			sb.WriteString("+ " + b[j] + "\n")
			j++
		default:
			sb.WriteString("- " + a[i] + "\n")
			i++
		}
	}
	return sb.String()
}

// The helpers below copy internal/engine/fixture_test.go: render tests
// cannot import engine test files.

// configPath is the file name parse gives the policy.
const configPath = "kyn.config.yaml"

// parse loads a config, failing the test on any error.
func parse(t *testing.T, src string) *policy.Policy {
	t.Helper()
	p, err := policy.Parse(configPath, []byte(src))
	if err != nil {
		t.Fatalf("parse: %v\n%s", err, src)
	}
	return p
}

// diskSet is a presence function over a fixed set of paths.
func diskSet(paths ...string) func(string) (bool, error) {
	on := append([]string(nil), paths...)
	sort.Strings(on)
	return func(rel string) (bool, error) {
		i := sort.SearchStrings(on, rel)
		return i < len(on) && on[i] == rel, nil
	}
}

// gitSet is a git-mode change set; it sorts both lists.
func gitSet(touched []changeset.Change, removed []string) changeset.Set {
	t := append([]changeset.Change(nil), touched...)
	sort.Slice(t, func(i, j int) bool { return t[i].Path < t[j].Path })
	r := append([]string(nil), removed...)
	sort.Strings(r)
	return changeset.Set{Mode: changeset.ModeGit, RemovalInfo: true, Touched: t, Removed: r}
}

// plainSet is a plain-path change set: every path modified, nothing removed.
func plainSet(paths ...string) changeset.Set {
	ps := append([]string(nil), paths...)
	sort.Strings(ps)
	s := changeset.Set{Mode: changeset.ModePaths}
	for _, p := range ps {
		s.Touched = append(s.Touched, changeset.Change{Path: p, Status: changeset.Modified})
	}
	return s
}

// scenarioSet builds the 03 §8 scenario from conformance.Scenario(): its
// policy, a git-mode change set (every modify op touched as modified, every
// delete op removed) and a presence function over base minus the deletes. The
// absent path is not on disk.
func scenarioSet(t *testing.T) (*policy.Policy, changeset.Set, func(string) (bool, error)) {
	t.Helper()
	raw := conformance.Scenario()
	if raw == nil {
		t.Fatal("conformance.Scenario() is nil")
	}
	var sc struct {
		Config string   `yaml:"config"`
		Base   []string `yaml:"base"`
		Head   []struct {
			Op   string `yaml:"op"`
			Path string `yaml:"path"`
		} `yaml:"head"`
		Absent string `yaml:"absent"`
	}
	if err := yaml.Unmarshal(raw, &sc); err != nil {
		t.Fatalf("scenario.yaml: %v", err)
	}
	var touched []changeset.Change
	var removed []string
	deleted := map[string]bool{}
	for _, op := range sc.Head {
		switch op.Op {
		case "modify":
			touched = append(touched, changeset.Change{Path: op.Path, Status: changeset.Modified})
		case "delete":
			removed = append(removed, op.Path)
			deleted[op.Path] = true
		default:
			t.Fatalf("scenario.yaml: unknown op %q", op.Op)
		}
	}
	var disk []string
	for _, p := range sc.Base {
		if !deleted[p] && p != sc.Absent {
			disk = append(disk, p)
		}
	}
	return parse(t, sc.Config), gitSet(touched, removed), diskSet(disk...)
}

// TestEveryGoldenCovered checks that every Renderings() and Empty() entry
// dispatches to a renderer, and that an argument combination no renderer
// writes is refused rather than silently rendered.
func TestEveryGoldenCovered(t *testing.T) {
	renderings, empty := conformance.Renderings(), conformance.Empty()
	if len(renderings) != 10 {
		t.Errorf("Renderings() has %d entries, want 10", len(renderings))
	}
	if len(empty) != 5 {
		t.Errorf("Empty() has %d entries, want 5", len(empty))
	}
	for _, g := range append(renderings, empty...) {
		opt, err := goldenOpts(g.Args)
		if err != nil {
			t.Errorf("%s: goldenOpts(%q): %v", g.Name, g.Args, err)
			continue
		}
		run, pv := scenarioRun(t, opt)
		if _, err := dispatch(io.Discard, opt, run, pv); err != nil {
			t.Errorf("%s: %v", g.Name, err)
		}
	}

	for _, args := range [][]string{
		{"explain", "--format", "sarif"},
		{"explain", "--format", "rdjson"},
		{"explain", "--format", "checkstyle"},
		{"check", "--dry-run-resolve", "--format", "sarif"},
		{"check", "--dry-run-resolve", "--format", "rdjson"},
		{"check", "--dry-run-resolve", "--format", "checkstyle"},
		{"explain", "--dry-run-resolve"},
		{"check", "--format", "xml"},
	} {
		opt, err := goldenOpts(args)
		if err != nil {
			t.Fatalf("goldenOpts(%q): %v", args, err)
		}
		run, pv := scenarioRun(t, opt)
		if _, err := dispatch(io.Discard, opt, run, pv); !errors.Is(err, errNoRenderer) {
			t.Errorf("dispatch(%q) = %v, want errNoRenderer", args, err)
		}
	}
}
