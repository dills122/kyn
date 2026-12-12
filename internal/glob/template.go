package glob

import (
	"fmt"
	"path"
	"regexp"
	"strings"
	"unicode/utf8"
)

var varRe = regexp.MustCompile(`\{([^{}]*)\}`)

// Selector is the match and exclude globs of one rule, checked together.
type Selector struct {
	match          []*Glob
	matchSrc       []string
	exclude        []*Glob
	caps           []Capture
	shape          *shapePattern // set by ParseTemplate: the rule's related shape
	excludeRelated bool          // set by ParseTemplate: whether the shape removes sources
}

// NewSelector compiles a rule's match and exclude globs. Every match glob must
// bind the same capture names, each of the same kind; an exclude has no
// captures and may not be identical to a match glob.
func NewSelector(match, exclude []string) (*Selector, error) {
	if len(match) == 0 {
		return nil, fmt.Errorf("match must have at least one glob")
	}
	s := &Selector{matchSrc: append([]string(nil), match...)}
	for i, g := range match {
		cg, err := Compile(g, true)
		if err != nil {
			return nil, err
		}
		if i == 0 {
			s.caps = cg.Captures()
		} else if strings.Join(sortedStrings(cg.names()), ",") != strings.Join(sortedStrings(s.match[0].names()), ",") {
			return nil, fmt.Errorf("every match glob must bind the same capture names (%v versus %v)", s.match[0].names(), cg.names())
		} else if strings.Join(sortedStrings(cg.kinds()), ",") != strings.Join(sortedStrings(s.match[0].kinds()), ",") {
			return nil, fmt.Errorf("every match glob must use the same kind for a capture name: {**name} spans segments, {name} does not (%v versus %v)", s.match[0].kinds(), cg.kinds())
		}
		s.match = append(s.match, cg)
	}
	for _, g := range exclude {
		cg, err := Compile(g, false)
		if err != nil {
			return nil, err
		}
		for _, m := range match {
			if m == g {
				return nil, fmt.Errorf("exclude %q is identical to a match glob: delete that match glob instead", g)
			}
		}
		s.exclude = append(s.exclude, cg)
	}
	return s, nil
}

// Captures returns the variables the match globs bind, in the first glob's order.
func (s *Selector) Captures() []Capture { return append([]Capture(nil), s.caps...) }

// Bindings maps each variable, including the built-in dir, to its value.
type Bindings map[string]string

// RelatedShaped reports whether p has the shape of the rule's related template:
// {dir} and {**name} read as zero or more segments, every {name} as one or more
// characters within a segment, and a variable used more than once must have the
// same text at every use. It is false until ParseTemplate has attached a
// template to the selector.
func (s *Selector) RelatedShaped(p string) bool {
	return s.shape != nil && s.shape.match(p)
}

// SetAside reports whether the rule sets p aside as related-shaped: true only
// when the rule keeps the default excludeRelated: true. Such a path is never a
// source of the rule (04-grammar.md, "Related-shaped paths are not sources").
func (s *Selector) SetAside(p string) bool {
	return s.excludeRelated && s.RelatedShaped(p)
}

// Bind applies the related shape and exclude, then every match glob, and
// returns the variables path binds. ok is false when the path is set aside,
// excluded or unmatched. A path that two match globs bind differently is an
// error (rule 9); a set-aside path never reaches that comparison.
func (s *Selector) Bind(p string) (b Bindings, ok bool, err error) {
	if s.SetAside(p) {
		return nil, false, nil
	}
	for _, e := range s.exclude {
		if _, hit := e.Bind(p); hit {
			return nil, false, nil
		}
	}
	var first Bindings
	firstGlob := 0
	for gi, g := range s.match {
		v, hit := bindGlob(g, p)
		if !hit {
			continue
		}
		if first == nil {
			first, firstGlob = v, gi
		} else if !sameBindings(first, v) {
			return nil, false, fmt.Errorf("%q matches two match globs with different bindings: %q binds %s, %q binds %s; make the globs not overlap",
				p, s.matchSrc[firstGlob], s.describe(first), s.matchSrc[gi], s.describe(v))
		}
	}
	return first, first != nil, nil
}

