package glob

import (
	"strings"
	"sync/atomic"
	"unicode/utf8"
)

// tieSeen is a test hook: Bind sets it when two longest candidates for a
// capture bind different values, which Compile's rules make unreachable. Such
// a tie would make Bind diverge from the definition (a later capture could
// prefer the other end). It cannot happen because Compile's rules make
// equal-length candidates for a capture share their start, so they have the
// same value.
var tieSeen atomic.Bool

// mut plants known bugs for TestMutationsAreCaught. The zero value is the
// correct behavior. Tests set the flags sequentially, never concurrently, and
// restore them; production code only reads them.
var mut struct{ qByte, shortest, shapeIndependent bool }

// qNext is where a '?' at pos ends: one code point, or one byte under the
// qByte mutation.
func (b *binder) qNext(pos int) int {
	if mut.qByte {
		return pos + 1
	}
	return b.next[pos]
}

// Bind returns the values of the glob's captures on p, in capture order, and
// ok=false when the glob does not match p. The values are the binding of
// 04-grammar.md: of every way the glob matches p, the one whose captures are
// longest in code points, first capture first. reference_test.go keeps that
// definition as an enumerating oracle; Bind computes the same answer without
// enumerating parses, in a number of linear sweeps over p that grows with the
// number of tokens.
//
// A backward pass computes, for every token index i and byte offset pos, whether
// toks[i:] can consume p[pos:]. A forward pass then carries the set of offsets
// a binding can have reached, token by token. At each capture it pairs every
// end offset that can finish the match with the earliest start that reaches it
// (the longest value ending there), keeps the ends whose value is longest, and
// continues from those.
func (g *Glob) Bind(p string) ([]string, bool) {
	b := newBinder(g, p)
	if !b.can[0][0] {
		return nil, false
	}
	cur := b.set(0)
	from := 0
	var out []string
	for ci, t := range g.toks {
		if t.k != tCap && t.k != tMCap && t.k != tMCapTail {
			continue
		}
		cur = b.advance(cur, from, ci)
		v, ends := b.capture(cur, ci)
		if ends == nil {
			return nil, false
		}
		out = append(out, v)
		cur, from = ends, ci+1
	}
	cur = b.advance(cur, from, len(g.toks))
	if !cur[len(p)] {
		return nil, false
	}
	return out, true
}

// binder holds the position tables for one Bind call. Every table has an entry
// for each byte offset 0..len(p), not only rune starts: transitions from a rune
// start only reach rune starts, but the tables do not depend on that.
type binder struct {
	toks []token
	p    string
	n    int
	// next[pos] is the offset after the code point that starts at pos, as
	// utf8.DecodeRuneInString steps (one byte on a byte that does not start a
	// valid encoding). next[n] is unused.
	next []int
	// seg[pos] is the offset after the next '/' at or after pos when the text
	// between them is non-empty, so a whole segment starting at pos ends there;
	// -1 when there is no such segment.
	seg []int
	// runes[pos] is the number of code points before pos, so a value p[q:e] is
	// runes[e]-runes[q] long. Inside a multi-byte encoding it is the index of
	// the code point that contains pos.
	runes []int
	// can[i][pos] reports whether toks[i:] can consume p[pos:].
	can [][]bool
}

func newBinder(g *Glob, p string) *binder {
	n := len(p)
	b := &binder{toks: g.toks, p: p, n: n,
		next:  make([]int, n+1),
		seg:   make([]int, n+1),
		runes: make([]int, n+1),
	}
	for pos := 0; pos < n; pos++ {
		_, sz := utf8.DecodeRuneInString(p[pos:])
		b.next[pos] = pos + sz
	}
	b.next[n] = n
	for pos, r := 0, 0; ; r++ {
		b.runes[pos] = r
		if pos == n {
			break
		}
		for q := pos + 1; q < b.next[pos]; q++ {
			b.runes[q] = r
		}
		pos = b.next[pos]
	}
	slash := -1
	for pos := n; pos >= 0; pos-- {
		if pos < n && p[pos] == '/' {
			slash = pos
		}
		if slash > pos {
			b.seg[pos] = slash + 1
		} else {
			b.seg[pos] = -1
		}
	}
	b.backward()
	return b
}

func (b *binder) set(pos ...int) []bool {
	s := make([]bool, b.n+1)
	for _, q := range pos {
		s[q] = true
	}
	return s
}

// inSeg reports whether a wildcard at pos may consume the code point there: one
// exists and it is not '/'.
func (b *binder) inSeg(pos int) bool { return pos < b.n && b.p[pos] != '/' }

// backward fills can from the last token to the first. Each token kind is one
// sweep over the offsets, mirroring the reference's transitions.
func (b *binder) backward() {
	n, p := b.n, b.p
	b.can = make([][]bool, len(b.toks)+1)
	b.can[len(b.toks)] = b.set(n)
	for i := len(b.toks) - 1; i >= 0; i-- {
		t, after, c := b.toks[i], b.can[i+1], make([]bool, n+1)
		switch t.k {
		case tLit:
			for pos := 0; pos <= n; pos++ {
				c[pos] = strings.HasPrefix(p[pos:], t.s) && after[pos+len(t.s)]
			}
		case tAlt:
			for pos := 0; pos <= n; pos++ {
				for _, a := range t.alts {
					if strings.HasPrefix(p[pos:], a) && after[pos+len(a)] {
						c[pos] = true
						break
					}
				}
			}
		case tQ:
			for pos := 0; pos <= n; pos++ {
				c[pos] = b.inSeg(pos) && after[b.qNext(pos)]
			}
		case tStar, tCap:
			// star[pos]: some end reached from pos by zero or more code points
			// within the segment lets the rest match. next[pos] > pos, so a
			// right-to-left sweep has star[next[pos]] ready.
			star := make([]bool, n+1)
			for pos := n; pos >= 0; pos-- {
				star[pos] = after[pos] || (b.inSeg(pos) && star[b.next[pos]])
			}
			if t.k == tStar {
				c = star
			} else { // a capture takes at least one code point
				for pos := 0; pos <= n; pos++ {
					c[pos] = b.inSeg(pos) && star[b.next[pos]]
				}
			}
		case tSegs, tMCap:
			// Zero or more whole segments: seg[pos] > pos.
			for pos := n; pos >= 0; pos-- {
				c[pos] = after[pos] || (b.seg[pos] >= 0 && c[b.seg[pos]])
			}
		case tSegsTail, tMCapTail:
			// One or more segments: everything that is left.
			for pos := 0; pos < n; pos++ {
				c[pos] = after[n]
			}
		}
		b.can[i] = c
	}
}

