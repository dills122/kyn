package changeset

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/dills122/kyn/internal/glob"
)

var driveRe = regexp.MustCompile(`^[A-Za-z]:`)

// entry is one parsed supplied line. status is 'A', 'M', 'D', 'T' or 'R'; plain
// paths are 'M' (every listed path is modified, 02 §6 fact 1). paths holds the
// path, or [old, new] for a rename. score is the rename score, or -1 when the
// status has none.
type entry struct {
	status byte
	score  int
	paths  []string
	line   int
}

func supplied(src string, line int, p, msg string) *Error {
	return &Error{Exit: 2, Source: src, Line: line, Path: p, Msg: msg}
}

// splitFiles is step 1 for --files: it splits on commas, rejects an item with a
// leading or trailing blank, and ignores blank items (a trailing comma). Error
// Line is the 1-based position of the item among all comma-separated items.
func splitFiles(csv string) ([]string, *Error) {
	items, _, err := splitFilesIndexed(csv)
	return items, err
}

// splitFilesIndexed is splitFiles that also returns each kept item's original
// 1-based position in the comma list.
func splitFilesIndexed(csv string) ([]string, []int, *Error) {
	var out []string
	var idx []int
	for i, item := range strings.Split(csv, ",") {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			continue
		}
		if trimmed != item {
			return nil, nil, supplied("--files", i+1, item, fmt.Sprintf(
				"--files item %q has leading or trailing whitespace; did you mean %q? (a real name with an edge blank goes through --files-from)",
				item, trimmed))
		}
		out = append(out, item)
		idx = append(idx, i+1)
	}
	return out, idx, nil
}

func quotedForm(src string, n int, p string) *Error {
	return supplied(src, n, p, fmt.Sprintf(
		"%q is git's quoted form; use git mode, or git -c core.quotePath=false (a name containing a quote, tab, newline or backslash needs git mode)", p))
}

const notStatusLine = "line is not a status line (expected A, M, D, T or R<score> and TAB-separated paths); remove --name-status to read plain paths"

