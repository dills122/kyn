package changeset

// Adapted from internal/changes/git_command.go (v2). v2's copy is deleted at
// cutover; this one is the survivor.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"time"
)

const gitCommandTimeout = 30 * time.Second

// gitOutputLimit is a variable only so a test can lower it.
var gitOutputLimit = 16 * 1024 * 1024

var (
	errGitCommandTimeout = errors.New("git command timed out")
	errGitOutputLimit    = errors.New("git command output exceeded limit")
)

type limitedOutput struct {
	buffer    bytes.Buffer
	limit     int
	truncated bool
}

func (w *limitedOutput) Write(p []byte) (int, error) {
	written := len(p)
	remaining := w.limit - w.buffer.Len()
	if remaining <= 0 {
		w.truncated = written > 0
		return written, nil
	}
	if len(p) > remaining {
		p = p[:remaining]
		w.truncated = true
	}
	_, _ = w.buffer.Write(p)
	return written, nil
}

// runGit runs git in cwd and returns stdout and stderr. A timeout or an
// over-limit stream is an error; the output is never partial.
func runGit(cwd string, args ...string) (stdout, stderr string, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitCommandTimeout)
	defer cancel()

	out := limitedOutput{limit: gitOutputLimit}
	errOut := limitedOutput{limit: gitOutputLimit}
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = cwd
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	runErr := cmd.Run()
	stdout, stderr = out.buffer.String(), errOut.buffer.String()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return stdout, stderr, fmt.Errorf("%w after %s", errGitCommandTimeout, gitCommandTimeout)
	}
	if out.truncated || errOut.truncated {
		return stdout, stderr, fmt.Errorf("%w (%d bytes per stream)", errGitOutputLimit, gitOutputLimit)
	}
	return stdout, stderr, runErr
}
