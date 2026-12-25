package glob

import (
	"strings"
	"unicode/utf8"
)

// matchSegs and matchParts are the backtracking related-shape matcher that
// production used before the memoized search: it compares every occurrence of
// a variable directly. TestShapeAgreesWithBacktracking uses it as the oracle.
// It is exponential in the worst case, so it stays in the tests.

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
