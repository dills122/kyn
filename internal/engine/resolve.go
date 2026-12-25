package engine

import (
	"fmt"
	"sort"
	"strings"

	"github.com/dills122/kyn/internal/changeset"
	"github.com/dills122/kyn/internal/glob"
	"github.com/dills122/kyn/internal/policy"
)

// Instance is one group of a rule's sources that agree on every variable the
// rule's related template uses (03-instances-and-reports.md §1).
type Instance struct {
	Rule    *policy.Rule
	Name    string             // 03 §2
	Sources []changeset.Change // sorted by Path; Status is the source's status
	Related string             // "" when the rule has no related
	State   State              // "" when the rule has no related
	Touched bool               // the related path is in Set.Touched
}

// SetAside is a changed path a rule's match selected but set aside because it
// has the shape of that rule's related template (03 §5).
type SetAside struct{ RuleID, Path, Template string }

// Resolution is the outcome of matching, binding and resolution, before any
// evaluation.
type Resolution struct {
	Set       changeset.Set  // a copy, with Dropped filled (sorted, de-duplicated)
	Rules     []*policy.Rule // the policy's rules, in ID order
	Instances []Instance     // sorted by rule ID, then Name
	SetAside  []SetAside     // sorted by rule ID, then Path
}

// Resolve groups the change set's touched paths into instances and reads each
// related path's state. Rules run in byte-wise ID order and, within a rule,
// touched paths in byte-wise order; each path finishes every step before the
// next starts (04-grammar.md, "At resolve time"): set aside, exclude and
// match, drop (ModePaths only), the clean check, rule 9, then grouping and
// rules 11 and 10. The first failure is returned: a *policy.Error for rules 9
// to 11, an *Error for a non-clean matched source (exit 3 in git mode, else
// 2), or the presence function's error.
func Resolve(p *policy.Policy, set changeset.Set, opt Options) (*Resolution, error) {
	exists := lstat(opt.Cwd)
	if opt.Exists != nil {
		custom := opt.Exists
		exists = func(_, rel string) (bool, error) { return custom(rel) }
	}
	rs := &resolver{
		set:      set,
		exists:   exists,
		presence: map[string]bool{},
		removed:  map[string]bool{},
		touched:  map[string]bool{},
		dropped:  map[string]bool{},
	}
	for _, r := range set.Removed {
		rs.removed[r] = true
	}
	touched := append(make([]changeset.Change, 0, len(set.Touched)), set.Touched...)
	sort.Slice(touched, func(i, j int) bool { return touched[i].Path < touched[j].Path })
	for _, c := range touched {
		rs.touched[c.Path] = true
	}

	rules := append([]*policy.Rule(nil), p.Rules...)
	sort.SliceStable(rules, func(i, j int) bool { return rules[i].ID < rules[j].ID })

	res := &Resolution{Rules: rules, Instances: []Instance{}, SetAside: []SetAside{}}
	for _, r := range rules {
		insts, aside, err := rs.rule(r, touched)
		if err != nil {
			return nil, err
		}
		res.Instances = append(res.Instances, insts...)
		res.SetAside = append(res.SetAside, aside...)
	}
	sort.SliceStable(res.SetAside, func(i, j int) bool {
		a, b := res.SetAside[i], res.SetAside[j]
		if a.RuleID != b.RuleID {
			return a.RuleID < b.RuleID
		}
		return a.Path < b.Path
	})

	res.Set = set
	res.Set.Touched = touched
	res.Set.Removed = append(make([]string, 0, len(set.Removed)), set.Removed...)
	res.Set.Dropped = make([]string, 0, len(rs.dropped))
	for d := range rs.dropped {
		res.Set.Dropped = append(res.Set.Dropped, d)
	}
	sort.Strings(res.Set.Dropped)
	return res, nil
}

// resolver holds the per-run lookups. presence caches the presence function,
// so each distinct path is read at most once per run. exists takes the role
// its escape error names (roleSource or roleRelated).
type resolver struct {
	set      changeset.Set
	exists   func(role, rel string) (bool, error)
	presence map[string]bool
	removed  map[string]bool
	touched  map[string]bool
	dropped  map[string]bool
}

// present is the presence function, cached. role is what an error calls p.
func (rs *resolver) present(role, p string) (bool, error) {
	if on, ok := rs.presence[p]; ok {
		return on, nil
	}
	on, err := rs.exists(role, p)
	if err != nil {
		return false, err
	}
	rs.presence[p] = on
	return on, nil
}

