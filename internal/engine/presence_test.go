package engine_test

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"

	"github.com/dills122/kyn/internal/changeset"
	"github.com/dills122/kyn/internal/engine"
	"github.com/dills122/kyn/internal/policy"
)

func writeFile(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
}

// symlink makes a symlink, skipping the test on Windows without the privilege.
func symlink(t *testing.T, target, link string) {
	t.Helper()
	err := os.Symlink(target, link)
	// 1314 is ERROR_PRIVILEGE_NOT_HELD, which does not match fs.ErrPermission.
	if runtime.GOOS == "windows" && (errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.Errno(1314))) {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err != nil {
		t.Fatalf("symlink: %v", err)
	}
}

func TestLstat(t *testing.T) {
	const escape = " leaves --cwd through a symbolic link"
	tests := []struct {
		name    string
		setup   func(t *testing.T, cwd, outside string)
		rel     string
		want    bool
		wantErr string
	}{
		{
			name:  "file",
			setup: func(t *testing.T, cwd, _ string) { writeFile(t, filepath.Join(cwd, "src", "a.go")) },
			rel:   "src/a.go",
			want:  true,
		},
		{name: "absent", rel: "src/a.go"},
		{
			name:  "dangling symlink",
			setup: func(t *testing.T, cwd, _ string) { symlink(t, "nowhere", filepath.Join(cwd, "a.go")) },
			rel:   "a.go",
			want:  true,
		},
		{
			name: "last component links outside",
			setup: func(t *testing.T, cwd, outside string) {
				symlink(t, outside, filepath.Join(cwd, "a.go"))
			},
			rel:  "a.go",
			want: true,
		},
		{
			name: "directory",
			setup: func(t *testing.T, cwd, _ string) {
				writeFile(t, filepath.Join(cwd, "src", "a.go"))
			},
			rel:  "src",
			want: true,
		},
		{
			name:  "below a regular file",
			setup: func(t *testing.T, cwd, _ string) { writeFile(t, filepath.Join(cwd, "a.go")) },
			rel:   "a.go/x.txt",
		},
		{
			name: "directory link to a sibling of cwd",
			setup: func(t *testing.T, cwd, outside string) {
				writeFile(t, filepath.Join(outside, "x.txt"))
				symlink(t, outside, filepath.Join(cwd, "link"))
			},
			rel:     "link/x.txt",
			wantErr: `related path "link/x.txt"` + escape,
		},
		{
			name: "dangling directory link outside",
			setup: func(t *testing.T, cwd, outside string) {
				symlink(t, filepath.Join(outside, "gone"), filepath.Join(cwd, "link"))
			},
			rel:     "link/x.txt",
			wantErr: `related path "link/x.txt"` + escape,
		},
		{
			name: "chain that ends outside",
			setup: func(t *testing.T, cwd, outside string) {
				symlink(t, "second", filepath.Join(cwd, "first"))
				symlink(t, filepath.Join(outside, "gone"), filepath.Join(cwd, "second"))
			},
			rel:     "first/x.txt",
			wantErr: `related path "first/x.txt"` + escape,
		},
		{
			name: "dot-dot after a link that leaves cwd",
			setup: func(t *testing.T, cwd, outside string) {
				writeFile(t, filepath.Join(cwd, "x.txt"))
				if err := os.Mkdir(filepath.Join(outside, "sub"), 0o700); err != nil {
					t.Fatalf("mkdir: %v", err)
				}
				symlink(t, filepath.Join(outside, "sub"), filepath.Join(cwd, "out"))
				symlink(t, "out"+string(filepath.Separator)+"..", filepath.Join(cwd, "link"))
			},
			rel:     "link/x.txt",
			wantErr: `related path "link/x.txt"` + escape,
		},
		{
			name: "dangling dot-dot escape with a matching repo directory",
			setup: func(t *testing.T, cwd, outside string) {
				writeFile(t, filepath.Join(cwd, "d", "x.txt"))
				if err := os.Mkdir(filepath.Join(outside, "sub"), 0o700); err != nil {
					t.Fatalf("mkdir: %v", err)
				}
				symlink(t, filepath.Join(outside, "sub"), filepath.Join(cwd, "out"))
				symlink(t, filepath.FromSlash("out/../d"), filepath.Join(cwd, "dd"))
			},
			rel:     "dd/x.txt",
			wantErr: `related path "dd/x.txt"` + escape,
		},
		{
			name: "dangling dot-dot escape without a repo directory",
			setup: func(t *testing.T, cwd, outside string) {
				if err := os.Mkdir(filepath.Join(outside, "sub"), 0o700); err != nil {
					t.Fatalf("mkdir: %v", err)
				}
				symlink(t, filepath.Join(outside, "sub"), filepath.Join(cwd, "out"))
				symlink(t, filepath.FromSlash("out/../d"), filepath.Join(cwd, "dd"))
			},
			rel:     "dd/x.txt",
			wantErr: `related path "dd/x.txt"` + escape,
		},
		{
			name: "link to a parent directory inside cwd",
			setup: func(t *testing.T, cwd, _ string) {
				writeFile(t, filepath.Join(cwd, "x.txt"))
				if err := os.Mkdir(filepath.Join(cwd, "sub"), 0o700); err != nil {
					t.Fatalf("mkdir: %v", err)
				}
				symlink(t, "..", filepath.Join(cwd, "sub", "up"))
			},
			rel:  "sub/up/x.txt",
			want: true,
		},
		{
			name: "contained dangling link with an absolute real-path target",
			setup: func(t *testing.T, cwd, _ string) {
				resolved, err := filepath.EvalSymlinks(cwd)
				if err != nil {
					t.Fatalf("EvalSymlinks: %v", err)
				}
				symlink(t, filepath.Join(resolved, "gone"), filepath.Join(cwd, "inner"))
			},
			rel: "inner/x.txt",
		},
		{
			name: "contained dangling link with an absolute aliased target",
			setup: func(t *testing.T, cwd, _ string) {
				symlink(t, filepath.Join(cwd, "gone"), filepath.Join(cwd, "inner"))
			},
			rel: "inner/x.txt",
		},
		{
			name: "backslash in a file name",
			setup: func(t *testing.T, cwd, _ string) {
				if runtime.GOOS == "windows" {
					t.Skip("a backslash is a separator on Windows")
				}
				writeFile(t, filepath.Join(cwd, `a\b.txt`))
			},
			rel:  `a\b.txt`,
			want: true,
		},
		{
			name: "relative directory link inside cwd",
			setup: func(t *testing.T, cwd, _ string) {
				writeFile(t, filepath.Join(cwd, "real", "x.txt"))
				symlink(t, "real", filepath.Join(cwd, "inner"))
			},
			rel:  "inner/x.txt",
			want: true,
		},
		{
			// t.TempDir is itself behind a symlink on macOS.
			name: "absolute directory link inside cwd",
			setup: func(t *testing.T, cwd, _ string) {
				writeFile(t, filepath.Join(cwd, "real", "x.txt"))
				symlink(t, filepath.Join(cwd, "real"), filepath.Join(cwd, "inner"))
			},
			rel:  "inner/x.txt",
			want: true,
		},
		{
			name: "absent below a contained dangling link",
			setup: func(t *testing.T, cwd, _ string) {
				symlink(t, "gone", filepath.Join(cwd, "inner"))
			},
			rel: "inner/x.txt",
		},
		{
			// Windows only. A directory junction needs no privilege, and it is
			// caught only because it reports os.ModeSymlink: that holds while
			// go.mod's "go 1.22" keeps GODEBUG winsymlink=0 (the default from
			// go 1.23 on reports a junction as os.ModeIrregular). If that ever
			// changes, the walk passes through the junction and this row must
			// fail loudly, never be skipped or loosened.
			name: "directory junction outside cwd",
			setup: func(t *testing.T, cwd, outside string) {
				if runtime.GOOS != "windows" {
					t.Skip("directory junctions are Windows-only")
				}
				writeFile(t, filepath.Join(outside, "x.txt"))
				link := filepath.Join(cwd, "junction")
				if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, outside).CombinedOutput(); err != nil {
					t.Skipf("mklink /J failed: %v: %s", err, out)
				}
			},
			rel:     "junction/x.txt",
			wantErr: `related path "junction/x.txt"` + escape,
		},
		{
			name: "symlink loop",
			setup: func(t *testing.T, cwd, _ string) {
				symlink(t, "loop", filepath.Join(cwd, "loop"))
			},
			rel:     "loop/x.txt",
			wantErr: fmt.Sprintf(`cannot read the working tree at "loop/x.txt": %v`, syscall.ELOOP),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			base := t.TempDir()
			cwd, outside := filepath.Join(base, "repo"), filepath.Join(base, "sibling")
			for _, d := range []string{cwd, outside} {
				if err := os.Mkdir(d, 0o700); err != nil {
					t.Fatalf("mkdir: %v", err)
				}
			}
			if tt.setup != nil {
				tt.setup(t, cwd, outside)
			}
			got, err := engine.Lstat(cwd)(tt.rel)
			if tt.wantErr == "" {
				if err != nil || got != tt.want {
					t.Fatalf("Lstat(%q) = %v, %v; want %v, nil", tt.rel, got, err, tt.want)
				}
				return
			}
			var e *engine.Error
			if !errors.As(err, &e) || got {
				t.Fatalf("Lstat(%q) = %v, %v; want false, *engine.Error", tt.rel, got, err)
			}
			if e.Exit != 3 || e.Error() != tt.wantErr {
				t.Fatalf("Lstat(%q) error = %d %q; want 3 %q", tt.rel, e.Exit, e.Error(), tt.wantErr)
			}
		})
	}
}

