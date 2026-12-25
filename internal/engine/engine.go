// Package engine turns a v3 policy and a change set into instances and
// results. See docs/design/v3/02-semantics.md and 03-instances-and-reports.md.
package engine

import (
	"errors"
	"strconv"
	"unicode"
	"unicode/utf8"

	"github.com/dills122/kyn/internal/changeset"
	"github.com/dills122/kyn/internal/policy"
)

// State is what the working tree and the change set say about a path.
type State string

const (
	StateExists  State = "exists"
	StateRemoved State = "removed"
	StateMissing State = "missing"
)

// Options configures a run.
type Options struct {
	Cwd         string                         // absolute
	Exists      func(rel string) (bool, error) // nil means Lstat(Cwd), naming a plain-mode source as a source path (R18)
	FailOn      policy.Severity                // "error" (also the zero value) or "warn"
	FailOnEmpty bool
}

// Error is an engine failure that carries its exit code.
type Error struct {
	Exit int
	Msg  string
}

func (e *Error) Error() string { return e.Msg }

// ExitCode maps an engine-path error to its exit code: nil gives 0,
// *policy.Error 2, *changeset.Error its Exit, *Error its Exit, and anything
// else 3.
func ExitCode(err error) int {
	var (
		policyErr    *policy.Error
		changesetErr *changeset.Error
		engineErr    *Error
	)
	switch {
	case err == nil:
		return 0
	case errors.As(err, &policyErr):
		return 2
	case errors.As(err, &changesetErr):
		return changesetErr.Exit
	case errors.As(err, &engineErr):
		return engineErr.Exit
	}
	return 3
}

// Display renders a path for a text report: p unchanged when it is valid
// UTF-8 and every rune is unicode.IsPrint, else strconv.Quote(p). Invalid
// UTF-8 can reach set-aside and changed paths in git mode (Ruling R17). It is
// the rule changeset uses for its messages, plus that UTF-8 check.
func Display(p string) string {
	if !utf8.ValidString(p) {
		return strconv.Quote(p)
	}
	for _, r := range p {
		if !unicode.IsPrint(r) {
			return strconv.Quote(p)
		}
	}
	return p
}
