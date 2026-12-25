package e2e

// Layer 2 of docs/design/v3/07-conformance.md: the shape of every report across
// the nine renderings, from one hand-written model per run. The key order, the
// text form and the machine formats are 03 section 8; the reason texts are 02
// section 5. Where 03 shows no example of a text form (several set-aside entries
// in explain, a ChangeType line over mixed statuses), it follows Decision 6 of
// the v3 Plan 5 document.

import (
	"encoding/json"
	"encoding/xml"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/dills122/kyn/internal/conformance"
	"github.com/dills122/kyn/internal/testrepo"
)

// wantRun is what one run must report, written by hand from the spec. Every
// rendering of the run is derived from it.
type wantRun struct {
	exit         int
	headline     string // JSON
	textHeadline string
	inputMode    string
	removalInfo  bool
	results      []l2Result // in report order: rule, then instance
	setAside     []l2SetAside
	without      []string // rules without instances
	flags        []string
	changed      []string // the preview's changedFiles
	removed      []string // the preview's removedFiles
	dropped      []string // the preview's droppedFiles
}

type l2Result struct {
	rule, instance, status, severity string
	reason, message                  string // "" when the key is absent
	sources                          []string
	related, state                   string // "" for a related-less rule
	touched                          bool
	flags                            []string

	// explain only
	changeType *l2ChangeType // nil when the rule has no changeType
	skipIf     *l2SkipIf     // nil when the rule has no skipIf
	expect     []l2Expect    // empty when the instance was skipped
}

type l2ChangeType struct {
	values  []string
	matched bool
	seen    string // the text form's "source x" or "sources x, y"
}

type l2SkipIf struct {
	value   string
	skipped bool
}

// l2Expect is one expect value; cause is the reason code it failed with, or ""
// when it passed.
type l2Expect struct{ value, cause string }

type l2SetAside struct{ rule, path, template string }

// l2ReasonText is the 02 section 5 table.
var l2ReasonText = map[string]string{
	"related_missing": "related is missing",
	"related_exists":  "related exists",
	"related_absent":  "related is absent",
	"change_type":     "no source has a listed changeType",
	"removed":         "removed by this change",
	"missing":         "does not exist",
	"not_touched":     "not touched",
	"touched":         "was touched",
	"exists":          "exists but must not",
}

// The machine levels of 03 section 8, by severity.
var (
	l2SARIFLevel         = map[string]string{"error": "error", "warn": "warning", "info": "note"}
	l2RDJSONSeverity     = map[string]string{"error": "ERROR", "warn": "WARNING", "info": "INFO"}
	l2CheckstyleSeverity = map[string]string{"error": "error", "warn": "warning", "info": "info"}
)

// ruleIDs is every rule of the run, sorted: those with a result and those
// without an instance.
func (w wantRun) ruleIDs() []string {
	ids := slices.Clone(w.without)
	for _, r := range w.results {
		ids = append(ids, r.rule)
	}
	sort.Strings(ids)
	return slices.Compact(ids)
}

func (w wantRun) failures() []l2Result {
	var out []l2Result
	for _, r := range w.results {
		if r.status == "fail" {
			out = append(out, r)
		}
	}
	return out
}

// summary is 03 section 8's definition applied to the results.
func (w wantRun) summary() jsonSummary {
	s := jsonSummary{Empty: len(w.results) == 0}
	for _, r := range w.results {
		switch r.status {
		case "pass":
			s.Passed++
		case "info":
			s.Info++
		case "skipped":
			s.Skipped++
		case "fail":
			s.Failed++
			switch r.severity {
			case "error":
				s.Errors++
			case "warn":
				s.Warnings++
			}
		}
	}
	s.Evaluated = s.Passed + s.Failed + s.Info
	return s
}

// inputLine is the text reports' last line.
func (w wantRun) inputLine() string {
	if w.removalInfo {
		return "Input: " + w.inputMode + " (removal information: yes)"
	}
	return "Input: " + w.inputMode + " (no removal information)"
}

// l2List is s, or an empty list, so that it compares equal to a decoded [].
func l2List(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// assertNineRenderings runs one change through check in its five formats,
// explain in two and the preview in two, and requires each to report want. args
// are the flags all three commands accept: config, input and --fail-on.
func assertNineRenderings(t *testing.T, dir string, args []string, stdin string, want wantRun) {
	t.Helper()
	run := func(exit int, command string, extra ...string) string {
		t.Helper()
		full := slices.Concat([]string{command}, args, extra)
		stdout, stderr, code := runKynStdin(t, dir, full, stdin)
		if code != exit || stderr != "" {
			t.Fatalf("kyn %v: exit = %d, want %d\nstderr: %s\nstdout: %s", full, code, exit, stderr, stdout)
		}
		return stdout
	}

	l2CheckJSON(t, want, run(want.exit, "check", "--format", "json"),
		run(want.exit, "check", "--format", "json", "--summary-only"))

	l2SameText(t, "check --show-passes", run(want.exit, "check", "--show-passes"), want.checkText(want.results))
	l2SameText(t, "check", run(want.exit, "check"), want.checkText(want.failures()))
	l2SameText(t, "check --summary-only", run(want.exit, "check", "--summary-only"), want.checkText(nil))

	l2SARIF(t, want, run(want.exit, "check", "--format", "sarif"))
	l2RDJSON(t, want, run(want.exit, "check", "--format", "rdjson"))
	l2Checkstyle(t, want, run(want.exit, "check", "--format", "checkstyle"))

	l2ExplainJSON(t, want, run(0, "explain", "--format", "json"))
	l2SameText(t, "explain", run(0, "explain"), want.explainText())

	l2PreviewJSON(t, want, run(0, "check", "--dry-run-resolve", "--format", "json"))
	l2SameText(t, "preview", run(0, "check", "--dry-run-resolve"), want.previewText())
}

func l2SameText(t *testing.T, name, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s text differs\n--- got ---\n%s\n--- want ---\n%s", name, got, want)
	}
}

// l2Field is one "  Label:    value" line of a block, with further values
// aligned under the first.
func l2Field(b *strings.Builder, label string, values ...string) {
	head := "  " + label + ":"
	head += strings.Repeat(" ", max(1, 12-len(head)))
	for i, v := range values {
		if i > 0 {
			head = strings.Repeat(" ", 12)
		}
		b.WriteString(head + v + "\n")
	}
}

