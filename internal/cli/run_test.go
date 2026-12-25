package cli

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/dills122/kyn/internal/changeset"
	"github.com/dills122/kyn/internal/conformance"
	"github.com/dills122/kyn/internal/testrepo"
)

// testOptions returns the flag defaults with --cwd set to dir.
func testOptions(dir string) options {
	return options{Cwd: dir, Format: "text", FailOn: "error"}
}

func filesOptions(dir, csv string) options {
	o := testOptions(dir)
	o.FilesCSV, o.Given.Files = csv, true
	return o
}

func fromOptions(dir, path string) options {
	o := testOptions(dir)
	o.FilesFrom, o.Given.FilesFrom = path, true
	return o
}

func refOptions(dir, base, head string) options {
	o := testOptions(dir)
	o.Base, o.Given.Base = base, true
	o.Head, o.Given.Head = head, true
	return o
}

func configDir(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{"kyn.config.yaml": configWithRule("r")})
	writeTree(t, dir, files)
	return dir
}

func mustPrepare(t *testing.T, o options, command, stdin string) *prepared {
	t.Helper()
	p, err := prepare(o, command, strings.NewReader(stdin))
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	return p
}

func prepareError(t *testing.T, o options, stdin string, exit int) string {
	t.Helper()
	_, err := prepare(o, "check", strings.NewReader(stdin))
	if err == nil {
		t.Fatal("prepare: want an error")
	}
	if got := testExit(err); got != exit {
		t.Errorf("exit = %d, want %d (%v)", got, exit, err)
	}
	return err.Error()
}

func touchedPaths(p *prepared) []string {
	var out []string
	for _, c := range p.Resolution.Set.Touched {
		out = append(out, c.Path)
	}
	return out
}

func TestPrepareOrder(t *testing.T) {
	const v2 = "version: 2\nrules:\n  - id: r\n    match: \"*.go\"\n"

	t.Run("v2 config outside a repository", func(t *testing.T) {
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{"kyn.config.yaml": v2})
		got := prepareError(t, testOptions(dir), "", ExitUsage)
		want := "invalid config: kyn.config.yaml:1:1: this kyn reads config version 3; the file says 2; run a kyn release that reads version 2"
		if got != want {
			t.Errorf("error = %q, want %q", got, want)
		}
	})

	t.Run("valid config outside a repository", func(t *testing.T) {
		got := prepareError(t, testOptions(configDir(t, nil)), "", ExitUsage)
		want := "invalid options: auto input mode unavailable: no explicit mode provided and --cwd is not a git repository.\n" +
			"Choose one: --files | --files-from | --stdin | --base+--head.\n" +
			"Try: kyn check --stdin --name-status"
		if got != want {
			t.Errorf("error = %q, want %q", got, want)
		}
		_, err := prepare(testOptions(configDir(t, nil)), "explain", strings.NewReader(""))
		want = strings.Replace(want, "kyn check", "kyn explain", 1)
		if err == nil || err.Error() != want {
			t.Errorf("explain error = %v, want %q", err, want)
		}
	})

	t.Run("missing cwd", func(t *testing.T) {
		dir := t.TempDir()
		got := prepareError(t, testOptions(filepath.Join(dir, "nope")), "", ExitUsage)
		if !strings.HasPrefix(got, "invalid --cwd: ") || strings.Contains(got, dir) {
			t.Errorf("error = %q, want an \"invalid --cwd: \" error with the errno text only", got)
		}
	})

	t.Run("cwd is a file", func(t *testing.T) {
		dir := configDir(t, nil)
		got := prepareError(t, testOptions(filepath.Join(dir, "kyn.config.yaml")), "", ExitUsage)
		if !strings.HasPrefix(got, "invalid --cwd: ") || !strings.HasSuffix(got, " is not a directory") {
			t.Errorf("error = %q", got)
		}
	})

	t.Run("options before cwd", func(t *testing.T) {
		o := testOptions(filepath.Join(t.TempDir(), "nope"))
		o.Format = "xml"
		got := prepareError(t, o, "", ExitUsage)
		if !strings.HasPrefix(got, `invalid options: invalid --format "xml"`) {
			t.Errorf("error = %q", got)
		}
	})
}

