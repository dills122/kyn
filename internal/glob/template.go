package glob

import (
	"fmt"
	"path"
	"regexp"
	"strconv"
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
// a slash, whole segments for {dir} and {**name}, no other variable in a
// segment that holds a repeated one, and every capture used. It then applies
// rule 3's coverage test to every match glob: with ExcludeRelated a glob whose
// every path is related-shaped is rejected (it could never select a source),
// and without it a glob whose every path resolves to itself is rejected. On
// success the template's shape is attached to the selector.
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
	if err := aloneWhenRepeated(tpl); err != nil {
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

// Substitute substitutes every variable in one pass (a value is never
// rescanned) and drops empty segments. It does not check the result, which may
// be empty or not a clean path; Resolve does.
func (t *Template) Substitute(b Bindings) string {
	s := varRe.ReplaceAllStringFunc(t.src, func(m string) string { return b[m[1:len(m)-1]] })
	var segs []string
	for _, sg := range strings.Split(s, "/") {
		if sg != "" {
			segs = append(segs, sg)
		}
	}
	return strings.Join(segs, "/")
}

// Resolve is Substitute, and then requires the result to be a clean path
// (rule 11).
func (t *Template) Resolve(b Bindings) (string, error) {
	out := t.Substitute(b)
	if out == "" {
		return "", fmt.Errorf("related %q resolves to an invalid path: it is empty", t.src)
	}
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
// most paths before a memoized search (shapeSearch) compares the occurrences.
type shapePattern struct {
	segs     []shapeSeg
	lin      *Glob
	repeated bool // some variable occurs more than once

	// The memoized search's tables, built once by flatten.
	flat  []flatPart
	nvars int
	live  [][]int        // live[k]: the ids bound before part k that occur again at or after it
	jump  []shapeJump    // jump[k]: the run that starts at part k
	tail  map[int]string // tail[k]: the text of parts k on, when all are literals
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
	sp.flatten()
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
	ok, _ := sp.matchCounted(p)
	return ok
}

// matchCounted is match, also returning the number of states the memoized
// search expanded (0 when lin decides alone).
func (sp *shapePattern) matchCounted(p string) (ok bool, steps int) {
	t := "/" + p
	if !sp.lin.matches(t) {
		return false, 0
	}
	if !sp.repeated {
		return true, 0
	}
	s := &shapeSearch{
		sp:    sp,
		t:     t,
		indep: mut.shapeIndependent,
		slash: make([]int, len(t)+1),
		vals:  make([]string, sp.nvars),
		seen:  map[shapeState]struct{}{},
		front: map[shapeState]int{},
	}
	next := len(t)
	for o := len(t); o >= 0; o-- {
		if o < len(t) && t[o] == '/' {
			next = o
		}
		s.slash[o] = next
	}
	ok = s.at(0, 0)
	return ok, s.steps
}

// flatPart is one part of the shape flattened over "/"+p, as glob() builds
// lin: a '/' literal before each segment of literals and variables, merged
// with the literal that follows it, and each {dir} or {**name} as one part.
type flatPart struct {
	lit   string // a literal when v < 0
	v     int    // a variable id, or -1
	multi bool   // the variable is {dir} or the {**name} capture
	use   int    // useOnce, useFirst or useAgain
}

const (
	useOnce  = iota // the variable occurs only here: it is free
	useFirst        // the first of several occurrences: it binds the value
	useAgain        // a later occurrence: it must repeat the bound value
)

// shapeJump describes a run of literals and free {name} variables that ends at
// a later occurrence of a {name} variable: lead, then each free variable
// followed by its literal in lits.
type shapeJump struct {
	to   int // the index of the later occurrence, or -1 when there is no run
	lead string
	lits []string
}

func (sp *shapePattern) flatten() {
	ids := map[string]int{}
	var flat []flatPart
	addLit := func(l string) {
		if n := len(flat); n > 0 && flat[n-1].v < 0 {
			flat[n-1].lit += l
			return
		}
		flat = append(flat, flatPart{lit: l, v: -1})
	}
	addVar := func(name string, multi bool) {
		id, ok := ids[name]
		if !ok {
			id = len(ids)
			ids[name] = id
		}
		flat = append(flat, flatPart{v: id, multi: multi})
	}
	for _, sg := range sp.segs {
		if sg.multi != "" {
			addVar(sg.multi, true)
			continue
		}
		addLit("/")
		for _, pt := range sg.parts {
			if pt.v == "" {
				addLit(pt.lit)
			} else {
				addVar(pt.v, false)
			}
		}
	}
	n := len(ids)
	count, firstAt, lastAt := make([]int, n), make([]int, n), make([]int, n)
	for k, pt := range flat {
		if pt.v < 0 {
			continue
		}
		if count[pt.v] == 0 {
			firstAt[pt.v] = k
		}
		count[pt.v]++
		lastAt[pt.v] = k
	}
	for k := range flat {
		switch v := flat[k].v; {
		case v < 0:
		case count[v] == 1:
			flat[k].use = useOnce
		case firstAt[v] == k:
			flat[k].use = useFirst
		default:
			flat[k].use = useAgain
		}
	}
	sp.flat, sp.nvars = flat, n
	sp.live = make([][]int, len(flat)+1)
	for k := range sp.live {
		for v := 0; v < n; v++ {
			if count[v] > 1 && firstAt[v] < k && lastAt[v] >= k {
				sp.live[k] = append(sp.live[k], v)
			}
		}
	}
	sp.tail = map[int]string{len(flat): ""}
	for k := len(flat) - 1; k >= 0 && flat[k].v < 0; k-- {
		sp.tail[k] = flat[k].lit + sp.tail[k+1]
	}
	sp.jump = make([]shapeJump, len(flat))
	for k := range flat {
		sp.jump[k] = jumpFrom(flat, k)
	}
}

// jumpFrom finds the run that starts at part k: literals and free {name}
// variables, each variable followed by a literal, up to a later occurrence of
// a {name} variable.
func jumpFrom(flat []flatPart, k int) shapeJump {
	j := shapeJump{to: -1}
	r := k
	for ; r < len(flat); r++ {
		pt := flat[r]
		if pt.v < 0 {
			if len(j.lits) == 0 {
				j.lead = pt.lit
			} else if j.lits[len(j.lits)-1] == "" {
				j.lits[len(j.lits)-1] = pt.lit
			} else {
				return shapeJump{to: -1} // literals are merged, so never here
			}
			continue
		}
		if pt.multi || pt.use != useOnce {
			break
		}
		if len(j.lits) > 0 && j.lits[len(j.lits)-1] == "" {
			return shapeJump{to: -1} // two variables side by side
		}
		j.lits = append(j.lits, "")
	}
	if r == k || r == len(flat) || flat[r].multi || flat[r].use != useAgain {
		return shapeJump{to: -1}
	}
	if len(j.lits) > 0 && j.lits[len(j.lits)-1] == "" {
		return shapeJump{to: -1} // a free variable right before the occurrence
	}
	j.to = r
	return j
}

// shapeSearch is one memoized search of the flattened shape over t = "/"+p.
// A state is (part index, byte offset, live), where live is the values of the
// variables bound before the part that occur again at or after it; a variable
// used once is never in it. Only failed states are recorded: the first state
// that succeeds ends the search.
type shapeSearch struct {
	sp    *shapePattern
	t     string
	indep bool     // mut.shapeIndependent: every occurrence is free
	slash []int    // slash[o] is the first '/' at or after o, or len(t)
	vals  []string // the value bound to each variable, by id
	seen  map[shapeState]struct{}
	front map[shapeState]int // per free variable, live and segment end: the least start tried
	steps int
}

type shapeState struct {
	k, o int
	live string
}

// key is the state at part k and offset o. Which variables are live depends on
// k alone, so one live value is the key as it is; several are each prefixed by
// their length rather than joined with a separator, because a path may contain
// any byte.
func (s *shapeSearch) key(k, o int) shapeState {
	if s.indep {
		return shapeState{k: k, o: o}
	}
	ids := s.sp.live[k]
	switch len(ids) {
	case 0:
		return shapeState{k: k, o: o}
	case 1:
		return shapeState{k: k, o: o, live: s.vals[ids[0]]}
	}
	var b strings.Builder
	for _, id := range ids {
		b.WriteString(strconv.Itoa(len(s.vals[id])))
		b.WriteByte(':')
		b.WriteString(s.vals[id])
	}
	return shapeState{k: k, o: o, live: b.String()}
}

// expand records the state at (k, o) and reports whether it is new.
func (s *shapeSearch) expand(k, o int) bool {
	key := s.key(k, o)
	if _, done := s.seen[key]; done {
		return false
	}
	s.seen[key] = struct{}{}
	s.steps++
	return true
}

// end reports whether a {name} variable may end at e: at the end of its
// segment or at the start of a code point, as matchParts splits a segment.
func (s *shapeSearch) end(e int) bool {
	return e == len(s.t) || utf8.RuneStart(s.t[e])
}

func (s *shapeSearch) at(k, o int) bool {
	sp := s.sp
	if k == len(sp.flat) {
		return o == len(s.t)
	}
	pt, jp, use := sp.flat[k], sp.jump[k], sp.flat[k].use
	if s.indep {
		jp.to, use = -1, useOnce
	}
	switch {
	case jp.to >= 0:
		return s.expand(k, o) && s.run(o, jp)
	case pt.v < 0:
		return strings.HasPrefix(s.t[o:], pt.lit) && s.at(k+1, o+len(pt.lit))
	case pt.multi:
		return s.expand(k, o) && s.segments(k, o, pt.v, use)
	case use == useOnce:
		return s.free(k, o)
	case use == useFirst:
		if !s.expand(k, o) {
			return false
		}
		for e := o + 1; e <= s.slash[o]; e++ {
			if s.end(e) {
				s.vals[pt.v] = s.t[o:e]
				if s.at(k+1, e) {
					return true
				}
			}
		}
		return false
	default:
		// A later {name} occurrence always follows a literal, so the run
		// from that literal reaches it first. This case is defensive.
		v := s.vals[pt.v]
		return s.expand(k, o) && strings.HasPrefix(s.t[o:], v) && s.at(k+1, o+len(v))
	}
}

// free tries every end of a free {name} variable that starts at o. The ends
// open to a later start in the same segment are a subset of those open to an
// earlier one, so once a start has failed, a later start fails at once and an
// earlier one tries only the ends up to it.
func (s *shapeSearch) free(k, o int) bool {
	key := s.key(k, s.slash[o])
	hi := s.slash[o]
	if f, ok := s.front[key]; ok {
		if o >= f {
			return false
		}
		hi = f
	}
	s.steps++
	for e := o + 1; e <= hi; e++ {
		if s.end(e) && s.at(k+1, e) {
			return true
		}
	}
	s.front[key] = o
	return false
}

// segments matches a {dir} or {**name} part at o: zero segments, or a '/' and
// whole segments. A later occurrence compares the segments joined with '/', as
// matchSegs does, so zero segments and one empty segment both read as "".
func (s *shapeSearch) segments(k, o, v, use int) bool {
	t := s.t
	if use == useAgain {
		val := s.vals[v]
		if val == "" && s.at(k+1, o) {
			return true
		}
		if o < len(t) && t[o] == '/' && strings.HasPrefix(t[o+1:], val) {
			b := o + 1 + len(val)
			return (b == len(t) || t[b] == '/') && s.at(k+1, b)
		}
		return false
	}
	s.vals[v] = ""
	if s.at(k+1, o) {
		return true
	}
	if o == len(t) || t[o] != '/' {
		return false
	}
	for b := s.slash[o+1]; ; b = s.slash[b+1] {
		s.vals[v] = t[o+1 : b]
		if s.at(k+1, b) {
			return true
		}
		if b == len(t) {
			return false
		}
	}
}

// run matches a run of literals and free {name} variables from o, then the
// later occurrence it ends at, without visiting a state inside the run. Every
// free variable but the last takes its fewest bytes: an exchange argument shows
// that a match with longer values exists only if this one does, because a
// value never contains '/' and a literal that contains one is pinned to the
// segment end. The last free variable then ends at each e in its segment
// where its literal and the bound value follow, which strings.Index finds.
func (s *shapeSearch) run(o int, jp shapeJump) bool {
	t := s.t
	if !strings.HasPrefix(t[o:], jp.lead) {
		return false
	}
	g := o + len(jp.lead)
	v := s.vals[s.sp.flat[jp.to].v]
	if len(jp.lits) == 0 {
		return strings.HasPrefix(t[g:], v) && s.at(jp.to+1, g+len(v))
	}
	for _, lit := range jp.lits[:len(jp.lits)-1] {
		e := s.next(g, g, lit, "")
		if e < 0 {
			return false
		}
		g = e + len(lit)
	}
	lit := jp.lits[len(jp.lits)-1]
	if tail, ok := s.sp.tail[jp.to+1]; ok {
		// Only literal text follows the later occurrence, and the shape ends
		// with the path, so the occurrence and the free variable's end are fixed.
		j := len(t) - len(tail) - len(v)
		e := j - len(lit)
		if e <= g || e > s.slash[g] || !s.end(e) || t[e:j] != lit || !strings.HasPrefix(t[j:], v) {
			return false
		}
		return s.at(jp.to+1, j+len(v))
	}
	for e := s.next(g, g, lit, v); e >= 0; e = s.next(g, e, lit, v) {
		if s.at(jp.to+1, e+len(lit)+len(v)) {
			return true
		}
	}
	return false
}

// next returns the least e after the offset after, within the segment of g,
// where a free variable that starts at g can end and lit and then v follow,
// or -1. It searches for v when there is one, else for lit.
func (s *shapeSearch) next(g, after int, lit, v string) int {
	t := s.t
	limit := s.slash[g]
	needle, d := lit, 0
	if v != "" {
		needle, d = v, len(lit)
	}
	hi := min(len(t), limit+len(lit)+len(v))
	for pos := after + 1 + d; pos <= hi; {
		i := strings.Index(t[pos:hi], needle)
		if i < 0 {
			return -1
		}
		if e := pos + i - d; t[e:e+len(lit)] == lit && s.end(e) {
			return e
		}
		pos += i + 1
	}
	return -1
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
