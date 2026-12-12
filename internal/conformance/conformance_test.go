package conformance

import "testing"

func TestLoaders(t *testing.T) {
	git := Layer1Git()
	plain := Layer1Plain()
	table := RuleTable()
	invalid := Invalid()
	renders := Renderings()
	headlines := Headlines()
	empty := Empty()
	_ = Scenario()

	// Data lands in Tasks 2-6; each count is skipped while its data is empty.
	counts := []struct {
		name string
		got  int
		want int
		min  bool
	}{
		{"Layer1Git", len(git), 95, false},
		{"Layer1Plain", len(plain), 76, false},
		{"RuleTable", len(table), 36, false},
		{"Renderings", len(renders), 10, false},
		{"Headlines", len(headlines), 6, false},
		{"Empty", len(empty), 5, false},
		{"Invalid", len(invalid), 30, true},
	}
	for _, c := range counts {
		t.Run(c.name, func(t *testing.T) {
			if c.got == 0 {
				t.Skip("data lands in Tasks 2–6")
			}
			if c.min && c.got < c.want {
				t.Fatalf("got %d, want >= %d", c.got, c.want)
			}
			if !c.min && c.got != c.want {
				t.Fatalf("got %d, want %d", c.got, c.want)
			}
		})
	}
}

func TestRowLists(t *testing.T) {
	if len(RowsGit) != 5 || len(RowsPlain) != 4 {
		t.Fatalf("rows: git %d, plain %d", len(RowsGit), len(RowsPlain))
	}
}
