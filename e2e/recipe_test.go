package e2e

// The CI recipe of docs/design/v3/02-semantics.md section 6, read from that
// file and run against the binary (07-conformance.md, exit criterion 7).

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/dills122/kyn/internal/testrepo"
)

const (
	recipeSpec    = "../docs/design/v3/02-semantics.md"
	recipeSource  = "internal/orders/order_handler.go"
	recipeRelated = "internal/orders/order_handler_test.go"
)

// recipeBashBlocks returns the content of every fenced bash block in markdown,
// in order, without the indentation of its fence.
func recipeBashBlocks(markdown string) []string {
	var (
		blocks []string
		block  strings.Builder
		fence  string // the opening run of backticks or tildes; "" outside
		indent int
		bash   bool
	)
	for _, line := range strings.Split(normalizeGoldenText(markdown), "\n") {
		trimmed := strings.TrimLeft(line, " ")
		if fence == "" {
			if !strings.HasPrefix(trimmed, "```") && !strings.HasPrefix(trimmed, "~~~") {
				continue
			}
			info := strings.TrimLeft(trimmed, trimmed[:1])
			fence = trimmed[:len(trimmed)-len(info)]
			indent = len(line) - len(trimmed)
			words := strings.Fields(info)
			bash = len(words) > 0 && words[0] == "bash"
			block.Reset()
			continue
		}
		if rest := strings.TrimRight(trimmed, " "); strings.HasPrefix(rest, fence) && strings.Trim(rest, fence[:1]) == "" {
			if bash {
				blocks = append(blocks, block.String())
			}
			fence = ""
			continue
		}
		cut := min(indent, len(line)-len(trimmed))
		block.WriteString(line[cut:] + "\n")
	}
	return blocks
}

// recipeIsCopy reports whether a shell block is a copy of the CI recipe, exact
// or not: it pipes git's status lines into kyn check.
func recipeIsCopy(block string) bool {
	for _, part := range []string{"git", "diff", "--name-status", "kyn check"} {
		if !strings.Contains(block, part) {
			return false
		}
	}
	return true
}

// recipeCopies returns the fenced bash blocks of markdown that are copies of
// the CI recipe.
func recipeCopies(markdown string) []string {
	var copies []string
	for _, b := range recipeBashBlocks(markdown) {
		if recipeIsCopy(b) {
			copies = append(copies, b)
		}
	}
	return copies
}

// recipeHelpCopies returns the copies of the recipe in the Examples section of
// a help screen: each blank-line separated example, without its two-space
// indent and its comment lines.
func recipeHelpCopies(t *testing.T, help string) []string {
	t.Helper()
	_, after, found := strings.Cut(normalizeGoldenText(help), "\nExamples:\n")
	examples, _, ended := strings.Cut(after, "\nFlags:\n")
	if !found || !ended {
		t.Fatalf("help has no Examples section before Flags:\n%s", help)
	}
	var (
		copies []string
		block  strings.Builder
	)
	flush := func() {
		if recipeIsCopy(block.String()) {
			copies = append(copies, block.String())
		}
		block.Reset()
	}
	for _, line := range strings.Split(examples, "\n") {
		line = strings.TrimPrefix(line, "  ")
		switch {
		case strings.TrimSpace(line) == "":
			flush()
		case strings.HasPrefix(line, "#"):
		default:
			block.WriteString(line + "\n")
		}
	}
	flush()
	return copies
}

// recipeFromSpec returns the one bash block of the spec's semantics page.
func recipeFromSpec(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.FromSlash(recipeSpec))
	if err != nil {
		t.Fatalf("read the spec: %v", err)
	}
	blocks := recipeBashBlocks(string(data))
	if len(blocks) != 1 {
		t.Fatalf("%s has %d bash blocks, want exactly the recipe", recipeSpec, len(blocks))
	}
	return blocks[0]
}

// recipeGoTestConfig is the rule the recipe runs against, with any extra
// fields.
func recipeGoTestConfig(extra ...string) string {
	fields := append([]string{
		`match: "internal/**/{name}.go"`,
		`related: "{dir}/{name}_test.go"`,
		"expect: touched",
	}, extra...)
	return ruleYAML("go-test", fields...)
}

// recipeRepo has a handler and its test on main, which is origin/main, and on
// the checked-out branch feature a commit that modifies the handler and
// deletes the test.
func recipeRepo(t *testing.T, config string) *testrepo.Repo {
	t.Helper()
	r := testrepo.New(t)
	r.Write("kyn.config.yaml", config)
	writeFiles(r, "v1", recipeSource, recipeRelated)
	r.Ref("refs/remotes/origin/main", r.Commit("base"))
	r.Git("checkout", "-q", "-b", "feature")
	writeFiles(r, "v2", recipeSource)
	r.Remove(recipeRelated)
	r.Commit("head")
	return r
}

