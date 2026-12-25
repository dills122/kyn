package glob

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"unicode/utf8"
)

// Fuzz targets and property tests for the matcher (07-conformance.md, Gate A).
//
// Under plain `go test` each target runs only its seed corpus, in
// milliseconds. To fuzz one locally:
//
//	go test -run='^$' -fuzz='^FuzzBind$' -fuzztime=60s ./internal/glob/
//
// Each property is a check function that returns "" or a failure message, so
// the fuzz targets, the fixed-seed property test and the mutation check below
// share one definition of every property.
//
// Work bounds. The production matcher has no step-counter hook, and these
// tests do not add one (the shape matcher is being reworked elsewhere). Bind's
// tables are O(tokens x path length) by construction, and RelatedShaped's
// backtracking over repeated variables is bounded here only by capping input
// sizes (the fuzz* constants). The reference oracles count their own steps
// (refWalk, refShaped) and report exhaustion, in which case the comparison is
// skipped. Nothing here asserts on elapsed time; TestBindWorkBound and
// TestShapeWorkBound measure time on fixed worst cases.

const (
	fuzzMaxGlob      = 256  // bytes in a glob or template the targets accept
	fuzzMaxPath      = 1024 // bytes in a path given to Glob.Bind
	fuzzMaxRulePath  = 128  // bytes in a path given to a Selector with a template
	refMaxWildcards  = 8    // the reference's bound on wildcards (07, Reference algorithm)
	refMaxRunes      = 64   // and on path length in code points
	refShapeMaxBytes = 64   // paths compared against refShaped
	refShapeBudget   = 200000
)

// The structured generator's alphabets: the differential test's 14 glob pieces
// (seed 11 there), its path characters, and template literals.
var (
	fuzzGlobPieces = []string{"a", "b", "-", ".", "é", "日", "*", "?", "{x}", "{y}", "{z}", "{a,ab}", "{ts,s.ts}", "{-,a-}"}
	fuzzPathChars  = []string{"a", "b", "-", ".", "é", "日", "/"} // the last is '/'
	fuzzTplLits    = []string{"a", "b", "-", ".", "é", "_test", ".spec", "x"}
)

// byteSource turns fuzz bytes into choices. Once the bytes run out every choice
// is 0, so a decoder always terminates and is deterministic.
type byteSource struct {
	b []byte
	i int
}

func (s *byteSource) next(n int) int {
	if n <= 1 || s.i >= len(s.b) {
		return 0
	}
	v := int(s.b[s.i])
	s.i++
	return v % n
}

// fill returns lo to hi path characters, never a '/'.
func (s *byteSource) fill(lo, hi int) string {
	var sb strings.Builder
	for i, n := 0, lo+s.next(hi-lo+1); i < n; i++ {
		sb.WriteString(fuzzPathChars[s.next(len(fuzzPathChars)-1)])
	}
	return sb.String()
}

// pieceGlob builds a glob the way TestAgreesWithReference does: one to four
// segments, each **, {**p} or one to four pieces.
func pieceGlob(s *byteSource) string {
	var segs []string
	for i, n := 0, 1+s.next(4); i < n; i++ {
		switch s.next(6) {
		case 0:
			segs = append(segs, "**")
		case 1:
			segs = append(segs, "{**p}")
		default:
			var sb strings.Builder
			for j, m := 0, 1+s.next(4); j < m; j++ {
				sb.WriteString(fuzzGlobPieces[s.next(len(fuzzGlobPieces))])
			}
			segs = append(segs, sb.String())
		}
	}
	return strings.Join(segs, "/")
}

