package conformance

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"gopkg.in/yaml.v3"
)

func TestLoaders(t *testing.T) {
	git := Layer1Git()
	plain := Layer1Plain()
	table := RuleTable()
	invalid := Invalid()
	renders := Renderings()
	headlines := Headlines()
	empty := Empty()
	_ = Scenario()

	counts := []struct {
		name string
		got  int
		want int
		min  bool
	}{
		{"Layer1Git", len(git), 95, false},
		{"Layer1Plain", len(plain), 76, false},
		{"RuleTable", len(table), 36, false},
		{"Renderings", len(renders), 10, false},
		{"Headlines", len(headlines), 6, false},
		{"Empty", len(empty), 5, false},
		{"Invalid", len(invalid), 30, true},
	}
	for _, c := range counts {
		t.Run(c.name, func(t *testing.T) {
			if c.min && c.got < c.want {
				t.Fatalf("got %d, want >= %d", c.got, c.want)
			}
			if !c.min && c.got != c.want {
				t.Fatalf("got %d, want %d", c.got, c.want)
			}
		})
	}
}

func TestRowLists(t *testing.T) {
	if len(RowsGit) != 5 || len(RowsPlain) != 4 {
		t.Fatalf("rows: git %d, plain %d", len(RowsGit), len(RowsPlain))
	}
}

func withData(t *testing.T, fsys fs.FS) {
	t.Helper()
	old := data
	data = fsys
	t.Cleanup(func() { data = old })
}

func mustPanic(t *testing.T, name string, f func()) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Fatalf("%s: expected panic", name)
		}
	}()
	f()
}

func TestAbsentDataIsEmpty(t *testing.T) {
	withData(t, fstest.MapFS{"data/README.md": {Data: []byte("x")}})
	if len(Layer1Git()) != 0 || len(Layer1Plain()) != 0 || len(RuleTable()) != 0 ||
		len(Invalid()) != 0 || len(Renderings()) != 0 || len(Headlines()) != 0 ||
		len(Empty()) != 0 || Scenario() != nil {
		t.Fatal("absent data must load as empty")
	}
}

func TestUnknownKeyPanics(t *testing.T) {
	withData(t, fstest.MapFS{"data/rule-table.json": {Data: []byte(`[{"skipIf":"","acceptd":true}]`)}})
	mustPanic(t, "RuleTable", func() { RuleTable() })
	withData(t, fstest.MapFS{
		"data/headline/a/kyn.config.yaml": {Data: []byte("x")},
		"data/headline/a/case.json":       {Data: []byte(`{"jsonHeadlne":"x"}`)},
	})
	mustPanic(t, "Headlines", func() { Headlines() })
	withData(t, fstest.MapFS{
		"data/invalid/a/kyn.config.yaml": {Data: []byte("x")},
		"data/invalid/a/case.json":       {Data: []byte(`{"stderrr":"x"}`)},
	})
	mustPanic(t, "Invalid", func() { Invalid() })
}

func TestMalformedAndOrphanPanic(t *testing.T) {
	withData(t, fstest.MapFS{"data/layer1-git.json": {Data: []byte("{")}})
	mustPanic(t, "malformed", func() { Layer1Git() })
	withData(t, fstest.MapFS{"data/render/a.json": {Data: []byte(`{"args":[],"exit":0}`)}})
	mustPanic(t, "json without out", func() { Renderings() })
}

func TestRenderingsSortedByName(t *testing.T) {
	m := fstest.MapFS{}
	for _, n := range []string{"check-json", "check", "check-text"} {
		m["data/render/"+n+".json"] = &fstest.MapFile{Data: []byte(`{"args":["check"],"exit":1}`)}
		m["data/render/"+n+".out"] = &fstest.MapFile{Data: []byte(n)}
	}
	m["data/render/.gitkeep"] = &fstest.MapFile{}
	withData(t, m)
	got := Renderings()
	want := []string{"check", "check-json", "check-text"}
	if len(got) != len(want) {
		t.Fatalf("got %d renderings", len(got))
	}
	for i, w := range want {
		if got[i].Name != w || string(got[i].Stdout) != w || got[i].Exit != 1 {
			t.Fatalf("index %d: %+v, want %s", i, got[i], w)
		}
	}
}

