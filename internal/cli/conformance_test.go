package cli

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/dills122/kyn/internal/conformance"
	"github.com/dills122/kyn/internal/testrepo"
	"gopkg.in/yaml.v3"
)

// runKyn calls run and returns the exit code and both streams.
func runKyn(t *testing.T, stdin string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = run(args, strings.NewReader(stdin), &out, &errOut)
	return code, out.String(), errOut.String()
}

// caseDir writes a corpus case's config and disk files into a fresh directory.
func caseDir(t *testing.T, config []byte, disk []string) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{"kyn.config.yaml": string(config)}
	for _, f := range disk {
		files[f] = ""
	}
	writeTree(t, dir, files)
	return dir
}

func headlineCase(t *testing.T, name string) (conformance.Headline, string) {
	t.Helper()
	for _, c := range conformance.Headlines() {
		if c.Name == name {
			return c, caseDir(t, c.Config, c.Disk)
		}
	}
	t.Fatalf("no headline case %q", name)
	return conformance.Headline{}, ""
}

// scenarioDir builds the 03 section 8 scenario from conformance.Scenario() in a
// git repository: the base commit is origin/main and the head is checked out.
func scenarioDir(t *testing.T) string {
	t.Helper()
	var sc struct {
		Config string   `yaml:"config"`
		Base   []string `yaml:"base"`
		Head   []struct {
			Op   string `yaml:"op"`
			Path string `yaml:"path"`
		} `yaml:"head"`
		Ref string `yaml:"ref"`
	}
	if err := yaml.Unmarshal(conformance.Scenario(), &sc); err != nil {
		t.Fatalf("scenario.yaml: %v", err)
	}
	r := testrepo.New(t)
	r.Write("kyn.config.yaml", sc.Config)
	for _, p := range sc.Base {
		r.Write(p, "base\n")
	}
	r.Ref(sc.Ref, r.Commit("base"))
	for _, op := range sc.Head {
		switch op.Op {
		case "modify":
			r.Write(op.Path, "head\n")
		case "delete":
			r.Remove(op.Path)
		default:
			t.Fatalf("scenario.yaml: unknown op %q", op.Op)
		}
	}
	r.Commit("head")
	return r.Dir()
}

func golden(t *testing.T, name string) conformance.Rendering {
	t.Helper()
	for _, g := range conformance.Renderings() {
		if g.Name == name {
			return g
		}
	}
	t.Fatalf("no golden %q", name)
	return conformance.Rendering{}
}

func TestRenderingGoldens(t *testing.T) {
	dir := scenarioDir(t)
	writeTree(t, dir, map[string]string{"README.md": "readme\n"})
	renderings, empty := conformance.Renderings(), conformance.Empty()
	if len(renderings) == 0 || len(empty) == 0 {
		t.Fatal("no goldens")
	}
	for _, g := range append(renderings, empty...) {
		t.Run(g.Name, func(t *testing.T) {
			code, stdout, stderr := runKyn(t, "", append(slices.Clone(g.Args), "--cwd", dir)...)
			if stdout != string(g.Stdout) {
				t.Errorf("stdout differs\nwant:\n%s\ngot:\n%s", g.Stdout, stdout)
			}
			if code != g.Exit {
				t.Errorf("exit = %d, want %d", code, g.Exit)
			}
			if stderr != "" {
				t.Errorf("stderr = %q, want empty", stderr)
			}
		})
	}
}

func TestHeadlineCorpus(t *testing.T) {
	cases := conformance.Headlines()
	if len(cases) == 0 {
		t.Fatal("no headline cases")
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			dir := caseDir(t, c.Config, c.Disk)
			args := append(slices.Clone(c.Args), "--cwd", dir)

			code, stdout, stderr := runKyn(t, "", append(slices.Clone(args), "--format", "json")...)
			var got struct {
				OK       bool   `json:"ok"`
				Headline string `json:"headline"`
			}
			if err := json.Unmarshal([]byte(stdout), &got); err != nil {
				t.Fatalf("json: %v\nstdout: %q\nstderr: %q", err, stdout, stderr)
			}
			if got.OK != c.OK || got.Headline != c.JSONHeadline || code != c.Exit {
				t.Errorf("ok = %t, headline = %q, exit = %d; want %t, %q, %d",
					got.OK, got.Headline, code, c.OK, c.JSONHeadline, c.Exit)
			}

			code, stdout, stderr = runKyn(t, "", args...)
			first, _, _ := strings.Cut(stdout, "\n")
			if first != c.TextHeadline || code != c.Exit {
				t.Errorf("first line = %q, exit = %d; want %q, %d (stderr %q)", first, code, c.TextHeadline, c.Exit, stderr)
			}
		})
	}
}