func TestPrepareEmptyInput(t *testing.T) {
	dir := configDir(t, nil)
	cases := map[string]options{
		"files":      filesOptions(dir, ""),
		"files-from": fromOptions(dir, "-"),
	}
	for name, o := range cases {
		t.Run(name, func(t *testing.T) {
			p := mustPrepare(t, o, "check", "")
			set := p.Resolution.Set
			if set.Mode != changeset.ModePaths || len(set.Touched) != 0 || p.Auto {
				t.Errorf("set = %+v, auto = %t", set, p.Auto)
			}
		})
	}
}

func TestPrepareStdinForms(t *testing.T) {
	dir := configDir(t, map[string]string{"a.go": "", "a.txt": ""})
	cases := []struct {
		name, stdin string
		nameStatus  bool
		fails       bool
	}{
		{name: "paths", stdin: "a.go\na.txt\n"},
		{name: "status lines", stdin: "M\ta.go\nD\ta_test.go\n", nameStatus: true},
		{name: "tab without name-status", stdin: "M\ta.go\n", fails: true},
		{name: "plain line with name-status", stdin: "a.go\n", nameStatus: true, fails: true},
		{name: "quoted", stdin: "\"a.go\"\n", fails: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			viaStdin := testOptions(dir)
			viaStdin.Stdin, viaStdin.NameStatus = true, tc.nameStatus
			viaDash := fromOptions(dir, "-")
			viaDash.NameStatus = tc.nameStatus

			a, errA := prepare(viaStdin, "check", strings.NewReader(tc.stdin))
			b, errB := prepare(viaDash, "check", strings.NewReader(tc.stdin))
			if tc.fails {
				if errA == nil || errB == nil {
					t.Fatalf("want errors, got %v and %v", errA, errB)
				}
				if errA.Error() != errB.Error() || testExit(errA) != ExitUsage || testExit(errB) != ExitUsage {
					t.Errorf("errors differ or are not exit 2: %v / %v", errA, errB)
				}
				if !strings.HasPrefix(errA.Error(), "stdin:1: ") {
					t.Errorf("error = %q, want the stdin source and line", errA)
				}
				return
			}
			if errA != nil || errB != nil {
				t.Fatalf("prepare: %v / %v", errA, errB)
			}
			if !reflect.DeepEqual(a.Resolution.Set, b.Resolution.Set) {
				t.Errorf("sets differ: %+v / %+v", a.Resolution.Set, b.Resolution.Set)
			}
		})
	}
}

func TestPrepareFilesFrom(t *testing.T) {
	dir := configDir(t, map[string]string{"a.go": "", "list.txt": "a.go\n", "bad.txt": "\"a.go\"\n", "sub/keep": ""})

	t.Run("relative to cwd", func(t *testing.T) {
		for _, path := range []string{"list.txt", filepath.Join(dir, "list.txt")} {
			p := mustPrepare(t, fromOptions(dir, path), "check", "ignored")
			if got := touchedPaths(p); !reflect.DeepEqual(got, []string{"a.go"}) {
				t.Errorf("touched = %v", got)
			}
		}
	})

	t.Run("source in messages", func(t *testing.T) {
		got := prepareError(t, fromOptions(dir, "bad.txt"), "", ExitUsage)
		if !strings.HasPrefix(got, "--files-from bad.txt:1: ") {
			t.Errorf("error = %q", got)
		}
	})

	t.Run("missing", func(t *testing.T) {
		got := prepareError(t, fromOptions(dir, "nope.txt"), "", ExitUsage)
		if !strings.HasPrefix(got, "cannot open --files-from nope.txt: ") || strings.Contains(got, dir) {
			t.Errorf("error = %q", got)
		}
	})

	t.Run("read error shows the errno text only", func(t *testing.T) {
		o := testOptions(dir)
		o.Stdin = true
		_, err := prepare(o, "check", errReader{&fs.PathError{Op: "read", Path: dir, Err: errors.New("boom")}})
		if err == nil || err.Error() != "reading stdin: boom" || testExit(err) != ExitUsage {
			t.Errorf("error = %v", err)
		}
	})
}