func bindGlob(g *Glob, p string) (Bindings, bool) {
	vals, hit := g.Bind(p)
	if !hit {
		return nil, false
	}
	v := Bindings{"dir": path.Dir(p)}
	if v["dir"] == "." {
		v["dir"] = ""
	}
	for i, c := range g.captures {
		v[c.Name] = vals[i]
	}
	return v, true
}

// describe renders a path's captured values in capture order, for the rule 9
// message. The built-in dir is left out: both globs see the same path.
func (s *Selector) describe(b Bindings) string {
	var parts []string
	for _, c := range s.caps {
		parts = append(parts, c.Name+"="+b[c.Name])
	}
	return strings.Join(parts, ", ")
}

// Template is a validated related path template.
type Template struct {
	src  string
	vars []string
}

// Options are the rule fields that change how a template relates to match.
type Options struct {
	// ExcludeRelated is the rule's excludeRelated field: true (the default)
	// sets aside every path with the template's shape.
	ExcludeRelated bool
}

// ParseTemplate validates a related template with the default
// excludeRelated: true. See ParseTemplateWith.
func ParseTemplate(tpl string, s *Selector) (*Template, error) {
	return ParseTemplateWith(tpl, s, Options{ExcludeRelated: true})
}

// v2Vars are the template variables v2 defined from the file name. In v3 every
// variable but dir must be captured by match.
var v2Vars = map[string]bool{"name": true, "base": true, "ext": true, "file": true}

// ParseTemplateWith validates a related template against the rule's selector:
// a clean-looking relative path with no wildcard, using only {dir} and captured
// names, never two variables side by side, at most one variable that can contain
// a slash, whole segments for {dir} and {**name}, and every capture used. It
// then applies rule 3's coverage test to every match glob: with ExcludeRelated a
// glob whose every path is related-shaped is rejected (it could never select a
// source), and without it a glob whose every path resolves to itself is
// rejected. On success the template's shape is attached to the selector.
func ParseTemplateWith(tpl string, s *Selector, opt Options) (*Template, error) {
	vars, err := templateVars(tpl)
	if err != nil {
		return nil, err
	}
	names := map[string]bool{}
	multi := ""
	for _, c := range s.caps {
		names[c.Name] = true
		if c.Multi {
			multi = c.Name
		}
	}
	slashy := 0
	for _, v := range vars {
		if v != "dir" && !names[v] {
			if v2Vars[v] {
				return nil, fmt.Errorf("related uses {%s} but match does not capture it; v3 variables come from match, for example src/**/{%s}.component.ts captures %s", v, v, v)
			}
			return nil, fmt.Errorf("related uses {%s} but match does not capture it", v)
		}
		if v == "dir" || v == multi {
			slashy++
		}
	}
	if slashy > 1 {
		return nil, fmt.Errorf("related uses more than one variable that can contain /; use at most one of {dir} and the {**name} capture")
	}
	if err := wholeSegments(tpl, multi); err != nil {
		return nil, err
	}
	for _, c := range s.caps {
		if !containsString(vars, c.Name) {
			return nil, fmt.Errorf("capture {%s} is never used in related", c.Name)
		}
	}
	t := &Template{src: tpl, vars: vars}
	shape := newShape(tpl, multi)
	for gi, g := range s.match {
		ws, complete := g.witnesses(tpl)
		if !complete || len(ws) == 0 {
			continue // too many to decide: never reject on a guess
		}
		allShaped, allSelf := true, true
		for _, w := range ws {
			allShaped = allShaped && shape.match(w)
			b, ok := bindGlob(g, w)
			rel, err := t.Resolve(b)
			allSelf = allSelf && ok && err == nil && rel == w
		}
		if opt.ExcludeRelated && !allShaped || !opt.ExcludeRelated && !allSelf {
			continue
		}
		if opt.ExcludeRelated && !allSelf {
			return nil, fmt.Errorf("match glob %q: every path it selects has the shape of related %q, so it can never select a source; to relate a file to a path of the same shape, set excludeRelated: false", s.matchSrc[gi], tpl)
		}
		return nil, fmt.Errorf("match glob %q: every path it selects is its own related path %q; a file cannot be related to itself, and forbidding edits to a file is not expressible in v3.0", s.matchSrc[gi], tpl)
	}
	s.shape = shape
	s.excludeRelated = opt.ExcludeRelated
	return t, nil
}

