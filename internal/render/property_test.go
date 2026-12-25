package render

// Renderer properties over generated runs (plan 5, Task 11). Each renders
// every successful generated Run and Preview.
//
// The properties are oracles: a change to one needs a human reviewer's
// approval (plan 5, Global Constraints). A failure is a bug in a renderer or a
// property that misreads the spec, and the second is fixed only with a
// reviewer.

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/dills122/kyn/internal/engine"
	"github.com/dills122/kyn/internal/engine/enginegen"
	"github.com/dills122/kyn/internal/policy"
)

const (
	propIterations = 200
	// propRareIterations is for the properties whose floors count rare cases.
	propRareIterations = 1000
	propConfigPath     = "kyn.config.yaml"
	// propSpecial is the pool path holding characters that JSON encoders
	// escape for HTML by default and that XML must escape.
	propSpecial = "src/<a&b>.ts"
)

// propCase is one successful generated case: the run and the preview.
type propCase struct {
	c   enginegen.Case
	run *engine.Run
	pv  *engine.Preview
}

func (pc propCase) String() string {
	return fmt.Sprintf("failOnEmpty=%t\n%s", pc.run.FailOnEmpty, pc.c)
}

// propResolve parses, resolves and evaluates the case of seed. FailOnEmpty
// alternates with the seed, so a KYN_GEN_SEED replay uses the same value. The
// error is a run-stopping resolve error.
func propResolve(t *testing.T, seed uint64) (propCase, error) {
	t.Helper()
	c := enginegen.Generate(seed)
	p, err := policy.Parse(propConfigPath, c.Config())
	if err != nil {
		t.Fatalf("generated config rejected: %v\n%s", err, c)
	}
	opt := engine.Options{Cwd: "/", Exists: c.Exists, FailOnEmpty: seed%2 == 0}
	res, err := engine.Resolve(p, c.Set, opt)
	if err != nil {
		return propCase{c: c}, err
	}
	return propCase{c: c, run: engine.Evaluate(res, opt), pv: engine.NewPreview(res, opt)}, nil
}

// propEach calls f for every successful case of the def seeds starting at base
// (KYN_GEN_ITERATIONS overrides def), then checks the floors: each names
// something the property must have seen at least that often. Floors are not
// checked on a KYN_GEN_SEED replay or with fewer than def iterations.
func propEach(t *testing.T, base uint64, def int, floors map[string]int, f func(pc propCase, saw func(string))) {
	t.Helper()
	seeds := enginegen.Seeds(base, enginegen.Iterations(def))
	seen := map[string]int{}
	saw := func(what string) {
		if _, ok := floors[what]; !ok {
			t.Fatalf("no floor for %q", what)
		}
		seen[what]++
	}
	rendered := 0
	for _, seed := range seeds {
		pc, err := propResolve(t, seed)
		if err != nil {
			continue
		}
		rendered++
		f(pc, saw)
		if t.Failed() {
			t.Fatalf("rerun: KYN_GEN_SEED=%d go test ./internal/render -run '^%s$'", seed, t.Name())
		}
	}
	t.Logf("%d cases, %d rendered; exercised: %v", len(seeds), rendered, seen)
	if len(seeds) < def {
		return
	}
	for what, floor := range floors {
		if seen[what] < floor {
			t.Errorf("%s: only %d over %d cases, want at least %d; the property is not exercised", what, seen[what], len(seeds), floor)
		}
	}
}

// propOutput is one rendering of a case.
type propOutput struct {
	name string
	b    []byte
}

// propRender renders one output, failing the test on an error.
func propRender(t *testing.T, pc propCase, name string, write func(io.Writer) error) propOutput {
	t.Helper()
	var b bytes.Buffer
	if err := write(&b); err != nil {
		t.Fatalf("%s: %v\n%s", name, err, pc)
	}
	return propOutput{name, b.Bytes()}
}

