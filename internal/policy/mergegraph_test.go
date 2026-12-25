package policy

import (
	"fmt"
	"math/rand"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Generated tests draw their inputs from a seeded generator. Each case i uses
// seed base+i; a failure names it. KYN_POLICY_SEED pins base (the default is
// the clock) and KYN_POLICY_CASES sets how many cases run (the default is
// def, a tenth of it under the race detector).
func genCases(t *testing.T, def int) (base int64, n int) {
	t.Helper()
	base, n = time.Now().UnixNano(), def
	if raceEnabled {
		n = (def + 9) / 10
	}
	if s := os.Getenv("KYN_POLICY_SEED"); s != "" {
		v, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			t.Fatalf("KYN_POLICY_SEED: %v", err)
		}
		base = v
	}
	if s := os.Getenv("KYN_POLICY_CASES"); s != "" {
		v, err := strconv.Atoi(s)
		if err != nil || v < 1 {
			t.Fatalf("KYN_POLICY_CASES: %q", s)
		}
		n = v
	}
	return base, n
}

// runCases runs n generated cases. run returns a label for the kind of case,
// counted in the log; a failing case is reported with the command that reruns
// it alone.
func runCases(t *testing.T, base int64, n int, run func(t *testing.T, rng *rand.Rand) string) {
	t.Helper()
	start := time.Now()
	kinds := map[string]int{}
	for i := 0; i < n; i++ {
		seed := base + int64(i)
		func() {
			defer func() {
				if t.Failed() {
					t.Logf("seed %d failed; rerun with KYN_POLICY_SEED=%d KYN_POLICY_CASES=1 go test -run '^%s$' ./internal/policy/",
						seed, seed, t.Name())
				}
			}()
			kinds[run(t, rand.New(rand.NewSource(seed)))]++
		}()
	}
	t.Logf("%d cases from seed %d in %s: %v", n, base, time.Since(start), kinds)
}

// gnode is a mapping of a generated merge graph: a rule, or a mapping that is
// only a merge source. Every mapping carries an anchor.
type gnode struct {
	anchor string
	rule   string // the rule ID, for a rule
	why    string // explicit why, or ""
	flag   string // explicit flags (one string), or ""
	merges [][]gref
	list   []bool // per merge: written as a list even with one source
	open   bool   // being generated: an alias to it closes a cycle
}

// gref is one merge source: a mapping written in place, or an alias.
type gref struct {
	node   *gnode
	inline bool
}

type graphGen struct {
	rng    *rand.Rand
	nodes  []*gnode // every node, in anchor order
	closed []*gnode // finished nodes: an alias to one adds a DAG edge
	refs   int      // merge sources written
	cyclic bool     // aliases to open nodes allowed
}

func (g *graphGen) node(depth int, rule string) *gnode {
	n := &gnode{anchor: fmt.Sprintf("n%d", len(g.nodes)), rule: rule, open: true}
	g.nodes = append(g.nodes, n)
	if g.rng.Intn(2) == 0 {
		n.why = "why-" + n.anchor
	}
	if g.rng.Intn(3) == 0 {
		n.flag = "flag-" + n.anchor
	}
	for m := g.rng.Intn(3); m > 0; m-- {
		var srcs []gref
		for s := 1 + g.rng.Intn(3); s > 0; s-- {
			var src gref
			switch r := g.rng.Intn(10); {
			case g.cyclic && r == 0:
				var open []*gnode
				for _, o := range g.nodes {
					if o.open {
						open = append(open, o)
					}
				}
				src.node = open[g.rng.Intn(len(open))]
			case r < 6 && len(g.closed) > 0:
				src.node = g.closed[g.rng.Intn(len(g.closed))]
			case depth < 4 && len(g.nodes) < 40:
				src = gref{g.node(depth+1, ""), true}
			}
			if src.node != nil {
				srcs = append(srcs, src)
				g.refs++
			}
		}
		if len(srcs) > 0 {
			n.merges = append(n.merges, srcs)
			n.list = append(n.list, len(srcs) > 1 || g.rng.Intn(2) == 0)
		}
	}
	n.open = false
	g.closed = append(g.closed, n)
	return n
}

// write renders a node, in the order the nodes were generated, so every
// anchor comes before its aliases. A rule is a block mapping; a merge source
// generated in place is a flow mapping.
func (g *graphGen) write(b *strings.Builder, n *gnode) {
	var explicit, entries []string
	if n.rule != "" {
		explicit = append(explicit, "match: src/**", "expect: none", "message: msg-"+n.rule)
	}
	if n.why != "" {
		explicit = append(explicit, "why: "+n.why)
	}
	if n.flag != "" {
		explicit = append(explicit, "flags: "+n.flag)
	}
	for i, srcs := range n.merges {
		var parts []string
		for _, s := range srcs {
			var sb strings.Builder
			if s.inline {
				g.write(&sb, s.node)
			} else {
				sb.WriteString("*" + s.node.anchor)
			}
			parts = append(parts, sb.String())
		}
		if n.list[i] {
			entries = append(entries, "<<: ["+strings.Join(parts, ", ")+"]")
		} else {
			entries = append(entries, "<<: "+parts[0])
		}
	}
	// Explicit keys go anywhere; the merges keep their order, which is the
	// order their anchors were generated in.
	for _, e := range explicit {
		i := g.rng.Intn(len(entries) + 1)
		entries = append(entries[:i], append([]string{e}, entries[i:]...)...)
	}
	if n.rule != "" {
		fmt.Fprintf(b, "  %s: &%s\n", n.rule, n.anchor)
		for _, e := range entries {
			b.WriteString("    " + e + "\n")
		}
		return
	}
	fmt.Fprintf(b, "&%s {%s}", n.anchor, strings.Join(entries, ", "))
}

