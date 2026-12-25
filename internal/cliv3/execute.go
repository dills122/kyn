package cliv3

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/dills122/kyn/internal/changeset"
	"github.com/dills122/kyn/internal/engine"
	"github.com/dills122/kyn/internal/policy"
)

// Execute is the entrypoint for the kyn CLI binary.
func Execute() int {
	return run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
}

// run runs one command line, the arguments after the binary name, and returns
// its exit code.
func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	root := newRootCommand()
	// Never nil: cobra reads os.Args when it is.
	root.SetArgs(append([]string{}, args...))
	root.SetIn(stdin)
	root.SetOut(stdout)
	root.SetErr(stderr)

	err := root.Execute()
	if err == nil {
		return ExitOK
	}
	code, msg := exitFor(err)
	if msg != "" {
		_, _ = fmt.Fprintln(stderr, msg)
	}
	return code
}

// exitFor maps the error of a command to its exit code and message.
func exitFor(err error) (int, string) {
	var (
		coded        codedError
		policyErr    *policy.Error
		changesetErr *changeset.Error
		engineErr    *engine.Error
	)
	switch {
	case errors.As(err, &coded):
		return coded.code, coded.msg
	case errors.As(err, &policyErr), errors.As(err, &changesetErr), errors.As(err, &engineErr):
		return engine.ExitCode(err), err.Error()
	}
	// Anything else is cobra's: an unknown command or flag, or a bad argument.
	return ExitUsage, err.Error()
}

// emit writes one rendering and turns a non-zero exit into its error. A write
// failure replaces the exit.
func emit(w io.Writer, exit int, render func(io.Writer) error) error {
	if err := writeOutput(w, render); err != nil {
		return err
	}
	if exit != ExitOK {
		return codedError{code: exit}
	}
	return nil
}

func newRootCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "kyn",
		Short: "Evaluate changed files against related-file rules in CI",
		Long: strings.TrimSpace(`
Kyn enforces change contracts between source files and related stories, tests,
documentation, generated artifacts, and configuration.

Start with 'kyn init', preview path resolution with 'kyn check --dry-run-resolve',
then use 'kyn check' as the policy gate. Use 'kyn explain' to investigate why a
rule applied, passed, failed, or skipped.
`),
		Example: dedentExample(`
  # Generate a starter config
  kyn init --preset web-ui

  # Preview one changed file while tuning the config
  kyn check --dry-run-resolve -f src/components/Button.component.ts

  # Check the current Git change set
  kyn check

  # Diagnose rule decisions without using explain as a policy gate
  kyn explain
`),
		Version: versionString(),
	}
	cmd.SilenceUsage = true
	cmd.SilenceErrors = true
	cmd.SetVersionTemplate("{{.Version}}\n")

	cmd.AddCommand(newCheckCommand())
	cmd.AddCommand(newExplainCommand())
	cmd.AddCommand(newInitCommand())
	cmd.AddCommand(newVersionCommand())
	return cmd
}
