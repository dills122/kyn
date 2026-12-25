package cli

import (
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/dills122/kyn/internal/engine"
	"github.com/dills122/kyn/internal/render"
)

func newExplainCommand() *cobra.Command {
	opts := options{}
	cmd := &cobra.Command{
		Use:   "explain",
		Short: "Show why each rule passed, failed or was skipped",
		Long: strings.TrimSpace(`
Show why each rule passed, failed or was skipped.

explain is a diagnosis, not a gate: it exits 0 whatever the results. Errors in
options, config or input exit 2, and git or runtime errors exit 3, as in
'kyn check'.

Input behavior matches 'kyn check':
  - explicit mode: --files | --files-from | --stdin | --base + --head
  - auto mode: if none is selected and --cwd is in a git repository, use
    origin/main...HEAD; override the refs with env vars KYN_BASE_REF and
    KYN_HEAD_REF
`),
		Example: dedentExample(`
  # Explain the current Git change set
  kyn explain

  # Explain the diff between two git refs
  kyn explain --base origin/main --head HEAD

  # The same results as JSON
  kyn explain -o json
`),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			opts.Given, opts.Repeated = givenFlags(cmd), repeatedFlag(cmd)
			p, err := prepare(opts, "explain", cmd.InOrStdin())
			if err != nil {
				return err
			}
			if opts.Verbose {
				p.verbose(cmd.ErrOrStderr())
			}

			result := engine.Evaluate(p.Resolution, p.Options)
			return emit(cmd.OutOrStdout(), ExitOK, func(w io.Writer) error {
				if opts.Format == "json" {
					return render.ExplainJSON(w, result)
				}
				return render.ExplainText(w, result)
			})
		},
	}
	cmd.SilenceUsage = true

	registerCommonInputFlags(cmd, &opts)
	cmd.Flags().StringVarP(&opts.Format, "format", "o", "text", "Output format: text|json")
	cmd.Flags().StringVar(&opts.FailOn, "fail-on", "error", "Severity threshold for the text headline: error|warn")
	makeSingleUse(cmd)

	return cmd
}
