package cli

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// checkPreset asserts that path holds the named preset byte for byte.
func checkPreset(t *testing.T, path, preset string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	want, err := presetConfig(preset)
	if err != nil {
		t.Fatalf("presetConfig(%q): %v", preset, err)
	}
	if string(got) != string(want) {
		t.Errorf("config differs from preset %s:\n%s", preset, got)
	}
}

func TestExecuteInitCreatesConfig(t *testing.T) {
	dir := t.TempDir()
	code, stdout, stderr := runKyn(t, "", "init", "--cwd", dir)
	if code != ExitOK || stderr != "" || !strings.HasPrefix(stdout, "Created ") {
		t.Fatalf("exit = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
	checkPreset(t, filepath.Join(dir, "kyn.config.yaml"), "web-ui")
}

func TestExecuteInitExistingWithoutForceFails(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "kyn.config.yaml")
	writeTree(t, dir, map[string]string{"kyn.config.yaml": "version: 2\n"})

	code, stdout, stderr := runKyn(t, "", "init", "--cwd", dir)
	if code != ExitUsage || stdout != "" || !strings.Contains(stderr, "already exists") {
		t.Fatalf("exit = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "version: 2\n" {
		t.Fatalf("existing config changed: %q, %v", got, err)
	}

	if code, _, stderr := runKyn(t, "", "init", "--cwd", dir, "--force"); code != ExitOK {
		t.Fatalf("--force: exit = %d, stderr = %q", code, stderr)
	}
	checkPreset(t, target, "web-ui")
}

// A dangling link is an existing entry: following it would create a file the
// command line does not name.
func TestExecuteInitDanglingSymlinkFails(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("creating a symlink needs a privilege on Windows")
	}
	dir := t.TempDir()
	target := filepath.Join(dir, "kyn.config.yaml")
	linked := filepath.Join(dir, "elsewhere.yaml")
	if err := os.Symlink(linked, target); err != nil {
		t.Fatal(err)
	}

	wantUsage(t, []string{"init", "--cwd", dir}, "config already exists at "+target+" (use --force to overwrite)")
	if _, err := os.Lstat(linked); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("link target: %v, want it not created", err)
	}
}

// The config is an ordinary repository file, which a container that runs as
// another user must be able to read. --force leaves a file's mode alone.
func TestExecuteInitFileMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no permission bits")
	}
	dir := t.TempDir()
	mode := func(name string) os.FileMode {
		t.Helper()
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return info.Mode().Perm()
	}
	// What the umask leaves of 0644.
	writeTree(t, dir, map[string]string{"reference": ""})

	for _, args := range [][]string{
		{"init", "--cwd", dir},
		{"init", "--cwd", dir, "--config", "forced.yaml", "--force"},
	} {
		if code, _, stderr := runKyn(t, "", args...); code != ExitOK {
			t.Fatalf("%q: exit = %d, stderr = %q", args, code, stderr)
		}
	}
	for _, name := range []string{"kyn.config.yaml", "forced.yaml"} {
		if got, want := mode(name), mode("reference"); got != want {
			t.Errorf("%s: mode = %o, want %o", name, got, want)
		}
	}

	if err := os.Chmod(filepath.Join(dir, "kyn.config.yaml"), 0o640); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := runKyn(t, "", "init", "--cwd", dir, "--force", "--preset", "api"); code != ExitOK {
		t.Fatalf("--force: exit = %d, stderr = %q", code, stderr)
	}
	if got := mode("kyn.config.yaml"); got != 0o640 {
		t.Errorf("--force: mode = %o, want 640", got)
	}
	checkPreset(t, filepath.Join(dir, "kyn.config.yaml"), "api")
}

