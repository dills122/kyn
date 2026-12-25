package e2e

// The fixtures of docs/design/v3/07-conformance.md, "Fixtures outside the
// matrix".

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/dills122/kyn/internal/conformance"
	"github.com/dills122/kyn/internal/testrepo"
)

// goTestConfig writes the rule the fixtures share, with any extra fields.
func goTestConfig(t *testing.T, extra ...string) string {
	t.Helper()
	fields := append([]string{
		`match: "**/{name}.go"`,
		`related: "{dir}/{name}_test.go"`,
		"expect: touched",
	}, extra...)
	return writeConfig(t, ruleYAML("go-test", fields...))
}

// writeFiles writes each path with content made of its path and version, so
// that no two files are equal and git detects a change.
func writeFiles(r *testrepo.Repo, version string, paths ...string) {
	for _, p := range paths {
		r.Write(p, p+" "+version+"\n")
	}
}

// gitRefs are the arguments of git mode against origin/main.
func gitRefs(command, config string) []string {
	return []string{command, "-c", config, "--base", "origin/main", "--head", "HEAD", "--format", "json"}
}

// runReport runs kyn and decodes its JSON report, requiring the exit code and
// an empty stderr.
func runReport(t *testing.T, dir string, args []string, stdin string, wantExit int) jsonReport {
	t.Helper()
	stdout, stderr, code := runKynStdin(t, dir, args, stdin)
	if code != wantExit || stderr != "" {
		t.Fatalf("kyn %v: exit = %d, want %d\nstderr: %s\nstdout: %s", args, code, wantExit, stderr, stdout)
	}
	var rep jsonReport
	decode(t, stdout, &rep)
	return rep
}

// wantError runs kyn and requires the exit code, an empty stdout and exactly
// the one stderr line.
func wantError(t *testing.T, dir string, args []string, stdin string, wantExit int, wantStderr string) {
	t.Helper()
	stdout, stderr, code := runKynStdin(t, dir, args, stdin)
	if code != wantExit || stdout != "" || stderr != wantStderr+"\n" {
		t.Errorf("kyn %v: exit = %d, want %d\nstdout: %q\nstderr: %q\nwant:   %q",
			args, code, wantExit, stdout, stderr, wantStderr+"\n")
	}
}

// outcome is one result as "instance status reason relatedState".
func outcome(r jsonResult) string {
	text := func(s *string) string {
		if s == nil {
			return "-"
		}
		return *s
	}
	return r.InstanceName + " " + r.Status + " " + text(r.Reason) + " " + text(r.RelatedState)
}

func wantOutcomes(t *testing.T, rep jsonReport, want ...string) {
	t.Helper()
	var got []string
	for _, r := range rep.Results {
		got = append(got, outcome(r))
	}
	if !slices.Equal(got, want) {
		t.Errorf("results = %q, want %q", got, want)
	}
}

// TestHeadIdentity is the three commits of 02 §6: from the oldest checkout the
// one changed path is present and the test is not, so only the commit
// comparison stops skipIf: missing from skipping the rule.
func TestHeadIdentity(t *testing.T) {
	r := testrepo.New(t)
	writeFiles(r, "v1", "handler.go")
	oldest := r.Commit("handler")
	writeFiles(r, "v1", "handler_test.go")
	base := r.Commit("add its test")
	writeFiles(r, "v2", "handler.go")
	head := r.Commit("modify the handler")
	if got := r.Git("diff", "--name-status", "-M", base, head); got != "M\thandler.go" {
		t.Fatalf("diff = %q", got)
	}
	args := []string{
		"check", "-c", goTestConfig(t, "skipIf: missing"), "--base", base, "--head", head, "--format", "json",
	}

	r.Checkout(oldest)
	if _, err := os.Lstat(filepath.Join(r.Dir(), "handler_test.go")); !os.IsNotExist(err) {
		t.Fatalf("handler_test.go must be absent from the oldest checkout: %v", err)
	}
	wantError(t, r.Dir(), args, "", 3, "--head "+head+" is "+head[:7]+
		" but the working tree is at "+oldest[:7]+"; check out the head, or pass --head HEAD")

	r.Checkout(head)
	wantOutcomes(t, runReport(t, r.Dir(), args, "", 1), "handler fail not_touched exists")
}

