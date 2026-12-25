package render

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"unicode"

	"github.com/dills122/kyn/internal/changeset"
	"github.com/dills122/kyn/internal/conformance"
	"github.com/dills122/kyn/internal/engine"
	"github.com/dills122/kyn/internal/policy"
)

func TestTextGoldens(t *testing.T) {
	for _, g := range goldens(t, "check-text", "check-text-show-passes", "explain-text", "preview-text") {
		t.Run(g.Name, func(t *testing.T) { checkGolden(t, g) })
	}
}

// change is one source with the given status.
func change(p string, s changeset.Status) changeset.Change {
	return changeset.Change{Path: p, Status: s}
}

// textRun is a run in the given mode holding the given results, with nil
// lists everywhere the renderer must still cope.
func textRun(mode changeset.Mode, headline string, sum engine.Summary, results ...engine.Result) *engine.Run {
	return &engine.Run{Mode: mode, RemovalInfo: mode != changeset.ModePaths, HeadlineText: headline, Summary: sum, Results: results}
}

func TestTextForms(t *testing.T) {
	touch := &policy.Rule{ID: "r", Severity: "error", Expect: []policy.Assertion{"touched"}}
	two := &policy.Rule{ID: "r", Severity: "warn", Expect: []policy.Assertion{"exists", "touched"}, Flags: []string{"a", "b"}, Why: "Keep them together."}
	note := &policy.Rule{ID: "note", Severity: "info", Expect: []policy.Assertion{"none"}, Message: "heads up"}
	ct := &policy.Rule{ID: "r", Severity: "error", Expect: []policy.Assertion{"touched"}, ChangeType: []policy.ChangeType{"added", "renamed"}, SkipIf: "missing"}
	ctOne := &policy.Rule{ID: "r", Severity: "error", Expect: []policy.Assertion{"touched"}, ChangeType: []policy.ChangeType{"added"}, SkipIf: "missing"}
	gateExists := &policy.Rule{ID: "r", Severity: "error", Expect: []policy.Assertion{"touched"}, SkipIf: "exists"}

	twoSources := engine.Result{
		Instance: engine.Instance{Rule: touch, Name: "a", Sources: []changeset.Change{change("a.go", changeset.Modified), change("a.ts", changeset.Added)}, Related: "a_test.go", State: engine.StateMissing},
		Status:   engine.StatusFail, Reason: engine.ReasonMissing, Message: "r: a_test.go does not exist", Flags: []string{},
	}
	flagged := engine.Result{
		Instance: engine.Instance{Rule: two, Name: "a", Sources: []changeset.Change{change("a.go", changeset.Modified)}, Related: "a.txt", State: engine.StateExists},
		Status:   engine.StatusFail, Reason: engine.ReasonNotTouched, Message: "r: a.txt was not touched", Flags: []string{"a", "b"},
		Trace: engine.Trace{Expect: []engine.ExpectTrace{{Value: "exists", Passed: true}, {Value: "touched", Cause: engine.ReasonNotTouched}}},
	}
	info := engine.Result{
		Instance: engine.Instance{Rule: note, Name: "pkg/x", Sources: []changeset.Change{change("pkg/x/a.go", changeset.Modified)}},
		Status:   engine.StatusInfo, Message: "heads up", Flags: []string{},
		Trace: engine.Trace{Expect: []engine.ExpectTrace{{Value: "none", Passed: true}}},
	}
	ctMatched := engine.Result{
		Instance: engine.Instance{Rule: ct, Name: "a", Sources: []changeset.Change{change("a.go", changeset.Added)}, Related: "a_test.go", State: engine.StateExists, Touched: true},
		Status:   engine.StatusPass, Flags: []string{},
		Trace: engine.Trace{
			ChangeType: &engine.ChangeTypeTrace{Value: []policy.ChangeType{"added", "renamed"}, Matched: true},
			SkipIf:     &engine.SkipIfTrace{Value: "missing", State: engine.StateExists},
			Expect:     []engine.ExpectTrace{{Value: "touched", Passed: true}},
		},
	}
	ctMixed := engine.Result{
		Instance: engine.Instance{Rule: ctOne, Name: "a", Sources: []changeset.Change{change("a.go", changeset.Renamed), change("b.go", changeset.Modified), change("c.go", changeset.Modified)}, Related: "a_test.go", State: engine.StateMissing},
		Status:   engine.StatusSkipped, Reason: engine.ReasonChangeType, Flags: []string{},
		Trace: engine.Trace{
			ChangeType: &engine.ChangeTypeTrace{Value: []policy.ChangeType{"added"}},
			SkipIf:     &engine.SkipIfTrace{Value: "missing", State: engine.StateMissing, Skipped: true},
			Expect:     []engine.ExpectTrace{},
		},
	}
	skipExists := engine.Result{
		Instance: engine.Instance{Rule: gateExists, Name: "a", Sources: []changeset.Change{change("a.go", changeset.Modified)}, Related: "a.txt", State: engine.StateExists},
		Status:   engine.StatusSkipped, Reason: engine.ReasonRelatedExists, Flags: []string{},
		Trace: engine.Trace{SkipIf: &engine.SkipIfTrace{Value: "exists", State: engine.StateExists, Skipped: true}, Expect: []engine.ExpectTrace{}},
	}

	multi := &policy.Rule{ID: "r", Severity: "error", Expect: []policy.Assertion{"touched"}, Message: "first\nsecond\n", Why: "one\ntwo\n"}
	authored := engine.Result{
		Instance: engine.Instance{Rule: multi, Name: "a", Sources: []changeset.Change{change("a.go", changeset.Modified)}, Related: "a_test.go", State: engine.StateMissing},
		Status:   engine.StatusFail, Reason: engine.ReasonMissing, Message: "first\nsecond\n", Flags: []string{},
		Trace: engine.Trace{Expect: []engine.ExpectTrace{{Value: "touched", Cause: engine.ReasonMissing}}},
	}
	tabbed := authored
	tabbed.Message = "plain line\na\tb"

	gapped := &policy.Rule{ID: "r", Severity: "error", Expect: []policy.Assertion{"touched"}, Message: "first\n\nthird", Why: "one\n\nthree"}
	blankLine := authored
	blankLine.Rule, blankLine.Message = gapped, "first\n\nthird"

	// R12: a flag must not forge a line of its own.
	forged := &policy.Rule{ID: "r", Severity: "warn", Expect: []policy.Assertion{"touched"}, Flags: []string{"a\nInstance: fake", "b"}}
	forgedFlag := flagged
	forgedFlag.Rule, forgedFlag.Flags = forged, []string{"a\nInstance: fake", "b"}
	forgedRun := textRun(changeset.ModeGit, "NON-BLOCKING", engine.Summary{Evaluated: 1, Failed: 1, Warnings: 1}, forgedFlag)
	forgedRun.Flags = []string{"a\nInstance: fake", "b"}

	// Decision 8: a name can carry a Unicode format character (U+202E).
	bidiName := twoSources
	bidiName.Name = "a\u202eb"

	oddTemplate := textRun(changeset.ModePaths, "PASS (nothing matched)", engine.Summary{Empty: true})
	oddTemplate.SetAside = []engine.SetAside{{RuleID: "r", Path: "a_test.go", Template: "{dir}/{name}\u202e_test.go"}}

	bidiPreview := &engine.Preview{
		Mode: changeset.ModeGit, RemovalInfo: true,
		ChangedFiles: []string{"a\u202eb.go", "x\u202e_test.go"}, RemovedFiles: []string{}, DroppedFiles: []string{},
		Rules: []engine.RulePreview{{
			RuleID: "r", SetAside: []string{"x\u202e_test.go"},
			Instances: []engine.Instance{{Rule: touch, Name: "a\u202eb", Sources: []changeset.Change{change("a\u202eb.go", changeset.Modified)}}},
		}},
	}

	flaggedRun := textRun(changeset.ModeGit, "NON-BLOCKING", engine.Summary{Evaluated: 1, Failed: 1, Warnings: 1}, flagged)
	flaggedRun.Flags = []string{"a", "b"}

	emptyRun := textRun(changeset.ModeNameStatus, "PASS (nothing matched)", engine.Summary{Empty: true})
	emptyRun.RulesWithoutInstances = []string{"r"}

	twoSetAside := textRun(changeset.ModeGit, "PASS (nothing matched)", engine.Summary{Empty: true})
	twoSetAside.RulesWithoutInstances = []string{"r", "s"}
	twoSetAside.SetAside = []engine.SetAside{
		{RuleID: "r", Path: "a_test.go", Template: "{dir}/{name}_test.go"},
		{RuleID: "s", Path: "b.spec.ts", Template: "{dir}/{name}.spec.ts"},
	}

	oddAside := textRun(changeset.ModePaths, "PASS (nothing matched)", engine.Summary{Empty: true})
	oddAside.SetAside = []engine.SetAside{{RuleID: "r", Path: "src/a\nb_test.go", Template: "{dir}/{name}_test.go"}}

	preview := func(mode changeset.Mode) *engine.Preview {
		pv := &engine.Preview{
			Mode: mode, RemovalInfo: mode != changeset.ModePaths,
			ChangedFiles: []string{"a.go", "b.go", "pkg/x/y.md"}, RemovedFiles: []string{}, DroppedFiles: []string{},
			MatchedInstances: 2,
			Rules: []engine.RulePreview{
				{RuleID: "r", SetAside: []string{"x_test.go"}, Instances: []engine.Instance{{Rule: touch, Name: "a", Sources: []changeset.Change{change("a.go", changeset.Modified), change("b.go", changeset.Modified)}, Related: "a_test.go", State: engine.StateRemoved}}},
				{RuleID: "s", SetAside: []string{}, Instances: []engine.Instance{{Rule: note, Name: "pkg/x", Sources: []changeset.Change{change("pkg/x/y.md", changeset.Modified)}}}},
				{RuleID: "t", SetAside: []string{}, Instances: []engine.Instance{}},
			},
		}
		if mode == changeset.ModePaths {
			pv.ChangedFiles = append(pv.ChangedFiles, "z\tgone.go")
			pv.DroppedFiles = []string{"z\tgone.go"}
		} else {
			pv.RemovedFiles = []string{"a\tb.txt", "a_test.go"}
		}
		return pv
	}

	cases := []struct {
		name  string
		write func(*bytes.Buffer) error
		want  string
	}{
		{
			name: "two sources, continuation at column 12",
			write: func(b *bytes.Buffer) error {
				return CheckText(b, textRun(changeset.ModeGit, "FAIL", engine.Summary{Evaluated: 1, Failed: 1}, twoSources), false)
			},
			want: "FAIL\n" +
				"Instance: r a\n" +
				"  Status:   fail (severity: error)\n" +
				"  Source:   a.go\n" +
				"            a.ts\n" +
				"  Related:  a_test.go (missing)\n" +
				"  Expected: touched\n" +
				"  Reason:   does not exist\n" +
				"  Message:  r: a_test.go does not exist\n" +
				"\n" +
				"Instances: 1 evaluated, 0 passed, 1 failed, 0 info; Skipped: 0\n" +
				"Input: git (removal information: yes)\n",
		},
		{
			name:  "Expected as a flow list, block and tail Flags",
			write: func(b *bytes.Buffer) error { return CheckText(b, flaggedRun, false) },
			want: "NON-BLOCKING\n" +
				"Instance: r a\n" +
				"  Status:   fail (severity: warn)\n" +
				"  Source:   a.go\n" +
				"  Related:  a.txt (exists)\n" +
				"  Expected: [exists, touched]\n" +
				"  Reason:   not touched\n" +
				"  Message:  r: a.txt was not touched\n" +
				"  Flags:    a, b\n" +
				"\n" +
				"Instances: 1 evaluated, 0 passed, 1 failed, 0 info; Skipped: 0\n" +
				"Flags: a, b\n" +
				"Input: git (removal information: yes)\n",
		},
		{
			name: "related-less info block with show-passes",
			write: func(b *bytes.Buffer) error {
				return CheckText(b, textRun(changeset.ModePaths, "PASS", engine.Summary{Evaluated: 1, Info: 1}, info), true)
			},
			want: "PASS\n" +
				"Instance: note pkg/x\n" +
				"  Status:   info (severity: info)\n" +
				"  Source:   pkg/x/a.go\n" +
				"  Message:  heads up\n" +
				"\n" +
				"Instances: 1 evaluated, 0 passed, 0 failed, 1 info; Skipped: 0\n" +
				"Input: paths (no removal information)\n",
		},
		{
			name: "info hidden without show-passes: counts follow the headline",
			write: func(b *bytes.Buffer) error {
				return CheckText(b, textRun(changeset.ModePaths, "PASS", engine.Summary{Evaluated: 1, Info: 1}, info), false)
			},
			want: "PASS\n" +
				"Instances: 1 evaluated, 0 passed, 0 failed, 1 info; Skipped: 0\n" +
				"Input: paths (no removal information)\n",
		},
		{
			name:  "empty run",
			write: func(b *bytes.Buffer) error { return CheckText(b, emptyRun, false) },
			want: "PASS (nothing matched)\n" +
				"Instances: 0 evaluated, 0 passed, 0 failed, 0 info; Skipped: 0\n" +
				"Without instances: r\n" +
				"Input: name-status (removal information: yes)\n",
		},
		{
			name:  "check Decision 8: set-aside path quoted",
			write: func(b *bytes.Buffer) error { return CheckText(b, oddAside, false) },
			want: "PASS (nothing matched)\n" +
				"Instances: 0 evaluated, 0 passed, 0 failed, 0 info; Skipped: 0\n" +
				"Set aside: r \"src/a\\nb_test.go\"\n" +
				"Input: paths (no removal information)\n",
		},
		{
			name: "explain ChangeType with one status",
			write: func(b *bytes.Buffer) error {
				return ExplainText(b, textRun(changeset.ModeGit, "PASS", engine.Summary{Evaluated: 1, Passed: 1}, ctMatched))
			},
			want: "PASS\n" +
				"Instance: r a\n" +
				"  Status:   pass (severity: error)\n" +
				"  Source:   a.go\n" +
				"  Related:  a_test.go (exists)\n" +
				"  ChangeType: added, renamed: matched (source added)\n" +
				"  SkipIf:   missing: applies (related exists)\n" +
				"  Expect:   touched: pass\n" +
				"\n" +
				"Input: git (removal information: yes)\n",
		},
		{
			name: "explain ChangeType with mixed statuses",
			write: func(b *bytes.Buffer) error {
				return ExplainText(b, textRun(changeset.ModeGit, "PASS (nothing evaluated: 1 skipped)", engine.Summary{Skipped: 1}, ctMixed))
			},
			want: "PASS (nothing evaluated: 1 skipped)\n" +
				"Instance: r a\n" +
				"  Status:   skipped (severity: error)\n" +
				"  Source:   a.go\n" +
				"            b.go\n" +
				"            c.go\n" +
				"  Related:  a_test.go (missing)\n" +
				"  ChangeType: added: not matched (sources modified, renamed)\n" +
				"  SkipIf:   missing: skipped (related is missing)\n" +
				"  Reason:   no source has a listed changeType\n" +
				"\n" +
				"Input: git (removal information: yes)\n",
		},
		{
			name: "explain SkipIf exists",
			write: func(b *bytes.Buffer) error {
				return ExplainText(b, textRun(changeset.ModeGit, "PASS (nothing evaluated: 1 skipped)", engine.Summary{Skipped: 1}, skipExists))
			},
			want: "PASS (nothing evaluated: 1 skipped)\n" +
				"Instance: r a\n" +
				"  Status:   skipped (severity: error)\n" +
				"  Source:   a.go\n" +
				"  Related:  a.txt (exists)\n" +
				"  SkipIf:   exists: skipped (related exists)\n" +
				"  Reason:   related exists\n" +
				"\n" +
				"Input: git (removal information: yes)\n",
		},
		{
			name:  "explain Expect per value, Flags and Why",
			write: func(b *bytes.Buffer) error { return ExplainText(b, flaggedRun) },
			want: "NON-BLOCKING\n" +
				"Instance: r a\n" +
				"  Status:   fail (severity: warn)\n" +
				"  Source:   a.go\n" +
				"  Related:  a.txt (exists)\n" +
				"  Expect:   exists: pass\n" +
				"            touched: fail (not touched)\n" +
				"  Reason:   not touched\n" +
				"  Message:  r: a.txt was not touched\n" +
				"  Flags:    a, b\n" +
				"  Why:      Keep them together.\n" +
				"\n" +
				"Flags: a, b\n" +
				"Input: git (removal information: yes)\n",
		},
		{
			name: "explain related-less info",
			write: func(b *bytes.Buffer) error {
				return ExplainText(b, textRun(changeset.ModePaths, "PASS", engine.Summary{Evaluated: 1, Info: 1}, info))
			},
			want: "PASS\n" +
				"Instance: note pkg/x\n" +
				"  Status:   info (severity: info)\n" +
				"  Source:   pkg/x/a.go\n" +
				"  Expect:   none: pass\n" +
				"  Message:  heads up\n" +
				"\n" +
				"Input: paths (no removal information)\n",
		},
		{
			name:  "explain two set-aside entries joined with ; , tail after the headline",
			write: func(b *bytes.Buffer) error { return ExplainText(b, twoSetAside) },
			want: "PASS (nothing matched)\n" +
				"Set aside: r a_test.go has the shape of {dir}/{name}_test.go, so it is not a source; s b.spec.ts has the shape of {dir}/{name}.spec.ts, so it is not a source\n" +
				"Without instances: r, s\n" +
				"Input: git (removal information: yes)\n",
		},
		{
			name:  "explain Decision 8: set-aside path quoted",
			write: func(b *bytes.Buffer) error { return ExplainText(b, oddAside) },
			want: "PASS (nothing matched)\n" +
				"Set aside: r \"src/a\\nb_test.go\" has the shape of {dir}/{name}_test.go, so it is not a source\n" +
				"Input: paths (no removal information)\n",
		},
		{
			name:  "preview, related-less instance",
			write: func(b *bytes.Buffer) error { return PreviewText(b, preview(changeset.ModeGit), false) },
			want: "Input: git (removal information: yes)\n" +
				"Changed: 3; removed: 2; dropped: 0\n" +
				"r: 1\n" +
				"  a: a.go, b.go -> a_test.go (removed)\n" +
				"  set aside: x_test.go\n" +
				"s: 1\n" +
				"  pkg/x: pkg/x/y.md\n" +
				"t: 0\n",
		},
		{
			name:  "preview --verbose, Decision 8: removed file quoted",
			write: func(b *bytes.Buffer) error { return PreviewText(b, preview(changeset.ModeGit), true) },
			want: "Input: git (removal information: yes)\n" +
				"Changed: 3; removed: 2; dropped: 0\n" +
				"Changed files: a.go, b.go, pkg/x/y.md\n" +
				"Removed files: \"a\\tb.txt\", a_test.go\n" +
				"r: 1\n" +
				"  a: a.go, b.go -> a_test.go (removed)\n" +
				"  set aside: x_test.go\n" +
				"s: 1\n" +
				"  pkg/x: pkg/x/y.md\n" +
				"t: 0\n",
		},
		{
			name:  "preview --verbose, plain input with a dropped file",
			write: func(b *bytes.Buffer) error { return PreviewText(b, preview(changeset.ModePaths), true) },
			want: "Input: paths (no removal information)\n" +
				"Changed: 4; removed: 0; dropped: 1\n" +
				"Changed files: a.go, b.go, pkg/x/y.md, \"z\\tgone.go\"\n" +
				"Dropped files: \"z\\tgone.go\"\n" +
				"r: 1\n" +
				"  a: a.go, b.go -> a_test.go (removed)\n" +
				"  set aside: x_test.go\n" +
				"s: 1\n" +
				"  pkg/x: pkg/x/y.md\n" +
				"t: 0\n",
		},
		{
			name: "preview Input for name-status",
			write: func(b *bytes.Buffer) error {
				return PreviewText(b, &engine.Preview{Mode: changeset.ModeNameStatus, RemovalInfo: true}, false)
			},
			want: "Input: name-status (removal information: yes)\n" +
				"Changed: 0; removed: 0; dropped: 0\n",
		},
		{
			name: "R10: two-line message continues at column 12",
			write: func(b *bytes.Buffer) error {
				return CheckText(b, textRun(changeset.ModeGit, "FAIL", engine.Summary{Evaluated: 1, Failed: 1}, authored), false)
			},
			want: "FAIL\n" +
				"Instance: r a\n" +
				"  Status:   fail (severity: error)\n" +
				"  Source:   a.go\n" +
				"  Related:  a_test.go (missing)\n" +
				"  Expected: touched\n" +
				"  Reason:   does not exist\n" +
				"  Message:  first\n" +
				"            second\n" +
				"\n" +
				"Instances: 1 evaluated, 0 passed, 1 failed, 0 info; Skipped: 0\n" +
				"Input: git (removal information: yes)\n",
		},
		{
			name: "R10: two-line why continues at column 12",
			write: func(b *bytes.Buffer) error {
				return ExplainText(b, textRun(changeset.ModeGit, "FAIL", engine.Summary{Evaluated: 1, Failed: 1}, authored))
			},
			want: "FAIL\n" +
				"Instance: r a\n" +
				"  Status:   fail (severity: error)\n" +
				"  Source:   a.go\n" +
				"  Related:  a_test.go (missing)\n" +
				"  Expect:   touched: fail (does not exist)\n" +
				"  Reason:   does not exist\n" +
				"  Message:  first\n" +
				"            second\n" +
				"  Why:      one\n" +
				"            two\n" +
				"\n" +
				"Input: git (removal information: yes)\n",
		},
		{
			name: "R10: a message line with a tab is quoted",
			write: func(b *bytes.Buffer) error {
				return CheckText(b, textRun(changeset.ModeGit, "FAIL", engine.Summary{Evaluated: 1, Failed: 1}, tabbed), false)
			},
			want: "FAIL\n" +
				"Instance: r a\n" +
				"  Status:   fail (severity: error)\n" +
				"  Source:   a.go\n" +
				"  Related:  a_test.go (missing)\n" +
				"  Expected: touched\n" +
				"  Reason:   does not exist\n" +
				"  Message:  plain line\n" +
				"            \"a\\tb\"\n" +
				"\n" +
				"Instances: 1 evaluated, 0 passed, 1 failed, 0 info; Skipped: 0\n" +
				"Input: git (removal information: yes)\n",
		},
		{
			name: "R10: a blank message line is an empty line",
			write: func(b *bytes.Buffer) error {
				return CheckText(b, textRun(changeset.ModeGit, "FAIL", engine.Summary{Evaluated: 1, Failed: 1}, blankLine), false)
			},
			want: "FAIL\n" +
				"Instance: r a\n" +
				"  Status:   fail (severity: error)\n" +
				"  Source:   a.go\n" +
				"  Related:  a_test.go (missing)\n" +
				"  Expected: touched\n" +
				"  Reason:   does not exist\n" +
				"  Message:  first\n" +
				"\n" +
				"            third\n" +
				"\n" +
				"Instances: 1 evaluated, 0 passed, 1 failed, 0 info; Skipped: 0\n" +
				"Input: git (removal information: yes)\n",
		},
		{
			name: "R10: a blank why line is an empty line",
			write: func(b *bytes.Buffer) error {
				return ExplainText(b, textRun(changeset.ModeGit, "FAIL", engine.Summary{Evaluated: 1, Failed: 1}, blankLine))
			},
			want: "FAIL\n" +
				"Instance: r a\n" +
				"  Status:   fail (severity: error)\n" +
				"  Source:   a.go\n" +
				"  Related:  a_test.go (missing)\n" +
				"  Expect:   touched: fail (does not exist)\n" +
				"  Reason:   does not exist\n" +
				"  Message:  first\n" +
				"\n" +
				"            third\n" +
				"  Why:      one\n" +
				"\n" +
				"            three\n" +
				"\n" +
				"Input: git (removal information: yes)\n",
		},
		{
			name:  "R12: check quotes a flag with a newline, block and tail",
			write: func(b *bytes.Buffer) error { return CheckText(b, forgedRun, false) },
			want: "NON-BLOCKING\n" +
				"Instance: r a\n" +
				"  Status:   fail (severity: warn)\n" +
				"  Source:   a.go\n" +
				"  Related:  a.txt (exists)\n" +
				"  Expected: touched\n" +
				"  Reason:   not touched\n" +
				"  Message:  r: a.txt was not touched\n" +
				"  Flags:    \"a\\nInstance: fake\", b\n" +
				"\n" +
				"Instances: 1 evaluated, 0 passed, 1 failed, 0 info; Skipped: 0\n" +
				"Flags: \"a\\nInstance: fake\", b\n" +
				"Input: git (removal information: yes)\n",
		},
		{
			name:  "R12: explain quotes a flag with a newline, block and tail",
			write: func(b *bytes.Buffer) error { return ExplainText(b, forgedRun) },
			want: "NON-BLOCKING\n" +
				"Instance: r a\n" +
				"  Status:   fail (severity: warn)\n" +
				"  Source:   a.go\n" +
				"  Related:  a.txt (exists)\n" +
				"  Expect:   exists: pass\n" +
				"            touched: fail (not touched)\n" +
				"  Reason:   not touched\n" +
				"  Message:  r: a.txt was not touched\n" +
				"  Flags:    \"a\\nInstance: fake\", b\n" +
				"\n" +
				"Flags: \"a\\nInstance: fake\", b\n" +
				"Input: git (removal information: yes)\n",
		},
		{
			name: "Decision 8: an instance name with a format character is quoted",
			write: func(b *bytes.Buffer) error {
				return CheckText(b, textRun(changeset.ModeGit, "FAIL", engine.Summary{Evaluated: 1, Failed: 1}, bidiName), false)
			},
			want: "FAIL\n" +
				"Instance: r \"a\\u202eb\"\n" +
				"  Status:   fail (severity: error)\n" +
				"  Source:   a.go\n" +
				"            a.ts\n" +
				"  Related:  a_test.go (missing)\n" +
				"  Expected: touched\n" +
				"  Reason:   does not exist\n" +
				"  Message:  r: a_test.go does not exist\n" +
				"\n" +
				"Instances: 1 evaluated, 0 passed, 1 failed, 0 info; Skipped: 0\n" +
				"Input: git (removal information: yes)\n",
		},
		{
			name:  "explain Decision 8: set-aside template quoted",
			write: func(b *bytes.Buffer) error { return ExplainText(b, oddTemplate) },
			want: "PASS (nothing matched)\n" +
				"Set aside: r a_test.go has the shape of \"{dir}/{name}\\u202e_test.go\", so it is not a source\n" +
				"Input: paths (no removal information)\n",
		},
		{
			name:  "preview Decision 8: instance name and set aside quoted",
			write: func(b *bytes.Buffer) error { return PreviewText(b, bidiPreview, false) },
			want: "Input: git (removal information: yes)\n" +
				"Changed: 2; removed: 0; dropped: 0\n" +
				"r: 1\n" +
				"  \"a\\u202eb\": \"a\\u202eb.go\"\n" +
				"  set aside: \"x\\u202e_test.go\"\n",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var buf bytes.Buffer
			if err := c.write(&buf); err != nil {
				t.Fatalf("write: %v", err)
			}
			if got := buf.String(); got != c.want {
				t.Errorf("output differs (- want, + got):\n%s", lineDiff(c.want, got))
			}
			assertPrintableLines(t, buf.String())
		})
	}
}

