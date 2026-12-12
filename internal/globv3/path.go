package globv3

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

var driveRe = regexp.MustCompile(`^[A-Za-z]:`)

// WhyNotStructural returns why p cannot name a file under --cwd at all, or ""
// when it can: an empty path, an absolute path (on a Windows build also a drive
// prefix, including drive-relative C:x; a UNC path starts with / once
// repaired), and an empty, "." or ".." segment. Paths the user supplies are
// checked with it before any matching (02-semantics.md §6), because such a path
// matches no glob and would otherwise vanish silently. Off Windows an unusual
// but real name (an edge blank, a backslash, a first segment like Q:) is not
// structural.
func WhyNotStructural(p string, windows bool) string {
	switch {
	case p == "":
		return "it is empty"
	case strings.HasPrefix(p, "/"):
		return "it is absolute; paths are relative to --cwd"
	case windows && driveRe.MatchString(p):
		return "it starts with a drive; paths are relative to --cwd"
	}
	for _, sg := range strings.Split(p, "/") {
		switch {
		case sg == "":
			return "it has an empty segment"
		case sg == "." || sg == "..":
			return fmt.Sprintf("a segment is %q", sg)
		}
	}
	return ""
}

// LikelySpelling returns the spelling a user most likely meant for a supplied
// path that is not clean and not on disk (02-semantics.md §6, step 6): every
// backslash becomes a slash and blanks at segment edges are trimmed.
func LikelySpelling(p string) string {
	segs := strings.Split(strings.ReplaceAll(p, `\`, "/"), "/")
	for i, sg := range segs {
		segs[i] = strings.TrimFunc(sg, isBlank)
	}
	return strings.Join(segs, "/")
}

// RepairSupplied applies the only two repairs made to a path the user supplies:
// leading "./" is removed, repeatedly, and on a Windows build every backslash
// becomes a slash. Git-mode paths are never repaired.
func RepairSupplied(p string, windows bool) string {
	if windows {
		p = strings.ReplaceAll(p, `\`, "/")
	}
	for strings.HasPrefix(p, "./") {
		p = p[2:]
	}
	return p
}

// WhyNotClean returns why p is not a clean path, or "" when it is. A clean path
// is non-empty valid UTF-8, relative, has no empty, "." or ".." segment, no
// backslash, no control character or byte order mark, no segment that begins or
// ends with a blank character, and no first segment that begins with an ASCII
// letter and a colon. See "Matching" in 04-grammar.md.
func WhyNotClean(p string) string {
	switch {
	case p == "":
		return "it is empty"
	case !utf8.ValidString(p):
		return "it is not valid UTF-8"
	case hasHidden(p):
		return "it contains a control character or a byte order mark"
	case strings.HasPrefix(p, "/"):
		return "it is absolute"
	case strings.Contains(p, `\`):
		return "it contains a backslash, a path separator on Windows"
	}
	for i, sg := range strings.Split(p, "/") {
		switch {
		case sg == "":
			return "it has an empty segment"
		case sg == "." || sg == "..":
			return fmt.Sprintf("a segment is %q", sg)
		case edgeBlank(sg):
			return fmt.Sprintf("segment %q has leading or trailing whitespace", sg)
		case i == 0 && driveRe.MatchString(sg):
			return "its first segment looks like a Windows drive"
		}
	}
	return ""
}