// block is one Instance: block with the blank line after it, in the check form
// or the explain form.
func (r l2Result) block(explain bool) string {
	var b strings.Builder
	b.WriteString("Instance: " + r.rule + " " + r.instance + "\n")
	l2Field(&b, "Status", r.status+" (severity: "+r.severity+")")
	l2Field(&b, "Source", r.sources...)
	if r.related != "" {
		l2Field(&b, "Related", r.related+" ("+r.state+")")
	}
	if explain {
		if ct := r.changeType; ct != nil {
			matched := "not matched"
			if ct.matched {
				matched = "matched"
			}
			l2Field(&b, "ChangeType", strings.Join(ct.values, ", ")+": "+matched+" ("+ct.seen+")")
		}
		if s := r.skipIf; s != nil {
			verdict := "applies"
			if s.skipped {
				verdict = "skipped"
			}
			saw := "related is " + r.state
			if r.state == "exists" {
				saw = "related exists"
			}
			l2Field(&b, "SkipIf", s.value+": "+verdict+" ("+saw+")")
		}
		var lines []string
		for _, e := range r.expect {
			if e.cause == "" {
				lines = append(lines, e.value+": pass")
				continue
			}
			lines = append(lines, e.value+": fail ("+l2ReasonText[e.cause]+")")
		}
		l2Field(&b, "Expect", lines...)
	} else if r.status == "fail" {
		var values []string
		for _, e := range r.expect {
			values = append(values, e.value)
		}
		expected := strings.Join(values, ", ")
		if len(values) > 1 {
			expected = "[" + expected + "]"
		}
		l2Field(&b, "Expected", expected)
	}
	if r.reason != "" {
		l2Field(&b, "Reason", l2ReasonText[r.reason])
	}
	if r.message != "" {
		l2Field(&b, "Message", r.message)
	}
	if len(r.flags) > 0 {
		l2Field(&b, "Flags", strings.Join(r.flags, ", "))
	}
	b.WriteString("\n")
	return b.String()
}

// tail is the lines after the blocks, up to and including Input:.
func (w wantRun) tail(aside []string, separator string) string {
	var b strings.Builder
	list := func(label string, entries []string, sep string) {
		if len(entries) > 0 {
			b.WriteString(label + ": " + strings.Join(entries, sep) + "\n")
		}
	}
	list("Set aside", aside, separator)
	list("Without instances", w.without, ", ")
	list("Flags", w.flags, ", ")
	b.WriteString(w.inputLine() + "\n")
	return b.String()
}

// checkText is the check text report listing the given results.
func (w wantRun) checkText(listed []l2Result) string {
	var b strings.Builder
	b.WriteString(w.textHeadline + "\n")
	for _, r := range listed {
		b.WriteString(r.block(false))
	}
	s := w.summary()
	b.WriteString("Instances: " + strconv.Itoa(s.Evaluated) + " evaluated, " + strconv.Itoa(s.Passed) + " passed, " +
		strconv.Itoa(s.Failed) + " failed, " + strconv.Itoa(s.Info) + " info; Skipped: " + strconv.Itoa(s.Skipped) + "\n")
	var aside []string
	for _, a := range w.setAside {
		aside = append(aside, a.rule+" "+a.path)
	}
	b.WriteString(w.tail(aside, ", "))
	return b.String()
}

func (w wantRun) explainText() string {
	var b strings.Builder
	b.WriteString(w.textHeadline + "\n")
	for _, r := range w.results {
		b.WriteString(r.block(true))
	}
	var aside []string
	for _, a := range w.setAside {
		aside = append(aside, a.rule+" "+a.path+" has the shape of "+a.template+", so it is not a source")
	}
	b.WriteString(w.tail(aside, "; "))
	return b.String()
}

func (w wantRun) previewText() string {
	var b strings.Builder
	b.WriteString(w.inputLine() + "\n")
	b.WriteString("Changed: " + strconv.Itoa(len(w.changed)) + "; removed: " + strconv.Itoa(len(w.removed)) +
		"; dropped: " + strconv.Itoa(len(w.dropped)) + "\n")
	for _, id := range w.ruleIDs() {
		var instances []string
		for _, r := range w.results {
			if r.rule != id {
				continue
			}
			line := "  " + r.instance + ": " + strings.Join(r.sources, ", ")
			if r.related != "" {
				line += " -> " + r.related + " (" + r.state + ")"
			}
			instances = append(instances, line+"\n")
		}
		b.WriteString(id + ": " + strconv.Itoa(len(instances)) + "\n")
		b.WriteString(strings.Join(instances, ""))
		var aside []string
		for _, a := range w.setAside {
			if a.rule == id {
				aside = append(aside, a.path)
			}
		}
		if len(aside) > 0 {
			b.WriteString("  set aside: " + strings.Join(aside, ", ") + "\n")
		}
	}
	return b.String()
}

// jsonResult is the check form of a result.
func (r l2Result) jsonResult() jsonResult {
	out := jsonResult{
		RuleID:       r.rule,
		InstanceName: r.instance,
		Status:       r.status,
		Severity:     r.severity,
		Message:      optional(r.message),
		Reason:       optional(r.reason),
		Sources:      r.sources,
		Related:      optional(r.related),
		RelatedState: optional(r.state),
		Flags:        l2List(r.flags),
	}
	if r.related != "" {
		touched := r.touched
		out.Touched = &touched
	}
	return out
}

// l2JSON renders a decoded value for a failure message.
func l2JSON(v any) string {
	data, err := json.Marshal(v)
	if err != nil {
		return err.Error()
	}
	return string(data)
}

func l2SameValue(t *testing.T, name string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s:\n got  %s\n want %s", name, l2JSON(got), l2JSON(want))
	}
}

// l2Envelope checks the keys check and explain share.
func l2Envelope(t *testing.T, name string, got jsonReport, want wantRun, withTemplate bool) {
	t.Helper()
	l2SameValue(t, name+" inputMode", got.InputMode, want.inputMode)
	l2SameValue(t, name+" removalInfo", got.RemovalInfo, want.removalInfo)
	l2SameValue(t, name+" rulesWithoutInstances", got.RulesWithoutInstances, l2List(want.without))
	aside := []jsonSetAside{}
	for _, a := range want.setAside {
		e := jsonSetAside{RuleID: a.rule, Path: a.path}
		if withTemplate {
			e.Template = optional(a.template)
		}
		aside = append(aside, e)
	}
	l2SameValue(t, name+" setAside", got.SetAside, aside)
}