// state is 02-semantics.md §2: removed, else exists, else missing.
func (rs *resolver) state(q string) (State, error) {
	if rs.removed[q] {
		return StateRemoved, nil
	}
	on, err := rs.present(roleRelated, q)
	if err != nil {
		return "", err
	}
	if on {
		return StateExists, nil
	}
	return StateMissing, nil
}

// rule runs every touched path through rule r and returns its instances,
// sorted by Name, and its set-aside paths, in path order.
func (rs *resolver) rule(r *policy.Rule, touched []changeset.Change) ([]Instance, []SetAside, error) {
	var matchGlobs []*glob.Glob
	for _, g := range r.Match {
		cg, err := glob.Compile(g, true)
		if err != nil {
			return nil, nil, r.Errorf("match", err.Error())
		}
		matchGlobs = append(matchGlobs, cg)
	}
	var vars []string
	if r.Related != nil {
		vars = r.Related.Vars()
	}

	var insts []Instance
	var aside []SetAside
	group := map[string]int{} // instance key -> index in insts
	for _, c := range touched {
		p := c.Path
		// The shape check runs twice per (rule, path): once in SetAside and
		// again inside Selector.Bind. That doubles the worst case of Ruling R3
		// (see the roadmap's "Known bounds carried forward").
		if r.Selector.SetAside(p) {
			if selects(matchGlobs, p) {
				aside = append(aside, SetAside{RuleID: r.ID, Path: p, Template: r.RelatedText})
			}
			continue
		}
		b, ok, bindErr := r.Selector.Bind(p)
		if !ok && bindErr == nil {
			continue // excluded or unmatched
		}
		if rs.set.Mode == changeset.ModePaths {
			on, err := rs.present(roleSource, p)
			if err != nil {
				return nil, nil, err
			}
			if !on {
				rs.dropped[p] = true // 02 §6 fact 3: no resolve-time check runs for it
				continue
			}
		}
		if why := glob.WhyNotClean(p); why != "" {
			exit := 2
			if rs.set.Mode == changeset.ModeGit {
				exit = 3
			}
			return nil, nil, &Error{Exit: exit, Msg: fmt.Sprintf(
				"rule %q: match: %q is selected as a source but is not a clean path (%s); rename the file, or exclude it from that rule",
				r.ID, p, why)}
		}
		if bindErr != nil {
			return nil, nil, r.Errorf("match", bindErr.Error()) // rule 9
		}

		key, name := instanceKey(vars, b)
		related := ""
		if r.Related != nil {
			q := r.Related.Substitute(b)
			if why := glob.WhyNotClean(q); why != "" {
				return nil, nil, r.Errorf("related", fmt.Sprintf(
					"related %q resolves to %q for the source %q, which is not a clean path (%s); change match or related so that every value a capture can take resolves to a clean path",
					r.RelatedText, q, p, why))
			}
			if !r.ExcludeRelated && q == p {
				return nil, nil, r.Errorf("related", fmt.Sprintf(
					"related %q resolves to %q for the source %q, so a file would be related to itself; exclude that path from match or change related",
					r.RelatedText, q, p))
			}
			related = q
		}

		i, seen := group[key]
		if !seen {
			in := Instance{Rule: r, Name: name, Related: related}
			if related != "" {
				st, err := rs.state(related)
				if err != nil {
					return nil, nil, err
				}
				in.State, in.Touched = st, rs.touched[related]
			}
			i = len(insts)
			group[key] = i
			insts = append(insts, in)
		}
		insts[i].Sources = append(insts[i].Sources, c)
	}
	sort.SliceStable(insts, func(i, j int) bool { return insts[i].Name < insts[j].Name })
	return insts, aside, nil
}

// selects reports whether some match glob selects p (Decision 2: a shaped
// path is listed as set aside only then).
func selects(match []*glob.Glob, p string) bool {
	for _, g := range match {
		if _, ok := g.Bind(p); ok {
			return true
		}
	}
	return false
}

// instanceKey returns the instance key, the NUL-joined values of the related
// template's variables, and the instance name (03 §2): the non-empty values
// joined with "/", "." when every value is empty, "(all)" with no variables.
func instanceKey(vars []string, b glob.Bindings) (key, name string) {
	if len(vars) == 0 {
		return "", "(all)"
	}
	vals := make([]string, len(vars))
	var parts []string
	for i, v := range vars {
		vals[i] = b[v]
		if vals[i] != "" {
			parts = append(parts, vals[i])
		}
	}
	name = strings.Join(parts, "/")
	if name == "" {
		name = "."
	}
	return strings.Join(vals, "\x00"), name
}