type errReader struct{ err error }

func (r errReader) Read([]byte) (int, error) { return 0, r.err }

func TestPrepareNameStatus(t *testing.T) {
	o := testOptions(configDir(t, map[string]string{"a.go": ""}))
	o.Stdin, o.NameStatus = true, true
	p := mustPrepare(t, o, "check", "D\ta_test.go\nM\ta.go\n")
	set := p.Resolution.Set
	if set.Mode != changeset.ModeNameStatus || !set.RemovalInfo {
		t.Errorf("mode = %q, removal info = %t", set.Mode, set.RemovalInfo)
	}
	if !reflect.DeepEqual(set.Removed, []string{"a_test.go"}) {
		t.Errorf("removed = %v", set.Removed)
	}
}

// gitFixture is three commits: the config, then a.go (origin/main), then b.go.
func gitFixture(t *testing.T) (dir, first, second string) {
	t.Helper()
	t.Setenv("KYN_BASE_REF", "")
	t.Setenv("KYN_HEAD_REF", "")
	r := testrepo.New(t)
	r.Write("kyn.config.yaml", configWithRule("r"))
	first = r.Commit("config")
	r.Write("a.go", "a")
	second = r.Commit("a")
	r.Ref("refs/remotes/origin/main", second)
	r.Write("b.go", "b")
	r.Commit("b")
	return r.Dir(), first, second
}

func TestPrepareAutoMode(t *testing.T) {
	cases := []struct {
		name    string
		env     func(first, second string) map[string]string
		touched []string
		exit    int
		want    string // in the error message
	}{
		{name: "defaults", touched: []string{"b.go"}},
		{name: "base override", touched: []string{"a.go", "b.go"},
			env: func(first, _ string) map[string]string { return map[string]string{"KYN_BASE_REF": " " + first + " "} }},
		{name: "older head", exit: ExitRuntime, want: "check out the head",
			env: func(_, second string) map[string]string { return map[string]string{"KYN_HEAD_REF": second} }},
		{name: "git rejects its environment", exit: ExitRuntime, want: "cannot inspect the git repository: ",
			env: func(_, _ string) map[string]string { return map[string]string{"GIT_CONFIG_COUNT": "not-a-number"} }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir, first, second := gitFixture(t)
			if tc.env != nil {
				for k, v := range tc.env(first, second) {
					t.Setenv(k, v)
				}
			}
			if tc.exit != 0 {
				if got := prepareError(t, testOptions(dir), "", tc.exit); !strings.Contains(got, tc.want) {
					t.Errorf("error = %q, want it to contain %q", got, tc.want)
				}
				return
			}
			p := mustPrepare(t, testOptions(dir), "check", "")
			if p.Resolution.Set.Mode != changeset.ModeGit || !p.Auto {
				t.Errorf("mode = %q, auto = %t", p.Resolution.Set.Mode, p.Auto)
			}
			if got := touchedPaths(p); !reflect.DeepEqual(got, tc.touched) {
				t.Errorf("touched = %v, want %v", got, tc.touched)
			}
		})
	}
}

func TestPrepareRefs(t *testing.T) {
	dir, first, _ := gitFixture(t)

	p := mustPrepare(t, refOptions(dir, first, "HEAD"), "check", "")
	if p.Resolution.Set.Mode != changeset.ModeGit || p.Auto {
		t.Errorf("mode = %q, auto = %t", p.Resolution.Set.Mode, p.Auto)
	}

	got := prepareError(t, refOptions(dir, "nope", "HEAD"), "", ExitRuntime)
	if !strings.HasPrefix(got, "cannot resolve --base nope: ") {
		t.Errorf("error = %q", got)
	}
}

