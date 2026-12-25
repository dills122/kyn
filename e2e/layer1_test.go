package e2e

import (
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/dills122/kyn/internal/conformance"
	"github.com/dills122/kyn/internal/testrepo"
)

// layer1Row is one related-path row of internal/conformance/data/README.md: the
// fixture tree, the input arguments, and the two facts 02 §4 gives the related
// path a.txt there.
type layer1Row struct {
	dir     string
	input   []string
	state   string
	touched bool
}

// TestLayer1Binary runs every layer 1 cell through check and explain.
func TestLayer1Binary(t *testing.T) {
	t.Run("git", func(t *testing.T) {
		runLayer1(t, conformance.Layer1Git(), 95, layer1GitRows(t), "git", true)
	})
	t.Run("plain", func(t *testing.T) {
		runLayer1(t, conformance.Layer1Plain(), 76, layer1PlainRows(t), "paths", false)
	})
}

// layer1GitRows builds one repository per git row. a.txt has three lines, so
// that git detects its rename.
func layer1GitRows(t *testing.T) map[string]layer1Row {
	t.Helper()
	const related = "a.txt line 1\na.txt line 2\na.txt line 3\n"
	edit := func(r *testrepo.Repo) { r.Write("a.go", "a.go head\n") }

	specs := []struct {
		name    string
		hasTxt  bool // a.txt is on the base
		head    func(r *testrepo.Repo)
		diff    string
		state   string
		touched bool
	}{
		{"present-touched", true, func(r *testrepo.Repo) { edit(r); r.Write("a.txt", related+"a.txt line 4\n") },
			"M\ta.go\nM\ta.txt", "exists", true},
		{"present-untouched", true, edit, "M\ta.go", "exists", false},
		{"removed-delete", true, func(r *testrepo.Repo) { edit(r); r.Remove("a.txt") },
			"M\ta.go\nD\ta.txt", "removed", false},
		{"removed-rename", true, func(r *testrepo.Repo) { edit(r); r.Rename("a.txt", "b.txt") },
			"M\ta.go\nR100\ta.txt\tb.txt", "removed", false},
		{"missing-untouched", false, edit, "M\ta.go", "missing", false},
	}

	rows := map[string]layer1Row{}
	for _, s := range specs {
		r := testrepo.New(t)
		r.Write("a.go", "a.go base\n")
		if s.hasTxt {
			r.Write("a.txt", related)
		}
		base := r.Commit("base")
		r.Ref("refs/remotes/origin/main", base)
		s.head(r)
		head := r.Commit("head")
		if got := r.Git("diff", "--name-status", "-M", base, head); got != s.diff {
			t.Fatalf("row %s: diff = %q, want %q", s.name, got, s.diff)
		}
		rows[s.name] = layer1Row{
			dir:     r.Dir(),
			input:   []string{"--base", "origin/main", "--head", "HEAD"},
			state:   s.state,
			touched: s.touched,
		}
	}
	return rows
}

// layer1PlainRows builds one directory per plain row.
func layer1PlainRows(t *testing.T) map[string]layer1Row {
	t.Helper()
	specs := []struct {
		name    string
		disk    []string
		files   string
		state   string
		touched bool
	}{
		{"present-touched", []string{"a.go", "a.txt"}, "a.go,a.txt", "exists", true},
		{"present-untouched", []string{"a.go", "a.txt"}, "a.go", "exists", false},
		{"missing-touched", []string{"a.go"}, "a.go,a.txt", "missing", true},
		{"missing-untouched", []string{"a.go"}, "a.go", "missing", false},
	}

	rows := map[string]layer1Row{}
	for _, s := range specs {
		dir := t.TempDir()
		writeTree(t, dir, s.disk...)
		rows[s.name] = layer1Row{dir: dir, input: []string{"--files", s.files}, state: s.state, touched: s.touched}
	}
	return rows
}

