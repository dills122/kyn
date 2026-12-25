package render

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"strings"
	"testing"

	"github.com/dills122/kyn/internal/changeset"
	"github.com/dills122/kyn/internal/engine"
	"github.com/dills122/kyn/internal/policy"
)

func TestMachineGoldens(t *testing.T) {
	for _, g := range goldens(t, "sarif", "rdjson", "checkstyle", "empty-sarif", "empty-rdjson", "empty-checkstyle") {
		t.Run(g.Name, func(t *testing.T) { checkGolden(t, g) })
	}
}

// machineRule is a rule with a related template and the given severity.
func machineRule(id string, sev policy.Severity) *policy.Rule {
	return &policy.Rule{ID: id, Severity: sev, Expect: []policy.Assertion{"touched"}}
}

// failure is a failed result of rule over sources, whose related path is
// missing.
func failure(rule *policy.Rule, name, related string, sources ...string) engine.Result {
	var cs []changeset.Change
	for _, s := range sources {
		cs = append(cs, changeset.Change{Path: s, Status: changeset.Modified})
	}
	return engine.Result{
		Instance: engine.Instance{Rule: rule, Name: name, Sources: cs, Related: related, State: engine.StateMissing},
		Status:   engine.StatusFail,
		Reason:   engine.ReasonMissing,
		Message:  "msg " + rule.ID,
		Flags:    []string{},
	}
}

// machineRun is a git-mode run over rules holding results.
func machineRun(rules []*policy.Rule, results ...engine.Result) *engine.Run {
	return &engine.Run{Mode: changeset.ModeGit, RemovalInfo: true, Rules: rules, Results: results}
}

// machineFormats writes r in each machine format.
var machineFormats = []struct {
	name  string
	write func(*bytes.Buffer, *engine.Run) error
}{
	{"sarif", func(b *bytes.Buffer, r *engine.Run) error { return SARIF(b, r) }},
	{"rdjson", func(b *bytes.Buffer, r *engine.Run) error { return RDJSON(b, r) }},
	{"checkstyle", func(b *bytes.Buffer, r *engine.Run) error { return Checkstyle(b, r, configPath) }},
}

// checkstyleDoc reads a Checkstyle report back.
type checkstyleDoc struct {
	Files []struct {
		Name   string `xml:"name,attr"`
		Errors []struct {
			Line     int    `xml:"line,attr"`
			Severity string `xml:"severity,attr"`
			Message  string `xml:"message,attr"`
			Source   string `xml:"source,attr"`
		} `xml:"error"`
	} `xml:"file"`
}

