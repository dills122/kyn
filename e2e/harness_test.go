package e2e

// Trees, repositories and JSON decoding for the conformance tests that run the
// binary (docs/design/v3/07-conformance.md). Expected values come from the spec
// and internal/conformance, never from what the binary printed.

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dills122/kyn/internal/conformance"
	"github.com/dills122/kyn/internal/testrepo"
	"gopkg.in/yaml.v3"
)

// writeTree writes each slash-separated path under dir, creating parents. A
// file holds its own path, so no two are empty or equal.
func writeTree(t *testing.T, dir string, paths ...string) {
	t.Helper()
	for _, p := range paths {
		full := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir for %s: %v", p, err)
		}
		if err := os.WriteFile(full, []byte(p+"\n"), 0o644); err != nil {
			t.Fatalf("write %s: %v", p, err)
		}
	}
}

// writeConfig writes a config into its own temporary directory, outside every
// fixture tree, and returns its absolute path, for -c.
func writeConfig(t *testing.T, yaml string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "kyn.config.yaml")
	if err := os.WriteFile(path, []byte(yaml), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return path
}

// ruleYAML is a config with one rule; each field is one "key: value" line.
func ruleYAML(id string, fields ...string) string {
	var b strings.Builder
	b.WriteString("version: 3\nrules:\n  " + id + ":\n")
	for _, f := range fields {
		b.WriteString("    " + f + "\n")
	}
	return b.String()
}

// scenarioRepo builds the 03 section 8 scenario from conformance.Scenario().
// kyn.config.yaml is committed on the base, which is origin/main, and the head
// commit is checked out.
func scenarioRepo(t *testing.T) *testrepo.Repo {
	t.Helper()
	var sc struct {
		Config string   `yaml:"config"`
		Base   []string `yaml:"base"`
		Head   []struct {
			Op   string `yaml:"op"`
			Path string `yaml:"path"`
		} `yaml:"head"`
		Ref    string `yaml:"ref"`
		Absent string `yaml:"absent"`
	}
	decoder := yaml.NewDecoder(bytes.NewReader(conformance.Scenario()))
	decoder.KnownFields(true)
	if err := decoder.Decode(&sc); err != nil {
		t.Fatalf("scenario.yaml: %v", err)
	}

	r := testrepo.New(t)
	r.Write("kyn.config.yaml", sc.Config)
	for _, p := range sc.Base {
		r.Write(p, p+" base\n")
	}
	r.Ref(sc.Ref, r.Commit("base"))
	for _, op := range sc.Head {
		switch op.Op {
		case "modify":
			r.Write(op.Path, op.Path+" head\n")
		case "delete":
			r.Remove(op.Path)
		default:
			t.Fatalf("scenario.yaml: unknown op %q", op.Op)
		}
	}
	r.Commit("head")
	if _, err := os.Lstat(filepath.Join(r.Dir(), filepath.FromSlash(sc.Absent))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("scenario.yaml: %q must not be in the tree: %v", sc.Absent, err)
	}
	return r
}

// The structs below hold every key of the 03 section 8 JSON reports. A key that
// a report may omit is a pointer (or a nil slice), so absent and empty differ.

type jsonResult struct {
	RuleID       string     `json:"ruleId"`
	InstanceName string     `json:"instanceName"`
	Status       string     `json:"status"`
	Severity     string     `json:"severity"`
	Message      *string    `json:"message"`
	Reason       *string    `json:"reason"`
	Sources      []string   `json:"sources"`
	Related      *string    `json:"related"`
	RelatedState *string    `json:"relatedState"`
	Touched      *bool      `json:"touched"`
	Flags        []string   `json:"flags"`
	Why          *string    `json:"why"`   // explain only
	Trace        *jsonTrace `json:"trace"` // explain only
}

type jsonTrace struct {
	ChangeType *struct {
		Value   []string `json:"value"`
		Matched bool     `json:"matched"`
	} `json:"changeType"`
	SkipIf *struct {
		Value        string `json:"value"`
		RelatedState string `json:"relatedState"`
		Skipped      bool   `json:"skipped"`
		Clause       string `json:"clause"`
	} `json:"skipIf"`
	Expect []struct {
		Value  string `json:"value"`
		Passed bool   `json:"passed"`
		Clause string `json:"clause"`
	} `json:"expect"`
}

