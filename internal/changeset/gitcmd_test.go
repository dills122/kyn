package changeset

import (
	"errors"
	"testing"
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
