package policy

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func node(t *testing.T, src string) *yaml.Node {
	t.Helper()
	var n yaml.Node
	if err := yaml.Unmarshal([]byte(src), &n); err != nil {
		t.Fatal(err)
	}
	return n.Content[0]
}

func keys(ps []pair) string {
	var s []string
	for _, p := range ps {
		s = append(s, p.key.Value+"="+p.value.Value)
	}
	return strings.Join(s, ",")
}

func TestMappingPairs(t *testing.T) {
	t.Run("dup is second occurrence of first repeated key", func(t *testing.T) {
		ps, dup, err := mappingPairs(node(t, "a: 1\nb: 2\nb: 3\na: 4\n"))
		if err != nil || dup == nil || dup.Line != 3 || dup.Value != "b" {
			t.Fatalf("dup=%v err=%v", dup, err)
		}
		if len(ps) != 4 {
			t.Fatalf("pairs %s", keys(ps))
		}
	})
	t.Run("explicit overrides merged, no dup", func(t *testing.T) {
		root := node(t, "d: &d {x: 1, y: 2}\nm:\n  <<: *d\n  x: 9\n")
		ps, dup, err := mappingPairs(root.Content[3])
		if err != nil || dup != nil || keys(ps) != "x=9,y=2" {
			t.Fatalf("%s %v %v", keys(ps), dup, err)
		}
	})
	t.Run("earlier merge list entry wins", func(t *testing.T) {
		root := node(t, "a: &a {x: 1}\nb: &b {x: 2, y: 3}\nm:\n  <<: [*a, *b]\n")
		ps, dup, err := mappingPairs(root.Content[5])
		if err != nil || dup != nil || keys(ps) != "x=1,y=3" {
			t.Fatalf("%s %v %v", keys(ps), dup, err)
		}
	})
	t.Run("non-mapping in merge list", func(t *testing.T) {
		_, _, err := mappingPairs(node(t, "<<: [{a: 1}, 5]\n"))
		if err == nil || err.Field != "<<" || err.Text != "a merge key takes a mapping or a list of mappings, not a scalar" {
			t.Fatalf("%+v", err)
		}
	})
	t.Run("cycle", func(t *testing.T) {
		root := node(t, "rules:\n  a: &a\n    <<: *a\n    match: x\n")
		_, _, err := mappingPairs(root.Content[1].Content[1])
		if err == nil || err.Field != "<<" || err.Pos != (Position{3, 5}) ||
			err.Text != `a merge key refers to the mapping that contains it; remove the "<<" key` {
			t.Fatalf("%+v", err)
		}
	})
}

func TestParseMergeEdges(t *testing.T) {
	const p = "invalid config: kyn.config.yaml:"
	cases := []struct{ name, src, want string }{
		{"root cycle", "&a\n<<: *a\nversion: 3\n", p + `2:1: <<: a merge key refers to the mapping that contains it; remove the "<<" key`},
		{"empty merged rules", "version: 3\nrules:\n  <<: {}\n", p + "2:1: rules: must be a non-empty mapping of rule IDs to rules, not an empty mapping"},
		{"bad merge, no version", "<<: 3\n", p + "1:1: this kyn reads config version 3; the file has no version"},
		{"bad merge, version 2", "<<: 3\nversion: 2\n", p + "2:1: this kyn reads config version 3; the file says 2; run a kyn release that reads version 2"},
		{"bad merge, version 3", "version: 3\n<<: 3\n", p + "2:1: <<: a merge key takes a mapping or a list of mappings, not a scalar"},
		{"syntax line", "version: 3\nrules: [\n", p + "2:1: did not find expected node content"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := Parse("kyn.config.yaml", []byte(c.src))
			if err == nil || err.Error() != c.want {
				t.Fatalf("got %v\nwant %s", err, c.want)
			}
		})
	}
}

// A chain whose every level merges the previous one four times is exponential
// without memoization.
func TestMergeChainIsLinear(t *testing.T) {
	var b strings.Builder
	b.WriteString("version: 3\nrules:\n  l0: &l0\n    match: src/**\n    expect: none\n    message: deep\n")
	for i := 1; i <= 30; i++ {
		p := fmt.Sprintf("*l%d", i-1)
		fmt.Fprintf(&b, "  l%d: &l%d\n    <<: [%s, %s, %s, %s]\n", i, i, p, p, p, p)
	}
	start := time.Now()
	pol, err := Parse("kyn.config.yaml", []byte(b.String()))
	elapsed := time.Since(start)
	t.Logf("depth 30 parsed in %s", elapsed)
	if err != nil {
		t.Fatal(err)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("took %s", elapsed)
	}
	if len(pol.Rules) != 31 {
		t.Fatalf("rules %d", len(pol.Rules))
	}
	last := pol.Rules[len(pol.Rules)-1]
	for _, r := range pol.Rules {
		if r.ID == "l9" {
			last = r
		}
	}
	if last.ID != "l9" || len(last.Match) != 1 || last.Match[0] != "src/**" || last.Message != "deep" || len(last.Expect) != 1 || last.Expect[0] != "none" {
		t.Fatalf("merged rule %+v", last)
	}
}
