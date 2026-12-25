package e2e

// Supplied paths: the steps of docs/design/v3/02-semantics.md section 6, in
// check, explain and the preview.

import (
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/dills122/kyn/internal/testrepo"
)

// suppliedCommands are the three commands that read supplied paths.
var suppliedCommands = []struct {
	name string
	args []string
}{
	{"check", []string{"check"}},
	{"explain", []string{"explain"}},
	{"preview", []string{"check", "--dry-run-resolve"}},
}

// suppliedConfig writes the rule "r" with match.
func suppliedConfig(t *testing.T, match string) string {
	t.Helper()
	return writeConfig(t, ruleYAML("r", `match: "`+match+`"`, `related: "{dir}/{n}.txt"`, "expect: touched"))
}

// suppliedRefuses runs each command on the input and requires exit, an empty
// stdout and one stderr line that satisfies ok.
func suppliedRefuses(
	t *testing.T, dir, config string, input []string, stdin string, exit int, want string, ok func(line string) bool,
) {
	t.Helper()
	for _, command := range suppliedCommands {
		args := slices.Concat(command.args, []string{"-c", config}, input)
		stdout, stderr, code := runKynStdin(t, dir, args, stdin)
		line, terminated := strings.CutSuffix(stderr, "\n")
		if code != exit || stdout != "" || !terminated || strings.Contains(line, "\n") || !ok(line) {
			t.Errorf("kyn %v: exit = %d, want %d\nstdout: %q\nstderr: %q\nwant:   %s",
				args, code, exit, stdout, stderr, want)
		}
	}
}

// suppliedAccepts runs the three commands with --format json and returns their
// reports. check must exit checkExit, the others 0.
func suppliedAccepts(
	t *testing.T, dir, config string, input []string, stdin string, checkExit int,
) (check, explain jsonReport, preview jsonPreview) {
	t.Helper()
	for _, command := range suppliedCommands {
		exit := 0
		if command.name == "check" {
			exit = checkExit
		}
		args := slices.Concat(command.args, []string{"-c", config, "--format", "json"}, input)
		stdout, stderr, code := runKynStdin(t, dir, args, stdin)
		if code != exit || stderr != "" {
			t.Fatalf("kyn %v: exit = %d, want %d\nstderr: %s\nstdout: %s", args, code, exit, stderr, stdout)
		}
		switch command.name {
		case "check":
			decode(t, stdout, &check)
		case "explain":
			decode(t, stdout, &explain)
		default:
			decode(t, stdout, &preview)
		}
	}
	return check, explain, preview
}

// suppliedOutputs is the stdout of every command in both formats.
func suppliedOutputs(t *testing.T, dir, config string, input []string, stdin string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, command := range suppliedCommands {
		for _, format := range []string{"text", "json"} {
			args := slices.Concat(command.args, []string{"-c", config, "--format", format}, input)
			stdout, stderr, code := runKynStdin(t, dir, args, stdin)
			// src/a.txt is missing, so only check fails.
			exit := 0
			if command.name == "check" {
				exit = 1
			}
			if code != exit || stderr != "" {
				t.Fatalf("kyn %v: exit = %d, want %d\nstderr: %s", args, code, exit, stderr)
			}
			out[command.name+" "+format] = stdout
		}
	}
	return out
}

// suppliedInstances lists the instances of the single preview rule as
// "name <- sources".
func suppliedInstances(t *testing.T, preview jsonPreview) []string {
	t.Helper()
	if len(preview.Rules) != 1 {
		t.Fatalf("%d preview rules, want 1", len(preview.Rules))
	}
	var out []string
	for _, in := range preview.Rules[0].Instances {
		out = append(out, in.InstanceName+" <- "+strings.Join(in.Sources, "|"))
	}
	return out
}

// suppliedSame requires the three reports to list exactly these changed files
// and these instances, each a source file "src/<n>.go" whose "src/<n>.txt" is
// missing.
func suppliedSame(
	t *testing.T, check, explain jsonReport, preview jsonPreview, changed []string, names ...string,
) {
	t.Helper()
	if !slices.Equal(preview.ChangedFiles, changed) || preview.ChangedFiles == nil || preview.ChangedCount != len(changed) {
		t.Errorf("changedFiles = %q (count %d), want %q", preview.ChangedFiles, preview.ChangedCount, changed)
	}
	var outcomes, instances []string
	for _, name := range names {
		outcomes = append(outcomes, name+" fail missing missing")
		instances = append(instances, name+" <- "+name+".go")
	}
	wantOutcomes(t, check, outcomes...)
	wantOutcomes(t, explain, outcomes...)
	if got := suppliedInstances(t, preview); !slices.Equal(got, instances) || preview.MatchedInstances != len(names) {
		t.Errorf("preview instances = %q (matched %d), want %q", got, preview.MatchedInstances, instances)
	}
}

