package changeset

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/dills122/kyn/internal/testrepo"
)

func gitSet(t *testing.T, cwd, base, head string) Set {
	t.Helper()
	s, err := FromGit(cwd, base, head)
	if err != nil {
		t.Fatalf("FromGit: %v", err)
	}
	return s
}

func wantGitErr(t *testing.T, cwd, base, head, substr string) *Error {
	t.Helper()
	_, err := FromGit(cwd, base, head)
	var ce *Error
	if !errors.As(err, &ce) {
		t.Fatalf("want *Error containing %q, got %v", substr, err)
	}
	if ce.Exit != 3 || ce.Source != "" || ce.Line != 0 {
		t.Fatalf("want exit 3, no source/line; got %+v", ce)
	}
	if !strings.Contains(ce.Msg, substr) {
		t.Fatalf("message %q does not contain %q", ce.Msg, substr)
	}
	return ce
}

func skipOnWindows(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("file names with tab, quote, newline or backslash are not valid on Windows")
	}
}

func TestParseGitZMixedStream(t *testing.T) {
	stream := strings.Join([]string{
		"M", "a\tb.go",
		"D", "q\"uote.go",
		"R100", "old\nname.go", "café.go",
		"T", "link",
		"A", "back\\slash.go",
		"R087", "x", "y",
	}, "\x00") + "\x00"
	set, src, err := parseGitZ(stream)
	if err != nil {
		t.Fatal(err)
	}
	wantT := []Change{
		{"a\tb.go", Modified},
		{"café.go", Renamed},
		{"link", Modified},
		{"back\\slash.go", Added},
		{"y", Renamed},
	}
	if !reflect.DeepEqual(set.Touched, wantT) {
		t.Errorf("touched = %#v", set.Touched)
	}
	wantR := []string{"q\"uote.go", "old\nname.go", "x"}
	if !reflect.DeepEqual(set.Removed, wantR) {
		t.Errorf("removed = %#v", set.Removed)
	}
	if src["café.go"] != "old\nname.go" || src["y"] != "x" {
		t.Errorf("renameSrc = %#v", src)
	}
}

func TestParseGitZErrors(t *testing.T) {
	for name, tc := range map[string]struct{ in, want string }{
		"copy":             {"C100\x00a\x00b\x00", `git printed unexpected status "C100"`},
		"unmerged":         {"U\x00a\x00", `git printed unexpected status "U"`},
		"truncated":        {"M\x00", "truncated"},
		"truncated rename": {"R100\x00a\x00", "truncated"},
	} {
		_, _, err := parseGitZ(tc.in)
		if err == nil || !strings.Contains(err.Msg, tc.want) || err.Exit != 3 {
			t.Errorf("%s: got %v", name, err)
		}
	}
	set, _, err := parseGitZ("")
	if err != nil || len(set.Touched) != 0 || !set.RemovalInfo || set.Mode != ModeGit {
		t.Errorf("empty: %+v %v", set, err)
	}
}

func TestFromGitModifyDeleteRename(t *testing.T) {
	r := testrepo.New(t)
	r.Write("a.go", "a1\n")
	r.Write("b.go", "b\n")
	r.Write("old.go", "package old\nfunc F() {}\nfunc G() {}\n")
	base := r.Commit("base")
	r.Write("a.go", "a2\n")
	r.Remove("b.go")
	r.Rename("old.go", "pkg/new.go")
	r.Write("added.go", "n\n")
	r.Commit("head")
	s := gitSet(t, r.Dir(), base, "HEAD")
	want := Set{
		Mode:        ModeGit,
		RemovalInfo: true,
		Touched: []Change{
			{"a.go", Modified}, {"added.go", Added}, {"pkg/new.go", Renamed},
		},
		Removed: []string{"b.go", "old.go"},
	}
	if !reflect.DeepEqual(s, want) {
		t.Errorf("got %#v", s)
	}
}

