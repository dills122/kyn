package glob

import (
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"
)

// templateVars returns the distinct variables a related template uses, in
// order of first appearance, or an error for anything that is not a variable.
func templateVars(tpl string) ([]string, error) {
	if tpl == "" {
		return nil, fmt.Errorf("related must not be empty")
	}
	if !utf8.ValidString(tpl) {
		return nil, fmt.Errorf("related %q is not valid UTF-8", tpl)
	}
	if strings.HasPrefix(tpl, "/") {
		return nil, fmt.Errorf("related %q must be a relative path", tpl)
	}
	if strings.HasSuffix(tpl, "/") {
		return nil, fmt.Errorf("related %q must name a file, not end with /", tpl)
	}
	if strings.Contains(tpl, `\`) {
		return nil, fmt.Errorf("related %q contains a backslash", tpl)
	}
	if strings.Contains(tpl, "//") {
		return nil, fmt.Errorf("related %q has an empty path segment (//)", tpl)
	}
	if hasHidden(tpl) {
		return nil, fmt.Errorf("related %q contains a control character or a byte order mark", tpl)
	}
	for i, seg := range strings.Split(tpl, "/") {
		if edgeBlank(seg) {
			return nil, fmt.Errorf("related %q: segment %q has leading or trailing whitespace", tpl, seg)
		}
		if i == 0 && driveRe.MatchString(seg) {
			return nil, fmt.Errorf("related %q: its first segment looks like a Windows drive", tpl)
		}
	}
	if strings.ContainsAny(strings.NewReplacer("{", "", "}", "").Replace(tpl), "*?") {
		return nil, fmt.Errorf("related %q contains a wildcard (* or ?); it names exactly one path", tpl)
	}
	for _, seg := range strings.Split(tpl, "/") {
		if seg == ".." || seg == "." {
			return nil, fmt.Errorf("related %q contains \"%s\"", tpl, seg)
		}
	}
	if strings.Contains(tpl, "}{") {
		return nil, fmt.Errorf("related %q has adjacent variables; put literal text between them", tpl)
	}
	rest := varRe.ReplaceAllString(tpl, "")
	if strings.ContainsAny(rest, "{}") {
		return nil, fmt.Errorf("related %q has an unmatched brace", tpl)
	}
	var vars []string
	seen := map[string]bool{}
	for _, m := range varRe.FindAllStringSubmatch(tpl, -1) {
		if strings.IndexFunc(m[1], isBlank) >= 0 {
			return nil, fmt.Errorf("related %q: whitespace inside {}: %q", tpl, "{"+m[1]+"}")
		}
		if !nameRe.MatchString(m[1]) {
			return nil, fmt.Errorf("related %q: %q is not a variable", tpl, "{"+m[1]+"}")
		}
		if !seen[m[1]] {
			seen[m[1]] = true
			vars = append(vars, m[1])
		}
	}
	return vars, nil
}

// wholeSegments requires {dir} and the {**name} capture to fill a whole path
// segment of related, and requires related to contain something else, so it can
// never resolve to nothing. Without this, "{dir}.md" becomes ".md" at the root.
func wholeSegments(tpl, multi string) error {
	bare := 0
	segs := strings.Split(tpl, "/")
	for _, sg := range segs {
		hasSlashy := strings.Contains(sg, "{dir}") || (multi != "" && strings.Contains(sg, "{"+multi+"}"))
		if !hasSlashy {
			bare++
			continue
		}
		if sg != "{dir}" && sg != "{"+multi+"}" {
			return fmt.Errorf("related %q: {dir} and {**name} must fill a whole path segment, because either can be empty", tpl)
		}
	}
	if bare == 0 {
		return fmt.Errorf("related %q is made only of {dir} and {**name}, so it can resolve to nothing; add a file name", tpl)
	}
	return nil
}

// aloneWhenRepeated requires a variable that related uses more than once to be
// the only variable in every segment that contains it. The related shape has to
// find one value that every use repeats; with another variable beside a
// repeated one, that search grows with the cube of the path length. The first
// offending segment is reported, so the message is stable.
func aloneWhenRepeated(tpl string) error {
	uses := map[string]int{}
	for _, m := range varRe.FindAllStringSubmatch(tpl, -1) {
		uses[m[1]]++
	}
	for _, sg := range strings.Split(tpl, "/") {
		vars := varRe.FindAllStringSubmatch(sg, -1)
		for _, m := range vars {
			if uses[m[1]] < 2 {
				continue
			}
			for _, other := range vars {
				if other[1] != m[1] {
					return fmt.Errorf("related %q: {%s} is used more than once, so it must be the only variable in every segment that contains it, and segment %q also holds {%s}", tpl, m[1], sg, other[1])
				}
			}
		}
	}
	return nil
}

func sortedStrings(s []string) []string {
	c := append([]string(nil), s...)
	sort.Strings(c)
	return c
}

func containsString(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

func sameBindings(a, b Bindings) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			return false
		}
	}
	return true
}