// propJSONOutputs renders the five JSON renderers, check in both forms.
func propJSONOutputs(t *testing.T, pc propCase) []propOutput {
	t.Helper()
	return []propOutput{
		propRender(t, pc, "check json", func(w io.Writer) error { return CheckJSON(w, pc.run, false) }),
		propRender(t, pc, "check json summary-only", func(w io.Writer) error { return CheckJSON(w, pc.run, true) }),
		propRender(t, pc, "explain json", func(w io.Writer) error { return ExplainJSON(w, pc.run) }),
		propRender(t, pc, "preview json", func(w io.Writer) error { return PreviewJSON(w, pc.pv) }),
		propRender(t, pc, "sarif", func(w io.Writer) error { return SARIF(w, pc.run) }),
		propRender(t, pc, "rdjson", func(w io.Writer) error { return RDJSON(w, pc.run) }),
	}
}

// propAllOutputs renders all nine renderers, with each text and check option.
func propAllOutputs(t *testing.T, pc propCase) []propOutput {
	t.Helper()
	return append(propJSONOutputs(t, pc),
		propRender(t, pc, "check text", func(w io.Writer) error { return CheckText(w, pc.run, false) }),
		propRender(t, pc, "check text show-passes", func(w io.Writer) error { return CheckText(w, pc.run, true) }),
		propRender(t, pc, "explain text", func(w io.Writer) error { return ExplainText(w, pc.run) }),
		propRender(t, pc, "preview text", func(w io.Writer) error { return PreviewText(w, pc.pv, false) }),
		propRender(t, pc, "preview text verbose", func(w io.Writer) error { return PreviewText(w, pc.pv, true) }),
		propRender(t, pc, "checkstyle", func(w io.Writer) error { return Checkstyle(w, pc.run, propConfigPath) }),
	)
}

// propCheckstyle renders and decodes Checkstyle.
func propCheckstyle(t *testing.T, pc propCase) checkstyleXML {
	t.Helper()
	out := propRender(t, pc, "checkstyle", func(w io.Writer) error { return Checkstyle(w, pc.run, propConfigPath) })
	var doc checkstyleXML
	if err := xml.Unmarshal(out.b, &doc); err != nil {
		t.Fatalf("checkstyle does not parse: %v\n%s\n%s", err, out.b, pc)
	}
	return doc
}

// propDecode decodes one JSON output into v.
func propDecode(t *testing.T, pc propCase, out propOutput, v any) {
	t.Helper()
	if err := json.Unmarshal(out.b, v); err != nil {
		t.Fatalf("%s does not parse: %v\n%s\n%s", out.name, err, out.b, pc)
	}
}

// 03 §8: every JSON and XML output is a document of its format, and a
// Checkstyle <file> names a first source, or the config path for the empty-run
// diagnostic.
func TestPropOutputsParse(t *testing.T) {
	floors := map[string]int{"source file": 80, "config file": 100, "file name XML must escape": 2}
	propEach(t, 41000000, propRareIterations, floors, func(pc propCase, saw func(string)) {
		for _, out := range propJSONOutputs(t, pc) {
			var doc map[string]any
			propDecode(t, pc, out, &doc)
			if len(doc) == 0 {
				t.Errorf("%s decodes to an empty object\n%s", out.name, pc)
			}
		}
		sources := map[string]bool{}
		for _, res := range pc.run.Results {
			for _, s := range res.Sources {
				sources[s.Path] = true
			}
		}
		for _, f := range propCheckstyle(t, pc).Files {
			switch {
			case sources[f.Name]:
				saw("source file")
				if strings.ContainsAny(f.Name, `<>&"'`) {
					saw("file name XML must escape")
				}
			case f.Name == propConfigPath && pc.run.FailOnEmpty && pc.run.Summary.Empty:
				saw("config file")
			default:
				t.Errorf("checkstyle <file name=%q> is not a source of the run\n%s", f.Name, pc)
			}
		}
	})
}

// propLines returns the lines of out that start with prefix.
func propLines(out []byte, prefix string) []string {
	var found []string
	for _, l := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(l, prefix) {
			found = append(found, l)
		}
	}
	return found
}

