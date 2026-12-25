package e2e

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dills122/kyn/internal/policy"
)

// TestStagedProjects checks that the hand-written v3 projects are well formed.
// It compares nothing with kyn output. The cutover renames projects-v3 to
// projects and deletes this test.
func TestStagedProjects(t *testing.T) {
	const projectsDir = "projects-v3"

	entries, err := os.ReadDir(projectsDir)
	if err != nil {
		t.Fatalf("read %s: %v", projectsDir, err)
	}

	projects := 0
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		projects++
		dir := filepath.Join(projectsDir, entry.Name())
		t.Run(entry.Name(), func(t *testing.T) {
			checkStagedProject(t, dir)
		})
	}
	if projects == 0 {
		t.Fatalf("no project fixtures found under %s", projectsDir)
	}
}

func checkStagedProject(t *testing.T, dir string) {
	t.Helper()

	config, err := os.ReadFile(filepath.Join(dir, "kyn.config.yaml"))
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	if _, err := policy.Parse("kyn.config.yaml", config); err != nil {
		t.Fatalf("parse config: %v", err)
	}

	data, err := os.ReadFile(filepath.Join(dir, "scenarios.json"))
	if err != nil {
		t.Fatalf("read scenarios.json: %v", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var scenarios []scenario
	if err := decoder.Decode(&scenarios); err != nil {
		t.Fatalf("parse scenarios.json: %v", err)
	}
	if len(scenarios) == 0 {
		t.Fatal("scenarios.json declares no scenarios")
	}

	referenced := map[string]bool{}
	for _, sc := range scenarios {
		if sc.Golden == "" {
			continue
		}
		referenced[sc.Golden] = true
		if _, err := os.Stat(filepath.Join(dir, "testdata", sc.Golden)); err != nil {
			t.Errorf("scenario %q: golden: %v", sc.Name, err)
		}
	}

	goldens, err := os.ReadDir(filepath.Join(dir, "testdata"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatalf("read testdata: %v", err)
	}
	for _, golden := range goldens {
		if !referenced[golden.Name()] {
			t.Errorf("golden %q is not referenced by any scenario", golden.Name())
			continue
		}
		checkGoldenLayout(t, filepath.Join(dir, "testdata", golden.Name()))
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
