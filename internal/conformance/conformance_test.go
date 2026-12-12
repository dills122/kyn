package conformance

import (
	"io/fs"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
	"testing/fstest"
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

	// Data lands in Tasks 2-6; each count is skipped while its data is empty.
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
			if c.got == 0 {
				t.Skip("data lands in Tasks 2–6")
			}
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
	"r2-bracket", "r2-repeated-alternative", "r2-capture-between-stars",
	"r3-coverage", "r3-self", "r3-list-related",
	"r4-unused-capture", "r4-v2-variable", "r4-blank-in-braces",
	"r5-contradiction", "r5-expect-missing",
	"r6-skipif-no-related", "r6-skipif-absent-asserting", "r6-skipif-removed", "r6-excluderelated-no-related",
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
	prefix := regexp.MustCompile(`^invalid config: kyn\.config\.yaml:[1-9][0-9]*:[1-9][0-9]*: `)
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
			if len(c.Args) < 4 || c.Args[0] != "-c" || c.Args[1] != "kyn.config.yaml" || c.Args[2] != "--files" {
				t.Fatalf("args = %v", c.Args)
			}
			if c.Args[3] != strings.Join(c.Files, ",") || len(c.Files) == 0 || len(c.Disk) == 0 {
				t.Fatalf("args %v, files %v, disk %v disagree", c.Args, c.Files, c.Disk)
			}
		})
	}
}
