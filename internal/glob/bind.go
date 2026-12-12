package glob

import (
	"strings"
	"sync/atomic"
	"unicode/utf8"
)

// tieSeen is a test hook: Bind sets it when two longest candidates for a
// capture bind different values. Such a tie would make Bind diverge from the
// definition (a later capture could prefer the other end). Compile's rules make
// it unreachable: equal-length candidates for a capture share their start, so
// they have the same value.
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
// The glob's fixed literal prefix and suffix are checked first and cut off, so
// a path they reject costs no table. On what is left, a backward pass computes,
// for every token index i and byte offset pos, whether toks[i:] can consume
// p[pos:]. A forward pass then carries the set of offsets a binding can have
// reached, token by token. At each capture it pairs every end offset that can
// finish the match with the earliest start that reaches it (the longest value
// ending there), keeps the ends whose value is longest, and continues from
// those.
func (g *Glob) Bind(p string) ([]string, bool) {
	m, ok := g.trim(p)
	if !ok {
		return nil, false
	}
	if len(g.mid) == 0 {
		return nil, true // only literals, so no captures
	}
	var b binder
	b.init(g.mid, m, len(g.captures) > 0)
	if !b.row(0)[0] {
		return nil, false
	}
	cur := b.buf[0]
	cur[0] = true
	from := 0
	var out []string
	if len(g.captures) > 0 {
		out = make([]string, 0, len(g.captures))
	}
	for ci, t := range b.toks {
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
	cur = b.advance(cur, from, len(b.toks))
	if !cur[b.n] {
		return nil, false
	}
	return out, true
}

// matches reports whether the glob matches p, without binding its captures.
func (g *Glob) matches(p string) bool {
	m, ok := g.trim(p)
	if !ok {
		return false
	}
	if len(g.mid) == 0 {
		return true
	}
	var b binder
	b.init(g.mid, m, false)
	return b.row(0)[0]
}

// trim checks p against the glob's fixed prefix and suffix and returns the text
// between them, which g.mid must match.
func (g *Glob) trim(p string) (string, bool) {
	if !strings.HasPrefix(p, g.pre) || !strings.HasSuffix(p[len(g.pre):], g.suf) {
		return "", false
	}
	m := p[len(g.pre) : len(p)-len(g.suf)]
	if len(g.mid) == 0 && m != "" {
		return "", false
	}
	return m, true
}

// binder holds the position tables for one Bind call on the text between the
// glob's fixed prefix and suffix. Cutting them off changes no answer: they
// match exactly one way, and a wildcard that ran into the suffix would leave
// the suffix to start after its only possible start. Every table has an entry
// for each byte offset 0..n, not only rune starts: transitions from a rune
// start only reach rune starts, but the tables do not depend on that. All
// tables share one []int and one []bool allocated per call.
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
	// the code point that contains pos. Nil unless captures are bound.
	runes []int
	// first and via are capture's scratch tables, nil unless captures are
	// bound.
	first, via []int
	// can holds len(toks)+1 rows of n+1: row(i)[pos] reports whether toks[i:]
	// can consume p[pos:].
	can []bool
	// buf is two sets of offsets that advance and capture write in turn.
	buf [2][]bool
}

