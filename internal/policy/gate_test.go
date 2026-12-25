package policy

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/dills122/kyn/internal/conformance"
)

func TestRuleTable(t *testing.T) {
	table := conformance.RuleTable()
	if len(table) != 36 {
		t.Fatalf("rule table has %d rows, want 36", len(table))
	}
	for _, c := range table {
		name := fmt.Sprintf("%q/%v", c.SkipIf, c.Expect)
		t.Run(name, func(t *testing.T) {
			var b strings.Builder
			b.WriteString("version: 3\nrules:\n  r:\n    match: \"a.go\"\n    related: \"docs/a.md\"\n")
			if c.SkipIf != "" {
				fmt.Fprintf(&b, "    skipIf: %s\n", c.SkipIf)
			}
			fmt.Fprintf(&b, "    expect: [%s]\n", strings.Join(c.Expect, ", "))
			if len(c.Expect) == 1 && c.Expect[0] == "none" {
				b.WriteString("    message: \"m\"\n")
			}
			_, err := Parse("kyn.config.yaml", []byte(b.String()))
			if c.Accepted {
				if err != nil {
					t.Fatalf("want accepted, got %v", err)
				}
				return
			}
			var pe *Error
			if !errors.As(err, &pe) {
				t.Fatalf("want rejection, got %v", err)
			}
			if want := `rule "r": ` + c.Message; pe.Detail() != want {
				t.Fatalf("got  %s\nwant %s", pe.Detail(), want)
			}
		})
	}
}

func TestRule7Corpus(t *testing.T) {
	n := 0
	for _, c := range conformance.Invalid() {
		if !strings.HasPrefix(c.Name, "r7-") {
			continue
		}
		n++
		t.Run(c.Name, func(t *testing.T) {
			_, err := Parse("kyn.config.yaml", c.Config)
			if err == nil || err.Error() != c.Stderr {
				t.Fatalf("got  %v\nwant %s", err, c.Stderr)
			}
		})
	}
	if n != 2 {
		t.Fatalf("ran %d r7 corpus cases, want 2", n)
	}
}

func TestReachable(t *testing.T) {
	cases := []struct {
		expect        []Assertion
		gate          Gate
		canPass, fail bool
	}{
		{[]Assertion{"exists"}, "exists", false, true},
		{[]Assertion{"absent"}, "exists", true, false},
		{[]Assertion{"absent", "touched"}, "never", false, true},
		{[]Assertion{"absent", "touched"}, "missing", false, true},
		{[]Assertion{"absent"}, "missing", true, true},
		{[]Assertion{"exists"}, "missing", true, true},
		{[]Assertion{"touched"}, "exists", false, true},
		{[]Assertion{"touched"}, "never", true, true},
	}
	for _, c := range cases {
		p, f := reachable(c.expect, c.gate)
		if p != c.canPass || f != c.fail {
			t.Errorf("reachable(%v, %q) = (%v, %v), want (%v, %v)", c.expect, c.gate, p, f, c.canPass, c.fail)
		}
	}
}
