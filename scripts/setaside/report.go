package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// tally is one table row: a repository and rule set, or one of its rules.
type tally struct {
	commits   int
	instances int
	states    map[string]int  // related state -> instances
	distinct  map[string]bool // paths selected or set aside
	aside     map[string]bool // set aside; true: a source existed every time
	stops     map[string]int
	maxMillis int64
}

func newTally() *tally {
	return &tally{states: map[string]int{}, distinct: map[string]bool{}, aside: map[string]bool{}, stops: map[string]int{}}
}

func reportCmd(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("report", flag.ContinueOnError)
	production := fs.String("production", "", "file of paths classified by hand as production: repository, TAB, rule ID, TAB, path")
	list := fs.Bool("list", false, "print the set-aside paths to classify by hand, in that format, instead of the tables")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return errUsage
	}
	prod := map[string]bool{}
	if *production != "" {
		data, err := os.ReadFile(*production)
		if err != nil {
			return err
		}
		for _, line := range strings.Split(string(data), "\n") {
			if line != "" {
				prod[line] = true
			}
		}
	}
	used := map[string]bool{}
	w := &strings.Builder{}
	sets, rules := &strings.Builder{}, &strings.Builder{}
	fmt.Fprintln(sets, "| Repository | Rule set | Commits | Instances | Related exists / removed / missing | Set-aside paths | No source in tree | Not tests | Stops | Rules never with an instance |")
	fmt.Fprintln(sets, "| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |")
	fmt.Fprintln(rules, "| Repository | Rule | Instances | Distinct paths | Set-aside paths | No source in tree | Not tests | Percent |")
	fmt.Fprintln(rules, "| --- | --- | --- | --- | --- | --- | --- | --- |")
	for _, file := range fs.Args() {
		repo := strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
		recs, err := readRecords(file)
		if err != nil {
			return err
		}
		if len(recs) == 0 {
			return fmt.Errorf("%s: no records", file)
		}
		bySet, byRule, ruleSet := tallyRecords(recs)

		production := func(rule, path string) bool {
			key := repo + "\t" + rule + "\t" + path
			if !prod[key] {
				return false
			}
			used[key] = true
			return true
		}
		for _, set := range sortedKeys(bySet) {
			t := bySet[set]
			never := []string{}
			asides, open, bad := 0, 0, 0
			for _, id := range sortedKeys(byRule) {
				if ruleSet[id] != set {
					continue
				}
				rt := byRule[id]
				if rt.instances == 0 {
					never = append(never, id)
				}
				ruleOpen, ruleBad := 0, 0
				for _, p := range sortedKeys(rt.aside) {
					if !rt.aside[p] {
						ruleOpen++
						if *list {
							fmt.Fprintf(w, "%s\t%s\t%s\n", repo, id, p)
						}
					}
					if production(id, p) {
						ruleBad++
					}
				}
				asides, open, bad = asides+len(rt.aside), open+ruleOpen, bad+ruleBad
				if len(rt.distinct) > 0 {
					fmt.Fprintf(rules, "| %s | %s | %d | %d | %d | %d | %d | %.2f%% |\n", repo, id, rt.instances,
						len(rt.distinct), len(rt.aside), ruleOpen, ruleBad, 100*float64(ruleBad)/float64(len(rt.distinct)))
				}
			}
			fmt.Fprintf(sets, "| %s | %s | %d | %d | %d / %d / %d | %d | %d | %d | %s | %s |\n", repo, set, t.commits, t.instances,
				t.states["exists"], t.states["removed"], t.states["missing"], asides, open, bad, counts(t.stops), orNone(never))
		}
		first, last := recs[0], recs[0]
		for _, rec := range recs {
			if rec.Date < first.Date {
				first = rec
			}
			if rec.Date > last.Date {
				last = rec
			}
		}
		if !*list {
			fmt.Fprintf(w, "%s: %d commits, %s (%s) to %s (%s)\n", repo, len(recs), first.Commit, first.Date, last.Commit, last.Date)
			slow(w, bySet)
			problems(w, recs)
		}
	}
	for key := range prod {
		if !used[key] {
			return fmt.Errorf("%s: no set-aside path %q", *production, key)
		}
	}
	if !*list {
		fmt.Fprintf(w, "\n%s\n%s", sets, rules)
	}
	_, err := io.WriteString(out, w.String())
	return err
}

func tallyRecords(recs []record) (bySet, byRule map[string]*tally, ruleSet map[string]string) {
	bySet, byRule, ruleSet = map[string]*tally{}, map[string]*tally{}, map[string]string{}
	for _, rec := range recs {
		for set, res := range rec.Sets {
			t := bySet[set]
			if t == nil {
				t = newTally()
				bySet[set] = t
			}
			t.commits++
			t.maxMillis = max(t.maxMillis, res.Millis)
			if res.Stop != "" {
				t.stops[res.Stop]++
			}
			for _, id := range res.Rules {
				ruleSet[id] = set
				if byRule[id] == nil {
					byRule[id] = newTally()
				}
			}
			for _, i := range res.Instances {
				rt := byRule[i.Rule]
				t.instances++
				rt.instances++
				t.states[i.State]++
				for _, s := range i.Sources {
					rt.distinct[s] = true
				}
			}
			for _, a := range res.SetAside {
				rt := byRule[a.Rule]
				rt.distinct[a.Path] = true
				before, seen := rt.aside[a.Path]
				rt.aside[a.Path] = a.Counterpart && (before || !seen)
			}
		}
	}
	return bySet, byRule, ruleSet
}

func slow(w *strings.Builder, bySet map[string]*tally) {
	var worst int64
	for _, t := range bySet {
		worst = max(worst, t.maxMillis)
	}
	fmt.Fprintf(w, "  slowest kyn check: %d ms\n", worst)
}

// problems prints each distinct stop and counterpart-lookup failure once.
func problems(w *strings.Builder, recs []record) {
	n, first := map[string]int{}, map[string]string{}
	for _, rec := range recs {
		for set, res := range rec.Sets {
			for kind, msg := range map[string]string{"stop (" + res.Stop + ")": res.Stderr, "counterpart lookup": res.TreeError} {
				if msg == "" {
					continue
				}
				key := set + ": " + kind + ": " + msg
				n[key]++
				first[key] = rec.Commit
			}
		}
	}
	for _, key := range sortedKeys(n) {
		fmt.Fprintf(w, "  %d x %s (for example %s)\n", n[key], key, first[key])
	}
}

func counts(m map[string]int) string {
	var parts []string
	for _, k := range sortedKeys(m) {
		parts = append(parts, fmt.Sprintf("%s: %d", k, m[k]))
	}
	return orNone(parts)
}

func orNone(s []string) string {
	if len(s) == 0 {
		return "none"
	}
	sort.Strings(s)
	return strings.Join(s, ", ")
}
