package enginegen

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/dills122/kyn/internal/changeset"
	"github.com/dills122/kyn/internal/engine"
	"github.com/dills122/kyn/internal/policy"
)

// checkInvariants returns the first broken invariant of the plan's Task 9
// "Invariants", or "".
func checkInvariants(c Case) string {
	if n := len(c.Rules); n < 1 || n > 3 {
		return fmt.Sprintf("%d rules", n)
	}
	for i, r := range c.Rules {
		if want := fmt.Sprintf("r%d", i+1); r.ID != want {
			return fmt.Sprintf("rule %d has ID %q", i, r.ID)
		}
		if entryOf(r) == 0 {
			return fmt.Sprintf("rule %s is not a pool entry: %q -> %q", r.ID, r.Match, r.Related)
		}
	}
	if c.Set.Dropped != nil {
		return "Dropped is not empty"
	}
	if !sort.StringsAreSorted(c.Disk) {
		return "Disk is not sorted"
	}
	for i := 1; i < len(c.Disk); i++ {
		if c.Disk[i] == c.Disk[i-1] {
			return "Disk repeats " + c.Disk[i]
		}
	}
	onDisk := func(p string) bool { ok, _ := c.Exists(p); return ok }
	touched := map[string]bool{}
	for i, t := range c.Set.Touched {
		if i > 0 && c.Set.Touched[i-1].Path >= t.Path {
			return "Touched is not sorted and unique"
		}
		if !poolPath(t.Path) {
			return "touched path outside the pool: " + t.Path
		}
		touched[t.Path] = true
	}
	if len(c.Set.Touched) == 0 {
		return "no touched path"
	}
	if !sort.StringsAreSorted(c.Set.Removed) {
		return "Removed is not sorted"
	}
	for i, p := range c.Set.Removed {
		if i > 0 && c.Set.Removed[i-1] == p {
			return "Removed repeats " + p
		}
		if touched[p] {
			return "both touched and removed: " + p
		}
		if !poolPath(p) {
			return "removed path outside the pool: " + p
		}
	}
	for _, p := range c.Disk {
		if !poolPath(p) {
			return "disk path outside the pool: " + p
		}
	}
	switch c.Set.Mode {
	case changeset.ModeGit, changeset.ModeNameStatus:
		if !c.Set.RemovalInfo {
			return "RemovalInfo false outside paths mode"
		}
		for _, t := range c.Set.Touched {
			if !onDisk(t.Path) {
				return "touched path not on disk: " + t.Path
			}
			switch t.Status {
			case changeset.Added, changeset.Modified, changeset.Renamed:
			default:
				return "bad status " + string(t.Status)
			}
		}
	case changeset.ModePaths:
		if c.Set.RemovalInfo || c.Set.Removed != nil {
			return "paths mode with removal information"
		}
		for _, t := range c.Set.Touched {
			if t.Status != changeset.Modified {
				return "paths mode status " + string(t.Status)
			}
			if notClean(t.Path) && !onDisk(t.Path) {
				return "non-clean touched path not on disk: " + t.Path
			}
		}
	default:
		return "bad mode " + string(c.Set.Mode)
	}
	return ""
}

func comboKey(skipIf string, expect []string) string {
	return skipIf + "|" + strings.Join(expect, ",")
}

func TestGenerateParses(t *testing.T) {
	seeds := Seeds(1, Iterations(500))
	entrySeen := map[int]bool{}
	modeSeen := map[changeset.Mode]bool{}
	comboSeen := map[string]bool{}
	errCases := 0
	for _, seed := range seeds {
		c := Generate(seed)
		if again := Generate(seed); again.String() != c.String() {
			t.Fatalf("seed %d: Generate is not deterministic\n%s\n---\n%s", seed, c, again)
		}
		if why := checkInvariants(c); why != "" {
			t.Fatalf("seed %d: invariant broken: %s\n%s", seed, why, c)
		}
		p, err := policy.Parse("kyn.config.yaml", c.Config())
		if err != nil {
			t.Fatalf("seed %d: generated config rejected: %v\n%s", seed, err, c)
		}
		if len(p.Rules) != len(c.Rules) {
			t.Fatalf("seed %d: %d rules parsed, %d generated\n%s", seed, len(p.Rules), len(c.Rules), c)
		}
		modeSeen[c.Set.Mode] = true
		for _, r := range c.Rules {
			entrySeen[entryOf(r)] = true
			if r.Related != "" {
				comboSeen[comboKey(r.SkipIf, r.Expect)] = true
			}
		}
		_, err = engine.Resolve(p, c.Set, engine.Options{Cwd: "/", Exists: c.Exists})
		if err != nil {
			var pe *policy.Error
			var ee *engine.Error
			if !errors.As(err, &pe) && !errors.As(err, &ee) {
				t.Fatalf("seed %d: unexpected resolve error type %T: %v\n%s", seed, err, err, c)
			}
			errCases++
		}
	}
	if os.Getenv("KYN_GEN_SEED") != "" || Iterations(500) != 500 {
		return // coverage is asserted over the default seeds only
	}
	for e := 1; e <= len(entries); e++ {
		if !entrySeen[e] {
			t.Errorf("pool entry %d never generated", e)
		}
	}
	for _, m := range []changeset.Mode{changeset.ModeGit, changeset.ModeNameStatus, changeset.ModePaths} {
		if !modeSeen[m] {
			t.Errorf("mode %s never generated", m)
		}
	}
	combos := AcceptedCombos()
	if len(combos) != 19 {
		t.Errorf("%d accepted combinations, want 19", len(combos))
	}
	for _, cb := range combos {
		if !comboSeen[comboKey(cb.SkipIf, cb.Expect)] {
			t.Errorf("combination skipIf=%q expect=%v never generated", cb.SkipIf, cb.Expect)
		}
	}
	share := float64(errCases) / float64(len(seeds))
	t.Logf("%d cases, %d (%.1f%%) end in a resolve-time or clean error", len(seeds), errCases, 100*share)
	if share < 0.05 || share > 0.40 {
		t.Errorf("error share %.1f%%, want 5%% to 40%%", 100*share)
	}
}

func TestSeedsAndIterations(t *testing.T) {
	t.Setenv("KYN_GEN_SEED", "")
	t.Setenv("KYN_GEN_ITERATIONS", "")
	if got := Seeds(7, 3); fmt.Sprint(got) != "[7 8 9]" {
		t.Errorf("Seeds(7, 3) = %v", got)
	}
	if got := Iterations(42); got != 42 {
		t.Errorf("Iterations(42) = %d", got)
	}
	t.Setenv("KYN_GEN_SEED", "123")
	t.Setenv("KYN_GEN_ITERATIONS", "5")
	if got := Seeds(7, 3); fmt.Sprint(got) != "[123]" {
		t.Errorf("Seeds with KYN_GEN_SEED = %v", got)
	}
	if got := Iterations(42); got != 5 {
		t.Errorf("Iterations with KYN_GEN_ITERATIONS = %d", got)
	}
}