// recipeEnv is the environment the recipe runs in: kyn's directory first in
// PATH, no user or system git config, and nothing that would change how bash
// treats the script.
func recipeEnv(t *testing.T) []string {
	t.Helper()
	var env []string
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		switch {
		case strings.HasPrefix(name, "GIT_"), strings.HasPrefix(name, "BASH_FUNC_"):
		case slices.Contains([]string{"PATH", "HOME", "XDG_CONFIG_HOME", "BASH_ENV", "SHELLOPTS", "BASHOPTS"}, name):
		default:
			env = append(env, kv)
		}
	}
	home := t.TempDir()
	return append(env,
		"PATH="+filepath.Dir(kynBinary)+string(os.PathListSeparator)+os.Getenv("PATH"),
		"HOME="+home,
		"XDG_CONFIG_HOME="+home,
		"GIT_CONFIG_NOSYSTEM=1",
	)
}

// recipeRun runs script with bash -c in dir.
func recipeRun(t *testing.T, dir, script string) (stdout, stderr string, exitCode int) {
	t.Helper()
	cmd := exec.Command("bash", "-c", script)
	cmd.Dir = dir
	cmd.Env = recipeEnv(t)
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &outBuf, &errBuf
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if !errors.As(err, &ee) {
			t.Fatalf("bash -c: %v", err)
		}
		exitCode = ee.ExitCode()
	}
	return outBuf.String(), errBuf.String(), exitCode
}

// recipeEdit is one change to the recipe: old becomes new.
type recipeEdit struct{ old, new string }

// recipeVary applies each edit once, requiring that it changed the script.
func recipeVary(t *testing.T, script string, edits ...recipeEdit) string {
	t.Helper()
	for _, e := range edits {
		changed := strings.Replace(script, e.old, e.new, 1)
		if changed == script {
			t.Fatalf("replacing %q with %q does not change the script:\n%s", e.old, e.new, script)
		}
		script = changed
	}
	return script
}

func TestCIRecipe(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the recipe is a bash script")
	}
	recipe := recipeFromSpec(t)
	repo := recipeRepo(t, recipeGoTestConfig("skipIf: missing"))

	// The producer's lines first: every case below depends on them.
	producer := recipeVary(t, recipe, recipeEdit{" |\n  kyn check --stdin --name-status", ""})
	stdout, stderr, code := recipeRun(t, repo.Dir(), producer)
	want := "M\t" + recipeSource + "\nD\t" + recipeRelated + "\n"
	if code != 0 || stdout != want || stderr != "" {
		t.Fatalf("producer: exit = %d\nstdout: %q\nwant:   %q\nstderr: %s", code, stdout, want, stderr)
	}

	var (
		producerNames = recipeEdit{"--name-status -M", "--name-only -M"}
		consumerPlain = recipeEdit{"--stdin --name-status", "--stdin"}
		badRef        = recipeEdit{"origin/main", "origin/nope"}
		noSet         = recipeEdit{"set -eo pipefail\n", ""}
	)
	noSkipIf := recipeRepo(t, recipeGoTestConfig())

	depthOne := filepath.Join(t.TempDir(), "clone")
	repo.Git("clone", "-q", "--depth", "1", "--no-single-branch", "file://"+repo.Dir(), depthOne)
	if _, err := os.Stat(filepath.Join(depthOne, ".git", "shallow")); err != nil {
		t.Fatalf("the clone is not shallow: %v", err)
	}

	cases := []struct {
		name     string
		dir      string
		edits    []recipeEdit
		wantExit int
		headline string   // the first stdout line; "" is not checked
		stdout   []string // lines of stdout
		stderr   string   // a substring of stderr
		noStdout bool
	}{
		{
			name: "as written", dir: repo.Dir(), wantExit: 1, headline: "FAIL",
			stdout: []string{"  Reason:   removed by this change", "Input: name-status (removal information: yes)"},
		},
		{
			name: "producer --name-only", dir: repo.Dir(), edits: []recipeEdit{producerNames},
			wantExit: 2, noStdout: true, stderr: "stdin:1: line is not a status line",
		},
		{
			name: "consumer without --name-status", dir: repo.Dir(), edits: []recipeEdit{consumerPlain},
			wantExit: 2, noStdout: true, stderr: "stdin:1: line contains a TAB",
		},
		{
			name: "both plain", dir: repo.Dir(), edits: []recipeEdit{producerNames, consumerPlain},
			headline: "PASS (nothing evaluated: 1 skipped)",
			stdout:   []string{"Input: paths (no removal information)"},
		},
		{
			// 02 section 6 row 2: the deleted test is listed, so it counts as
			// touched.
			name: "both plain, no skipIf", dir: noSkipIf.Dir(), edits: []recipeEdit{producerNames, consumerPlain},
			headline: "PASS",
			stdout:   []string{"Input: paths (no removal information)"},
		},
		{name: "bad ref", dir: repo.Dir(), edits: []recipeEdit{badRef}, wantExit: 128, stderr: "origin/nope"},
		{name: "depth-1 clone", dir: depthOne, wantExit: 128, stderr: "no merge base"},
		{
			// Why the set line is there: git's failure becomes a passing run.
			name: "bad ref without pipefail", dir: repo.Dir(), edits: []recipeEdit{badRef, noSet},
			headline: "PASS (nothing matched)", stderr: "origin/nope",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			script := recipeVary(t, recipe, tc.edits...)
			stdout, stderr, code := recipeRun(t, tc.dir, script)
			fail := func(format string, args ...any) {
				t.Helper()
				t.Errorf(format+"\nscript:\n%s--- stdout ---\n%s--- stderr ---\n%s",
					append(args, script, stdout, stderr)...)
			}
			if code != tc.wantExit {
				fail("exit = %d, want %d", code, tc.wantExit)
			}
			lines := strings.Split(stdout, "\n")
			if tc.headline != "" && lines[0] != tc.headline {
				fail("headline = %q, want %q", lines[0], tc.headline)
			}
			for _, want := range tc.stdout {
				if !slices.Contains(lines, want) {
					fail("stdout has no line %q", want)
				}
			}
			if tc.noStdout && stdout != "" {
				fail("stdout is not empty")
			}
			if !strings.Contains(stderr, tc.stderr) {
				fail("stderr does not contain %q", tc.stderr)
			}
		})
	}
}