// l2NoNull holds a JSON report to 03 section 8: an absent key is omitted, never
// written as null. No path or message in these tests contains the word.
func l2NoNull(t *testing.T, name, stdout string) {
	t.Helper()
	if strings.Contains(stdout, "null") {
		t.Errorf("%s writes null:\n%s", name, stdout)
	}
}

func l2CheckJSON(t *testing.T, want wantRun, full, summaryOnly string) {
	t.Helper()
	l2NoNull(t, "check", full)
	var got jsonReport
	decode(t, full, &got)

	l2Envelope(t, "check", got, want, false)
	l2SameValue(t, "check ok", deref(got.OK), want.exit == 0)
	l2SameValue(t, "check headline", deref(got.Headline), want.headline)
	summary := want.summary()
	l2SameValue(t, "check summary", got.Summary, &summary)
	l2SameValue(t, "check flags", got.Flags, l2List(want.flags))
	results := []jsonResult{}
	for _, r := range want.results {
		results = append(results, r.jsonResult())
	}
	l2SameValue(t, "check results", got.Results, results)

	// --summary-only is the same object without results, the last key.
	head, _, found := strings.Cut(full, ",\n  \"results\": [")
	if !found {
		t.Fatalf("check JSON has no results key:\n%s", full)
	}
	l2SameText(t, "check --summary-only JSON", summaryOnly, head+"\n}\n")
}

// l2Trace is the trace of one explain result, in its decoded form.
func l2Trace(t *testing.T, r l2Result) *jsonTrace {
	t.Helper()
	expect := []map[string]any{}
	for _, e := range r.expect {
		expect = append(expect, map[string]any{"value": e.value, "passed": e.cause == "", "clause": "expect." + e.value})
	}
	doc := map[string]any{"expect": expect}
	if ct := r.changeType; ct != nil {
		doc["changeType"] = map[string]any{"value": ct.values, "matched": ct.matched}
	}
	if s := r.skipIf; s != nil {
		doc["skipIf"] = map[string]any{
			"value": s.value, "relatedState": r.state, "skipped": s.skipped, "clause": "skipIf." + s.value,
		}
	}
	out := &jsonTrace{}
	decode(t, l2JSON(doc), out)
	return out
}

func l2ExplainJSON(t *testing.T, want wantRun, stdout string) {
	t.Helper()
	l2NoNull(t, "explain", stdout)
	var got jsonReport
	decode(t, stdout, &got)

	l2Envelope(t, "explain", got, want, true)
	if got.OK != nil || got.Headline != nil || got.Summary != nil || got.Flags != nil {
		t.Errorf("explain has ok, headline, summary or flags:\n%s", stdout)
	}
	results := []jsonResult{}
	for _, r := range want.results {
		res := r.jsonResult()
		res.Trace = l2Trace(t, r)
		results = append(results, res)
	}
	l2SameValue(t, "explain results", got.Results, results)
}

func l2PreviewJSON(t *testing.T, want wantRun, stdout string) {
	t.Helper()
	l2NoNull(t, "preview", stdout)
	var got jsonPreview
	decode(t, stdout, &got)

	l2SameValue(t, "preview inputMode", got.InputMode, want.inputMode)
	l2SameValue(t, "preview removalInfo", got.RemovalInfo, want.removalInfo)
	l2SameValue(t, "preview changedCount", got.ChangedCount, len(want.changed))
	l2SameValue(t, "preview changedFiles", got.ChangedFiles, l2List(want.changed))
	l2SameValue(t, "preview removedFiles", got.RemovedFiles, l2List(want.removed))
	l2SameValue(t, "preview droppedFiles", got.DroppedFiles, l2List(want.dropped))
	l2SameValue(t, "preview matchedInstances", got.MatchedInstances, len(want.results))

	var ids []string
	for _, rule := range got.Rules {
		ids = append(ids, rule.RuleID)

		aside := []string{}
		for _, a := range want.setAside {
			if a.rule == rule.RuleID {
				aside = append(aside, a.path)
			}
		}
		l2SameValue(t, "preview "+rule.RuleID+" setAside", rule.SetAside, aside)

		var results []l2Result
		for _, r := range want.results {
			if r.rule == rule.RuleID {
				results = append(results, r)
			}
		}
		if rule.MatchedInstances != len(results) || len(rule.Instances) != len(results) || rule.Instances == nil {
			t.Errorf("preview %s: matchedInstances = %d, instances = %d, want %d",
				rule.RuleID, rule.MatchedInstances, len(rule.Instances), len(results))
			continue
		}
		for i, in := range rule.Instances {
			r := results[i]
			l2SameValue(t, "preview "+rule.RuleID+" instanceName", in.InstanceName, r.instance)
			l2SameValue(t, "preview "+rule.RuleID+" sources", in.Sources, r.sources)
			l2SameValue(t, "preview "+rule.RuleID+" related", in.Related, optional(r.related))
			l2SameValue(t, "preview "+rule.RuleID+" relatedState", in.RelatedState, optional(r.state))
		}
	}
	l2SameValue(t, "preview rules", ids, want.ruleIDs())
}

type l2SARIFText struct {
	Text string `json:"text"`
}

type l2SARIFLocation struct {
	PhysicalLocation struct {
		ArtifactLocation struct {
			URI string `json:"uri"`
		} `json:"artifactLocation"`
	} `json:"physicalLocation"`
	Message l2SARIFText `json:"message"`
}

type l2SARIFResult struct {
	RuleID           string            `json:"ruleId"`
	Level            string            `json:"level"`
	Message          l2SARIFText       `json:"message"`
	Locations        []l2SARIFLocation `json:"locations"`
	RelatedLocations []l2SARIFLocation `json:"relatedLocations"`
	Properties       struct {
		InstanceName string   `json:"instanceName"`
		Reason       string   `json:"reason"`
		RelatedState string   `json:"relatedState"`
		Related      string   `json:"related"`
		Sources      []string `json:"sources"`
		Severity     string   `json:"severity"`
	} `json:"properties"`
}

