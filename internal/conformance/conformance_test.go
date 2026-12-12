package conformance

import (
	"io/fs"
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