func TestMachineEdges(t *testing.T) {
	write := func(t *testing.T, name string, r *engine.Run) string {
		t.Helper()
		for _, f := range machineFormats {
			if f.name == name {
				var b bytes.Buffer
				if err := f.write(&b, r); err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				return b.String()
			}
		}
		t.Fatalf("unknown format %q", name)
		return ""
	}

	t.Run("severity maps per format", func(t *testing.T) {
		for _, tc := range []struct {
			sev                       policy.Severity
			sarif, rdjson, checkstyle string
		}{
			{"error", `"level": "error"`, `"severity": "ERROR"`, `severity="error"`},
			{"warn", `"level": "warning"`, `"severity": "WARNING"`, `severity="warning"`},
			{"info", `"level": "note"`, `"severity": "INFO"`, `severity="info"`},
		} {
			rule := machineRule("r", tc.sev)
			r := machineRun([]*policy.Rule{rule}, failure(rule, "a", "a_test.go", "a.go"))
			sarif := write(t, "sarif", r)
			// Once for the rule's defaultConfiguration, once for the result.
			if n := strings.Count(sarif, tc.sarif); n != 2 {
				t.Errorf("%s: sarif has %q %d times, want 2:\n%s", tc.sev, tc.sarif, n, sarif)
			}
			if got := write(t, "rdjson", r); !strings.Contains(got, tc.rdjson) {
				t.Errorf("%s: rdjson lacks %q:\n%s", tc.sev, tc.rdjson, got)
			}
			if got := write(t, "checkstyle", r); !strings.Contains(got, tc.checkstyle) {
				t.Errorf("%s: checkstyle lacks %q:\n%s", tc.sev, tc.checkstyle, got)
			}
		}
	})

	t.Run("failures only", func(t *testing.T) {
		rule := machineRule("r", "error")
		pass := failure(rule, "p", "p_test.go", "p.go")
		pass.Status, pass.Reason, pass.Message = engine.StatusPass, "", ""
		skipped := failure(rule, "s", "s_test.go", "s.go")
		skipped.Status, skipped.Reason, skipped.Message = engine.StatusSkipped, engine.ReasonRelatedMissing, ""
		info := failure(&policy.Rule{ID: "n", Severity: "info", Expect: []policy.Assertion{"none"}}, "i", "", "i.go")
		info.Status, info.Reason, info.Message = engine.StatusInfo, "", "note"
		fail := failure(rule, "f", "f_test.go", "f.go")
		r := machineRun([]*policy.Rule{rule}, pass, fail, skipped, info)
		for _, f := range machineFormats {
			got := write(t, f.name, r)
			for _, p := range []string{"p.go", "s.go", "i.go"} {
				if strings.Contains(got, p) {
					t.Errorf("%s carries non-failure source %q:\n%s", f.name, p, got)
				}
			}
			if !strings.Contains(got, "f.go") {
				t.Errorf("%s lacks the failure's source f.go:\n%s", f.name, got)
			}
		}

		var s struct {
			Runs []struct {
				Results []struct {
					RuleID string `json:"ruleId"`
				} `json:"results"`
			} `json:"runs"`
		}
		if err := json.Unmarshal([]byte(write(t, "sarif", r)), &s); err != nil {
			t.Fatalf("sarif: %v", err)
		}
		if len(s.Runs) != 1 || len(s.Runs[0].Results) != 1 {
			t.Errorf("sarif runs = %+v, want one run with one result", s.Runs)
		}
		var d struct {
			Diagnostics []struct {
				Location struct {
					Path string `json:"path"`
				} `json:"location"`
			} `json:"diagnostics"`
		}
		if err := json.Unmarshal([]byte(write(t, "rdjson", r)), &d); err != nil {
			t.Fatalf("rdjson: %v", err)
		}
		if len(d.Diagnostics) != 1 || d.Diagnostics[0].Location.Path != "f.go" {
			t.Errorf("rdjson diagnostics = %+v, want one at f.go", d.Diagnostics)
		}
		var doc checkstyleDoc
		if err := xml.Unmarshal([]byte(write(t, "checkstyle", r)), &doc); err != nil {
			t.Fatalf("checkstyle: %v", err)
		}
		if len(doc.Files) != 1 || doc.Files[0].Name != "f.go" || len(doc.Files[0].Errors) != 1 {
			t.Errorf("checkstyle files = %+v, want one f.go with one error", doc.Files)
		}
	})

	t.Run("no failures and no fail-on-empty", func(t *testing.T) {
		r := machineRun(nil)
		r.Summary.Empty = true // FailOnEmpty is false, so no synthetic diagnostic
		sarif := write(t, "sarif", r)
		for _, want := range []string{`"rules": []`, `"results": []`} {
			if !strings.Contains(sarif, want) {
				t.Errorf("sarif lacks %q:\n%s", want, sarif)
			}
		}
		if got := write(t, "rdjson", r); !strings.Contains(got, `"diagnostics": []`) {
			t.Errorf("rdjson lacks empty diagnostics:\n%s", got)
		}
		cs := write(t, "checkstyle", r)
		if strings.Contains(cs, "<file") {
			t.Errorf("checkstyle has a <file>:\n%s", cs)
		}
		want := xml.Header + `<checkstyle version="10.0"></checkstyle>` + "\n"
		if cs != want {
			t.Errorf("checkstyle = %q, want %q", cs, want)
		}
		for _, f := range machineFormats {
			if got := write(t, f.name, r); strings.Contains(got, "fail-on-empty") || strings.Contains(got, "null") {
				t.Errorf("%s:\n%s", f.name, got)
			}
		}
	})

	t.Run("Review Focus 3: special characters in paths", func(t *testing.T) {
		odd := `src/<a&b>"é.ts`
		oddRelated := `src/<a&b>"é.test.ts`
		rule := machineRule("r", "error")
		r := machineRun([]*policy.Rule{rule}, failure(rule, `src/<a&b>"é`, oddRelated, odd))

		cs := write(t, "checkstyle", r)
		for _, raw := range []string{odd, oddRelated} {
			if strings.Contains(cs, raw) {
				t.Errorf("checkstyle holds %q unescaped:\n%s", raw, cs)
			}
		}
		if !strings.Contains(cs, `name="src/&lt;a&amp;b&gt;&#34;é.ts"`) {
			t.Errorf("checkstyle name is not escaped as expected:\n%s", cs)
		}
		var doc checkstyleDoc
		if err := xml.Unmarshal([]byte(cs), &doc); err != nil {
			t.Fatalf("checkstyle does not parse: %v\n%s", err, cs)
		}
		if len(doc.Files) != 1 || doc.Files[0].Name != odd {
			t.Fatalf("checkstyle files = %+v, want one named %q", doc.Files, odd)
		}
		if len(doc.Files[0].Errors) != 1 || !strings.HasSuffix(doc.Files[0].Errors[0].Message, " Related: "+oddRelated) {
			t.Errorf("checkstyle errors = %+v, want message ending in Related: %q", doc.Files[0].Errors, oddRelated)
		}

		sarif := write(t, "sarif", r)
		rdjson := write(t, "rdjson", r)
		for name, got := range map[string]string{"sarif": sarif, "rdjson": rdjson} {
			for _, esc := range []string{`\u003c`, `\u003e`, `\u0026`, `%3C`, `%26`} {
				if strings.Contains(got, esc) {
					t.Errorf("%s escapes with %q:\n%s", name, esc, got)
				}
			}
			if !strings.Contains(got, `src/<a&b>\"é.ts`) {
				t.Errorf("%s lacks the path as written:\n%s", name, got)
			}
		}
		var s struct {
			Runs []struct {
				Results []struct {
					Locations []struct {
						PhysicalLocation struct {
							ArtifactLocation struct{ URI string } `json:"artifactLocation"`
						} `json:"physicalLocation"`
					} `json:"locations"`
					RelatedLocations []struct {
						PhysicalLocation struct {
							ArtifactLocation struct{ URI string } `json:"artifactLocation"`
						} `json:"physicalLocation"`
					} `json:"relatedLocations"`
				} `json:"results"`
			} `json:"runs"`
		}
		if err := json.Unmarshal([]byte(sarif), &s); err != nil {
			t.Fatalf("sarif: %v", err)
		}
		res := s.Runs[0].Results[0]
		if got := res.Locations[0].PhysicalLocation.ArtifactLocation.URI; got != odd {
			t.Errorf("sarif uri = %q, want %q", got, odd)
		}
		if got := res.RelatedLocations[0].PhysicalLocation.ArtifactLocation.URI; got != oddRelated {
			t.Errorf("sarif related uri = %q, want %q", got, oddRelated)
		}
		var d struct {
			Diagnostics []struct {
				Location struct {
					Path string `json:"path"`
				} `json:"location"`
				OriginalOutput   string `json:"originalOutput"`
				RelatedLocations []struct {
					Location struct {
						Path string `json:"path"`
					} `json:"location"`
				} `json:"relatedLocations"`
			} `json:"diagnostics"`
		}
		if err := json.Unmarshal([]byte(rdjson), &d); err != nil {
			t.Fatalf("rdjson: %v", err)
		}
		diag := d.Diagnostics[0]
		if diag.Location.Path != odd || diag.RelatedLocations[0].Location.Path != oddRelated {
			t.Errorf("rdjson paths = %q, %q, want %q, %q", diag.Location.Path, diag.RelatedLocations[0].Location.Path, odd, oddRelated)
		}
		if want := odd + ":1:1: [r] msg r"; diag.OriginalOutput != want {
			t.Errorf("rdjson originalOutput = %q, want %q", diag.OriginalOutput, want)
		}
	})

	t.Run("checkstyle sorts files, then rule and instance within a file", func(t *testing.T) {
		a, b := machineRule("a-rule", "error"), machineRule("b-rule", "warn")
		// Deliberately out of order: the renderer must sort.
		r := machineRun([]*policy.Rule{a, b},
			failure(b, "y", "y_test.go", "x.go"),
			failure(a, "z", "z_test.go", "z.go"),
			failure(a, "x2", "x2_test.go", "x.go"),
			failure(a, "x1", "x1_test.go", "x.go", "y.go"),
		)
		var doc checkstyleDoc
		if err := xml.Unmarshal([]byte(write(t, "checkstyle", r)), &doc); err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, f := range doc.Files {
			for _, e := range f.Errors {
				got = append(got, f.Name+" "+e.Source+" "+strings.SplitN(strings.TrimPrefix(e.Message, "msg "+strings.TrimPrefix(e.Source, "kyn.")+" (instance: "), ",", 2)[0])
			}
		}
		want := []string{
			"x.go kyn.a-rule x1",
			"x.go kyn.a-rule x2",
			"x.go kyn.b-rule y",
			"z.go kyn.a-rule z",
		}
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Errorf("checkstyle order:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
		if len(doc.Files) != 2 {
			t.Errorf("checkstyle has %d files, want 2", len(doc.Files))
		}
	})

	t.Run("sarif and rdjson keep Results order and the first source", func(t *testing.T) {
		a, b := machineRule("a-rule", "error"), machineRule("b-rule", "error")
		r := machineRun([]*policy.Rule{a, b},
			failure(a, "m", "m_test.go", "m1.go", "m2.go"),
			failure(b, "c", "c_test.go", "c.go"),
		)
		for _, name := range []string{"sarif", "rdjson"} {
			got := write(t, name, r)
			if i, j := strings.Index(got, "(instance: m,"), strings.Index(got, "(instance: c,"); i < 0 || j < 0 || i > j {
				t.Errorf("%s does not keep Results order:\n%s", name, got)
			}
			if strings.Contains(got, `"m2.go"`) != (name == "sarif") {
				// SARIF lists every source in properties.sources; RDJSON
				// names only the first.
				t.Errorf("%s: m2.go presence wrong:\n%s", name, got)
			}
		}
		sarif := write(t, "sarif", r)
		if strings.Count(sarif, `"uri": "m2.go"`) != 0 || strings.Count(sarif, `"uri": "m1.go"`) != 1 {
			t.Errorf("sarif locations must hold only the first source:\n%s", sarif)
		}
	})

	t.Run("message, why and descriptions", func(t *testing.T) {
		withWhy := &policy.Rule{ID: "w", Severity: "error", Expect: []policy.Assertion{"touched"}, Message: "authored", Why: "because"}
		bare := machineRule("b", "error")
		r := machineRun([]*policy.Rule{bare, withWhy}, failure(withWhy, "a", "a_test.go", "a.go"))
		sarif := write(t, "sarif", r)
		for _, want := range []string{
			`"text": "authored"`, `"text": "because"`, `"text": "b"`,
			`"text": "msg w (instance: a, does not exist)"`,
			`"text": "related file (missing)"`,
		} {
			if !strings.Contains(sarif, want) {
				t.Errorf("sarif lacks %q:\n%s", want, sarif)
			}
		}
		if n := strings.Count(sarif, `"fullDescription"`); n != 1 {
			t.Errorf("sarif has %d fullDescription, want 1:\n%s", n, sarif)
		}
	})
}

func TestMachineWriteError(t *testing.T) {
	rule := machineRule("r", "error")
	runs := map[string]*engine.Run{
		"failure": machineRun([]*policy.Rule{rule}, failure(rule, "a", "a_test.go", "a.go")),
		"empty":   {Rules: []*policy.Rule{rule}, FailOnEmpty: true, Summary: engine.Summary{Empty: true}},
	}
	for name, r := range runs {
		if err := SARIF(failWriter{}, r); !errors.Is(err, errWrite) {
			t.Errorf("%s: SARIF error = %v, want errWrite", name, err)
		}
		if err := RDJSON(failWriter{}, r); !errors.Is(err, errWrite) {
			t.Errorf("%s: RDJSON error = %v, want errWrite", name, err)
		}
		if err := Checkstyle(failWriter{}, r, configPath); !errors.Is(err, errWrite) {
			t.Errorf("%s: Checkstyle error = %v, want errWrite", name, err)
		}
	}
}
