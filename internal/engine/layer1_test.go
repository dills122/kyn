package engine_test

import (
	"strings"
	"testing"

	"github.com/dills122/kyn/internal/changeset"
	"github.com/dills122/kyn/internal/conformance"
	"github.com/dills122/kyn/internal/engine"
)

// layer1Config is the README fixture rule: r, match {n}.go, related {n}.txt,
// flags [f], the given skipIf ("" for none) and expect.
func layer1Config(skipIf string, expect []string) string {
	var b strings.Builder
	b.WriteString("version: 3\nrules:\n  r:\n    match: \"{n}.go\"\n    related: \"{n}.txt\"\n    flags: [f]\n")
	b.WriteString("    expect: [" + strings.Join(expect, ", ") + "]\n")
	if skipIf != "" {
		b.WriteString("    skipIf: " + skipIf + "\n")
	}
	return b.String()
}

// layer1Row builds the change set and the disk of a layer 1 row. git selects
// the git-mode rows, else the plain-path rows.
func layer1Row(t *testing.T, git bool, row string) (changeset.Set, func(string) (bool, error)) {
	t.Helper()
	if git {
		switch row {
		case "present-touched":
			return gitSet(modified("a.go", "a.txt"), nil), diskSet("a.go", "a.txt")
		case "present-untouched":
			return gitSet(modified("a.go"), nil), diskSet("a.go", "a.txt")
		case "removed-delete":
			return gitSet(modified("a.go"), []string{"a.txt"}), diskSet("a.go")
		case "removed-rename":
			touched := append(modified("a.go"), changeset.Change{Path: "b.txt", Status: changeset.Renamed})
			return gitSet(touched, []string{"a.txt"}), diskSet("a.go", "b.txt")
		case "missing-untouched":
			return gitSet(modified("a.go"), nil), diskSet("a.go")
		}
	} else {
		switch row {
		case "present-touched":
			return plainSet("a.go", "a.txt"), diskSet("a.go", "a.txt")
		case "present-untouched":
			return plainSet("a.go"), diskSet("a.go", "a.txt")
		case "missing-touched":
			return plainSet("a.go", "a.txt"), diskSet("a.go")
		case "missing-untouched":
			return plainSet("a.go"), diskSet("a.go")
		}
	}
	t.Fatalf("unknown layer 1 row %q (git %v)", row, git)
	return changeset.Set{}, nil
}

// layer1Run resolves and evaluates the fixture rule on one row, with
// --fail-on error, and returns the run and its one result.
func layer1Run(t *testing.T, git bool, skipIf string, expect []string, row string) (*engine.Run, engine.Result) {
	t.Helper()
	p := parse(t, layer1Config(skipIf, expect))
	set, exists := layer1Row(t, git, row)
	opt := engine.Options{Cwd: t.TempDir(), Exists: exists}
	res, err := engine.Resolve(p, set, opt)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	run := engine.Evaluate(res, opt)
	if len(run.Results) != 1 {
		t.Fatalf("%d results, want 1: %+v", len(run.Results), run.Results)
	}
	return run, run.Results[0]
}

func cellName(c conformance.Cell) string {
	s := c.SkipIf
	if s == "" {
		s = "never"
	}
	return "skipIf=" + s + "/expect=" + strings.Join(c.Expect, ",") + "/" + c.Row
}

func runLayer1(t *testing.T, git bool, cells []conformance.Cell, want int) {
	ran := 0
	for _, c := range cells {
		c := c
		t.Run(cellName(c), func(t *testing.T) {
			run, r := layer1Run(t, git, c.SkipIf, c.Expect, c.Row)
			if string(r.Status) != c.Status || string(r.Reason) != c.Reason || r.Message != c.Message {
				t.Errorf("result = %s/%q/%q, want %s/%q/%q", r.Status, r.Reason, r.Message, c.Status, c.Reason, c.Message)
			}
			if r.Flags == nil {
				t.Errorf("Result.Flags is nil")
			}
			if got := len(r.Flags) > 0; got != c.Flags {
				t.Errorf("flags added = %v (%v), want %v", got, r.Flags, c.Flags)
			}
			if run.Exit != c.Exit {
				t.Errorf("exit = %d, want %d", run.Exit, c.Exit)
			}
		})
		ran++
	}
	if ran != want {
		t.Fatalf("ran %d cells, want %d", ran, want)
	}
}