// TestRemovalWithFilePresent: the change record decides removed, whatever the
// working tree holds (02 §2).
func TestRemovalWithFilePresent(t *testing.T) {
	r := testrepo.New(t)
	writeFiles(r, "v1", "a.go", "a_test.go")
	r.Ref("refs/remotes/origin/main", r.Commit("base"))
	writeFiles(r, "v2", "a.go")
	r.Remove("a_test.go")
	r.Commit("delete the test")
	writeFiles(r, "restored", "a_test.go")
	if got := r.Git("status", "--porcelain"); got != "?? a_test.go" {
		t.Fatalf("status = %q, want the test restored untracked", got)
	}

	t.Run("git", func(t *testing.T) {
		rep := runReport(t, r.Dir(), gitRefs("check", goTestConfig(t)), "", 1)
		wantOutcomes(t, rep, "a fail removed removed")
	})

	t.Run("name-status", func(t *testing.T) {
		const stream = "M\ta.go\nD\ta_test.go\n"
		withFile, without := t.TempDir(), t.TempDir()
		writeTree(t, withFile, "a.go", "a_test.go")
		writeTree(t, without, "a.go")

		// The removed-delete cells give the status and reason of each
		// combination.
		cells := map[string]conformance.Cell{}
		for _, c := range conformance.Layer1Git() {
			if c.Row == "removed-delete" {
				cells[c.SkipIf+"/"+strings.Join(c.Expect, ",")] = c
			}
		}

		accepted := 0
		for _, combo := range conformance.RuleTable() {
			if !combo.Accepted {
				continue
			}
			accepted++
			key := combo.SkipIf + "/" + strings.Join(combo.Expect, ",")
			t.Run(key, func(t *testing.T) {
				cell, ok := cells[key]
				if !ok {
					t.Fatalf("no removed-delete cell for %s", key)
				}
				fields := []string{
					`match: "**/{name}.go"`,
					`related: "{dir}/{name}_test.go"`,
					"expect: [" + strings.Join(combo.Expect, ", ") + "]",
					"flags: [f]", // expect: none needs a message or flags
				}
				if combo.SkipIf != "" {
					fields = append(fields, "skipIf: "+combo.SkipIf)
				}
				args := []string{
					"explain", "-c", writeConfig(t, ruleYAML("go-test", fields...)),
					"--stdin", "--name-status", "--format", "json",
				}

				present, presentErr, presentCode := runKynStdin(t, withFile, args, stream)
				absent, absentErr, absentCode := runKynStdin(t, without, args, stream)
				if presentCode != 0 || absentCode != 0 || presentErr != "" || absentErr != "" {
					t.Fatalf("exit = %d and %d, want 0\nstderr: %s%s", presentCode, absentCode, presentErr, absentErr)
				}
				if present != absent {
					t.Errorf("output differs with the file on disk\n--- on disk ---\n%s\n--- absent ---\n%s", present, absent)
				}

				var rep jsonReport
				decode(t, present, &rep)
				reason := cell.Reason
				if reason == "" {
					reason = "-"
				}
				wantOutcomes(t, rep, "a "+cell.Status+" "+reason+" removed")
			})
		}
		if accepted != 19 {
			t.Errorf("%d accepted combinations, want 19", accepted)
		}
	})
}