var invalidCaseNames = []string{
	"doc-version-2", "doc-version-string", "doc-version-float", "doc-version-absent",
	"doc-rules-absent", "doc-rules-null", "doc-rules-empty", "doc-rules-list", "doc-rules-scalar",
	"doc-unknown-key", "doc-bad-rule-id",
	"r1-unknown-field", "r1-duplicate-id",
	"r2-bracket", "r2-repeated-alternative", "r2-capture-between-stars", "r2-match-absent",
	"r3-coverage", "r3-self", "r3-list-related", "r3-repeated-variable",
	"r4-unused-capture", "r4-v2-variable", "r4-blank-in-braces", "r4-capture-without-related",
	"r5-contradiction", "r5-expect-missing", "r5-expect-absent",
	"r6-skipif-no-related", "r6-skipif-absent-asserting", "r6-skipif-removed", "r6-excluderelated-no-related",
	"r6-related-absent",
	"r7-never-passes", "r7-never-fails",
	"r8-none-severity", "r8-none-silent",
	"r9-overlap", "r10-self", "r11-dotdot",
}

func TestInvalidCorpusShape(t *testing.T) {
	cases := Invalid()
	var got []string
	for _, c := range cases {
		got = append(got, c.Name)
	}
	want := append([]string(nil), invalidCaseNames...)
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("cases = %v, want %v", got, want)
	}
	// The rule 6 and 7 cases carry the rule-table message for their combination
	// verbatim after the rule prefix.
	combos := map[string]struct {
		skipIf string
		expect []string
	}{
		"r6-skipif-absent-asserting": {"absent", []string{"touched"}},
		"r7-never-passes":            {"exists", []string{"touched"}},
		"r7-never-fails":             {"exists", []string{"absent"}},
	}
	tableMessage := func(skipIf string, expect []string) string {
		for _, c := range RuleTable() {
			if c.SkipIf == skipIf && reflect.DeepEqual(c.Expect, expect) {
				return c.Message
			}
		}
		t.Fatalf("rule-table.json has no skipIf %q expect %v", skipIf, expect)
		return ""
	}
	// An absent rule field reports the position of the rule-ID key, which is
	// line 3, column 3 in these configs (04 Message format).
	absentField := map[string]bool{"r2-match-absent": true, "r5-expect-absent": true, "r6-related-absent": true}
	prefix := regexp.MustCompile(`^invalid config: kyn\.config\.yaml:([1-9][0-9]*):[1-9][0-9]*: `)
	fieldColon := regexp.MustCompile(`(\w+): `)
	stutters := func(s string) string {
		for _, m := range fieldColon.FindAllStringSubmatchIndex(s, -1) {
			word, rest := s[m[2]:m[3]], s[m[1]:]
			if strings.HasPrefix(rest, word+" ") || strings.HasPrefix(rest, word+":") {
				return word + ": " + word
			}
		}
		return ""
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			if len(strings.TrimSpace(string(c.Config))) == 0 {
				t.Fatal("empty kyn.config.yaml")
			}
			if c.Exit != 2 {
				t.Fatalf("exit = %d, want 2", c.Exit)
			}
			if !prefix.MatchString(c.Stderr) || strings.Contains(c.Stderr, "\n") {
				t.Fatalf("stderr is not one line in the validation format: %q", c.Stderr)
			}
			line, _ := strconv.Atoi(prefix.FindStringSubmatch(c.Stderr)[1])
			if lines := strings.Count(strings.TrimRight(string(c.Config), "\n"), "\n") + 1; line > lines {
				t.Fatalf("stderr line %d is past the end of the %d-line config", line, lines)
			}
			if m := stutters(c.Stderr); m != "" {
				t.Fatalf("field prefix repeated (%q) in %q", m, c.Stderr)
			}
			if strings.HasPrefix(c.Name, "doc-version-") != strings.Contains(c.Stderr, "this kyn reads config version 3; ") {
				t.Fatalf("version message mismatch for %q", c.Stderr)
			}
			docLevel := strings.HasPrefix(c.Name, "doc-") || c.Name == "r1-duplicate-id"
			if docLevel == strings.Contains(c.Stderr, `rule "`) {
				t.Fatalf("rule prefix mismatch for %q", c.Stderr)
			}
			if len(c.Args) != 5 || c.Args[0] != "check" || c.Args[1] != "-c" || c.Args[2] != "kyn.config.yaml" || c.Args[3] != "--files" {
				t.Fatalf("args = %v", c.Args)
			}
			if c.Args[4] != strings.Join(c.Files, ",") || len(c.Files) == 0 || len(c.Disk) == 0 {
				t.Fatalf("args %v, files %v, disk %v disagree", c.Args, c.Files, c.Disk)
			}
			if combo, ok := combos[c.Name]; ok {
				_, tail, _ := strings.Cut(c.Stderr, `rule "r": `)
				if want := tableMessage(combo.skipIf, combo.expect); tail != want {
					t.Fatalf("stderr tail %q, rule-table.json message %q", tail, want)
				}
			}
			if absentField[c.Name] && !strings.HasPrefix(c.Stderr, `invalid config: kyn.config.yaml:3:3: rule "r": `) {
				t.Fatalf("absent field not reported at the rule-ID key: %q", c.Stderr)
			}
		})
	}
}

