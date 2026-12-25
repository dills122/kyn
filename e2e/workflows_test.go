package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestE2EPresetBootstrap exercises the exact commands documented in
// docs/presets.md: `kyn init --preset <preset>` followed by
// `kyn check --dry-run-resolve`. It catches malformed preset YAML
// (embedded from internal/cli/presets) that unit tests checking string
// content alone would not.
func TestE2EPresetBootstrap(t *testing.T) {
	presets := []string{"web-ui", "api", "proto", "iac"}

	for _, preset := range presets {
		preset := preset
		t.Run(preset, func(t *testing.T) {
			dir := t.TempDir()

			_, stderr, exitCode := runKyn(t, dir, []string{"init", "--preset", preset})
			if exitCode != 0 {
				t.Fatalf("kyn init --preset %s: exit=%d stderr=%s", preset, exitCode, stderr)
			}

			configPath := filepath.Join(dir, "kyn.config.yaml")
			if _, err := os.Stat(configPath); err != nil {
				t.Fatalf("kyn init --preset %s: config not written: %v", preset, err)
			}

			// No git repo here; pass an explicit (unrelated) changed file
			// so input-mode selection succeeds. The point of this
			// assertion is that the preset config loads and resolves
			// cleanly, matching docs/presets.md step 3
			// (`kyn check --dry-run-resolve`), not any particular match.
			stdout, stderr, exitCode := runKyn(t, dir, []string{
				"check", "-c", "kyn.config.yaml", "--dry-run-resolve", "--format", "json", "--files", "kyn.config.yaml",
			})
			if exitCode != 0 {
				t.Fatalf(
					"kyn check --dry-run-resolve on preset %s config: exit=%d\n--- stdout ---\n%s\n--- stderr ---\n%s",
					preset, exitCode, stdout, stderr,
				)
			}
			for _, want := range []string{`"matchedInstances": 0`, `"droppedFiles": []`} {
				if !strings.Contains(stdout, want) {
					t.Fatalf("preset %s preview missing %s:\n%s", preset, want, stdout)
				}
			}
		})
	}
}

func TestE2EEmptyInputUsesFailOnEmptyPolicy(t *testing.T) {
	dir := t.TempDir()
	_, stderr, exitCode := runKyn(t, dir, []string{"init", "--preset", "web-ui"})
	if exitCode != 0 {
		t.Fatalf("kyn init: exit=%d stderr=%s", exitCode, stderr)
	}

	stdout, stderr, exitCode := runKynStdin(t, dir, []string{
		"check", "--files-from", "-", "--format", "json",
	}, "")
	if exitCode != 0 {
		t.Fatalf("empty input: exit=%d, want 0\nstdout:\n%s\nstderr:\n%s", exitCode, stdout, stderr)
	}
	for _, want := range []string{`"ok": true`, `"headline": "PASS"`, `"empty": true`} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("empty input report missing %s:\n%s", want, stdout)
		}
	}

	stdout, stderr, exitCode = runKynStdin(t, dir, []string{
		"check", "--files-from", "-", "--format", "json", "--fail-on-empty",
	}, "")
	if exitCode != 1 {
		t.Fatalf("empty input with --fail-on-empty: exit=%d, want 1\nstdout:\n%s\nstderr:\n%s", exitCode, stdout, stderr)
	}
	for _, want := range []string{`"ok": false`, `"headline": "FAIL"`, `"results": []`} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("fail-on-empty report missing %s:\n%s", want, stdout)
		}
	}
}

func TestE2ERejectsChangedPathOutsideCWD(t *testing.T) {
	dir := t.TempDir()
	_, stderr, exitCode := runKyn(t, dir, []string{"init", "--preset", "web-ui"})
	if exitCode != 0 {
		t.Fatalf("kyn init: exit=%d stderr=%s", exitCode, stderr)
	}

	_, stderr, exitCode = runKyn(t, dir, []string{"check", "--files", "../outside.ts"})
	if exitCode != 2 {
		t.Fatalf("unsafe changed path: exit=%d, want 2\nstderr:\n%s", exitCode, stderr)
	}
	if want := "--files:1: ../outside.ts: a segment is \"..\"\n"; stderr != want {
		t.Fatalf("unsafe changed path: stderr = %q, want %q", stderr, want)
	}
}