func TestFromGitEmptyDiff(t *testing.T) {
	r := testrepo.New(t)
	r.Write("a.go", "a\n")
	base := r.Commit("base")
	r.Commit("empty")
	s := gitSet(t, r.Dir(), base, "HEAD")
	if s.Mode != ModeGit || !s.RemovalInfo || len(s.Touched) != 0 || len(s.Removed) != 0 {
		t.Errorf("got %#v", s)
	}
}

func TestFromGitTypeChange(t *testing.T) {
	r := testrepo.New(t)
	r.Write("f", "x\n")
	r.Write("other", "y\n")
	base := r.Commit("base")
	if err := os.Remove(filepath.Join(r.Dir(), "f")); err != nil {
		t.Fatal(err)
	}
	r.Symlink("f", "other")
	r.Commit("head")
	s := gitSet(t, r.Dir(), base, "HEAD")
	if !reflect.DeepEqual(s.Touched, []Change{{"f", Modified}}) || len(s.Removed) != 0 {
		t.Errorf("got %#v", s)
	}
}

func TestFromGitDanglingSymlinkIsPresent(t *testing.T) {
	r := testrepo.New(t)
	r.Write("a", "x\n")
	base := r.Commit("base")
	r.Symlink("dangling", "no-such-target")
	r.Commit("head")
	s := gitSet(t, r.Dir(), base, "HEAD")
	if !reflect.DeepEqual(s.Touched, []Change{{"dangling", Added}}) {
		t.Errorf("got %#v", s)
	}
}