// pieceInstance builds a path the glob is likely to match, sometimes perturbed
// by one code point, so that most inputs reach the binder's choice between
// parses rather than failing on the first literal.
func pieceInstance(g *Glob, s *byteSource) string {
	var sb strings.Builder
	for _, tk := range g.toks {
		switch tk.k {
		case tLit:
			sb.WriteString(tk.s)
		case tStar:
			sb.WriteString(s.fill(0, 3))
		case tQ:
			sb.WriteString(s.fill(1, 1))
		case tAlt:
			sb.WriteString(tk.alts[s.next(len(tk.alts))])
		case tCap:
			sb.WriteString(s.fill(1, 4))
		case tSegs, tMCap:
			for i, n := 0, s.next(3); i < n; i++ {
				sb.WriteString(s.fill(1, 3) + "/")
			}
		case tSegsTail, tMCapTail:
			sb.WriteString(s.fill(1, 3))
			for i, n := 0, s.next(3); i < n; i++ {
				sb.WriteString("/" + s.fill(1, 3))
			}
		}
	}
	rs := []rune(sb.String())
	if len(rs) > 0 && s.next(3) == 0 {
		i := s.next(len(rs))
		c, _ := utf8.DecodeRuneInString(fuzzPathChars[s.next(len(fuzzPathChars))])
		switch s.next(3) {
		case 0:
			rs[i] = c
		case 1:
			rs = append(rs[:i], rs[i+1:]...)
		default:
			rs = append(rs[:i], append([]rune{c}, rs[i:]...)...)
		}
	}
	return string(rs)
}

// piecePath is up to 64 random path characters, '/' included.
func piecePath(s *byteSource) string {
	var sb strings.Builder
	for i, n := 0, s.next(65); i < n; i++ {
		sb.WriteString(fuzzPathChars[s.next(len(fuzzPathChars))])
	}
	return sb.String()
}

// pieceTemplate builds a related template for a glob's captures: segments of
// literals and {name} variables (never two variables side by side, a name
// sometimes repeated), {dir} when the glob has no {**name}, the {**name}
// capture as a whole segment when it has one, and every capture used.
func pieceTemplate(s *byteSource, caps []Capture) string {
	multi := ""
	var plain []string
	for _, c := range caps {
		if c.Multi {
			multi = c.Name
		} else {
			plain = append(plain, c.Name)
		}
	}
	used := map[string]bool{}
	plainSeg := func() string {
		var sb strings.Builder
		prevVar := false
		for j, m := 0, 1+s.next(4); j < m; j++ {
			if !prevVar && len(plain) > 0 && s.next(2) == 0 {
				v := plain[s.next(len(plain))]
				used[v] = true
				sb.WriteString("{" + v + "}")
				prevVar = true
				continue
			}
			sb.WriteString(fuzzTplLits[s.next(len(fuzzTplLits))])
			prevVar = false
		}
		return sb.String()
	}
	var segs []string
	for i, n := 0, 1+s.next(3); i < n; i++ {
		switch {
		case multi != "" && s.next(3) == 0:
			segs = append(segs, "{"+multi+"}")
			used[multi] = true
		case multi == "" && s.next(4) == 0:
			segs = append(segs, "{dir}")
		default:
			segs = append(segs, plainSeg())
		}
	}
	if multi != "" && !used[multi] {
		segs = append([]string{"{" + multi + "}"}, segs...)
	}
	var last strings.Builder
	for _, v := range plain {
		if !used[v] {
			last.WriteString("t{" + v + "}")
		}
	}
	if last.Len() > 0 {
		segs = append(segs, last.String()+".x")
	} else if l := segs[len(segs)-1]; l == "{dir}" || l == "{"+multi+"}" {
		segs = append(segs, "f.x")
	}
	return strings.Join(segs, "/")
}