// TestSuppliedPaths runs every step of 02 section 6 over --files and stdin.
func TestSuppliedPaths(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, "src/a.go", "src/b.go")
	// An input error stops the run whether or not a rule would match.
	matching := suppliedConfig(t, "src/**/{n}.go")
	configs := []struct{ name, path string }{{"matching", matching}, {"unmatched", suppliedConfig(t, "lib/**/{n}.go")}}

	stream := []string{"--stdin"}
	status := []string{"--stdin", "--name-status"}
	files := func(csv string) []string { return []string{"--files", csv} }

	refusals := func(t *testing.T, name string, input []string, stdin, want string, ok func(string) bool) {
		t.Helper()
		t.Run(name, func(t *testing.T) {
			for _, config := range configs {
				t.Run(config.name, func(t *testing.T) {
					suppliedRefuses(t, dir, config.path, input, stdin, 2, want, ok)
				})
			}
		})
	}
	exactly := func(t *testing.T, name string, input []string, stdin, line string) {
		t.Helper()
		refusals(t, name, input, stdin, line, func(got string) bool { return got == line })
	}
	containing := func(t *testing.T, name string, input []string, stdin, text string) {
		t.Helper()
		refusals(t, name, input, stdin, "a line containing "+text,
			func(got string) bool { return strings.Contains(got, text) })
	}

	// Step 1, lines.
	for _, row := range []struct {
		name  string
		input []string
	}{{"blank lines", stream}, {"blank status lines", status}} {
		t.Run(row.name, func(t *testing.T) {
			check, explain, preview := suppliedAccepts(t, dir, matching, row.input, "   \t \r\n", 0)
			suppliedSame(t, check, explain, preview, []string{})
		})
	}
	containing(t, "padded --files item", files("src/a.go, src/b.go"), "", `did you mean "src/b.go"?`)

	// Step 2, format.
	exactly(t, "TAB without --name-status", stream, "M\tsrc/a.go\n",
		"stdin:1: line contains a TAB; pass --name-status to read git status lines")
	t.Run("status-like plain name", func(t *testing.T) {
		check, explain, preview := suppliedAccepts(t, dir, matching, stream, "M foo.go\n", 0)
		suppliedSame(t, check, explain, preview, []string{"M foo.go"})
	})
	exactly(t, "plain line with --name-status", status, "src/a.go\n",
		"stdin:1: line is not a status line (expected A, M, D, T or R<score> and TAB-separated paths); "+
			"remove --name-status to read plain paths")
	exactly(t, "copy status", status, "C100\ta\tb\n",
		`stdin:1: status "C100" (copy) is not supported; kyn never asks git for copies`)
	exactly(t, "unmerged status", status, "U\tsrc/a.go\n",
		`stdin:1: status "U" (unmerged): resolve the merge first`)
	exactly(t, "rename score", status, "R101\tx\ty\n", "stdin:1: rename score 101 is above 100")
	containing(t, "quoted status path", status, "M\t\"src/a.go\"\n", "is git's quoted form")
	containing(t, "quoted plain path", stream, "\"src/a.go\"\n", "is git's quoted form")

	// Step 3, repair: a leading ./ changes nothing in the report.
	t.Run("leading ./", func(t *testing.T) {
		for _, row := range []struct {
			name, stdin, baseStdin string
			input, base            []string
		}{
			{name: "once", input: files("./src/a.go"), base: files("src/a.go")},
			{name: "repeated", input: files("././src/a.go"), base: files("src/a.go")},
			{name: "status line with CRLF", input: status, base: status,
				stdin: "M\t./src/a.go\r\n", baseStdin: "M\tsrc/a.go\n"},
		} {
			t.Run(row.name, func(t *testing.T) {
				want := suppliedOutputs(t, dir, matching, row.base, row.baseStdin)
				got := suppliedOutputs(t, dir, matching, row.input, row.stdin)
				for output, stdout := range got {
					if stdout != want[output] {
						t.Errorf("%s differs from src/a.go\n--- got ---\n%s\n--- want ---\n%s", output, stdout, want[output])
					}
				}
			})
		}
		check, explain, preview := suppliedAccepts(t, dir, matching, files("./src/a.go"), "", 1)
		suppliedSame(t, check, explain, preview, []string{"src/a.go"}, "src/a")
	})

	// Step 4, structure.
	exactly(t, "dot-dot", files("../x.go"), "", `--files:1: ../x.go: a segment is ".."`)
	exactly(t, "absolute", files("/abs/a.go"), "",
		"--files:1: /abs/a.go: it is absolute; paths are relative to --cwd")
	exactly(t, "empty segment", files("src//a.go"), "",
		`--files:1: src//a.go: it has an empty segment; did you mean "src/a.go"?`)
	// The same three beside a path that matches.
	exactly(t, "second item dot-dot", files("src/a.go,../x.go"), "", `--files:2: ../x.go: a segment is ".."`)
	exactly(t, "second item absolute", files("src/a.go,/abs/a.go"), "",
		"--files:2: /abs/a.go: it is absolute; paths are relative to --cwd")
	exactly(t, "second item empty segment", files("src/a.go,src//b.go"), "",
		`--files:2: src//b.go: it has an empty segment; did you mean "src/b.go"?`)
	exactly(t, "dot-dot on a D line", status, "D\t../z.go\n", `stdin:1: ../z.go: a segment is ".."`)
	exactly(t, "absolute rename source", status, "R100\t/x\tsrc/a.go\n",
		"stdin:1: /x: it is absolute; paths are relative to --cwd")

	// Step 5, consistency.
	exactly(t, "conflicting lines", status, "M\tsrc/a.go\nD\t./src/a.go\n",
		"stdin:2: src/a.go appears on more than one line with different statuses (lines 1 and 2)")
	exactly(t, "rename to itself", status, "R100\tx\t./x\n", "stdin:1: x is renamed to itself")
	t.Run("repeated line", func(t *testing.T) {
		check, explain, preview := suppliedAccepts(t, dir, matching, status, "M\tsrc/a.go\nM\tsrc/a.go\n", 1)
		suppliedSame(t, check, explain, preview, []string{"src/a.go"}, "src/a")
	})

	// Step 6, typos.
	t.Run("typos", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip(`\ is a separator on Windows`)
		}
		containing(t, "backslash not on disk", files(`src\a.go`), "", `did you mean "src/a.go"?`)
		containing(t, "edge blanks not on disk", stream, " src/a.go \n", `did you mean "src/a.go"?`)
		containing(t, "edge blanks in a --files-from file",
			[]string{"--files-from", l2ListFile(t, " src/a.go \n")}, "", `did you mean "src/a.go"?`)
	})
	t.Run("removed path with an edge blank", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("Windows file names cannot end in a space")
		}
		check, explain, preview := suppliedAccepts(t, dir, matching, status, "M\tsrc/a.go\nD\tsrc/gone.go \n", 1)
		suppliedSame(t, check, explain, preview, []string{"src/a.go"}, "src/a")
		if want := []string{"src/gone.go "}; !slices.Equal(preview.RemovedFiles, want) {
			t.Errorf("removedFiles = %q, want %q", preview.RemovedFiles, want)
		}
	})

	t.Run("unclean name on disk", suppliedUnclean)
	t.Run("unusual names", suppliedUnusualNames)
}