// init builds the tables for toks on p; captures says whether capture will be
// called, which needs runes, first and via.
func (b *binder) init(toks []token, p string, captures bool) {
	n := len(p)
	w := n + 1
	b.toks, b.p, b.n = toks, p, n
	tables := 2
	if captures {
		tables = 5
	}
	ints := make([]int, tables*w)
	b.next, b.seg = ints[:w:w], ints[w:2*w:2*w]
	if captures {
		b.runes, b.first, b.via = ints[2*w:3*w:3*w], ints[3*w:4*w:4*w], ints[4*w:]
	}
	bools := make([]bool, (len(toks)+3)*w)
	b.buf[0], b.buf[1] = bools[:w:w], bools[w:2*w:2*w]
	b.can = bools[2*w:]
	for pos := 0; pos < n; pos++ {
		_, sz := utf8.DecodeRuneInString(p[pos:])
		b.next[pos] = pos + sz
	}
	b.next[n] = n
	for pos, r := 0, 0; b.runes != nil; r++ {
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
}

// row returns can's row for toks[i:].
func (b *binder) row(i int) []bool {
	w := b.n + 1
	return b.can[i*w : (i+1)*w : (i+1)*w]
}

// other returns the set buffer that s is not, cleared.
func (b *binder) other(s []bool) []bool {
	o := b.buf[0]
	if &s[0] == &o[0] {
		o = b.buf[1]
	}
	clear(o)
	return o
}

// inSeg reports whether a wildcard at pos may consume the code point there: one
// exists and it is not '/'.
func (b *binder) inSeg(pos int) bool { return pos < b.n && b.p[pos] != '/' }

// backward fills can from the last token to the first. Each token kind is one
// sweep over the offsets, mirroring the reference's transitions. Every row
// starts zeroed and is written once.
func (b *binder) backward() {
	n, p := b.n, b.p
	b.row(len(b.toks))[n] = true
	for i := len(b.toks) - 1; i >= 0; i-- {
		t, after, c := b.toks[i], b.row(i+1), b.row(i)
		switch t.k {
		case tLit:
			l := len(t.s)
			for pos := 0; pos+l <= n; pos++ {
				c[pos] = after[pos+l] && p[pos:pos+l] == t.s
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
			// c[pos] first holds star: some end reached from pos by zero or
			// more code points within the segment lets the rest match.
			// next[pos] > pos, so a right-to-left sweep has c[next[pos]] ready.
			for pos := n; pos >= 0; pos-- {
				c[pos] = after[pos] || (b.inSeg(pos) && c[b.next[pos]])
			}
			if t.k == tCap {
				// A capture takes at least one code point. A left-to-right
				// sweep reads star at next[pos] > pos before overwriting it.
				for pos := 0; pos <= n; pos++ {
					c[pos] = b.inSeg(pos) && c[b.next[pos]]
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
		case tShapeDirs:
			// Empty, or a '/' then anything: later tracks whether some
			// offset after pos lets the rest match.
			later := false
			for pos := n; pos >= 0; pos-- {
				c[pos] = after[pos] || (pos < n && p[pos] == '/' && later)
				later = later || after[pos]
			}
		}
	}
}

// advance applies the forward transitions of toks[from:to], which holds no
// capture (capture binds those), to the offsets in cur, keeping only offsets
// from which the rest of the glob can still match.
func (b *binder) advance(cur []bool, from, to int) []bool {
	n, p := b.n, b.p
	for i := from; i < to; i++ {
		t, out := b.toks[i], b.other(cur)
		switch t.k {
		case tLit:
			l := len(t.s)
			for pos := 0; pos+l <= n; pos++ {
				if cur[pos] && p[pos:pos+l] == t.s {
					out[pos+l] = true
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
		can := b.row(i + 1)
		for pos := range out {
			out[pos] = out[pos] && can[pos]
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
	n, p, t, after := b.n, b.p, b.toks[ci], b.row(ci+1)
	// first[e] is the earliest start that reaches e, or -1.
	first := b.first
	for i := range first {
		first[i] = -1
	}
	earlier := func(e, q int) {
		if q >= 0 && (first[e] < 0 || q < first[e]) {
			first[e] = q
		}
	}
	switch t.k {
	case tCap:
		// via[pos]: the earliest start reaching pos by zero or more code
		// points within the segment. first takes only one or more.
		via := b.via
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
	case tMCapTail:
		// One or more segments: from the start to the end of p.
		for pos := 0; pos < n; pos++ {
			if starts[pos] {
				first[n] = pos
				break
			}
		}
	}
	// val returns the value from q to e and its length in code points.
	val := func(q, e int) (string, int) {
		if t.k == tMCap {
			if q == e {
				return "", 0
			}
			e-- // without the trailing '/'
		}
		return p[q:e], b.runes[e] - b.runes[q]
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
	ends := b.other(starts)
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
