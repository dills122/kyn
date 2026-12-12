package conformance

import (
	"reflect"
	"strings"
	"testing"
)

// The layer 1 oracle, written from 02-semantics.md §3-§5 and §9 and
// 04-grammar.md validation rules 6-7 alone. It must not import any
// implementation package (07 Oracles).

// skipIfOrder is the order of skipIf values in the layer 1 data.
var skipIfOrder = []string{"", "missing", "exists", "absent"}

// expectOrder is the 07 Layer 1 table's row order; each set is sorted.
var expectOrder = [][]string{
	{"touched"},
	{"untouched"},
	{"exists"},
	{"absent"},
	{"none"},
	{"exists", "touched"},
	{"absent", "touched"},
	{"exists", "untouched"},
	{"absent", "untouched"},
}

// gitPairs are the four reachable (state, touched) pairs of 02 §4.
var gitPairs = []struct {
	state   string
	touched bool
}{
	{"exists", true},
	{"exists", false},
	{"removed", false},
	{"missing", false},
}

// rowPair maps a layer 1 row to its (state, touched) pair.
var rowPair = map[string]struct {
	state   string
	touched bool
}{
	"present-touched":   {"exists", true},
	"present-untouched": {"exists", false},
	"removed-delete":    {"removed", false},
	"removed-rename":    {"removed", false},
	"missing-untouched": {"missing", false},
	"missing-touched":   {"missing", true}, // plain-path input only
}

// skips reports whether skipIf skips a related path in state (02 §3).
func skips(skipIf, state string) bool {
	switch skipIf {
	case "missing":
		return state == "missing"
	case "exists":
		return state == "exists"
	case "absent":
		return state == "missing" || state == "removed"
	}
	return false
}

// skipReason is the 02 §5 reason code of a skipIf skip.
func skipReason(skipIf string) string {
	return map[string]string{
		"missing": "related_missing",
		"exists":  "related_exists",
		"absent":  "related_absent",
	}[skipIf]
}

// holds reports whether one expect value is true (02 §4).
func holds(value, state string, touched bool) bool {
	switch value {
	case "touched":
		return touched
	case "untouched":
		return !touched && state != "removed"
	case "exists":
		return state == "exists"
	case "absent":
		return state == "removed" || state == "missing"
	case "none":
		return true
	}
	panic("unknown expect value " + value)
}

// cause is the reason a failed expect value gives (02 §5 reason selection).
func cause(value, state string) string {
	switch value {
	case "touched":
		switch state {
		case "removed":
			return "removed"
		case "missing":
			return "missing"
		}
		return "not_touched"
	case "exists":
		if state == "removed" {
			return "removed"
		}
		return "missing"
	case "untouched":
		if state == "removed" {
			return "removed"
		}
		return "touched"
	case "absent":
		return "exists"
	}
	panic("no cause for " + value)
}

// reasonRank is the 02 §5 order among causes of failed assertions.
var reasonRank = map[string]int{"removed": 0, "missing": 1, "not_touched": 2, "touched": 3, "exists": 4}

// generated is the 02 §9 message text after "<ruleId>: <related> ".
var generated = map[string]string{
	"removed":     "was removed by this change",
	"missing":     "does not exist",
	"not_touched": "was not touched",
	"touched":     "was touched",
	"exists":      "exists but must not",
}

func isNone(expect []string) bool { return len(expect) == 1 && expect[0] == "none" }

// accepts applies validation rules 6 and 7 (04 Validation) to a combination.
func accepts(skipIf string, expect []string) bool {
	if isNone(expect) {
		return true // rule 7 exempts none; rule 6 allows absent with none
	}
	if skipIf == "absent" {
		return false // rule 6
	}
	canPass, canFail := false, false
	for _, p := range gitPairs {
		if skips(skipIf, p.state) {
			continue
		}
		all := true
		for _, v := range expect {
			all = all && holds(v, p.state, p.touched)
		}
		if all {
			canPass = true
		} else {
			canFail = true
		}
	}
	return canPass && canFail // rule 7
}

// oracle computes a cell for the fixture rule r (related a.txt, flags [f],
// no authored message) over one (state, touched) pair. Row is left empty.
func oracle(skipIf string, expect []string, state string, touched bool) (accepted bool, c Cell) {
	accepted = accepts(skipIf, expect)
	c = Cell{SkipIf: skipIf, Expect: expect}
	if skips(skipIf, state) {
		c.Status, c.Reason = "skipped", skipReason(skipIf)
		return accepted, c
	}
	c.Flags = true // the rule applied (02 §5)
	if isNone(expect) {
		c.Status = "info"
		return accepted, c
	}
	reason := ""
	for _, v := range expect {
		if holds(v, state, touched) {
			continue
		}
		if r := cause(v, state); reason == "" || reasonRank[r] < reasonRank[reason] {
			reason = r
		}
	}
	if reason == "" {
		c.Status = "pass"
		return accepted, c
	}
	c.Status, c.Reason = "fail", reason
	c.Message = "r: a.txt " + generated[reason]
	c.Exit = 1
	return accepted, c
}