type jsonSummary struct {
	Evaluated int  `json:"evaluated"`
	Passed    int  `json:"passed"`
	Failed    int  `json:"failed"`
	Info      int  `json:"info"`
	Skipped   int  `json:"skipped"`
	Errors    int  `json:"errors"`
	Warnings  int  `json:"warnings"`
	Empty     bool `json:"empty"`
}

type jsonSetAside struct {
	RuleID   string  `json:"ruleId"`
	Path     string  `json:"path"`
	Template *string `json:"template"` // explain only
}

// jsonReport is a check or explain envelope. explain has no ok, headline,
// summary or flags.
type jsonReport struct {
	OK                    *bool          `json:"ok"`
	Headline              *string        `json:"headline"`
	InputMode             string         `json:"inputMode"`
	RemovalInfo           bool           `json:"removalInfo"`
	Summary               *jsonSummary   `json:"summary"`
	Flags                 []string       `json:"flags"`
	RulesWithoutInstances []string       `json:"rulesWithoutInstances"`
	SetAside              []jsonSetAside `json:"setAside"`
	Results               []jsonResult   `json:"results"` // nil with --summary-only
}

type jsonPreview struct {
	InputMode        string   `json:"inputMode"`
	RemovalInfo      bool     `json:"removalInfo"`
	ChangedCount     int      `json:"changedCount"`
	ChangedFiles     []string `json:"changedFiles"`
	RemovedFiles     []string `json:"removedFiles"`
	DroppedFiles     []string `json:"droppedFiles"`
	MatchedInstances int      `json:"matchedInstances"`
	Rules            []struct {
		RuleID           string   `json:"ruleId"`
		MatchedInstances int      `json:"matchedInstances"`
		SetAside         []string `json:"setAside"`
		Instances        []struct {
			InstanceName string   `json:"instanceName"`
			Sources      []string `json:"sources"`
			Related      *string  `json:"related"`
			RelatedState *string  `json:"relatedState"`
		} `json:"instances"`
	} `json:"rules"`
}

// decode reads one JSON document into v. An unknown key or anything after the
// document fails the test.
func decode(t *testing.T, stdout string, v any) {
	t.Helper()
	decoder := json.NewDecoder(strings.NewReader(stdout))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(v); err != nil {
		t.Fatalf("decode JSON: %v\n--- input ---\n%s", err, stdout)
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		t.Fatalf("decode JSON: data after the document (%v)\n--- input ---\n%s", err, stdout)
	}
}

// TestProjectFixtures checks that the hand-written projects are well formed:
// scenarios.json has no unknown field, every golden is referenced by a
// scenario, and JSON goldens have the report layout.
func TestProjectFixtures(t *testing.T) {
	projects, err := filepath.Glob(filepath.Join("projects", "*"))
	if err != nil || len(projects) == 0 {
		t.Fatalf("no project fixtures: %v", err)
	}
	for _, dir := range projects {
		t.Run(filepath.Base(dir), func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join(dir, "scenarios.json"))
			if err != nil {
				t.Fatalf("read scenarios.json: %v", err)
			}
			var scenarios []scenario
			decode(t, string(data), &scenarios)

			referenced := map[string]bool{}
			for _, sc := range scenarios {
				if sc.Golden != "" {
					referenced[sc.Golden] = true
				}
			}

			goldens, err := os.ReadDir(filepath.Join(dir, "testdata"))
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("read testdata: %v", err)
			}
			for _, golden := range goldens {
				if !referenced[golden.Name()] {
					t.Errorf("golden %q is not referenced by any scenario", golden.Name())
					continue
				}
				checkGoldenLayout(t, filepath.Join(dir, "testdata", golden.Name()))
			}
		})
	}
}

// checkGoldenLayout holds a JSON golden to two-space indentation, one key or
// element per line, and a trailing newline. Text goldens are left alone.
func checkGoldenLayout(t *testing.T, path string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	got := normalizeGoldenText(string(data))
	if !strings.HasPrefix(got, "{") {
		return
	}
	var indented bytes.Buffer
	if err := json.Indent(&indented, []byte(strings.TrimRight(got, "\n")), "", "  "); err != nil {
		t.Errorf("%s: invalid JSON: %v", path, err)
		return
	}
	if want := indented.String() + "\n"; got != want {
		t.Errorf("%s: not in the report layout\n--- got ---\n%s\n--- want ---\n%s", path, got, want)
	}
}
