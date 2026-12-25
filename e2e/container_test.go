package e2e

// The container job of docs/site/ci.md, run as written (docs/design/v3/
// 06-cutover.md, Release acceptance 2). TestContainerRecipe runs it against an
// image built from the Dockerfile and needs Docker, so it is opt-in;
// TestContainerBlockWithoutDocker runs the same cases everywhere with a
// stand-in for docker.

import (
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	containerPage    = "docs/site/ci.md"
	containerVersion = "container-acceptance" // what the built image reports
)

// containerBlock returns the one bash block of a page that pipes git into a
// container, and the kyn image it names.
func containerBlock(t *testing.T, name string) (block, image string) {
	t.Helper()
	for _, b := range docsLoadPage(t, name).blocks {
		content := b.content()
		if b.lang != "bash" || !strings.Contains(content, "docker run") || !strings.Contains(content, "git ") {
			continue
		}
		if block != "" {
			t.Fatalf("%s:%d: a second container job; want one", name, b.line)
		}
		words := strings.Fields(content)
		i := slices.IndexFunc(words, docsKynImage.MatchString)
		if i < 0 {
			t.Fatalf("%s:%d: the container job names no kyn image:\n%s", name, b.line, content)
		}
		block, image = content, words[i]
	}
	if block == "" {
		t.Fatalf("%s has no bash block that pipes git into docker run", name)
	}
	return block, image
}

// containerRepo is recipeRepo with modes that let the image's non-root user
// read the tree, whatever the umask.
func containerRepo(t *testing.T) string {
	t.Helper()
	dir := recipeRepo(t, recipeGoTestConfig("skipIf: missing")).Dir()
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case !d.IsDir():
			return os.Chmod(path, 0o644)
		case d.Name() == ".git":
			return filepath.SkipDir
		}
		return os.Chmod(path, 0o755)
	})
	if err != nil {
		t.Fatalf("set the modes of the fixture: %v", err)
	}
	return dir
}

// containerCases runs block, and variations that must fail closed, with the
// docker that env's PATH finds.
func containerCases(t *testing.T, block string, env []string) {
	dir := containerRepo(t)

	initDir := containerRepo(t)
	config := filepath.Join(initDir, "kyn.config.yaml")
	if err := os.Remove(config); err != nil {
		t.Fatal(err)
	}
	if _, stderr, code := runKyn(t, initDir, []string{"init", "--preset", "api"}); code != 0 {
		t.Fatalf("kyn init: exit = %d\n%s", code, stderr)
	}
	info, err := os.Stat(config)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("kyn init wrote the config with mode %v", info.Mode())

	producer, _, piped := strings.Cut(block, " |\n")
	if !piped {
		t.Fatalf("the block has no line that ends in a pipe:\n%s", block)
	}
	removed := []string{"  Reason:   removed by this change", "Input: name-status (removal information: yes)"}

	cases := []struct {
		name     string
		dir      string
		script   string
		wantExit int
		stdout   string   // the whole stdout; "" is not checked
		lines    []string // lines of stdout
		stderr   string   // a substring of stderr
		noStdout bool
	}{
		// The producer's lines first: every case below depends on them.
		{
			name: "producer alone", dir: dir, script: producer + "\n",
			stdout: "M\t" + recipeSource + "\nD\t" + recipeRelated + "\n",
		},
		{name: "as written", dir: dir, script: block, wantExit: 1, lines: removed},
		{
			name: "producer with --name-only", dir: dir,
			script:   recipeVary(t, block, recipeEdit{"--name-status -M", "--name-only -M"}),
			wantExit: 2, noStdout: true, stderr: "not a status line",
		},
		{
			// The container itself passes: it has nothing to check.
			name: "bad ref", dir: dir,
			script:   recipeVary(t, block, recipeEdit{"origin/main", "origin/nope"}),
			wantExit: 128, lines: []string{"PASS (nothing matched)"}, stderr: "origin/nope",
		},
		{name: "config from kyn init", dir: initDir, script: block, wantExit: 1, lines: removed},
	}
	for _, tc := range cases {
		passed := t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			stdout, stderr, code := docsExec(t, ctx, tc.dir, env, "bash", "-c", tc.script)
			got := strings.Split(stdout, "\n")
			missing := slices.ContainsFunc(tc.lines, func(want string) bool { return !slices.Contains(got, want) })
			if code != tc.wantExit || tc.stdout != "" && stdout != tc.stdout || missing ||
				tc.noStdout && stdout != "" || !strings.Contains(stderr, tc.stderr) {
				listing, _ := exec.Command("ls", "-lanR", tc.dir).CombinedOutput()
				t.Errorf("exit = %d, want %d\nwant stdout: %q\nwant lines: %q\nwant no stdout: %v\nwant in stderr: %q\n"+
					"--- script ---\n%s--- stdout ---\n%s--- stderr ---\n%s--- files ---\n%s",
					code, tc.wantExit, tc.stdout, tc.lines, tc.noStdout, tc.stderr, tc.script, stdout, stderr, listing)
			}
		})
		if !passed && tc.name == "producer alone" {
			t.Fatal("the producer is wrong, so the other cases prove nothing")
		}
	}
}

