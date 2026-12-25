// Package render writes engine runs and previews in the v3 report formats
// (docs/design/v3/03-instances-and-reports.md §8). It makes no decisions of
// its own: every value comes from the engine model.
package render

import (
	"encoding/json"
	"io"

	"github.com/dills122/kyn/internal/changeset"
	"github.com/dills122/kyn/internal/engine"
)

// The structs below are the 03 §8 JSON shapes. Field order is key order; an
// absent key is omitted with omitempty or a nil pointer, never written as
// null, and every list is non-nil so it prints [].

type checkJSON struct {
	OK                    bool           `json:"ok"`
	Headline              string         `json:"headline"`
	InputMode             string         `json:"inputMode"`
	RemovalInfo           bool           `json:"removalInfo"`
	Summary               summaryJSON    `json:"summary"`
	Flags                 []string       `json:"flags"`
	RulesWithoutInstances []string       `json:"rulesWithoutInstances"`
	SetAside              []setAsideJSON `json:"setAside"`
	Results               *[]resultJSON  `json:"results,omitempty"` // nil with --summary-only
}

type summaryJSON struct {
	Evaluated int  `json:"evaluated"`
	Passed    int  `json:"passed"`
	Failed    int  `json:"failed"`
	Info      int  `json:"info"`
	Skipped   int  `json:"skipped"`
	Errors    int  `json:"errors"`
	Warnings  int  `json:"warnings"`
	Empty     bool `json:"empty"`
}

type setAsideJSON struct {
	RuleID   string `json:"ruleId"`
	Path     string `json:"path"`
	Template string `json:"template,omitempty"` // explain only
}

type resultJSON struct {
	RuleID       string   `json:"ruleId"`
	InstanceName string   `json:"instanceName"`
	Status       string   `json:"status"`
	Severity     string   `json:"severity"`
	Message      string   `json:"message,omitempty"`
	Reason       string   `json:"reason,omitempty"`
	Sources      []string `json:"sources"`
	Related      string   `json:"related,omitempty"`
	RelatedState string   `json:"relatedState,omitempty"`
	Touched      *bool    `json:"touched,omitempty"` // nil when the rule has no related
	Flags        []string `json:"flags"`
}

type explainJSON struct {
	InputMode             string              `json:"inputMode"`
	RemovalInfo           bool                `json:"removalInfo"`
	RulesWithoutInstances []string            `json:"rulesWithoutInstances"`
	SetAside              []setAsideJSON      `json:"setAside"`
	Results               []explainResultJSON `json:"results"`
}

// explainResultJSON is the check result (its fields promoted in place)
// followed by why and trace.
type explainResultJSON struct {
	resultJSON
	Why   string    `json:"why,omitempty"`
	Trace traceJSON `json:"trace"`
}

type traceJSON struct {
	ChangeType *changeTypeJSON `json:"changeType,omitempty"`
	SkipIf     *skipIfJSON     `json:"skipIf,omitempty"`
	Expect     []expectJSON    `json:"expect"`
}

type changeTypeJSON struct {
	Value   []string `json:"value"`
	Matched bool     `json:"matched"`
}

type skipIfJSON struct {
	Value        string `json:"value"`
	RelatedState string `json:"relatedState"`
	Skipped      bool   `json:"skipped"`
	Clause       string `json:"clause"`
}

type expectJSON struct {
	Value  string `json:"value"`
	Passed bool   `json:"passed"`
	Clause string `json:"clause"`
}

type previewJSON struct {
	InputMode        string            `json:"inputMode"`
	RemovalInfo      bool              `json:"removalInfo"`
	ChangedCount     int               `json:"changedCount"`
	ChangedFiles     []string          `json:"changedFiles"`
	RemovedFiles     []string          `json:"removedFiles"`
	DroppedFiles     []string          `json:"droppedFiles"`
	MatchedInstances int               `json:"matchedInstances"`
	Rules            []previewRuleJSON `json:"rules"`
}

type previewRuleJSON struct {
	RuleID           string                `json:"ruleId"`
	MatchedInstances int                   `json:"matchedInstances"`
	SetAside         []string              `json:"setAside"`
	Instances        []previewInstanceJSON `json:"instances"`
}

type previewInstanceJSON struct {
	InstanceName string   `json:"instanceName"`
	Sources      []string `json:"sources"`
	Related      string   `json:"related,omitempty"`
	RelatedState string   `json:"relatedState,omitempty"`
}

// CheckJSON writes `check --format json` (03 §8). With summaryOnly the
// object has no results key. The output already ends with a newline; callers add none.
func CheckJSON(w io.Writer, r *engine.Run, summaryOnly bool) error {
	doc := checkJSON{
		OK:          r.OK,
		Headline:    r.Headline,
		InputMode:   string(r.Mode),
		RemovalInfo: r.RemovalInfo,
		Summary: summaryJSON{
			Evaluated: r.Summary.Evaluated,
			Passed:    r.Summary.Passed,
			Failed:    r.Summary.Failed,
			Info:      r.Summary.Info,
			Skipped:   r.Summary.Skipped,
			Errors:    r.Summary.Errors,
			Warnings:  r.Summary.Warnings,
			Empty:     r.Summary.Empty,
		},
		Flags:                 strs(r.Flags),
		RulesWithoutInstances: strs(r.RulesWithoutInstances),
		SetAside:              setAside(r.SetAside, false),
	}
	if !summaryOnly {
		results := make([]resultJSON, 0, len(r.Results))
		for i := range r.Results {
			results = append(results, result(&r.Results[i]))
		}
		doc.Results = &results
	}
	return writeJSON(w, doc)
}

