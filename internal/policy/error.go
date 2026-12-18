package policy

import (
	"fmt"
	"strings"
)

// Position is a 1-based line and column in the config file.
type Position struct{ Line, Column int }

// Error is a config validation error. The caller maps it to exit code 2.
type Error struct {
	Path  string
	Pos   Position
	Rule  string // "" for document-level errors
	Field string // "" only for the version error and a rule that is not a mapping
	Text  string
}

// Error returns the one-line message:
// invalid config: <path>:<line>:<column>: <detail>.
func (e *Error) Error() string {
	return fmt.Sprintf("invalid config: %s:%d:%d: %s", e.Path, e.Pos.Line, e.Pos.Column, e.Detail())
}

// Detail returns `rule "<id>": <field>: <text>`, leaving out the rule for a
// document-level error, and the field when it is empty or when the text
// already starts with it followed by a space or a colon.
func (e *Error) Detail() string {
	var b strings.Builder
	if e.Rule != "" {
		fmt.Fprintf(&b, "rule %q: ", e.Rule)
	}
	if e.Field != "" && !strings.HasPrefix(e.Text, e.Field+" ") && !strings.HasPrefix(e.Text, e.Field+":") {
		b.WriteString(e.Field)
		b.WriteString(": ")
	}
	b.WriteString(e.Text)
	return b.String()
}