func TestFromGitAwkwardNames(t *testing.T) {
	skipOnWindows(t)
	r := testrepo.New(t)
	r.Write("keep", "k\n")
	base := r.Commit("base")
	names := []string{"a\tb.go", "q\"uote.go", "new\nline.go", "back\\slash.go", "café.go"}
	for _, n := range names {
		r.Write(n, "x\n")
	}
	r.Commit("head")
	s := gitSet(t, r.Dir(), base, "HEAD")
	var got []string
	for _, c := range s.Touched {
		if c.Status != Added {
			t.Errorf("%q status %s", c.Path, c.Status)
		}
		got = append(got, c.Path)
	}
	want := append([]string(nil), names...)
	// byte-wise order
	for i := range want {
		for j := i + 1; j < len(want); j++ {
			if want[j] < want[i] {
				want[i], want[j] = want[j], want[i]
			}
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q want %q", got, want)
	}
}

// Git quotes and C-escapes a non-ASCII path unless asked for -z. Unlike
// TestFromGitAwkwardNames, every name here is valid on Windows.
func TestFromGitNonASCIINames(t *testing.T) {
	r := testrepo.New(t)
	r.Write("old name.txt", "content long enough to be found as a rename\n")
	base := r.Commit("base")
	r.Write("café.go", "x\n")
	r.Write("日本語/テスト.go", "x\n")
	r.Rename("old name.txt", "renamed é.txt")
	r.Commit("head")
	s := gitSet(t, r.Dir(), base, "HEAD")
	want := []Change{
		{Path: "café.go", Status: Added},
		{Path: "renamed é.txt", Status: Renamed},
		{Path: "日本語/テスト.go", Status: Added},
	}
	if !reflect.DeepEqual(s.Touched, want) {
		t.Errorf("got %q want %q", s.Touched, want)
	}
}

// threeCommits: oldest has the handler, base adds its test, head modifies the
// handler.
func threeCommits(t *testing.T) (r *testrepo.Repo, oldest, base, head string) {
	t.Helper()
	r = testrepo.New(t)
	r.Write("handler.go", "h1\n")
	oldest = r.Commit("oldest")
	r.Write("handler_test.go", "t\n")
	base = r.Commit("base")
	r.Write("handler.go", "h2\n")
	head = r.Commit("head")
	return
}

func TestFromGitHeadIdentity(t *testing.T) {
	r, oldest, base, head := threeCommits(t)
	r.Checkout(oldest)
	ce := wantGitErr(t, r.Dir(), base, head, "")
	want := "--head " + head + " is " + head[:7] + " but the working tree is at " + oldest[:7] + "; check out the head, or pass --head HEAD"
	if ce.Msg != want {
		t.Errorf("got %q want %q", ce.Msg, want)
	}
	if ce.Error() != want {
		t.Errorf("Error() = %q", ce.Error())
	}

	r.Checkout(head) // detached
	s := gitSet(t, r.Dir(), base, head)
	if !reflect.DeepEqual(s.Touched, []Change{{"handler.go", Modified}}) {
		t.Errorf("got %#v", s)
	}
	gitSet(t, r.Dir(), base, "HEAD")
}

func TestFromGitHeadCheckedBeforeBase(t *testing.T) {
	r, oldest, _, head := threeCommits(t)
	r.Checkout(oldest)
	_ = wantGitErr(t, r.Dir(), "no-such-base", head, "but the working tree is at")
}

func TestFromGitBadRefs(t *testing.T) {
	r, _, base, _ := threeCommits(t)
	ce := wantGitErr(t, r.Dir(), "no-such-base", "HEAD", "cannot resolve --base no-such-base: ")
	if strings.HasSuffix(ce.Msg, " ") || strings.Contains(ce.Msg, "\n\n") {
		t.Errorf("stderr not trimmed: %q", ce.Msg)
	}
	_ = wantGitErr(t, r.Dir(), base, "no-such-head", "cannot resolve --head no-such-head: ")
	_ = wantGitErr(t, r.Dir(), "-x", "HEAD", `cannot resolve --base -x: a ref cannot begin with "-"`)
	_ = wantGitErr(t, r.Dir(), base, "-x", `cannot resolve --head -x: a ref cannot begin with "-"`)
}

func TestFromGitUnbornHead(t *testing.T) {
	r := testrepo.New(t)
	_ = wantGitErr(t, r.Dir(), "HEAD", "HEAD", "cannot resolve --head HEAD: ")
}

func TestFromGitRestoredRemovalStillRemoved(t *testing.T) {
	r := testrepo.New(t)
	r.Write("gone.go", "g\n")
	r.Write("keep.go", "k\n")
	base := r.Commit("base")
	r.Remove("gone.go")
	r.Commit("head")
	r.Write("gone.go", "back\n") // untracked
	s := gitSet(t, r.Dir(), base, "HEAD")
	if !reflect.DeepEqual(s.Removed, []string{"gone.go"}) || len(s.Touched) != 0 {
		t.Errorf("got %#v", s)
	}
}

func TestFromGitPresence(t *testing.T) {
	setup := func(t *testing.T) (*testrepo.Repo, string) {
		r := testrepo.New(t)
		r.Write("m.go", "m1\n")
		r.Write("old.go", "package old\nfunc F() {}\nfunc G() {}\n")
		base := r.Commit("base")
		r.Write("m.go", "m2\n")
		r.Write("added.go", "a\n")
		r.Rename("old.go", "new.go")
		r.Commit("head")
		return r, base
	}
	for _, tc := range []struct{ rm, msg string }{
		{"added.go", "added.go is added in base...head but is not in the working tree; check out head"},
		{"m.go", "m.go is modified in base...head but is not in the working tree; check out head"},
		{"new.go", "old.go is renamed to new.go in base...head but new.go is not in the working tree; check out head"},
	} {
		r, base := setup(t)
		if err := os.Remove(filepath.Join(r.Dir(), tc.rm)); err != nil {
			t.Fatal(err)
		}
		ce := wantGitErr(t, r.Dir(), base, "HEAD", tc.msg)
		if ce.Msg != tc.msg || ce.Path != tc.rm {
			t.Errorf("got %+v", ce)
		}
	}
}

func TestFromGitSubdirectory(t *testing.T) {
	r := testrepo.New(t)
	r.Write("svc/a.go", "a1\n")
	r.Write("svc/leaving.go", "package x\nfunc F() {}\nfunc G() {}\nfunc H() {}\n")
	r.Write("other/arriving.go", "completely different arriving content\nwith its own lines\nand more of them\n")
	r.Write("other/b.go", "b1\n")
	base := r.Commit("base")
	r.Write("svc/a.go", "a2\n")
	r.Write("other/b.go", "b2\n")
	r.Rename("svc/leaving.go", "other/left.go")
	r.Rename("other/arriving.go", "svc/arrived.go")
	r.Commit("head")
	s := gitSet(t, filepath.Join(r.Dir(), "svc"), base, "HEAD")
	if !reflect.DeepEqual(s.Touched, []Change{{"a.go", Modified}, {"arrived.go", Added}}) {
		t.Errorf("touched %#v", s.Touched)
	}
	if !reflect.DeepEqual(s.Removed, []string{"leaving.go"}) {
		t.Errorf("removed %#v", s.Removed)
	}
}

func shallowClone(t *testing.T, r *testrepo.Repo) string {
	t.Helper()
	src := filepath.ToSlash(r.Dir())
	if !strings.HasPrefix(src, "/") {
		src = "/" + src
	}
	dest := filepath.Join(t.TempDir(), "clone")
	home := t.TempDir()
	env := append(os.Environ(), "HOME="+home, "USERPROFILE="+home, "XDG_CONFIG_HOME="+home, "GIT_CONFIG_NOSYSTEM=1")
	cmd := exec.Command("git", "clone", "-q", "--depth", "1", "file://"+src, dest)
	cmd.Env = env
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("clone: %v\n%s", err, out)
	}
	return dest
}