// assertPrintableLines checks that out ends in a newline and that every line
// holds only printable runes, so each entry stays on one line (Decision 8).
func assertPrintableLines(t *testing.T, out string) {
	t.Helper()
	if !strings.HasSuffix(out, "\n") {
		t.Errorf("output does not end in a newline: %q", out)
	}
	for _, line := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
		for _, r := range line {
			if !unicode.IsPrint(r) {
				t.Errorf("line holds the non-printable rune %q: %q", r, line)
				break
			}
		}
	}
}

func TestTextInputLine(t *testing.T) {
	cases := []struct {
		mode changeset.Mode
		want string
	}{
		{changeset.ModeGit, "Input: git (removal information: yes)\n"},
		{changeset.ModeNameStatus, "Input: name-status (removal information: yes)\n"},
		{changeset.ModePaths, "Input: paths (no removal information)\n"},
	}
	for _, c := range cases {
		t.Run(string(c.mode), func(t *testing.T) {
			var buf bytes.Buffer
			if err := CheckText(&buf, textRun(c.mode, "PASS (nothing matched)", engine.Summary{Empty: true}), false); err != nil {
				t.Fatal(err)
			}
			if !strings.HasSuffix(buf.String(), "\n"+c.want) {
				t.Errorf("got %q, want it to end with %q", buf.String(), c.want)
			}
		})
	}
}

