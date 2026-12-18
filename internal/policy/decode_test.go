package policy

import (
	"reflect"
	"strings"
	"testing"

	"github.com/dills122/kyn/internal/conformance"
)

const pre = "invalid config: kyn.config.yaml:"

func TestDecodeCorpus(t *testing.T) {
	n := 0
	for _, c := range conformance.Invalid() {
		if c.Name != "r1-unknown-field" && c.Name != "r3-list-related" {
			continue
		}
		n++
		t.Run(c.Name, func(t *testing.T) {
			_, err := Parse("kyn.config.yaml", c.Config)
			if err == nil {
				t.Fatal("expected an error")
			}
			if _, ok := err.(*Error); !ok {
				t.Fatalf("error is %T, want *Error", err)
			}
			if err.Error() != c.Stderr {
				t.Fatalf("got  %s\nwant %s", err.Error(), c.Stderr)
			}
		})
	}
	if n != 2 {
		t.Fatalf("ran %d corpus cases, want 2", n)
	}
}

func TestDecodeTypes(t *testing.T) {
	cases := []struct{ name, rule, want string }{
		{"excludeRelated quoted", `excludeRelated: "false"`, `4:5: rule "r": excludeRelated: must be true or false, not "false"`},
		{"excludeRelated yes", `excludeRelated: yes`, `4:5: rule "r": excludeRelated: must be true or false, not yes`},
		{"excludeRelated list", `excludeRelated: [true]`, `4:5: rule "r": excludeRelated: must be true or false, not a list`},
		{"match mapping", `match: {a: b}`, `4:5: rule "r": match: must be a string or a list of strings, not a mapping`},
		{"flags nested", `flags: [[x]]`, `4:5: rule "r": flags: every item must be a string, not a list`},
		{"flags empty", `flags: ["a", ""]`, `4:5: rule "r": flags: a flag name cannot be empty`},
		{"message list", `message: [a]`, `4:5: rule "r": message: must be a string, not a list`},
		{"skipIf list", `skipIf: [missing]`, `4:5: rule "r": skipIf: must be a string, not a list`},
		{"related null", "related:", `4:5: rule "r": related: has no value; remove the key or give it one`},
		{"match null", "match: ~", `4:5: rule "r": match: has no value; remove the key or give it one`},
		{"expect twice", "expect: touched\n    expect: exists", `5:5: rule "r": expect: appears twice in the rule; keep one`},
		{"unknown after known", "match: a\n    bogus: 1", `5:5: rule "r": bogus: unknown field; the rule fields are match, exclude, excludeRelated, related, expect, skipIf, changeType, severity, message, why, flags`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := Parse("kyn.config.yaml", []byte("version: 3\nrules:\n  r:\n    "+c.rule+"\n"))
			if err == nil {
				t.Fatal("expected an error")
			}
			if err.Error() != pre+c.want {
				t.Fatalf("got  %s\nwant %s", err.Error(), pre+c.want)
			}
		})
	}
	t.Run("rule not a mapping", func(t *testing.T) {
		_, err := Parse("kyn.config.yaml", []byte("version: 3\nrules:\n  r: [a]\n"))
		want := pre + `3:3: rule "r": must be a mapping of rule fields, not a list`
		if err == nil || err.Error() != want {
			t.Fatalf("got %v\nwant %s", err, want)
		}
	})
}

