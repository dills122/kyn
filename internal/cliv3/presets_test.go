package cliv3

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/dills122/kyn/internal/policy"
)

const cutoverSpec = "../../docs/design/v3/06-cutover.md"

// specPresets returns the preset blocks of the cutover spec by name, each with
// its "# <name>" line turned into "version: 3" and a blank line.
func specPresets(t *testing.T) map[string]string {
	t.Helper()
	src, err := os.ReadFile(cutoverSpec)
	if err != nil {
		t.Fatalf("read spec: %v", err)
	}
	blocks := regexp.MustCompile("(?ms)^```yaml\n# ([a-z-]+)(\n.*?)^```$").FindAllStringSubmatch(string(src), -1)
	if len(blocks) != 4 {
		t.Fatalf("preset blocks in %s: got %d, want 4", cutoverSpec, len(blocks))
	}
	out := make(map[string]string, len(blocks))
	for _, b := range blocks {
		out[b[1]] = "version: 3\n" + b[2]
	}
	return out
}

func TestPresetsMatchSpec(t *testing.T) {
	spec := specPresets(t)
	names := presetNames()
	if want := []string{"api", "iac", "proto", "web-ui"}; !slices.Equal(names, want) {
		t.Fatalf("presetNames() = %v, want %v", names, want)
	}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			want, ok := spec[name]
			if !ok {
				t.Fatalf("no spec block for %q", name)
			}
			got, err := presetConfig(name)
			if err != nil {
				t.Fatalf("presetConfig(%q): %v", name, err)
			}
			if string(got) != want {
				t.Errorf("preset differs from spec\ngot:\n%q\nwant:\n%q", got, want)
			}
			if !strings.HasPrefix(string(got), "version: 3\n\nrules:\n") {
				t.Errorf("preset does not start with the version header: %q", got)
			}
		})
	}
}

func TestPresetsLoad(t *testing.T) {
	tests := []struct {
		name  string
		rules []string
	}{
		{"api", []string{"handler-test", "handler-test-bare", "service-test", "service-test-bare"}},
		{"iac", []string{"module-readme"}},
		{"proto", []string{"proto-gen"}},
		{"web-ui", []string{"story-sync", "tests-sync"}},
	}
	warn := map[string]bool{"module-readme": true, "tests-sync": true}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			src, err := presetConfig(tc.name)
			if err != nil {
				t.Fatalf("presetConfig(%q): %v", tc.name, err)
			}
			p, err := policy.Parse("kyn.config.yaml", src)
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			var ids []string
			for _, r := range p.Rules {
				ids = append(ids, r.ID)
				if r.SkipIf != "missing" {
					t.Errorf("rule %s: skipIf = %q, want missing", r.ID, r.SkipIf)
				}
				want := policy.Severity("error")
				if warn[r.ID] {
					want = "warn"
				}
				if r.Severity != want {
					t.Errorf("rule %s: severity = %q, want %q", r.ID, r.Severity, want)
				}
			}
			slices.Sort(ids)
			if !slices.Equal(ids, tc.rules) {
				t.Errorf("rule IDs = %v, want %v", ids, tc.rules)
			}
		})
	}
}

func TestPresetRulesHaveComments(t *testing.T) {
	ruleLine := regexp.MustCompile(`^  [a-z-]+:$`)
	for _, name := range presetNames() {
		t.Run(name, func(t *testing.T) {
			src, err := presetConfig(name)
			if err != nil {
				t.Fatalf("presetConfig(%q): %v", name, err)
			}
			p, err := policy.Parse("kyn.config.yaml", src)
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			lines := strings.Split(string(src), "\n")
			found := 0
			for i, line := range lines {
				if !ruleLine.MatchString(line) {
					continue
				}
				found++
				if i == 0 || !strings.HasPrefix(lines[i-1], "  # ") {
					t.Errorf("rule line %q has no comment before it", line)
				}
			}
			if found != len(p.Rules) {
				t.Errorf("rule ID lines = %d, want %d", found, len(p.Rules))
			}
		})
	}
}

func TestPresetUnknown(t *testing.T) {
	for _, name := range []string{"x", "", "../presets/api", "api.yaml"} {
		t.Run(name, func(t *testing.T) {
			got, err := presetConfig(name)
			want := `invalid --preset "` + name + `"; expected one of api, iac, proto, web-ui`
			if err == nil || err.Error() != want {
				t.Fatalf("presetConfig(%q) error = %v, want %q", name, err, want)
			}
			if got != nil {
				t.Errorf("presetConfig(%q) = %q, want nil", name, got)
			}
		})
	}
}