func TestPrepareResolveError(t *testing.T) {
	for _, c := range conformance.Invalid() {
		if c.Name != "r9-overlap" {
			continue
		}
		dir := t.TempDir()
		files := map[string]string{"kyn.config.yaml": string(c.Config)}
		for _, f := range c.Disk {
			files[f] = ""
		}
		writeTree(t, dir, files)
		o := filesOptions(dir, strings.Join(c.Files, ","))
		o.ConfigPath = "kyn.config.yaml"
		if got := prepareError(t, o, "", c.Exit); got != c.Stderr {
			t.Errorf("error = %q, want %q", got, c.Stderr)
		}
		return
	}
	t.Fatal("no r9-overlap case")
}

func TestPrepareOptions(t *testing.T) {
	dir := configDir(t, nil)
	o := filesOptions(dir, "")
	o.FailOn, o.FailOnEmpty = "warn", true

	for command, failOnEmpty := range map[string]bool{"check": true, "explain": false} {
		p := mustPrepare(t, o, command, "")
		if p.Options.FailOnEmpty != failOnEmpty {
			t.Errorf("%s: FailOnEmpty = %t, want %t", command, p.Options.FailOnEmpty, failOnEmpty)
		}
		if p.Options.Cwd != dir || string(p.Options.FailOn) != "warn" {
			t.Errorf("%s: options = %+v", command, p.Options)
		}
		if p.ConfigPath != "kyn.config.yaml" || p.Policy == nil || p.Resolution == nil {
			t.Errorf("%s: prepared = %+v", command, p)
		}
	}
}

func TestVerboseLine(t *testing.T) {
	for _, c := range conformance.Headlines() {
		if c.Name != "pass" {
			continue
		}
		dir := t.TempDir()
		files := map[string]string{"kyn.config.yaml": string(c.Config)}
		for _, f := range c.Disk {
			files[f] = ""
		}
		writeTree(t, dir, files)
		o := filesOptions(dir, strings.Join(c.Files, ","))
		o.ConfigPath = "kyn.config.yaml"
		var w bytes.Buffer
		mustPrepare(t, o, "check", "").verbose(&w)
		want := "config=kyn.config.yaml rules=1 changed=2 removed=0 dropped=0 instances=1 inputMode=paths autoMode=false\n"
		if w.String() != want {
			t.Errorf("verbose = %q, want %q", w.String(), want)
		}
		return
	}
	t.Fatal("no pass case")
}

type failWriter struct{ err error }

func (w failWriter) Write([]byte) (int, error) { return 0, w.err }

type shortWriter struct{}

func (shortWriter) Write(p []byte) (int, error) { return len(p) - 1, nil }

func TestWriteOutput(t *testing.T) {
	text := func(w io.Writer) error {
		_, err := io.WriteString(w, "report\n")
		return err
	}

	t.Run("written once", func(t *testing.T) {
		var w bytes.Buffer
		if err := writeOutput(&w, text); err != nil || w.String() != "report\n" {
			t.Errorf("err = %v, output = %q", err, w.String())
		}
	})

	writers := []struct {
		name string
		w    io.Writer
		want string
	}{
		{"failing", failWriter{errors.New("disk full")}, "cannot write output: disk full"},
		{"path error", failWriter{&fs.PathError{Op: "write", Path: "/dev/stdout", Err: errors.New("disk full")}},
			"cannot write output: disk full"},
		{"short", shortWriter{}, "cannot write output: " + io.ErrShortWrite.Error()},
	}
	for _, tc := range writers {
		t.Run(tc.name, func(t *testing.T) {
			err := writeOutput(tc.w, text)
			if err == nil || err.Error() != tc.want || testExit(err) != ExitRuntime {
				t.Errorf("error = %v, want %q with exit 3", err, tc.want)
			}
		})
	}

	t.Run("render failure", func(t *testing.T) {
		var w bytes.Buffer
		err := writeOutput(&w, func(out io.Writer) error {
			_, _ = io.WriteString(out, "half")
			return errors.New("bad value")
		})
		if err == nil || testExit(err) != ExitRuntime || !strings.HasPrefix(err.Error(), "cannot write output: ") {
			t.Errorf("error = %v", err)
		}
		if w.Len() != 0 {
			t.Errorf("destination = %q, want empty", w.String())
		}
	})
}