func mustParse(t *testing.T, src string) *Policy {
	t.Helper()
	p, err := Parse("kyn.config.yaml", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDecodeModel(t *testing.T) {
	src := `version: 3
rules:
  full:
    match: [z/*.go, a/*.go]
    exclude: [x, y, x]
    excludeRelated: false
    related: "docs/x.md"
    expect: [touched, exists, touched]
    skipIf: missing
    changeType: [modified, added, added]
    severity: warn
    message: m
    why: w
    flags: [b, a, b]
`
	r := mustParse(t, src).Rules[0]
	want := Rule{
		ID: "full", Match: []string{"z/*.go", "a/*.go"}, Exclude: []string{"x", "y"},
		RelatedText: "docs/x.md", ExcludeRelated: false,
		Expect: []Assertion{"exists", "touched"}, SkipIf: "missing",
		ChangeType: []ChangeType{"added", "modified"}, Severity: "warn",
		Message: "m", Why: "w", Flags: []string{"a", "b"},
		Origin: Position{3, 3}, MatchPos: Position{4, 5}, RelatedPos: Position{7, 5},
	}
	got := *r
	if got.Selector == nil || got.Related == nil {
		t.Fatal("a validated rule has a Selector and a Related")
	}
	got.Selector, got.Related = nil, nil
	got.fields, got.path = nil, ""
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}

	// Defaults, checked once.
	d := mustParse(t, "version: 3\nrules:\n  d:\n    match: a\n    related: b\n    expect: touched\n  n:\n    match: a\n    expect: none\n    message: m\n  e:\n    match: a\n    related: b\n    expect: touched\n    message: ''\n").Rules
	if d[0].ID != "d" || d[1].ID != "e" || d[2].ID != "n" {
		t.Fatalf("order %v", d)
	}
	for _, r := range d[:2] {
		if !r.ExcludeRelated || r.SkipIf != "never" || r.Severity != "error" || r.Message != "" ||
			len(r.Exclude) != 0 || len(r.ChangeType) != 0 || len(r.Flags) != 0 {
			t.Fatalf("defaults wrong: %+v", r)
		}
	}
	if d[2].Severity != "info" || !reflect.DeepEqual(d[2].Expect, []Assertion{"none"}) {
		t.Fatalf("expect none: %+v", d[2])
	}
	// An explicit severity wins over the expect: none default.
	if s := mustParse(t, "version: 3\nrules:\n  n:\n    match: a\n    related: b\n    expect: touched\n    severity: warn\n").Rules[0].Severity; s != "warn" {
		t.Fatalf("severity %q", s)
	}
	// Scalars of other tags read as written; a lone string is a one-item list.
	r3 := mustParse(t, "version: 3\nrules:\n  n:\n    match: 3\n    related: b\n    expect: touched\n    flags: x\n").Rules[0]
	if !reflect.DeepEqual(r3.Match, []string{"3"}) || !reflect.DeepEqual(r3.Flags, []string{"x"}) {
		t.Fatalf("%+v", r3)
	}
}

func TestAnchorsAndMerge(t *testing.T) {
	share := `version: 3
rules:
  story-sync:
    match: &components ["src/**/{name}.component.ts", "lib/**/{name}.component.ts"]
    related: "{dir}/{name}.stories.ts"
    expect: touched
  spec-sync:
    match: *components
    related: "{dir}/{name}.spec.ts"
    expect: touched
`
	want := []string{"src/**/{name}.component.ts", "lib/**/{name}.component.ts"}
	for _, r := range mustParse(t, share).Rules {
		if !reflect.DeepEqual(r.Match, want) {
			t.Fatalf("%s: %v", r.ID, r.Match)
		}
	}

	merge := `version: 3
rules:
  a: &d {match: a.go, related: docs/x.md, expect: touched, skipIf: missing}
  b: {<<: *d, match: b.go, expect: exists}
`
	b := mustParse(t, merge).Rules[1]
	if !reflect.DeepEqual(b.Match, []string{"b.go"}) || b.RelatedText != "docs/x.md" ||
		!reflect.DeepEqual(b.Expect, []Assertion{"exists"}) || b.SkipIf != "missing" {
		t.Fatalf("%+v", b)
	}

	_, err := Parse("kyn.config.yaml", []byte("version: 3\nrules:\n  r:\n    <<: 3\n"))
	want1 := pre + `4:5: rule "r": <<: a merge key takes a mapping or a list of mappings, not a scalar`
	if err == nil || err.Error() != want1 {
		t.Fatalf("got %v\nwant %s", err, want1)
	}

	_, err = Parse("kyn.config.yaml", []byte("version: 3\nrules:\n  a: &a\n    <<: *a\n    match: x\n"))
	if err == nil || !strings.HasPrefix(err.Error(), pre+`4:5: rule "a": <<: `) || !strings.Contains(err.Error(), "refers to the mapping that contains it") {
		t.Fatalf("cycle: %v", err)
	}
}

func TestRuleErrorf(t *testing.T) {
	r := mustParse(t, "version: 3\nrules:\n  r:\n    match: a\n    related: b\n    why: w\n    expect: touched\n").Rules[0]
	cases := []struct{ field, want string }{
		{"match", "4:5"}, {"related", "5:5"}, {"why", "6:5"}, {"flags", "3:3"},
	}
	for _, c := range cases {
		e := r.Errorf(c.field, "boom")
		want := pre + c.want + `: rule "r": ` + c.field + ": boom"
		if e.Error() != want {
			t.Fatalf("got %s\nwant %s", e.Error(), want)
		}
	}
}
