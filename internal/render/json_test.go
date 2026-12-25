package render

import (
	"bytes"
	"strings"
	"testing"

	"github.com/dills122/kyn/internal/changeset"
	"github.com/dills122/kyn/internal/engine"
	"github.com/dills122/kyn/internal/policy"
)

func TestJSONGoldens(t *testing.T) {
	for _, g := range goldens(t, "check-json", "explain-json", "preview-json", "empty-json", "empty-fail-on-empty-json") {
		t.Run(g.Name, func(t *testing.T) { checkGolden(t, g) })
	}
}

// oneResultRun is a git-mode run holding the given results, with nil lists
// everywhere the renderer must still print [].
func oneResultRun(results ...engine.Result) *engine.Run {
	return &engine.Run{Mode: changeset.ModeGit, RemovalInfo: true, Results: results, Headline: "PASS", OK: true}
}

func TestJSONShapes(t *testing.T) {
	withMsg := &policy.Rule{ID: "r", Severity: "info", Expect: []policy.Assertion{"none"}, Message: "note"}
	noMsg := &policy.Rule{ID: "r", Severity: "info", Expect: []policy.Assertion{"none"}}
	gated := &policy.Rule{
		ID: "r", Severity: "error", Expect: []policy.Assertion{"touched"},
		SkipIf: "missing", ChangeType: []policy.ChangeType{"added"},
	}
	src := func(paths ...string) []changeset.Change {
		var out []changeset.Change
		for _, p := range paths {
			out = append(out, changeset.Change{Path: p, Status: changeset.Modified})
		}
		return out
	}
	odd := `src/<a&b>"é.ts`
	oddRun := oneResultRun(engine.Result{
		Instance: engine.Instance{Rule: gated, Name: "src/<a&b>\"é", Sources: src(odd), Related: "src/<a&b>\"é.txt", State: engine.StateExists, Touched: true},
		Status:   engine.StatusPass,
		Trace:    engine.Trace{Expect: []engine.ExpectTrace{{Value: "touched", Passed: true}}},
	})
	oddRun.SetAside = []engine.SetAside{{RuleID: "r", Path: `t/<x&y>"é_test.ts`, Template: "{dir}/{name}_test.ts"}}
	oddPreview := &engine.Preview{
		Mode: changeset.ModeGit, RemovalInfo: true,
		ChangedFiles: []string{odd}, MatchedInstances: 1,
		Rules: []engine.RulePreview{{RuleID: "r", Instances: []engine.Instance{oddRun.Results[0].Instance}}},
	}
	escaped := []string{`\u003c`, `\u003e`, `\u0026`}

	cases := []struct {
		name   string
		write  func(*bytes.Buffer) error
		has    []string // substrings that must appear
		hasNot []string // substrings that must not appear
		order  []string // substrings that must appear in this order
	}{
		{
			name: "pass has no message or reason",
			write: func(b *bytes.Buffer) error {
				return CheckJSON(b, oneResultRun(engine.Result{
					Instance: engine.Instance{Rule: gated, Name: "a", Sources: src("a.go"), Related: "a.txt", State: engine.StateExists, Touched: true},
					Status:   engine.StatusPass, Flags: []string{},
				}), false)
			},
			has:    []string{`"status": "pass"`, `"touched": true`},
			hasNot: []string{`"message"`, `"reason"`},
		},
		{
			name: "info with an authored message",
			write: func(b *bytes.Buffer) error {
				return CheckJSON(b, oneResultRun(engine.Result{
					Instance: engine.Instance{Rule: withMsg, Name: "a", Sources: src("a.go")},
					Status:   engine.StatusInfo, Message: "note",
				}), false)
			},
			has:    []string{`"status": "info"`, `"message": "note"`},
			hasNot: []string{`"reason"`},
		},
		{
			name: "info without a message",
			write: func(b *bytes.Buffer) error {
				return CheckJSON(b, oneResultRun(engine.Result{
					Instance: engine.Instance{Rule: noMsg, Name: "a", Sources: src("a.go")},
					Status:   engine.StatusInfo,
				}), false)
			},
			has:    []string{`"status": "info"`},
			hasNot: []string{`"message"`, `"reason"`},
		},
		{
			name: "related-less result has no related, relatedState or touched",
			write: func(b *bytes.Buffer) error {
				return CheckJSON(b, oneResultRun(engine.Result{
					Instance: engine.Instance{Rule: noMsg, Name: "a", Sources: src("a.go")},
					Status:   engine.StatusInfo,
				}), false)
			},
			has:    []string{`"sources": [`},
			hasNot: []string{`"related":`, `"relatedState"`, `"touched"`},
		},
		{
			name: "nil lists print as empty lists",
			write: func(b *bytes.Buffer) error {
				return CheckJSON(b, oneResultRun(engine.Result{
					Instance: engine.Instance{Rule: noMsg, Name: "a"},
					Status:   engine.StatusInfo,
				}), false)
			},
			has: []string{
				`"flags": []`, `"rulesWithoutInstances": []`, `"setAside": []`,
				`"sources": []`, `"empty": false`,
			},
			hasNot: []string{"null"},
		},
		{
			name: "empty results print as an empty list",
			write: func(b *bytes.Buffer) error {
				return CheckJSON(b, &engine.Run{Mode: changeset.ModePaths}, false)
			},
			has:    []string{`"results": []`},
			hasNot: []string{"null"},
		},
		{
			name: "summary-only has no results key",
			write: func(b *bytes.Buffer) error {
				return CheckJSON(b, oneResultRun(engine.Result{
					Instance: engine.Instance{Rule: noMsg, Name: "a", Sources: src("a.go")},
					Status:   engine.StatusInfo,
				}), true)
			},
			has:    []string{`"summary": {`, `"setAside": []`},
			hasNot: []string{`"results"`, `"instanceName"`},
		},
		{
			name:   "check carries special characters unescaped",
			write:  func(b *bytes.Buffer) error { return CheckJSON(b, oddRun, false) },
			has:    []string{`"src/<a&b>\"é.ts"`, `"path": "t/<x&y>\"é_test.ts"`},
			hasNot: escaped,
		},
		{
			name:   "explain carries special characters unescaped",
			write:  func(b *bytes.Buffer) error { return ExplainJSON(b, oddRun) },
			has:    []string{`"src/<a&b>\"é.ts"`, `"template": "{dir}/{name}_test.ts"`},
			hasNot: escaped,
		},
		{
			name:   "preview carries special characters unescaped",
			write:  func(b *bytes.Buffer) error { return PreviewJSON(b, oddPreview) },
			has:    []string{`"src/<a&b>\"é.ts"`, `"droppedFiles": []`, `"setAside": []`, `"changedCount": 1`},
			hasNot: append([]string{"null"}, escaped...),
		},
		{
			name: "check setAside has no template",
			write: func(b *bytes.Buffer) error {
				return CheckJSON(b, oddRun, false)
			},
			hasNot: []string{`"template"`, `"trace"`},
		},
		{
			name: "explain trace orders changeType, skipIf, expect",
			write: func(b *bytes.Buffer) error {
				return ExplainJSON(b, oneResultRun(engine.Result{
					Instance: engine.Instance{Rule: gated, Name: "a", Sources: src("a.go"), Related: "a.txt", State: engine.StateExists},
					Status:   engine.StatusSkipped, Reason: engine.ReasonChangeType, Flags: []string{},
					Trace: engine.Trace{
						ChangeType: &engine.ChangeTypeTrace{Value: []policy.ChangeType{"added"}, Matched: false},
						SkipIf:     &engine.SkipIfTrace{Value: "missing", State: engine.StateExists},
						Expect:     []engine.ExpectTrace{},
					},
				}))
			},
			order: []string{
				`"trace": {`,
				`"changeType": {`, `"value": [`, `"added"`, `"matched": false`,
				`"skipIf": {`, `"value": "missing"`, `"relatedState": "exists"`, `"skipped": false`, `"clause": "skipIf.missing"`,
				`"expect": []`,
			},
			hasNot: []string{`"why"`, `"ok"`, `"headline"`, `"summary"`},
		},
		{
			name: "explain expect entries carry their clause",
			write: func(b *bytes.Buffer) error {
				return ExplainJSON(b, oneResultRun(engine.Result{
					Instance: engine.Instance{Rule: noMsg, Name: "a", Sources: src("a.go")},
					Status:   engine.StatusInfo,
					Trace:    engine.Trace{Expect: []engine.ExpectTrace{{Value: "none", Passed: true}}},
				}))
			},
			order:  []string{`"expect": [`, `"value": "none"`, `"passed": true`, `"clause": "expect.none"`},
			hasNot: []string{`"changeType"`, `"skipIf"`, "null"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var b bytes.Buffer
			if err := c.write(&b); err != nil {
				t.Fatalf("write: %v", err)
			}
			out := b.String()
			for _, s := range c.has {
				if !strings.Contains(out, s) {
					t.Errorf("missing %s in:\n%s", s, out)
				}
			}
			for _, s := range c.hasNot {
				if strings.Contains(out, s) {
					t.Errorf("unexpected %s in:\n%s", s, out)
				}
			}
			rest := out
			for _, s := range c.order {
				i := strings.Index(rest, s)
				if i < 0 {
					t.Errorf("%s missing or out of order in:\n%s", s, out)
					break
				}
				rest = rest[i+len(s):]
			}
			if !strings.HasSuffix(out, "}\n") {
				t.Errorf("output does not end in a newline-terminated object:\n%q", out)
			}
		})
	}
}