// ExplainJSON writes `explain --format json` (03 §8): no ok, headline,
// summary or flags; every result with why and trace; setAside with template.
// explain calls engine.Evaluate with FailOnEmpty false, and its exit is
// always 0 (Decision 7). The output already ends with a newline; callers add none.
func ExplainJSON(w io.Writer, r *engine.Run) error {
	doc := explainJSON{
		InputMode:             string(r.Mode),
		RemovalInfo:           r.RemovalInfo,
		RulesWithoutInstances: strs(r.RulesWithoutInstances),
		SetAside:              setAside(r.SetAside, true),
		Results:               make([]explainResultJSON, 0, len(r.Results)),
	}
	for i := range r.Results {
		res := &r.Results[i]
		er := explainResultJSON{resultJSON: result(res), Trace: trace(res.Trace)}
		if res.Rule != nil {
			er.Why = res.Rule.Why
		}
		doc.Results = append(doc.Results, er)
	}
	return writeJSON(w, doc)
}

// PreviewJSON writes `--dry-run-resolve --format json` (03 §8, §9). The
// output already ends with a newline; callers add none.
func PreviewJSON(w io.Writer, p *engine.Preview) error {
	doc := previewJSON{
		InputMode:        string(p.Mode),
		RemovalInfo:      p.RemovalInfo,
		ChangedCount:     len(p.ChangedFiles),
		ChangedFiles:     strs(p.ChangedFiles),
		RemovedFiles:     strs(p.RemovedFiles),
		DroppedFiles:     strs(p.DroppedFiles),
		MatchedInstances: p.MatchedInstances,
		Rules:            make([]previewRuleJSON, 0, len(p.Rules)),
	}
	for _, rp := range p.Rules {
		pr := previewRuleJSON{
			RuleID:           rp.RuleID,
			MatchedInstances: len(rp.Instances),
			SetAside:         strs(rp.SetAside),
			Instances:        make([]previewInstanceJSON, 0, len(rp.Instances)),
		}
		for _, in := range rp.Instances {
			pr.Instances = append(pr.Instances, previewInstanceJSON{
				InstanceName: in.Name,
				Sources:      paths(in.Sources),
				Related:      in.Related,
				RelatedState: string(in.State),
			})
		}
		doc.Rules = append(doc.Rules, pr)
	}
	return writeJSON(w, doc)
}

// writeJSON applies the 03 §8 encoder settings: no HTML escaping, two-space
// indentation and the trailing newline Encode writes.
func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// result is the check shape of one result.
func result(res *engine.Result) resultJSON {
	out := resultJSON{
		InstanceName: res.Name,
		Status:       string(res.Status),
		Message:      res.Message,
		Reason:       string(res.Reason),
		Sources:      paths(res.Sources),
		Related:      res.Related,
		RelatedState: string(res.State),
		Flags:        strs(res.Flags),
	}
	if res.Rule != nil {
		out.RuleID = res.Rule.ID
		out.Severity = string(res.Rule.Severity)
	}
	if res.Related != "" {
		touched := res.Touched
		out.Touched = &touched
	}
	return out
}

// trace is the explain trace of one result.
func trace(t engine.Trace) traceJSON {
	out := traceJSON{Expect: make([]expectJSON, 0, len(t.Expect))}
	if t.ChangeType != nil {
		ct := &changeTypeJSON{Value: make([]string, 0, len(t.ChangeType.Value)), Matched: t.ChangeType.Matched}
		for _, v := range t.ChangeType.Value {
			ct.Value = append(ct.Value, string(v))
		}
		out.ChangeType = ct
	}
	if t.SkipIf != nil {
		out.SkipIf = &skipIfJSON{
			Value:        string(t.SkipIf.Value),
			RelatedState: string(t.SkipIf.State),
			Skipped:      t.SkipIf.Skipped,
			Clause:       "skipIf." + string(t.SkipIf.Value),
		}
	}
	for _, e := range t.Expect {
		out.Expect = append(out.Expect, expectJSON{Value: string(e.Value), Passed: e.Passed, Clause: "expect." + string(e.Value)})
	}
	return out
}

// setAside lists set-aside entries, with each template when withTemplate.
func setAside(in []engine.SetAside, withTemplate bool) []setAsideJSON {
	out := make([]setAsideJSON, 0, len(in))
	for _, a := range in {
		e := setAsideJSON{RuleID: a.RuleID, Path: a.Path}
		if withTemplate {
			e.Template = a.Template
		}
		out = append(out, e)
	}
	return out
}

// paths lists the changes' paths, in their order.
func paths(cs []changeset.Change) []string {
	out := make([]string, 0, len(cs))
	for _, c := range cs {
		out = append(out, c.Path)
	}
	return out
}

// strs returns s, or an empty list when s is nil, so it prints [].
func strs(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
