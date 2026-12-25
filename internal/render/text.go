package render

import (
	"bufio"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/dills122/kyn/internal/changeset"
	"github.com/dills122/kyn/internal/engine"
	"github.com/dills122/kyn/internal/policy"
)

// indent is the column where a block's values start: two spaces and a
// ten-character label (Decision 6).
const indent = "            "

// textWriter buffers text output and keeps the first write error.
type textWriter struct {
	b   *bufio.Writer
	err error
}

func newTextWriter(w io.Writer) *textWriter { return &textWriter{b: bufio.NewWriter(w)} }

// line writes one formatted line and its newline, unless a write has failed.
func (t *textWriter) line(format string, args ...any) {
	if t.err != nil {
		return
	}
	if _, err := fmt.Fprintf(t.b, format+"\n", args...); err != nil {
		t.err = err
	}
}

// field writes a block field: the label padded to the value column, then
// the first value, then each further value on its own line at that column.
// A label that fills the column (ChangeType:) is followed by one space. An
// empty value is written without the padding, so no line ends in blanks: an
// empty first value leaves the bare label, an empty further value an empty
// line.
func (t *textWriter) field(label string, values ...string) {
	head := fmt.Sprintf("  %-10s", label+":")
	if len(label)+1 >= 10 {
		head = "  " + label + ": "
	}
	for i, v := range values {
		switch {
		case v == "" && i == 0:
			t.line("%s", strings.TrimRight(head, " "))
		case v == "":
			t.line("")
		case i == 0:
			t.line("%s%s", head, v)
		default:
			t.line("%s%s", indent, v)
		}
	}
}

// flush writes out the buffer and returns the first error.
func (t *textWriter) flush() error {
	if t.err != nil {
		return t.err
	}
	return t.b.Flush()
}

// CheckText writes `check --format text` (03 §8). It lists the fail results,
// or with showPasses every result.
func CheckText(w io.Writer, r *engine.Run, showPasses bool) error {
	t := newTextWriter(w)
	t.line("%s", r.HeadlineText)
	for i := range r.Results {
		res := &r.Results[i]
		if !showPasses && res.Status != engine.StatusFail {
			continue
		}
		t.block(res, false)
	}
	t.checkTail(r)
	return t.flush()
}

// CheckTextSummary writes `check --summary-only --format text`: CheckText
// without its Instance: blocks.
func CheckTextSummary(w io.Writer, r *engine.Run) error {
	t := newTextWriter(w)
	t.line("%s", r.HeadlineText)
	t.checkTail(r)
	return t.flush()
}

// ExplainText writes `explain --format text` (03 §8): the headline, every
// result's block with its trace, then the tail. There is no counts line.
// explain calls engine.Evaluate with FailOnEmpty false, and its exit is
// always 0 (Decision 7).
func ExplainText(w io.Writer, r *engine.Run) error {
	t := newTextWriter(w)
	t.line("%s", r.HeadlineText)
	for i := range r.Results {
		t.block(&r.Results[i], true)
	}
	aside := make([]string, 0, len(r.SetAside))
	for _, a := range r.SetAside {
		aside = append(aside, a.RuleID+" "+engine.Display(a.Path)+" has the shape of "+engine.Display(a.Template)+", so it is not a source")
	}
	t.tail(aside, "; ", r)
	return t.flush()
}

// PreviewText writes `--dry-run-resolve --format text` (03 §8, §9). verbose
// adds the changed, removed and dropped file lists.
func PreviewText(w io.Writer, p *engine.Preview, verbose bool) error {
	t := newTextWriter(w)
	t.line("%s", inputLine(p.Mode, p.RemovalInfo))
	t.line("Changed: %d; removed: %d; dropped: %d", len(p.ChangedFiles), len(p.RemovedFiles), len(p.DroppedFiles))
	if verbose {
		t.list("Changed files", displayAll(p.ChangedFiles), ", ")
		t.list("Removed files", displayAll(p.RemovedFiles), ", ")
		t.list("Dropped files", displayAll(p.DroppedFiles), ", ")
	}
	for _, rp := range p.Rules {
		t.line("%s: %d", rp.RuleID, len(rp.Instances))
		for _, in := range rp.Instances {
			sources := strings.Join(displaySources(in.Sources), ", ")
			if in.Related == "" {
				t.line("  %s: %s", engine.Display(in.Name), sources)
				continue
			}
			t.line("  %s: %s -> %s (%s)", engine.Display(in.Name), sources, engine.Display(in.Related), in.State)
		}
		if len(rp.SetAside) > 0 {
			t.line("  set aside: %s", strings.Join(displayAll(rp.SetAside), ", "))
		}
	}
	return t.flush()
}

// block writes one Instance: block and the blank line after it. With
// explain it writes the trace lines and Why:, and no Expected:.
func (t *textWriter) block(res *engine.Result, explain bool) {
	ruleID, severity := "", ""
	if res.Rule != nil {
		ruleID, severity = res.Rule.ID, string(res.Rule.Severity)
	}
	t.line("Instance: %s %s", ruleID, engine.Display(res.Name))
	t.field("Status", fmt.Sprintf("%s (severity: %s)", res.Status, severity))
	t.field("Source", displaySources(res.Sources)...)
	if res.Related != "" {
		t.field("Related", fmt.Sprintf("%s (%s)", engine.Display(res.Related), res.State))
	}
	if explain {
		t.trace(res)
	} else if res.Status == engine.StatusFail && res.Rule != nil {
		t.field("Expected", expected(res.Rule.Expect))
	}
	if res.Status == engine.StatusFail || res.Status == engine.StatusSkipped {
		t.field("Reason", res.Reason.Text())
	}
	if lines := authoredLines(res.Message); len(lines) > 0 {
		t.field("Message", lines...)
	}
	if len(res.Flags) > 0 {
		t.field("Flags", strings.Join(displayAll(res.Flags), ", ")) // Ruling R12
	}
	if explain && res.Rule != nil {
		t.field("Why", authoredLines(res.Rule.Why)...)
	}
	t.line("")
}