// templateInstance fills a template's variables to make a path near its
// shape: a repeated variable usually gets the same text again and sometimes
// different text, and {dir} or {**name} zero to two segments.
func templateInstance(tpl, multi string, s *byteSource) string {
	vals := map[string]string{}
	pick := func(v string, slashy bool) string {
		if old, ok := vals[v]; ok && s.next(3) != 0 {
			return old
		}
		var nv string
		if slashy {
			var parts []string
			for i, n := 0, s.next(3); i < n; i++ {
				parts = append(parts, s.fill(1, 2))
			}
			nv = strings.Join(parts, "/")
		} else {
			nv = s.fill(1, 3)
		}
		vals[v] = nv
		return nv
	}
	var out []string
	for _, sg := range strings.Split(tpl, "/") {
		if sg == "{dir}" || (multi != "" && sg == "{"+multi+"}") {
			if v := pick(sg[1:len(sg)-1], true); v != "" {
				out = append(out, v)
			}
			continue
		}
		var sb strings.Builder
		last := 0
		for _, m := range varRe.FindAllStringSubmatchIndex(sg, -1) {
			sb.WriteString(sg[last:m[0]])
			sb.WriteString(pick(sg[m[2]:m[3]], false))
			last = m[1]
		}
		sb.WriteString(sg[last:])
		out = append(out, sb.String())
	}
	return strings.Join(out, "/")
}

func wildcards(g *Glob) int {
	n := 0
	for _, t := range g.toks {
		switch t.k {
		case tStar, tQ, tCap, tSegs, tSegsTail, tMCap, tMCapTail:
			n++
		}
	}
	return n
}

