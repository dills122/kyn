package changeset

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func writeFiles(t *testing.T, names ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, n := range names {
		p := filepath.Join(dir, filepath.FromSlash(n))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func mustSet(t *testing.T, in Input) Set {
	t.Helper()
	s, err := FromSupplied(in)
	if err != nil {
		t.Fatalf("FromSupplied: %v", err)
	}
	return s
}

func wantErr(t *testing.T, in Input, msg string) {
	t.Helper()
	_, err := FromSupplied(in)
	var ce *Error
	if !errors.As(err, &ce) {
		t.Fatalf("want *Error, got %v", err)
	}
	if ce.Exit != 2 || ce.Error() != msg {
		t.Errorf("got exit %d %q; want exit 2 %q", ce.Exit, ce.Error(), msg)
	}
}

func TestFromSuppliedPlainFiles(t *testing.T) {
	s := mustSet(t, Input{Cwd: t.TempDir(), Files: "b.go,a.go,", Source: "--files"})
	want := Set{Mode: ModePaths, Touched: []Change{{"a.go", Modified}, {"b.go", Modified}}}
	if !reflect.DeepEqual(s, want) {
		t.Errorf("got %+v", s)
	}
}

func TestFromSuppliedFilesOriginalItemIndex(t *testing.T) {
	wantErr(t, Input{Cwd: t.TempDir(), Files: ",a.go,b\tc", Source: "--files"},
		"--files:3: line contains a TAB; pass --name-status to read git status lines")
}

func TestFromSuppliedPlainStreamCRLF(t *testing.T) {
	in := Input{Cwd: t.TempDir(), Stream: strings.NewReader("a.go\r\n\r\n\nb.go\r\n"), Source: "stdin"}
	s := mustSet(t, in)
	if len(s.Touched) != 2 || s.Touched[0].Path != "a.go" || s.Touched[1].Path != "b.go" || s.RemovalInfo {
		t.Errorf("got %+v", s)
	}
	// blank lines are counted
	wantErr(t, Input{Cwd: t.TempDir(), Stream: strings.NewReader("a.go\n\nb\tc\n"), Source: "stdin"},
		"stdin:3: line contains a TAB; pass --name-status to read git status lines")
}

func TestFromSuppliedNameStatus(t *testing.T) {
	cwd := writeFiles(t, "src/a.go", "src/new.go")
	stream := "M\tsrc/a.go\nD\tsrc/a_test.go\nR100\tsrc/old.go\tsrc/new.go\n"
	s := mustSet(t, Input{Cwd: cwd, Stream: strings.NewReader(stream), Source: "stdin", NameStatus: true})
	want := Set{
		Mode: ModeNameStatus, RemovalInfo: true,
		Touched: []Change{{"src/a.go", Modified}, {"src/new.go", Renamed}},
		Removed: []string{"src/a_test.go", "src/old.go"},
	}
	if !reflect.DeepEqual(s, want) {
		t.Errorf("got %+v", s)
	}
}

func TestFromSuppliedStatusMapping(t *testing.T) {
	cwd := writeFiles(t, "a", "t")
	s := mustSet(t, Input{Cwd: cwd, Stream: strings.NewReader("T\tt\nA\ta\n"), Source: "s", NameStatus: true})
	want := []Change{{"a", Added}, {"t", Modified}}
	if !reflect.DeepEqual(s.Touched, want) {
		t.Errorf("got %+v", s.Touched)
	}
}

func TestFromSuppliedDuplicateLinesOnce(t *testing.T) {
	cwd := writeFiles(t, "a.go")
	s := mustSet(t, Input{Cwd: cwd, Stream: strings.NewReader("M\ta.go\nM\ta.go\nD\tz\nD\tz\n"), Source: "s", NameStatus: true})
	if len(s.Touched) != 1 || len(s.Removed) != 1 {
		t.Errorf("got %+v", s)
	}
}

func TestFromSuppliedAllRemovedNoPresence(t *testing.T) {
	s := mustSet(t, Input{Cwd: t.TempDir(), Stream: strings.NewReader("D\ta\nD\tb\n"), Source: "s", NameStatus: true})
	if len(s.Touched) != 0 || len(s.Removed) != 2 {
		t.Errorf("got %+v", s)
	}
}

func TestFromSuppliedRenameSourceConflict(t *testing.T) {
	cwd := writeFiles(t, "a", "b")
	_, err := FromSupplied(Input{Cwd: cwd, Stream: strings.NewReader("R100\ta\tb\nM\ta\n"), Source: "s", NameStatus: true})
	var ce *Error
	if !errors.As(err, &ce) || ce.Exit != 2 || !strings.Contains(ce.Msg, "more than one line") {
		t.Errorf("got %v", err)
	}
}

func TestFromSuppliedPresence(t *testing.T) {
	cwd := writeFiles(t, "src/here.go")
	for _, c := range []struct{ line, msg string }{
		{"A\tsrc/x.go", "stdin:1: src/x.go is added in the input but is not in the working tree; check out head"},
		{"M\tsrc/x.go", "stdin:1: src/x.go is modified in the input but is not in the working tree; check out head"},
		{"T\tsrc/x.go", "stdin:1: src/x.go is modified in the input but is not in the working tree; check out head"},
		{"R90\tsrc/old.go\tsrc/x.go", "stdin:1: src/old.go is renamed to src/x.go in the input but src/x.go is not in the working tree; check out head"},
	} {
		wantErr(t, Input{Cwd: cwd, Stream: strings.NewReader(c.line + "\nM\tsrc/here.go\n"), Source: "stdin", NameStatus: true}, c.msg)
	}
}

func TestFromSuppliedWrongCwd(t *testing.T) {
	cwd := t.TempDir()
	wantErr(t, Input{Cwd: cwd, Stream: strings.NewReader("A\tsrc/x.go\nD\ty.go\nM\tz.go\n"), Source: "stdin", NameStatus: true},
		"none of the listed paths exists under --cwd "+cwd+"; was the list produced from another directory?")
}

func TestFromSuppliedDanglingSymlinkPresent(t *testing.T) {
	cwd := t.TempDir()
	if err := os.Symlink("nowhere", filepath.Join(cwd, "link")); err != nil {
		t.Skipf("symlink: %v", err)
	}
	s := mustSet(t, Input{Cwd: cwd, Stream: strings.NewReader("M\tlink\n"), Source: "s", NameStatus: true})
	if len(s.Touched) != 1 {
		t.Errorf("got %+v", s)
	}
}

func TestFromSuppliedStdinAndFileIdentical(t *testing.T) {
	cwd := writeFiles(t, "a.go")
	body := "M\ta.go\nD\tb.go\n"
	f := filepath.Join(t.TempDir(), "list")
	if err := os.WriteFile(f, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	fh, err := os.Open(f)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := fh.Close(); err != nil {
			t.Error(err)
		}
	}()
	a := mustSet(t, Input{Cwd: cwd, Stream: strings.NewReader(body), Source: "stdin", NameStatus: true})
	b := mustSet(t, Input{Cwd: cwd, Stream: fh, Source: "--files-from " + f, NameStatus: true})
	if !reflect.DeepEqual(a, b) {
		t.Errorf("%+v != %+v", a, b)
	}
}

func TestFromSuppliedLongLine(t *testing.T) {
	long := strings.Repeat("a", 200000)
	cwd := t.TempDir()
	s := mustSet(t, Input{Cwd: cwd, Stream: strings.NewReader(long + "\nb\n"), Source: "s"})
	if len(s.Touched) != 2 || len(s.Touched[0].Path) != 200000 {
		t.Errorf("long line mishandled")
	}
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("boom") }

func TestFromSuppliedReadErrorAndBadInput(t *testing.T) {
	wantErr(t, Input{Cwd: ".", Stream: errReader{}, Source: "stdin"}, "reading stdin: boom")
	const both = "internal: exactly one of --files or a stream must be given"
	wantErr(t, Input{Cwd: ".", Source: "s"}, both)
	wantErr(t, Input{Cwd: ".", Files: "a", Stream: strings.NewReader("b"), Source: "s"}, both)
}

func TestFromSuppliedStepErrorsPropagate(t *testing.T) {
	wantErr(t, Input{Cwd: t.TempDir(), Stream: strings.NewReader("ok\n/abs\n"), Source: "stdin"},
		"stdin:2: /abs: it is absolute; paths are relative to --cwd")
}

func TestFromSuppliedFilesWithNameStatus(t *testing.T) {
	wantErr(t, Input{Cwd: t.TempDir(), Files: "a.go", Source: "--files", NameStatus: true},
		"internal: --name-status applies only to --files-from and --stdin")
}

func TestFromSuppliedBOM(t *testing.T) {
	const msg = "--files-from x:1: line starts with a byte order mark (U+FEFF); save the list without one"
	wantErr(t, Input{Cwd: t.TempDir(), Stream: strings.NewReader("\ufeffsrc/a.go\n"), Source: "--files-from x"}, msg)
	wantErr(t, Input{Cwd: t.TempDir(), Stream: strings.NewReader("\ufeffM\tsrc/a.go\n"), Source: "--files-from x", NameStatus: true}, msg)
}

func TestFromSuppliedEmptyPathField(t *testing.T) {
	wantErr(t, Input{Cwd: t.TempDir(), Stream: strings.NewReader("M\t\n"), Source: "f", NameStatus: true},
		"f:1: a path field is empty")
}

func TestFromSuppliedPresenceRemovedExistsAddedMissing(t *testing.T) {
	cwd := writeFiles(t, "gone.go")
	wantErr(t, Input{Cwd: cwd, Stream: strings.NewReader("D\tgone.go\nA\tnew.go\n"), Source: "stdin", NameStatus: true},
		"stdin:2: new.go is added in the input but is not in the working tree; check out head")
}

func TestFromSuppliedPresenceNamesListingLine(t *testing.T) {
	cwd := writeFiles(t, "a.go")
	wantErr(t, Input{Cwd: cwd, Stream: strings.NewReader("M\ta.go\n\nA\tgone.go\n"), Source: "stdin", NameStatus: true},
		"stdin:3: gone.go is added in the input but is not in the working tree; check out head")
}