func TestOracleAcceptance(t *testing.T) {
	accepted, rule6 := 0, 0
	for _, s := range skipIfOrder {
		for _, e := range expectOrder {
			if accepts(s, e) {
				accepted++
			} else if s == "absent" {
				rule6++
			}
		}
	}
	if total := len(skipIfOrder) * len(expectOrder); total != 36 || accepted != 19 || rule6 != 8 {
		t.Fatalf("combinations %d, accepted %d, rule 6 rejections %d; want 36, 19, 8",
			total, accepted, rule6)
	}
}

func checkLayer1(t *testing.T, name string, got []Cell, rows []string) {
	t.Helper()
	var want []Cell
	for _, s := range skipIfOrder {
		for _, e := range expectOrder {
			for _, row := range rows {
				p := rowPair[row]
				ok, c := oracle(s, e, p.state, p.touched)
				if !ok {
					break
				}
				c.Row = row
				want = append(want, c)
			}
		}
	}
	if len(got) != len(want) {
		t.Fatalf("%s: %d cells, oracle has %d", name, len(got), len(want))
	}
	for i := range want {
		if !reflect.DeepEqual(got[i], want[i]) {
			t.Errorf("%s cell %d:\n data   %+v\n oracle %+v", name, i, got[i], want[i])
		}
	}
}

func TestLayer1MatchesOracle(t *testing.T) {
	checkLayer1(t, "git", Layer1Git(), RowsGit)
	checkLayer1(t, "plain", Layer1Plain(), RowsPlain)
}

// Removed-by-delete and removed-by-rename are separate fixtures with the same
// result: both rows must exist for every accepted combination.
func TestLayer1BothRemovedRows(t *testing.T) {
	pairs := 0
	git := Layer1Git()
	for i, c := range git {
		if c.Row != "removed-delete" {
			continue
		}
		if i+1 >= len(git) || git[i+1].Row != "removed-rename" {
			t.Fatalf("cell %d: removed-delete not followed by removed-rename", i)
		}
		r := git[i+1]
		r.Row = c.Row
		if !reflect.DeepEqual(c, r) {
			t.Errorf("cell %d: delete and rename differ: %+v vs %+v", i, c, git[i+1])
		}
		pairs++
	}
	if pairs != 19 {
		t.Fatalf("%d removed-delete/removed-rename pairs, want 19", pairs)
	}
}

func findCell(t *testing.T, cells []Cell, skipIf string, expect []string, row string) Cell {
	t.Helper()
	for _, c := range cells {
		if c.SkipIf == skipIf && reflect.DeepEqual(c.Expect, expect) && c.Row == row {
			return c
		}
	}
	t.Fatalf("no cell skipIf=%q expect=%v row=%s", skipIf, expect, row)
	return Cell{}
}

func TestLayer1Pinned(t *testing.T) {
	git, plain := Layer1Git(), Layer1Plain()
	cases := []struct {
		name   string
		cells  []Cell
		skipIf string
		expect []string
		row    string
		want   Cell
	}{
		{"plain untouched on listed missing reports touched", plain, "", []string{"untouched"}, "missing-touched",
			Cell{Status: "fail", Reason: "touched", Message: "r: a.txt was touched", Flags: true, Exit: 1}},
		{"skipIf missing does not skip a deletion", git, "missing", []string{"touched"}, "removed-delete",
			Cell{Status: "fail", Reason: "removed", Message: "r: a.txt was removed by this change", Flags: true, Exit: 1}},
		{"skipIf missing skips never-existed", git, "missing", []string{"touched"}, "missing-untouched",
			Cell{Status: "skipped", Reason: "related_missing"}},
		{"skipIf absent skips a rename away", git, "absent", []string{"none"}, "removed-rename",
			Cell{Status: "skipped", Reason: "related_absent"}},
		{"absent on an existing file", git, "", []string{"absent"}, "present-untouched",
			Cell{Status: "fail", Reason: "exists", Message: "r: a.txt exists but must not", Flags: true, Exit: 1}},
		{"exists+touched on missing reports missing", git, "", []string{"exists", "touched"}, "missing-untouched",
			Cell{Status: "fail", Reason: "missing", Message: "r: a.txt does not exist", Flags: true, Exit: 1}},
		{"skipIf exists absent+untouched on delete", git, "exists", []string{"absent", "untouched"}, "removed-delete",
			Cell{Status: "fail", Reason: "removed", Message: "r: a.txt was removed by this change", Flags: true, Exit: 1}},
	}
	for _, tc := range cases {
		t.Run(strings.ReplaceAll(tc.name, " ", "_"), func(t *testing.T) {
			got := findCell(t, tc.cells, tc.skipIf, tc.expect, tc.row)
			want := tc.want
			want.SkipIf, want.Expect, want.Row = tc.skipIf, tc.expect, tc.row
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("\n got  %+v\n want %+v", got, want)
			}
		})
	}
}