func TestLayer1Git(t *testing.T) { runLayer1(t, true, conformance.Layer1Git(), 95) }

func TestLayer1Plain(t *testing.T) { runLayer1(t, false, conformance.Layer1Plain(), 76) }

// TestLayer1Positive is 07's "Required assertions", stated positively over the
// fixture rather than read from the cells.
func TestLayer1Positive(t *testing.T) {
	removedRows := []string{"removed-delete", "removed-rename"}
	ex := func(v ...string) []string { return v }

	t.Run("removed rows apply under skipIf missing and exists", func(t *testing.T) {
		for _, tc := range []struct {
			skipIf string
			expect []string
		}{
			{"missing", ex("touched")},
			{"missing", ex("untouched")},
			{"missing", ex("exists")},
			{"missing", ex("none")},
			{"exists", ex("untouched")},
			{"exists", ex("none")},
			{"exists", ex("absent", "untouched")},
		} {
			for _, row := range removedRows {
				_, r := layer1Run(t, true, tc.skipIf, tc.expect, row)
				if r.Status == engine.StatusSkipped {
					t.Errorf("skipIf %s, expect %v, %s: skipped (%s), want applied", tc.skipIf, tc.expect, row, r.Reason)
				}
				if r.Trace.SkipIf == nil || r.Trace.SkipIf.Skipped || r.Trace.SkipIf.State != engine.StateRemoved {
					t.Errorf("skipIf %s, expect %v, %s: trace %+v, want applied on removed", tc.skipIf, tc.expect, row, r.Trace.SkipIf)
				}
			}
		}
	})

	t.Run("skipIf missing with expect touched fails on removed rows", func(t *testing.T) {
		for _, row := range removedRows {
			run, r := layer1Run(t, true, "missing", ex("touched"), row)
			if r.Status != engine.StatusFail || r.Reason != engine.ReasonRemoved || r.Message != "r: a.txt was removed by this change" || run.Exit != 1 {
				t.Errorf("%s: %s/%s %q exit %d, want fail/removed, exit 1", row, r.Status, r.Reason, r.Message, run.Exit)
			}
		}
	})

	t.Run("each skipIf skips exactly its states", func(t *testing.T) {
		rows := []string{"present-touched", "present-untouched", "removed-delete", "removed-rename", "missing-untouched"}
		for _, tc := range []struct {
			skipIf string
			skips  map[string]engine.Reason
		}{
			{"missing", map[string]engine.Reason{"missing-untouched": engine.ReasonRelatedMissing}},
			{"exists", map[string]engine.Reason{"present-touched": engine.ReasonRelatedExists, "present-untouched": engine.ReasonRelatedExists}},
			{"absent", map[string]engine.Reason{"removed-delete": engine.ReasonRelatedAbsent, "removed-rename": engine.ReasonRelatedAbsent, "missing-untouched": engine.ReasonRelatedAbsent}},
		} {
			for _, row := range rows {
				_, r := layer1Run(t, true, tc.skipIf, ex("none"), row)
				want, skip := tc.skips[row]
				if skip && (r.Status != engine.StatusSkipped || r.Reason != want) {
					t.Errorf("skipIf %s, %s: %s/%s, want skipped/%s", tc.skipIf, row, r.Status, r.Reason, want)
				}
				if !skip && r.Status != engine.StatusInfo {
					t.Errorf("skipIf %s, %s: %s/%s, want info", tc.skipIf, row, r.Status, r.Reason)
				}
			}
		}
	})

	t.Run("expect untouched fails on both removed rows", func(t *testing.T) {
		for _, skipIf := range []string{"", "missing", "exists"} {
			for _, row := range removedRows {
				_, r := layer1Run(t, true, skipIf, ex("untouched"), row)
				if r.Status != engine.StatusFail || r.Reason != engine.ReasonRemoved {
					t.Errorf("skipIf %q, %s: %s/%s, want fail/removed", skipIf, row, r.Status, r.Reason)
				}
			}
		}
	})

	t.Run("none: applied is info with flags, skipped has none", func(t *testing.T) {
		applied, skipped := 0, 0
		for _, skipIf := range []string{"", "missing", "exists", "absent"} {
			for _, row := range conformance.RowsGit {
				run, r := layer1Run(t, true, skipIf, ex("none"), row)
				switch r.Status {
				case engine.StatusSkipped:
					skipped++
					if len(r.Flags) != 0 || len(run.Flags) != 0 {
						t.Errorf("skipIf %q, %s: skipped with flags %v / %v", skipIf, row, r.Flags, run.Flags)
					}
				case engine.StatusInfo:
					applied++
					if strings.Join(r.Flags, ",") != "f" || strings.Join(run.Flags, ",") != "f" || r.Reason != "" || r.Message != "" || run.Exit != 0 {
						t.Errorf("skipIf %q, %s: info with flags %v / %v, reason %q, message %q, exit %d", skipIf, row, r.Flags, run.Flags, r.Reason, r.Message, run.Exit)
					}
				default:
					t.Errorf("skipIf %q, %s: %s, want info or skipped", skipIf, row, r.Status)
				}
			}
		}
		if applied == 0 || skipped == 0 {
			t.Errorf("applied %d, skipped %d: want both", applied, skipped)
		}
	})

	t.Run("flags on pass and fail, never on skip", func(t *testing.T) {
		for _, tc := range []struct {
			skipIf, row string
			status      engine.Status
		}{
			{"", "present-touched", engine.StatusPass},
			{"", "present-untouched", engine.StatusFail},
			{"missing", "missing-untouched", engine.StatusSkipped},
		} {
			_, r := layer1Run(t, true, tc.skipIf, ex("touched"), tc.row)
			if r.Status != tc.status || (len(r.Flags) > 0) == (tc.status == engine.StatusSkipped) {
				t.Errorf("%s: %s with flags %v, want %s", tc.row, r.Status, r.Flags, tc.status)
			}
		}
	})

	t.Run("reason is the earliest failed cause", func(t *testing.T) {
		// [exists, touched] on a missing path: both fail (missing, missing).
		_, r := layer1Run(t, true, "", ex("exists", "touched"), "missing-untouched")
		if r.Reason != engine.ReasonMissing {
			t.Errorf("[exists, touched] missing: reason %s, want missing", r.Reason)
		}
		// [absent, untouched] on a present touched path: exists and touched
		// fail; touched comes first.
		_, r = layer1Run(t, true, "", ex("absent", "untouched"), "present-touched")
		if r.Reason != engine.ReasonTouched {
			t.Errorf("[absent, untouched] present-touched: reason %s, want touched", r.Reason)
		}
		if len(r.Trace.Expect) != 2 || r.Trace.Expect[0].Cause != engine.ReasonExists || r.Trace.Expect[1].Cause != engine.ReasonTouched {
			t.Errorf("trace = %+v, want absent: exists, untouched: touched", r.Trace.Expect)
		}
		// untouched on a listed missing path (plain input) is touched.
		_, r = layer1Run(t, false, "", ex("untouched"), "missing-touched")
		if r.Reason != engine.ReasonTouched {
			t.Errorf("plain untouched missing-touched: reason %s, want touched", r.Reason)
		}
	})
}