// Vars returns the distinct variables the template uses, in order of first
// appearance. They are exactly the instance key (03-instances-and-reports.md).
func (t *Template) Vars() []string { return append([]string(nil), t.vars...) }

// Resolve substitutes every variable in one pass (a value is never rescanned),
// drops empty segments, and requires the result to be a clean path (rule 11).
func (t *Template) Resolve(b Bindings) (string, error) {
	s := varRe.ReplaceAllStringFunc(t.src, func(m string) string { return b[m[1:len(m)-1]] })
	var segs []string
	for _, sg := range strings.Split(s, "/") {
		if sg != "" {
			segs = append(segs, sg)
		}
	}
	if len(segs) == 0 {
		return "", fmt.Errorf("related %q resolves to an invalid path: it is empty", t.src)
	}
	out := strings.Join(segs, "/")
	if why := WhyNotClean(out); why != "" {
		return "", fmt.Errorf("related %q resolves to an invalid path %q: %s", t.src, out, why)
	}
	return out, nil
}

// shapePattern is a related template read as a pattern. Each segment is either
// a whole-segment variable that can contain / ({dir} or the {**name} capture),
// matching zero or more segments, or a sequence of literal text and {name}
// variables, each variable one or more characters. A variable used more than
// once must match the same text every time.
//
// match runs in linear sweeps: lin is the shape as a glob over "/"+p, with
// every occurrence of a variable independent. Without a repeated variable that
// is the whole answer. With one, lin is a necessary condition that rejects
// most paths before matchSegs backtracks to compare the occurrences.
type shapePattern struct {
	segs     []shapeSeg
	lin      *Glob
	repeated bool // some variable occurs more than once
}

type shapeSeg struct {
	multi string      // a whole-segment variable that can contain /
	parts []shapePart // otherwise
}

type shapePart struct {
	lit string
	v   string // a variable name when non-empty
}

func newShape(tpl, multi string) *shapePattern {
	sp := &shapePattern{}
	for _, sg := range strings.Split(tpl, "/") {
		if sg == "{dir}" || (multi != "" && sg == "{"+multi+"}") {
			sp.segs = append(sp.segs, shapeSeg{multi: sg[1 : len(sg)-1]})
			continue
		}
		var parts []shapePart
		last := 0
		for _, m := range varRe.FindAllStringSubmatchIndex(sg, -1) {
			if m[0] > last {
				parts = append(parts, shapePart{lit: sg[last:m[0]]})
			}
			parts = append(parts, shapePart{v: sg[m[2]:m[3]]})
			last = m[1]
		}
		if last < len(sg) {
			parts = append(parts, shapePart{lit: sg[last:]})
		}
		sp.segs = append(sp.segs, shapeSeg{parts: parts})
	}
	sp.lin, sp.repeated = sp.glob()
	return sp
}

// glob builds lin. Splitting p at '/' into segments s1..sk makes "/"+p the
// concatenation of "/"+s1 ... "/"+sk, so the shape becomes: a segment of
// literals and variables is a '/' literal and then its parts, each {name} a
// capture of one or more code points without '/', and a {dir} or {**name}
// segment matches zero or more "/"+s, which is empty or a '/' followed by
// anything (tShapeDirs). Every piece but an empty tShapeDirs starts with '/'
// and none other contains one, so pieces fall on segment boundaries just as
// matchSegs splits them. A capture's one-or-more code points can end inside an
// invalid encoding where matchSegs's bytes cannot, but what follows a variable
// is a valid literal or a '/' or the end, which cannot start there.
func (sp *shapePattern) glob() (*Glob, bool) {
	g := &Glob{}
	seen := map[string]bool{}
	repeated := false
	use := func(v string) {
		repeated = repeated || seen[v]
		seen[v] = true
	}
	for _, sg := range sp.segs {
		if sg.multi != "" {
			use(sg.multi)
			g.toks = append(g.toks, token{k: tShapeDirs, s: sg.multi})
			continue
		}
		g.toks = append(g.toks, token{k: tLit, s: "/"})
		for _, pt := range sg.parts {
			if pt.v == "" {
				g.toks = append(g.toks, token{k: tLit, s: pt.lit})
				continue
			}
			use(pt.v)
			g.toks = append(g.toks, token{k: tCap, s: pt.v})
		}
	}
	return g.finish(), repeated
}