// parseLine is steps 1 and 2. The bool is false for an ignored blank line.
func parseLine(line string, nameStatus bool, src string, n int) (entry, bool, *Error) {
	line = strings.TrimSuffix(line, "\r")
	if strings.TrimSpace(line) == "" {
		return entry{}, false, nil
	}
	if strings.HasPrefix(line, "\ufeff") {
		return entry{}, false, supplied(src, n, "", "line starts with a byte order mark (U+FEFF); save the list without one")
	}
	if strings.HasPrefix(line, `"`) {
		return entry{}, false, quotedForm(src, n, line)
	}
	if !nameStatus {
		if strings.Contains(line, "\t") {
			return entry{}, false, supplied(src, n, "", "line contains a TAB; pass --name-status to read git status lines")
		}
		return entry{status: 'M', score: -1, paths: []string{line}, line: n}, true, nil
	}

	fields := strings.Split(line, "\t")
	if len(fields) < 2 {
		return entry{}, false, supplied(src, n, "", notStatusLine)
	}
	st := fields[0]
	e := entry{score: -1, line: n}
	want := 2
	switch {
	case st == "A" || st == "M" || st == "D" || st == "T":
		e.status = st[0]
	case st == "R" || (strings.HasPrefix(st, "R") && !isDigits(st[1:])):
		return entry{}, false, supplied(src, n, "", notStatusLine)
	case strings.HasPrefix(st, "R"):
		digits := strings.TrimLeft(st[1:], "0")
		score := 0
		if len(digits) > 3 {
			score = 101
		} else if digits != "" {
			score, _ = strconv.Atoi(digits)
		}
		if score > 100 {
			return entry{}, false, supplied(src, n, "", fmt.Sprintf("rename score %s is above 100", digits))
		}
		e.status, e.score, want = 'R', score, 3
	case strings.HasPrefix(st, "C"):
		return entry{}, false, supplied(src, n, "", fmt.Sprintf("status %q (copy) is not supported; kyn never asks git for copies", st))
	case st == "U":
		return entry{}, false, supplied(src, n, "", `status "U" (unmerged): resolve the merge first`)
	default:
		return entry{}, false, supplied(src, n, "", fmt.Sprintf("unknown status %q", st))
	}
	if len(fields) != want {
		return entry{}, false, supplied(src, n, "", notStatusLine)
	}
	for _, p := range fields[1:] {
		if strings.HasPrefix(p, `"`) {
			return entry{}, false, quotedForm(src, n, p)
		}
	}
	e.paths = fields[1:]
	for _, p := range e.paths {
		if p == "" {
			return entry{}, false, supplied(src, n, "", "a path field is empty")
		}
	}
	return e, true, nil
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// repair is step 3.
func repair(e entry, windows bool) entry {
	paths := make([]string, len(e.paths))
	for i, p := range e.paths {
		paths[i] = glob.RepairSupplied(p, windows)
	}
	e.paths = paths
	return e
}

// structure is step 4, for every path including D paths and rename sources.
// The suggested spelling is computed on slash forms with plain string
// operations, so the result is the same on every OS.
func structure(e entry, cwd string, windows bool, src string) *Error {
	for _, p := range e.paths {
		why := glob.WhyNotStructural(p, windows)
		if why == "" {
			continue
		}
		msg := display(p) + ": " + why
		if s := suggest(p, cwd, windows); s != "" {
			msg += fmt.Sprintf("; did you mean %q?", s)
		}
		return supplied(src, e.line, p, msg)
	}
	return nil
}

// suggest returns the cleaned spelling of p relative to cwd, or "" when p
// cannot be cleaned to a path inside cwd.
func suggest(p, cwd string, windows bool) string {
	if p == "" {
		return ""
	}
	base := strings.TrimSuffix(filepath.ToSlash(cwd), "/")
	var c string
	isAbs := strings.HasPrefix(p, "/") || (windows && driveRe.MatchString(p))
	if !isAbs {
		c = path.Clean(p)
		if c == "." || c == ".." || strings.HasPrefix(c, "../") {
			return ""
		}
		return c
	}
	switch {
	case strings.HasPrefix(p, "/"):
		c = path.Clean(p)
	case windows && driveRe.MatchString(p):
		if len(p) < 3 || p[2] != '/' {
			return "" // drive-relative: no spelling to offer
		}
		c = path.Clean(p)
	default:
		c = path.Clean(base + "/" + p)
	}
	if !strings.HasPrefix(c, base+"/") {
		return ""
	}
	return strings.TrimPrefix(c, base+"/")
}

// consistent is step 5.
func consistent(es []entry, src string) *Error {
	type seen struct {
		sig  string
		line int
	}
	byPath := map[string]seen{}
	for _, e := range es {
		if e.status == 'R' && len(e.paths) == 2 && e.paths[0] == e.paths[1] {
			return supplied(src, e.line, e.paths[0], fmt.Sprintf("%s is renamed to itself", display(e.paths[0])))
		}
		sig := fmt.Sprintf("%c\x00%d\x00%s", e.status, e.score, strings.Join(e.paths, "\x00"))
		for _, p := range e.paths {
			prev, ok := byPath[p]
			if !ok {
				byPath[p] = seen{sig, e.line}
				continue
			}
			if prev.sig != sig {
				return supplied(src, e.line, p, fmt.Sprintf(
					"%s appears on more than one line with different statuses (lines %d and %d)", display(p), prev.line, e.line))
			}
		}
	}
	return nil
}

// typos is step 6. It checks A, M, T and R-destination paths and plain paths
// (status 'M'); removed paths are exempt. A path that is not clean but is on
// disk (lstat, so a dangling symlink counts) passes.
func typos(es []entry, cwd, src string) *Error {
	for _, e := range es {
		var p string
		switch e.status {
		case 'A', 'M', 'T':
			p = e.paths[0]
		case 'R':
			p = e.paths[1]
		default:
			continue
		}
		why := glob.WhyNotClean(p)
		if why == "" {
			continue
		}
		if _, err := os.Lstat(filepath.Join(cwd, filepath.FromSlash(p))); err == nil {
			continue
		}
		msg := fmt.Sprintf("%s is not a clean path (%s) and is not on disk", display(p), why)
		if s := likelySpelling(p); s != "" {
			msg += fmt.Sprintf("; did you mean %q?", s)
		}
		return supplied(src, e.line, p, msg)
	}
	return nil
}

// likelySpelling is glob.LikelySpelling made clean when it can be: a doubled
// separator ("x\\y" gives "x//y") is collapsed. It returns "" when no clean
// spelling exists, so a typo error never suggests a path it would reject.
func likelySpelling(p string) string {
	s := glob.LikelySpelling(p)
	if glob.WhyNotClean(s) != "" {
		s = path.Clean(s)
	}
	if glob.WhyNotClean(s) != "" {
		return ""
	}
	return s
}
