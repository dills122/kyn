package glob

import (
	"fmt"
	"math/rand"
	"reflect"
	"strings"
	"testing"

	"github.com/bmatcuk/doublestar/v4"
)

func TestBind(t *testing.T) {
	tests := []struct {
		glob, path string
		want       []string // captured values in order; nil with ok=false means no match
		ok         bool
	}{
		// Longest first, first capture first.
		{"{name}.{kind}.ts", "user.profile.component.ts", []string{"user.profile", "component"}, true},
		{"src/{m}-{n}.go", "src/a-b-c.go", []string{"a-b", "c"}, true},
		{"src/*-{n}.go", "src/a-b-c.go", []string{"b-c"}, true},
		{"src/**/{name}.component.ts", "src/a/b/button.component.ts", []string{"button"}, true},
		{"src/{n}x.go", "src/..x.go", []string{".."}, true}, // rule 11 stops this later, at resolution
		// Whole segments.
		{"src/{**pkg}/{name}.py", "src/a/b/x.py", []string{"a/b", "x"}, true},
		{"src/{**pkg}/{name}.py", "src/x.py", []string{"", "x"}, true},
		{"{**d}/{name}.go", "x.go", []string{"", "x"}, true},
		{"src/{**rest}", "src/a/b", []string{"a/b"}, true},
		{"src/{**rest}", "src", nil, false}, // a trailing {**name} needs one or more segments
		// ** and * semantics.
		{"src/**/x.go", "src/x.go", nil, true},
		{"src/**/x.go", "src/a/b/x.go", nil, true},
		{"src/**", "src", nil, false},
		{"src/**", "src/a", nil, true},
		{"**/x", "x", nil, true},
		{"**", "a/b/c", nil, true},
		{"src/*.go", "src/a/b.go", nil, false},
		{"*.go", ".hidden.go", nil, true}, // * matches a leading dot
		{"a?c", "añc", nil, true},         // ? is one code point
		{"a?c", "ac", nil, false},
		{"src/*.{ts,tsx}", "src/a.tsx", nil, true},
		{"src/*.{ts,tsx}", "src/a.js", nil, false},
		{"café/{n}.go", "café/x.go", []string{"x"}, true},
		{"café/{n}.go", "café/x.go"[:0] + "cafe\u0301/x.go", nil, false}, // no normalization
		{"src/{n}.go", "src/.go", nil, false},                            // a capture is one or more characters
	}
	for _, tt := range tests {
		t.Run(tt.glob+" on "+tt.path, func(t *testing.T) {
			g, err := Compile(tt.glob, true)
			if err != nil {
				t.Fatalf("Compile(%q): %v", tt.glob, err)
			}
			got, ok := g.Bind(tt.path)
			if ok != tt.ok {
				t.Fatalf("matched = %v, want %v", ok, tt.ok)
			}
			if tt.want != nil && !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("captures = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestCompileRejects(t *testing.T) {
	tests := map[string]string{
		"src/[ab].go":            "character classes",
		"src/[!x].go":            "character classes",
		`src/a\*.go`:             "backslash",
		"src/{a,{b,c}}.go":       "nested braces",
		"src/{a,*}.go":           "wildcard",
		"src/{a,}.go":            "empty alternative",
		"src/{a,a}.go":           "repeated",
		"packages/{**pkg}/**":    "directly before **",
		"src/{**p}/**/x.go":      "directly before **",
		"src/{a,b/c}.go":         "/ inside {}",
		"src/a**b/x.go":          "whole path segment",
		"/src/x.go":              "relative",
		"src/x/":                 "empty path segment",
		"src//x.go":              "empty path segment",
		"src/./x.go":             "\".\" segment",
		"src/../x.go":            "\"..\" segment",
		"src/{..,a}/x.go":        "\"..\"",
		"src/{.,a}/x.go":         "\".\"",
		"src/{ts, html}":         "whitespace inside {}",
		"src/ x.go":              "whitespace",
		"src/x.go ":              "whitespace",
		"src/\tx.go":             "control character",
		"\ufeffsrc/x.go":         "byte order mark",
		"src/{n":                 "unclosed",
		"src/n}":                 "unmatched",
		"src/\xffx.go":           "UTF-8",
		"c:{n}.go":               "letter and a colon",
		"c:/{n}":                 "letter and a colon",
		"c:*":                    "letter and a colon",
		"src/{1x}.go":            "not a valid capture name",
		"src/{dir}/x.go":         "reserved",
		"src/{a}/{a}.go":         "twice",
		"src/{a}{b}.go":          "adjacent captures",
		"src/*{n}.go":            "cannot touch",
		"src/{n}?.go":            "cannot touch",
		"src/{**a}/{**b}/x.go":   "at most one",
		"src/{**a}x/y.go":        "whole path segments",
		"src/{**a,b}/y.go":       "not allowed inside {}",
		"src/**/{n}/**":          "between two **",
		"src/{**pkg}/{name}/**":  "between two **",
		"src/**/{name}/{**rest}": "between two **",
		"src/{**a}/{n}/{**b}":    "at most one",
	}
	for glob, want := range tests {
		t.Run(glob, func(t *testing.T) {
			_, err := Compile(glob, true)
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("Compile(%q) error = %v, want it to contain %q", glob, err, want)
			}
		})
	}
	if _, err := Compile("src/{n}.go", false); err == nil || !strings.Contains(err.Error(), "not allowed in exclude") {
		t.Fatalf("a capture in exclude: error = %v", err)
	}
	// Legal, and easy to confuse with the illegal.
	// Format characters are not blank: a glob with one at an edge compiles (and never matches).
	for _, ok := range []string{"src/x\u200b/y.go", "src/{a,b\u200b}", "src/**/{n}.go", "src/{**pkg}/{name}.py", "my file/{n}.go", "a\u200db/{n}.go", "src/{ts,html}/x", "**/*.go"} {
		if _, err := Compile(ok, true); err != nil {
			t.Errorf("Compile(%q) = %v, want accepted", ok, err)
		}
	}
}

func TestSelector(t *testing.T) {
	s, err := NewSelector([]string{"src/**/{name}.component.ts", "lib/**/{name}.component.ts"}, []string{"**/*.spec.ts"})
	if err != nil {
		t.Fatal(err)
	}
	b, ok, err := s.Bind("lib/ui/button.component.ts")
	if err != nil || !ok || b["name"] != "button" || b["dir"] != "lib/ui" {
		t.Fatalf("Bind = %v %v %v", b, ok, err)
	}
	if _, ok, _ := s.Bind("src/a/b.spec.ts"); ok {
		t.Error("an excluded path matched")
	}

	// Reordering the globs changes nothing.
	r, _ := NewSelector([]string{"lib/**/{name}.component.ts", "src/**/{name}.component.ts"}, nil)
	b2, _, _ := r.Bind("lib/ui/button.component.ts")
	if !reflect.DeepEqual(b, b2) {
		t.Errorf("reordered globs bind %v, want %v", b2, b)
	}

	// Two globs that bind one path differently are an error (rule 9).
	o, err := NewSelector([]string{"src/{a}-{b}.go", "src/{a}.{b}.go"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := o.Bind("src/x-y.go"); err != nil {
		t.Errorf("one glob matched, got %v", err)
	}
	o2, _ := NewSelector([]string{"{a}/x.go", "{a}/{b}"}, nil)
	_ = o2
}

func TestSelectorRejects(t *testing.T) {
	tests := []struct {
		name           string
		match, exclude []string
		want           string
	}{
		{"no match", nil, nil, "at least one"},
		{"different names", []string{"src/{a}.go", "lib/{b}.go"}, nil, "same capture names"},
		{"different kinds", []string{"src/{a}/x.go", "lib/{**a}/x.go"}, nil, "same kind"},
		{"kinds in either order", []string{"lib/{**a}/x.go", "src/{a}/x.go"}, nil, "same kind"},
		{"exclude identical to match", []string{"src/*.go"}, []string{"src/*.go"}, "identical"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NewSelector(tt.match, tt.exclude)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v, want %q", err, tt.want)
			}
		})
	}

	o, _ := NewSelector([]string{"{a}/x.go", "{a}/*.go"}, nil)
	if b, ok, err := o.Bind("q/x.go"); err != nil || !ok || b["a"] != "q" {
		t.Errorf("same binding from both globs must bind a=q: b=%v ok=%v err=%v", b, ok, err)
	}
	d, _ := NewSelector([]string{"src/{n}-1.go", "src/{n}.go"}, nil)
	_, _, err := d.Bind("src/a-1.go")
	if err == nil {
		t.Fatal("a path bound n=a by one glob and n=a-1 by the other should be rule 9")
	}
	// The message names the path, both globs and both bindings, in glob order.
	want := `"src/a-1.go" matches two match globs with different bindings: "src/{n}-1.go" binds n=a, "src/{n}.go" binds n=a-1; make the globs not overlap`
	if err.Error() != want {
		t.Errorf("rule 9 message\n got %s\nwant %s", err, want)
	}
}

func TestTemplates(t *testing.T) {
	sel, _ := NewSelector([]string{"src/**/{name}.component.ts"}, nil)
	good := map[string][]string{
		"{dir}/{name}.stories.ts": {"dir", "name"},
		"docs/{name}.md":          {"name"},
	}
	for tpl, vars := range good {
		tp, err := ParseTemplate(tpl, sel)
		if err != nil || !reflect.DeepEqual(tp.Vars(), vars) {
			t.Errorf("ParseTemplate(%q) = %v, %v; want vars %v", tpl, tp, err, vars)
		}
	}
	mirror, _ := NewSelector([]string{"src/{**pkg}/{name}.py"}, nil)
	bad := []struct {
		sel  *Selector
		tpl  string
		want string
	}{
		{sel, "", "empty"},
		{sel, "/{name}.md", "relative"},
		{sel, "{dir}/{name}/", "not end with /"},
		{sel, `{dir}\{name}.md`, "backslash"},
		{sel, "{dir}/../{name}.md", "\"..\""},
		{sel, "{dir}/./{name}.md", "\".\""},
		{sel, "{dir}/*.md", "wildcard"},
		{sel, "{dir}/{name}?.md", "wildcard"},
		{sel, "{dir}/{name}{name}.md", "adjacent"},
		{sel, "{dir}/{nope}.md", "not capture"},
		{sel, "{dir}/{name}.{", "unmatched"},
		{sel, "{dir}/x.md", "never used"},
		{sel, " {dir}/{name}.md", "whitespace"},
		{sel, "c:/{name}.md", "drive"},
		{sel, "{dir}.md/{name}", "whole path segment"},
		{sel, "{dir}", "only of"},
		{mirror, "tests/{pkg}/{dir}/{name}.py", "more than one variable"},
		{mirror, "tests/{pkg}x/{name}.py", "whole path segment"},
		{sel, "src/a.component.ts", "never used"},
	}
	for _, tt := range bad {
		if _, err := ParseTemplate(tt.tpl, tt.sel); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("ParseTemplate(%q) error = %v, want %q", tt.tpl, err, tt.want)
		}
	}

	for _, tpl := range []string{"tests//{name}.spec.ts", "docs//API.md", "{dir}//{dir}/{name}.x"} {
		if _, err := ParseTemplate(tpl, sel); err == nil || !strings.Contains(err.Error(), "empty path segment") {
			t.Errorf("ParseTemplate(%q) error = %v, want an empty-segment error", tpl, err)
		}
	}

	// A constant related is valid, and resolves to itself.
	constant, _ := NewSelector([]string{"src/*.go"}, nil)
	ct, err := ParseTemplate("docs/[api]/a.md", constant)
	if err != nil {
		t.Fatalf("constant related: %v", err)
	}
	if got, err := ct.Resolve(nil); err != nil || got != "docs/[api]/a.md" {
		t.Errorf("constant related resolves to %q, %v", got, err)
	}

	// Templates that cannot be parsed are errors, never panics.
	for tpl, want := range map[string]string{
		"{dir}/\xff{name}.md":    "UTF-8",
		"{dir}/{ name }_test.go": "whitespace inside {}",
	} {
		if _, err := ParseTemplate(tpl, sel); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("ParseTemplate(%q) error = %v, want %q", tpl, err, want)
		}
	}
	// A v2 variable gets a hint that v3 variables come from match.
	v2, _ := NewSelector([]string{"src/**/*.component.ts"}, nil)
	if _, err := ParseTemplate("{dir}/{name}.stories.ts", v2); err == nil || !strings.Contains(err.Error(), "v3 variables come from match") {
		t.Errorf("v2 {name}: error = %v", err)
	}
}

// Rule 3: a variable used more than once is the only variable in every segment
// that contains it.
func TestRepeatedVariableTemplates(t *testing.T) {
	names := func(match string) *Selector {
		s, err := NewSelector([]string{match}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	one := names("src/**/{name}.ts")
	abc := names("src/**/{a}-{b}-{c}.ts")
	az := names("src/**/{z}-{a}-{b}-{c}.ts")
	mirror := names("src/{**p}/{n}.ts")
	good := []struct {
		sel *Selector
		tpl string
	}{
		{one, "{dir}/{name}-{name}.ts"},
		{one, "{dir}/{name}/{name}.test.ts"},
		{one, "{dir}/{dir}/{name}.test.ts"},
		{mirror, "tests/{p}/{n}-{n}/{p}/x.ts"},
		{abc, "{dir}/{a}/{b}-{c}/{a}.ts"},
		{abc, "{a}-{a}/{b}/{c}.ts"},
	}
	for _, tt := range good {
		if _, err := ParseTemplate(tt.tpl, tt.sel); err != nil {
			t.Errorf("ParseTemplate(%q) = %v, want it accepted", tt.tpl, err)
		}
	}
	bad := []struct {
		sel                   *Selector
		tpl, repeated, seg, b string
	}{
		{abc, "{dir}/{a}-{b}-{c}-{b}-{a}.ts", "a", "{a}-{b}-{c}-{b}-{a}.ts", "b"},
		{abc, "{dir}/{a}-{b}-{c}-{a}.test.ts", "a", "{a}-{b}-{c}-{a}.test.ts", "b"},
		{az, "{z}-{a}-{b}-{c}-{a}", "a", "{z}-{a}-{b}-{c}-{a}", "z"},
		{abc, "{a}-{b}-{a}/{c}", "a", "{a}-{b}-{a}", "b"},
		// Repeated across segments: each segment that contains it counts.
		{abc, "{a}/{b}-{a}/{c}", "a", "{b}-{a}", "b"},
		// Two segments offend: the first from the left is reported.
		{abc, "{a}/{c}-{b}/{b}-{a}", "b", "{c}-{b}", "c"},
	}
	for _, tt := range bad {
		_, err := ParseTemplate(tt.tpl, tt.sel)
		want := fmt.Sprintf("related %q: {%s} is used more than once, so it must be the only variable in every segment that contains it, and segment %q also holds {%s}", tt.tpl, tt.repeated, tt.seg, tt.b)
		if err == nil || err.Error() != want {
			t.Errorf("ParseTemplate(%q) error = %v, want %s", tt.tpl, err, want)
		}
	}
}

// Rule 3: a match glob that can never contribute a source is rejected at load.
func TestCoverage(t *testing.T) {
	rejected := []struct {
		match   []string
		related string
		exclRel bool
		want    string
	}{
		{[]string{"**/{n}_test.go"}, "{dir}/{n}.go", true, "excludeRelated: false"},
		{[]string{"**/{n}.spec.ts"}, "{dir}/{n}.ts", true, "excludeRelated: false"},
		{[]string{"db/{name}.sql"}, "{dir}/{name}.sql", true, "its own related path"},
		{[]string{"db/{name}.sql"}, "db/{name}.sql", true, "its own related path"},
		{[]string{"{**p}/{n}.go"}, "{p}/{n}.go", true, "its own related path"},
		{[]string{"src/{n}.ts", "lib/{n}.ts"}, "src/{n}.ts", true, `"src/{n}.ts"`},
		{[]string{"CHANGELOG.md"}, "CHANGELOG.md", true, "its own related path"},
		{[]string{"**/{n}.go"}, "{dir}/{n}.go", false, "its own related path"},
	}
	for _, tt := range rejected {
		sel, err := NewSelector(tt.match, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ParseTemplateWith(tt.related, sel, Options{ExcludeRelated: tt.exclRel}); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%v with %q (excludeRelated=%v): error = %v, want %q", tt.match, tt.related, tt.exclRel, err, tt.want)
		}
	}

	// Accepted: the reverse rule with the opt-out, and a template that covers
	// only some of a glob's paths.
	rev, _ := NewSelector([]string{"**/{n}_test.go"}, nil)
	tp, err := ParseTemplateWith("{dir}/{n}.go", rev, Options{ExcludeRelated: false})
	if err != nil {
		t.Fatalf("reverse rule with excludeRelated: false: %v", err)
	}
	b, ok, err := rev.Bind("src/a_test.go")
	if err != nil || !ok {
		t.Fatalf("reverse rule: src/a_test.go should be a source (ok=%v err=%v)", ok, err)
	}
	if rel, _ := tp.Resolve(b); rel != "src/a.go" {
		t.Errorf("reverse rule resolves %q, want src/a.go", rel)
	}
	part, _ := NewSelector([]string{"src/*.ts"}, nil)
	if _, err := ParseTemplate("{dir}/x.ts", part); err != nil {
		t.Errorf("a template covering only src/x.ts must load: %v", err)
	}
	if _, ok, _ := part.Bind("src/y.ts"); !ok {
		t.Error("src/y.ts should still be a source")
	}
}

// Related-shaped paths are never sources of their own rule, so the natural
// rule needs no exclude (04-grammar.md).
func TestRelatedShapedPathsAreNotSources(t *testing.T) {
	tests := []struct {
		match, related string
		sources        []string // bind
		shaped         []string // do not bind
	}{
		{"src/**/{name}.ts", "{dir}/{name}.spec.ts",
			[]string{"src/a.ts", "src/x/a.d.ts"}, []string{"src/a.spec.ts", "src/x/y/a.b.spec.ts"}},
		{"**/{name}.go", "{dir}/{name}_test.go",
			[]string{"main.go", "internal/x/x.go"}, []string{"main_test.go", "internal/x/x_test.go"}},
		{"packages/{pkg}/**", "packages/{pkg}/CHANGELOG.md",
			[]string{"packages/ui/src/a.ts", "packages/ui/docs/CHANGELOG.md"}, []string{"packages/ui/CHANGELOG.md"}},
		{"**", "CHANGELOG.md",
			[]string{"src/a.go", "docs/CHANGELOG.md"}, []string{"CHANGELOG.md"}},
		{"src/{**pkg}/{name}.py", "src/{pkg}/tests/test_{name}.py",
			[]string{"src/app.py", "src/a/b/x.py", "src/a/tests/test_.py"}, []string{"src/tests/test_app.py", "src/a/b/tests/test_x.py"}},
		{"app/**/{name}.tsx", "{dir}/[tests]/{name}.test.tsx",
			[]string{"app/(shop)/[slug]/page.tsx"}, []string{"app/[tests]/page.test.tsx", "app/(shop)/[slug]/[tests]/page.test.tsx"}},
		// A variable used twice must have the same text at both uses.
		{"src/{n}.ts", "src/{n}-{n}.ts",
			[]string{"src/a-b.ts", "src/a.ts"}, []string{"src/a-a.ts", "src/x-y-x-y.ts"}},
		// Empty stems are not related-shaped: {name} is one or more characters.
		{"**/{name}.go", "{dir}/{name}_test.go",
			[]string{"_test.go"}, nil},
	}
	for _, tt := range tests {
		sel, err := NewSelector([]string{tt.match}, nil)
		if err != nil {
			t.Fatal(err)
		}
		tp, err := ParseTemplate(tt.related, sel)
		if err != nil {
			t.Fatalf("ParseTemplate(%q): %v", tt.related, err)
		}
		for _, p := range tt.sources {
			b, ok, err := sel.Bind(p)
			if err != nil || !ok {
				t.Errorf("%s: %q should be a source (ok=%v err=%v)", tt.match, p, ok, err)
				continue
			}
			// The resolved related path is always related-shaped, so it can
			// never be a source of the same rule: the old rule 10 cannot occur.
			rel, err := tp.Resolve(b)
			if err != nil {
				t.Errorf("Resolve(%q): %v", p, err)
			} else if !sel.RelatedShaped(rel) {
				t.Errorf("%s: resolved %q is not related-shaped", tt.match, rel)
			}
		}
		for _, p := range tt.shaped {
			if _, ok, _ := sel.Bind(p); ok {
				t.Errorf("%s: related-shaped %q must not be a source", tt.match, p)
			}
		}
	}
}

func TestResolve(t *testing.T) {
	sel, _ := NewSelector([]string{"src/{**pkg}/{name}.py"}, nil)
	tp, err := ParseTemplate("tests/{pkg}/test_{name}.py", sel)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		path, want, wantErr string
	}{
		{"src/a/b/x.py", "tests/a/b/test_x.py", ""},
		{"src/x.py", "tests/test_x.py", ""},             // empty {**pkg} leaves no stray slash
		{"src/{dir}/x.py", "tests/{dir}/test_x.py", ""}, // a value is never rescanned
	}
	for _, tt := range tests {
		b, ok, err := sel.Bind(tt.path)
		if err != nil || !ok {
			t.Fatalf("Bind(%q) = %v %v %v", tt.path, b, ok, err)
		}
		got, err := tp.Resolve(b)
		if tt.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("Resolve(%q) error = %v, want %q", tt.path, err, tt.wantErr)
			}
			continue
		}
		if err != nil || got != tt.want {
			t.Errorf("Resolve(%q) = %q, %v; want %q", tt.path, got, err, tt.want)
		}
	}

	// Rule 11: a captured value that makes the path unclean stops resolution.
	n, _ := NewSelector([]string{"src/{n}x.go"}, nil)
	two, _ := ParseTemplate("{n}/{n}/x.txt", n)
	b, _, _ := n.Bind("src/..x.go")
	if _, err := two.Resolve(b); err == nil || !strings.Contains(err.Error(), "\"..\"") {
		t.Errorf("a capture binding .. : error = %v", err)
	}
	one, _ := ParseTemplate("docs/{n}.md", n)
	b, _, _ = n.Bind("src/a x.go")
	if got, err := one.Resolve(b); err != nil || got != "docs/a .md" {
		t.Errorf("an interior space is fine: Resolve = %q, %v", got, err)
	}
	b["n"] = " a"
	if _, err := one.Resolve(b); err == nil || !strings.Contains(err.Error(), "whitespace") {
		t.Errorf("an edge blank in a resolved segment: error = %v", err)
	}

	// Substitute is Resolve without the clean check: the engine names the
	// unclean path in the rule 11 message with it.
	md, _ := NewSelector([]string{"src/{name}.go"}, nil)
	dirName, err := ParseTemplate("{dir}/{name}.md", md)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		tp   *Template
		b    Bindings
		want string
	}{
		{two, Bindings{"n": ".."}, "../../x.txt"},
		{dirName, Bindings{"dir": "", "name": "a"}, "a.md"},
	} {
		if got := tt.tp.Substitute(tt.b); got != tt.want {
			t.Errorf("Substitute(%v) = %q, want %q", tt.b, got, tt.want)
		}
	}
}

