package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Fuzz targets for the command line (07-conformance.md). Under plain `go test`
// each runs only its seeds. To fuzz one locally:
//
//	go test ./internal/cli -run '^$' -fuzz '^FuzzArgs$' -fuzztime 60s

// fuzzCwd makes the working directory the targets run in: a version 3 config
// with the rule r and the source src/a.go. It sits one level down, so that
// ../x stays inside the temporary directory.
func fuzzCwd(f *testing.F) string {
	f.Helper()
	dir := filepath.Join(f.TempDir(), "repo")
	config := "version: 3\nrules:\n  r:\n    match: \"src/**/{n}.go\"\n" +
		"    related: \"{dir}/{n}.txt\"\n    expect: touched\n"
	for name, body := range map[string]string{"kyn.config.yaml": config, "src/a.go": "src/a.go\n"} {
		full := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			f.Fatalf("mkdir for %s: %v", name, err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			f.Fatalf("write %s: %v", name, err)
		}
	}
	return dir
}

type fuzzResult struct {
	code           int
	stdout, stderr string
}

func fuzzRun(args []string, stdin []byte) fuzzResult {
	var stdout, stderr bytes.Buffer
	code := run(args, bytes.NewReader(stdin), &stdout, &stderr)
	return fuzzResult{code: code, stdout: stdout.String(), stderr: stderr.String()}
}

// FuzzSuppliedInput feeds any bytes to --stdin and to --files-from -, which
// must answer alike: a JSON report, or one line on stderr and nothing else.
func FuzzSuppliedInput(f *testing.F) {
	dir := fuzzCwd(f)
	for _, seed := range []string{
		"",
		"   \t \r\n",
		"M\tsrc/a.go",
		"M foo.go",
		"src/a.go",
		"C100\ta\tb",
		"U\tsrc/a.go",
		"R101\tx\ty",
		"M\t\"src/a.go\"",
		"\"src/a.go\"",
		"./src/a.go",
		"././src/a.go",
		"M\t./src/a.go\r\n",
		"../x.go",
		"/abs/a.go",
		"src//a.go",
		"src/a.go,../x.go",
		"D\t../z.go",
		"R100\t/x\tsrc/a.go",
		"src/a.go, src/b.go",
		"M\tsrc/a.go\nD\t./src/a.go",
		"R100\tx\t./x",
		"M\tsrc/a.go\nM\tsrc/a.go",
		`src\a.go`,
		" src/a.go ",
		`src/w\x.go`,
		"M\tsrc/a.go\nD\tsrc/gone.go ",
		"src/café.go\nsrc/my file.go\nsrc/c,d.go",
		"\ufeffsrc/a.go",
		"src/a\x00.go",
		"src/\xff\xfe.go",
		"M\tsrc/\xff.go",
		"src/" + strings.Repeat("n", 300) + ".go",
	} {
		for _, nameStatus := range []bool{false, true} {
			for _, explain := range []bool{false, true} {
				f.Add([]byte(seed), nameStatus, explain)
			}
		}
	}

	f.Fuzz(func(t *testing.T, data []byte, nameStatus bool, explain bool) {
		command := "check"
		if explain {
			command = "explain"
		}
		invoke := func(input ...string) fuzzResult {
			args := append([]string{command}, input...)
			args = append(args, "--format", "json", "--cwd", dir)
			if nameStatus {
				args = append(args, "--name-status")
			}
			return fuzzRun(args, data)
		}

		got := invoke("--stdin")
		if other := invoke("--files-from", "-"); got != other {
			t.Fatalf("--stdin and --files-from - differ\n--stdin:        %d %q %q\n--files-from -: %d %q %q",
				got.code, got.stdout, got.stderr, other.code, other.stdout, other.stderr)
		}

		switch {
		case got.code == ExitOK || got.code == ExitRuleFailure && !explain:
			if !json.Valid([]byte(got.stdout)) || !strings.HasSuffix(got.stdout, "\n") {
				t.Fatalf("exit %d: stdout is not one JSON value and a newline: %q", got.code, got.stdout)
			}
			if got.stderr != "" {
				t.Fatalf("exit %d: stderr = %q, want empty", got.code, got.stderr)
			}
		case got.code == ExitUsage ||
			got.code == ExitRuntime && strings.HasPrefix(got.stderr, "cannot read the working tree at "):
			if got.stdout != "" {
				t.Fatalf("exit %d: stdout = %q, want empty", got.code, got.stdout)
			}
			if len(got.stderr) < 2 || strings.IndexAny(got.stderr, "\r\n") != len(got.stderr)-1 {
				t.Fatalf("exit %d: stderr = %q, want exactly one line", got.code, got.stderr)
			}
		default:
			t.Fatalf("%s: unexpected exit %d, stdout %q, stderr %q", command, got.code, got.stdout, got.stderr)
		}
	})
}

