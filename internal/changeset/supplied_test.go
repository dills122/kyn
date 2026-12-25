package changeset

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
)

func errText(e *Error) string {
	if e == nil {
		return ""
	}
	return e.Error()
}

func TestSplitFiles(t *testing.T) {
	cases := []struct {
		in   string
		want []string
		err  string
	}{
		{"a.go,b.go", []string{"a.go", "b.go"}, ""},
		{"a.go,b.go,", []string{"a.go", "b.go"}, ""},
		{"a.go, b.go", nil, `--files:2: --files item " b.go" has leading or trailing whitespace; did you mean "b.go"? (a real name with an edge blank goes through --files-from)`},
		{"a.go ,b.go", nil, `--files:1: --files item "a.go " has leading or trailing whitespace; did you mean "a.go"? (a real name with an edge blank goes through --files-from)`},
	}
	for _, c := range cases {
		got, err := splitFiles(c.in)
		if errText(err) != c.err || !reflect.DeepEqual(got, c.want) {
			t.Errorf("splitFiles(%q) = %v, %q; want %v, %q", c.in, got, errText(err), c.want, c.err)
		}
		if err != nil && err.Exit != 2 {
			t.Errorf("exit = %d", err.Exit)
		}
	}
}

func TestParseLine(t *testing.T) {
	const notStatus = "f:3: line is not a status line (expected A, M, D, T or R<score> and TAB-separated paths); remove --name-status to read plain paths"
	quoted := `f:3: "\"a.go\"" is git's quoted form; use git mode, or git -c core.quotePath=false (a name containing a quote, tab, newline or backslash needs git mode)`
	cases := []struct {
		name       string
		line       string
		nameStatus bool
		want       entry
		ok         bool
		err        string
	}{
		{"empty", "", false, entry{}, false, ""},
		{"spaces", "   ", true, entry{}, false, ""},
		{"space tab", " \t ", true, entry{}, false, ""},
		{"space tab plain", " \t ", false, entry{}, false, ""},
		{"CR stripped", "a.go\r", false, entry{status: 'M', score: -1, paths: []string{"a.go"}, line: 3}, true, ""},
		{"plain", "M foo.go", false, entry{status: 'M', score: -1, paths: []string{"M foo.go"}, line: 3}, true, ""},
		{"plain TAB", "a\tb", false, entry{}, false, "f:3: line contains a TAB; pass --name-status to read git status lines"},
		{"M", "M\ta", true, entry{status: 'M', score: -1, paths: []string{"a"}, line: 3}, true, ""},
		{"D", "D\ta", true, entry{status: 'D', score: -1, paths: []string{"a"}, line: 3}, true, ""},
		{"T", "T\ta", true, entry{status: 'T', score: -1, paths: []string{"a"}, line: 3}, true, ""},
		{"A", "A\ta", true, entry{status: 'A', score: -1, paths: []string{"a"}, line: 3}, true, ""},
		{"R100", "R100\ta\tb", true, entry{status: 'R', score: 100, paths: []string{"a", "b"}, line: 3}, true, ""},
		{"R095", "R095\ta\tb\r", true, entry{status: 'R', score: 95, paths: []string{"a", "b"}, line: 3}, true, ""},
		{"empty status", "\ta", true, entry{}, false, `f:3: unknown status ""`},
		{"empty status two paths", "\ta\tb", true, entry{}, false, `f:3: unknown status ""`},
		{"R00000", "R00000\ta\tb", true, entry{status: 'R', score: 0, paths: []string{"a", "b"}, line: 3}, true, ""},
		{"R00100", "R00100\ta\tb", true, entry{status: 'R', score: 100, paths: []string{"a", "b"}, line: 3}, true, ""},
		{"R0000101", "R0000101\ta\tb", true, entry{}, false, "f:3: rename score 101 is above 100"},
		{"R huge", "R99999999999999999999999\ta\tb", true, entry{}, false, "f:3: rename score 99999999999999999999999 is above 100"},
		{"Rx", "Rx\ta\tb", true, entry{}, false, notStatus},
		{"bare R", "R\ta\tb", true, entry{}, false, notStatus},
		{"R101", "R101\ta\tb", true, entry{}, false, "f:3: rename score 101 is above 100"},
		{"C100", "C100\ta\tb", true, entry{}, false, `f:3: status "C100" (copy) is not supported; kyn never asks git for copies`},
		{"C", "C\ta\tb", true, entry{}, false, `f:3: status "C" (copy) is not supported; kyn never asks git for copies`},
		{"U", "U\ta", true, entry{}, false, `f:3: status "U" (unmerged): resolve the merge first`},
		{"Q", "Q\ta", true, entry{}, false, `f:3: unknown status "Q"`},
		{"extra field", "M\ta\tb", true, entry{}, false, notStatus},
		{"no field", "M", true, entry{}, false, notStatus},
		{"R one path", "R100\ta", true, entry{}, false, notStatus},
		{"plain line in name-status", "src/a.go", true, entry{}, false, notStatus},
		{"quoted plain", `"a.go"`, false, entry{}, false, quoted},
		{"quoted name-status", `"a.go"`, true, entry{}, false, quoted},
		{"quoted field", "M\t\"a.go\"", true, entry{}, false, `f:3: "\"a.go\"" is git's quoted form; use git mode, or git -c core.quotePath=false (a name containing a quote, tab, newline or backslash needs git mode)`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok, err := parseLine(c.line, c.nameStatus, "f", 3)
			if errText(err) != c.err || ok != c.ok || !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v, %v, %q; want %+v, %v, %q", got, ok, errText(err), c.want, c.ok, c.err)
			}
			if err != nil && (err.Exit != 2 || err.Source != "f") {
				t.Errorf("exit/source = %d/%q", err.Exit, err.Source)
			}
		})
	}
}

