package policy

import "testing"

func TestErrorDetail(t *testing.T) {
	cases := []struct {
		name         string
		e            Error
		detail, full string
	}{
		{"field prefix added", Error{Rule: "r", Field: "expect", Text: "missing is x"}, `rule "r": expect: missing is x`, ""},
		{"text starts with field and colon", Error{Rule: "r", Field: "skipIf", Text: "skipIf: absent is x"}, `rule "r": skipIf: absent is x`, ""},
		{"text starts with match", Error{Rule: "r", Field: "match", Text: `match glob "x": bad`}, `rule "r": match glob "x": bad`, ""},
		{"other field name in text", Error{Rule: "r", Field: "severity", Text: "expect: none rules x"}, `rule "r": severity: expect: none rules x`, ""},
		{"document level", Error{Field: "rules", Text: "rules: is required"}, `rules: is required`, ""},
		{"version has no field", Error{Text: "this kyn reads config version 3"}, `this kyn reads config version 3`, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.e.Detail(); got != c.detail {
				t.Fatalf("Detail() = %q, want %q", got, c.detail)
			}
			c.e.Path, c.e.Pos = "p.yaml", Position{3, 5}
			want := "invalid config: p.yaml:3:5: " + c.detail
			if got := c.e.Error(); got != want {
				t.Fatalf("Error() = %q, want %q", got, want)
			}
		})
	}
}
