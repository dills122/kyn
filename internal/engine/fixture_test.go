package engine_test

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/dills122/kyn/internal/changeset"
	"github.com/dills122/kyn/internal/conformance"
	"github.com/dills122/kyn/internal/policy"
	"gopkg.in/yaml.v3"
)

// configPath is the file name parse gives the policy, so error positions read
// "kyn.config.yaml:<line>:<column>".
const configPath = "kyn.config.yaml"

// parse loads a config, failing the test on any error.
func parse(t *testing.T, src string) *policy.Policy {
	t.Helper()
	p, err := policy.Parse(configPath, []byte(src))
	if err != nil {
		t.Fatalf("parse: %v\n%s", err, src)
	}
	return p
}

// diskSet is a presence function over a fixed set of paths.
func diskSet(paths ...string) func(string) (bool, error) {
	on := append([]string(nil), paths...)
	sort.Strings(on)
	return func(rel string) (bool, error) {
		i := sort.SearchStrings(on, rel)
		return i < len(on) && on[i] == rel, nil
	}
}

// gitSet is a git-mode change set; it sorts both lists.
func gitSet(touched []changeset.Change, removed []string) changeset.Set {
	t := append([]changeset.Change(nil), touched...)
	sort.Slice(t, func(i, j int) bool { return t[i].Path < t[j].Path })
	r := append([]string(nil), removed...)
	sort.Strings(r)
	return changeset.Set{Mode: changeset.ModeGit, RemovalInfo: true, Touched: t, Removed: r}
}

// plainSet is a plain-path change set: every path modified, nothing removed.
func plainSet(paths ...string) changeset.Set {
	ps := append([]string(nil), paths...)
	sort.Strings(ps)
	s := changeset.Set{Mode: changeset.ModePaths}
	for _, p := range ps {
		s.Touched = append(s.Touched, changeset.Change{Path: p, Status: changeset.Modified})
	}
	return s
}

// modified lists paths as modified changes.
func modified(paths ...string) []changeset.Change {
	var out []changeset.Change
	for _, p := range paths {
		out = append(out, changeset.Change{Path: p, Status: changeset.Modified})
	}
	return out
}

// scenarioSet builds the 03 §8 scenario from conformance.Scenario(): its
// policy, a git-mode change set (every modify op touched as modified, every
// delete op removed) and a presence function over base minus the deletes. The
// absent path is not on disk.
func scenarioSet(t *testing.T) (*policy.Policy, changeset.Set, func(string) (bool, error)) {
	t.Helper()
	raw := conformance.Scenario()
	if raw == nil {
		t.Fatal("conformance.Scenario() is nil")
	}
	var sc struct {
		Config string   `yaml:"config"`
		Base   []string `yaml:"base"`
		Head   []struct {
			Op   string `yaml:"op"`
			Path string `yaml:"path"`
		} `yaml:"head"`
		Absent string `yaml:"absent"`
	}
	if err := yaml.Unmarshal(raw, &sc); err != nil {
		t.Fatalf("scenario.yaml: %v", err)
	}
	var touched []changeset.Change
	var removed []string
	deleted := map[string]bool{}
	for _, op := range sc.Head {
		switch op.Op {
		case "modify":
			touched = append(touched, changeset.Change{Path: op.Path, Status: changeset.Modified})
		case "delete":
			removed = append(removed, op.Path)
			deleted[op.Path] = true
		default:
			t.Fatalf("scenario.yaml: unknown op %q", op.Op)
		}
	}
	var disk []string
	for _, p := range sc.Base {
		if !deleted[p] && p != sc.Absent {
			disk = append(disk, p)
		}
	}
	return parse(t, sc.Config), gitSet(touched, removed), diskSet(disk...)
}

// suppliedSet creates each disk path (an empty file) under a new temporary
// directory and reads files as --files there. It returns the directory and
// the plain-path change set.
func suppliedSet(t *testing.T, files, disk []string) (string, changeset.Set) {
	t.Helper()
	dir := t.TempDir()
	for _, f := range disk {
		full := filepath.Join(dir, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(full, nil, 0o600); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	set, err := changeset.FromSupplied(changeset.Input{Cwd: dir, Files: strings.Join(files, ","), Source: "--files"})
	if err != nil {
		t.Fatalf("FromSupplied: %v", err)
	}
	return dir, set
}
