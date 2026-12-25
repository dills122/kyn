// Package glob is the v3 matcher specified in docs/design/v3/04-grammar.md:
// its own glob dialect, captures, longest-first binding, related templates and
// their shape, and the clean-path predicate. internal/policy compiles a config's
// globs and templates with it, and internal/engine matches paths with them.
//
// Binding is defined by enumerating every way a glob can match a path. Bind
// computes that binding without enumerating parses; reference_test.go keeps
// the enumerating definition as a bounded oracle. That definition is
// exponential on adversarial globs, and 07-conformance.md uses it as an oracle
// only on bounded inputs against a production matcher built with a different
// algorithm. It is total only because Compile rejects a capture between two **
// segments.
package glob

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var nameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

type tokKind int

const (
	tLit      tokKind = iota // literal text; Compile merges adjacent literals into one
	tStar                    // *
	tQ                       // ?
	tAlt                     // {a,b}: literal alternatives
	tCap                     // {name}: one or more characters inside a segment
	tSegs                    // ** in the middle: zero or more whole directories
	tSegsTail                // a trailing **: one or more segments
	tMCap                    // {**name} in the middle: zero or more directories, captured
	tMCapTail                // a trailing {**name}: one or more segments, captured
	// tShapeDirs never comes from Compile: it is a related template's {dir} or
	// {**name} segment in the shape glob (template.go), matched against "/"+p.
	// It is empty or a '/' followed by anything, which is zero or more
	// segments, each '/' and any text without '/' (possibly empty).
	tShapeDirs
)

type token struct {
	k    tokKind
	s    string
	alts []string
}

// Capture is a variable a glob binds: {name}, or {**name} when Multi.
type Capture struct {
	Name  string
	Multi bool
}

// Glob is a compiled match or exclude glob. A compiled Glob is immutable and
// safe for concurrent use, and so is a Selector once ParseTemplateWith has
// returned.
type Glob struct {
	toks     []token
	captures []Capture // in order of appearance
	// pre and suf are the text of the leading and trailing literal tokens, and
	// mid is the tokens between them, so every match is pre + a match of mid +
	// suf. A glob that is one literal has pre set, suf empty and no mid.
	pre, suf string
	mid      []token
}

// finish merges adjacent literal tokens and splits off the fixed literal prefix
// and suffix. Literals match exactly one way, so neither changes what matches
// or what a capture binds.
func (g *Glob) finish() *Glob {
	var toks []token
	for _, t := range g.toks {
		if n := len(toks); t.k == tLit && n > 0 && toks[n-1].k == tLit {
			toks[n-1].s += t.s
			continue
		}
		toks = append(toks, t)
	}
	g.toks = toks
	mid := toks
	if len(mid) > 0 && mid[0].k == tLit {
		g.pre, mid = mid[0].s, mid[1:]
	}
	if len(mid) > 0 && mid[len(mid)-1].k == tLit {
		g.suf, mid = mid[len(mid)-1].s, mid[:len(mid)-1]
	}
	g.mid = mid
	return g
}

func (g *Glob) multiName() string {
	for _, c := range g.captures {
		if c.Multi {
			return c.Name
		}
	}
	return ""
}

func (g *Glob) names() []string {
	var n []string
	for _, c := range g.captures {
		n = append(n, c.Name)
	}
	return n
}

func (g *Glob) kinds() []string {
	var n []string
	for _, c := range g.captures {
		if c.Multi {
			n = append(n, "**"+c.Name)
		} else {
			n = append(n, c.Name)
		}
	}
	return n
}

