package cliv3

import (
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestPreviewFailOnEmpty(t *testing.T) {
	dir := scenarioDir(t)
	writeTree(t, dir, map[string]string{"README.md": "readme\n"})
	code, stdout, stderr := runKyn(t, "",
		"check", "--cwd", dir, "--files", "README.md", "--dry-run-resolve", "--fail-on-empty")
	if code != ExitRuleFailure || stderr != "" {
		t.Errorf("exit = %d, stderr = %q", code, stderr)
	}
	for _, line := range []string{"changelog: 0\n", "go-test: 0\n", "story-sync: 0\n"} {
		if !strings.Contains(stdout, line) {
			t.Errorf("stdout lacks %q:\n%s", line, stdout)
		}
	}

	c, dir := headlineCase(t, "all-skipped")
	args := append(slices.Clone(c.Args), "--cwd", dir, "--fail-on-empty")
	for name, extra := range map[string][]string{"check": nil, "preview": {"--dry-run-resolve"}} {
		code, _, stderr := runKyn(t, "", append(slices.Clone(args), extra...)...)
		if code != ExitOK || stderr != "" {
			t.Errorf("all skipped %s: exit = %d, stderr = %q", name, code, stderr)
		}
	}
}

func TestRemovedCommand(t *testing.T) {
	code, stdout, stderr := runKyn(t, "", "config", "migrate")
	if code != ExitUsage || stdout != "" || !strings.Contains(stderr, `unknown command "config"`) {
		t.Errorf("exit = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
}

func TestNoArgumentsDoesNotReadOSArgs(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run(nil, strings.NewReader(""), &out, &errOut); code != ExitOK {
		t.Errorf("exit = %d, stderr = %q", code, errOut.String())
	}
	if !strings.Contains(out.String(), "Usage:") {
		t.Errorf("stdout = %q, want the root help", out.String())
	}
}

func TestWriteFailure(t *testing.T) {
	pass, passDir := headlineCase(t, "pass")
	fail, failDir := headlineCase(t, "fail")
	passing := append(slices.Clone(pass.Args), "--cwd", passDir)
	failing := append(slices.Clone(fail.Args), "--cwd", failDir)
	explain := slices.Clone(failing)
	explain[0] = "explain"

	cases := map[string][]string{
		"passing check": passing,
		"failing check": failing,
		"explain":       explain,
		"preview":       append(slices.Clone(passing), "--dry-run-resolve"),
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			var errOut bytes.Buffer
			code := run(args, strings.NewReader(""), failWriter{errors.New("disk full")}, &errOut)
			if code != ExitRuntime || errOut.String() != "cannot write output: disk full\n" {
				t.Errorf("exit = %d, stderr = %q", code, errOut.String())
			}
		})
	}
}

func TestVerboseGoesToStderr(t *testing.T) {
	c, dir := headlineCase(t, "pass")
	check := append(slices.Clone(c.Args), "--cwd", dir, "--verbose")
	explain := slices.Clone(check)
	explain[0] = "explain"
	preview := append(slices.Clone(check), "--dry-run-resolve")

	for name, args := range map[string][]string{"check": check, "explain": explain, "preview": preview} {
		code, stdout, stderr := runKyn(t, "", append(slices.Clone(args), "--format", "json")...)
		if code != ExitOK || !json.Valid([]byte(stdout)) {
			t.Errorf("%s: exit = %d, stdout = %q", name, code, stdout)
		}
		if !strings.HasPrefix(stderr, "config=") || strings.Count(stderr, "\n") != 1 {
			t.Errorf("%s: stderr = %q, want the one diagnostic line", name, stderr)
		}
	}

	code, stdout, stderr := runKyn(t, "", preview...)
	if code != ExitOK || !strings.Contains(stdout, "Changed files: ") || !strings.HasPrefix(stderr, "config=") {
		t.Errorf("text preview: exit = %d, stderr = %q, stdout:\n%s", code, stderr, stdout)
	}
	code, stdout, stderr = runKyn(t, "", "check", "--cwd", dir, "--files", "a.go,a.txt", "--dry-run-resolve")
	if code != ExitOK || strings.Contains(stdout, "Changed files: ") || stderr != "" {
		t.Errorf("quiet text preview: exit = %d, stderr = %q, stdout:\n%s", code, stderr, stdout)
	}
}

// A given input flag selects its mode even when its value is empty. In
// gitFixture automatic mode fails rule r on b.go, so a fall-through to it would
// show as exit 1.
func TestEmptyInputFlagsDoNotFallThroughToGit(t *testing.T) {
	dir, _, _ := gitFixture(t)

	if code, stdout, stderr := runKyn(t, "", "check", "--cwd", dir); code != ExitRuleFailure {
		t.Fatalf("automatic mode: exit = %d, stderr = %q, stdout:\n%s", code, stderr, stdout)
	}

	for _, command := range []string{"check", "explain"} {
		t.Run(command+" --files", func(t *testing.T) {
			code, stdout, stderr := runKyn(t, "", command, "--cwd", dir, "--files", "", "--format", "json")
			var got struct {
				Headline  string `json:"headline"`
				InputMode string `json:"inputMode"`
			}
			if err := json.Unmarshal([]byte(stdout), &got); err != nil {
				t.Fatalf("json: %v\nstderr: %q", err, stderr)
			}
			if code != ExitOK || got.InputMode != "paths" || stderr != "" {
				t.Errorf("exit = %d, inputMode = %q, stderr = %q", code, got.InputMode, stderr)
			}
			// The explain report has no headline.
			if command == "check" && got.Headline != "PASS" {
				t.Errorf("headline = %q, want PASS", got.Headline)
			}
		})

		failures := map[string]string{
			"--files-from": "invalid options: --files-from needs a path, or - for stdin\n",
			"--base": "invalid options: invalid git input mode: expected both --base and --head, observed base=\"\" head=\"\".\n" +
				"Try: provide both --base <ref> and --head <ref> together\n",
			"--head": "invalid options: invalid git input mode: expected both --base and --head, observed base=\"\" head=\"\".\n" +
				"Try: provide both --base <ref> and --head <ref> together\n",
		}
		for flag, want := range failures {
			t.Run(command+" "+flag, func(t *testing.T) {
				code, stdout, stderr := runKyn(t, "", command, "--cwd", dir, flag, "")
				if code != ExitUsage || stdout != "" || stderr != want {
					t.Errorf("exit = %d, stdout = %q, stderr = %q, want %q", code, stdout, stderr, want)
				}
			})
		}
	}
}

func TestFilesFromDirectory(t *testing.T) {
	dir := configDir(t, map[string]string{"sub/keep": ""})
	code, stdout, stderr := runKyn(t, "", "check", "--cwd", dir, "--files-from", "sub")
	if code != ExitUsage || stdout != "" {
		t.Errorf("exit = %d, stdout = %q", code, stdout)
	}
	if !strings.HasPrefix(stderr, "reading --files-from sub: ") {
		t.Errorf("stderr = %q", stderr)
	}
	if strings.Contains(stderr, dir) || strings.Contains(stderr, filepath.Base(dir)) {
		t.Errorf("stderr holds an absolute path: %q", stderr)
	}
}

func TestV2ConfigWithoutInputOutsideRepository(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{"kyn.config.yaml": "version: 2\nrules: []\n"})
	const want = "invalid config: kyn.config.yaml:1:1: this kyn reads config version 3; the file says 2; " +
		"run a kyn release that reads version 2\n"
	for _, command := range []string{"check", "explain"} {
		code, stdout, stderr := runKyn(t, "", command, "--cwd", dir)
		if code != ExitUsage || stdout != "" || stderr != want {
			t.Errorf("%s: exit = %d, stdout = %q, stderr = %q", command, code, stdout, stderr)
		}
	}
}