// containerTool runs a build command and ends the test with its output if it
// fails.
func containerTool(t *testing.T, dir string, env []string, name string, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir, cmd.Env, cmd.WaitDelay = dir, env, time.Second
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %q: %v %v\n%s", name, args, err, ctx.Err(), out)
	}
	return string(out)
}

// TestContainerRecipe builds the image under the tag the page names, so that
// the block runs unchanged, and removes that tag afterwards. It downloads the
// Dockerfile's base image.
func TestContainerRecipe(t *testing.T) {
	if os.Getenv("KYN_CONTAINER_TEST") != "1" {
		t.Skip("needs Docker; set KYN_CONTAINER_TEST=1 to run it")
	}
	block, image := containerBlock(t, containerPage)

	// recipeEnv moves HOME, where docker keeps its contexts and plugins.
	env := recipeEnv(t)
	if home, err := os.UserHomeDir(); err == nil && os.Getenv("DOCKER_CONFIG") == "" {
		env = append(env, "DOCKER_CONFIG="+filepath.Join(home, ".docker"))
	}
	t.Logf("docker version:\n%s", containerTool(t, "", env, "docker", "version"))

	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	// The context the release gives the Dockerfile: <os>/<arch>/kyn.
	buildContext, platform := t.TempDir(), "linux/"+runtime.GOARCH
	containerTool(t, root, append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH="+runtime.GOARCH),
		"go", "build", "-ldflags", "-X github.com/dills122/kyn/internal/cli.Version="+containerVersion,
		"-o", filepath.Join(buildContext, filepath.FromSlash(platform), "kyn"), "./cmd/kyn")

	out := containerTool(t, root, append(env, "DOCKER_BUILDKIT=1"), "docker", "build", "--progress=plain",
		"--platform", platform, "--file", "Dockerfile", "--tag", image, buildContext)
	t.Cleanup(func() {
		if out, err := exec.Command("docker", "image", "rm", "--force", image).CombinedOutput(); err != nil {
			t.Logf("remove %s: %v\n%s", image, err, out)
		}
	})
	t.Logf("docker build:\n%s", out)

	// The published image has the same tag: prove that this one runs.
	if out := containerTool(t, "", env, "docker", "run", "--rm", image, "--version"); !strings.Contains(out, containerVersion) {
		t.Fatalf("%s is not the image built here: --version printed %q", image, out)
	}
	containerCases(t, block, env)
}

// containerStandIn is "docker run" for the flags the page uses: it runs the
// local kyn in the mounted directory. Like docker, it gives the program no
// input without -i. It says nothing about the image, its user or file modes.
const containerStandIn = `#!/usr/bin/env bash
set -eu
refuse() { echo "stand-in docker: $*" >&2; exit 125; }
[ "${1-}" = run ] || refuse "only docker run is supported, not: $*"
shift
interactive= volume= workdir=
while [ $# -gt 0 ]; do
  case "$1" in
    --rm) shift ;;
    -i) interactive=1; shift ;;
    -v) volume=$2; shift 2 ;;
    -w) workdir=$2; shift 2 ;;
    -*) refuse "unsupported flag $1" ;;
    *) break ;;
  esac
done
[ "${1-}" = "$STAND_IN_IMAGE" ] || refuse "no image ${1-}, only $STAND_IN_IMAGE"
shift
host=${volume%%:*}
target=${volume#*:}
target=${target%:ro}
case "$host" in /*) ;; *) refuse "-v needs an absolute path, not $volume" ;; esac
[ "$workdir" = "$target" ] || refuse "-w $workdir is not the mounted $target"
cd "$host"
[ -n "$interactive" ] || exec </dev/null
exec "$STAND_IN_KYN" "$@"
`

func TestContainerBlockWithoutDocker(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the container job is a bash script")
	}
	block, image := containerBlock(t, containerPage)
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(containerStandIn), 0o755); err != nil {
		t.Fatal(err)
	}
	env := append(recipeEnv(t),
		"PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"STAND_IN_IMAGE="+image, "STAND_IN_KYN="+kynBinary)
	containerCases(t, block, env)
}

// TestContainerBlockCopies: install.md shows the container job that the tests
// here run.
func TestContainerBlockCopies(t *testing.T) {
	want, _ := containerBlock(t, containerPage)
	if got, _ := containerBlock(t, "docs/site/install.md"); got != want {
		t.Errorf("docs/site/install.md: the container job differs from %s\n--- got ---\n%s--- want ---\n%s",
			containerPage, got, want)
	}
}
