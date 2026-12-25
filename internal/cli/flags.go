package cli

import (
	"strings"

	"github.com/spf13/cobra"
)

// dedentExample trims the leading blank line and trailing whitespace from a
// command's multi-line `Example:` raw string literal, without disturbing
// each line's own indentation the way strings.TrimSpace does.
//
// Every Example block in this package is written with every line, first line
// included, indented two spaces, matching a shell prompt. TrimSpace strips
// leading whitespace as one run, so it removes both the blank line after the
// opening backtick and the first content line's indent, while every later
// line keeps its own. The result is a `--help` screen whose first Examples
// line sits flush left. dedentExample removes only the leading "\n", so the
// first line's indent survives and lines up with the rest.
func dedentExample(s string) string {
	return strings.TrimRight(strings.TrimPrefix(s, "\n"), " \t\n")
}

// singleString is the value of a string flag that may be set only once. pflag
// lets a later occurrence replace an earlier one, so the occurrences are
// counted here and repeatedFlag reports a second one. Set cannot reject it:
// cobra's shell completion parses the same command line twice.
type singleString struct {
	value *string
	def   string
	sets  int
}

// singleVar registers a single-use string flag; shorthand may be "".
func singleVar(cmd *cobra.Command, p *string, name, shorthand, def, usage string) {
	*p = def
	cmd.Flags().VarP(&singleString{value: p, def: def}, name, shorthand, usage)
}

func (s *singleString) Set(v string) error {
	*s.value = v
	s.sets++
	return nil
}

func (s *singleString) Type() string { return "string" }

// String returns the default, not the value: pflag calls it to record DefValue
// and to decide whether help shows a default, which must not depend on what the
// command line holds.
func (s *singleString) String() string { return s.def }

// repeatedFlag returns the first single-use flag of cmd that was set more than
// once, as "--name", or "".
func repeatedFlag(cmd *cobra.Command) string {
	for _, name := range []string{"base", "config", "cwd", "files", "files-from", "head"} {
		if flag := cmd.Flags().Lookup(name); flag != nil {
			if s, ok := flag.Value.(*singleString); ok && s.sets > 1 {
				return "--" + name
			}
		}
	}
	return ""
}

// registerCommonInputFlags wires the flags that `kyn check` and `kyn explain`
// expose identically (same name, shorthand, default and help text): the
// changed-file input, git refs, config path and working directory.
//
// --format and --fail-on are registered per command, so that each command's
// --help keeps its own accurate wording.
func registerCommonInputFlags(cmd *cobra.Command, opts *options) {
	singleVar(cmd, &opts.ConfigPath, "config", "c", "", "Path to Kyn config file")
	singleVar(cmd, &opts.FilesCSV, "files", "f", "",
		"Comma-separated changed files; a local quick try with no deletion protection")
	singleVar(cmd, &opts.FilesFrom, "files-from", "", "", "Path to changed files list (one per line); use '-' for stdin")
	cmd.Flags().BoolVar(&opts.Stdin, "stdin", false, "Read changed files from stdin (alias for --files-from -)")
	cmd.Flags().BoolVar(&opts.NameStatus, "name-status", false,
		"Read git diff --name-status lines from --files-from or --stdin")
	singleVar(cmd, &opts.Base, "base", "", "", "Git base ref/SHA for diff detection")
	singleVar(cmd, &opts.Head, "head", "", "", "Git head ref/SHA for diff detection")
	cmd.Flags().BoolVar(&opts.StrictInput, "strict-input-mode", false, "Require an explicit single input mode; disable auto git mode")
	singleVar(cmd, &opts.Cwd, "cwd", "", ".", "Working directory")
	cmd.Flags().BoolVar(&opts.Verbose, "verbose", false, "Enable diagnostic output")
}

// givenFlags records which input and path flags were set, whatever their value.
func givenFlags(cmd *cobra.Command) given {
	changed := cmd.Flags().Changed
	return given{
		Files: changed("files"), FilesFrom: changed("files-from"), Base: changed("base"), Head: changed("head"),
		Cwd: changed("cwd"), Config: changed("config"),
	}
}
