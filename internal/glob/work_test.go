package glob

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// workCase is one worst-case bind: a glob, a long path, and the expected ok.
type workCase struct {
	name string
	glob string
	path string
	ok   bool
	// minRunes and maxRunes bound the path length in code points.
	minRunes, maxRunes int
}

// workCases builds the Gate A work-bound cases. Path lengths in code points:
//   - src/ + 4,092 'a'                  = 4,096
//   - 4,093 '-' + ".go"                 = 4,096
//   - "a/" x 2,045 + "y.go" or "x.go"   = 4,094
//   - src/ + "d/" x 1,999 + "x.go"      = 4,001 code points, 2,000 segments
//     counting src (the {**p} case is bounded by depth, not length).
func workCases() []workCase {
	a := strings.Repeat("a", 4092)
	deep := strings.Repeat("a/", 2045)
	return []workCase{
		{"stars-near-miss", "src/*a*a*a*a*a*a*a*b", "src/" + a, false, 4000, 4100},
		{"stars-match", "src/*a*a*a*a*a*a*a*b", "src/" + a[:len(a)-1] + "b", true, 4000, 4100},
		{"name-dashes", "{n}-*-*-*-*-*-*-*-*.go", strings.Repeat("-", 4093) + ".go", true, 4000, 4100},
		{"globstar-near-miss", "**/a/**/a/**/a/**/x.go", deep + "y.go", false, 4000, 4100},
		{"globstar-match", "**/a/**/a/**/a/**/x.go", deep + "x.go", true, 4000, 4100},
		{"deep-segments", "src/{**p}/{n}.go", "src/" + strings.Repeat("d/", 1999) + "x.go", true, 3900, 4100},
	}
}

func TestBindWorkBound(t *testing.T) {
	const limit = 100 * time.Millisecond
	for _, tc := range workCases() {
		t.Run(tc.name, func(t *testing.T) {
			if n := utf8.RuneCountInString(tc.path); n < tc.minRunes || n > tc.maxRunes {
				t.Fatalf("path length = %d code points, want %d..%d", n, tc.minRunes, tc.maxRunes)
			}
			g, err := Compile(tc.glob, true)
			if err != nil {
				t.Fatalf("Compile(%q): %v", tc.glob, err)
			}
			best := time.Duration(1<<63 - 1)
			for i := 0; i < 5; i++ {
				start := time.Now()
				_, ok := g.Bind(tc.path)
				if d := time.Since(start); d < best {
					best = d
				}
				if ok != tc.ok {
					t.Fatalf("Bind ok = %v, want %v", ok, tc.ok)
				}
			}
			t.Logf("%s: min of 5 = %v", tc.name, best)
			if best >= limit {
				t.Errorf("Bind took %v, want < %v", best, limit)
			}
		})
	}
}

func BenchmarkBindWorst(b *testing.B) {
	for _, tc := range workCases() {
		b.Run(tc.name, func(b *testing.B) {
			g, err := Compile(tc.glob, true)
			if err != nil {
				b.Fatalf("Compile(%q): %v", tc.glob, err)
			}
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, ok := g.Bind(tc.path); ok != tc.ok {
					b.Fatalf("Bind ok = %v, want %v", ok, tc.ok)
				}
			}
		})
	}
}
