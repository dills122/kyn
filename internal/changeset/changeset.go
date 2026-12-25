// Package changeset collects the change set for a v3 run: from git, from a
// --name-status stream, or from plain paths (02-semantics.md §2 and §6).
package changeset

import (
	"fmt"
	"runtime"
	"strconv"
	"unicode"
)

// IsWindows is the one place this package reads the host OS. The CLI passes it
// to every function that takes a windows parameter; tests pass it explicitly.
var IsWindows = runtime.GOOS == "windows"

// Mode says which input produced a Set.
type Mode string

const (
	ModeGit        Mode = "git"
	ModeNameStatus Mode = "name-status"
	ModePaths      Mode = "paths"
)

// Status is how a touched path changed.
type Status string

const (
	Added    Status = "added"
	Modified Status = "modified"
	Renamed  Status = "renamed"
)

// Change is one touched path.
type Change struct {
	Path   string
	Status Status
}

// Set is what changed, what was removed, what was dropped, and which mode
// produced it. All lists are sorted byte-wise.
type Set struct {
	Mode        Mode
	RemovalInfo bool     // false only for ModePaths
	Touched     []Change // sorted by Path; added, modified (incl. T), rename destinations
	Removed     []string // D paths and rename sources; empty for ModePaths
	Dropped     []string // ModePaths sources not on disk (fact 3); filled by the caller
}

// Error is a change-collection failure. Exit is 2 for input the user supplied
// and 3 for what git printed. The engine raises the non-clean-matched-source
// error itself, with exit 3 when Set.Mode == ModeGit and 2 otherwise.
type Error struct {
	Exit   int
	Source string // "--files", "--files-from <path>", "stdin", ...
	Line   int    // 1-based line (or --files item) number; 0 when not line-specific
	Path   string // the offending path, when the error is path-specific
	Msg    string
}

func (e *Error) Error() string {
	if e.Line > 0 {
		return fmt.Sprintf("%s:%d: %s", e.Source, e.Line, e.Msg)
	}
	return e.Msg
}

// display renders a path for a message: as is when every rune is printable,
// otherwise in Go's quoted form, so a name with a newline or a control
// character cannot split the one-line error or reach the terminal raw.
func display(p string) string {
	for _, r := range p {
		if !unicode.IsPrint(r) {
			return strconv.Quote(p)
		}
	}
	return p
}
