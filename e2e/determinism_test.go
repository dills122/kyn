package e2e

// The determinism guard (docs/design/v3/07-conformance.md, "First:
// determinism"; exit criterion 1): the same input in fresh processes gives
// byte-identical stdout, stderr and exit code, for valid configs and for
// configs with several errors.

import (
	"path/filepath"
	"testing"

	"github.com/dills122/kyn/internal/conformance"
)

// determinismRuns is how many fresh processes each row runs.
const determinismRuns = 30

func TestDeterminism(t *testing.T) {
	t.Run("renderings", determinismRenderings)
	t.Run("three broken rules", determinismBrokenRules)
	t.Run("two rule 9 stops", determinismOverlaps)
}

// determinismRepeat runs one command line determinismRuns times and returns the
// first run. Any later run that differs from it fails the test.
func determinismRepeat(t *testing.T, dir string, args []string) (stdout, stderr string, code int) {
	t.Helper()
	stdout, stderr, code = runKyn(t, dir, args)
	for i := 1; i < determinismRuns; i++ {
		gotOut, gotErr, gotCode := runKyn(t, dir, args)
		if gotCode != code || gotOut != stdout || gotErr != stderr {
			t.Fatalf("run %d differs from run 1\nargs: %v\nexit: %d, then %d\n"+
				"--- stdout 1 ---\n%s\n--- stdout %d ---\n%s\n--- stderr 1 ---\n%s\n--- stderr %d ---\n%s",
				i+1, args, code, gotCode, stdout, i+1, gotOut, stderr, i+1, gotErr)
		}
	}
	return stdout, stderr, code
}

// determinismRenderings covers check text, JSON, SARIF, RDJSON and Checkstyle,
// explain text and JSON, and the preview in JSON and text, plus check text with
// --show-passes, on the 03 section 8 scenario.
func determinismRenderings(t *testing.T) {
	renderings := conformance.Renderings()
	if len(renderings) != 10 {
		t.Fatalf("%d renderings, want the nine of layer 2 and check-text-show-passes", len(renderings))
	}
	repo := scenarioRepo(t)
	for _, r := range renderings {
		t.Run(r.Name, func(t *testing.T) {
			t.Parallel()
			stdout, stderr, code := determinismRepeat(t, repo.Dir(), r.Args)
			if code != r.Exit || stderr != "" || stdout == "" {
				t.Fatalf("exit = %d, want %d\nstderr: %s\nstdout: %s", code, r.Exit, stderr, stdout)
			}
		})
	}
}

// determinismConfigError requires the same exit 2, empty stdout and stderr line
// from every run of check over the given config.
func determinismConfigError(t *testing.T, config, changed, wantStderr string) {
	t.Helper()
	dir := t.TempDir()
	writeTree(t, dir, changed)
	args := []string{"check", "-c", writeConfig(t, config), "--files", filepath.ToSlash(changed)}
	stdout, stderr, code := determinismRepeat(t, dir, args)
	if code != 2 || stdout != "" || stderr != wantStderr+"\n" {
		t.Fatalf("exit = %d, want 2\nstdout: %q\nstderr: %q\nwant:   %q", code, stdout, stderr, wantStderr+"\n")
	}
}

// Three rules, authored in the order c, a, b, each broken its own way: c uses a
// variable its match does not capture, a has no related, b has a "[" in match.
// Rule IDs are processed in sorted order (04, "Always"), so a is reported.
func determinismBrokenRules(t *testing.T) {
	const config = `version: 3
rules:
  c:
    match: "src/*.ts"
    related: "{dir}/{name}.x"
    expect: exists
  a:
    match: "a.go"
    expect: touched
  b:
    match: "app/[slug]/page.tsx"
    expect: none
    message: "m"
`
	determinismConfigError(t, config, "a.go",
		`invalid config: kyn.config.yaml:7:3: rule "a": related: is required unless expect: none; `+
			`add the path of the related file, or use expect: none for a rule that only reports`)
}

// Two rules bind one path two ways. The first rule ID is reported, at its own
// match key, although it is authored second.
func determinismOverlaps(t *testing.T) {
	const config = `version: 3
rules:
  z-test:
    match:
      - "internal/**/{name}_{handler,service}.go"
      - "internal/**/{name}.go"
    related: "{dir}/{name}_test.go"
    expect: exists
  a-test:
    match:
      - "internal/**/{name}_{handler,service}.go"
      - "internal/**/{name}.go"
    related: "{dir}/{name}_test.go"
    expect: exists
`
	determinismConfigError(t, config, "internal/order_handler.go",
		`invalid config: kyn.config.yaml:10:5: rule "a-test": match: "internal/order_handler.go" `+
			`matches two match globs with different bindings: `+
			`"internal/**/{name}_{handler,service}.go" binds name=order, `+
			`"internal/**/{name}.go" binds name=order_handler; make the globs not overlap`)
}