func l2Location(uri, message string) l2SARIFLocation {
	l := l2SARIFLocation{Message: l2SARIFText{Text: message}}
	l.PhysicalLocation.ArtifactLocation.URI = uri
	return l
}

// failureMessage is the message of a machine diagnostic (03 section 4).
func (r l2Result) failureMessage() string {
	return r.message + " (instance: " + r.instance + ", " + l2ReasonText[r.reason] + ")"
}

func l2SARIF(t *testing.T, want wantRun, stdout string) {
	t.Helper()
	l2NoNull(t, "sarif", stdout)
	var doc struct {
		Version string `json:"version"`
		Schema  string `json:"$schema"`
		Runs    []struct {
			Tool struct {
				Driver struct {
					Name           string `json:"name"`
					InformationURI string `json:"informationUri"`
					Rules          []struct {
						ID                   string       `json:"id"`
						ShortDescription     l2SARIFText  `json:"shortDescription"`
						FullDescription      *l2SARIFText `json:"fullDescription"`
						DefaultConfiguration struct {
							Level string `json:"level"`
						} `json:"defaultConfiguration"`
					} `json:"rules"`
				} `json:"driver"`
			} `json:"tool"`
			Results []l2SARIFResult `json:"results"`
		} `json:"runs"`
	}
	decode(t, stdout, &doc)
	if doc.Version != "2.1.0" || doc.Schema != "https://json.schemastore.org/sarif-2.1.0.json" || len(doc.Runs) != 1 {
		t.Fatalf("sarif envelope:\n%s", stdout)
	}

	var ids []string
	for _, rule := range doc.Runs[0].Tool.Driver.Rules {
		ids = append(ids, rule.ID)
	}
	l2SameValue(t, "sarif rules", ids, want.ruleIDs())

	results := []l2SARIFResult{}
	for _, r := range want.failures() {
		res := l2SARIFResult{
			RuleID:    r.rule,
			Level:     l2SARIFLevel[r.severity],
			Message:   l2SARIFText{Text: r.failureMessage()},
			Locations: []l2SARIFLocation{l2Location(r.sources[0], "source")},
			RelatedLocations: []l2SARIFLocation{
				l2Location(r.related, "related file ("+r.state+")"),
			},
		}
		res.Properties.InstanceName = r.instance
		res.Properties.Reason = r.reason
		res.Properties.RelatedState = r.state
		res.Properties.Related = r.related
		res.Properties.Sources = r.sources
		res.Properties.Severity = r.severity
		results = append(results, res)
	}
	l2SameValue(t, "sarif results", doc.Runs[0].Results, results)
}

type l2RDLocation struct {
	Path  string `json:"path"`
	Range struct {
		Start struct {
			Line   int `json:"line"`
			Column int `json:"column"`
		} `json:"start"`
	} `json:"range"`
}

type l2RDRelated struct {
	Message  string       `json:"message"`
	Location l2RDLocation `json:"location"`
}

type l2RDSource struct {
	Name string `json:"name"`
}

type l2RDDiagnostic struct {
	Message  string       `json:"message"`
	Location l2RDLocation `json:"location"`
	Severity string       `json:"severity"`
	Source   l2RDSource   `json:"source"`
	Code     struct {
		Value string `json:"value"`
	} `json:"code"`
	OriginalOutput   string        `json:"originalOutput"`
	RelatedLocations []l2RDRelated `json:"relatedLocations"`
}

func l2RDAt(path string) l2RDLocation {
	l := l2RDLocation{Path: path}
	l.Range.Start.Line, l.Range.Start.Column = 1, 1
	return l
}

func l2RDJSON(t *testing.T, want wantRun, stdout string) {
	t.Helper()
	l2NoNull(t, "rdjson", stdout)
	var doc struct {
		Source      l2RDSource       `json:"source"`
		Diagnostics []l2RDDiagnostic `json:"diagnostics"`
	}
	decode(t, stdout, &doc)
	l2SameValue(t, "rdjson source", doc.Source, l2RDSource{Name: "kyn"})

	diagnostics := []l2RDDiagnostic{}
	for _, r := range want.failures() {
		d := l2RDDiagnostic{
			Message:          r.failureMessage(),
			Location:         l2RDAt(r.sources[0]),
			Severity:         l2RDJSONSeverity[r.severity],
			Source:           l2RDSource{Name: "kyn"},
			OriginalOutput:   r.sources[0] + ":1:1: [" + r.rule + "] " + r.message,
			RelatedLocations: []l2RDRelated{{Message: "related file (" + r.state + ")", Location: l2RDAt(r.related)}},
		}
		d.Code.Value = r.rule
		diagnostics = append(diagnostics, d)
	}
	l2SameValue(t, "rdjson diagnostics", doc.Diagnostics, diagnostics)
}

type l2CheckstyleError struct {
	Line     int    `xml:"line,attr"`
	Column   int    `xml:"column,attr"`
	Severity string `xml:"severity,attr"`
	Message  string `xml:"message,attr"`
	Source   string `xml:"source,attr"`
}

type l2CheckstyleFile struct {
	Name   string              `xml:"name,attr"`
	Errors []l2CheckstyleError `xml:"error"`
}

type l2CheckstyleDoc struct {
	XMLName xml.Name           `xml:"checkstyle"`
	Version string             `xml:"version,attr"`
	Files   []l2CheckstyleFile `xml:"file"`
}

// l2ParseCheckstyle parses a Checkstyle report.
func l2ParseCheckstyle(t *testing.T, stdout string) l2CheckstyleDoc {
	t.Helper()
	if !strings.HasPrefix(stdout, `<?xml version="1.0" encoding="UTF-8"?>`+"\n") || !strings.HasSuffix(stdout, "\n") {
		t.Errorf("checkstyle declaration or final newline:\n%s", stdout)
	}
	var doc l2CheckstyleDoc
	if err := xml.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("parse checkstyle: %v\n%s", err, stdout)
	}
	return doc
}