// 03 §8 "check --format text": the headline, the counts line, then Set aside:
// and Without instances:, "each only when non-empty, listing entries separated
// by `, `". Paths are written through engine.Display.
func TestPropTextCountsEqualJSON(t *testing.T) {
	floors := map[string]int{"passed": 15, "failed": 13, "info": 10, "skipped": 25, "set aside": 15, "without instances": 70}
	propEach(t, 42000000, propIterations, floors, func(pc propCase, saw func(string)) {
		var doc struct {
			Summary               summaryJSON    `json:"summary"`
			RulesWithoutInstances []string       `json:"rulesWithoutInstances"`
			SetAside              []setAsideJSON `json:"setAside"`
		}
		propDecode(t, pc, propRender(t, pc, "check json", func(w io.Writer) error { return CheckJSON(w, pc.run, false) }), &doc)

		var aside []string
		for _, a := range doc.SetAside {
			aside = append(aside, a.RuleID+" "+engine.Display(a.Path))
		}
		lists := []struct {
			label   string
			entries []string
			what    string
		}{
			{"Set aside: ", aside, "set aside"},
			{"Without instances: ", doc.RulesWithoutInstances, "without instances"},
		}
		s := doc.Summary
		for what, n := range map[string]int{"passed": s.Passed, "failed": s.Failed, "info": s.Info, "skipped": s.Skipped} {
			if n > 0 {
				saw(what)
			}
		}
		for _, l := range lists {
			if len(l.entries) > 0 {
				saw(l.what)
			}
		}

		for _, showPasses := range []bool{false, true} {
			out := propRender(t, pc, "check text", func(w io.Writer) error { return CheckText(w, pc.run, showPasses) })
			fail := func(format string, args ...any) {
				t.Errorf("showPasses=%t: %s\n--- output\n%s%s", showPasses, fmt.Sprintf(format, args...), out.b, pc)
			}
			if first, _, _ := strings.Cut(string(out.b), "\n"); first != pc.run.HeadlineText {
				fail("headline line %q, want %q", first, pc.run.HeadlineText)
			}

			if counts := propLines(out.b, "Instances: "); len(counts) != 1 {
				fail("%d Instances: lines", len(counts))
			} else {
				var got summaryJSON
				if _, err := fmt.Sscanf(counts[0], "Instances: %d evaluated, %d passed, %d failed, %d info; Skipped: %d",
					&got.Evaluated, &got.Passed, &got.Failed, &got.Info, &got.Skipped); err != nil {
					fail("Instances: line %q: %v", counts[0], err)
				}
				want := summaryJSON{Evaluated: s.Evaluated, Passed: s.Passed, Failed: s.Failed, Info: s.Info, Skipped: s.Skipped}
				if got != want {
					fail("text counts %+v, JSON summary %+v", got, want)
				}
			}

			for _, l := range lists {
				found := propLines(out.b, l.label)
				if len(l.entries) == 0 {
					if len(found) != 0 {
						fail("%q written for an empty JSON list", found)
					}
					continue
				}
				want := l.label + strings.Join(l.entries, ", ")
				if len(found) != 1 || found[0] != want {
					fail("lines %q, want one %q", found, want)
				}
			}
		}
	})
}

// 03 §3: the same input gives byte-identical output.
func TestPropDeterministic(t *testing.T) {
	floors := map[string]int{"several results": 20, "set aside": 15, "several flags or rules without instances": 30}
	propEach(t, 43000000, propIterations, floors, func(pc propCase, saw func(string)) {
		if len(pc.run.Results) > 1 {
			saw("several results")
		}
		if len(pc.run.SetAside) > 0 {
			saw("set aside")
		}
		if len(pc.run.Flags) > 1 || len(pc.run.RulesWithoutInstances) > 1 {
			saw("several flags or rules without instances")
		}
		again, err := propResolve(t, pc.c.Seed)
		if err != nil {
			t.Fatalf("the second Resolve fails: %v\n%s", err, pc)
		}
		first, same, rerun := propAllOutputs(t, pc), propAllOutputs(t, pc), propAllOutputs(t, again)
		for i, out := range first {
			if !bytes.Equal(out.b, same[i].b) {
				t.Errorf("%s: two renderings of one value differ\n--- first\n%s--- second\n%s%s", out.name, out.b, same[i].b, pc)
			}
			if !bytes.Equal(out.b, rerun[i].b) {
				t.Errorf("%s: two runs of one case differ\n--- first\n%s--- second\n%s%s", out.name, out.b, rerun[i].b, pc)
			}
		}
	})
}