// Paths the user supplies are repaired in two ways only, then checked for the
// forms git never prints, before any matching: such a path matches no glob and
// would otherwise disappear without an error.
func TestSuppliedPaths(t *testing.T) {
	sel, _ := NewSelector([]string{"internal/**/{name}_handler.go"}, nil)
	const want = "internal/order/order_handler.go"
	for _, tt := range []struct {
		in      string
		windows bool
	}{
		{"./internal/order/order_handler.go", false},
		{"././internal/order/order_handler.go", false},
		{`internal\order\order_handler.go`, true},
		{`.\internal\order\order_handler.go`, true},
	} {
		got := RepairSupplied(tt.in, tt.windows)
		if got != want {
			t.Errorf("RepairSupplied(%q) = %q, want %q", tt.in, got, want)
		}
		if _, ok, _ := sel.Bind(got); !ok || WhyNotStructural(got, tt.windows) != "" {
			t.Errorf("repaired %q should be a source", tt.in)
		}
	}
	// A backslash is a legal name character off Windows: not repaired.
	if got := RepairSupplied(`a\b.go`, false); got != `a\b.go` {
		t.Errorf("backslash repaired off Windows: %q", got)
	}
	for _, p := range []string{"", "/abs/x_handler.go", "../outside/x_handler.go", "internal/../x_handler.go", "internal//x_handler.go", "internal/./x_handler.go", "internal/x/"} {
		if WhyNotStructural(p, false) == "" {
			t.Errorf("WhyNotStructural(%q) = ok, want a reason", p)
		}
	}
	// The reason the check runs before matching: these match no glob, so a
	// check that ran only on matched sources would never see them.
	for _, p := range []string{"/abs/x_handler.go", "../outside/x_handler.go", "./internal/order/order_handler.go"} {
		if _, ok, _ := sel.Bind(p); ok {
			t.Errorf("%q unexpectedly matched", p)
		}
	}
	for _, p := range []string{"a.go", "my dir/a b.go", " edge/a.go", `a\b.go`, "Q: and A.md"} {
		if why := WhyNotStructural(p, false); why != "" {
			t.Errorf("WhyNotStructural(%q) = %q; an unusual real name is not structural", p, why)
		}
	}
	// On a Windows build a drive prefix is absolute, after repair, and a UNC
	// path starts with a slash once repaired.
	for _, in := range []string{`C:\repo\src\a.go`, `C:src\a.go`, `\\server\share\a.go`, "c:/x"} {
		got := RepairSupplied(in, true)
		if WhyNotStructural(got, true) == "" {
			t.Errorf("Windows: WhyNotStructural(%q) = ok, want absolute", got)
		}
	}
	// A typo that is not clean and not on disk gets its likely spelling.
	for in, want := range map[string]string{`src\a.go`: "src/a.go", " src/a.go ": "src/a.go", "src/ a.go": "src/a.go"} {
		if got := LikelySpelling(in); got != want {
			t.Errorf("LikelySpelling(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWhyNotClean(t *testing.T) {
	clean := []string{"a", "a\u200b/b", "\u200dx", "src/a.go", "my file.go", "日本語/テスト.go", ".hidden/x", "a..b/x"}
	for _, p := range clean {
		if why := WhyNotClean(p); why != "" {
			t.Errorf("WhyNotClean(%q) = %q, want clean", p, why)
		}
	}
	unclean := []string{"", "/a", "a//b", "a/./b", "a/../b", `a\b`, "a\tb", "a\x00b", "\ufeffa", " a", "a ", "a/ b", "a /b", "C:/x", "c:x", "a\xff", "x/"}
	for _, p := range unclean {
		if why := WhyNotClean(p); why == "" {
			t.Errorf("WhyNotClean(%q) = clean, want a reason", p)
		}
	}
}

// Against the shipped matcher's library, on the subset where v3 and doublestar
// are meant to agree: * ? ** (not trailing) and literal alternation, no captures.
func TestAgreesWithDoublestar(t *testing.T) {
	rng := rand.New(rand.NewSource(2))
	pieces := []string{"a", "b", "c", ".", "*", "?", "{a,b}", "ab"}
	rand1 := func() string {
		var sb strings.Builder
		for i := 0; i < 1+rng.Intn(3); i++ {
			sb.WriteString(pieces[rng.Intn(len(pieces))])
		}
		return sb.String()
	}
	checked := 0
	for i := 0; i < 30000; i++ {
		var parts []string
		n := 1 + rng.Intn(4)
		for j := 0; j < n; j++ {
			if rng.Intn(4) == 0 && j < n-1 { // never trailing: v3 deliberately differs there
				parts = append(parts, "**")
			} else {
				parts = append(parts, rand1())
			}
		}
		glob := strings.Join(parts, "/")
		if parts[len(parts)-1] == "**" { // v3 deliberately differs on a trailing **
			continue
		}
		g, err := Compile(glob, false)
		if err != nil {
			continue
		}
		for k := 0; k < 20; k++ {
			var ps []string
			for j := 0; j < 1+rng.Intn(4); j++ {
				var sb strings.Builder
				for q := 0; q < 1+rng.Intn(3); q++ {
					sb.WriteByte("abc."[rng.Intn(4)])
				}
				ps = append(ps, sb.String())
			}
			p := strings.Join(ps, "/")
			_, got := g.Bind(p)
			want, err := doublestar.Match(glob, p)
			if err != nil {
				continue
			}
			checked++
			if got != want {
				t.Fatalf("glob %q on %q: v3 = %v, doublestar = %v", glob, p, got, want)
			}
		}
	}
	if checked < 10000 {
		t.Fatalf("only %d comparisons", checked)
	}
}
