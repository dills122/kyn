package policy

import (
	"strings"
	"testing"

	"github.com/dills122/kyn/internal/conformance"
	"gopkg.in/yaml.v3"
)

// resolveCases are the corpus cases that are raised at resolve time (rules 9
// to 11). Parse must accept their config; Rule.Errorf must reproduce the
// corpus line, which pins the positions Plan 5 needs.
var resolveCases = map[string]struct{ rule, field, text string }{
	"r9-overlap": {"go-test", "match", `"internal/order_handler.go" matches two match globs with different bindings: "internal/**/{name}_{handler,service}.go" binds name=order, "internal/**/{name}.go" binds name=order_handler; make the globs not overlap`},
	"r10-self":   {"r", "related", `related "src/main.go" resolves to "src/main.go" for the source "src/main.go", so a file would be related to itself; exclude that path from match or change related`},
	"r11-dotdot": {"r", "related", `related "{n}/{n}/x.txt" resolves to "../../x.txt" for the source "src/..x.go", which is not a clean path (a segment is ".."); change match or related so that every value a capture can take resolves to a clean path`},
}

func TestInvalidCorpus(t *testing.T) {
	cases := conformance.Invalid()
	if len(cases) == 0 {
		t.Fatal("empty invalid corpus")
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			isResolve := strings.HasPrefix(c.Name, "r9-") || strings.HasPrefix(c.Name, "r10-") || strings.HasPrefix(c.Name, "r11-")
			p, err := Parse("kyn.config.yaml", c.Config)
			if !isResolve {
				if err == nil {
					t.Fatalf("Parse succeeded, want %q", c.Stderr)
				}
				if _, ok := err.(*Error); !ok {
					t.Fatalf("error is %T, want *Error", err)
				}
				if got := err.Error(); got != c.Stderr {
					t.Fatalf("got  %s\nwant %s", got, c.Stderr)
				}
				return
			}
			rc, ok := resolveCases[c.Name]
			if !ok {
				t.Fatalf("resolve-time case %s has no hardcoded field and text", c.Name)
			}
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			var rule *Rule
			for _, r := range p.Rules {
				if r.ID == rc.rule {
					rule = r
				}
			}
			if rule == nil {
				t.Fatalf("rule %q not found", rc.rule)
			}
			if got := rule.Errorf(rc.field, rc.text).Error(); got != c.Stderr {
				t.Fatalf("got  %s\nwant %s", got, c.Stderr)
			}
		})
	}
	for name := range resolveCases {
		found := false
		for _, c := range cases {
			found = found || c.Name == name
		}
		if !found {
			t.Errorf("resolve case %s is not in the corpus", name)
		}
	}
}

func TestValidConfigs(t *testing.T) {
	var scenario struct {
		Config string `yaml:"config"`
	}
	if err := yaml.Unmarshal(conformance.Scenario(), &scenario); err != nil {
		t.Fatal(err)
	}
	if scenario.Config == "" {
		t.Fatal("scenario has no config")
	}
	configs := map[string]string{"scenario": scenario.Config}
	for _, h := range conformance.Headlines() {
		configs["headline/"+h.Name] = string(h.Config)
	}
	for name, body := range grammarExamples {
		configs["spec/"+name] = "version: 3\nrules:" + body
	}
	for name, cfg := range configs {
		t.Run(name, func(t *testing.T) {
			p, err := Parse("kyn.config.yaml", []byte(cfg))
			if err != nil {
				t.Fatal(err)
			}
			if len(p.Rules) == 0 {
				t.Fatal("no rules")
			}
			byID := map[string]*Rule{}
			for _, r := range p.Rules {
				byID[r.ID] = r
			}
			switch name {
			case "spec/needs-story":
				r := byID["needs-story"]
				if r == nil || len(r.Expect) != 1 || r.Expect[0] != "none" || r.SkipIf != "exists" ||
					r.Severity != "info" || len(r.Flags) != 1 || r.Flags[0] != "needsStory" || r.Related == nil {
					t.Fatalf("needs-story: %+v", r)
				}
			case "spec/test-source":
				r := byID["test-source"]
				if r == nil || r.ExcludeRelated || len(r.Expect) != 1 || r.Expect[0] != "exists" ||
					r.SkipIf != "never" || r.Severity != "error" {
					t.Fatalf("test-source: %+v", r)
				}
			}
		})
	}
}

// grammarExamples are the rule examples of 04-grammar.md, each a fragment to
// put under "rules:". Where the spec shows only part of a rule (match and
// related), expect: touched is added so the rule is complete.
var grammarExamples = map[string]string{
	"common": `
  handler-test:
    match: "internal/**/{name}_handler.go"
    related: "{dir}/{name}_handler_test.go"
    expect: touched
    skipIf: missing
`,
	"story-sync": `
  story-sync:
    match: "src/**/{name}.component.{ts,html}"
    related: "{dir}/{name}.stories.ts"
    expect: touched
`,
	"py-test": `
  py-test:
    match: "src/{**pkg}/{name}.py"
    related: "tests/{pkg}/test_{name}.py"
    expect: touched
`,
	"go-test": `
  go-test:
    match: "**/{name}.go"
    related: "{dir}/{name}_test.go"
    expect: touched
    skipIf: missing
`,
	"test-source": `
  test-source:
    match: "**/{name}_test.go"
    related: "{dir}/{name}.go"
    expect: exists
    excludeRelated: false
`,
	"payments-review": `
  payments-review:
    match: "internal/payments/**"
    expect: none
    flags: [paymentsReviewRequired]
    message: "Payments code changed."
`,
	"needs-story": `
  needs-story:
    match: "src/**/{name}.component.ts"
    related: "{dir}/{name}.stories.ts"
    expect: none
    skipIf: exists
    flags: [needsStory]
`,
	"design-review-signal": `
  design-review-signal:
    match: "src/**/{name}.component.{ts,html}"
    related: "{dir}/figma.{name}.json"
    expect: none
    skipIf: absent
    flags: [designReviewRequired]
    message: "A component with a Figma sidecar changed."
`,
	"changelog": `
  changelog:
    match: "**"
    related: "CHANGELOG.md"
    expect: touched
`,
}