func sameValues(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// checkCompile: Compile never panics and is deterministic; every rejection
// names the glob; an accepted glob prints (src) to a glob that compiles to the
// same thing; allowing captures changes only whether captures are accepted;
// the captures are valid, distinct names other than dir, with at most one
// {**name}.
func checkCompile(src string, allow bool) string {
	g, err := Compile(src, allow)
	g2, err2 := Compile(src, allow)
	if (err == nil) != (err2 == nil) || (err != nil && err.Error() != err2.Error()) || (err == nil && g.src() != g2.src()) {
		return fmt.Sprintf("Compile(%q, %v) is not deterministic", src, allow)
	}
	if err != nil {
		if want := fmt.Sprintf("glob %q", src); !strings.HasPrefix(err.Error(), want) {
			return fmt.Sprintf("Compile(%q, %v): error %q does not start with %s", src, allow, err, want)
		}
		return ""
	}
	if !allow {
		gc, err := Compile(src, true)
		if err != nil {
			return fmt.Sprintf("Compile(%q) accepted without captures but rejected with them: %v", src, err)
		}
		if gc.src() != g.src() {
			return fmt.Sprintf("Compile(%q): %q without captures, %q with", src, g.src(), gc.src())
		}
	} else if len(g.captures) == 0 {
		if _, err := Compile(src, false); err != nil {
			return fmt.Sprintf("Compile(%q) has no captures but is rejected as an exclude: %v", src, err)
		}
	}
	rt, err := Compile(g.src(), allow)
	if err != nil {
		return fmt.Sprintf("Compile(%q) prints as %q, which does not compile: %v", src, g.src(), err)
	}
	if rt.src() != g.src() {
		return fmt.Sprintf("Compile(%q) prints as %q, which prints as %q", src, g.src(), rt.src())
	}
	seen := map[string]bool{}
	multi := 0
	for _, c := range g.Captures() {
		if !nameRe.MatchString(c.Name) || c.Name == "dir" || seen[c.Name] {
			return fmt.Sprintf("Compile(%q): bad or repeated capture %q", src, c.Name)
		}
		seen[c.Name] = true
		if c.Multi {
			multi++
		}
	}
	if multi > 1 {
		return fmt.Sprintf("Compile(%q): %d {**name} captures", src, multi)
	}
	return ""
}

// checkBind: for an accepted glob, Bind never panics and is deterministic,
// agrees with matches, returns one value per capture (a {name} value non-empty
// and without '/'), and on inputs within the reference's bounds agrees exactly
// with refBind.
func checkBind(src, p string) string {
	g, err := Compile(src, true)
	if err != nil {
		return ""
	}
	vals, ok := g.Bind(p)
	vals2, ok2 := g.Bind(p)
	if ok != ok2 || !sameValues(vals, vals2) {
		return fmt.Sprintf("glob %q path %q: Bind is not deterministic: %q,%v then %q,%v", src, p, vals, ok, vals2, ok2)
	}
	if m := g.matches(p); m != ok {
		return fmt.Sprintf("glob %q path %q: matches = %v, Bind ok = %v", src, p, m, ok)
	}
	if ok {
		if len(vals) != len(g.captures) {
			return fmt.Sprintf("glob %q path %q: %d values for %d captures", src, p, len(vals), len(g.captures))
		}
		for i, c := range g.captures {
			if !c.Multi && (vals[i] == "" || strings.Contains(vals[i], "/")) {
				return fmt.Sprintf("glob %q path %q: {%s} = %q", src, p, c.Name, vals[i])
			}
			if !strings.Contains(p, vals[i]) {
				return fmt.Sprintf("glob %q path %q: %s = %q is not in the path", src, p, c.Name, vals[i])
			}
		}
	}
	if wildcards(g) <= refMaxWildcards && utf8.RuneCountInString(p) <= refMaxRunes {
		want, wantOK, exhausted := refBind(g, p, refBudget)
		if !exhausted && (ok != wantOK || !sameValues(vals, want)) {
			return fmt.Sprintf("glob %q path %q: Bind = %q, %v; reference = %q, %v", src, p, vals, ok, want, wantOK)
		}
	}
	if tieSeen.Load() {
		return fmt.Sprintf("glob %q path %q: Bind saw two longest candidates that bind different values", src, p)
	}
	return ""
}

// refShaped is the related shape of 04-grammar.md ("Related-shaped paths are
// not sources") written as a plain enumerator over the template text,
// independently of shapePattern: {dir} and the {**name} segment take zero or
// more whole path segments, a {name} one or more code points within a
// segment, literals themselves, and a variable's later uses must repeat the
// text of its first. It counts steps and reports exhaustion past budget.
func refShaped(tpl, multi, p string, budget int) (shaped, exhausted bool) {
	tsegs := strings.Split(tpl, "/")
	psegs := strings.Split(p, "/")
	bound := map[string]string{}
	steps := 0
	tick := func() bool {
		steps++
		if steps > budget {
			exhausted = true
		}
		return !exhausted
	}
	var segs func(ti, pi int) bool
	var text func(t, s string, rest func() bool) bool
	segs = func(ti, pi int) bool {
		if !tick() {
			return false
		}
		if ti == len(tsegs) {
			return pi == len(psegs)
		}
		ts := tsegs[ti]
		if ts == "{dir}" || (multi != "" && ts == "{"+multi+"}") {
			name := ts[1 : len(ts)-1]
			old, isBound := bound[name]
			for k := pi; k <= len(psegs) && !exhausted; k++ {
				v := strings.Join(psegs[pi:k], "/")
				if isBound && v != old {
					continue
				}
				bound[name] = v
				ok := segs(ti+1, k)
				if !isBound {
					delete(bound, name)
				}
				if ok {
					return true
				}
			}
			return false
		}
		if pi == len(psegs) {
			return false
		}
		return text(ts, psegs[pi], func() bool { return segs(ti+1, pi+1) })
	}
	// text matches the rest t of a template segment against the rest s of a
	// path segment, then calls rest.
	text = func(t, s string, rest func() bool) bool {
		if !tick() {
			return false
		}
		if t == "" {
			return s == "" && rest()
		}
		if t[0] != '{' {
			lit := t
			if i := strings.IndexByte(t, '{'); i >= 0 {
				lit = t[:i]
			}
			return strings.HasPrefix(s, lit) && text(t[len(lit):], s[len(lit):], rest)
		}
		end := strings.IndexByte(t, '}')
		name, t := t[1:end], t[end+1:]
		if old, ok := bound[name]; ok {
			return strings.HasPrefix(s, old) && text(t, s[len(old):], rest)
		}
		for i := 0; i < len(s) && !exhausted; {
			_, sz := utf8.DecodeRuneInString(s[i:])
			i += sz
			bound[name] = s[:i]
			if text(t, s[i:], rest) {
				return true
			}
		}
		delete(bound, name)
		return false
	}
	shaped = segs(0, 0)
	if exhausted {
		return false, true
	}
	return shaped, false
}

// checkTemplate builds a rule from match globs and a related template and, if
// both are accepted, checks checkRulePath on the extra paths, on instances of
// each match glob and on instances of the template, all drawn from s.
func checkTemplate(match []string, tpl string, excl bool, extra []string, s *byteSource) string {
	if len(match) == 0 || len(tpl) > fuzzMaxGlob {
		return ""
	}
	for _, m := range match {
		if len(m) > fuzzMaxGlob {
			return ""
		}
	}
	sel, err := NewSelector(match, nil)
	if err != nil {
		return ""
	}
	t, err := ParseTemplateWith(tpl, sel, Options{ExcludeRelated: excl})
	if err != nil {
		return ""
	}
	multi := multiCapture(sel)
	paths := append([]string(nil), extra...)
	for _, g := range sel.match {
		for i := 0; i < 4; i++ {
			paths = append(paths, pieceInstance(g, s))
		}
	}
	for i := 0; i < 4; i++ {
		paths = append(paths, templateInstance(tpl, multi, s))
	}
	for _, p := range paths {
		if msg := checkRulePath(sel, t, tpl, multi, excl, p); msg != "" {
			return fmt.Sprintf("match %q related %q excludeRelated=%v: %s", match, tpl, excl, msg)
		}
	}
	return ""
}

// checkRulePath checks one path against an accepted rule:
//   - RelatedShaped agrees with refShaped (on paths within its bound);
//   - SetAside is excludeRelated && RelatedShaped, and a set-aside path never
//     binds and never reaches the rule 9 comparison;
//   - Selector.Bind is deterministic, can fail only with two or more globs,
//     and with one glob and nothing set aside agrees with Glob.Bind;
//   - a bound path resolves to a clean path or an error, and every resolved
//     path is related-shaped (Gate A's property) and, with excludeRelated,
//     is not a source of its own rule.
func checkRulePath(sel *Selector, t *Template, tpl, multi string, excl bool, p string) string {
	if len(p) > fuzzMaxRulePath {
		return ""
	}
	shaped := sel.RelatedShaped(p)
	if msg := checkShape(tpl, multi, p, shaped); msg != "" {
		return msg
	}
	aside := sel.SetAside(p)
	if aside != (excl && shaped) {
		return fmt.Sprintf("path %q: SetAside = %v, RelatedShaped = %v", p, aside, shaped)
	}
	b, ok, err := sel.Bind(p)
	b2, ok2, err2 := sel.Bind(p)
	if ok != ok2 || (err == nil) != (err2 == nil) || (err != nil && err.Error() != err2.Error()) || !sameBindings(b, b2) {
		return fmt.Sprintf("path %q: Selector.Bind is not deterministic", p)
	}
	if aside && (ok || err != nil) {
		return fmt.Sprintf("path %q is set aside but Bind = %v, %v, %v", p, b, ok, err)
	}
	if err != nil && len(sel.match) == 1 {
		return fmt.Sprintf("path %q: Bind error with one match glob: %v", p, err)
	}
	if !aside && len(sel.match) == 1 {
		if _, gok := sel.match[0].Bind(p); gok != ok {
			return fmt.Sprintf("path %q: Selector.Bind ok = %v, Glob.Bind ok = %v", p, ok, gok)
		}
	}
	if !ok {
		return ""
	}
	for _, v := range t.Vars() {
		if _, has := b[v]; !has {
			return fmt.Sprintf("path %q: bindings %v lack {%s}", p, b, v)
		}
	}
	rel, err := t.Resolve(b)
	rel2, err2 := t.Resolve(b)
	if rel != rel2 || (err == nil) != (err2 == nil) {
		return fmt.Sprintf("path %q: Resolve is not deterministic", p)
	}
	if err != nil {
		return ""
	}
	if why := WhyNotClean(rel); why != "" {
		return fmt.Sprintf("path %q resolves to %q without error, but %s", p, rel, why)
	}
	relShaped := sel.RelatedShaped(rel)
	if !relShaped {
		return fmt.Sprintf("path %q (bindings %v) resolves to %q, which is not related-shaped", p, b, rel)
	}
	if msg := checkShape(tpl, multi, rel, relShaped); msg != "" {
		return msg
	}
	if excl {
		if _, rok, rerr := sel.Bind(rel); rok || rerr != nil {
			return fmt.Sprintf("path %q resolves to %q, which is a source of its own rule (ok=%v err=%v)", p, rel, rok, rerr)
		}
	}
	return ""
}

func checkShape(tpl, multi, p string, got bool) string {
	if len(p) > refShapeMaxBytes {
		return ""
	}
	want, exhausted := refShaped(tpl, multi, p, refShapeBudget)
	if !exhausted && got != want {
		return fmt.Sprintf("path %q: RelatedShaped = %v, reference = %v", p, got, want)
	}
	return ""
}

// checkBindPieces decodes a structured glob and path from data.
func checkBindPieces(data []byte) string {
	s := &byteSource{b: data}
	src := pieceGlob(s)
	g, err := Compile(src, true)
	if err != nil {
		return ""
	}
	p := pieceInstance(g, s)
	if s.next(5) == 0 {
		p = piecePath(s)
	}
	return checkBind(src, p)
}

// checkTemplatePieces decodes a structured rule from data: a glob, a template
// built for its captures, and excludeRelated (true three times in four).
func checkTemplatePieces(data []byte) string {
	s := &byteSource{b: data}
	src := pieceGlob(s)
	g, err := Compile(src, true)
	if err != nil {
		return ""
	}
	tpl := pieceTemplate(s, g.Captures())
	excl := s.next(4) != 0
	return checkTemplate([]string{src}, tpl, excl, []string{piecePath(s)}, s)
}

// splitMatch reads a fuzzed match field as up to three globs separated by
// newlines. A glob cannot contain a control character, so no glob is lost.
func splitMatch(s string) []string {
	m := strings.Split(s, "\n")
	if len(m) > 3 {
		m = m[:3]
	}
	return m
}

func FuzzCompile(f *testing.F) {
	for _, row := range loadLayer0(f) {
		for _, g := range append(append([]string(nil), row.Match...), row.Exclude...) {
			f.Add(g, true)
			f.Add(g, false)
		}
	}
	for _, p := range fuzzGlobPieces {
		f.Add(p, true)
		f.Add("src/**/"+p+".go", true)
	}
	// One of each load-time rejection family in 07's Invalid globs row.
	for _, g := range []string{
		"", "{", "}", "{a{b}}", "[x]", `a\b`, "{a,}", "{a,a}", "a**", "a{**x}", "{**x}/**",
		".", "a/../b", "a//b", "{..,a}", "{.,a}", "/a", "a/", "{a/b}", "{ts, html}", " a",
		"a\x00", "\ufeffa", "{1x}", "{dir}", "{x}/{x}", "{x}{y}", "{x}*", "{**a}/{**b}",
		"**/{x}/**", "\xff",
	} {
		f.Add(g, true)
	}
	f.Fuzz(func(t *testing.T, src string, allow bool) {
		if len(src) > fuzzMaxGlob {
			return
		}
		if msg := checkCompile(src, allow); msg != "" {
			t.Fatal(msg)
		}
	})
}

func FuzzBind(f *testing.F) {
	for _, row := range loadLayer0(f) {
		for _, g := range row.Match {
			f.Add(g, row.Path)
		}
	}
	for _, p := range fuzzGlobPieces {
		f.Add("src/"+p+".go", "src/aé日.go")
		f.Add("**/"+p+"/{**q}", "a/b-a/s.ts/x")
	}
	f.Add("src/*a*a*a*a*b", "src/"+strings.Repeat("a", 40))
	f.Add("{n}-*-*.go", "---.go")
	f.Fuzz(func(t *testing.T, src, p string) {
		if len(src) > fuzzMaxGlob || len(p) > fuzzMaxPath {
			return
		}
		if msg := checkBind(src, p); msg != "" {
			t.Fatal(msg)
		}
	})
}

func FuzzBindPieces(f *testing.F) {
	rng := rand.New(rand.NewSource(11))
	for i := 0; i < 32; i++ {
		b := make([]byte, 48)
		rng.Read(b)
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > fuzzMaxGlob {
			return
		}
		if msg := checkBindPieces(data); msg != "" {
			t.Fatal(msg)
		}
	})
}