func TestLstatFailureMessage(t *testing.T) {
	cwd := t.TempDir()
	// A NUL byte makes lstat fail with an error other than not-found everywhere.
	_, err := engine.Lstat(cwd)("a\x00\nb.go")
	var e *engine.Error
	if !errors.As(err, &e) || e.Exit != 3 {
		t.Fatalf("error = %v, want *engine.Error with exit 3", err)
	}
	const prefix = `cannot read the working tree at "a\x00\nb.go": `
	if !strings.HasPrefix(e.Msg, prefix) {
		t.Errorf("message = %q, want prefix %q", e.Msg, prefix)
	}
	if strings.Contains(e.Msg, filepath.Base(cwd)) || strings.Contains(e.Msg, "\n") {
		t.Errorf("message = %q leaks the absolute path or holds a newline", e.Msg)
	}
}

func TestLstatMissingCwd(t *testing.T) {
	cwd := filepath.Join(t.TempDir(), "gone")
	exists := engine.Lstat(cwd)
	// cwd is resolved once, on the first call; every call reports its error.
	for _, rel := range []string{"a.go", "b.go"} {
		_, err := exists(rel)
		var e *engine.Error
		if !errors.As(err, &e) || e.Exit != 3 {
			t.Fatalf("%s: error = %v, want *engine.Error with exit 3", rel, err)
		}
		if !strings.Contains(e.Msg, `"`+rel+`"`) {
			t.Errorf("message = %q does not name %q", e.Msg, rel)
		}
		if strings.Contains(e.Msg, cwd) {
			t.Errorf("message = %q holds the absolute path", e.Msg)
		}
	}
}

func TestExitCode(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want int
	}{
		{"nil", nil, 0},
		{"policy", &policy.Error{}, 2},
		{"changeset", &changeset.Error{Exit: 2}, 2},
		{"engine", &engine.Error{Exit: 2}, 2},
		{"other", errors.New("boom"), 3},
		{"wrapped policy", fmt.Errorf("load: %w", &policy.Error{}), 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := engine.ExitCode(tt.err); got != tt.want {
				t.Fatalf("ExitCode(%v) = %d, want %d", tt.err, got, tt.want)
			}
		})
	}
}

func TestDisplay(t *testing.T) {
	tests := []struct{ in, want string }{
		{"src/a.go", "src/a.go"},
		{"src/ü a.go", "src/ü a.go"},
		{"a\nb.go", `"a\nb.go"`},
		{"a\tb.go", `"a\tb.go"`},
		{"a\xffb.go", `"a\xffb.go"`}, // R17: invalid UTF-8 is quoted
		{"a\u202eb.go", `"a\u202eb.go"`},
	}
	for _, tt := range tests {
		if got := engine.Display(tt.in); got != tt.want {
			t.Errorf("Display(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}
