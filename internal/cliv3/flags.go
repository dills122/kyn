package cliv3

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

// registerCommonInputFlags wires the flags that `kyn check` and `kyn explain`
// expose identically (same name, shorthand, default and help text): the
// changed-file input, git refs, config path and working directory.
//
// --format and --fail-on are registered per command, so that each command's
// --help keeps its own accurate wording.
func registerCommonInputFlags(cmd *cobra.Command, opts *options) {
	cmd.Flags().StringVarP(&opts.ConfigPath, "config", "c", "", "Path to Kyn config file")
	cmd.Flags().StringVarP(&opts.FilesCSV, "files", "f", "",
		"Comma-separated changed files; a local quick try with no deletion protection")
	cmd.Flags().StringVar(&opts.FilesFrom, "files-from", "", "Path to changed files list (one per line); use '-' for stdin")
	cmd.Flags().BoolVar(&opts.Stdin, "stdin", false, "Read changed files from stdin (alias for --files-from -)")
	cmd.Flags().BoolVar(&opts.NameStatus, "name-status", false,
		"Read git diff --name-status lines from --files-from or --stdin")
	cmd.Flags().StringVar(&opts.Base, "base", "", "Git base ref/SHA for diff detection")
	cmd.Flags().StringVar(&opts.Head, "head", "", "Git head ref/SHA for diff detection")
	cmd.Flags().BoolVar(&opts.StrictInput, "strict-input-mode", false, "Require an explicit single input mode; disable auto git mode")
	cmd.Flags().StringVar(&opts.Cwd, "cwd", ".", "Working directory")
	cmd.Flags().BoolVar(&opts.Verbose, "verbose", false, "Enable diagnostic output")
}

// givenFlags records which input flags were set, whatever their value.
func givenFlags(cmd *cobra.Command) given {
	changed := cmd.Flags().Changed
	return given{Files: changed("files"), FilesFrom: changed("files-from"), Base: changed("base"), Head: changed("head")}
}
