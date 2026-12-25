package e2e

import (
	"runtime"
	"slices"
	"strings"
	"testing"
)

// TestWindowsSuppliedPaths covers supplied paths on a Windows build
// (02-semantics.md §6): backslashes become slashes, and a drive or UNC path is
// an error rather than a path that matches nothing. CI runs no other supplied
// path test of this package on Windows, so ./ and the refusals that every
// platform shares are here too.
func TestWindowsSuppliedPaths(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("supplied backslashes and drives are repaired and rejected only on Windows")
	}

	dir := t.TempDir()
	writeTree(t, dir, "src/a.go")
	config := func(match string) string {
		return writeConfig(t, ruleYAML("r", `match: "`+match+`"`, `related: "{dir}/{n}.txt"`, "expect: touched"))
	}
	matching, unmatched := config("src/**/{n}.go"), config("other/{n}.go")

	// exit is the code of each command for the change to src/a.go alone.
	commands := []struct {
		name string
		args []string
		exit int
	}{
		{"check", []string{"check"}, 1},
		{"explain", []string{"explain"}, 0},
		{"preview", []string{"check", "--dry-run-resolve"}, 0},
	}
	args := func(command []string, config string, input ...string) []string {
		return append(append(slices.Clone(command), "-c", config), input...)
	}

	t.Run("repaired", func(t *testing.T) {
		for _, command := range commands {
			for _, format := range []string{"json", "text"} {
				run := func(files string) (string, string, int) {
					t.Helper()
					return runKyn(t, dir, args(command.args, matching, "--files", files, "--format", format))
				}
				want, stderr, code := run("src/a.go")
				if code != command.exit || stderr != "" || format == "json" && !strings.Contains(want, `"src/a.go"`) {
					t.Fatalf("%s %s src/a.go: exit = %d, want %d\nstderr: %q\nstdout: %s",
						command.name, format, code, command.exit, stderr, want)
				}
				for _, files := range []string{`src\a.go`, `.\src\a.go`, "./src/a.go"} {
					got, stderr, code := run(files)
					if code != command.exit || stderr != "" || got != want {
						t.Errorf("%s %s %s: exit = %d, want %d\nstderr: %q\n--- got ---\n%s--- want ---\n%s",
							command.name, format, files, code, command.exit, stderr, got, want)
					}
				}
			}
		}
	})

	t.Run("refused", func(t *testing.T) {
		paths := []struct{ given, message string }{
			{`C:\repo\src\a.go`, "C:/repo/src/a.go: it starts with a drive; paths are relative to --cwd"},
			{`C:src\a.go`, "C:src/a.go: it starts with a drive; paths are relative to --cwd"},
			{`\\host\share\a.go`, "//host/share/a.go: it is absolute; paths are relative to --cwd"},
			{"/abs/a.go", "/abs/a.go: it is absolute; paths are relative to --cwd"},
			{"../x.go", `../x.go: a segment is ".."`},
			{"src//a.go", `src//a.go: it has an empty segment; did you mean "src/a.go"?`},
		}
		for _, path := range paths {
			inputs := []struct {
				args  []string
				stdin string
				at    string
			}{
				{[]string{"--files", path.given}, "", "--files:1: "},
				{[]string{"--files", "src/a.go," + path.given}, "", "--files:2: "},
				{[]string{"--stdin", "--name-status"}, "D\t" + path.given + "\n", "stdin:1: "},
				{[]string{"--stdin", "--name-status"}, "M\tsrc/a.go\nD\t" + path.given + "\n", "stdin:2: "},
				{[]string{"--stdin", "--name-status"}, "R100\t" + path.given + "\tsrc/a.go\n", "stdin:1: "},
			}
			for _, command := range commands {
				for _, config := range []string{matching, unmatched} {
					for _, input := range inputs {
						wantError(t, dir, args(command.args, config, input.args...), input.stdin, 2, input.at+path.message)
					}
				}
			}
		}
	})
}