func l2Checkstyle(t *testing.T, want wantRun, stdout string) {
	t.Helper()
	doc := l2ParseCheckstyle(t, stdout)
	l2SameValue(t, "checkstyle version", doc.Version, "10.0")

	// Files by name; errors within a file by rule, then instance, which is
	// the order of the results.
	failures := want.failures()
	sort.SliceStable(failures, func(i, j int) bool { return failures[i].sources[0] < failures[j].sources[0] })
	var files []l2CheckstyleFile
	for _, r := range failures {
		if len(files) == 0 || files[len(files)-1].Name != r.sources[0] {
			files = append(files, l2CheckstyleFile{Name: r.sources[0]})
		}
		f := &files[len(files)-1]
		f.Errors = append(f.Errors, l2CheckstyleError{
			Line:     1,
			Column:   1,
			Severity: l2CheckstyleSeverity[r.severity],
			Message:  r.failureMessage() + " Related: " + r.related,
			Source:   "kyn." + r.rule,
		})
	}
	l2SameValue(t, "checkstyle files", doc.Files, files)
}

// l2HeadlineRuns is what each case of data/headline reports in full. The
// --fail-on-empty case has no entry: explain does not take the flag.
func l2HeadlineRuns() map[string]wantRun {
	// run is the single rule r, "{n}.go" with "{n}.txt", over plain paths.
	run := func(headline, textHeadline string, exit int, changed []string, results ...l2Result) wantRun {
		w := wantRun{
			exit: exit, headline: headline, textHeadline: textHeadline,
			inputMode: "paths", results: results, changed: changed,
		}
		if len(results) == 0 {
			w.without = []string{"r"}
		}
		return w
	}
	a := func(status, severity, state string, touched bool) l2Result {
		return l2Result{
			rule: "r", instance: "a", status: status, severity: severity,
			sources: []string{"a.go"}, related: "a.txt", state: state, touched: touched,
		}
	}

	pass := a("pass", "error", "exists", true)
	pass.expect = []l2Expect{{"touched", ""}}

	fail := a("fail", "error", "exists", false)
	fail.reason, fail.message = "not_touched", "r: a.txt was not touched"
	fail.expect = []l2Expect{{"touched", "not_touched"}}

	warn := fail
	warn.severity = "warn"

	skipped := a("skipped", "error", "missing", false)
	skipped.reason = "related_missing"
	skipped.skipIf = &l2SkipIf{value: "missing", skipped: true}

	return map[string]wantRun{
		"pass":            run("PASS", "PASS", 0, []string{"a.go", "a.txt"}, pass),
		"fail":            run("FAIL", "FAIL", 1, []string{"a.go"}, fail),
		"non-blocking":    run("NON-BLOCKING", "NON-BLOCKING", 0, []string{"a.go"}, warn),
		"all-skipped":     run("PASS", "PASS (nothing evaluated: 1 skipped)", 0, []string{"a.go"}, skipped),
		"nothing-matched": run("PASS", "PASS (nothing matched)", 0, []string{"b.md"}),
	}
}

// TestLayer2 is the fixed rows of layer 2.
func TestLayer2(t *testing.T) {
	t.Run("renderings", l2Renderings)
	t.Run("headlines", l2Headlines)
	t.Run("skip-pass-info", l2SkipPassInfo)
	t.Run("several-sources", l2SeveralSources)
	t.Run("input-modes", l2InputModes)
	t.Run("severity", l2Severity)
	t.Run("empty-guard", l2EmptyGuard)
	t.Run("special-characters", l2SpecialCharacters)
}

// l2Renderings holds the binary to the hand-written goldens of the 03 section 8
// scenario and its empty run.
func l2Renderings(t *testing.T) {
	r := scenarioRepo(t)
	r.Write("README.md", "readme\n") // the empty run's changed path, untracked
	renderings, empty := conformance.Renderings(), conformance.Empty()
	if len(renderings) < 10 || len(empty) < 5 {
		t.Fatalf("%d renderings and %d empty-run goldens, want at least 10 and 5", len(renderings), len(empty))
	}
	for _, g := range slices.Concat(renderings, empty) {
		t.Run(g.Name, func(t *testing.T) {
			stdout, stderr, code := runKyn(t, r.Dir(), g.Args)
			if code != g.Exit || stderr != "" {
				t.Errorf("exit = %d, want %d; stderr: %q", code, g.Exit, stderr)
			}
			l2SameText(t, g.Name, stdout, string(g.Stdout))
		})
	}
}

func l2Headlines(t *testing.T) {
	cases := conformance.Headlines()
	if len(cases) != 6 {
		t.Fatalf("%d headline cases, want 6", len(cases))
	}
	runs := l2HeadlineRuns()
	// Counted from the cases, not from the subtests that ran, so that -run can
	// select one. The --fail-on-empty case has no nine renderings.
	full := 0
	for _, c := range cases {
		if !slices.Contains(c.Args, "--fail-on-empty") {
			full++
		}
	}
	if full != 5 {
		t.Fatalf("%d cases run the nine renderings, want 5", full)
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			dir := t.TempDir()
			writeTree(t, dir, c.Disk...)
			if err := os.WriteFile(filepath.Join(dir, "kyn.config.yaml"), c.Config, 0o644); err != nil {
				t.Fatalf("write config: %v", err)
			}

			rep := runReport(t, dir, slices.Concat(c.Args, []string{"--format", "json"}), "", c.Exit)
			if deref(rep.OK) != c.OK || deref(rep.Headline) != c.JSONHeadline {
				t.Errorf("ok = %v, headline = %v; want %t, %q", deref(rep.OK), deref(rep.Headline), c.OK, c.JSONHeadline)
			}
			stdout, stderr, code := runKyn(t, dir, c.Args)
			if first, _, _ := strings.Cut(stdout, "\n"); first != c.TextHeadline || code != c.Exit || stderr != "" {
				t.Errorf("first line = %q, exit = %d, stderr %q; want %q, %d", first, code, stderr, c.TextHeadline, c.Exit)
			}

			if slices.Contains(c.Args, "--fail-on-empty") {
				return
			}
			want, ok := runs[c.Name]
			if !ok {
				t.Fatalf("no expected run for headline case %q", c.Name)
			}
			assertNineRenderings(t, dir, c.Args[1:], "", want)
		})
	}
}