// TestAdditionAbsent: an added path that is not in the tree stops the run, as a
// source and as a related file, so no instance is created (02 §6).
func TestAdditionAbsent(t *testing.T) {
	config := goTestConfig(t)

	cases := []struct {
		role           string
		present, added string
	}{
		{"related", "a.go", "a_test.go"},
		{"source", "a_test.go", "a.go"},
	}
	for _, tc := range cases {
		t.Run("name-status/"+tc.role, func(t *testing.T) {
			dir := t.TempDir()
			writeTree(t, dir, tc.present)
			args := []string{"check", "-c", config, "--stdin", "--name-status", "--format", "json"}
			wantError(t, dir, args, "M\t"+tc.present+"\nA\t"+tc.added+"\n", 2,
				"stdin:2: "+tc.added+" is added in the input but is not in the working tree; check out head")
		})

		t.Run("git/"+tc.role, func(t *testing.T) {
			r := testrepo.New(t)
			writeFiles(r, "v1", tc.present)
			base := r.Commit("base")
			r.Ref("refs/remotes/origin/main", base)
			writeFiles(r, "v2", tc.present)
			writeFiles(r, "v1", tc.added)
			head := r.Commit("add")
			// git diff prints the two lines in path order.
			want := []string{"A\t" + tc.added, "M\t" + tc.present}
			got := strings.Split(r.Git("diff", "--name-status", "-M", base, head), "\n")
			slices.Sort(got)
			if !slices.Equal(got, want) {
				t.Fatalf("diff = %q, want %q", got, want)
			}
			if err := os.Remove(filepath.Join(r.Dir(), tc.added)); err != nil {
				t.Fatal(err)
			}
			wantError(t, r.Dir(), gitRefs("check", config), "", 3,
				tc.added+" is added in base...head but is not in the working tree; check out head")
		})
	}
}

// TestWrongCwdStream: when no listed path exists under --cwd, the message says
// to check it (02 §6).
func TestWrongCwdStream(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, "other.go")
	args := []string{"check", "-c", goTestConfig(t), "--stdin", "--name-status", "--format", "json"}

	stdout, stderr, code := runKynStdin(t, dir, args, "M\tsvc/a.go\nA\tsvc/a_test.go\n")
	const want = "none of the listed paths exists under --cwd "
	if code != 2 || stdout != "" || !strings.HasPrefix(stderr, want) {
		t.Errorf("exit = %d, want 2\nstdout: %q\nstderr: %q, want prefix %q", code, stdout, stderr, want)
	}
}

// TestDanglingSymlink: presence is lstat, so a tracked link to nothing is a
// changed path that is present and a related path that exists (02 §6).
func TestDanglingSymlink(t *testing.T) {
	r := testrepo.New(t)
	writeFiles(r, "v1", "a.go")
	r.Symlink("a_test.go", "no-such-target")
	base := r.Commit("base")
	r.Ref("refs/remotes/origin/main", base)
	writeFiles(r, "v2", "a.go")
	r.Symlink("b.go", "no-such-source")
	head := r.Commit("head")
	if got, want := r.Git("diff", "--name-status", "-M", base, head), "M\ta.go\nA\tb.go"; got != want {
		t.Fatalf("diff = %q, want %q", got, want)
	}

	rep := runReport(t, r.Dir(), gitRefs("check", goTestConfig(t, "skipIf: missing")), "", 1)
	wantOutcomes(t, rep,
		"a fail not_touched exists",         // the dangling related link is not skipped
		"b skipped related_missing missing", // the dangling source link is an instance
	)
	if len(rep.Results) == 2 && !slices.Equal(rep.Results[1].Sources, []string{"b.go"}) {
		t.Errorf("sources = %q, want b.go", rep.Results[1].Sources)
	}
}

