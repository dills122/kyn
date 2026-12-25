package policy

import (
	"regexp"
	"strings"
	"testing"

	"github.com/dills122/kyn/internal/conformance"
)

var validateCorpus = regexp.MustCompile(`^(r2-.*|r3-coverage|r3-self|r4-.*|r5-.*|r6-.*|r8-.*)$`)

func TestValidateCorpus(t *testing.T) {
	n := 0
	for _, c := range conformance.Invalid() {
		if !validateCorpus.MatchString(c.Name) {
			continue
		}
		n++
		t.Run(c.Name, func(t *testing.T) {
			_, err := Parse("kyn.config.yaml", c.Config)
			if err == nil {
				t.Fatal("expected an error")
			}
			if err.Error() != c.Stderr {
				t.Fatalf("got  %s\nwant %s", err.Error(), c.Stderr)
			}
		})
	}
	if n < 20 {
		t.Fatalf("ran %d corpus cases", n)
	}
}

func parseErr(src string) string {
	_, err := Parse("kyn.config.yaml", []byte(src))
	if err == nil {
		return ""
	}
	return strings.TrimPrefix(err.Error(), pre)
}

func TestValidateAuthored(t *testing.T) {
	cases := []struct{ name, rule, want string }{
		{"match empty", "match: []\n    related: b\n    expect: touched", `4:5: rule "r": match: is empty; write at least one glob that selects the rule's source files`},
		{"expect empty", "match: a\n    related: b\n    expect: []", `6:5: rule "r": expect: is empty; write what must be true of the related file (touched, untouched, exists or absent), or none for a rule that only reports`},
		{"expect unknown", "match: a\n    related: b\n    expect: [bogus]", `6:5: rule "r": expect: "bogus" is not an expect value; use touched, untouched, exists, absent or none`},
		{"expect empty string", "match: a\n    related: b\n    expect: ''", `6:5: rule "r": expect: "" is not an expect value; use touched, untouched, exists, absent or none`},
		{"expect none with others", "match: a\n    expect: [none, touched]\n    message: m", `5:5: rule "r": expect: none stands alone; remove it or the other values`},
		{"exists absent", "match: a\n    related: b\n    expect: [exists, absent]", `6:5: rule "r": expect: exists and absent contradict each other; keep one of them`},
		{"skipIf unknown", "match: a\n    related: b\n    expect: touched\n    skipIf: sometimes", `7:5: rule "r": skipIf: "sometimes" is not a skipIf value; use missing or exists, or absent with expect: none`},
		{"skipIf empty", "match: a\n    related: b\n    expect: touched\n    skipIf: ''", `7:5: rule "r": skipIf: "" is not a skipIf value; use missing or exists, or absent with expect: none`},
		{"changeType", "match: a\n    related: b\n    expect: touched\n    changeType: [added, deleted]", `7:5: rule "r": changeType: "deleted" is not a change type; use added, modified or renamed`},
		{"severity", "match: a\n    related: b\n    expect: touched\n    severity: fatal", `7:5: rule "r": severity: "fatal" is not a severity; use info, warn or error`},
		{"severity empty", "match: a\n    related: b\n    expect: touched\n    severity: ''", `7:5: rule "r": severity: "" is not a severity; use info, warn or error`},
		{"related empty written", "match: a\n    related: ''\n    expect: touched", `5:5: rule "r": related must not be empty`},
		{"exclude identical", "match: a/*.go\n    exclude: a/*.go\n    related: b\n    expect: touched", `5:5: rule "r": exclude "a/*.go" is identical to a match glob: delete that match glob instead`},
		{"exclude capture", "match: a/*.go\n    exclude: a/{n}.go\n    related: b\n    expect: touched", `5:5: rule "r": exclude: glob "a/{n}.go": captures are not allowed in exclude`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := parseErr("version: 3\nrules:\n  r:\n    " + c.rule + "\n")
			if got != c.want {
				t.Fatalf("got  %s\nwant %s", got, c.want)
			}
		})
	}
}

func TestValidateOrder(t *testing.T) {
	// A bad glob and a bad expect in one rule: the glob wins.
	got := parseErr("version: 3\nrules:\n  r:\n    match: a/[x]\n    expect: bogus\n")
	wantGlob := `4:5: rule "r": match: glob "a/[x]": v3 globs have no character classes, and [ ] cannot be written literally; use ? in place of each bracket to match a directory such as [slug]`
	if got != wantGlob {
		t.Fatalf("glob should win:\ngot  %s\nwant %s", got, wantGlob)
	}
	// touched without related, and a capture: rule 6 wins over rule 4.
	got = parseErr("version: 3\nrules:\n  r:\n    match: src/{n}.go\n    expect: touched\n")
	if !strings.Contains(got, "related: is required unless expect: none") {
		t.Fatalf("rule 6 should win: %s", got)
	}
	// Rule 6 order: skipIf without related before excludeRelated.
	got = parseErr("version: 3\nrules:\n  r:\n    match: a\n    expect: none\n    message: m\n    excludeRelated: true\n    skipIf: absent\n")
	if !strings.Contains(got, "skipIf: requires related") {
		t.Fatalf("skipIf first: %s", got)
	}
	// Across rules: b is first in the file and invalid, a is second.
	src := "version: 3\nrules:\n  b:\n    match: a/[x]\n  a:\n    match: x\n    expect: bogus\n    related: y\n"
	want := `7:5: rule "a": expect: "bogus" is not an expect value; use touched, untouched, exists, absent or none`
	for i := 0; i < 30; i++ {
		if got := parseErr(src); got != want {
			t.Fatalf("run %d: got %s\nwant %s", i, got, want)
		}
	}
}