// l2SkipPassInfo: a pass, both skips, an info result with flags and a
// related-less info result, with two set-aside entries.
func l2SkipPassInfo(t *testing.T) {
	dir := t.TempDir()
	files := []string{"pay/x.go", "src/a.go", "src/a_test.go", "src/b.go"}
	writeTree(t, dir, files...)
	config := writeConfig(t, `version: 3
rules:
  go-test:
    match: "src/**/{name}.go"
    related: "{dir}/{name}_test.go"
    expect: touched
    skipIf: missing
  needs-test:
    match: "src/**/{name}.go"
    related: "{dir}/{name}_test.go"
    expect: none
    skipIf: exists
    flags: [needsTest]
  payments-review:
    match: "pay/**"
    expect: none
    flags: [paymentsReviewRequired]
    message: "Payments code changed."
`)
	// goTest and needsTest are the two instances of the src rules.
	result := func(rule, name, status, severity, state string, touched bool) l2Result {
		return l2Result{
			rule: rule, instance: "src/" + name, status: status, severity: severity,
			sources: []string{"src/" + name + ".go"},
			related: "src/" + name + "_test.go", state: state, touched: touched,
		}
	}

	passed := result("go-test", "a", "pass", "error", "exists", true)
	passed.skipIf = &l2SkipIf{value: "missing"}
	passed.expect = []l2Expect{{"touched", ""}}

	missing := result("go-test", "b", "skipped", "error", "missing", false)
	missing.reason = "related_missing"
	missing.skipIf = &l2SkipIf{value: "missing", skipped: true}

	exists := result("needs-test", "a", "skipped", "info", "exists", true)
	exists.reason = "related_exists"
	exists.skipIf = &l2SkipIf{value: "exists", skipped: true}

	flagged := result("needs-test", "b", "info", "info", "missing", false)
	flagged.flags = []string{"needsTest"}
	flagged.skipIf = &l2SkipIf{value: "exists"}
	flagged.expect = []l2Expect{{"none", ""}}

	payments := l2Result{
		rule: "payments-review", instance: "(all)", status: "info", severity: "info",
		message: "Payments code changed.", sources: []string{"pay/x.go"},
		flags:  []string{"paymentsReviewRequired"},
		expect: []l2Expect{{"none", ""}},
	}

	want := wantRun{
		exit: 0, headline: "PASS", textHeadline: "PASS", inputMode: "paths",
		results: []l2Result{passed, missing, exists, flagged, payments},
		setAside: []l2SetAside{
			{"go-test", "src/a_test.go", "{dir}/{name}_test.go"},
			{"needs-test", "src/a_test.go", "{dir}/{name}_test.go"},
		},
		flags:   []string{"needsTest", "paymentsReviewRequired"},
		changed: files,
	}
	// The counts the row names, independently of the results above.
	l2SameValue(t, "model summary", want.summary(), jsonSummary{Evaluated: 3, Passed: 1, Info: 2, Skipped: 2})

	assertNineRenderings(t, dir, []string{"-c", config, "--files", strings.Join(files, ",")}, "", want)
}

// l2SeveralSources: one instance with an added and a modified source, under
// two changeType rules.
func l2SeveralSources(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, "mod/README.md", "mod/new.tf", "mod/old.tf")
	config := writeConfig(t, `version: 3
rules:
  readme-added:
    match: "mod/*.tf"
    related: "{dir}/README.md"
    expect: touched
    changeType: added
  readme-renamed:
    match: "mod/*.tf"
    related: "{dir}/README.md"
    expect: touched
    changeType: renamed
`)
	result := func(rule, status string) l2Result {
		return l2Result{
			rule: rule, instance: "mod", status: status, severity: "error",
			sources: []string{"mod/new.tf", "mod/old.tf"}, related: "mod/README.md", state: "exists",
		}
	}
	const seen = "sources added, modified"

	failed := result("readme-added", "fail")
	failed.reason, failed.message = "not_touched", "readme-added: mod/README.md was not touched"
	failed.changeType = &l2ChangeType{values: []string{"added"}, matched: true, seen: seen}
	failed.expect = []l2Expect{{"touched", "not_touched"}}

	skipped := result("readme-renamed", "skipped")
	skipped.reason = "change_type"
	skipped.changeType = &l2ChangeType{values: []string{"renamed"}, seen: seen}

	want := wantRun{
		exit: 1, headline: "FAIL", textHeadline: "FAIL", inputMode: "name-status", removalInfo: true,
		results: []l2Result{failed, skipped},
		changed: []string{"mod/new.tf", "mod/old.tf"},
	}
	args := []string{"-c", config, "--stdin", "--name-status"}
	const stream = "A\tmod/new.tf\nM\tmod/old.tf\n"
	assertNineRenderings(t, dir, args, stream, want)

	stdout, stderr, code := runKynStdin(t, dir, slices.Concat([]string{"explain"}, args), stream)
	if code != 0 || stderr != "" {
		t.Fatalf("explain: exit = %d, stderr %q", code, stderr)
	}
	for _, line := range []string{
		"  ChangeType: added: matched (sources added, modified)\n",
		"  ChangeType: renamed: not matched (sources added, modified)\n",
	} {
		if !strings.Contains(stdout, line) {
			t.Errorf("explain text lacks %q:\n%s", line, stdout)
		}
	}
}

// l2InputModes: one change, the test renamed away, in each input mode.
func l2InputModes(t *testing.T) {
	r := testrepo.New(t)
	writeFiles(r, "v1", "src/a.go", "src/a_test.go")
	base := r.Commit("base")
	r.Ref("refs/remotes/origin/main", base)
	writeFiles(r, "v2", "src/a.go")
	r.Rename("src/a_test.go", "src/old.txt")
	head := r.Commit("move the test away")
	const stream = "M\tsrc/a.go\nR100\tsrc/a_test.go\tsrc/old.txt\n"
	if got := r.Git("diff", "--name-status", "-M", base, head) + "\n"; got != stream {
		t.Fatalf("diff = %q, want %q", got, stream)
	}
	config := goTestConfig(t, "skipIf: missing")
	list := l2ListFile(t, "src/a.go\nsrc/old.txt\n")

	// want is the run of an input mode: with removal information the test is
	// removed, without it the test is merely missing.
	want := func(mode string) wantRun {
		res := l2Result{
			rule: "go-test", instance: "src/a", severity: "error",
			sources: []string{"src/a.go"}, related: "src/a_test.go",
			skipIf: &l2SkipIf{value: "missing"},
		}
		w := wantRun{inputMode: mode, changed: []string{"src/a.go", "src/old.txt"}}
		if mode == "paths" {
			res.status, res.reason, res.state = "skipped", "related_missing", "missing"
			res.skipIf.skipped = true
			w.headline, w.textHeadline = "PASS", "PASS (nothing evaluated: 1 skipped)"
		} else {
			res.status, res.reason, res.state = "fail", "removed", "removed"
			res.message = "go-test: src/a_test.go was removed by this change"
			res.expect = []l2Expect{{"touched", "removed"}}
			w.exit, w.headline, w.textHeadline = 1, "FAIL", "FAIL"
			w.removalInfo, w.removed = true, []string{"src/a_test.go"}
		}
		w.results = []l2Result{res}
		return w
	}

	for _, row := range []struct {
		name  string
		input []string
		stdin string
		mode  string
	}{
		{"git", []string{"--base", "origin/main", "--head", "HEAD"}, "", "git"},
		{"name-status", []string{"--stdin", "--name-status"}, stream, "name-status"},
		{"files-from", []string{"--files-from", list}, "", "paths"},
		{"files", []string{"--files", "src/a.go,src/old.txt"}, "", "paths"},
	} {
		t.Run(row.name, func(t *testing.T) {
			assertNineRenderings(t, r.Dir(), slices.Concat([]string{"-c", config}, row.input), row.stdin, want(row.mode))
		})
	}
}