// specBlocks returns the fenced blocks of 03 section 8, keyed by the heading
// that precedes them ("## 8" for the blocks before the first "###"), in order.
// repoRoot returns the directory holding go.mod, above the package directory.
func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found above the package directory")
		}
		dir = parent
	}
	return dir
}

func specBlocks(t *testing.T) map[string][]string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(repoRoot(t), "docs/design/v3/03-instances-and-reports.md"))
	if err != nil {
		t.Fatalf("read 03: %v", err)
	}
	out := map[string][]string{}
	in8, fenced := false, false
	heading := ""
	var cur []string
	for _, line := range strings.Split(string(raw), "\n") {
		if fenced {
			if strings.HasPrefix(line, "```") {
				out[heading] = append(out[heading], strings.Join(cur, "\n"))
				fenced = false
			} else {
				cur = append(cur, line)
			}
			continue
		}
		switch {
		case strings.HasPrefix(line, "## "):
			if in8 {
				return out
			}
			in8 = strings.HasPrefix(line, "## 8.")
			heading = "## 8"
		case in8 && strings.HasPrefix(line, "### "):
			heading = line
		case in8 && strings.HasPrefix(line, "```"):
			fenced, cur = true, nil
		}
	}
	t.Fatal("03 section 8 not terminated by section 9")
	return nil
}

