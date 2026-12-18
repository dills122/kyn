// Package testrepo builds real git repositories from test code. It is test
// support: import it only from _test.go files.
package testrepo

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const fixedDate = "2020-01-01T00:00:00Z"

// Repo is a git repository in a temporary directory.
type Repo struct {
	dir string
	t   testing.TB
}

// New runs `git init -b main` in a fresh t.TempDir().
func New(t testing.TB) *Repo {
	t.Helper()
	r := &Repo{dir: t.TempDir(), t: t}
	r.Git("init", "-b", "main")
	return r
}

// Dir returns the repository's working tree directory.
func (r *Repo) Dir() string { return r.dir }

// Write creates or overwrites path (slash-separated, relative to the repo),
// creating parent directories.
func (r *Repo) Write(path, content string) {
	r.t.Helper()
	full := filepath.Join(r.dir, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		r.t.Fatalf("testrepo: mkdir for %s: %v", path, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		r.t.Fatalf("testrepo: write %s: %v", path, err)
	}
}

// Remove runs `git rm` on path.
func (r *Repo) Remove(path string) {
	r.t.Helper()
	r.Git("rm", "-q", "--", path)
}

// Rename runs `git mv from to`, creating the destination's parent directory.
func (r *Repo) Rename(from, to string) {
	r.t.Helper()
	if err := os.MkdirAll(filepath.Dir(filepath.Join(r.dir, filepath.FromSlash(to))), 0o755); err != nil {
		r.t.Fatalf("testrepo: mkdir for %s: %v", to, err)
	}
	r.Git("mv", "--", from, to)
}

// Symlink creates a symlink at path pointing to target (which may not exist).
// On Windows the test is skipped when symlinks are unavailable (no privilege);
// elsewhere a failure ends the test.
func (r *Repo) Symlink(path, target string) {
	r.t.Helper()
	full := filepath.Join(r.dir, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		r.t.Fatalf("testrepo: mkdir for %s: %v", path, err)
	}
	if err := os.Symlink(target, full); err != nil {
		if runtime.GOOS == "windows" {
			r.t.Skipf("testrepo: symlinks unavailable: %v", err)
		}
		r.t.Fatalf("testrepo: symlink %s: %v", path, err)
	}
}

// Commit stages everything (`git add -A`), commits, and returns the full SHA.
// It uses --allow-empty, so committing with no changes still succeeds.
func (r *Repo) Commit(msg string) string {
	r.t.Helper()
	r.Git("add", "-A")
	r.Git("commit", "-q", "--allow-empty", "-m", msg)
	return r.Git("rev-parse", "HEAD")
}

// Ref points the ref name at sha (`git update-ref`).
func (r *Repo) Ref(name, sha string) {
	r.t.Helper()
	r.Git("update-ref", name, sha)
}

// Checkout checks out rev as a detached HEAD.
func (r *Repo) Checkout(rev string) {
	r.t.Helper()
	r.Git("checkout", "-q", "--detach", rev)
}

// Git runs git in the repository and returns trimmed stdout. A failure ends
// the test with git's stderr.
func (r *Repo) Git(args ...string) string {
	r.t.Helper()
	full := append([]string{
		"-C", r.dir,
		"-c", "core.autocrlf=false",
		"-c", "core.quotePath=false",
		"-c", "commit.gpgsign=false",
	}, args...)
	cmd := exec.Command("git", full...)
	cmd.Env = r.env()
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			r.t.Fatalf("testrepo: git %s: %v\n%s", strings.Join(args, " "), err, stderr.String())
		}
		r.t.Fatalf("testrepo: git %s: %v", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(stdout.String())
}

// env builds a hermetic environment: inherited GIT_* variables (which a git
// hook would set) are dropped, and user and system config are bypassed.
func (r *Repo) env() []string {
	var env []string
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		upper := strings.ToUpper(name)
		if strings.HasPrefix(upper, "GIT_") || upper == "HOME" || upper == "XDG_CONFIG_HOME" || upper == "USERPROFILE" {
			continue
		}
		env = append(env, kv)
	}
	return append(env,
		"HOME="+r.dir,
		"USERPROFILE="+r.dir,
		"XDG_CONFIG_HOME="+r.dir,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=Kyn Test",
		"GIT_AUTHOR_EMAIL=kyn@example.com",
		"GIT_AUTHOR_DATE="+fixedDate,
		"GIT_COMMITTER_NAME=Kyn Test",
		"GIT_COMMITTER_EMAIL=kyn@example.com",
		"GIT_COMMITTER_DATE="+fixedDate,
	)
}