func runLayer1(
	t *testing.T,
	cells []conformance.Cell,
	want int,
	rows map[string]layer1Row,
	inputMode string,
	removalInfo bool,
) {
	t.Helper()
	var ran atomic.Int32
	// Runs after the parallel cells have finished.
	t.Cleanup(func() {
		if n := int(ran.Load()); n != want {
			t.Errorf("ran %d cells, want %d", n, want)
		}
	})

	for _, c := range cells {
		row, ok := rows[c.Row]
		if !ok {
			t.Fatalf("unknown layer 1 row %q", c.Row)
		}
		name := "skipIf=" + c.SkipIf + "/expect=" + strings.Join(c.Expect, ",") + "/" + c.Row
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ran.Add(1)

			fields := []string{
				`match: "{n}.go"`,
				`related: "{n}.txt"`,
				"flags: [f]",
				"expect: [" + strings.Join(c.Expect, ", ") + "]",
			}
			if c.SkipIf != "" {
				fields = append(fields, "skipIf: "+c.SkipIf)
			}
			config := writeConfig(t, ruleYAML("r", fields...))

			report := func(command string, wantExit int) jsonReport {
				t.Helper()
				args := append([]string{command, "-c", config, "--format", "json"}, row.input...)
				stdout, stderr, code := runKyn(t, row.dir, args)
				if code != wantExit || stderr != "" {
					t.Fatalf("%s: exit = %d, want %d\nstderr: %s\nstdout: %s", command, code, wantExit, stderr, stdout)
				}
				var rep jsonReport
				decode(t, stdout, &rep)
				if rep.InputMode != inputMode || rep.RemovalInfo != removalInfo {
					t.Errorf("%s: inputMode = %q, removalInfo = %t; want %q, %t",
						command, rep.InputMode, rep.RemovalInfo, inputMode, removalInfo)
				}
				if len(rep.Results) != 1 {
					t.Fatalf("%s: %d results, want 1:\n%s", command, len(rep.Results), stdout)
				}
				return rep
			}

			check := report("check", c.Exit)
			if check.OK == nil || *check.OK != (c.Exit == 0) {
				t.Errorf("ok = %v, want %t", deref(check.OK), c.Exit == 0)
			}

			got := check.Results[0]
			if got.Status != c.Status {
				t.Errorf("status = %q, want %q", got.Status, c.Status)
			}
			if !reflect.DeepEqual(got.Reason, optional(c.Reason)) {
				t.Errorf("reason = %v, want %q (absent when empty)", deref(got.Reason), c.Reason)
			}
			if !reflect.DeepEqual(got.Message, optional(c.Message)) {
				t.Errorf("message = %v, want %q (absent when empty)", deref(got.Message), c.Message)
			}
			flags := []string{}
			if c.Flags {
				flags = []string{"f"}
			}
			if got.Flags == nil || !slices.Equal(got.Flags, flags) {
				t.Errorf("flags = %#v, want %#v", got.Flags, flags)
			}
			if deref(got.RelatedState) != row.state || deref(got.Touched) != row.touched {
				t.Errorf("related state = %v, touched = %v; want %q, %t",
					deref(got.RelatedState), deref(got.Touched), row.state, row.touched)
			}
			if got.Trace != nil || got.Why != nil {
				t.Errorf("check result has trace or why")
			}

			explained := report("explain", 0).Results[0]
			if explained.Trace == nil {
				t.Errorf("explain result has no trace")
			}
			explained.Why, explained.Trace = nil, nil
			if !reflect.DeepEqual(explained, got) {
				t.Errorf("explain result differs from check result\nexplain: %+v\ncheck:   %+v", explained, got)
			}
		})
	}
}

// optional is the decoded form of a key that is absent when its value is empty.
func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// deref is *p for a failure message or comparison, or nil when p is nil.
func deref[T any](p *T) any {
	if p == nil {
		return nil
	}
	return *p
}