func TestInvalidCorpus(t *testing.T) {
	cases := conformance.Invalid()
	if len(cases) == 0 {
		t.Fatal("no invalid cases")
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			dir := caseDir(t, c.Config, c.Disk)
			check := append(slices.Clone(c.Args), "--cwd", dir)
			explain := slices.Clone(check)
			explain[0] = "explain"
			variants := map[string][]string{
				"check":   check,
				"explain": explain,
				"preview": append(slices.Clone(check), "--dry-run-resolve"),
			}
			for name, args := range variants {
				code, stdout, stderr := runKyn(t, "", args...)
				if code != c.Exit {
					t.Errorf("%s: exit = %d, want %d", name, code, c.Exit)
				}
				if stdout != "" {
					t.Errorf("%s: stdout = %q, want empty", name, stdout)
				}
				if first, _, _ := strings.Cut(stderr, "\n"); first != c.Stderr {
					t.Errorf("%s: stderr = %q, want %q", name, first, c.Stderr)
				}
			}
		})
	}
}

func TestSummaryOnly(t *testing.T) {
	dir := scenarioDir(t)
	base := []string{"check", "--cwd", dir, "--base", "origin/main", "--head", "HEAD", "--summary-only"}
	const text = "FAIL\n" +
		"Instances: 1 evaluated, 0 passed, 1 failed, 0 info; Skipped: 1\n" +
		"Set aside: go-test internal/orders/refund_handler_test.go\n" +
		"Without instances: changelog\n" +
		"Input: git (removal information: yes)\n"

	for name, extra := range map[string][]string{"summary": nil, "with show-passes": {"--show-passes"}} {
		code, stdout, stderr := runKyn(t, "", append(slices.Clone(base), extra...)...)
		if code != ExitRuleFailure || stdout != text || stderr != "" {
			t.Errorf("%s: exit = %d, stderr = %q, stdout:\n%s", name, code, stderr, stdout)
		}
	}

	full := string(golden(t, "check-json").Stdout)
	head, _, found := strings.Cut(full, ",\n  \"results\": [")
	if !found {
		t.Fatal("check-json golden has no results key")
	}
	code, stdout, stderr := runKyn(t, "", append(slices.Clone(base), "--format", "json")...)
	if want := head + "\n}\n"; code != ExitRuleFailure || stdout != want || stderr != "" {
		t.Errorf("json: exit = %d, stderr = %q\nwant:\n%s\ngot:\n%s", code, stderr, want, stdout)
	}
}

func TestExplainExit(t *testing.T) {
	dir := scenarioDir(t)
	code, stdout, stderr := runKyn(t, "", "explain", "--cwd", dir, "--base", "origin/main", "--head", "HEAD")
	if code != ExitOK || !strings.HasPrefix(stdout, "FAIL\n") {
		t.Errorf("scenario: exit = %d, stderr = %q, stdout:\n%s", code, stderr, stdout)
	}

	c, dir := headlineCase(t, "fail-empty-guard")
	args := slices.DeleteFunc(slices.Clone(c.Args), func(a string) bool { return a == "--fail-on-empty" })
	args[0] = "explain"
	args = append(args, "--cwd", dir)
	code, stdout, stderr = runKyn(t, "", args...)
	if first, _, _ := strings.Cut(stdout, "\n"); code != ExitOK || first != "PASS (nothing matched)" {
		t.Errorf("unguarded: exit = %d, stderr = %q, stdout:\n%s", code, stderr, stdout)
	}

	for _, flag := range []string{"--fail-on-empty", "--summary-only"} {
		code, stdout, stderr := runKyn(t, "", append(slices.Clone(args), flag)...)
		if code != ExitUsage || stdout != "" || stderr != "unknown flag: "+flag+"\n" {
			t.Errorf("%s: exit = %d, stdout = %q, stderr = %q", flag, code, stdout, stderr)
		}
	}
}
