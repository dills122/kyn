package cli

import (
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/dills122/kyn/internal/engine"
	"github.com/dills122/kyn/internal/render"
)

func newCheckCommand() *cobra.Command {
	opts := options{}
	cmd := &cobra.Command{
		Use:   "check",
		Short: "Evaluate changed files against the configured rules",
		Long: strings.TrimSpace(`
Evaluate changed files against the configured rules.

Input, at most one of:
  --base and --head        the git diff between two refs
  --stdin or --files-from  one path per line, or with --name-status the lines
                           of git diff --name-status
  --files                  a comma-separated list, for a local quick try

Plain path lists carry no removal information, so they give no deletion
protection. Enforce in CI with git refs or the --name-status form.

Auto mode (default unless --strict-input-mode):
  - If no input is selected and --cwd is in a git repository, Kyn uses git diff
    with default refs: base=origin/main, head=HEAD.
  - Override the defaults with env vars KYN_BASE_REF and KYN_HEAD_REF.

Exit codes:
  0  success
  1  a rule failed, or nothing matched under --fail-on-empty
  2  usage, config or input error
  3  git or runtime error
`),
		Example: dedentExample(`
  # CI: the diff between two git refs
  kyn check --base origin/main --head HEAD

  # CI: piped status lines, where git runs apart from Kyn
  set -eo pipefail
  git -c core.quotePath=false diff --relative --name-status -M origin/main...HEAD |
    kyn check --stdin --name-status

  # Local quick try, with no deletion protection
  kyn check -f src/components/Button.component.ts

  # Preview which rules and related paths a change resolves to
  kyn check --dry-run-resolve
`),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			opts.Given, opts.Repeated = givenFlags(cmd), repeatedFlag(cmd)
			p, err := prepare(opts, "check", cmd.InOrStdin())
			if err != nil {
				return err
			}
			if opts.Verbose {
				p.verbose(cmd.ErrOrStderr())
			}

			if opts.DryRun {
				preview := engine.NewPreview(p.Resolution, p.Options)
				return emit(cmd.OutOrStdout(), preview.Exit, func(w io.Writer) error {
					if opts.Format == "json" {
						return render.PreviewJSON(w, preview)
					}
					return render.PreviewText(w, preview, opts.Verbose)
				})
			}

			result := engine.Evaluate(p.Resolution, p.Options)
			return emit(cmd.OutOrStdout(), result.Exit, func(w io.Writer) error {
				return renderCheck(w, result, p.ConfigPath, opts)
			})
		},
	}
	cmd.SilenceUsage = true

	registerCommonInputFlags(cmd, &opts)
	cmd.Flags().StringVarP(&opts.Format, "format", "o", "text", "Output format: text|json|sarif|rdjson|checkstyle")
	cmd.Flags().StringVar(&opts.FailOn, "fail-on", "error", "Minimum severity that fails command: error|warn")
	cmd.Flags().BoolVar(&opts.FailOnEmpty, "fail-on-empty", false, "Fail if no rule matches a changed file")
	cmd.Flags().BoolVar(&opts.SummaryOnly, "summary-only", false, "Print only aggregate results")
	cmd.Flags().BoolVar(&opts.DryRun, "dry-run-resolve", false, "Resolve rules and related paths only; evaluate nothing")
	cmd.Flags().BoolVar(&opts.ShowPasses, "show-passes", false, "Include passed, info and skipped results in text output")
	makeSingleUse(cmd)

	return cmd
}

// renderCheck writes result in the selected format. configPath is the displayed
// config path, which Checkstyle names.
func renderCheck(w io.Writer, result *engine.Run, configPath string, opts options) error {
	switch opts.Format {
	case "json":
		return render.CheckJSON(w, result, opts.SummaryOnly)
	case "sarif":
		return render.SARIF(w, result)
	case "rdjson":
		return render.RDJSON(w, result)
	case "checkstyle":
		return render.Checkstyle(w, result, configPath)
	}
	if opts.SummaryOnly {
		return render.CheckTextSummary(w, result)
	}
	return render.CheckText(w, result, opts.ShowPasses)
}
