package policy

import (
	"strings"
	"testing"

	"github.com/dills122/kyn/internal/conformance"
)

func TestDocumentCorpus(t *testing.T) {
	n := 0
	for _, c := range conformance.Invalid() {
		if !strings.HasPrefix(c.Name, "doc-") && c.Name != "r1-duplicate-id" {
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
	if n == 0 {
		t.Fatal("no corpus cases ran")
	}
}

func TestDocumentEdges(t *testing.T) {
	const p = "invalid config: kyn.config.yaml:"
	noVersion := "1:1: this kyn reads config version 3; the file has no version"
	cases := []struct{ name, src, want string }{
		{"empty", "", p + noVersion},
		{"comments only", "# nothing\n", p + noVersion},
		{"top-level list", "- a\n- b\n", p + noVersion},
		{"version 4", "version: 4\n", p + "1:1: this kyn reads config version 3; the file says 4; upgrade to a kyn release that reads version 4"},
		{"version 1", "version: 1\n", p + "1:1: this kyn reads config version 3; the file says 1; run a kyn release that reads version 1"},
		{"version single quoted", "version: '3'\n", p + "1:1: this kyn reads config version 3; the file says '3'"},
		{"version list", "version: [3]\n", p + "1:1: this kyn reads config version 3; the file says a list"},
		{"version null", "version:\n", p + "1:1: this kyn reads config version 3; the file says null"},
		{"second document", "version: 3\nrules:\n  r: {}\n---\nversion: 3\n", p + `5:1: a config file holds one YAML document; remove the "---" separator and what follows`},
		{"syntax error", "version: 3\nrules: [\n", ""},
		{"version twice", "version: 3\nversion: 3\nrules:\n  r: {}\n", p + "2:1: version: appears twice; keep one"},
		{"rules twice", "version: 3\nrules:\n  r: {}\nrules:\n  s: {}\n", p + "4:1: rules: appears twice; keep one"},
		{"merge of scalar", "version: 3\n<<: 5\n", p + "2:1: <<: a merge key takes a mapping or a list of mappings, not a scalar"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := Parse("kyn.config.yaml", []byte(c.src))
			if err == nil {
				t.Fatal("expected an error")
			}
			if c.want == "" {
				if !strings.HasPrefix(err.Error(), p) || !strings.Contains(err.Error(), ":1: ") {
					t.Fatalf("not a syntax error line: %s", err.Error())
				}
				return
			}
			if err.Error() != c.want {
				t.Fatalf("got  %s\nwant %s", err.Error(), c.want)
			}
		})
	}
}

func TestParseValid(t *testing.T) {
	src := "version: 3\nrules:\n  b:\n    match: x\n    related: y\n    expect: touched\n  a:\n    match: x\n    related: y\n    expect: touched\n"
	pol, err := Parse("kyn.config.yaml", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if len(pol.Rules) != 2 || pol.Rules[0].ID != "a" || pol.Rules[0].Origin != (Position{7, 3}) || pol.Rules[1].ID != "b" {
		t.Fatalf("unexpected rules: %+v", pol.Rules)
	}
}

// TestRuleIDOrder pins that rule ID checks run in byte-wise ID order, not
// document order (04, "Always"): the first error does not depend on where a
// rule sits in the file, and a repeated ID is reported at its later key.
func TestRuleIDOrder(t *testing.T) {
	const p = "invalid config: kyn.config.yaml:"
	body := func(id string) string { return "  " + id + ":\n    match: a.go\n    expect: none\n    message: m\n" }
	cases := []struct{ name, src, want string }{
		{"bad IDs, later sorts first", "version: 3\nrules:\n" + body(`"@b"`) + body(`"@a"`),
			p + `7:3: rules: rule ID "@a" is not allowed; use ASCII letters, digits, ".", "_" and "-", starting with a letter or digit`},
		{"bad IDs, earlier sorts first", "version: 3\nrules:\n" + body(`"@a"`) + body(`"@b"`),
			p + `3:3: rules: rule ID "@a" is not allowed; use ASCII letters, digits, ".", "_" and "-", starting with a letter or digit`},
		{"duplicate after a smaller ID", "version: 3\nrules:\n" + body("b") + body("a") + body("b"),
			p + `11:3: rules: rule ID "b" appears twice; give each rule a unique ID`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for i := 0; i < 20; i++ {
				_, err := Parse("kyn.config.yaml", []byte(c.src))
				if err == nil || err.Error() != c.want {
					t.Fatalf("got %v\nwant %s", err, c.want)
				}
			}
		})
	}
}