// suppliedUnclean: a real file that is not a clean path passes the input steps
// and stops the run only where a rule selects it: exit 2 when supplied, 3 from
// git.
func suppliedUnclean(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip(`a Windows file name cannot contain \`)
	}
	const path = `src/w\x.go`
	dir := t.TempDir()
	writeTree(t, dir, path)

	r := testrepo.New(t)
	r.Write("README.md", "readme\n")
	r.Ref("refs/remotes/origin/main", r.Commit("base"))
	r.Write(path, "package w\n")
	r.Commit("add the file")

	const want = "is selected as a source but is not a clean path"
	contains := func(line string) bool { return strings.Contains(line, want) }
	git := []string{"--base", "origin/main", "--head", "HEAD"}

	selecting := suppliedConfig(t, "src/**/{n}.go")
	suppliedRefuses(t, dir, selecting, []string{"--files", path}, "", 2, want, contains)
	suppliedRefuses(t, dir, selecting, []string{"--stdin"}, path+"\n", 2, want, contains)
	suppliedRefuses(t, r.Dir(), selecting, git, "", 3, want, contains)

	other := suppliedConfig(t, "lib/**/{n}.go")
	for _, row := range []struct {
		dir   string
		input []string
	}{{dir, []string{"--files", path}}, {r.Dir(), git}} {
		check, explain, preview := suppliedAccepts(t, row.dir, other, row.input, "", 0)
		wantOutcomes(t, check)
		wantOutcomes(t, explain)
		if want := []string{path}; !slices.Equal(preview.ChangedFiles, want) || preview.MatchedInstances != 0 {
			t.Errorf("changedFiles = %q, matched %d; want %q, 0", preview.ChangedFiles, preview.MatchedInstances, want)
		}
	}
}

// suppliedUnusualNames: a non-ASCII name, a space and a comma, the last of
// which --files cannot carry.
func suppliedUnusualNames(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, "src/café.go", "src/my file.go", "src/c,d.go")
	config := suppliedConfig(t, "src/**/{n}.go")
	const list = "src/café.go\nsrc/my file.go\nsrc/c,d.go\n"

	for _, row := range []struct {
		name, stdin string
		input       []string
	}{
		{"stdin", list, []string{"--stdin"}},
		{"files-from", "", []string{"--files-from", l2ListFile(t, list)}},
	} {
		t.Run(row.name, func(t *testing.T) {
			check, explain, preview := suppliedAccepts(t, dir, config, row.input, row.stdin, 1)
			// Byte-wise order: "," sorts before "a", and "c" before "m".
			suppliedSame(t, check, explain, preview,
				[]string{"src/c,d.go", "src/café.go", "src/my file.go"},
				"src/c,d", "src/café", "src/my file")
		})
	}
}