func TestRepair(t *testing.T) {
	cases := []struct {
		in      string
		windows bool
		want    string
	}{
		{"././a.go", false, "a.go"},
		{"./src/a.go", false, "src/a.go"},
		{`.\a.go`, true, "a.go"},
		{`.\a.go`, false, `.\a.go`},
		{`src\a.go`, false, `src\a.go`},
		{`src\a.go`, true, "src/a.go"},
	}
	for _, c := range cases {
		got := repair(entry{status: 'R', paths: []string{c.in, c.in}}, c.windows)
		if got.paths[0] != c.want || got.paths[1] != c.want {
			t.Errorf("repair(%q, %v) = %v; want %q", c.in, c.windows, got.paths, c.want)
		}
	}
}

func TestStructure(t *testing.T) {
	cases := []struct {
		name    string
		e       entry
		cwd     string
		windows bool
		err     string
	}{
		{"absolute inside", entry{status: 'M', paths: []string{"/r/a.go"}, line: 2}, "/r", false,
			`f:2: /r/a.go: it is absolute; paths are relative to --cwd; did you mean "a.go"?`},
		{"absolute outside", entry{status: 'M', paths: []string{"/x/a.go"}, line: 2}, "/r", false,
			`f:2: /x/a.go: it is absolute; paths are relative to --cwd`},
		{"dotdot outside", entry{status: 'M', paths: []string{"../x"}, line: 2}, "/r", false,
			`f:2: ../x: a segment is ".."`},
		{"dotdot inside", entry{status: 'M', paths: []string{"src/../a.go"}, line: 2}, "/r", false,
			`f:2: src/../a.go: a segment is ".."; did you mean "a.go"?`},
		{"empty segment", entry{status: 'M', paths: []string{"src//a.go"}, line: 2}, "/r", false,
			`f:2: src//a.go: it has an empty segment; did you mean "src/a.go"?`},
		{"trailing slash", entry{status: 'M', paths: []string{"src/"}, line: 2}, "/r", false,
			`f:2: src/: it has an empty segment; did you mean "src"?`},
		{"drive", entry{status: 'M', paths: []string{"C:/r/a.go"}, line: 2}, "C:/r", true,
			`f:2: C:/r/a.go: it starts with a drive; paths are relative to --cwd; did you mean "a.go"?`},
		{"drive relative", entry{status: 'M', paths: []string{"C:a.go"}, line: 2}, "C:/r", true,
			`f:2: C:a.go: it starts with a drive; paths are relative to --cwd`},
		{"unc", entry{status: 'M', paths: []string{"//s/h/a.go"}, line: 2}, "/r", true,
			`f:2: //s/h/a.go: it is absolute; paths are relative to --cwd`},
		{"Q colon off windows", entry{status: 'M', paths: []string{"Q: and A.md"}, line: 2}, "/r", false, ""},
		{"D dotdot", entry{status: 'D', paths: []string{"../x"}, line: 2}, "/r", false,
			`f:2: ../x: a segment is ".."`},
		{"rename source", entry{status: 'R', paths: []string{"../x", "b"}, line: 2}, "/r", false,
			`f:2: ../x: a segment is ".."`},
		{"relative cwd dot", entry{status: 'M', paths: []string{"src/../a.go"}, line: 2}, ".", false,
			`f:2: src/../a.go: a segment is ".."; did you mean "a.go"?`},
		{"clean", entry{status: 'M', paths: []string{"src/a.go"}, line: 2}, "/r", false, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := structure(c.e, c.cwd, c.windows, "f")
			if errText(err) != c.err {
				t.Fatalf("got %q; want %q", errText(err), c.err)
			}
			if err != nil && (err.Exit != 2 || err.Path == "") {
				t.Errorf("exit/path = %d/%q", err.Exit, err.Path)
			}
		})
	}
	// UNC repaired on Windows becomes absolute.
	e := repair(entry{status: 'M', paths: []string{`\\s\h\a.go`}, line: 1}, true)
	if err := structure(e, "/r", true, "f"); err == nil {
		t.Error("repaired UNC path should be absolute")
	}
}

