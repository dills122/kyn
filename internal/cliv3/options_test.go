package cliv3

import (
	"errors"
	"testing"

	"github.com/dills122/kyn/internal/engine"
)

// testExit maps an error from this package's functions to its exit code.
func testExit(err error) int {
	var coded codedError
	if errors.As(err, &coded) {
		return coded.code
	}
	return engine.ExitCode(err)
}

func TestValidate(t *testing.T) {
	const (
		noneObserved = "invalid input mode: expected exactly one mode, observed none.\n" +
			"Choose one: --files | --files-from | --stdin | --base+--head.\n" +
			"Try: kyn check --strict-input-mode --base origin/main --head HEAD"
		nameStatusOnly = "--name-status applies only to --files-from and --stdin"
	)
	multiple := func(modes string) string {
		return "invalid input mode: expected exactly one mode, observed multiple (" + modes + ").\n" +
			"Choose one: --files | --files-from | --stdin | --base+--head.\n" +
			"Try: kyn check --base origin/main --head HEAD"
	}
	gitPair := func(observed string) string {
		return "invalid git input mode: expected both --base and --head, observed " + observed + ".\n" +
			"Try: provide both --base <ref> and --head <ref> together"
	}

	files := func(o *options) { o.FilesCSV, o.Given.Files = "a.go", true }
	from := func(v string) func(*options) {
		return func(o *options) { o.FilesFrom, o.Given.FilesFrom = v, true }
	}
	base := func(v string) func(*options) {
		return func(o *options) { o.Base, o.Given.Base = v, true }
	}
	head := func(v string) func(*options) {
		return func(o *options) { o.Head, o.Given.Head = v, true }
	}
	stdin := func(o *options) { o.Stdin = true }
	nameStatus := func(o *options) { o.NameStatus = true }
	format := func(v string) func(*options) { return func(o *options) { o.Format = v } }
	dryRun := func(o *options) { o.DryRun = true }
	summaryOnly := func(o *options) { o.SummaryOnly = true }
	with := func(fs ...func(*options)) []func(*options) { return fs }

	cases := []struct {
		name    string
		command string // "check" when empty
		set     []func(*options)
		mode    inputMode
		err     string // the text after "invalid options: "
	}{
		{name: "no input", mode: inputAuto},
		{name: "no input, strict", set: with(func(o *options) { o.StrictInput = true }), err: noneObserved},
		{name: "files", set: with(files), mode: inputFiles},
		{name: "empty files", set: with(func(o *options) { o.Given.Files = true }), mode: inputFiles},
		{name: "files, strict", set: with(files, func(o *options) { o.StrictInput = true }), mode: inputFiles},
		{name: "files-from", set: with(from("x")), mode: inputStream},
		{name: "files-from stdin", set: with(from("-")), mode: inputStream},
		{name: "stdin", set: with(stdin), mode: inputStream},
		{name: "empty files-from", set: with(from("")), err: "--files-from needs a path, or - for stdin"},
		{name: "base and head", set: with(base("a"), head("b")), mode: inputGit},
		{name: "base only", set: with(base("a")), err: gitPair(`base="a" head=""`)},
		{name: "empty base", set: with(base(""), head("HEAD")), err: gitPair(`base="" head="HEAD"`)},
		{name: "empty base and head", set: with(base(""), head("")), err: gitPair(`base="" head=""`)},
		{name: "files and stdin", set: with(files, stdin), err: multiple("files + stdin")},
		{name: "stdin and files-from -", set: with(stdin, from("-")), err: multiple("files-from + stdin")},
		{name: "files and git", set: with(files, base("a"), head("b")), err: multiple("files + git")},
		{name: "name-status stdin", set: with(nameStatus, stdin), mode: inputStream},
		{name: "name-status files-from", set: with(nameStatus, from("x")), mode: inputStream},
		{name: "name-status alone", set: with(nameStatus), err: nameStatusOnly},
		{name: "name-status with files", set: with(nameStatus, files), err: nameStatusOnly},
		{name: "name-status with refs", set: with(nameStatus, base("a"), head("b")), err: nameStatusOnly},
		{name: "check format json", set: with(format("json")), mode: inputAuto},
		{name: "check format sarif", set: with(format("sarif")), mode: inputAuto},
		{name: "check format rdjson", set: with(format("rdjson")), mode: inputAuto},
		{name: "check format checkstyle", set: with(format("checkstyle")), mode: inputAuto},
		{name: "check format xml", set: with(format("xml")),
			err: `invalid --format "xml"; expected text|json|sarif|rdjson|checkstyle`},
		{name: "explain format json", command: "explain", set: with(format("json")), mode: inputAuto},
		{name: "explain format sarif", command: "explain", set: with(format("sarif")),
			err: `invalid --format "sarif"; explain supports text|json`},
		{name: "explain format rdjson", command: "explain", set: with(format("rdjson")),
			err: `invalid --format "rdjson"; explain supports text|json`},
		{name: "explain format checkstyle", command: "explain", set: with(format("checkstyle")),
			err: `invalid --format "checkstyle"; explain supports text|json`},
		{name: "explain format xml", command: "explain", set: with(format("xml")),
			err: `invalid --format "xml"; expected text|json`},
		{name: "fail-on warn", set: with(func(o *options) { o.FailOn = "warn" }), mode: inputAuto},
		{name: "fail-on info", set: with(func(o *options) { o.FailOn = "info" }),
			err: `invalid --fail-on "info"; expected error|warn`},
		{name: "dry run sarif", set: with(dryRun, format("sarif")),
			err: "--dry-run-resolve does not support --format sarif; use text or json"},
		{name: "summary only sarif", set: with(summaryOnly, format("sarif")),
			err: "--summary-only supports only text or json; format sarif requires per-rule diagnostics"},
		{name: "summary only dry run", set: with(summaryOnly, dryRun),
			err: "--summary-only does not apply to --dry-run-resolve"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			o := options{Format: "text", FailOn: "error"}
			for _, set := range tc.set {
				set(&o)
			}
			command := tc.command
			if command == "" {
				command = "check"
			}
			mode, err := o.validate(command)
			if tc.err == "" {
				if err != nil {
					t.Fatalf("validate: %v", err)
				}
				if mode != tc.mode {
					t.Errorf("mode = %d, want %d", mode, tc.mode)
				}
				return
			}
			want := "invalid options: " + tc.err
			if err == nil || err.Error() != want {
				t.Fatalf("validate error = %v, want %q", err, want)
			}
			if got := testExit(err); got != ExitUsage {
				t.Errorf("exit = %d, want %d", got, ExitUsage)
			}
		})
	}
}
