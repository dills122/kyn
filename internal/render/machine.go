package render

import (
	"encoding/xml"
	"io"
	"sort"

	"github.com/dills122/kyn/internal/engine"
	"github.com/dills122/kyn/internal/policy"
)

// The machine formats (03 §8 "SARIF", "RDJSON", "Checkstyle") carry failed
// results only. With --fail-on-empty and no instance, each carries one
// synthetic diagnostic instead (03 §8 "The empty-run diagnostic").

const (
	emptyRuleID  = "kyn/fail-on-empty"
	emptyMessage = "no rule produced an instance"
)

// The structs below are the 03 §8 SARIF shapes, in key order.

type sarifDoc struct {
	Version string     `json:"version"`
	Schema  string     `json:"$schema"`
	Runs    []sarifRun `json:"runs"`
}

type sarifRun struct {
	Tool    sarifTool     `json:"tool"`
	Results []sarifResult `json:"results"`
}

type sarifTool struct {
	Driver sarifDriver `json:"driver"`
}

type sarifDriver struct {
	Name           string      `json:"name"`
	InformationURI string      `json:"informationUri"`
	Rules          []sarifRule `json:"rules"`
}

type sarifRule struct {
	ID                   string      `json:"id"`
	ShortDescription     sarifText   `json:"shortDescription"`
	FullDescription      *sarifText  `json:"fullDescription,omitempty"` // nil without why
	DefaultConfiguration sarifConfig `json:"defaultConfiguration"`
}

type sarifText struct {
	Text string `json:"text"`
}

type sarifConfig struct {
	Level string `json:"level"`
}

type sarifResult struct {
	RuleID           string           `json:"ruleId"`
	Level            string           `json:"level"`
	Message          sarifText        `json:"message"`
	Locations        []sarifLocation  `json:"locations,omitempty"`        // nil for the empty-run diagnostic
	RelatedLocations []sarifLocation  `json:"relatedLocations,omitempty"` // nil for the empty-run diagnostic
	Properties       *sarifProperties `json:"properties,omitempty"`       // nil for the empty-run diagnostic
}

type sarifLocation struct {
	PhysicalLocation sarifPhysical `json:"physicalLocation"`
	Message          sarifText     `json:"message"`
}

type sarifPhysical struct {
	ArtifactLocation sarifArtifact `json:"artifactLocation"`
}

type sarifArtifact struct {
	URI string `json:"uri"`
}

type sarifProperties struct {
	InstanceName string   `json:"instanceName"`
	Reason       string   `json:"reason,omitempty"`
	RelatedState string   `json:"relatedState,omitempty"`
	Related      string   `json:"related,omitempty"`
	Sources      []string `json:"sources"`
	Severity     string   `json:"severity"`
}

// The structs below are the 03 §8 RDJSON shapes, in key order.

type rdjsonDoc struct {
	Source      rdjsonSource       `json:"source"`
	Diagnostics []rdjsonDiagnostic `json:"diagnostics"`
}

type rdjsonSource struct {
	Name string `json:"name"`
}

type rdjsonDiagnostic struct {
	Message          string          `json:"message"`
	Location         *rdjsonLocation `json:"location,omitempty"` // nil for the empty-run diagnostic
	Severity         string          `json:"severity"`
	Source           rdjsonSource    `json:"source"`
	Code             rdjsonCode      `json:"code"`
	OriginalOutput   string          `json:"originalOutput,omitempty"`
	RelatedLocations []rdjsonRelated `json:"relatedLocations,omitempty"`
}

type rdjsonLocation struct {
	Path  string      `json:"path"`
	Range rdjsonRange `json:"range"`
}

type rdjsonRange struct {
	Start rdjsonPosition `json:"start"`
}

type rdjsonPosition struct {
	Line   int `json:"line"`
	Column int `json:"column"`
}

type rdjsonCode struct {
	Value string `json:"value"`
}

type rdjsonRelated struct {
	Message  string         `json:"message"`
	Location rdjsonLocation `json:"location"`
}

// The structs below are the 03 §8 Checkstyle shapes. encoding/xml escapes
// every attribute value.

type checkstyleXML struct {
	XMLName xml.Name         `xml:"checkstyle"`
	Version string           `xml:"version,attr"`
	Files   []checkstyleFile `xml:"file"`
}

