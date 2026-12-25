package glob

import (
	"math/rand/v2"
	"strings"
	"testing"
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

// shapeOracle is matchSegs on a whole path.
func shapeOracle(sp *shapePattern, p string) bool {
	return sp.matchSegs(0, strings.Split(p, "/"), map[string]string{})
}

// mustShape builds the shape of a valid template; multi names the {**name}
// capture, or is empty.
func mustShape(t *testing.T, tpl, multi string) *shapePattern {
	t.Helper()
	vars, err := templateVars(tpl)
	if err != nil {
		t.Fatalf("related %q: %v", tpl, err)
	}
	if err := wholeSegments(tpl, multi); err != nil {
		t.Fatalf("related %q: %v", tpl, err)
	}
	if containsString(vars, "dir") && multi != "" && containsString(vars, multi) {
		t.Fatalf("related %q uses {dir} and {%s}", tpl, multi)
	}
	return newShape(tpl, multi)
}

// TestShapeAgreesConsistentFill checks the memoized search against matchSegs
// where TestShapeAgreesWithBacktracking rarely looks: paths that give a
// repeated variable the same value at every use, with literals drawn from the
// same few characters as the values, so the free variables between two uses
// have many places to end. It has three parts: rows that once separated a
// wrong search from the oracle, random consistent fills, and every path up to
// a small length over a two- and a three-letter alphabet.
func TestShapeAgreesConsistentFill(t *testing.T) {
	pairs, matched := 0, 0
	check := func(sp *shapePattern, tpl, p string) bool {
		t.Helper()
		pairs++
		want := shapeOracle(sp, p)
		if got := sp.match(p); got != want {
			t.Fatalf("related %q, path %q: shape match = %v, backtracking = %v", tpl, p, got, want)
		}
		if want {
			matched++
		}
		return want
	}

	// Fixed rows: each once told a plausible search bug from the oracle.
	for _, row := range []struct {
		tpl, multi, path string
		want             bool
	}{
		// The last free variable must try every end, not just the first.
		{"{a}-{b}-{c}-{b}-{a}", "", "aaa---a----aaa", true},
		// Occurrences of the bound value may overlap.
		{"a-a{a}./{b}a-{c}--{a}./a{a}a", "", "a-a---./a-éa--aa-----./a---a", true},
		// A free variable never ends past its own segment.
		{"{dir}/.{a}x{a}/{dir}/{b}x{a}.{a}", "", ".xxx/./\xe6-xx.x", false},
		// A free variable after the last use: a longer {a} finds its second
		// use earlier, so {z} is tried from a later start before an earlier
		// one, and the earlier start must still try the end at the later one.
		{"{a}-{b}-{a}.{z}-", "", ".--a-.-..-", true},
	} {
		sp := mustShape(t, row.tpl, row.multi)
		if got := check(sp, row.tpl, row.path); got != row.want {
			t.Fatalf("related %q, path %q: backtracking = %v, want %v", row.tpl, row.path, got, row.want)
		}
	}

	// Random templates, filled consistently.
	rng := rand.New(rand.NewPCG(11, 0))
	pieces := []string{"-", "--", "-a", "a-", ".", "a", "é", "{x}", "{y}", "{z}", "{x}", "{y}"}
	valChars := []string{"a", "-", ".", "é", "a", "-"}
	fill := func(lo, hi int) string {
		var sb strings.Builder
		for i, n := 0, lo+rng.IntN(hi-lo+1); i < n; i++ {
			sb.WriteString(valChars[rng.IntN(len(valChars))])
		}
		return sb.String()
	}
	templates := 0
	for attempts := 0; templates < 1500 && attempts < 100000; attempts++ {
		multi := ""
		if rng.IntN(2) == 0 {
			multi = "p"
		}
		var segs []string
		for i, n := 0, 1+rng.IntN(4); i < n; i++ {
			switch {
			case rng.IntN(4) == 0:
				segs = append(segs, "{dir}")
			case multi != "" && rng.IntN(4) == 0:
				segs = append(segs, "{p}")
			default:
				var sb strings.Builder
				for j, m := 0, 1+rng.IntN(6); j < m; j++ {
					sb.WriteString(pieces[rng.IntN(len(pieces))])
				}
				segs = append(segs, sb.String())
			}
		}
		tpl := strings.Join(segs, "/")
		vars, err := templateVars(tpl)
		if err != nil || wholeSegments(tpl, multi) != nil {
			continue
		}
		if containsString(vars, "dir") && containsString(vars, "p") {
			continue
		}
		sp := newShape(tpl, multi)
		if !sp.repeated {
			continue
		}
		templates++
		for k := 0; k < 30; k++ {
			vals := map[string]string{}
			var parts []string
			for _, sg := range sp.segs {
				if sg.multi != "" {
					v, ok := vals[sg.multi]
					if !ok {
						var ss []string
						for i, n := 0, rng.IntN(3); i < n; i++ {
							ss = append(ss, fill(0, 2)) // empty segments too
						}
						v = strings.Join(ss, "/")
						vals[sg.multi] = v
					}
					if v != "" || rng.IntN(2) == 0 {
						parts = append(parts, v)
					}
					continue
				}
				var sb strings.Builder
				for _, pt := range sg.parts {
					if pt.v == "" {
						sb.WriteString(pt.lit)
						continue
					}
					v, ok := vals[pt.v]
					if !ok {
						v = fill(1, 4)
						vals[pt.v] = v
					}
					sb.WriteString(v)
				}
				parts = append(parts, sb.String())
			}
			p := strings.Join(parts, "/")
			if k%3 == 2 && p != "" { // a near miss
				i := rng.IntN(len(p))
				if rng.IntN(2) == 0 {
					p = p[:i] + valChars[rng.IntN(len(valChars))] + p[i:]
				} else {
					p = p[:i] + p[i+1:]
				}
			}
			check(sp, tpl, p)
		}
	}
	if templates < 1000 {
		t.Fatalf("only %d templates with a repeated variable; the generator is too strict", templates)
	}

	// Every path up to a small length, on templates with free variables
	// before, between and after the uses of a repeated variable.
	sweep := []struct{ tpl, multi string }{
		{"{a}-{b}-{c}-{a}", ""},
		{"{a}-{b}-{c}-{b}-{a}", ""},
		{"{a}-{b}a{c}-{a}", ""},
		{"{y}-{a}-{b}-{a}", ""},
		{"{a}-{a}-{b}-{c}", ""},
		{"{a}-{a}a{b}-{c}a", ""},
		{"{dir}/{a}-{b}-{a}", ""},
		{"{a}-{b}/{c}-{a}", ""},
		{"{a}/{b}-{a}/{c}", ""},
		{"{p}/{a}-{b}-{a}/{p}", "p"},
		{"{dir}/a/{dir}/{a}-{a}", ""},
		{"{a}-{b}-{a}a{z}-", ""},
	}
	var paths [][]string
	for _, alpha := range []struct {
		chars string
		max   int
	}{{"a-", 9}, {"a-/", 7}} {
		level := []string{""}
		var all []string
		for n := 0; n <= alpha.max; n++ {
			all = append(all, level...)
			var next []string
			for _, p := range level {
				for _, c := range alpha.chars {
					next = append(next, p+string(c))
				}
			}
			level = next
		}
		paths = append(paths, all)
	}
	for _, row := range sweep {
		sp := mustShape(t, row.tpl, row.multi)
		for _, ps := range paths {
			for _, p := range ps {
				check(sp, row.tpl, p)
			}
		}
	}
	if matched < pairs/20 {
		t.Fatalf("only %d of %d pairs matched; the fill rarely reaches a match", matched, pairs)
	}
	t.Logf("%d random templates, %d pairs, %d matched", templates, pairs, matched)
}