// TestSubdirectoryCwd: --relative makes paths relative to --cwd, and a rename
// across its boundary arrives as one half (02 §6).
func TestSubdirectoryCwd(t *testing.T) {
	r := testrepo.New(t)
	r.Write("svc/kyn.config.yaml", ruleYAML("go-test",
		`match: "**/{name}.go"`, `related: "{dir}/{name}_test.go"`, "expect: touched"))
	writeFiles(r, "v1", "svc/moved_out.go", "lib/moved_in.go", "svc/pkg/kept.go")
	base := r.Commit("base")
	r.Ref("refs/remotes/origin/main", base)
	r.Rename("svc/moved_out.go", "lib/moved_out.go")
	r.Rename("lib/moved_in.go", "svc/moved_in.go")
	writeFiles(r, "v2", "svc/pkg/kept.go")
	head := r.Commit("head")
	// From the root both moves are renames; under svc/ they are not.
	root := r.Git("diff", "--name-status", "-M", base, head)
	for _, want := range []string{"R100\tsvc/moved_out.go\tlib/moved_out.go", "R100\tlib/moved_in.go\tsvc/moved_in.go"} {
		if !strings.Contains(root, want) {
			t.Fatalf("diff = %q, want %q in it", root, want)
		}
	}

	args := []string{"check", "--cwd", "svc", "--base", "origin/main", "--head", "HEAD", "--format", "json"}

	stdout, stderr, code := runKyn(t, r.Dir(), append(slices.Clone(args), "--dry-run-resolve"))
	if code != 0 || stderr != "" {
		t.Fatalf("preview: exit = %d, stderr: %s", code, stderr)
	}
	var preview jsonPreview
	decode(t, stdout, &preview)
	if want := []string{"moved_in.go", "pkg/kept.go"}; !slices.Equal(preview.ChangedFiles, want) {
		t.Errorf("changedFiles = %q, want %q", preview.ChangedFiles, want)
	}
	if want := []string{"moved_out.go"}; !slices.Equal(preview.RemovedFiles, want) {
		t.Errorf("removedFiles = %q, want %q", preview.RemovedFiles, want)
	}

	rep := runReport(t, r.Dir(), args, "", 1)
	var sources []string
	for _, res := range rep.Results {
		sources = append(sources, res.Sources...)
	}
	if want := []string{"moved_in.go", "pkg/kept.go"}; !slices.Equal(sources, want) {
		t.Errorf("sources = %q, want %q", sources, want)
	}
}

// TestSourceRename: the check follows the source's current path, so the old
// test left in place does not count (07; 04, the common rule).
func TestSourceRename(t *testing.T) {
	r := testrepo.New(t)
	writeFiles(r, "v1", "old_handler.go", "old_handler_test.go")
	base := r.Commit("base")
	r.Ref("refs/remotes/origin/main", base)
	r.Rename("old_handler.go", "new_handler.go")
	head := r.Commit("rename the handler")
	if got, want := r.Git("diff", "--name-status", "-M", base, head), "R100\told_handler.go\tnew_handler.go"; got != want {
		t.Fatalf("diff = %q, want %q", got, want)
	}

	config := func(t *testing.T, extra ...string) string {
		t.Helper()
		fields := append([]string{
			`match: "**/{name}_handler.go"`,
			`related: "{dir}/{name}_handler_test.go"`,
			"expect: touched",
		}, extra...)
		return writeConfig(t, ruleYAML("handler-test", fields...))
	}
	wantRelated := func(t *testing.T, rep jsonReport) {
		t.Helper()
		if len(rep.Results) != 1 || deref(rep.Results[0].Related) != "new_handler_test.go" {
			t.Errorf("results = %+v, want one with related new_handler_test.go", rep.Results)
		}
	}

	t.Run("skipIf missing", func(t *testing.T) {
		rep := runReport(t, r.Dir(), gitRefs("check", config(t, "skipIf: missing")), "", 0)
		wantOutcomes(t, rep, "new skipped related_missing missing")
		wantRelated(t, rep)
	})

	t.Run("strict", func(t *testing.T) {
		path := config(t)
		rep := runReport(t, r.Dir(), gitRefs("check", path), "", 1)
		wantOutcomes(t, rep, "new fail missing missing")
		wantRelated(t, rep)

		stdout, stderr, code := runKyn(t, r.Dir(),
			[]string{"check", "-c", path, "--base", "origin/main", "--head", "HEAD"})
		const want = "\n  Reason:   does not exist\n"
		if code != 1 || stderr != "" || !strings.Contains(stdout, want) {
			t.Errorf("text: exit = %d, stderr = %q, want %q in:\n%s", code, stderr, want, stdout)
		}
	})
}

