package changeset

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestLimitedOutputTruncates(t *testing.T) {
	w := &limitedOutput{limit: 4}
	if n, err := w.Write([]byte("abc")); n != 3 || err != nil || w.truncated {
		t.Fatalf("within limit: n=%d err=%v truncated=%v", n, err, w.truncated)
	}
	if n, err := w.Write([]byte("defg")); n != 4 || err != nil || !w.truncated {
		t.Fatalf("over limit: n=%d err=%v truncated=%v", n, err, w.truncated)
	}
	if got := w.buffer.String(); got != "abcd" {
		t.Errorf("buffer = %q", got)
	}
	w2 := &limitedOutput{limit: 2}
	_, _ = w2.Write([]byte("ab"))
	_, _ = w2.Write([]byte("c"))
	if !w2.truncated {
		t.Error("write at full buffer should set truncated")
	}
}

func TestRunGitTruncationIsError(t *testing.T) {
	old := gitOutputLimit
	gitOutputLimit = 3
	defer func() { gitOutputLimit = old }()
	_, _, err := runGit(t.TempDir(), "--version")
	if !errors.Is(err, errGitOutputLimit) {
		t.Fatalf("got %v", err)
	}
}

// TestRunGitTimeoutStopsGit puts a copy of the test binary on PATH as git and
// has it sleep far past the timeout: runGit must stop it and say so.
func TestRunGitTimeoutStopsGit(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	program, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	name := "git"
	if runtime.GOOS == "windows" {
		name = "git.exe"
	}
	if err := os.WriteFile(filepath.Join(dir, name), program, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)

	old := gitCommandTimeout
	gitCommandTimeout = 500 * time.Millisecond
	defer func() { gitCommandTimeout = old }()

	start := time.Now()
	_, _, err = runGit(dir, "-test.run=^TestGitCommandHelperProcess$", "--", "sleep")
	if !errors.Is(err, errGitCommandTimeout) {
		t.Fatalf("got %v, want the timeout error", err)
	}
	if elapsed := time.Since(start); elapsed > 30*time.Second {
		t.Errorf("runGit returned after %s; the process was not stopped", elapsed)
	}
	const want = "git command timed out after 500ms"
	if got := failDetail("partial stderr", err); got != want {
		t.Errorf("failDetail = %q, want %q", got, want)
	}
}

// TestGitCommandHelperProcess is the program TestRunGitTimeoutStopsGit runs as
// git. In an ordinary test run it has no "--" argument and does nothing.
func TestGitCommandHelperProcess(*testing.T) {
	for i, arg := range os.Args {
		if arg == "--" && i+1 < len(os.Args) && os.Args[i+1] == "sleep" {
			time.Sleep(time.Minute)
		}
	}
}
