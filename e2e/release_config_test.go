package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestGoReleaserPreservesContainerTagContracts(t *testing.T) {
	type dockerImage struct {
		ID        string   `yaml:"id"`
		IDs       []string `yaml:"ids"`
		Images    []string `yaml:"images"`
		Tags      []string `yaml:"tags"`
		Platforms []string `yaml:"platforms"`
		SBOM      *bool    `yaml:"sbom"`
		Flags     []string `yaml:"flags"`
	}
	type releaseConfig struct {
		DockersV2 []dockerImage `yaml:"dockers_v2"`
	}

	contents, err := os.ReadFile("../.goreleaser.yml")
	if err != nil {
		t.Fatalf("read GoReleaser config: %v", err)
	}
	var config releaseConfig
	if err := yaml.Unmarshal(contents, &config); err != nil {
		t.Fatalf("parse GoReleaser config: %v", err)
	}

	want := map[string]dockerImage{
		"kyn": {
			IDs:       []string{"kyn"},
			Images:    []string{"ghcr.io/{{ .Env.GITHUB_REPOSITORY_OWNER }}/kyn"},
			Tags:      []string{"{{ .Version }}", "latest"},
			Platforms: []string{"linux/amd64", "linux/arm64"},
		},
		"kyn-amd64-aliases": {
			IDs:       []string{"kyn"},
			Images:    []string{"ghcr.io/{{ .Env.GITHUB_REPOSITORY_OWNER }}/kyn"},
			Tags:      []string{"{{ .Version }}-amd64", "latest-amd64"},
			Platforms: []string{"linux/amd64"},
			Flags:     []string{"--provenance=false"},
		},
		"kyn-arm64-aliases": {
			IDs:       []string{"kyn"},
			Images:    []string{"ghcr.io/{{ .Env.GITHUB_REPOSITORY_OWNER }}/kyn"},
			Tags:      []string{"{{ .Version }}-arm64", "latest-arm64"},
			Platforms: []string{"linux/arm64"},
			Flags:     []string{"--provenance=false"},
		},
	}

	seen := make(map[string]bool, len(config.DockersV2))
	for _, got := range config.DockersV2 {
		expected, ok := want[got.ID]
		if !ok {
			t.Fatalf("unexpected dockers_v2 id %q", got.ID)
		}
		if seen[got.ID] {
			t.Fatalf("duplicate dockers_v2 id %q", got.ID)
		}
		seen[got.ID] = true
		if !reflect.DeepEqual(got.IDs, expected.IDs) {
			t.Errorf("%s build ids = %v, want %v", got.ID, got.IDs, expected.IDs)
		}
		if !reflect.DeepEqual(got.Images, expected.Images) {
			t.Errorf("%s images = %v, want %v", got.ID, got.Images, expected.Images)
		}
		if !reflect.DeepEqual(got.Tags, expected.Tags) {
			t.Errorf("%s tags = %v, want %v", got.ID, got.Tags, expected.Tags)
		}
		if !reflect.DeepEqual(got.Platforms, expected.Platforms) {
			t.Errorf("%s platforms = %v, want %v", got.ID, got.Platforms, expected.Platforms)
		}
		if !reflect.DeepEqual(got.Flags, expected.Flags) {
			t.Errorf("%s flags = %v, want %v", got.ID, got.Flags, expected.Flags)
		}
		if got.SBOM == nil || *got.SBOM {
			t.Errorf("%s must explicitly disable SBOMs", got.ID)
		}
	}
	for id := range want {
		if !seen[id] {
			t.Errorf("missing required dockers_v2 id %q", id)
		}
	}
}