// TestExitCodes reaches each exit code (07, Observables).
func TestExitCodes(t *testing.T) {
	// invalidCase runs a corpus case as its case.json describes it.
	invalidCase := func(t *testing.T, name string) {
		t.Helper()
		for _, c := range conformance.Invalid() {
			if c.Name != name {
				continue
			}
			dir := t.TempDir()
			writeTree(t, dir, c.Disk...)
			if err := os.WriteFile(filepath.Join(dir, "kyn.config.yaml"), c.Config, 0o644); err != nil {
				t.Fatal(err)
			}
			wantError(t, dir, c.Args, "", c.Exit, c.Stderr)
			return
		}
		t.Fatalf("no invalid case %q", name)
	}

	// edgeBlankRepo has a changed source whose name begins with a blank, which
	// the rule matches.
	edgeBlankRepo := func(t *testing.T) *testrepo.Repo {
		t.Helper()
		if runtime.GOOS == "windows" {
			t.Skip("no file name with an edge blank on Windows")
		}
		r := testrepo.New(t)
		writeFiles(r, "v1", " a.go")
		r.Ref("refs/remotes/origin/main", r.Commit("base"))
		writeFiles(r, "v2", " a.go")
		r.Commit("head")
		return r
	}
	const notClean = `rule "go-test": match: " a.go" is selected as a source but is not a clean path ` +
		`(segment " a.go" has leading or trailing whitespace); rename the file, or exclude it from that rule`

	t.Run("0 pass", func(t *testing.T) {
		dir := t.TempDir()
		writeTree(t, dir, "a.go", "a_test.go")
		args := []string{"check", "-c", goTestConfig(t), "--files", "a.go,a_test.go", "--format", "json"}
		wantOutcomes(t, runReport(t, dir, args, "", 0), "a pass - exists")
	})

	t.Run("1 fail", func(t *testing.T) {
		r := scenarioRepo(t)
		rep := runReport(t, r.Dir(), gitRefs("check", "kyn.config.yaml"), "", 1)
		wantOutcomes(t, rep,
			"internal/orders/order_handler fail removed removed",
			"src/ui/button skipped related_missing missing",
		)
	})

	t.Run("2 bad config", func(t *testing.T) {
		invalidCase(t, "doc-version-2")
	})

	t.Run("2 rule 9", func(t *testing.T) {
		invalidCase(t, "r9-overlap")
	})

	t.Run("2 path outside cwd", func(t *testing.T) {
		dir := t.TempDir()
		args := []string{"check", "-c", goTestConfig(t), "--files", "../x"}
		stdout, stderr, code := runKyn(t, dir, args)
		if code != 2 || stdout != "" || !strings.Contains(stderr, "../x") {
			t.Errorf("exit = %d, want 2\nstdout: %q\nstderr: %q", code, stdout, stderr)
		}
	})

	t.Run("3 bad ref", func(t *testing.T) {
		r := scenarioRepo(t)
		stdout, stderr, code := runKyn(t, r.Dir(), []string{"check", "--base", "nope", "--head", "HEAD"})
		const want = "cannot resolve --base nope: "
		if code != 3 || stdout != "" || !strings.HasPrefix(stderr, want) {
			t.Errorf("exit = %d, want 3\nstdout: %q\nstderr: %q, want prefix %q", code, stdout, stderr, want)
		}
	})

	t.Run("3 path missing from the tree", func(t *testing.T) {
		r := testrepo.New(t)
		writeFiles(r, "v1", "a.go")
		r.Ref("refs/remotes/origin/main", r.Commit("base"))
		writeFiles(r, "v2", "a.go")
		r.Commit("head")
		if err := os.Remove(filepath.Join(r.Dir(), "a.go")); err != nil {
			t.Fatal(err)
		}
		wantError(t, r.Dir(), gitRefs("check", goTestConfig(t)), "", 3,
			"a.go is modified in base...head but is not in the working tree; check out head")
	})

	t.Run("3 edge blank source in git mode", func(t *testing.T) {
		r := edgeBlankRepo(t)
		wantError(t, r.Dir(), gitRefs("check", goTestConfig(t)), "", 3, notClean)
	})

	t.Run("2 edge blank source supplied", func(t *testing.T) {
		r := edgeBlankRepo(t)
		list := filepath.Join(t.TempDir(), "changed.txt")
		if err := os.WriteFile(list, []byte(" a.go\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		args := []string{"check", "-c", goTestConfig(t), "--files-from", list, "--format", "json"}
		wantError(t, r.Dir(), args, "", 2, notClean)
	})
}
