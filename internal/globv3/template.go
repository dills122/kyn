package globv3

import (
	"fmt"
	"path"
	"regexp"
	"strings"
)

var varRe = regexp.MustCompile(`\{([^{}]*)\}`)

// Selector is the match and exclude globs of one rule, checked together.
type Selector struct {
	match    []*Glob
	matchSrc []string
	exclude  []*Glob
	caps     []Capture
	shape    *regexp.Regexp // set by ParseTemplate: the rule's related-shaped paths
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
// characters within a segment. Such a path is never a source of the rule
// (04-grammar.md, "Related-shaped paths are not sources"). It is false until
// ParseTemplate has attached a template to the selector.
func (s *Selector) RelatedShaped(p string) bool {
	return s.shape != nil && s.shape.MatchString(p+"/")
}

// Bind applies exclude and the related shape, then every match glob, and
// returns the variables path binds. ok is false when the path is excluded,
// related-shaped or unmatched. A path that two match globs bind differently is
// an error (rule 9).
func (s *Selector) Bind(p string) (b Bindings, ok bool, err error) {
	if s.RelatedShaped(p) {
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
		vals, hit := g.Bind(p)
		if !hit {
			continue
		}
		v := Bindings{"dir": path.Dir(p)}
		if v["dir"] == "." {
			v["dir"] = ""
		}
		for i, c := range g.captures {
			v[c.Name] = vals[i]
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

// ParseTemplate validates a related template against the rule's selector: the
// template is a clean-looking relative path with no wildcard, uses only {dir}
// and captured names, never two variables side by side, at most one variable
// that can contain a slash, whole segments for {dir} and {**name}, and every
// capture is used. A template spelled exactly like one of the match globs is
// rejected: every source would be related-shaped, so the rule could never have
// an instance. On success the template's shape is attached to the selector, so
// related-shaped paths stop being sources.
func ParseTemplate(tpl string, s *Selector) (*Template, error) {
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
	for _, m := range s.matchSrc {
		if m == tpl {
			return nil, fmt.Errorf("related %q is the same as a match glob, so the rule would watch a file against itself and never have an instance; forbidding edits to a file is not expressible in v3.0", tpl)
		}
	}
	t := &Template{src: tpl, vars: vars}
	s.shape = shapeRegexp(tpl, multi)
	return t, nil
}

// shapeRegexp compiles the related shape. It is matched against a path with a
// "/" appended, so every segment, the last included, ends in a slash.
func shapeRegexp(tpl, multi string) *regexp.Regexp {
	var b strings.Builder
	b.WriteString("^")
	for _, sg := range strings.Split(tpl, "/") {
		if sg == "{dir}" || (multi != "" && sg == "{"+multi+"}") {
			b.WriteString("(?:[^/]+/)*")
			continue
		}
		last := 0
		for _, m := range varRe.FindAllStringIndex(sg, -1) {
			b.WriteString(regexp.QuoteMeta(sg[last:m[0]]))
			b.WriteString("[^/]+")
			last = m[1]
		}
		b.WriteString(regexp.QuoteMeta(sg[last:]))
		b.WriteString("/")
	}
	b.WriteString("$")
	return regexp.MustCompile(b.String())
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