func FuzzTemplate(f *testing.F) {
	for _, row := range loadLayer0(f) {
		if row.Related == "" {
			continue
		}
		excl := row.ExcludeRelated == nil || *row.ExcludeRelated
		f.Add(strings.Join(row.Match, "\n"), row.Related, row.Path, excl)
	}
	f.Add("src/{n}.ts", "src/{n}-{n}.ts", "src/a-a.ts", true)
	f.Add("src/{**pkg}/{name}.py", "src/{pkg}/tests/test_{name}.py", "src/a/b/tests/test_x.py", true)
	f.Add("**/{n}_test.go", "{dir}/{n}.go", "src/a_test.go", false)
	f.Add("src/{a}.ts\nlib/{a}.ts", "{dir}/{a}.spec.ts", "src/x.ts", true)
	f.Fuzz(func(t *testing.T, match, tpl, p string, excl bool) {
		if len(match) > 3*fuzzMaxGlob || len(p) > fuzzMaxRulePath {
			return
		}
		s := &byteSource{b: []byte(p)}
		if msg := checkTemplate(splitMatch(match), tpl, excl, []string{p}, s); msg != "" {
			t.Fatal(msg)
		}
	})
}

func FuzzTemplatePieces(f *testing.F) {
	rng := rand.New(rand.NewSource(13))
	for i := 0; i < 32; i++ {
		b := make([]byte, 64)
		rng.Read(b)
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > fuzzMaxGlob {
			return
		}
		if msg := checkTemplatePieces(data); msg != "" {
			t.Fatal(msg)
		}
	})
}

