package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Exit codes of the kyn binary.
const (
	ExitOK          = 0
	ExitRuleFailure = 1
	ExitUsage       = 2
	ExitRuntime     = 3
)

// codedError is a CLI failure that carries its exit code.
type codedError struct {
	code int
	msg  string
}

func (e codedError) Error() string {
	return e.msg
}

func usageError(format string, args ...any) error {
	return codedError{code: ExitUsage, msg: fmt.Sprintf(format, args...)}
}

func runtimeError(format string, args ...any) error {
	return codedError{code: ExitRuntime, msg: fmt.Sprintf(format, args...)}
}

// given records which input and path flags were set on the command line,
// whatever their value (cobra's Flags().Changed).
type given struct{ Files, FilesFrom, Base, Head, Cwd, Config bool }

// options holds the flags of check and explain.
type options struct {
	ConfigPath, FilesCSV, FilesFrom, Base, Head, Cwd, Format, FailOn string

	Stdin, NameStatus, StrictInput, FailOnEmpty, SummaryOnly, DryRun, ShowPasses, Verbose bool

	Given    given
	Repeated string // a value flag set more than once, as "--name", or ""
}

// checkFlagValues rejects what a command would otherwise resolve without a
// word: a value flag set twice, where the last one wins, and an empty --cwd or
// --config, which falls back to the default.
func checkFlagValues(repeated string, g given, cwd, config string) error {
	switch {
	case repeated != "":
		return usageError("invalid options: %s may be given only once", repeated)
	case g.Cwd && strings.TrimSpace(cwd) == "":
		return usageError("invalid options: --cwd needs a directory, not an empty value")
	case g.Config && strings.TrimSpace(config) == "":
		return usageError("invalid options: --config needs a file path, not an empty value")
	}
	return nil
}

// inputMode is how the change set is collected.
type inputMode int

const (
	inputAuto   inputMode = iota // no input flag: git, with default refs
	inputFiles                   // --files
	inputStream                  // --files-from or --stdin
	inputGit                     // --base and --head
)

// validate checks the options of command ("check" or "explain") and returns
// the selected input mode. It reads nothing outside o. A flag that was given
// selects its mode, even when its value is empty.
func (o options) validate(command string) (inputMode, error) {
	fail := func(format string, args ...any) (inputMode, error) {
		return inputAuto, usageError("invalid options: "+format, args...)
	}
	if err := checkFlagValues(o.Repeated, o.Given, o.Cwd, o.ConfigPath); err != nil {
		return inputAuto, err
	}

	explain := command == "explain"
	switch o.Format {
	case "text", "json":
	case "sarif", "rdjson", "checkstyle":
		if explain {
			return fail("invalid --format %q; %s supports text|json", o.Format, command)
		}
	default:
		if explain {
			return fail("invalid --format %q; expected text|json", o.Format)
		}
		return fail("invalid --format %q; expected text|json|sarif|rdjson|checkstyle", o.Format)
	}
	machine := o.Format != "text" && o.Format != "json"
	if o.SummaryOnly && machine {
		return fail("--summary-only supports only text or json; format %s requires per-rule diagnostics", o.Format)
	}
	if o.FailOn != "error" && o.FailOn != "warn" {
		return fail("invalid --fail-on %q; expected error|warn", o.FailOn)
	}
	if o.DryRun && machine {
		return fail("--dry-run-resolve does not support --format %s; use text or json", o.Format)
	}
	if o.DryRun && o.SummaryOnly {
		return fail("--summary-only does not apply to --dry-run-resolve")
	}

	git := o.Given.Base || o.Given.Head
	if git && (o.Base == "" || o.Head == "") {
		return fail("invalid git input mode: expected both --base and --head, observed base=%q head=%q.\n"+
			"Try: provide both --base <ref> and --head <ref> together", o.Base, o.Head)
	}
	if o.Given.FilesFrom && o.FilesFrom == "" {
		return fail("--files-from needs a path, or - for stdin")
	}

	mode := inputAuto
	var selected []string
	if o.Given.Files {
		mode, selected = inputFiles, append(selected, "files")
	}
	if o.Given.FilesFrom {
		mode, selected = inputStream, append(selected, "files-from")
	}
	if o.Stdin {
		mode, selected = inputStream, append(selected, "stdin")
	}
	if git {
		mode, selected = inputGit, append(selected, "git")
	}

	if len(selected) > 1 {
		return fail("invalid input mode: expected exactly one mode, observed multiple (%s).\n"+
			"Choose one: --files | --files-from | --stdin | --base+--head.\n"+
			"Try: kyn %s --base origin/main --head HEAD", strings.Join(selected, " + "), command)
	}
	if mode == inputAuto && o.StrictInput {
		return fail("invalid input mode: expected exactly one mode, observed none.\n"+
			"Choose one: --files | --files-from | --stdin | --base+--head.\n"+
			"Try: kyn %s --strict-input-mode --base origin/main --head HEAD", command)
	}
	if o.NameStatus && mode != inputStream {
		return fail("--name-status applies only to --files-from and --stdin")
	}
	return mode, nil
}

// resolveCWD returns the absolute form of --cwd, which must be a directory.
func resolveCWD(cwd string) (string, error) {
	if strings.TrimSpace(cwd) == "" {
		cwd = "."
	}
	abs, err := filepath.Abs(cwd)
	if err != nil {
		return "", err
	}
	stat, err := os.Stat(abs)
	if err != nil {
		return "", err
	}
	if !stat.IsDir() {
		return "", fmt.Errorf("%s is not a directory", abs)
	}
	return abs, nil
}
