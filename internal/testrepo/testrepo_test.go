package testrepo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRepoRoundTrip(t *testing.T) {
	r := New(t)
	r.Write("a.go", "package a\n")
	c1 := r.Commit("add a")
	r.Rename("a.go", "b.go")
	c2 := r.Commit("rename a to b")

	if got, want := r.Git("diff", "--name-status", "-M", c1, c2), "R100\ta.go\tb.go"; got != want {
		t.Fatalf("diff = %q, want %q", got, want)
	}
	if len(c1) != 40 || c1 == c2 {
		t.Fatalf("unexpected SHAs %q %q", c1, c2)
	}
}

func TestRepoHelpers(t *testing.T) {
	r := New(t)
	r.Write("dir/sub/x.txt", "x")
	c1 := r.Commit("add x")
	r.Ref("refs/heads/topic", c1)
	r.Remove("dir/sub/x.txt")
	r.Write("y.txt", "y")
	c2 := r.Commit("remove x, add y")
	if got := r.Git("rev-parse", "topic"); got != c1 {
		t.Fatalf("topic = %q, want %q", got, c1)
	}
	r.Checkout(c1)
	if got := r.Git("rev-parse", "HEAD"); got != c1 {
		t.Fatalf("HEAD = %q, want %q", got, c1)
	}
	if _, err := os.Stat(filepath.Join(r.Dir(), "dir", "sub", "x.txt")); err != nil {
		t.Fatalf("x.txt not restored: %v", err)
	}
	if c1 == c2 {
		t.Fatal("commits should differ")
	}
	// Empty commits are allowed.
	if sha := r.Commit("empty"); len(sha) != 40 {
		t.Fatalf("empty commit sha = %q", sha)
	}
}

func TestRepoReproducible(t *testing.T) {
	mk := func() string {
		r := New(t)
		r.Write("a.txt", "a")
		return r.Commit("m")
	}
	if a, b := mk(), mk(); a != b {
		t.Fatalf("commits differ: %s vs %s", a, b)
	}
}

func TestRepoSymlink(t *testing.T) {
	r := New(t)
	r.Symlink("link", "does-not-exist")
	r.Commit("add dangling link")
	fi, err := os.Lstat(filepath.Join(r.Dir(), "link"))
	if err != nil {
		t.Fatalf("lstat: %v", err)
	}
	if fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("not a symlink: %v", fi.Mode())
	}
	if got := r.Git("ls-files", "-s", "link"); !strings.HasPrefix(got, "120000") {
		t.Fatalf("link not tracked as symlink (want mode 120000): %q", got)
	}
}