type checkstyleFile struct {
	Name   string            `xml:"name,attr"`
	Errors []checkstyleError `xml:"error"`
}

type checkstyleError struct {
	Line     int    `xml:"line,attr,omitempty"`   // 0 for the empty-run diagnostic
	Column   int    `xml:"column,attr,omitempty"` // 0 for the empty-run diagnostic
	Severity string `xml:"severity,attr"`
	Message  string `xml:"message,attr"`
	Source   string `xml:"source,attr"`
}

// SARIF writes `check --format sarif` (03 §8): every rule in tool.driver.rules,
// and one result per failure in Results order. The output already ends with a
// newline; callers add none.
func SARIF(w io.Writer, r *engine.Run) error {
	driver := sarifDriver{
		Name:           "kyn",
		InformationURI: "https://github.com/dills122/kyn",
		Rules:          make([]sarifRule, 0, len(r.Rules)),
	}
	for _, rule := range r.Rules {
		sr := sarifRule{
			ID:                   rule.ID,
			ShortDescription:     sarifText{Text: rule.ID},
			DefaultConfiguration: sarifConfig{Level: sarifLevel(rule.Severity)},
		}
		if rule.Message != "" {
			sr.ShortDescription.Text = rule.Message
		}
		if rule.Why != "" {
			sr.FullDescription = &sarifText{Text: rule.Why}
		}
		driver.Rules = append(driver.Rules, sr)
	}

	results := []sarifResult{}
	for _, res := range failures(r) {
		sr := sarifResult{
			RuleID:  ruleID(res),
			Level:   sarifLevel(severity(res)),
			Message: sarifText{Text: failureMessage(res)},
			Properties: &sarifProperties{
				InstanceName: res.Name,
				Reason:       string(res.Reason),
				RelatedState: string(res.State),
				Related:      res.Related,
				Sources:      paths(res.Sources),
				Severity:     string(severity(res)),
			},
		}
		if len(res.Sources) > 0 {
			sr.Locations = []sarifLocation{sarifLoc(res.Sources[0].Path, "source")}
		}
		if res.Related != "" {
			sr.RelatedLocations = []sarifLocation{sarifLoc(res.Related, relatedMessage(res))}
		}
		results = append(results, sr)
	}
	if emptyDiagnostic(r) {
		results = append(results, sarifResult{
			RuleID:  emptyRuleID,
			Level:   sarifLevel("error"),
			Message: sarifText{Text: emptyMessage},
		})
	}

	return writeJSON(w, sarifDoc{
		Version: "2.1.0",
		Schema:  "https://json.schemastore.org/sarif-2.1.0.json",
		Runs:    []sarifRun{{Tool: sarifTool{Driver: driver}, Results: results}},
	})
}

// RDJSON writes `check --format rdjson` (03 §8): one diagnostic per failure
// in Results order, located at line 1, column 1 of the first source. The
// output already ends with a newline; callers add none.
func RDJSON(w io.Writer, r *engine.Run) error {
	kyn := rdjsonSource{Name: "kyn"}
	diags := []rdjsonDiagnostic{}
	for _, res := range failures(r) {
		d := rdjsonDiagnostic{
			Message:  failureMessage(res),
			Severity: rdjsonSeverity(severity(res)),
			Source:   kyn,
			Code:     rdjsonCode{Value: ruleID(res)},
		}
		if len(res.Sources) > 0 {
			first := res.Sources[0].Path
			d.Location = rdjsonLoc(first)
			d.OriginalOutput = first + ":1:1: [" + ruleID(res) + "] " + res.Message
		}
		if res.Related != "" {
			d.RelatedLocations = []rdjsonRelated{{Message: relatedMessage(res), Location: *rdjsonLoc(res.Related)}}
		}
		diags = append(diags, d)
	}
	if emptyDiagnostic(r) {
		diags = append(diags, rdjsonDiagnostic{
			Message:  emptyMessage,
			Severity: rdjsonSeverity("error"),
			Source:   kyn,
			Code:     rdjsonCode{Value: emptyRuleID},
		})
	}
	return writeJSON(w, rdjsonDoc{Source: kyn, Diagnostics: diags})
}