// TestStdinIsFilesFromDash: --stdin is --files-from -, the same reader and the
// same grammar (02 section 6).
func TestStdinIsFilesFromDash(t *testing.T) {
	repo := recipeRepo(t, recipeGoTestConfig("skipIf: missing"))
	status := []string{"--name-status"}
	inputs := []struct {
		name     string
		flags    []string
		stdin    string
		wantExit int // of check; explain exits 0 where check exits 1
		stderr   string
	}{
		{name: "status", flags: status, stdin: "M\t" + recipeSource + "\nD\t" + recipeRelated + "\n", wantExit: 1},
		{
			name: "bad status", flags: status, stdin: recipeSource + "\n",
			wantExit: 2, stderr: "stdin:1: line is not a status line",
		},
		{name: "plain", stdin: recipeSource + "\n"},
		{
			name: "bad plain", stdin: "M\t" + recipeSource + "\n",
			wantExit: 2, stderr: "stdin:1: line contains a TAB",
		},
	}
	commands := [][]string{
		{"check", "--format", "text"},
		{"check", "--format", "json"},
		{"check", "--format", "sarif"},
		{"check", "--format", "rdjson"},
		{"check", "--format", "checkstyle"},
		{"explain", "--format", "text"},
		{"explain", "--format", "json"},
	}
	for _, in := range inputs {
		for _, command := range commands {
			t.Run(in.name+"/"+command[0]+"/"+command[2], func(t *testing.T) {
				args := slices.Concat(command, in.flags)
				stdout, stderr, code := runKynStdin(t, repo.Dir(), slices.Concat(args, []string{"--stdin"}), in.stdin)
				dashOut, dashErr, dashCode := runKynStdin(t, repo.Dir(),
					slices.Concat(args, []string{"--files-from", "-"}), in.stdin)
				if stdout != dashOut || stderr != dashErr || code != dashCode {
					t.Errorf("--stdin and --files-from - differ\nexit: %d and %d\nstdout: %q\nand:    %q\nstderr: %q\nand:    %q",
						code, dashCode, stdout, dashOut, stderr, dashErr)
				}

				wantExit := in.wantExit
				if command[0] == "explain" && wantExit == 1 {
					wantExit = 0
				}
				if code != wantExit {
					t.Errorf("exit = %d, want %d\nstderr: %s", code, wantExit, stderr)
				}
				if failed := wantExit == 2; failed != (stdout == "") || failed != (stderr != "") ||
					!strings.Contains(stderr, in.stderr) {
					t.Errorf("stdout: %q\nstderr: %q, want it to contain %q", stdout, stderr, in.stderr)
				}
			})
		}
	}
}

