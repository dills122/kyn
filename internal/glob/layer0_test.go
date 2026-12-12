package glob

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

// layer0Row is one hand-written contract row: a rule, a path, and what the
// matcher must say about it.
type layer0Row struct {
	Name           string            `json:"name"`
	Match          []string          `json:"match"`
	Exclude        []string          `json:"exclude"`
	Related        string            `json:"related"`
	ExcludeRelated *bool             `json:"excludeRelated"`
	Path           string            `json:"path"`
	Want           map[string]string `json:"want"`
	NoMatch        bool              `json:"noMatch"`
	SetAside       bool              `json:"setAside"`
	Err            string            `json:"err"`
}

func loadLayer0(t *testing.T) []layer0Row {
	t.Helper()
	data, err := os.ReadFile("testdata/layer0.json")
	if err != nil {
		t.Fatal(err)
	}
	var rows []layer0Row
	if err := json.Unmarshal(data, &rows); err != nil {
		t.Fatalf("testdata/layer0.json: %v", err)
	}
	// A row states one outcome: a binding (want, possibly empty), noMatch,
	// setAside or err. layer0Check reads err first and noMatch or setAside
	// next, so a row that states two would silently test only one.
	for _, row := range rows {
		switch {
		case (row.NoMatch || row.SetAside) && (row.Want != nil || row.Err != ""):
			t.Fatalf("testdata/layer0.json: row %s combines noMatch or setAside with want or err", row.Name)
		case row.NoMatch && row.SetAside:
			t.Fatalf("testdata/layer0.json: row %s combines noMatch with setAside", row.Name)
		}
	}
	return rows
}

// layer0Failures checks every row and returns one message per failing row,
// each starting with the row name.
func layer0Failures(rows []layer0Row) []string {
	var out []string
	for _, row := range rows {
		if msg := layer0Check(row); msg != "" {
			out = append(out, row.Name+": "+msg)
		}
	}
	return out
}

func layer0Check(row layer0Row) string {
	s, err := NewSelector(row.Match, row.Exclude)
	if err != nil {
		return fmt.Sprintf("NewSelector: %v", err)
	}
	if row.Related != "" {
		excl := true
		if row.ExcludeRelated != nil {
			excl = *row.ExcludeRelated
		}
		if _, err := ParseTemplateWith(row.Related, s, Options{ExcludeRelated: excl}); err != nil {
			return fmt.Sprintf("ParseTemplateWith: %v", err)
		}
	}
	if got := s.SetAside(row.Path); got != row.SetAside {
		return fmt.Sprintf("SetAside(%q) = %v, want %v", row.Path, got, row.SetAside)
	}
	b, ok, err := s.Bind(row.Path)
	if row.Err != "" {
		if err == nil {
			return fmt.Sprintf("Bind(%q): want error containing %q, got none", row.Path, row.Err)
		}
		if !strings.Contains(err.Error(), row.Err) {
			return fmt.Sprintf("Bind(%q): error %q does not contain %q", row.Path, err, row.Err)
		}
		return ""
	}
	if err != nil {
		return fmt.Sprintf("Bind(%q): unexpected error %v", row.Path, err)
	}
	if row.NoMatch || row.SetAside {
		if ok {
			return fmt.Sprintf("Bind(%q) matched %v, want no match", row.Path, b)
		}
		return ""
	}
	if !ok {
		return fmt.Sprintf("Bind(%q) did not match, want %v", row.Path, row.Want)
	}
	got := map[string]string{}
	for k, v := range b {
		if k != "dir" {
			got[k] = v
		}
	}
	if len(got) != len(row.Want) {
		return fmt.Sprintf("Bind(%q) = %q, want %q", row.Path, got, row.Want)
	}
	for k, v := range row.Want {
		if g, has := got[k]; !has || g != v {
			return fmt.Sprintf("Bind(%q) = %q, want %q", row.Path, got, row.Want)
		}
	}
	return ""
}

func TestLayer0Rows(t *testing.T) {
	rows := loadLayer0(t)
	if len(rows) == 0 {
		t.Fatal("no layer 0 rows")
	}
	for _, msg := range layer0Failures(rows) {
		t.Error(msg)
	}
}