func TestReleaseWorkflowUsesStableGoToolchain(t *testing.T) {
	type workflowStep struct {
		Name string            `yaml:"name"`
		Uses string            `yaml:"uses"`
		With map[string]string `yaml:"with"`
	}
	type workflowJob struct {
		Steps []workflowStep `yaml:"steps"`
	}
	type workflowConfig struct {
		Jobs map[string]workflowJob `yaml:"jobs"`
	}

	contents, err := os.ReadFile("../.github/workflows/release.yml")
	if err != nil {
		t.Fatalf("read release workflow: %v", err)
	}
	var config workflowConfig
	if err := yaml.Unmarshal(contents, &config); err != nil {
		t.Fatalf("parse release workflow: %v", err)
	}

	job, ok := config.Jobs["goreleaser"]
	if !ok {
		t.Fatal("release workflow is missing goreleaser job")
	}
	for _, step := range job.Steps {
		if step.Uses != "actions/setup-go@v5" {
			continue
		}
		if got := step.With["go-version"]; got != "1.27.5" {
			t.Fatalf("release Go version = %q, want 1.27.5", got)
		}
		if source := step.With["go-version-file"]; source != "" {
			t.Fatalf("release Go toolchain must not be derived from minimum-version file %q", source)
		}
		return
	}

	t.Fatal("release workflow is missing actions/setup-go@v5 step")
}

// TestReleaseNoteGroups sorts commit subjects the way GoReleaser does: drop
// what an exclude matches, give each subject to the first group in file order
// whose regexp matches (a group without one takes the rest), and show the
// groups by their order. A snapshot does not render the changelog, so this is
// the only check of these patterns before a release.
func TestReleaseNoteGroups(t *testing.T) {
	type noteGroup struct {
		Title  string `yaml:"title"`
		Regexp string `yaml:"regexp"`
		Order  *int   `yaml:"order"`
	}
	var config struct {
		Changelog struct {
			Filters struct {
				Exclude []string `yaml:"exclude"`
			} `yaml:"filters"`
			Groups []noteGroup `yaml:"groups"`
		} `yaml:"changelog"`
	}
	contents, err := os.ReadFile("../.goreleaser.yml")
	if err != nil {
		t.Fatalf("read GoReleaser config: %v", err)
	}
	if err := yaml.Unmarshal(contents, &config); err != nil {
		t.Fatalf("parse GoReleaser config: %v", err)
	}
	groups := config.Changelog.Groups

	seen := map[int]string{}
	for _, g := range groups {
		if g.Order == nil {
			t.Fatalf("group %q has no order", g.Title)
		}
		if other, ok := seen[*g.Order]; ok {
			t.Fatalf("groups %q and %q both have order %d", other, g.Title, *g.Order)
		}
		seen[*g.Order] = g.Title
	}
	shown := slices.Clone(groups)
	slices.SortFunc(shown, func(a, b noteGroup) int { return *a.Order - *b.Order })
	var titles []string
	for _, g := range shown {
		titles = append(titles, g.Title)
	}
	if want := []string{"Breaking changes", "Features", "Fixes", "Docs", "Build and CI", "Other"}; !slices.Equal(titles, want) {
		t.Errorf("groups in the order shown = %q, want %q", titles, want)
	}

	const excluded = "(excluded)"
	groupOf := func(subject string) string {
		for _, exclude := range config.Changelog.Filters.Exclude {
			if regexp.MustCompile(exclude).MatchString(subject) {
				return excluded
			}
		}
		for _, g := range groups {
			if g.Regexp == "" || regexp.MustCompile(g.Regexp).MatchString(subject) {
				return g.Title
			}
		}
		return "(no group)"
	}
	for _, tc := range []struct{ subject, want string }{
		{"feat(cli)!: v3 cutover (Plan 6) (#63)", "Breaking changes"},
		{"refactor!: x", "Breaking changes"},
		{"chore!: x", "Breaking changes"},
		{"chore(deps)!: drop x (now y): z", "Breaking changes"},
		{"test(e2e)!: x", "Breaking changes"},
		{"docs(design)!: x", "Breaking changes"},
		{"feat: x", "Features"},
		{"feat(glob): x", "Features"},
		{"feat(engine,render): v3 engine and renderers (Plan 5) (#62)", "Features"},
		{"feat: say hello!: x", "Features"},
		{"fix: x", "Fixes"},
		{"fix(config): x", "Fixes"},
		{"docs: x", "Docs"},
		{"docs(site): x", "Docs"},
		{"docs: index docs(plans): x", "Docs"},
		{"build(release): x", "Build and CI"},
		{"ci: x", "Build and CI"},
		{"refactor(cli): x", "Build and CI"},
		{"Round 2: x", "Other"},
		{"feature: x", "Other"},
		{"Improve the test: x", "Other"},
		{"Merge pull request #1 from x", excluded},
		{"test: x", excluded},
		{"test(e2e): x", excluded},
		{"chore: x", excluded},
		{"chore(deps): x", excluded},
		{"docs(plans): x", excluded},
		{"docs(design): x", excluded},
	} {
		if got := groupOf(tc.subject); got != tc.want {
			t.Errorf("%q is in %q, want %q", tc.subject, got, tc.want)
		}
	}
}