// TestQuotedNameInGitMode: git mode reads a name containing a quote with -z;
// the piped form gets git's quoted spelling and rejects it.
func TestQuotedNameInGitMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip(`Windows does not allow " in a file name`)
	}
	const name = `internal/we"ird.go`
	r := testrepo.New(t)
	r.Write("kyn.config.yaml", recipeGoTestConfig("skipIf: missing"))
	writeFiles(r, "v1", name)
	r.Ref("refs/remotes/origin/main", r.Commit("base"))
	writeFiles(r, "v2", name)
	r.Commit("head")

	rep := runReport(t, r.Dir(), []string{"check", "--base", "origin/main", "--head", "HEAD", "--format", "json"}, "", 0)
	if len(rep.Results) != 1 || !slices.Equal(rep.Results[0].Sources, []string{name}) {
		t.Errorf("results = %+v, want one with source %q", rep.Results, name)
	}

	stdout, stderr, code := recipeRun(t, r.Dir(), recipeFromSpec(t))
	if code != 2 || stdout != "" || !strings.Contains(stderr, "is git's quoted form") {
		t.Errorf("recipe: exit = %d, want 2\nstdout: %q\nstderr: %q", code, stdout, stderr)
	}
}

func TestRecipeCopiesHelper(t *testing.T) {
	recipe := recipeFromSpec(t)
	fenced := func(block string) string { return "Run:\n\n```bash\n" + block + "```\n\nDone.\n" }
	noSet := recipeVary(t, recipe, recipeEdit{"set -eo pipefail\n", ""})
	noRenames := recipeVary(t, recipe, recipeEdit{" -M", ""})

	cases := []struct {
		name     string
		markdown string
		want     []string
	}{
		{"an identical copy", fenced(recipe), []string{recipe}},
		{"a copy in a list", "1. Run:\n\n   ```bash\n   " +
			strings.ReplaceAll(strings.TrimSuffix(recipe, "\n"), "\n", "\n   ") + "\n   ```\n", []string{recipe}},
		{"without pipefail", fenced(noSet), []string{noSet}},
		{"without -M", fenced(noRenames), []string{noRenames}},
		{"git mode", fenced("kyn check --base origin/main --head HEAD\n"), nil},
		{"not a bash block", "```text\n" + recipe + "```\n", nil},
		{"inside a longer fence", "````text\n" + fenced(recipe) + "````\n", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := recipeCopies(tc.markdown); !slices.Equal(got, tc.want) {
				t.Errorf("recipeCopies = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestRecipeCopies: every copy of the recipe in the docs and the help text is
// the spec's block byte for byte (02 section 6).
func TestRecipeCopies(t *testing.T) {
	recipe := recipeFromSpec(t)

	files := []string{filepath.Join("..", "README.md"), "README.md"}
	err := filepath.WalkDir(filepath.Join("..", "docs"), func(path string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir() && path == filepath.Join("..", "docs", "superpowers"):
			return filepath.SkipDir
		case !d.IsDir() && filepath.Ext(path) == ".md":
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk docs: %v", err)
	}

	fromSpec := false
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		for _, c := range recipeCopies(string(data)) {
			if c != recipe {
				t.Errorf("%s: a copy of the CI recipe differs from %s\n--- got ---\n%s--- want ---\n%s",
					path, recipeSpec, c, recipe)
				continue
			}
			fromSpec = fromSpec || path == filepath.FromSlash(recipeSpec)
		}
	}
	if !fromSpec {
		t.Errorf("the spec's own copy was not found among %d files", len(files))
	}

	for _, command := range []string{"check", "explain"} {
		stdout, stderr, code := runKyn(t, ".", []string{command, "--help"})
		if code != 0 {
			t.Fatalf("kyn %s --help: exit = %d\n%s", command, code, stderr)
		}
		copies := recipeHelpCopies(t, stdout)
		for _, c := range copies {
			if c != recipe {
				t.Errorf("kyn %s --help: the example differs from %s\n--- got ---\n%s--- want ---\n%s",
					command, recipeSpec, c, recipe)
			}
		}
		if command == "check" && len(copies) == 0 {
			t.Errorf("kyn check --help has no copy of the CI recipe\n%s", stdout)
		}
	}
}