func TestFromGitShallowCloneNoMergeBase(t *testing.T) {
	r, _, base, _ := threeCommits(t)
	dest := shallowClone(t, r)
	home := t.TempDir()
	cmd := exec.Command("git", "-C", dest, "fetch", "-q", "--depth", "1", "origin", base)
	cmd.Env = append(os.Environ(), "HOME="+home, "USERPROFILE="+home, "XDG_CONFIG_HOME="+home, "GIT_CONFIG_NOSYSTEM=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fetch: %v\n%s", err, out)
	}
	_, err := FromGit(dest, base, "HEAD")
	var ce *Error
	if !errors.As(err, &ce) || ce.Exit != 3 {
		t.Fatalf("want exit 3 *Error, got %v", err)
	}
	if !strings.HasPrefix(ce.Msg, "git diff failed: ") || !strings.Contains(ce.Msg, "no merge base") {
		t.Errorf("got %q", ce.Msg)
	}
}

func TestFromGitShallowCloneBaseNotFetched(t *testing.T) {
	r, _, base, _ := threeCommits(t)
	dest := shallowClone(t, r)
	_, err := FromGit(dest, base, "HEAD")
	var ce *Error
	if !errors.As(err, &ce) || ce.Exit != 3 {
		t.Fatalf("want exit 3 *Error, got %v", err)
	}
	if !strings.HasPrefix(ce.Msg, "cannot resolve --base ") {
		t.Errorf("got %q", ce.Msg)
	}
}

// TestFromGitPresenceOneLine pins that a git-mode presence error stays one
// line when git prints a name containing a newline (-z prints it literally).
func TestFromGitPresenceOneLine(t *testing.T) {
	skipOnWindows(t)
	r := testrepo.New(t)
	r.Write("keep.go", "k\n")
	base := r.Commit("base")
	r.Write("new\nline.go", "n\n")
	r.Commit("head")
	if err := os.Remove(filepath.Join(r.Dir(), "new\nline.go")); err != nil {
		t.Fatal(err)
	}
	want := `"new\nline.go" is added in base...head but is not in the working tree; check out head`
	ce := wantGitErr(t, r.Dir(), base, "HEAD", want)
	if ce.Msg != want || strings.Contains(ce.Error(), "\n") || ce.Path != "new\nline.go" {
		t.Errorf("got %+v", ce)
	}
}
