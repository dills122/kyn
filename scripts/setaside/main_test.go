package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/dills122/kyn/internal/testrepo"
)

func buildKyn(t *testing.T) string {
	t.Helper()
	kyn := filepath.Join(t.TempDir(), "kyn")
	if runtime.GOOS == "windows" {
		kyn += ".exe"
	}
	if out, err := exec.Command("go", "build", "-o", kyn, "../../cmd/kyn").CombinedOutput(); err != nil {
		t.Fatalf("build kyn: %v\n%s", err, out)
	}
	return kyn
}

// One commit changes a real test and a production class whose name ends in
// Test. Only the production class needs classification by hand.
func TestReplayAndReport(t *testing.T) {
	kyn := buildKyn(t)
	r := testrepo.New(t)
	r.Write("src/Order.kt", "1")
	r.Write("src/OrderTest.kt", "1")
	r.Commit("base")
	r.Write("src/OrderTest.kt", "2")
	r.Write("src/exp/ABTest.kt", "production")
	r.Commit("change")
	r.Write("src/Order.kt", "2")
	head := r.Commit("source only")
	r.Git("update-ref", "refs/remotes/origin/HEAD", head)

	out := filepath.Join(t.TempDir(), "fixture.jsonl")
	run := func() {
		t.Helper()
		if err := replay(r.Dir(), kyn, out, "", 0, []string{"rules/jvm.yaml", "rules/go.yaml"}); err != nil {
			t.Fatal(err)
		}
	}
	run()
	first, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	run() // resuming a finished replay adds nothing
	if second, _ := os.ReadFile(out); string(second) != string(first) {
		t.Errorf("second replay changed the output:\n%s", second)
	}

	report := func(args ...string) string {
		t.Helper()
		var b strings.Builder
		if err := reportCmd(append(args, out), &b); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	const want = "fixture\tkt-beside\tsrc/exp/ABTest.kt\n"
	if got := report("-list"); got != want {
		t.Errorf("to classify by hand = %q, want %q", got, want)
	}

	prod := filepath.Join(t.TempDir(), "production.tsv")
	if err := os.WriteFile(prod, []byte(want), 0o644); err != nil {
		t.Fatal(err)
	}
	got := report("-production", prod)
	for _, row := range []string{
		"| fixture | go | 2 | 0 | 0 / 0 / 0 | 0 | 0 | 0 | none | go-test |",
		"| fixture | jvm | 2 | 1 | 1 / 0 / 0 | 2 | 1 | 1 | none | java-beside, java-mirrored, kt-mirrored |",
		"| fixture | kt-beside | 1 | 3 | 2 | 1 | 1 | 33.33% |",
	} {
		if !strings.Contains(got, row) {
			t.Errorf("report lacks %q:\n%s", row, got)
		}
	}
}

// A path set aside without a source in any commit is listed, whether its source
// existed in a later commit (late), in an earlier one (early), or both (both).
// One whose source existed every time (always) is not.
func TestListsPathThatLackedASourceOnce(t *testing.T) {
	kyn := buildKyn(t)
	r := testrepo.New(t)
	r.Write("early/A.kt", "1")
	r.Write("both/A.kt", "1")
	r.Write("always/A.kt", "1")
	r.Commit("base")
	change := func(content string) {
		for _, dir := range []string{"late", "early", "both", "always"} {
			r.Write(dir+"/ATest.kt", content)
		}
		r.Commit(content)
	}
	change("first: late has no source")
	r.Write("late/A.kt", "1")
	r.Remove("early/A.kt")
	r.Remove("both/A.kt")
	change("second: early and both have no source")
	r.Write("both/A.kt", "2")
	change("third: only early has no source")
	r.Ref("refs/remotes/origin/HEAD", r.Git("rev-parse", "HEAD"))

	out := filepath.Join(t.TempDir(), "fixture.jsonl")
	if err := replay(r.Dir(), kyn, out, "", 0, []string{"rules/jvm.yaml"}); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	if err := reportCmd([]string{"-list", out}, &b); err != nil {
		t.Fatal(err)
	}
	const want = "fixture\tkt-beside\tboth/ATest.kt\n" +
		"fixture\tkt-beside\tearly/ATest.kt\n" +
		"fixture\tkt-beside\tlate/ATest.kt\n"
	if got := b.String(); got != want {
		t.Errorf("to classify by hand:\n%swant:\n%s", got, want)
	}
}

func TestStopKind(t *testing.T) {
	for msg, want := range map[string]string{
		`rule "r": match: "a.go" matches two match globs with different bindings: x`:                                   "rule 9",
		`rule "r": related "{n}.go" resolves to "a.go" for the source "a.go", so a file would be related to itself; x`: "rule 10",
		`rule "r": related "{n}/x" resolves to "../x" for the source "..y", which is not a clean path (x); y`:          "rule 11",
		`invalid config: kyn.config.yaml:1:1: x`:                                                                       "other",
	} {
		if got := stopKind(msg); got != want {
			t.Errorf("stopKind(%q) = %q, want %q", msg, got, want)
		}
	}
}
