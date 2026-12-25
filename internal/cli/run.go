package cli

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/dills122/kyn/internal/changeset"
	"github.com/dills122/kyn/internal/engine"
	"github.com/dills122/kyn/internal/policy"
)

// prepared is a run that has been resolved and is ready to evaluate or preview.
type prepared struct {
	ConfigPath string // displayed
	Auto       bool
	Policy     *policy.Policy
	Resolution *engine.Resolution
	Options    engine.Options
}

// prepare turns the options of command into a resolved run. The order of the
// checks is fixed: options, --cwd, config, input mode, change set, resolution.
// The config comes before git detection, so that a v2 config always gets the
// version message. The error is a codedError, or a *policy.Error,
// *changeset.Error or *engine.Error for engine.ExitCode.
func prepare(o options, command string, stdin io.Reader) (*prepared, error) {
	mode, err := o.validate(command)
	if err != nil {
		return nil, err
	}
	cwd, err := resolveCWD(o.Cwd)
	if err != nil {
		return nil, usageError("invalid --cwd: %v", osCause(err))
	}
	pol, shown, err := loadPolicy(cwd, o.ConfigPath)
	if err != nil {
		return nil, err
	}

	auto := mode == inputAuto
	if auto {
		if err := requireRepository(cwd, command); err != nil {
			return nil, err
		}
		mode = inputGit
		o.Base = envRef("KYN_BASE_REF", "origin/main")
		o.Head = envRef("KYN_HEAD_REF", "HEAD")
	}
	set, err := collect(o, mode, cwd, stdin)
	if err != nil {
		return nil, err
	}

	opt := engine.Options{
		Cwd:         cwd,
		FailOn:      policy.Severity(o.FailOn),
		FailOnEmpty: o.FailOnEmpty && command != "explain",
	}
	resolution, err := engine.Resolve(pol, set, opt)
	if err != nil {
		return nil, err
	}
	return &prepared{ConfigPath: shown, Auto: auto, Policy: pol, Resolution: resolution, Options: opt}, nil
}

// requireRepository allows automatic git mode only inside a git worktree.
func requireRepository(cwd, command string) error {
	isRepo, err := changeset.IsGitRepository(cwd)
	if err != nil {
		return err
	}
	if !isRepo {
		return usageError("invalid options: auto input mode unavailable: no explicit mode provided and --cwd is not a git repository.\n"+
			"Choose one: --files | --files-from | --stdin | --base+--head.\n"+
			"Try: kyn %s --stdin --name-status", command)
	}
	return nil
}

func envRef(name, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(name)); v != "" {
		return v
	}
	return fallback
}

// collect reads the change set of a selected input mode.
func collect(o options, mode inputMode, cwd string, stdin io.Reader) (changeset.Set, error) {
	in := changeset.Input{Cwd: cwd, NameStatus: o.NameStatus, Windows: changeset.IsWindows}
	switch mode {
	case inputGit:
		return changeset.FromGit(cwd, o.Base, o.Head)
	case inputFiles:
		in.Source, in.Files = "--files", o.FilesCSV
		if in.Files == "" {
			// FromSupplied takes "" for an unused --files.
			in.Stream = strings.NewReader("")
		}
	case inputStream:
		in.Source, in.Stream = "stdin", errnoReader{stdin}
		if !o.Stdin && o.FilesFrom != "-" {
			path := o.FilesFrom
			if !filepath.IsAbs(path) {
				path = filepath.Join(cwd, path)
			}
			f, err := os.Open(path)
			if err != nil {
				return changeset.Set{}, usageError("cannot open --files-from %s: %v", o.FilesFrom, osCause(err))
			}
			defer func() { _ = f.Close() }()
			in.Source, in.Stream = "--files-from "+o.FilesFrom, errnoReader{f}
		}
	}
	return changeset.FromSupplied(in)
}

// errnoReader keeps paths out of read errors. io.EOF passes through unchanged.
type errnoReader struct{ r io.Reader }

func (e errnoReader) Read(p []byte) (int, error) {
	n, err := e.r.Read(p)
	return n, osCause(err)
}

// verbose writes the --verbose diagnostic line.
func (p *prepared) verbose(w io.Writer) {
	set := p.Resolution.Set
	_, _ = fmt.Fprintf(
		w,
		"config=%s rules=%d changed=%d removed=%d dropped=%d instances=%d inputMode=%s autoMode=%t\n",
		p.ConfigPath,
		len(p.Policy.Rules),
		len(set.Touched),
		len(set.Removed),
		len(set.Dropped),
		len(p.Resolution.Instances),
		set.Mode,
		p.Auto,
	)
}

// writeOutput buffers what render writes and writes it to w once, so a failed
// render leaves w untouched and a failed write is exit 3.
func writeOutput(w io.Writer, render func(io.Writer) error) error {
	var buf bytes.Buffer
	err := render(&buf)
	if err == nil {
		_, err = buf.WriteTo(w)
	}
	if err != nil {
		return runtimeError("cannot write output: %v", osCause(err))
	}
	return nil
}
