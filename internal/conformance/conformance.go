// Package conformance holds hand-written expected outputs for the v3
// contracts, embedded with embed.FS. Only tests import it. It must not import
// internal/glob, internal/policy, internal/changeset, internal/engine or
// internal/render: the oracle is independent of the implementations.
package conformance

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"
)

//go:embed data
var embedded embed.FS

// data is the filesystem the loaders read. Production uses the embedded data;
// tests may swap it for a fixture.
var data fs.FS = embedded

// Cell is one layer 1 truth-table cell.
type Cell struct {
	SkipIf  string   `json:"skipIf"`  // "", "missing", "exists", "absent"
	Expect  []string `json:"expect"`  // sorted; ["none"] for none
	Row     string   `json:"row"`     // see RowsGit / RowsPlain
	Status  string   `json:"status"`  // "pass", "fail", "info", "skipped"
	Reason  string   `json:"reason"`  // "" on pass and info
	Message string   `json:"message"` // generated message on fail, "" otherwise
	Flags   bool     `json:"flags"`   // the rule's flags were added
	Exit    int      `json:"exit"`    // check exit with --fail-on error
}

// Combo is one (skipIf, expect) combination of the rule 6/7 table.
type Combo struct {
	SkipIf   string   `json:"skipIf"`
	Expect   []string `json:"expect"`
	Accepted bool     `json:"accepted"`
	Rule     int      `json:"rule"`    // 0 when accepted, else 6 or 7
	Message  string   `json:"message"` // exact validation message when rejected
}

// InvalidCase is one invalid-config corpus entry.
type InvalidCase struct {
	Name   string   // directory name
	Config []byte   // kyn.config.yaml
	Args   []string // the arguments after the kyn binary name, starting with "check"
	Files  []string // changed paths (plain input), when the case needs some
	Disk   []string // paths to create before running
	Exit   int
	Stderr string // exact first line of stderr
}

// Rendering is one expected machine or text output.
type Rendering struct {
	Name   string   // file stem, e.g. "check-json"
	Args   []string // the arguments after the kyn binary name, starting with the subcommand
	Exit   int
	Stdout []byte
}

// Headline is one headline-variant case. It is run twice: with "--format",
// "json" appended to Args for JSONHeadline and OK, and with Args as given for
// TextHeadline and Exit.
type Headline struct {
	Name         string
	Config       []byte
	Args         []string // the arguments after the kyn binary name, starting with "check"
	Files        []string
	Disk         []string
	Exit         int
	OK           bool
	JSONHeadline string
	TextHeadline string
}

// RowsGit are the git-mode rows of a layer 1 combination.
var RowsGit = []string{"present-touched", "present-untouched", "removed-delete", "removed-rename", "missing-untouched"}

// RowsPlain are the plain-path rows of a layer 1 combination.
var RowsPlain = []string{"present-touched", "present-untouched", "missing-touched", "missing-untouched"}

// Layer1Git returns the git-mode cells (data/layer1-git.json).
func Layer1Git() []Cell { return readJSONList[Cell]("data/layer1-git.json") }

// Layer1Plain returns the plain-path cells (data/layer1-plain.json).
func Layer1Plain() []Cell { return readJSONList[Cell]("data/layer1-plain.json") }

// RuleTable returns the rule 6/7 combinations (data/rule-table.json).
func RuleTable() []Combo { return readJSONList[Combo]("data/rule-table.json") }

// Scenario returns the 03 section 8 scenario description (data/scenario.yaml),
// or nil while the file is absent.
func Scenario() []byte {
	b, err := fs.ReadFile(data, "data/scenario.yaml")
	if err != nil {
		return nil
	}
	return b
}

// Invalid returns the invalid-config corpus, sorted by Name.
func Invalid() []InvalidCase {
	var out []InvalidCase
	for _, dir := range subdirs("data/invalid") {
		var c struct {
			Args   []string `json:"args"`
			Files  []string `json:"files"`
			Disk   []string `json:"disk"`
			Exit   int      `json:"exit"`
			Stderr string   `json:"stderr"`
		}
		readJSON(path.Join(dir, "case.json"), &c)
		out = append(out, InvalidCase{
			Name: path.Base(dir), Config: mustRead(path.Join(dir, "kyn.config.yaml")),
			Args: c.Args, Files: c.Files, Disk: c.Disk, Exit: c.Exit, Stderr: c.Stderr,
		})
	}
	return out
}

// Renderings returns the rendering goldens (data/render), sorted by Name.
func Renderings() []Rendering { return readRenderings("data/render") }

// Empty returns the empty-run machine outputs (data/empty), sorted by Name.
func Empty() []Rendering { return readRenderings("data/empty") }

// Headlines returns the headline variants (data/headline), sorted by Name.
func Headlines() []Headline {
	var out []Headline
	for _, dir := range subdirs("data/headline") {
		var c struct {
			Args         []string `json:"args"`
			Files        []string `json:"files"`
			Disk         []string `json:"disk"`
			Exit         int      `json:"exit"`
			OK           bool     `json:"ok"`
			JSONHeadline string   `json:"jsonHeadline"`
			TextHeadline string   `json:"textHeadline"`
		}
		readJSON(path.Join(dir, "case.json"), &c)
		out = append(out, Headline{
			Name: path.Base(dir), Config: mustRead(path.Join(dir, "kyn.config.yaml")),
			Args: c.Args, Files: c.Files, Disk: c.Disk, Exit: c.Exit, OK: c.OK,
			JSONHeadline: c.JSONHeadline, TextHeadline: c.TextHeadline,
		})
	}
	return out
}

func readRenderings(dir string) []Rendering {
	var out []Rendering
	for _, name := range names(dir) {
		if !strings.HasSuffix(name, ".json") {
			continue
		}
		stem := strings.TrimSuffix(name, ".json")
		var m struct {
			Args []string `json:"args"`
			Exit int      `json:"exit"`
		}
		readJSON(path.Join(dir, name), &m)
		out = append(out, Rendering{
			Name: stem, Args: m.Args, Exit: m.Exit,
			Stdout: mustRead(path.Join(dir, stem+".out")),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// names lists the sorted entry names of dir, skipping .gitkeep, README.md and
// anything else hidden. A missing directory is empty.
func names(dir string) []string {
	entries, err := fs.ReadDir(data, dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		n := e.Name()
		if strings.HasPrefix(n, ".") || n == "README.md" {
			continue
		}
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

func subdirs(dir string) []string {
	entries, err := fs.ReadDir(data, dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			out = append(out, path.Join(dir, e.Name()))
		}
	}
	sort.Strings(out)
	return out
}

func mustRead(p string) []byte {
	b, err := fs.ReadFile(data, p)
	if err != nil {
		panic(fmt.Sprintf("conformance: read %s: %v", p, err))
	}
	return b
}

func readJSON(p string, v any) {
	dec := json.NewDecoder(bytes.NewReader(mustRead(p)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		panic(fmt.Sprintf("conformance: parse %s: %v", p, err))
	}
}

func readJSONList[T any](p string) []T {
	var out []T
	if _, err := fs.Stat(data, p); err != nil {
		return out
	}
	readJSON(p, &out)
	return out
}