// l2ListFile writes a --files-from list outside every fixture tree.
func l2ListFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "changed.txt")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write list: %v", err)
	}
	return path
}

// l2Severity: one failing rule, for each severity and --fail-on.
func l2Severity(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, "a.go")
	rows := []struct {
		severity, failOn, headline string
		exit, errors, warnings     int
	}{
		{"error", "error", "FAIL", 1, 1, 0},
		{"error", "warn", "FAIL", 1, 1, 0},
		{"warn", "error", "NON-BLOCKING", 0, 0, 1},
		{"warn", "warn", "FAIL", 1, 0, 1},
		{"info", "error", "NON-BLOCKING", 0, 0, 0},
		{"info", "warn", "NON-BLOCKING", 0, 0, 0},
	}
	for _, row := range rows {
		t.Run(row.severity+"/fail-on="+row.failOn, func(t *testing.T) {
			config := writeConfig(t, ruleYAML("r",
				`match: "{n}.go"`, `related: "{n}.txt"`, "expect: exists", "severity: "+row.severity))
			want := wantRun{
				exit: row.exit, headline: row.headline, textHeadline: row.headline, inputMode: "paths",
				results: []l2Result{{
					rule: "r", instance: "a", status: "fail", severity: row.severity,
					reason: "missing", message: "r: a.txt does not exist",
					sources: []string{"a.go"}, related: "a.txt", state: "missing",
					expect: []l2Expect{{"exists", "missing"}},
				}},
				changed: []string{"a.go"},
			}
			l2SameValue(t, "model summary", want.summary(),
				jsonSummary{Evaluated: 1, Failed: 1, Errors: row.errors, Warnings: row.warnings})
			assertNineRenderings(t, dir, []string{"-c", config, "--files", "a.go", "--fail-on", row.failOn}, "", want)
		})
	}
}

// l2EmptyGuard: the preview honors --fail-on-empty (03 section 9).
func l2EmptyGuard(t *testing.T) {
	dir := t.TempDir()
	config := writeConfig(t, ruleYAML("r", `match: "{n}.go"`, `related: "{n}.txt"`, "expect: touched"))
	want := wantRun{inputMode: "paths", without: []string{"r"}, changed: []string{"b.md"}}

	for _, format := range []string{"text", "json"} {
		t.Run(format, func(t *testing.T) {
			args := []string{"check", "-c", config, "--files", "b.md", "--dry-run-resolve", "--format", format}
			check := func(args []string, exit int) string {
				t.Helper()
				stdout, stderr, code := runKyn(t, dir, args)
				if code != exit || stderr != "" {
					t.Fatalf("kyn %v: exit = %d, want %d; stderr %q", args, code, exit, stderr)
				}
				return stdout
			}
			guarded := check(slices.Concat(args, []string{"--fail-on-empty"}), 1)
			l2SameText(t, "guarded preview", guarded, check(args, 0))
			if format == "text" {
				l2SameText(t, "preview", guarded, want.previewText())
				return
			}
			l2PreviewJSON(t, want, guarded)
		})
	}
}

// l2SpecialCharacters: no machine format mangles a name with &, a space and a
// non-ASCII letter.
func l2SpecialCharacters(t *testing.T) {
	const source, related = "src/a&b é.go", "src/a&b é.txt"
	dir := t.TempDir()
	writeTree(t, dir, source)
	config := writeConfig(t, ruleYAML("r", `match: "src/{n}.go"`, `related: "{dir}/{n}.txt"`, "expect: touched"))
	args := []string{"-c", config, "--files", source}
	assertNineRenderings(t, dir, args, "", wantRun{
		exit: 1, headline: "FAIL", textHeadline: "FAIL", inputMode: "paths",
		results: []l2Result{{
			rule: "r", instance: "src/a&b é", status: "fail", severity: "error",
			reason: "missing", message: "r: " + related + " does not exist",
			sources: []string{source}, related: related, state: "missing",
			expect: []l2Expect{{"touched", "missing"}},
		}},
		changed: []string{source},
	})

	for _, row := range []struct {
		args []string
		exit int
	}{
		{[]string{"check", "--format", "json"}, 1},
		{[]string{"explain", "--format", "json"}, 0},
		{[]string{"check", "--dry-run-resolve", "--format", "json"}, 0},
		{[]string{"check", "--format", "sarif"}, 1},
		{[]string{"check", "--format", "rdjson"}, 1},
	} {
		stdout, stderr, code := runKyn(t, dir, slices.Concat(row.args, args))
		if code != row.exit || stderr != "" {
			t.Fatalf("kyn %v: exit = %d, stderr %q", row.args, code, stderr)
		}
		if !strings.Contains(stdout, `"`+source+`"`) || strings.Contains(stdout, `\u0026`) {
			t.Errorf("kyn %v does not write %q as it is:\n%s", row.args, source, stdout)
		}
	}

	stdout, stderr, code := runKyn(t, dir, slices.Concat([]string{"check", "--format", "checkstyle"}, args))
	if code != 1 || stderr != "" {
		t.Fatalf("checkstyle: exit = %d, stderr %q", code, stderr)
	}
	if files := l2ParseCheckstyle(t, stdout).Files; len(files) != 1 || files[0].Name != source {
		t.Errorf("checkstyle files = %+v, want one named %q", files, source)
	}
}