func TestExecuteInitSupportedPresets(t *testing.T) {
	for _, preset := range presetNames() {
		t.Run(preset, func(t *testing.T) {
			dir := t.TempDir()
			target := preset + ".yaml"
			code, _, stderr := runKyn(t, "", "init", "--cwd", dir, "--config", target, "--preset", preset)
			if code != ExitOK {
				t.Fatalf("exit = %d, stderr = %q", code, stderr)
			}
			checkPreset(t, filepath.Join(dir, target), preset)
		})
	}
}

func TestExecuteInitInvalidPresetFails(t *testing.T) {
	dir := t.TempDir()
	code, stdout, stderr := runKyn(t, "", "init", "--cwd", dir, "--preset", "unknown")
	if code != ExitUsage || stdout != "" || !strings.HasPrefix(stderr, `invalid --preset "unknown"; expected one of `) {
		t.Fatalf("exit = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
}

func TestExecuteInitAbsoluteConfig(t *testing.T) {
	cwd := t.TempDir()
	target := filepath.Join(t.TempDir(), "nested", "kyn.yaml")
	code, stdout, stderr := runKyn(t, "", "init", "--cwd", cwd, "--config", target)
	if code != ExitOK || !strings.HasPrefix(stdout, "Created "+target+"\n") {
		t.Fatalf("exit = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
	checkPreset(t, target, "web-ui")
	if entries, err := os.ReadDir(cwd); err != nil || len(entries) != 0 {
		t.Errorf("--cwd holds %v (%v), want nothing", entries, err)
	}
	if code, _, stderr := runKyn(t, "", "check", "--cwd", cwd, "-c", target, "--files", "src/a.ts"); code != ExitOK {
		t.Errorf("check with the printed paths: exit = %d, stderr = %q", code, stderr)
	}
	if code, _, stderr := runKyn(t, "", "init", "--cwd", cwd, "--config", target); code != ExitUsage ||
		!strings.Contains(stderr, "already exists") {
		t.Errorf("second init: exit = %d, stderr = %q", code, stderr)
	}
}

func TestInitSuggestsReviewAndDryRun(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "repo $with % and ' quote")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("create cwd: %v", err)
	}
	configPath := "config files/kyn's $config%.yaml"
	code, stdout, stderr := runKyn(t, "", "init", "--cwd", dir, "--config", configPath, "--preset", "web-ui")
	if code != ExitOK {
		t.Fatalf("exit = %d, stderr = %q", code, stderr)
	}
	quote := func(value string) string {
		if runtime.GOOS == "windows" {
			return `'` + strings.ReplaceAll(value, `'`, `''`) + `'`
		}
		return `'` + strings.ReplaceAll(value, `'`, `'"'"'`) + `'`
	}
	quotedCWD := quote(dir)
	quotedConfig := quote(configPath)
	previous := -1
	for _, want := range []string{
		"Next steps (" + commandShellName() + "):",
		"  1. Review " + quotedConfig + " and adjust its match globs and related paths.\n",
		"2. Preview: kyn check --cwd " + quotedCWD + " -c " + quotedConfig + " --dry-run-resolve -f path/to/source-file",
		"3. Enforce: kyn check --cwd " + quotedCWD + " -c " + quotedConfig,
		"4. Diagnose: kyn explain --cwd " + quotedCWD + " -c " + quotedConfig,
	} {
		position := strings.Index(stdout, want)
		if position == -1 {
			t.Fatalf("init output does not contain %q:\n%s", want, stdout)
		}
		if position <= previous {
			t.Fatalf("init output does not present %q in order:\n%s", want, stdout)
		}
		previous = position
	}

	guided := []string{"--cwd", dir, "--config", configPath, "--files", "src/button.component.ts"}
	for _, args := range [][]string{
		append([]string{"check", "--dry-run-resolve"}, guided...),
		append([]string{"explain"}, guided...),
	} {
		if code, _, stderr := runKyn(t, "", args...); code != ExitOK {
			t.Fatalf("guided %s: exit = %d, stderr = %q", args[0], code, stderr)
		}
	}
}
