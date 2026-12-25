package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeTree writes files (slash-separated paths) under dir.
func writeTree(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		full := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func configWithRule(id string) string {
	return "version: 3\nrules:\n  " + id + ":\n    match: \"{n}.go\"\n    related: \"{n}.txt\"\n    expect: touched\n"
}

// checkFailure asserts an exit-2 error whose message holds no part of root.
func checkFailure(t *testing.T, err error, root, want string, exact bool) {
	t.Helper()
	if err == nil {
		t.Fatalf("want error %q, got none", want)
	}
	msg := err.Error()
	if exact && msg != want || !exact && !strings.HasPrefix(msg, want) {
		t.Errorf("error = %q, want %q", msg, want)
	}
	if strings.Contains(msg, root) || strings.Contains(msg, filepath.Base(root)+string(filepath.Separator)) {
		t.Errorf("error holds an absolute path: %q", msg)
	}
	if got := testExit(err); got != ExitUsage {
		t.Errorf("exit = %d, want %d", got, ExitUsage)
	}
}

func TestLoadPolicyDiscovery(t *testing.T) {
	names := []string{"kyn.config.yaml", "kyn.config.yml", ".kyn.yaml", ".kyn.yml"}
	for i, name := range names {
		t.Run(name, func(t *testing.T) {
			// name and every later default name exist; name wins.
			dir := t.TempDir()
			files := map[string]string{}
			for j := i; j < len(names); j++ {
				rule := "later"
				if j == i {
					rule = "first"
				}
				files[names[j]] = configWithRule(rule)
			}
			writeTree(t, dir, files)
			p, shown, err := loadPolicy(dir, "")
			if err != nil {
				t.Fatalf("loadPolicy: %v", err)
			}
			if shown != name {
				t.Errorf("shown = %q, want %q", shown, name)
			}
			if len(p.Rules) != 1 || p.Rules[0].ID != "first" {
				t.Errorf("loaded the wrong file: %+v", p.Rules)
			}
		})
	}
}

func TestLoadPolicyErrors(t *testing.T) {
	cases := []struct {
		name     string
		explicit func(cwd string) string
		want     string
		exact    bool
	}{
		{name: "no config", explicit: func(string) string { return "" }, exact: true,
			want: "invalid config: config file not found (searched: kyn.config.yaml, kyn.config.yml, .kyn.yaml, .kyn.yml)"},
		{name: "missing explicit", explicit: func(string) string { return "nope.yaml" }, exact: true,
			want: "invalid config: config file not found: nope.yaml"},
		{name: "missing absolute", exact: true, want: "invalid config: config file not found: nope.yaml",
			explicit: func(cwd string) string { return filepath.Join(cwd, "nope.yaml") }},
		{name: "directory", explicit: func(string) string { return "sub" },
			want: "invalid config: cannot read config sub: "},
		{name: "absolute directory", want: "invalid config: cannot read config sub: ",
			explicit: func(cwd string) string { return filepath.Join(cwd, "sub") }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeTree(t, dir, map[string]string{"sub/keep": ""})
			_, _, err := loadPolicy(dir, tc.explicit(dir))
			checkFailure(t, err, dir, tc.want, tc.exact)
		})
	}
}

// A dangling link at a default name is a config that cannot be read, not a
// reason to use the next name.
func TestLoadPolicyDanglingSymlink(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{"kyn.config.yml": configWithRule("later")})
	if err := os.Symlink("nowhere", filepath.Join(dir, "kyn.config.yaml")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	_, _, err := loadPolicy(dir, "")
	checkFailure(t, err, dir, "invalid config: cannot read config kyn.config.yaml: ", false)
}

func TestLoadPolicyShownPath(t *testing.T) {
	root := t.TempDir()
	cwd := filepath.Join(root, "work")
	writeTree(t, root, map[string]string{
		"work/kyn.config.yaml": configWithRule("r"),
		"work/.kyn/k.yaml":     configWithRule("r"),
		"shared/k.yaml":        configWithRule("r"),
		"shared/bad.yaml":      "version: 3\nrules: []\n",
	})

	cases := []struct{ name, explicit, shown string }{
		{"dot slash", "./kyn.config.yaml", "kyn.config.yaml"},
		{"absolute under cwd", filepath.Join(cwd, "kyn.config.yaml"), "kyn.config.yaml"},
		{"nested", ".kyn/k.yaml", ".kyn/k.yaml"},
		{"sibling relative", "../shared/k.yaml", "k.yaml"},
		{"sibling absolute", filepath.Join(root, "shared", "k.yaml"), "k.yaml"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, shown, err := loadPolicy(cwd, tc.explicit)
			if err != nil {
				t.Fatalf("loadPolicy: %v", err)
			}
			if shown != tc.shown || p == nil {
				t.Errorf("shown = %q (policy %v), want %q", shown, p, tc.shown)
			}
		})
	}

	t.Run("parse error outside cwd", func(t *testing.T) {
		_, _, err := loadPolicy(cwd, "../shared/bad.yaml")
		checkFailure(t, err, root, "invalid config: bad.yaml:2:1: ", false)
	})
}

func TestDisplayPath(t *testing.T) {
	cwd := filepath.Join(t.TempDir(), "work")
	cases := []struct{ abs, want string }{
		{filepath.Join(cwd, "a.yaml"), "a.yaml"},
		{filepath.Join(cwd, "d", "a.yaml"), "d/a.yaml"},
		{filepath.Join(cwd, "..a", "b.yaml"), "..a/b.yaml"},
		{filepath.Join(filepath.Dir(cwd), "a.yaml"), "a.yaml"},
		{filepath.Join(filepath.Dir(cwd), "other", "a.yaml"), "a.yaml"},
		{filepath.Dir(cwd), filepath.Base(filepath.Dir(cwd))},
	}
	for _, tc := range cases {
		if got := displayPath(cwd, tc.abs); got != tc.want {
			t.Errorf("displayPath(%q, %q) = %q, want %q", cwd, tc.abs, got, tc.want)
		}
	}
}