// propPreviewSource reports whether some instance of the preview JSON lists
// path in its sources. The literal check alone is met by changedFiles.
func propPreviewSource(t *testing.T, pc propCase, out propOutput, path string) bool {
	t.Helper()
	var doc previewJSON
	propDecode(t, pc, out, &doc)
	for _, r := range doc.Rules {
		for _, in := range r.Instances {
			for _, s := range in.Sources {
				if s == path {
					return true
				}
			}
		}
	}
	return false
}

// 03 §8: "JSON is written without HTML escaping: `<`, `>` and `&` appear as
// themselves, never as `\u003c`, `\u003e` or `\u0026`."
func TestPropNoHTMLEscaping(t *testing.T) {
	floors := map[string]int{"special source": 20, "special source of a failure": 3, "special first source of a failure": 1}
	propEach(t, 44000000, propRareIterations, floors, func(pc propCase, saw func(string)) {
		source, failed, first := false, false, false
		for _, res := range pc.run.Results {
			for i, s := range res.Sources {
				if s.Path != propSpecial {
					continue
				}
				source = true
				if res.Status == engine.StatusFail {
					failed = true
					first = first || i == 0
				}
			}
		}
		// The outputs that must name the path: those listing every result's
		// sources; SARIF, a failure's sources; RDJSON, a failure's first one.
		must := map[string]bool{
			"check json": source, "explain json": source, "preview json": source,
			"sarif": failed, "rdjson": first,
		}
		if source {
			saw("special source")
		}
		if failed {
			saw("special source of a failure")
		}
		if first {
			saw("special first source of a failure")
		}
		outputs := propJSONOutputs(t, pc)
		for _, out := range outputs {
			if out.name == "preview json" && source && !propPreviewSource(t, pc, out, propSpecial) {
				t.Errorf("preview json: no instance lists the source %q\n%s%s", propSpecial, out.b, pc)
			}
			for _, esc := range []string{`\u003c`, `\u003e`, `\u0026`} {
				if bytes.Contains(out.b, []byte(esc)) {
					t.Errorf("%s holds %s\n%s%s", out.name, esc, out.b, pc)
				}
			}
			if must[out.name] && !bytes.Contains(out.b, []byte(`"`+propSpecial+`"`)) {
				t.Errorf("%s does not hold %q literally\n%s%s", out.name, propSpecial, out.b, pc)
			}
		}
	})
}

// 03 §8: "The machine formats ... Failures only", plus the one synthetic
// diagnostic of "The empty-run diagnostic".
func TestPropMachineFormatsFailuresOnly(t *testing.T) {
	floors := map[string]int{
		"failure": 15, "failure beside other results": 5, "results but no failure": 30,
		"empty with --fail-on-empty": 20, "empty without it": 15,
	}
	propEach(t, 45000000, propIterations, floors, func(pc propCase, saw func(string)) {
		s := pc.run.Summary
		want := s.Failed
		if pc.run.FailOnEmpty && s.Empty {
			want++
		}
		switch {
		case s.Failed > 0 && len(pc.run.Results) > s.Failed:
			saw("failure")
			saw("failure beside other results")
		case s.Failed > 0:
			saw("failure")
		case len(pc.run.Results) > 0:
			saw("results but no failure")
		case s.Empty && pc.run.FailOnEmpty:
			saw("empty with --fail-on-empty")
		case s.Empty:
			saw("empty without it")
		}

		var sarif sarifDoc
		propDecode(t, pc, propRender(t, pc, "sarif", func(w io.Writer) error { return SARIF(w, pc.run) }), &sarif)
		if len(sarif.Runs) != 1 {
			t.Fatalf("sarif has %d runs\n%s", len(sarif.Runs), pc)
		}
		var rdjson rdjsonDoc
		propDecode(t, pc, propRender(t, pc, "rdjson", func(w io.Writer) error { return RDJSON(w, pc.run) }), &rdjson)
		errs := 0
		for _, f := range propCheckstyle(t, pc).Files {
			errs += len(f.Errors)
		}

		if got := len(sarif.Runs[0].Results); got != want {
			t.Errorf("sarif has %d results, want %d\n%s", got, want, pc)
		}
		if got := len(rdjson.Diagnostics); got != want {
			t.Errorf("rdjson has %d diagnostics, want %d\n%s", got, want, pc)
		}
		if errs != want {
			t.Errorf("checkstyle has %d errors, want %d\n%s", errs, want, pc)
		}
	})
}