func TestPassOrder(t *testing.T) {
	// Pass 1 (decode) for every rule finishes before pass 2 starts.
	src := "version: 3\nrules:\n  z:\n    match: a\n    bogus: 1\n  a:\n    match: x/[y]\n"
	got := parseErr(src)
	if !strings.HasPrefix(got, `5:5: rule "z": bogus: unknown field`) {
		t.Fatalf("got %s", got)
	}
	// Two pass 1 errors: a's is reported.
	src = "version: 3\nrules:\n  b:\n    bogus: 1\n  a:\n    nope: 1\n"
	got = parseErr(src)
	if !strings.HasPrefix(got, `6:5: rule "a": nope: unknown field`) {
		t.Fatalf("got %s", got)
	}
}

func TestValidateSets(t *testing.T) {
	p := mustParse(t, `version: 3
rules:
  go-test:
    match: "**/{name}.go"
    related: "{dir}/{name}_test.go"
    expect: touched
  info:
    match: a
    expect: none
    flags: f
`)
	var gt, info *Rule
	for _, r := range p.Rules {
		switch r.ID {
		case "go-test":
			gt = r
		case "info":
			info = r
		}
	}
	if gt.Selector == nil || gt.Related == nil {
		t.Fatal("Selector and Related must be set")
	}
	if !gt.Selector.SetAside("a_test.go") {
		t.Fatal("a_test.go should be set aside")
	}
	if info.Severity != "info" || info.Related != nil || info.Selector == nil {
		t.Fatalf("%+v", info)
	}
}

func TestOneLineMessages(t *testing.T) {
	cases := []struct{ name, src, want string }{
		{"escaped newline", "version: \"3\\n\"\nrules: {}\n", `the file says "3\n"`},
		{"literal block", "version: |\n  3\nrules: {}\n", `the file says "3\n"`},
		{"tagged str", "version: !!str 3\nrules: {}\n", `the file says !!str 3`},
		{"tagged custom", "version: !v 3\nrules: {}\n", `the file says !v 3`},
		{"excludeRelated tag", "version: 3\nrules:\n  r:\n    match: a\n    excludeRelated: !x true\n", `must be true or false, not !x true`},
		// A tag with no value is shown as written, with no space after it.
		{"tag, no value", "version: !:", `the file says !:`},
		{"str tag, no value", "version: !!str\nrules: {}\n", `the file says !!str`},
		{"null tag, no value", "version: !!null\nrules: {}\n", `the file says !!null`},
		// An empty block scalar is shown as an empty quoted string.
		{"empty folded", "version: >", `the file says ""`},
		{"empty literal", "version: |-\nrules: {}\n", `the file says ""`},
		{"tagged empty literal", "version: !!str |\nrules: {}\n", `the file says !!str ""`},
		{"excludeRelated empty literal", "version: 3\nrules:\n  r:\n    match: a\n    excludeRelated: |\n", `must be true or false, not ""`},
		{"excludeRelated tag, no value", "version: 3\nrules:\n  r:\n    match: a\n    excludeRelated: !x\n", `must be true or false, not !x`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := parseErr(c.src)
			if !strings.HasSuffix(got, c.want) {
				t.Fatalf("got %q, want suffix %q", got, c.want)
			}
		})
	}
	t.Run("top-level key", func(t *testing.T) {
		_, err := Parse("kyn.config.yaml", []byte("version: 3\nrules: {}\n\"a\\nb\": 1\n"))
		if err == nil {
			t.Fatal("want error")
		}
		if want := `unknown top-level key`; !strings.Contains(err.Error(), want) {
			t.Fatalf("got %q", err.Error())
		}
		if strings.ContainsAny(err.Error(), "\n\r") || !strings.Contains(err.Error(), `"a\nb": unknown top-level key`) {
			t.Fatalf("got %q", err.Error())
		}
	})
	t.Run("unknown rule field", func(t *testing.T) {
		got := parseErr("version: 3\nrules:\n  r:\n    \"a\\tb\": 1\n")
		if strings.ContainsAny(got, "\n\r\t") || !strings.Contains(got, `"a\tb": unknown field`) {
			t.Fatalf("got %q", got)
		}
	})
	t.Run("escape byte", func(t *testing.T) {
		_, err := Parse("kyn.config.yaml", []byte("version: \"\\e[31mX\"\nrules: {}\n"))
		if err == nil || strings.ContainsRune(err.Error(), 0x1b) {
			t.Fatalf("got %v", err)
		}
	})
}

func TestEmptyChangeType(t *testing.T) {
	got := parseErr("version: 3\nrules:\n  r:\n    match: a\n    changeType: []\n    expect: none\n    message: m\n")
	want := `5:5: rule "r": changeType: is empty; remove the key to apply to every change type`
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}
