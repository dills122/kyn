package glob

import (
	"strings"
	"testing"
)

// TestMutationsAreCaught plants each known matcher bug and requires the
// hand-written layer 0 rows to fail. The flags are set sequentially and
// restored, never touched concurrently.
func TestMutationsAreCaught(t *testing.T) {
	rows := loadLayer0(t)
	if failures := layer0Failures(rows); len(failures) != 0 {
		t.Fatalf("layer 0 fails without a mutation: %v", failures)
	}
	cases := []struct {
		name string
		set  func(bool)
		row  string
	}{
		{"qByte", func(v bool) { mut.qByte = v }, "q-multibyte"},
		{"shortest", func(v bool) { mut.shortest = v }, "longest-first"},
		{"shapeIndependent", func(v bool) { mut.shapeIndependent = v }, "shape-repeat-differ"},
	}
	for _, c := range cases {
		func() {
			c.set(true)
			defer c.set(false)
			failures := layer0Failures(rows)
			if len(failures) == 0 {
				t.Errorf("mutation %s survived layer 0", c.name)
				return
			}
			caught := false
			for _, f := range failures {
				if strings.HasPrefix(f, c.row+": ") {
					caught = true
				}
			}
			if !caught {
				t.Errorf("mutation %s was not caught by row %s: %v", c.name, c.row, failures)
			}
			t.Logf("mutation %s caught by %d rows: %v", c.name, len(failures), failures)
		}()
	}
}