// Compile parses a match/exclude glob in the v3 dialect (04-grammar.md,
// "Globs") and returns a config error for every construct outside it. Text is
// read as Unicode code points: `?` is one code point, and "longest" counts them.
func Compile(g string, allowCaptures bool) (*Glob, error) {
	bad := func(format string, a ...any) (*Glob, error) {
		return nil, fmt.Errorf("glob %q: "+format, append([]any{g}, a...)...)
	}
	if g == "" {
		return bad("is empty")
	}
	if !utf8.ValidString(g) {
		return bad("is not valid UTF-8")
	}
	if hasHidden(g) {
		return bad("contains a control character or a byte order mark")
	}
	if strings.HasPrefix(g, "/") {
		return bad("must be relative to the repository root")
	}
	if driveRe.MatchString(strings.SplitN(g, "/", 2)[0]) {
		return bad("its first segment begins with a letter and a colon; no clean path matches it")
	}
	if strings.ContainsAny(g, "[]") {
		return bad("v3 globs have no character classes, and [ ] cannot be written literally; use ? in place of each bracket to match a directory such as [slug]")
	}
	if strings.Contains(g, `\`) {
		return bad("backslash escapes are not supported")
	}
	// A / inside a brace group can never be part of an alternative or a capture
	// name. Report it by name instead of letting the split below call it unclosed.
	depth := 0
	for i, c := range g {
		switch c {
		case '{':
			depth++
		case '}':
			if depth > 0 {
				depth--
			}
		case '/':
			if depth > 0 && strings.Contains(g[i:], "}") {
				return bad("a / inside {} is not supported: alternatives and capture names cannot contain a path separator")
			}
		}
	}
	out := &Glob{}
	seen := map[string]bool{}
	capture := func(name string, multi bool) error {
		if !allowCaptures {
			return fmt.Errorf("glob %q: captures are not allowed in exclude", g)
		}
		if !nameRe.MatchString(name) {
			return fmt.Errorf("glob %q: %q is not a valid capture name (ASCII letters, digits and underscore, not starting with a digit)", g, name)
		}
		if name == "dir" {
			return fmt.Errorf("glob %q: dir is reserved and cannot be captured", g)
		}
		if seen[name] {
			return fmt.Errorf("glob %q: capture %q appears twice", g, name)
		}
		if multi && out.multiName() != "" {
			return fmt.Errorf("glob %q: at most one {**name} capture per glob", g)
		}
		seen[name] = true
		out.captures = append(out.captures, Capture{name, multi})
		return nil
	}

	segs := strings.Split(g, "/")
	for si, seg := range segs {
		last := si == len(segs)-1
		switch {
		case seg == "":
			return bad("has an empty path segment")
		case edgeBlank(seg):
			return bad("segment %q has leading or trailing whitespace", seg)
		case seg == "." || seg == "..":
			return bad("must not contain a %q segment", seg)
		case seg == "**":
			if last {
				out.toks = append(out.toks, token{k: tSegsTail})
			} else {
				out.toks = append(out.toks, token{k: tSegs})
			}
			continue
		case strings.Contains(seg, "{**"):
			if !strings.HasPrefix(seg, "{**") || strings.IndexByte(seg, '}') != len(seg)-1 {
				return bad("{**name} must fill whole path segments")
			}
			name := seg[3 : len(seg)-1]
			if strings.Contains(name, ",") {
				return bad("alternatives must be literal text: * is not allowed inside {}")
			}
			if err := capture(name, true); err != nil {
				return nil, err
			}
			if last {
				out.toks = append(out.toks, token{k: tMCapTail, s: name})
			} else {
				out.toks = append(out.toks, token{k: tMCap, s: name})
			}
			continue
		case strings.Contains(seg, "**"):
			return bad("** must be a whole path segment")
		}

		var st []token
		for i := 0; i < len(seg); {
			c, size := utf8.DecodeRuneInString(seg[i:])
			switch c {
			case '*':
				st = append(st, token{k: tStar})
				i++
			case '?':
				st = append(st, token{k: tQ})
				i++
			case '}':
				return bad("unmatched }")
			case '{':
				end := strings.IndexByte(seg[i:], '}')
				if end < 0 {
					return bad("unclosed {")
				}
				end += i
				body := seg[i+1 : end]
				if strings.IndexFunc(body, isBlank) >= 0 {
					return bad("whitespace inside {}: %q", "{"+body+"}")
				}
				if strings.Contains(body, "{") {
					return bad("nested braces are not supported")
				}
				if strings.Contains(body, ",") { // alternation
					parts := strings.Split(body, ",")
					seenAlt := map[string]bool{}
					for _, p := range parts {
						if p == "" {
							return bad("alternation has an empty alternative")
						}
						if strings.ContainsAny(p, "*?") {
							return bad("alternatives must be literal text, but %q has a wildcard", p)
						}
						if seenAlt[p] {
							return bad("alternative %q is repeated", p)
						}
						seenAlt[p] = true
					}
					st = append(st, token{k: tAlt, alts: parts})
				} else {
					if err := capture(body, false); err != nil {
						return nil, err
					}
					st = append(st, token{k: tCap, s: body})
				}
				i = end + 1
			default:
				st = append(st, token{k: tLit, s: string(c)})
				i += size
			}
		}
		for i, t := range st {
			if t.k != tCap {
				continue
			}
			for _, j := range []int{i - 1, i + 1} {
				if j < 0 || j >= len(st) {
					continue
				}
				switch st[j].k {
				case tCap:
					return bad("adjacent captures need literal text between them")
				case tStar, tQ, tAlt:
					return bad("a capture cannot touch *, ? or an alternation; put literal text between them")
				}
			}
		}
		if dots := dotSegment(st); dots != "" {
			return bad("a segment can expand to %q through its alternatives; globs name repository paths", dots)
		}
		out.toks = append(out.toks, st...)
		if !last {
			out.toks = append(out.toks, token{k: tLit, s: "/"})
		}
	}
	// A {**name} directly followed by ** always captures every directory and
	// leaves the ** nothing, so it is almost certainly not what was meant.
	for i, t := range out.toks {
		if t.k == tMCap && i+1 < len(out.toks) && (out.toks[i+1].k == tSegs || out.toks[i+1].k == tSegsTail) {
			return bad("{**%s} directly before ** captures the whole directory; use {%s}/** or name each directory level", t.s, t.s)
		}
	}
	// A {name} capture with ** or {**x} on both sides would bind by
	// directory-name length, so renaming an unrelated directory could move
	// a file to another instance.
	for i, t := range out.toks {
		if t.k != tCap && t.k != tMCap {
			continue
		}
		before, after := false, false
		for _, u := range out.toks[:i] {
			before = before || u.k == tSegs || u.k == tMCap
		}
		for _, u := range out.toks[i+1:] {
			after = after || u.k == tSegs || u.k == tSegsTail || u.k == tMCap || u.k == tMCapTail
		}
		if before && after {
			return bad("capture %q sits between two ** segments, so it would bind by directory-name length; put ** or {**name} on one side only", t.s)
		}
	}
	return out.finish(), nil
}

// dotSegment reports "." or ".." if a segment made only of literals and
// alternatives can expand to it, so `{..,a}` is rejected like a literal `..`.
func dotSegment(st []token) string {
	cur := map[string]bool{"": true}
	for _, t := range st {
		next := map[string]bool{}
		for s := range cur {
			switch t.k {
			case tLit:
				next[s+t.s] = true
			case tAlt:
				for _, a := range t.alts {
					next[s+a] = true
				}
			default:
				return ""
			}
		}
		for s := range next {
			if len(s) > 2 {
				delete(next, s) // longer than ".." can never be one
			}
		}
		cur = next
	}
	for _, d := range []string{".", ".."} {
		if cur[d] {
			return d
		}
	}
	return ""
}

// A blank character is Unicode White_Space or a control character (Cc). Format
// characters (Cf, such as a zero-width joiner) are not blank, so names that use
// them are legal. Controls and the BOM are rejected anywhere in a glob, a related
// template or an input path; a segment may not begin or end with a blank
// character; and none may appear inside {}.
func isBlank(r rune) bool {
	return unicode.IsSpace(r) || unicode.IsControl(r)
}

func hasHidden(s string) bool {
	for _, r := range s {
		if r == 0xFEFF || unicode.IsControl(r) {
			return true
		}
	}
	return false
}

func edgeBlank(seg string) bool {
	f, _ := utf8.DecodeRuneInString(seg)
	l, _ := utf8.DecodeLastRuneInString(seg)
	return seg != "" && (isBlank(f) || isBlank(l))
}

// Captures returns the variables the glob binds, in order of appearance.
func (g *Glob) Captures() []Capture { return append([]Capture(nil), g.captures...) }

// src reconstructs a printable form of the glob for test failures.
func (g *Glob) src() string {
	var sb strings.Builder
	for _, t := range g.toks {
		switch t.k {
		case tLit:
			sb.WriteString(t.s)
		case tStar:
			sb.WriteString("*")
		case tQ:
			sb.WriteString("?")
		case tAlt:
			sb.WriteString("{" + strings.Join(t.alts, ",") + "}")
		case tCap:
			sb.WriteString("{" + t.s + "}")
		case tSegs:
			sb.WriteString("**/")
		case tSegsTail:
			sb.WriteString("**")
		case tMCap:
			sb.WriteString("{**" + t.s + "}/")
		case tMCapTail:
			sb.WriteString("{**" + t.s + "}")
		case tShapeDirs:
			sb.WriteString("{/" + t.s + "}")
		}
	}
	return sb.String()
}