// Checkstyle writes `check --format checkstyle` (03 §8): one <file> per
// first-source path, sorted, each holding its failures sorted by rule ID,
// then instance name. configPath (relative to --cwd, or its base name) names
// the file of the empty-run diagnostic.
func Checkstyle(w io.Writer, r *engine.Run, configPath string) error {
	type entry struct {
		file, ruleID, name string
		err                checkstyleError
	}
	var entries []entry
	for _, res := range failures(r) {
		e := entry{ruleID: ruleID(res), name: res.Name, err: checkstyleError{
			Line:     1,
			Column:   1,
			Severity: checkstyleSeverity(severity(res)),
			Message:  failureMessage(res),
			Source:   "kyn." + ruleID(res),
		}}
		if len(res.Sources) > 0 {
			e.file = res.Sources[0].Path
		}
		if res.Related != "" {
			e.err.Message += " Related: " + res.Related
		}
		entries = append(entries, e)
	}
	if emptyDiagnostic(r) {
		entries = append(entries, entry{file: configPath, ruleID: emptyRuleID, err: checkstyleError{
			Severity: checkstyleSeverity("error"),
			Message:  emptyMessage,
			Source:   "kyn." + emptyRuleID,
		}})
	}
	sort.SliceStable(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		if a.file != b.file {
			return a.file < b.file
		}
		if a.ruleID != b.ruleID {
			return a.ruleID < b.ruleID
		}
		return a.name < b.name
	})

	doc := checkstyleXML{Version: "10.0"}
	for i, e := range entries {
		if i == 0 || e.file != entries[i-1].file {
			doc.Files = append(doc.Files, checkstyleFile{Name: e.file})
		}
		f := &doc.Files[len(doc.Files)-1]
		f.Errors = append(f.Errors, e.err)
	}

	body, err := xml.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	out := make([]byte, 0, len(xml.Header)+len(body)+1)
	out = append(out, xml.Header...)
	out = append(out, body...)
	out = append(out, '\n')
	_, err = w.Write(out)
	return err
}

// failures returns the failed results, in Results order.
func failures(r *engine.Run) []*engine.Result {
	var out []*engine.Result
	for i := range r.Results {
		if r.Results[i].Status == engine.StatusFail {
			out = append(out, &r.Results[i])
		}
	}
	return out
}

// emptyDiagnostic reports whether the run carries the synthetic empty-run
// diagnostic: --fail-on-empty and no instance.
func emptyDiagnostic(r *engine.Run) bool {
	return r.FailOnEmpty && r.Summary.Empty
}

// failureMessage is `<Message> (instance: <name>, <reason text>)`.
func failureMessage(res *engine.Result) string {
	return res.Message + " (instance: " + res.Name + ", " + res.Reason.Text() + ")"
}

// relatedMessage is `related file (<state>)`.
func relatedMessage(res *engine.Result) string {
	return "related file (" + string(res.State) + ")"
}

// ruleID is the result's rule ID, or "" without a rule.
func ruleID(res *engine.Result) string {
	if res.Rule == nil {
		return ""
	}
	return res.Rule.ID
}

// severity is the result's rule severity, or "" without a rule.
func severity(res *engine.Result) policy.Severity {
	if res.Rule == nil {
		return ""
	}
	return res.Rule.Severity
}

func sarifLoc(uri, message string) sarifLocation {
	return sarifLocation{
		PhysicalLocation: sarifPhysical{ArtifactLocation: sarifArtifact{URI: uri}},
		Message:          sarifText{Text: message},
	}
}

func rdjsonLoc(path string) *rdjsonLocation {
	return &rdjsonLocation{Path: path, Range: rdjsonRange{Start: rdjsonPosition{Line: 1, Column: 1}}}
}

// sarifLevel maps a severity to a SARIF level: warn to warning, info to note,
// and error (the policy default) to error.
func sarifLevel(s policy.Severity) string {
	switch s {
	case "warn":
		return "warning"
	case "info":
		return "note"
	}
	return "error"
}

// rdjsonSeverity maps a severity to an RDJSON severity: WARNING, INFO, or
// ERROR.
func rdjsonSeverity(s policy.Severity) string {
	switch s {
	case "warn":
		return "WARNING"
	case "info":
		return "INFO"
	}
	return "ERROR"
}

// checkstyleSeverity maps a severity to a Checkstyle severity: warning, info,
// or error.
func checkstyleSeverity(s policy.Severity) string {
	switch s {
	case "warn":
		return "warning"
	case "info":
		return "info"
	}
	return "error"
}