func TestConsistent(t *testing.T) {
	mk := func(st byte, line int, ps ...string) entry {
		sc := -1
		if st == 'R' {
			sc = 100
		}
		return entry{status: st, score: sc, paths: ps, line: line}
	}
	cases := []struct {
		name string
		es   []entry
		err  string
	}{
		{"identical dupes", []entry{mk('M', 1, "x"), mk('M', 2, "x")}, ""},
		{"D and A", []entry{mk('D', 1, "x"), mk('A', 2, "x")}, "f:2: x appears on more than one line with different statuses (lines 1 and 2)"},
		{"repaired dot vs plain", repairAll([]entry{mk('M', 1, "./x"), mk('A', 2, "x")}), "f:2: x appears on more than one line with different statuses (lines 1 and 2)"},
		{"repaired dot identical", repairAll([]entry{mk('M', 1, "./x"), mk('M', 2, "x")}), ""},
		{"rename to itself", []entry{mk('R', 4, "x", "x")}, "f:4: x is renamed to itself"},
		{"rename to itself repaired", repairAll([]entry{mk('R', 4, "./x", "x")}), "f:4: x is renamed to itself"},
		{"rename source and M", []entry{mk('R', 1, "a", "b"), mk('M', 2, "a")}, "f:2: a appears on more than one line with different statuses (lines 1 and 2)"},
		{"rename dest and M", []entry{mk('R', 1, "a", "b"), mk('M', 2, "b")}, "f:2: b appears on more than one line with different statuses (lines 1 and 2)"},
		{"distinct", []entry{mk('M', 1, "a"), mk('D', 2, "b")}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := consistent(c.es, "f")
			if errText(err) != c.err {
				t.Fatalf("got %q; want %q", errText(err), c.err)
			}
			if err != nil && (err.Exit != 2 || err.Path == "") {
				t.Errorf("exit/path = %d/%q", err.Exit, err.Path)
			}
		})
	}
}