// smokeStandIn is a kyn whose output and exit code the environment sets. Under
// the name docker it also checks how the smoke script runs an image.
const smokeStandIn = `#!/bin/sh
if [ "${0##*/}" = docker ]; then
  case "$*" in
  "run --rm --pull=never -v "*":/work:ro -w /work example.test/kyn:1 check "*) ;;
  *) echo "stand-in docker: unexpected arguments: $*" >&2; exit 125 ;;
  esac
fi
printf '%s' "$STAND_IN_STDOUT"
printf '%s' "$STAND_IN_STDERR" >&2
exit "$STAND_IN_EXIT"
`

// TestReleaseSmokeScript: the script that checks each release channel accepts
// this kyn and rejects anything that differs in exit code, stdout or message.
func TestReleaseSmokeScript(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script; CI runs the PowerShell form")
	}
	script, err := filepath.Abs("../scripts/smoke-v2-config.sh")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, name := range []string{"stand-in", "docker"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(smokeStandIn), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	const message = "invalid config: kyn.config.yaml:1:1: this kyn reads config version 3; the file says 2; " +
		"run a kyn release that reads version 2\n"
	image := []string{"--image", "example.test/kyn:1"}

	for _, tc := range []struct {
		name           string
		args           []string
		stdout, stderr string // of the stand-in
		exit           string
		want           int
	}{
		{name: "this kyn", args: []string{kynBinary}},
		{name: "kyn on the PATH", args: []string{"kyn"}},
		{name: "echo", args: []string{"/bin/echo"}, want: 1},
		{name: "no such command", args: []string{"./nope"}, want: 1},
		{name: "relative path", args: []string{"./stand-in"}, stderr: message, exit: "2"},
		{name: "wrong exit code", args: []string{"./stand-in"}, stderr: message, exit: "3", want: 1},
		{name: "wrong message", args: []string{"./stand-in"}, stderr: "invalid config\n", exit: "2", want: 1},
		{name: "longer message", args: []string{"./stand-in"}, stderr: message + "more\n", exit: "2", want: 1},
		{name: "stdout not empty", args: []string{"./stand-in"}, stdout: "\n", stderr: message, exit: "2", want: 1},
		{name: "image", args: image, stderr: message, exit: "2"},
		{name: "image that reads version 2", args: image, stdout: "PASS\n", exit: "0", want: 1},
		{name: "no arguments", want: 64},
		{name: "image without a name", args: []string{"--image"}, want: 64},
		{name: "two commands", args: []string{"kyn", "kyn"}, want: 64},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.Command("sh", append([]string{script}, tc.args...)...)
			cmd.Dir = dir
			cmd.Env = append(os.Environ(),
				"PATH="+strings.Join([]string{dir, filepath.Dir(kynBinary), os.Getenv("PATH")}, ":"),
				"STAND_IN_STDOUT="+tc.stdout, "STAND_IN_STDERR="+tc.stderr, "STAND_IN_EXIT="+tc.exit)
			out, err := cmd.CombinedOutput()
			if cmd.ProcessState == nil {
				t.Fatalf("run the script: %v", err)
			}
			if got := cmd.ProcessState.ExitCode(); got != tc.want {
				t.Errorf("exit = %d, want %d\n%s", got, tc.want, out)
			}
		})
	}
}