// withoutBlocks drops every line from an Instance: line through the blank
// line that follows it.
func withoutBlocks(out string) string {
	var b strings.Builder
	inBlock := false
	for _, l := range strings.SplitAfter(out, "\n") {
		switch {
		case inBlock:
			inBlock = l != "\n"
		case strings.HasPrefix(l, "Instance: "):
			inBlock = true
		default:
			b.WriteString(l)
		}
	}
	return b.String()
}

func TestCheckTextSummary(t *testing.T) {
	summary := func(t *testing.T, r *engine.Run) string {
		t.Helper()
		var b bytes.Buffer
		if err := CheckTextSummary(&b, r); err != nil {
			t.Fatalf("CheckTextSummary: %v", err)
		}
		return b.String()
	}

	t.Run("scenario", func(t *testing.T) {
		run, _ := scenarioRun(t, goldenOpt{Command: "check"})
		want := "FAIL\n" +
			"Instances: 1 evaluated, 0 passed, 1 failed, 0 info; Skipped: 1\n" +
			"Set aside: go-test internal/orders/refund_handler_test.go\n" +
			"Without instances: changelog\n" +
			"Input: git (removal information: yes)\n"
		if got := summary(t, run); got != want {
			t.Errorf("stdout differs (- want, + got):\n%s", lineDiff(want, got))
		}
	})

	t.Run("is CheckText without its blocks", func(t *testing.T) {
		for _, g := range append(conformance.Renderings(), conformance.Empty()...) {
			opt, err := goldenOpts(g.Args)
			if err != nil {
				t.Fatalf("%s: goldenOpts(%q): %v", g.Name, g.Args, err)
			}
			run, _ := scenarioRun(t, opt)
			got := summary(t, run)
			for _, showPasses := range []bool{false, true} {
				var full bytes.Buffer
				if err := CheckText(&full, run, showPasses); err != nil {
					t.Fatalf("%s: CheckText: %v", g.Name, err)
				}
				if want := withoutBlocks(full.String()); got != want {
					t.Errorf("%s, showPasses=%t (- want, + got):\n%s", g.Name, showPasses, lineDiff(want, got))
				}
			}
		}
	})

	t.Run("write error", func(t *testing.T) {
		run, _ := scenarioRun(t, goldenOpt{Command: "check"})
		if err := CheckTextSummary(failWriter{}, run); !errors.Is(err, errWrite) {
			t.Errorf("err = %v, want errWrite", err)
		}
	})
}

// failWriter fails every write.
type failWriter struct{}

var errWrite = errors.New("write failed")

func (failWriter) Write([]byte) (int, error) { return 0, errWrite }

func TestTextWriteError(t *testing.T) {
	run := textRun(changeset.ModeGit, "PASS (nothing matched)", engine.Summary{Empty: true})
	pv := &engine.Preview{Mode: changeset.ModeGit, RemovalInfo: true}
	for name, write := range map[string]func() error{
		"check":   func() error { return CheckText(failWriter{}, run, false) },
		"explain": func() error { return ExplainText(failWriter{}, run) },
		"preview": func() error { return PreviewText(failWriter{}, pv, true) },
	} {
		if err := write(); !errors.Is(err, errWrite) {
			t.Errorf("%s: err = %v, want %v", name, err, errWrite)
		}
	}
}