// TestSpecAndDataUseLF fails with a clear cause when a checkout converts line
// endings (core.autocrlf on Windows): the spec comparisons below would
// otherwise fail as missing blocks or differing configs.
func TestSpecAndDataUseLF(t *testing.T) {
	const fix = "has CRLF line endings; .gitattributes must keep docs/design/v3 and internal/conformance/data LF"
	raw, err := os.ReadFile(filepath.Join(repoRoot(t), "docs/design/v3/03-instances-and-reports.md"))
	if err != nil {
		t.Fatalf("read 03: %v", err)
	}
	if bytes.Contains(raw, []byte("\r\n")) {
		t.Errorf("docs/design/v3/03-instances-and-reports.md %s", fix)
	}
	err = fs.WalkDir(embedded, "data", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(embedded, p)
		if err != nil {
			return err
		}
		if bytes.Contains(b, []byte("\r\n")) {
			t.Errorf("internal/conformance/%s %s", p, fix)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestRenderingsMatchSpec(t *testing.T) {
	blocks := specBlocks(t)
	block := func(heading string, i int) string {
		t.Helper()
		bs := blocks[heading]
		if i >= len(bs) {
			t.Fatalf("03 section 8: %q has %d blocks, want block %d", heading, len(bs), i)
		}
		return bs[i]
	}
	indent := func(s string) string {
		var buf bytes.Buffer
		if err := json.Indent(&buf, []byte(s), "", "  "); err != nil {
			t.Fatalf("indent: %v", err)
		}
		return buf.String() + "\n"
	}
	// The --show-passes golden splices the skipped block after the failure
	// block, before the counts line, one blank line apart ("Rules for the text
	// form"): the failure block is the text up to its first blank line.
	text := block("### `check --format text`", 0)
	head, tail, ok := strings.Cut(text, "\n\n")
	if !ok {
		t.Fatal("check text block has no blank line after the failure block")
	}
	passes := head + "\n\n" + block("### `check --format text`", 1) + "\n\n" + tail + "\n"

	want := map[string]struct {
		json bool
		out  string
	}{
		"check-json":             {true, indent(block("### `check --format json`", 0))},
		"check-text":             {false, text + "\n"},
		"check-text-show-passes": {false, passes},
		"explain-json":           {true, indent(block("### `explain --format json`", 0))},
		"explain-text":           {false, block("### `explain --format text`", 0) + "\n"},
		"preview-json":           {true, indent(block("### `--dry-run-resolve --format json`", 0))},
		"preview-text":           {false, block("### `--dry-run-resolve --format text`", 0) + "\n"},
		"sarif":                  {true, indent(block("### SARIF", 0))},
		"rdjson":                 {true, indent(block("### RDJSON", 0))},
		"checkstyle":             {false, block("### Checkstyle", 0) + "\n"},
	}
	got := map[string]Rendering{}
	for _, r := range Renderings() {
		got[r.Name] = r
	}
	// Args and exit, from the plan's Task 5 table.
	base := []string{"-c", "kyn.config.yaml", "--base", "origin/main", "--head", "HEAD"}
	argsOf := func(cmd string, extra ...string) []string {
		return append(append([]string{cmd}, base...), extra...)
	}
	wantArgs := map[string]struct {
		args []string
		exit int
	}{
		"check-json":             {argsOf("check", "--format", "json"), 1},
		"check-text":             {argsOf("check"), 1},
		"check-text-show-passes": {argsOf("check", "--show-passes"), 1},
		"explain-json":           {argsOf("explain", "--format", "json"), 0},
		"explain-text":           {argsOf("explain"), 0},
		"preview-json":           {argsOf("check", "--dry-run-resolve", "--format", "json"), 0},
		"preview-text":           {argsOf("check", "--dry-run-resolve"), 0},
		"sarif":                  {argsOf("check", "--format", "sarif"), 1},
		"rdjson":                 {argsOf("check", "--format", "rdjson"), 1},
		"checkstyle":             {argsOf("check", "--format", "checkstyle"), 1},
	}
	for name, w := range wantArgs {
		r, ok := got[name]
		if !ok {
			continue // reported by the golden subtests below
		}
		if !reflect.DeepEqual(r.Args, w.args) || r.Exit != w.exit {
			t.Errorf("%s: args %v exit %d, want args %v exit %d", name, r.Args, r.Exit, w.args, w.exit)
		}
	}
	if len(got) != len(want) {
		t.Errorf("have %d goldens, want %d", len(got), len(want))
	}
	for name, w := range want {
		t.Run(name, func(t *testing.T) {
			r, ok := got[name]
			if !ok {
				t.Fatal("golden missing")
			}
			if string(r.Stdout) != w.out {
				t.Errorf("golden differs from 03 section 8\n--- golden\n%s\n--- spec\n%s", r.Stdout, w.out)
			}
			if w.json {
				var buf bytes.Buffer
				if err := json.Indent(&buf, r.Stdout, "", "  "); err != nil {
					t.Fatalf("golden is not JSON: %v", err)
				}
				if buf.String() != string(r.Stdout) {
					t.Errorf("golden is not in canonical two-space form")
				}
			}
		})
	}
}

func TestScenarioConfigMatchesSpec(t *testing.T) {
	policy := specBlocks(t)["## 8"]
	if len(policy) == 0 {
		t.Fatal("03 section 8 has no block before its first subsection")
	}
	var sc struct {
		Config string `yaml:"config"`
	}
	if err := yaml.Unmarshal(Scenario(), &sc); err != nil {
		t.Fatalf("scenario.yaml: %v", err)
	}
	if sc.Config != policy[0]+"\n" {
		t.Errorf("scenario config differs from the 03 section 8 policy\n--- scenario\n%s\n--- spec\n%s", sc.Config, policy[0])
	}
}

func TestHeadlinesShape(t *testing.T) {
	type row struct {
		args         []string
		files, disk  []string
		exit         int
		ok           bool
		json, text   string
		severityWarn bool
		skipMissing  bool
	}
	base := []string{"check", "-c", "kyn.config.yaml", "--files"}
	want := map[string]row{
		"fail":             {append(base, "a.go"), []string{"a.go"}, []string{"a.go", "a.txt"}, 1, false, "FAIL", "FAIL", false, false},
		"fail-empty-guard": {append(base, "b.md", "--fail-on-empty"), []string{"b.md"}, []string{"a.go"}, 1, false, "FAIL", "FAIL (nothing matched: --fail-on-empty)", false, false},
		"non-blocking":     {append(base, "a.go"), []string{"a.go"}, []string{"a.go", "a.txt"}, 0, true, "NON-BLOCKING", "NON-BLOCKING", true, false},
		"pass":             {append(base, "a.go,a.txt"), []string{"a.go", "a.txt"}, []string{"a.go", "a.txt"}, 0, true, "PASS", "PASS", false, false},
		"all-skipped":      {append(base, "a.go"), []string{"a.go"}, []string{"a.go"}, 0, true, "PASS", "PASS (nothing evaluated: 1 skipped)", false, true},
		"nothing-matched":  {append(base, "b.md"), []string{"b.md"}, []string{"a.go"}, 0, true, "PASS", "PASS (nothing matched)", false, false},
	}
	got := Headlines()
	if len(got) != len(want) {
		t.Fatalf("have %d headline cases, want %d", len(got), len(want))
	}
	for _, h := range got {
		t.Run(h.Name, func(t *testing.T) {
			w, ok := want[h.Name]
			if !ok {
				t.Fatalf("unexpected case %q", h.Name)
			}
			if !reflect.DeepEqual(h.Args, w.args) || !reflect.DeepEqual(h.Files, w.files) || !reflect.DeepEqual(h.Disk, w.disk) {
				t.Errorf("args %v files %v disk %v, want %v %v %v", h.Args, h.Files, h.Disk, w.args, w.files, w.disk)
			}
			if h.Exit != w.exit || h.OK != w.ok || h.JSONHeadline != w.json || h.TextHeadline != w.text {
				t.Errorf("got exit %d ok %v %q %q, want %d %v %q %q", h.Exit, h.OK, h.JSONHeadline, h.TextHeadline, w.exit, w.ok, w.json, w.text)
			}
			if h.OK != (h.Exit == 0) {
				t.Errorf("ok %v with exit %d", h.OK, h.Exit)
			}
			var doc struct {
				Version int `yaml:"version"`
				Rules   map[string]struct {
					Match    string `yaml:"match"`
					Related  string `yaml:"related"`
					Expect   string `yaml:"expect"`
					Severity string `yaml:"severity"`
					SkipIf   string `yaml:"skipIf"`
				} `yaml:"rules"`
			}
			if err := yaml.Unmarshal(h.Config, &doc); err != nil {
				t.Fatalf("config: %v", err)
			}
			r, ok := doc.Rules["r"]
			if doc.Version != 3 || len(doc.Rules) != 1 || !ok || r.Match != "{n}.go" || r.Related != "{n}.txt" || r.Expect != "touched" {
				t.Fatalf("config is not the single rule r: %+v", doc)
			}
			if (r.Severity == "warn") != w.severityWarn || (r.SkipIf == "missing") != w.skipMissing ||
				(r.Severity != "" && r.Severity != "warn") || (r.SkipIf != "" && r.SkipIf != "missing") {
				t.Errorf("severity %q skipIf %q", r.Severity, r.SkipIf)
			}
		})
	}
}

func TestEmptyMatchesSpec(t *testing.T) {
	spec := specBlocks(t)["### `check --format json`"]
	if len(spec) < 2 {
		t.Fatal("03 section 8 has no empty-run block")
	}
	var buf bytes.Buffer
	if err := json.Indent(&buf, []byte(spec[1]), "", "  "); err != nil {
		t.Fatalf("indent: %v", err)
	}
	pass := buf.String() + "\n"
	fail := strings.Replace(strings.Replace(pass, `"ok": true`, `"ok": false`, 1), `"headline": "PASS"`, `"headline": "FAIL"`, 1)
	if fail == pass {
		t.Fatal("empty-run block lacks ok/headline")
	}
	file := func(fmtName string, failOnEmpty bool) []string {
		a := []string{"check", "-c", "kyn.config.yaml", "--files", "README.md", "--format", fmtName}
		if failOnEmpty {
			a = append(a, "--fail-on-empty")
		}
		return a
	}
	exact := map[string]struct {
		args []string
		exit int
		out  string
	}{
		"empty-json":               {file("json", false), 0, pass},
		"empty-fail-on-empty-json": {file("json", true), 1, fail},
	}
	args := map[string]struct {
		args []string
		exit int
	}{
		"empty-sarif":      {file("sarif", true), 1},
		"empty-rdjson":     {file("rdjson", true), 1},
		"empty-checkstyle": {file("checkstyle", true), 1},
	}
	got := map[string]Rendering{}
	for _, r := range Empty() {
		got[r.Name] = r
	}
	if len(got) != len(exact)+len(args) {
		t.Fatalf("have %d empty outputs, want %d", len(got), len(exact)+len(args))
	}
	check := func(name string, wantArgs []string, wantExit int) Rendering {
		r, ok := got[name]
		if !ok {
			t.Fatalf("%s missing", name)
		}
		if !reflect.DeepEqual(r.Args, wantArgs) || r.Exit != wantExit {
			t.Errorf("%s: args %v exit %d, want %v %d", name, r.Args, r.Exit, wantArgs, wantExit)
		}
		return r
	}
	for name, w := range exact {
		r := check(name, w.args, w.exit)
		if string(r.Stdout) != w.out {
			t.Errorf("%s differs from 03 section 8\n--- golden\n%s\n--- spec\n%s", name, r.Stdout, w.out)
		}
	}
	for name, w := range args {
		r := check(name, w.args, w.exit)
		if name != "empty-checkstyle" {
			var buf bytes.Buffer
			if err := json.Indent(&buf, r.Stdout, "", "  "); err != nil || buf.String() != string(r.Stdout) {
				t.Errorf("%s is not canonical two-space JSON", name)
			}
		}
	}
	checkEmptySARIF(t, got["empty-sarif"].Stdout)
	checkEmptyRDJSON(t, got["empty-rdjson"].Stdout)
	checkEmptyCheckstyle(t, got["empty-checkstyle"].Stdout)
}

// The synthetic kyn/fail-on-empty diagnostic carries exactly what 03 "The
// empty-run diagnostic" names (Ruling 11).
const (
	emptyRule    = "kyn/fail-on-empty"
	emptyMessage = "no rule produced an instance"
)

func keySet(m map[string]json.RawMessage) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func decodeJSON(t *testing.T, name string, raw []byte, v any) {
	t.Helper()
	if err := json.Unmarshal(raw, v); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
}

func checkEmptySARIF(t *testing.T, out []byte) {
	t.Helper()
	type run struct {
		Tool    struct{ Driver json.RawMessage } `json:"tool"`
		Results []map[string]json.RawMessage     `json:"results"`
	}
	var doc struct {
		Runs []run `json:"runs"`
	}
	decodeJSON(t, "empty-sarif", out, &doc)
	if len(doc.Runs) != 1 || len(doc.Runs[0].Results) != 1 {
		t.Fatalf("empty-sarif: want one run with one result, got %+v", doc)
	}
	res := doc.Runs[0].Results[0]
	if keys := keySet(res); !reflect.DeepEqual(keys, []string{"level", "message", "ruleId"}) {
		t.Errorf("empty-sarif result keys %v, want exactly ruleId, level, message", keys)
	}
	var ruleID, level string
	var msg map[string]string
	decodeJSON(t, "empty-sarif ruleId", res["ruleId"], &ruleID)
	decodeJSON(t, "empty-sarif level", res["level"], &level)
	decodeJSON(t, "empty-sarif message", res["message"], &msg)
	if ruleID != emptyRule || level != "error" || !reflect.DeepEqual(msg, map[string]string{"text": emptyMessage}) {
		t.Errorf("empty-sarif result: ruleId %q level %q message %v", ruleID, level, msg)
	}
	// The driver block lists the policy's rules exactly as the 03 section 8
	// SARIF golden does.
	var golden struct {
		Runs []run `json:"runs"`
	}
	var sarif []byte
	for _, r := range Renderings() {
		if r.Name == "sarif" {
			sarif = r.Stdout
		}
	}
	decodeJSON(t, "render/sarif.out", sarif, &golden)
	if len(golden.Runs) != 1 {
		t.Fatalf("render/sarif.out: %d runs", len(golden.Runs))
	}
	var gotDriver, wantDriver any
	decodeJSON(t, "empty-sarif driver", doc.Runs[0].Tool.Driver, &gotDriver)
	decodeJSON(t, "render/sarif.out driver", golden.Runs[0].Tool.Driver, &wantDriver)
	if !reflect.DeepEqual(gotDriver, wantDriver) {
		t.Errorf("empty-sarif driver differs from render/sarif.out's\n got  %v\n want %v", gotDriver, wantDriver)
	}
}

func checkEmptyRDJSON(t *testing.T, out []byte) {
	t.Helper()
	var doc struct {
		Diagnostics []map[string]json.RawMessage `json:"diagnostics"`
	}
	decodeJSON(t, "empty-rdjson", out, &doc)
	if len(doc.Diagnostics) != 1 {
		t.Fatalf("empty-rdjson: %d diagnostics, want 1", len(doc.Diagnostics))
	}
	d := doc.Diagnostics[0]
	if keys := keySet(d); !reflect.DeepEqual(keys, []string{"code", "message", "severity", "source"}) {
		t.Errorf("empty-rdjson diagnostic keys %v, want exactly message, severity, source, code", keys)
	}
	var message, severity string
	var source, code map[string]string
	decodeJSON(t, "empty-rdjson message", d["message"], &message)
	decodeJSON(t, "empty-rdjson severity", d["severity"], &severity)
	decodeJSON(t, "empty-rdjson source", d["source"], &source)
	decodeJSON(t, "empty-rdjson code", d["code"], &code)
	if message != emptyMessage || severity != "ERROR" ||
		!reflect.DeepEqual(source, map[string]string{"name": "kyn"}) ||
		!reflect.DeepEqual(code, map[string]string{"value": emptyRule}) {
		t.Errorf("empty-rdjson diagnostic: %q %q %v %v", message, severity, source, code)
	}
}

func checkEmptyCheckstyle(t *testing.T, out []byte) {
	t.Helper()
	var doc struct {
		Files []struct {
			Name   string `xml:"name,attr"`
			Errors []struct {
				Attrs []xml.Attr `xml:",any,attr"`
			} `xml:"error"`
		} `xml:"file"`
	}
	if err := xml.Unmarshal(out, &doc); err != nil {
		t.Fatalf("empty-checkstyle: %v", err)
	}
	if len(doc.Files) != 1 || doc.Files[0].Name != "kyn.config.yaml" || len(doc.Files[0].Errors) != 1 {
		t.Fatalf("empty-checkstyle: want one <error> under <file name=\"kyn.config.yaml\">, got %+v", doc)
	}
	attrs := map[string]string{}
	for _, a := range doc.Files[0].Errors[0].Attrs {
		attrs[a.Name.Local] = a.Value
	}
	want := map[string]string{"severity": "error", "message": emptyMessage, "source": "kyn." + emptyRule}
	if !reflect.DeepEqual(attrs, want) {
		t.Errorf("empty-checkstyle <error> attributes %v, want exactly %v", attrs, want)
	}
}