func (sp *shapePattern) match(p string) bool {
	if !sp.lin.matches("/" + p) {
		return false
	}
	if !sp.repeated {
		return true
	}
	return sp.matchSegs(0, strings.Split(p, "/"), map[string]string{})
}

func (sp *shapePattern) matchSegs(i int, segs []string, b map[string]string) bool {
	if i == len(sp.segs) {
		return len(segs) == 0
	}
	ts := sp.segs[i]
	if ts.multi != "" {
		for k := 0; k <= len(segs); k++ {
			v := strings.Join(segs[:k], "/")
			old, bound := b[ts.multi]
			if bound && old != v && !mut.shapeIndependent {
				continue
			}
			b[ts.multi] = v
			if sp.matchSegs(i+1, segs[k:], b) {
				return true
			}
			if !bound {
				delete(b, ts.multi)
			}
		}
		return false
	}
	if len(segs) == 0 {
		return false
	}
	return matchParts(ts.parts, segs[0], b, func() bool { return sp.matchSegs(i+1, segs[1:], b) })
}

func matchParts(parts []shapePart, s string, b map[string]string, rest func() bool) bool {
	if len(parts) == 0 {
		return s == "" && rest()
	}
	pt := parts[0]
	if pt.v == "" {
		return strings.HasPrefix(s, pt.lit) && matchParts(parts[1:], s[len(pt.lit):], b, rest)
	}
	if old, bound := b[pt.v]; bound && !mut.shapeIndependent {
		return strings.HasPrefix(s, old) && matchParts(parts[1:], s[len(old):], b, rest)
	}
	for end := 1; end <= len(s); end++ {
		if end < len(s) && !utf8.RuneStart(s[end]) {
			continue
		}
		b[pt.v] = s[:end]
		if matchParts(parts[1:], s[end:], b, rest) {
			return true
		}
	}
	delete(b, pt.v)
	return false
}

// witnesses returns clean paths the glob matches, built so that if the related
// shape accepts all of them it accepts every path the glob matches: each
// wildcard and capture is filled with its own code point that appears nowhere
// in tpl, `*` is tried empty and non-empty, `**` and {**name} with zero, one
// and two segments, and every alternative is tried. complete is false when
// there would be more than a fixed number, in which case the caller decides
// nothing.
func (g *Glob) witnesses(tpl string) (out []string, complete bool) {
	const limit = 4096
	next := rune(0xE000) // private use area
	fresh := func() string {
		for strings.ContainsRune(tpl, next) {
			next++
		}
		r := string(next)
		next++
		return r
	}
	type opts []string
	var choices []opts
	for _, t := range g.toks {
		switch t.k {
		case tLit:
			choices = append(choices, opts{t.s})
		case tStar:
			choices = append(choices, opts{"", fresh()})
		case tQ, tCap:
			choices = append(choices, opts{fresh()})
		case tAlt:
			choices = append(choices, opts(t.alts))
		case tSegs, tMCap:
			choices = append(choices, opts{"", fresh() + "/", fresh() + "/" + fresh() + "/"})
		case tSegsTail, tMCapTail:
			choices = append(choices, opts{fresh(), fresh() + "/" + fresh()})
		}
	}
	total := 1
	for _, c := range choices {
		total *= len(c)
		if total > limit {
			return nil, false
		}
	}
	var build func(i int, acc string)
	build = func(i int, acc string) {
		if i == len(choices) {
			if WhyNotClean(acc) == "" {
				if _, ok := g.Bind(acc); ok {
					out = append(out, acc)
				}
			}
			return
		}
		for _, o := range choices[i] {
			build(i+1, acc+o)
		}
	}
	build(0, "")
	return out, true
}