// TestRelatedShapeProperty is Gate A's property over random accepted rules:
// every resolved related path is related-shaped, a set-aside path never binds,
// and RelatedShaped agrees with refShaped. It uses the same structured
// generator as FuzzTemplatePieces with a fixed seed.
func TestRelatedShapeProperty(t *testing.T) {
	rng := rand.New(rand.NewSource(17))
	rules, repeated, resolved, aside := 0, 0, 0, 0
	for i := 0; i < 30000; i++ {
		data := make([]byte, 64)
		rng.Read(data)
		if msg := checkTemplatePieces(data); msg != "" {
			t.Fatal(msg)
		}
		// Count what the generator reached, so a generator that stops
		// producing accepted rules fails instead of passing vacuously.
		s := &byteSource{b: data}
		src := pieceGlob(s)
		g, err := Compile(src, true)
		if err != nil {
			continue
		}
		tpl := pieceTemplate(s, g.Captures())
		excl := s.next(4) != 0
		sel, err := NewSelector([]string{src}, nil)
		if err != nil {
			continue
		}
		tp, err := ParseTemplateWith(tpl, sel, Options{ExcludeRelated: excl})
		if err != nil {
			continue
		}
		rules++
		if sel.shape.repeated {
			repeated++
		}
		for k := 0; k < 4; k++ {
			p := templateInstance(tpl, multiCapture(sel), s)
			if sel.SetAside(p) {
				aside++
			}
			p = pieceInstance(g, s)
			if b, ok, _ := sel.Bind(p); ok {
				if _, err := tp.Resolve(b); err == nil {
					resolved++
				}
			}
		}
	}
	t.Logf("%d accepted rules (%d with a repeated variable), %d resolved paths, %d set-aside template instances", rules, repeated, resolved, aside)
	if rules < 3000 || repeated < 300 || resolved < 3000 || aside < 1000 {
		t.Fatalf("generator too weak: %d rules, %d repeated, %d resolved, %d set aside", rules, repeated, resolved, aside)
	}
}

