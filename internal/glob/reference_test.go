package glob

import (
	"math/rand"
	"strings"
	"testing"
	"unicode/utf8"
)

// The reference matcher: the normative definition of binding in 04-grammar.md,
// kept as a test oracle. It enumerates every way the glob can match p and takes
// the parse whose captures are longest in code points, first capture first. It
// is exponential on adversarial globs, so every call has a work budget of walk
// steps, and a call that exhausts it reports so instead of answering
// (07-conformance.md: an oracle only on bounded inputs).

// refWalk calls visit with the captured values of every way the glob matches
// p, until it has taken budget steps (one per call of walk). The slice is
// reused between calls; visit must copy what it keeps. It reports whether the
// budget ran out, in which case the parses visited are incomplete.
func refWalk(g *Glob, p string, budget int, visit func([]string)) (exhausted bool) {
	var caps []string
	steps := 0
	var walk func(ti, pos int)
	walk = func(ti, pos int) {
		if exhausted {
			return
		}
		if steps++; steps > budget {
			exhausted = true
			return
		}
		if ti == len(g.toks) {
			if pos == len(p) {
				visit(caps)
			}
			return
		}
		t := g.toks[ti]
		switch t.k {
		case tLit:
			if strings.HasPrefix(p[pos:], t.s) {
				walk(ti+1, pos+len(t.s))
			}
		case tStar:
			for end := pos; ; {
				walk(ti+1, end)
				if end >= len(p) || p[end] == '/' {
					break
				}
				_, sz := utf8.DecodeRuneInString(p[end:])
				end += sz
			}
		case tQ:
			if pos < len(p) && p[pos] != '/' {
				_, sz := utf8.DecodeRuneInString(p[pos:])
				walk(ti+1, pos+sz)
			}
		case tAlt:
			for _, a := range t.alts {
				if strings.HasPrefix(p[pos:], a) {
					walk(ti+1, pos+len(a))
				}
			}
		case tCap:
			for end := pos; end < len(p) && p[end] != '/'; {
				_, sz := utf8.DecodeRuneInString(p[end:])
				end += sz
				caps = append(caps, p[pos:end])
				walk(ti+1, end)
				caps = caps[:len(caps)-1]
			}
		case tSegs, tMCap:
			push := func(v string) {
				if t.k == tMCap {
					caps = append(caps, v)
				}
			}
			pop := func() {
				if t.k == tMCap {
					caps = caps[:len(caps)-1]
				}
			}
			push("")
			walk(ti+1, pos)
			pop()
			cur := pos
			for {
				idx := strings.IndexByte(p[cur:], '/')
				if idx <= 0 {
					break
				}
				cur += idx + 1
				push(p[pos : cur-1])
				walk(ti+1, cur)
				pop()
			}
		case tSegsTail:
			if pos < len(p) {
				walk(ti+1, len(p))
			}
		case tMCapTail:
			if pos < len(p) {
				caps = append(caps, p[pos:])
				walk(ti+1, len(p))
				caps = caps[:len(caps)-1]
			}
		}
	}
	walk(0, 0)
	return exhausted
}

// refParses returns the captured values of every way the glob matches p, in
// enumeration order, or exhausted if the budget ran out first.
func refParses(g *Glob, p string, budget int) (parses [][]string, exhausted bool) {
	exhausted = refWalk(g, p, budget, func(c []string) {
		parses = append(parses, append([]string(nil), c...))
	})
	if exhausted {
		return nil, true
	}
	return parses, false
}

// refBind returns the binding: the values of the parse whose captures are
// longest, first capture first, and ok=false when the glob does not match p.
// Among parses of equal lengths the first enumerated wins; TestBindingIsTotal
// checks that accepted globs have no such tie with different values.
func refBind(g *Glob, p string, budget int) (vals []string, ok, exhausted bool) {
	var best []string
	exhausted = refWalk(g, p, budget, func(c []string) {
		if !ok || refCmpLen(c, best) > 0 {
			best, ok = append(best[:0], c...), true
		}
	})
	if exhausted || !ok {
		return nil, false, exhausted
	}
	return best, true, false
}

// refCmpLen compares two parses by capture length in code points, first
// capture first: 1 if a is longer, -1 if b is, 0 if every capture is the same
// length.
func refCmpLen(a, b []string) int {
	for i := range a {
		la, lb := utf8.RuneCountInString(a[i]), utf8.RuneCountInString(b[i])
		if la != lb {
			if la > lb {
				return 1
			}
			return -1
		}
	}
	return 0
}

func sameCaps(a, b []string) bool {
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Binding is total: no accepted glob has two longest parses that bind different
// values. The rejection of a capture between two ** is what guarantees it, so
// this generates random globs, keeps the accepted ones, and looks for a counter
// example.
func TestBindingIsTotal(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	pieces := []string{"a", "b", "-", ".", "*", "?", "{x}", "{y}", "{a,b}"}
	segs := func() string {
		var sb strings.Builder
		for i := 0; i < 1+rng.Intn(4); i++ {
			sb.WriteString(pieces[rng.Intn(len(pieces))])
		}
		return sb.String()
	}
	globs := 0
	for i := 0; i < 20000; i++ {
		var parts []string
		for j := 0; j < 1+rng.Intn(5); j++ {
			switch rng.Intn(6) {
			case 0:
				parts = append(parts, "**")
			case 1:
				parts = append(parts, "{**p}")
			default:
				parts = append(parts, segs())
			}
		}
		g, err := Compile(strings.Join(parts, "/"), true)
		if err != nil {
			continue
		}
		globs++
		for k := 0; k < 25; k++ {
			var ps []string
			for j := 0; j < 1+rng.Intn(5); j++ {
				var sb strings.Builder
				for q := 0; q < 1+rng.Intn(5); q++ {
					sb.WriteByte("ab-."[rng.Intn(4)])
				}
				ps = append(ps, sb.String())
			}
			p := strings.Join(ps, "/")
			all, exhausted := refParses(g, p, 1000000)
			if exhausted {
				t.Fatalf("inconclusive: glob %q path %q exhausted the reference budget", g.src(), p)
			}
			if len(all) == 0 {
				continue
			}
			best := all[0]
			for _, c := range all[1:] {
				if refCmpLen(c, best) > 0 {
					best = c
				}
			}
			for _, c := range all {
				if refCmpLen(c, best) == 0 && !sameCaps(c, best) {
					t.Fatalf("glob %q on %q: two longest parses bind %q and %q", g.src(), p, best, c)
				}
			}
		}
	}
	if globs < 1000 {
		t.Fatalf("only %d accepted globs; the generator is too strict to test anything", globs)
	}
}

// The budget is real: a call that needs more steps than it is given reports
// exhaustion instead of an answer.
func TestReferenceBudget(t *testing.T) {
	g, err := Compile("*a*a*a*a*b", false)
	if err != nil {
		t.Fatal(err)
	}
	p := strings.Repeat("a", 40)
	if _, ok, exhausted := refBind(g, p, 1000); !exhausted || ok {
		t.Fatalf("refBind with a small budget: ok=%v exhausted=%v, want exhausted", ok, exhausted)
	}
	if parses, exhausted := refParses(g, p, 1000); !exhausted || parses != nil {
		t.Fatalf("refParses with a small budget: %d parses, exhausted=%v, want exhausted", len(parses), exhausted)
	}
	if _, ok, exhausted := refBind(g, "aaaab", 1000); exhausted || !ok {
		t.Fatalf("refBind on a small input: ok=%v exhausted=%v, want a match", ok, exhausted)
	}
}