// advance applies the forward transitions of toks[from:to], which holds no
// capture (capture binds those), to the offsets in cur, keeping only offsets
// from which the rest of the glob can still match.
func (b *binder) advance(cur []bool, from, to int) []bool {
	n, p := b.n, b.p
	for i := from; i < to; i++ {
		t, out := b.toks[i], make([]bool, n+1)
		switch t.k {
		case tLit:
			for pos := 0; pos <= n; pos++ {
				if cur[pos] && strings.HasPrefix(p[pos:], t.s) {
					out[pos+len(t.s)] = true
				}
			}
		case tAlt:
			for pos := 0; pos <= n; pos++ {
				if !cur[pos] {
					continue
				}
				for _, a := range t.alts {
					if strings.HasPrefix(p[pos:], a) {
						out[pos+len(a)] = true
					}
				}
			}
		case tQ:
			for pos := 0; pos <= n; pos++ {
				if cur[pos] && b.inSeg(pos) {
					out[b.qNext(pos)] = true
				}
			}
		case tStar:
			// Zero or more code points within the segment: out[pos] is final
			// once every offset before pos has been swept.
			for pos := 0; pos <= n; pos++ {
				out[pos] = out[pos] || cur[pos]
				if out[pos] && b.inSeg(pos) {
					out[b.next[pos]] = true
				}
			}
		case tSegs:
			for pos := 0; pos <= n; pos++ {
				out[pos] = out[pos] || cur[pos]
				if out[pos] && b.seg[pos] >= 0 {
					out[b.seg[pos]] = true
				}
			}
		case tSegsTail:
			for pos := 0; pos < n; pos++ {
				if cur[pos] {
					out[n] = true
					break
				}
			}
		}
		for pos := range out {
			out[pos] = out[pos] && b.can[i+1][pos]
		}
		cur = out
	}
	return cur
}

// capture binds the capture token toks[ci] from the start offsets in starts.
// For every end e that can finish the match it finds the earliest start that
// reaches e, which gives the longest value ending at e. It returns the longest
// such value and the set of ends that bind a value of that length, or nil ends
// when no start reaches an end that can finish.
func (b *binder) capture(starts []bool, ci int) (string, []bool) {
	n, p, t, after := b.n, b.p, b.toks[ci], b.can[ci+1]
	// first[e] is the earliest start that reaches e, or -1.
	first := make([]int, n+1)
	for i := range first {
		first[i] = -1
	}
	earlier := func(e, q int) {
		if q >= 0 && (first[e] < 0 || q < first[e]) {
			first[e] = q
		}
	}
	// val returns the value from q to e and its length in code points.
	var val func(q, e int) (string, int)
	switch t.k {
	case tCap:
		// via[pos]: the earliest start reaching pos by zero or more code
		// points within the segment. first takes only one or more.
		via := make([]int, n+1)
		for i := range via {
			via[i] = -1
		}
		for pos := 0; pos <= n; pos++ {
			v := via[pos]
			if starts[pos] && (v < 0 || pos < v) {
				v = pos
			}
			if v >= 0 && b.inSeg(pos) {
				nx := b.next[pos]
				earlier(nx, v)
				if via[nx] < 0 || v < via[nx] {
					via[nx] = v
				}
			}
		}
		val = func(q, e int) (string, int) { return p[q:e], b.runes[e] - b.runes[q] }
	case tMCap:
		// Zero or more whole segments, captured without the trailing '/'.
		for pos := 0; pos <= n; pos++ {
			if starts[pos] {
				earlier(pos, pos)
			}
			if first[pos] >= 0 && b.seg[pos] >= 0 {
				earlier(b.seg[pos], first[pos])
			}
		}
		val = func(q, e int) (string, int) {
			if q == e {
				return "", 0
			}
			return p[q : e-1], b.runes[e-1] - b.runes[q]
		}
	case tMCapTail:
		// One or more segments: from the start to the end of p.
		for pos := 0; pos < n; pos++ {
			if starts[pos] {
				first[n] = pos
				break
			}
		}
		val = func(q, e int) (string, int) { return p[q:e], b.runes[e] - b.runes[q] }
	}

	best, bestLen := -1, -1
	for e := 0; e <= n; e++ {
		if first[e] < 0 || !after[e] {
			continue
		}
		if _, l := val(first[e], e); bestLen < 0 || (mut.shortest && l < bestLen) || (!mut.shortest && l > bestLen) {
			best, bestLen = e, l
		}
	}
	if best < 0 {
		return "", nil
	}
	v, _ := val(first[best], best)
	ends := make([]bool, n+1)
	for e := best; e <= n; e++ {
		if first[e] < 0 || !after[e] {
			continue
		}
		if w, l := val(first[e], e); l == bestLen {
			ends[e] = true
			if w != v {
				tieSeen.Store(true)
			}
		}
	}
	return v, ends
}