// TestPlainPathDifferences is the table of 02 section 6, "What plain-path modes
// lose".
func TestPlainPathDifferences(t *testing.T) {
	// repo commits src/a.go, and src/a_test.go when hasTest, on origin/main,
	// then a head that modifies the source and, when deleteTest, deletes the
	// test.
	repo := func(t *testing.T, deleteTest bool) *testrepo.Repo {
		t.Helper()
		r := testrepo.New(t)
		writeFiles(r, "v1", "src/a.go", "src/a_test.go")
		base := r.Commit("base")
		r.Ref("refs/remotes/origin/main", base)
		writeFiles(r, "v2", "src/a.go")
		diff := "M\tsrc/a.go"
		if deleteTest {
			r.Remove("src/a_test.go")
			diff += "\nD\tsrc/a_test.go"
		}
		head := r.Commit("head")
		if got := r.Git("diff", "--name-status", "-M", base, head); got != diff {
			t.Fatalf("diff = %q, want %q", got, diff)
		}
		return r
	}
	rule := func(t *testing.T, fields ...string) string {
		t.Helper()
		return writeConfig(t, ruleYAML("go-test", slices.Concat([]string{
			`match: "**/{name}.go"`, `related: "{dir}/{name}_test.go"`,
		}, fields)...))
	}
	// plain runs a plain list through --files and --files-from.
	plain := func(t *testing.T, dir, config string, exit int, outcome string, paths ...string) {
		t.Helper()
		for _, input := range [][]string{
			{"--files", strings.Join(paths, ",")},
			{"--files-from", l2ListFile(t, strings.Join(paths, "\n")+"\n")},
		} {
			args := slices.Concat([]string{"check", "-c", config, "--format", "json"}, input)
			wantOutcomes(t, runReport(t, dir, args, "", exit), outcome)
		}
	}
	git := func(t *testing.T, dir, config string, exit int, outcome string) {
		t.Helper()
		wantOutcomes(t, runReport(t, dir, gitRefs("check", config), "", exit), outcome)
	}

	deleted := repo(t, true)
	unlisted := []string{"src/a.go"}
	listed := []string{"src/a.go", "src/a_test.go"}

	for _, row := range []struct {
		name    string
		fields  []string
		paths   []string
		exit    int // plain
		outcome string
	}{
		{"1 not listed, touched skipIf=missing", []string{"expect: touched", "skipIf: missing"},
			unlisted, 0, "src/a skipped related_missing missing"},
		{"1 not listed, untouched", []string{"expect: untouched"},
			unlisted, 0, "src/a pass - missing"},
		{"2 listed, touched", []string{"expect: touched"},
			listed, 0, "src/a pass - missing"},
		{"2 listed, untouched", []string{"expect: untouched"},
			listed, 1, "src/a fail touched missing"},
		{"2 listed, touched skipIf=missing", []string{"expect: touched", "skipIf: missing"},
			listed, 0, "src/a skipped related_missing missing"},
	} {
		t.Run(row.name, func(t *testing.T) {
			config := rule(t, row.fields...)
			// In git mode every row fails: the test was removed.
			git(t, deleted.Dir(), config, 1, "src/a fail removed removed")
			plain(t, deleted.Dir(), config, row.exit, row.outcome, row.paths...)
		})
	}

	t.Run("3 changeType added", func(t *testing.T) {
		r := testrepo.New(t)
		r.Write("README.md", "readme\n")
		r.Ref("refs/remotes/origin/main", r.Commit("base"))
		writeFiles(r, "v1", "src/a.go", "src/a_test.go")
		r.Commit("add the source and its test")
		config := rule(t, "expect: touched", "changeType: added")

		git(t, r.Dir(), config, 0, "src/a pass - exists")
		plain(t, r.Dir(), config, 0, "src/a skipped change_type exists", "src/a.go", "src/a_test.go")
	})

	t.Run("4 source not in the tree", func(t *testing.T) {
		r := repo(t, false)
		if err := os.Remove(filepath.Join(r.Dir(), "src", "a.go")); err != nil {
			t.Fatalf("remove the source: %v", err)
		}
		config := rule(t, "expect: touched")

		wantError(t, r.Dir(), gitRefs("check", config), "", 3,
			"src/a.go is modified in base...head but is not in the working tree; check out head")

		rep := runReport(t, r.Dir(), []string{"check", "-c", config, "--files", "src/a.go", "--format", "json"}, "", 0)
		wantOutcomes(t, rep)

		stdout, stderr, code := runKyn(t, r.Dir(),
			[]string{"check", "-c", config, "--files", "src/a.go", "--dry-run-resolve", "--format", "json"})
		if code != 0 || stderr != "" {
			t.Fatalf("preview: exit = %d, stderr %q", code, stderr)
		}
		l2PreviewJSON(t, wantRun{
			inputMode: "paths", without: []string{"go-test"},
			changed: []string{"src/a.go"}, dropped: []string{"src/a.go"},
		}, stdout)
	})

	// On a clean checkout skipIf: exists and expect: absent see the same thing
	// in both modes, whether or not the deleted file is listed.
	t.Run("skipIf=exists and expect=absent", func(t *testing.T) {
		present := repo(t, false)
		gate := rule(t, "expect: none", "skipIf: exists", "flags: [f]")
		absent := rule(t, "expect: absent")

		git(t, deleted.Dir(), gate, 0, "src/a info - removed")
		git(t, deleted.Dir(), absent, 0, "src/a pass - removed")
		for _, paths := range [][]string{unlisted, listed} {
			plain(t, deleted.Dir(), gate, 0, "src/a info - missing", paths...)
			plain(t, deleted.Dir(), absent, 0, "src/a pass - missing", paths...)
		}

		git(t, present.Dir(), gate, 0, "src/a skipped related_exists exists")
		git(t, present.Dir(), absent, 1, "src/a fail exists exists")
		plain(t, present.Dir(), gate, 0, "src/a skipped related_exists exists", unlisted...)
		plain(t, present.Dir(), absent, 1, "src/a fail exists exists", unlisted...)
	})
}
