package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/spf13/cobra"
)

type initOptions struct {
	ConfigPath string
	Cwd        string
	Force      bool
	Preset     string
}

func newInitCommand() *cobra.Command {
	opts := initOptions{}
	cmd := &cobra.Command{
		Use:   "init",
		Short: "Generate a starter Kyn config file",
		Long: strings.TrimSpace(`
Generate a starter Kyn config file.

This command creates a version 3 starter config with clear defaults so teams can
run 'kyn check' quickly and then adapt the rules to their repo.
`),
		Example: dedentExample(`
  # Create default config in current directory
  kyn init

  # Generate an API starter config
  kyn init --preset api

  # Write to explicit path
  kyn init --config .kyn/kyn.config.yaml

  # Overwrite existing config
  kyn init --force
`),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := checkFlagValues(repeatedFlag(cmd), givenFlags(cmd), opts.Cwd, opts.ConfigPath); err != nil {
				return err
			}
			cwd, err := resolveCWD(opts.Cwd)
			if err != nil {
				return usageError("invalid --cwd: %v", err)
			}

			if strings.TrimSpace(opts.Preset) == "" {
				opts.Preset = "web-ui"
			}
			content, err := presetConfig(opts.Preset)
			if err != nil {
				return usageError("%v", err)
			}

			// As findConfig resolves it, so that the next steps read this file.
			configPath := strings.TrimSpace(opts.ConfigPath)
			target := filepath.FromSlash(configPath)
			if !filepath.IsAbs(target) {
				target = filepath.Join(cwd, target)
			}
			target = filepath.Clean(target)

			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return runtimeError("unable to create config directory: %v", err)
			}

			if err := writeConfig(target, content, opts.Force); err != nil {
				if !opts.Force && errors.Is(err, os.ErrExist) {
					return usageError("config already exists at %s (use --force to overwrite)", target)
				}
				return runtimeError("unable to write config: %v", err)
			}

			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Created %s\n", target)
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Next steps (%s):\n", commandShellName())
			commandCWD := quoteCommandArg(cwd)
			commandConfig := quoteCommandArg(configPath)
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "  1. Review %s and adjust its match globs and related paths.\n", commandConfig)
			_, _ = fmt.Fprintf(
				cmd.OutOrStdout(),
				"  2. Preview: kyn check --cwd %s -c %s --dry-run-resolve -f path/to/source-file\n",
				commandCWD,
				commandConfig,
			)
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "  3. Enforce: kyn check --cwd %s -c %s\n", commandCWD, commandConfig)
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "  4. Diagnose: kyn explain --cwd %s -c %s\n", commandCWD, commandConfig)
			return nil
		},
	}
	cmd.SilenceUsage = true

	cmd.Flags().StringVarP(&opts.ConfigPath, "config", "c", "kyn.config.yaml", "Path to write config file")
	cmd.Flags().StringVar(&opts.Cwd, "cwd", ".", "Working directory")
	cmd.Flags().BoolVar(&opts.Force, "force", false, "Overwrite config file if it already exists")
	cmd.Flags().StringVar(&opts.Preset, "preset", "web-ui", "Starter preset template: web-ui|api|proto|iac")
	makeSingleUse(cmd)

	return cmd
}

// writeConfig writes content to target. Without force it creates the file and
// refuses any existing entry, a dangling link included. A file that force
// overwrites keeps its mode.
func writeConfig(target string, content []byte, force bool) error {
	flags := os.O_WRONLY | os.O_CREATE | os.O_EXCL
	if force {
		flags = os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	}
	f, err := os.OpenFile(target, flags, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(content)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return err
}

func quoteCommandArg(value string) string {
	if value != "" && strings.IndexFunc(value, func(r rune) bool {
		return !strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_+=:,./-", r)
	}) == -1 {
		return value
	}
	if runtime.GOOS == "windows" {
		return `'` + strings.ReplaceAll(value, `'`, `''`) + `'`
	}
	return `'` + strings.ReplaceAll(value, `'`, `'"'"'`) + `'`
}

func commandShellName() string {
	if runtime.GOOS == "windows" {
		return "PowerShell"
	}
	return "POSIX shell"
}