func multiCapture(sel *Selector) string {
	for _, c := range sel.caps {
		if c.Multi {
			return c.Name
		}
	}
	return ""
}

// TestFuzzPropertiesCatchMutations runs the fuzz properties on their seeds and
// on fixed-seed structured inputs with each planted bug enabled, and requires
// the property that can observe the bug to fail. Gate A's resolved-is-shaped
// property and the set-aside consistency checks observe none of the planted
// bugs (each bug changes both sides alike); refShaped and refBind are what
// catch them.
func TestFuzzPropertiesCatchMutations(t *testing.T) {
	rows := loadLayer0(t)
	bindInputs := func(yield func(string) bool) {
		for _, row := range rows {
			for _, g := range row.Match {
				if msg := checkBind(g, row.Path); msg != "" && !yield(msg) {
					return
				}
			}
		}
		rng := rand.New(rand.NewSource(11))
		for i := 0; i < 5000; i++ {
			b := make([]byte, 48)
			rng.Read(b)
			if msg := checkBindPieces(b); msg != "" && !yield(msg) {
				return
			}
		}
	}
	templateInputs := func(yield func(string) bool) {
		for _, row := range rows {
			if row.Related == "" {
				continue
			}
			excl := row.ExcludeRelated == nil || *row.ExcludeRelated
			s := &byteSource{b: []byte(row.Path)}
			if msg := checkTemplate(row.Match, row.Related, excl, []string{row.Path}, s); msg != "" && !yield(msg) {
				return
			}
		}
		rng := rand.New(rand.NewSource(17))
		for i := 0; i < 5000; i++ {
			b := make([]byte, 64)
			rng.Read(b)
			if msg := checkTemplatePieces(b); msg != "" && !yield(msg) {
				return
			}
		}
	}
	firstFailure := func(inputs func(func(string) bool)) string {
		first := ""
		inputs(func(msg string) bool { first = msg; return false })
		return first
	}
	if msg := firstFailure(bindInputs); msg != "" {
		t.Fatalf("bind properties fail without a mutation: %s", msg)
	}
	if msg := firstFailure(templateInputs); msg != "" {
		t.Fatalf("template properties fail without a mutation: %s", msg)
	}
	cases := []struct {
		name   string
		set    func(bool)
		bind   bool // checkBind must catch it
		shapes bool // checkTemplate must catch it
	}{
		{"qByte", func(v bool) { mut.qByte = v }, true, false},
		{"shortest", func(v bool) { mut.shortest = v }, true, false},
		{"shapeIndependent", func(v bool) { mut.shapeIndependent = v }, false, true},
	}
	for _, c := range cases {
		func() {
			tie := tieSeen.Load()
			c.set(true)
			defer func() {
				c.set(false)
				tieSeen.Store(tie) // a mutated Bind may record a tie; it is not a real one
			}()
			b, s := firstFailure(bindInputs), firstFailure(templateInputs)
			t.Logf("mutation %s: bind properties: %q; template properties: %q", c.name, b, s)
			if c.bind && b == "" {
				t.Errorf("mutation %s survived the bind properties", c.name)
			}
			if c.shapes && s == "" {
				t.Errorf("mutation %s survived the template properties", c.name)
			}
		}()
	}
}