// generateGraph builds a config of rules joined by merges, and the graph.
// Every rule is valid on its own, and every merged key is why, flags, or a
// key the rule writes itself, so the config is valid unless a merge cycle is
// reachable from a rule.
func generateGraph(rng *rand.Rand) (src string, rules []*gnode, g *graphGen) {
	g = &graphGen{rng: rng, cyclic: rng.Intn(3) == 0}
	ids := rng.Perm(26)
	for i := 0; i < 1+rng.Intn(6); i++ {
		rules = append(rules, g.node(0, fmt.Sprintf("r%c", 'a'+ids[i])))
	}
	var b strings.Builder
	b.WriteString("version: 3\nrules:\n")
	for _, r := range rules {
		g.write(&b, r)
	}
	return b.String(), rules, g
}

// cycleFrom reports whether a merge cycle is reachable from n.
func cycleFrom(n *gnode) bool {
	const (
		white = iota
		grey
		black
	)
	color := map[*gnode]int{}
	var visit func(n *gnode) bool
	visit = func(n *gnode) bool {
		color[n] = grey
		for _, srcs := range n.merges {
			for _, s := range srcs {
				if c := color[s.node]; c == grey || c == white && visit(s.node) {
					return true
				}
			}
		}
		color[n] = black
		return false
	}
	return visit(n)
}

// merged returns a node's keys after merging, as YAML merge keys define them:
// explicit keys win, then the merges in order, then each merge's sources in
// order, each source with its own merges applied. memo holds finished nodes.
func merged(n *gnode, memo map[*gnode]map[string]string) map[string]string {
	if m, ok := memo[n]; ok {
		return m
	}
	out := map[string]string{}
	if n.rule != "" {
		out["message"] = "msg-" + n.rule
	}
	if n.why != "" {
		out["why"] = n.why
	}
	if n.flag != "" {
		out["flags"] = n.flag
	}
	for _, srcs := range n.merges {
		for _, s := range srcs {
			for k, v := range merged(s.node, memo) {
				if _, ok := out[k]; !ok {
					out[k] = v
				}
			}
		}
	}
	memo[n] = out
	return out
}

// TestMergeGraphs parses random graphs of anchors, aliases and "<<" merges
// (single mappings and lists, diamonds, chains and cycles through nested
// anchors). Expansion stays within the step bound of checkParse and within
// c*n^2 for n nodes and edges; a reachable cycle gives the cycle error for the
// first such rule in ID order; otherwise each rule has the merged keys.
func TestMergeGraphs(t *testing.T) {
	base, n := genCases(t, 2000)
	runCases(t, base, n, func(t *testing.T, rng *rand.Rand) string {
		src, rules, g := generateGraph(rng)

		steps0 := expandCalls.Load()
		p, err := checkParse(t, []byte(src))
		// Two Parse calls (checkParse repeats it), each at most (rules+4)
		// mappingPairs calls of at most 1+refs steps.
		size := int64(len(g.nodes) + g.refs + 4)
		if steps := expandCalls.Load() - steps0; steps > 4*size*size {
			t.Fatalf("%d steps for %d nodes and edges\n%s", steps, size, src)
		}

		byID := append([]*gnode(nil), rules...)
		sort.Slice(byID, func(i, j int) bool { return byID[i].rule < byID[j].rule })
		for _, r := range byID {
			if cycleFrom(r) {
				want := fmt.Sprintf(`rule %q: <<: a merge key refers to the mapping that contains it; remove the "<<" key`, r.rule)
				if err == nil || err.Detail() != want {
					t.Fatalf("got %v\nwant %s\n%s", err, want, src)
				}
				return "cycle"
			}
		}
		if err != nil {
			t.Fatalf("no cycle, but %v\n%s", err, src)
		}
		memo := map[*gnode]map[string]string{}
		for i, r := range byID {
			got, want := p.Rules[i], merged(r, memo)
			if got.ID != r.rule || got.Message != want["message"] || got.Why != want["why"] ||
				strings.Join(got.Flags, ",") != want["flags"] {
				t.Fatalf("rule %s: got message %q why %q flags %q, want %v\n%s",
					r.rule, got.Message, got.Why, got.Flags, want, src)
			}
		}
		return "valid"
	})
}
