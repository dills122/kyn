package glob

import (
	"math/rand"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

// refBudget is the work budget, in walk steps, for each reference call in the
// differential test. A pair that exhausts it fails as inconclusive.
const refBudget = 200000

// TestAgreesWithReference checks Bind against the enumerating reference on
// random accepted globs and paths, including non-ASCII text and overlapping
// alternatives, and on every layer 0 row that has no related template.
func TestAgreesWithReference(t *testing.T) {
	rng := rand.New(rand.NewSource(11))
	pieces := []string{"a", "b", "-", ".", "é", "日", "*", "?", "{x}", "{y}", "{z}", "{a,ab}", "{ts,s.ts}", "{-,a-}"}
	wild := map[string]bool{"*": true, "?": true, "{x}": true, "{y}": true, "{z}": true}
	pathChars := []string{"a", "b", "-", ".", "é", "日", "/"}

	genGlob := func() string {
		var segs []string
		wilds := 0
		for i, n := 0, 1+rng.Intn(4); i < n; i++ {
			switch rng.Intn(6) {
			case 0:
				segs = append(segs, "**")
				wilds++
			case 1:
				segs = append(segs, "{**p}")
				wilds++
			default:
				var sb strings.Builder
				for j, m := 0, 1+rng.Intn(4); j < m; j++ {
					pc := pieces[rng.Intn(len(pieces))]
					if wild[pc] {
						wilds++
					}
					sb.WriteString(pc)
				}
				segs = append(segs, sb.String())
			}
		}
		if wilds > 8 {
			return ""
		}
		return strings.Join(segs, "/")
	}
	// fill returns min to max random path characters, never a /.
	fill := func(min, max int) string {
		var sb strings.Builder
		for i, n := 0, min+rng.Intn(max-min+1); i < n; i++ {
			sb.WriteString(pathChars[rng.Intn(len(pathChars)-1)])
		}
		return sb.String()
	}
	// instance builds a path the glob is likely to match, so that most pairs
	// reach the binder's choice between parses rather than failing early.
	instance := func(g *Glob) string {
		var sb strings.Builder
		for _, tk := range g.toks {
			switch tk.k {
			case tLit:
				sb.WriteString(tk.s)
			case tStar:
				sb.WriteString(fill(0, 3))
			case tQ:
				sb.WriteString(fill(1, 1))
			case tAlt:
				sb.WriteString(tk.alts[rng.Intn(len(tk.alts))])
			case tCap:
				sb.WriteString(fill(1, 4))
			case tSegs, tMCap:
				for i, n := 0, rng.Intn(3); i < n; i++ {
					sb.WriteString(fill(1, 3) + "/")
				}
			case tSegsTail, tMCapTail:
				sb.WriteString(fill(1, 3))
				for i, n := 0, rng.Intn(3); i < n; i++ {
					sb.WriteString("/" + fill(1, 3))
				}
			}
		}
		rs := []rune(sb.String())
		// Sometimes perturb one code point, to land near a match.
		if len(rs) > 0 && rng.Intn(3) == 0 {
			i := rng.Intn(len(rs))
			c, _ := utf8.DecodeRuneInString(pathChars[rng.Intn(len(pathChars))])
			switch rng.Intn(3) {
			case 0:
				rs[i] = c
			case 1:
				rs = append(rs[:i], rs[i+1:]...)
			default:
				rs = append(rs[:i], append([]rune{c}, rs[i:]...)...)
			}
		}
		if len(rs) > 64 {
			rs = rs[:64]
		}
		return string(rs)
	}
	random := func() string {
		var sb strings.Builder
		for i, n := 0, rng.Intn(65); i < n; i++ {
			sb.WriteString(pathChars[rng.Intn(len(pathChars))])
		}
		return sb.String()
	}

	check := func(g *Glob, p string) bool {
		t.Helper()
		want, wantOK, exhausted := refBind(g, p, refBudget)
		if exhausted {
			t.Fatalf("inconclusive: glob %q path %q exhausted the reference budget", g.src(), p)
		}
		got, gotOK := g.Bind(p)
		if gotOK != wantOK || !reflect.DeepEqual(got, want) {
			t.Fatalf("glob %q path %q: Bind = %q, %v; reference = %q, %v", g.src(), p, got, gotOK, want, wantOK)
		}
		return wantOK
	}

	accepted, pairs, matched := 0, 0, 0
	for attempts := 0; accepted < 20000 && attempts < 1000000; attempts++ {
		src := genGlob()
		if src == "" {
			continue
		}
		g, err := Compile(src, true)
		if err != nil {
			continue
		}
		accepted++
		for k := 0; k < 25; k++ {
			p := random()
			if k%5 != 0 {
				p = instance(g)
			}
			pairs++
			if check(g, p) {
				matched++
			}
		}
	}
	if accepted < 5000 {
		t.Fatalf("only %d accepted globs; the generator is too strict to test anything", accepted)
	}
	if matched < pairs/4 {
		t.Fatalf("only %d of %d pairs matched; the generator rarely reaches the binder's choice", matched, pairs)
	}

	// 07-conformance.md, Gate A: every layer 0 row is also checked against the
	// reference. Rows with a related template exercise the selector, not Bind.
	rows := 0
	for _, row := range loadLayer0(t) {
		if row.Related != "" {
			continue
		}
		for _, m := range row.Match {
			g, err := Compile(m, true)
			if err != nil {
				continue
			}
			rows++
			check(g, row.Path)
		}
	}
	if rows == 0 {
		t.Fatal("no layer 0 row was checked against the reference")
	}
	t.Logf("%d accepted globs, %d pairs, %d matched; %d layer 0 globs", accepted, pairs, matched, rows)

	if tieSeen.Load() {
		t.Fatal("Bind saw two longest candidates that bind different values")
	}
}
