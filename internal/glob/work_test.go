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
//   - src/ + "d/" x 1,999 + "x.go"      = 4,006 code points, 2,001 segments
//     counting src (the {**p} case is bounded by depth, not length).
//   - a 4,092-byte literal glob on itself = 4,092
//
// Bind rejects on the glob's literal prefix and suffix before any table, so
// each near-miss that breaks only the suffix has a twin, marked -mid, that
// keeps both and fails inside, where the sweeps run.
func workCases() []workCase {
	a := strings.Repeat("a", 4092)
	dashes := strings.Repeat("-", 4093)
	deep := strings.Repeat("a/", 2045)
	dirs := "src/" + strings.Repeat("d/", 1999)
	lit := strings.Repeat("abcdefg/", 511) + "x.go"
	return []workCase{
		{"stars-near-miss", "src/*a*a*a*a*a*a*a*b", "src/" + a, false, 4000, 4100},
		{"stars-near-miss-mid", "src/*a*a*a*a*a*a*a*b", "src/" + a[:2000] + "/" + a[2002:] + "b", false, 4000, 4100},
		{"stars-match", "src/*a*a*a*a*a*a*a*b", "src/" + a[:len(a)-1] + "b", true, 4000, 4100},
		{"name-dashes", "{n}-*-*-*-*-*-*-*-*.go", dashes + ".go", true, 4000, 4100},
		{"name-dashes-near-miss", "{n}-*-*-*-*-*-*-*-*.go", dashes + ".gx", false, 4000, 4100},
		{"name-dashes-near-miss-mid", "{n}-*-*-*-*-*-*-*-*.go", dashes[:2000] + "/" + dashes[2001:] + ".go", false, 4000, 4100},
		{"globstar-near-miss", "**/a/**/a/**/a/**/x.go", deep + "y.go", false, 4000, 4100},
		{"globstar-near-miss-mid", "**/a/**/a/**/a/**/x.go", strings.Repeat("b/", 2045) + "x.go", false, 4000, 4100},
		{"globstar-match", "**/a/**/a/**/a/**/x.go", deep + "x.go", true, 4000, 4100},
		{"deep-segments", "src/{**p}/{n}.go", dirs + "x.go", true, 4000, 4100},
		{"deep-segments-near-miss", "src/{**p}/{n}.go", dirs + "x.gz", false, 4000, 4100},
		{"deep-segments-near-miss-mid", "src/{**p}/{n}.go", dirs + ".go", false, 4000, 4100},
		{"long-literal", lit, lit, true, 4000, 4100},
		{"long-literal-near-miss", lit, lit[:2000] + "x" + lit[2001:], false, 4000, 4100},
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

// typicalCases are the everyday binds I1 measures: a short glob on a short
// path, matching and not.
var typicalCases = []struct {
	name, glob, path string
	ok               bool
}{
	{"lib-star-match", "lib/*.go", "lib/util.go", true},
	{"lib-star-miss", "lib/*.go", "cmd/kyn/main.go", false},
	{"component-match", "src/**/{name}.component.ts", "src/app/widgets/button.component.ts", true},
	{"component-miss", "src/**/{name}.component.ts", "src/app/widgets/button.service.ts", false},
	{"docs-match", "docs/**", "docs/design/v3/README.md", true},
	{"docs-miss", "docs/**", "src/docs/README.md", false},
}

func BenchmarkBindTypical(b *testing.B) {
	for _, tc := range typicalCases {
		b.Run(tc.name, func(b *testing.B) {
			g, err := Compile(tc.glob, true)
			if err != nil {
				b.Fatalf("Compile(%q): %v", tc.glob, err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, ok := g.Bind(tc.path); ok != tc.ok {
					b.Fatalf("Bind ok = %v, want %v", ok, tc.ok)
				}
			}
		})
	}
}

// TestBindTypicalAllocs pins I1's allocation budget: the literal prefix and
// suffix reject a typical non-matching path before any table, and a typical
// match allocates one []int, one []bool and the result.
func TestBindTypicalAllocs(t *testing.T) {
	for _, tc := range []struct {
		glob, path string
		ok         bool
		max        float64
	}{
		{"lib/*.go", "cmd/kyn/main.go", false, 0},
		{"src/**/{name}.component.ts", "src/app/widgets/button.component.ts", true, 3},
	} {
		g, err := Compile(tc.glob, true)
		if err != nil {
			t.Fatalf("Compile(%q): %v", tc.glob, err)
		}
		allocs := testing.AllocsPerRun(100, func() {
			if _, ok := g.Bind(tc.path); ok != tc.ok {
				t.Fatalf("%q on %q: ok = %v, want %v", tc.glob, tc.path, ok, tc.ok)
			}
		})
		if allocs > tc.max {
			t.Errorf("%q on %q: %v allocations, want at most %v", tc.glob, tc.path, allocs, tc.max)
		}
	}
}

// TestShapeWorkBound is the related-shape counterpart of TestBindWorkBound:
// RelatedShaped on a 4,096-code-point path within 100 ms (min of 5), for a
// template whose variables are independent and for one that repeats a
// variable, each on a match and a near-miss.
func TestShapeWorkBound(t *testing.T) {
	const limit = 100 * time.Millisecond
	x := strings.Repeat("x", 2000)
	cases := []struct {
		name, match, related, path string
		want                       bool
	}{
		{"four-vars-match", "src/**/{a}-{b}-{c}-{d}.ts", "{dir}/{a}-{b}-{c}-{d}.test.ts",
			"src/" + strings.Repeat("-", 4084) + ".test.ts", true},
		{"four-vars-near-miss", "src/**/{a}-{b}-{c}-{d}.ts", "{dir}/{a}-{b}-{c}-{d}.test.ts",
			"src/" + strings.Repeat("-", 4089) + ".ts", false},
		{"four-vars-deep-match", "src/**/{a}-{b}-{c}-{d}.ts", "{dir}/{a}-{b}-{c}-{d}.test.ts",
			"src/" + strings.Repeat("-", 2000) + "/" + strings.Repeat("-", 2000) + "x" + strings.Repeat("-", 82) + ".test.ts", true},
		{"four-vars-no-dashes", "src/**/{a}-{b}-{c}-{d}.ts", "{dir}/{a}-{b}-{c}-{d}.test.ts",
			"src/" + strings.Repeat("y", 4084) + ".test.ts", false},
		{"repeat-match", "src/{n}.ts", "src/{n}-{n}.ts", "src/" + x + "-" + x + ".ts", true},
		{"repeat-near-miss", "src/{n}.ts", "src/{n}-{n}.ts", "src/" + x + "-" + x[1:] + "y.ts", false},
		{"repeat-dashes", "src/{n}.ts", "src/{n}-{n}.ts", "src/" + strings.Repeat("-", 4002) + ".ts", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if n := utf8.RuneCountInString(tc.path); n < 4000 || n > 4100 {
				t.Fatalf("path length = %d code points, want 4000..4100", n)
			}
			s, err := NewSelector([]string{tc.match}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := ParseTemplate(tc.related, s); err != nil {
				t.Fatal(err)
			}
			best := time.Duration(1<<63 - 1)
			for i := 0; i < 5; i++ {
				start := time.Now()
				got := s.RelatedShaped(tc.path)
				if d := time.Since(start); d < best {
					best = d
				}
				if got != tc.want {
					t.Fatalf("RelatedShaped = %v, want %v", got, tc.want)
				}
			}
			t.Logf("%s: min of 5 = %v", tc.name, best)
			if best >= limit {
				t.Errorf("RelatedShaped took %v, want < %v", best, limit)
			}
		})
	}
}