// trace writes the ChangeType:, SkipIf: and Expect: lines (Decision 6).
func (t *textWriter) trace(res *engine.Result) {
	if ct := res.Trace.ChangeType; ct != nil {
		values := make([]string, 0, len(ct.Value))
		for _, v := range ct.Value {
			values = append(values, string(v))
		}
		matched := "not matched"
		if ct.Matched {
			matched = "matched"
		}
		t.field("ChangeType", fmt.Sprintf("%s: %s (%s)", strings.Join(values, ", "), matched, sourceStatuses(res.Sources)))
	}
	if s := res.Trace.SkipIf; s != nil {
		verdict := "applies"
		if s.Skipped {
			verdict = "skipped"
		}
		t.field("SkipIf", fmt.Sprintf("%s: %s (%s)", s.Value, verdict, stateText(s.State)))
	}
	expect := make([]string, 0, len(res.Trace.Expect))
	for _, e := range res.Trace.Expect {
		if e.Passed {
			expect = append(expect, string(e.Value)+": pass")
			continue
		}
		expect = append(expect, fmt.Sprintf("%s: fail (%s)", e.Value, e.Cause.Text()))
	}
	t.field("Expect", expect...)
}

// checkTail writes what follows check's blocks: the counts line, then the
// tail.
func (t *textWriter) checkTail(r *engine.Run) {
	s := r.Summary
	t.line("Instances: %d evaluated, %d passed, %d failed, %d info; Skipped: %d", s.Evaluated, s.Passed, s.Failed, s.Info, s.Skipped)
	aside := make([]string, 0, len(r.SetAside))
	for _, a := range r.SetAside {
		aside = append(aside, a.RuleID+" "+engine.Display(a.Path))
	}
	t.tail(aside, ", ", r)
}

// tail writes the Set aside:, Without instances: and Flags: lines, each
// only when non-empty, then the Input: line.
func (t *textWriter) tail(aside []string, asideSep string, r *engine.Run) {
	t.list("Set aside", aside, asideSep)
	t.list("Without instances", r.RulesWithoutInstances, ", ")
	t.list("Flags", displayAll(r.Flags), ", ") // Ruling R12
	t.line("%s", inputLine(r.Mode, r.RemovalInfo))
}

// list writes "<label>: <entries joined by sep>" when entries is non-empty.
// Path entries must already have gone through engine.Display.
func (t *textWriter) list(label string, entries []string, sep string) {
	if len(entries) == 0 {
		return
	}
	t.line("%s: %s", label, strings.Join(entries, sep))
}

// inputLine is the Input: line for a change set's mode.
func inputLine(mode changeset.Mode, removalInfo bool) string {
	if removalInfo {
		return "Input: " + string(mode) + " (removal information: yes)"
	}
	return "Input: " + string(mode) + " (no removal information)"
}

// expected is the Expected: value: one value bare, several as a flow list.
func expected(values []policy.Assertion) string {
	if len(values) == 1 {
		return string(values[0])
	}
	s := make([]string, 0, len(values))
	for _, v := range values {
		s = append(s, string(v))
	}
	return "[" + strings.Join(s, ", ") + "]"
}

// sourceStatuses is "source <status>" when every source has the same
// status, else "sources <s1>, <s2>" with the distinct statuses sorted.
func sourceStatuses(sources []changeset.Change) string {
	seen := map[string]bool{}
	var statuses []string
	for _, s := range sources {
		if !seen[string(s.Status)] {
			seen[string(s.Status)] = true
			statuses = append(statuses, string(s.Status))
		}
	}
	sort.Strings(statuses)
	if len(statuses) == 1 {
		return "source " + statuses[0]
	}
	return "sources " + strings.Join(statuses, ", ")
}

// stateText describes a related state for the SkipIf: line.
func stateText(s engine.State) string {
	if s == engine.StateExists {
		return "related exists"
	}
	return "related is " + string(s)
}

// authoredLines splits an authored message or why into the lines of its
// field (Ruling R10): trailing newlines trimmed, one entry per remaining
// line, and a line holding any non-printable rune written through
// strconv.Quote. It returns nil when nothing is left to print.
func authoredLines(s string) []string {
	s = strings.TrimRight(s, "\n")
	if s == "" {
		return nil
	}
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		for _, r := range l {
			if !unicode.IsPrint(r) {
				lines[i] = strconv.Quote(l)
				break
			}
		}
	}
	return lines
}

// displaySources lists the sources' paths through engine.Display.
func displaySources(cs []changeset.Change) []string {
	out := make([]string, 0, len(cs))
	for _, c := range cs {
		out = append(out, engine.Display(c.Path))
	}
	return out
}

// displayAll passes every path, or flag, through engine.Display.
func displayAll(ps []string) []string {
	out := make([]string, 0, len(ps))
	for _, p := range ps {
		out = append(out, engine.Display(p))
	}
	return out
}