// fuzzVocabulary is what FuzzArgs builds command lines from. It has no --cwd,
// -c, --config, --head, --verbose or --help, so no command line starts git or
// reads outside the temporary directory.
var fuzzVocabulary = []string{
	"--files", "--files-from", "--stdin", "--name-status", "--base", "--strict-input-mode",
	"--format", "--fail-on", "--fail-on-empty", "--summary-only", "--dry-run-resolve", "--show-passes",
	"json", "text", "sarif", "rdjson", "checkstyle", "xml", "error", "warn", "info",
	"src/a.go", "../x", "-", "",
	"--", "-o", "-f", "--nope",
}

const fuzzMaxTokens = 12

// fuzzPicks encodes a command line as FuzzArgs reads it: the command, then one
// vocabulary index for each token.
func fuzzPicks(f *testing.F, command string, tokens ...string) []byte {
	f.Helper()
	picks := []byte{0}
	if command == "explain" {
		picks[0] = 1
	}
next:
	for _, token := range tokens {
		for i, word := range fuzzVocabulary {
			if word == token {
				picks = append(picks, byte(i))
				continue next
			}
		}
		f.Fatalf("%q is not in the vocabulary", token)
	}
	return picks
}

// FuzzArgs runs check and explain with any flags and values. The first byte
// picks the command and each later byte a token.
func FuzzArgs(f *testing.F) {
	dir := fuzzCwd(f)
	for _, command := range []string{"check", "explain"} {
		for _, tokens := range [][]string{
			{},
			{"--files", "src/a.go"},
			{"-f", "src/a.go", "-o", "json"},
			{"--files", ""},
			{"--files", "../x"},
			{"--stdin"},
			{"--stdin", "--name-status"},
			{"--files-from", "-"},
			{"--files-from", "src/a.go"},
			{"--files-from", "../x"},
			{"--base", "src/a.go"},
			{"--files", "src/a.go", "--dry-run-resolve", "--fail-on-empty"},
			{"--files", "src/a.go", "--format", "sarif"},
			{"--files", "src/a.go", "--format", "rdjson"},
			{"--files", "src/a.go", "--format", "checkstyle", "--fail-on", "warn"},
			{"--files", "src/a.go", "--summary-only", "--show-passes"},
			{"--files", "src/a.go", "--fail-on", "info"},
			{"--files"},
			{"--format"},
			{"--", "src/a.go"},
			{"--nope"},
			{"-f", "src/a.go", "-f", "src/a.go"},
			{"--files", "src/a.go", "--files", ""},
		} {
			f.Add(fuzzPicks(f, command, tokens...))
		}
	}

	f.Fuzz(func(t *testing.T, picks []byte) {
		args := []string{"check"}
		if len(picks) > 0 {
			if picks[0]%2 == 1 {
				args[0] = "explain"
			}
			picks = picks[1:]
		}
		if len(picks) > fuzzMaxTokens {
			picks = picks[:fuzzMaxTokens]
		}
		for _, p := range picks {
			args = append(args, fuzzVocabulary[int(p)%len(fuzzVocabulary)])
		}
		// A flag at the end that wants a value takes --strict-input-mode; each
		// of those either selects an input mode itself or is rejected.
		args = append(args, "--strict-input-mode", "--cwd", dir)

		got := fuzzRun(args, []byte("src/a.go\n"))
		switch got.code {
		case ExitOK, ExitRuleFailure:
			if got.stdout == "" {
				t.Fatalf("kyn %q: exit %d with empty stdout, stderr %q", args, got.code, got.stderr)
			}
		case ExitUsage:
			if got.stdout != "" || got.stderr == "" {
				t.Fatalf("kyn %q: exit 2: stdout %q, stderr %q", args, got.stdout, got.stderr)
			}
		default:
			t.Fatalf("kyn %q: unexpected exit %d, stdout %q, stderr %q", args, got.code, got.stdout, got.stderr)
		}
	})
}