func repairAll(es []entry) []entry {
	for i := range es {
		es[i] = repair(es[i], false)
	}
	return es
}

func TestTypos(t *testing.T) {
	dir := t.TempDir()
	if err := os.Symlink("nowhere", filepath.Join(dir, " dangling ")); err != nil {
		t.Logf("symlink unsupported: %v", err)
	}
	m := func(line int, p string) entry { return entry{status: 'M', score: -1, paths: []string{p}, line: line} }
	cases := []struct {
		name string
		e    entry
		err  string
	}{
		{"backslash not on disk", m(1, `src\a.go`), `f:1: src\a.go is not a clean path (it contains a backslash, a path separator on Windows) and is not on disk; did you mean "src/a.go"?`},
		{"edge blank not on disk", m(2, " a.go "), `f:2: ` + ` a.go ` + ` is not a clean path (segment " a.go " has leading or trailing whitespace) and is not on disk; did you mean "a.go"?`},
		{"D edge blank exempt", entry{status: 'D', score: -1, paths: []string{" a.go "}, line: 3}, ""},
		{"rename source exempt", entry{status: 'R', score: 100, paths: []string{" a.go ", "b.go"}, line: 3}, ""},
		{"rename destination checked", entry{status: 'R', score: 100, paths: []string{"a.go", `b\c.go`}, line: 3}, `f:3: b\c.go is not a clean path (it contains a backslash, a path separator on Windows) and is not on disk; did you mean "b/c.go"?`},
		{"clean path not on disk", m(1, "nope.go"), ""},
		{"doubled backslash suggests a clean path", m(1, `x\\y`), `f:1: x\\y is not a clean path (it contains a backslash, a path separator on Windows) and is not on disk; did you mean "x/y"?`},
		{"no clean spelling, no suggestion", m(1, `C:\a.go`), `f:1: C:\a.go is not a clean path (it contains a backslash, a path separator on Windows) and is not on disk`},
		{"control character quoted, no suggestion", m(1, "a\x1bb.go"), `f:1: "a\x1bb.go" is not a clean path (it contains a control character or a byte order mark) and is not on disk`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := typos([]entry{c.e}, dir, "f")
			if errText(err) != c.err {
				t.Fatalf("got %q; want %q", errText(err), c.err)
			}
			if err != nil && (err.Exit != 2 || err.Path == "") {
				t.Errorf("exit/path = %d/%q", err.Exit, err.Path)
			}
		})
	}
	t.Run("backslash on disk", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("a backslash is a path separator on Windows")
		}
		d := t.TempDir()
		if err := os.WriteFile(filepath.Join(d, `real\name.txt`), nil, 0o644); err != nil {
			t.Skip("cannot create a backslash name here:", err)
		}
		if err := typos([]entry{m(1, `real\name.txt`)}, d, "f"); err != nil {
			t.Errorf("on-disk backslash name should pass: %v", err)
		}
	})
	if _, err := os.Lstat(filepath.Join(dir, " dangling ")); err == nil {
		if err := typos([]entry{m(1, " dangling ")}, dir, "f"); err != nil {
			t.Errorf("dangling symlink should count as on disk: %v", err)
		}
	}
}

func TestDisplay(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"src/a.go", "src/a.go"},
		{"my file.go", "my file.go"},
		{"café.go", "café.go"},
		{"a\nb.go", `"a\nb.go"`},
		{"a\tb.go", `"a\tb.go"`},
		{"a\x1bb.go", `"a\x1bb.go"`},
	} {
		if got := display(c.in); got != c.want {
			t.Errorf("display(%q) = %s; want %s", c.in, got, c.want)
		}
	}
}
