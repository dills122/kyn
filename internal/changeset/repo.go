package changeset

// Adapted from internal/changes/git_command.go (v2). v2's copy is deleted at
// cutover; this one is the survivor.

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// IsGitRepository reports whether cwd is inside a git worktree. A directory
// with no .git entry at or above it is not one. Any other failure, git not
// found, a timeout or git rejecting a repository that is there, is an *Error
// with Exit 3.
func IsGitRepository(cwd string) (bool, error) {
	stdout, stderr, err := runGit(cwd, "rev-parse", "--is-inside-work-tree")
	if err == nil {
		return strings.TrimSpace(stdout) == "true", nil
	}
	detail := failDetail(stderr, err)
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		found, markerErr := hasGitRepositoryMarker(cwd)
		switch {
		case markerErr != nil:
			detail = markerErr.Error()
		case !found:
			return false, nil
		}
	}
	return false, gitErr("", "cannot inspect the git repository: "+detail)
}

// hasGitRepositoryMarker reports whether cwd or a parent holds a .git entry.
func hasGitRepositoryMarker(cwd string) (bool, error) {
	current, err := filepath.Abs(cwd)
	if err != nil {
		return false, err
	}

	for {
		_, err := os.Stat(filepath.Join(current, ".git"))
		switch {
		case err == nil:
			return true, nil
		case !os.IsNotExist(err):
			return false, err
		}

		parent := filepath.Dir(current)
		if parent == current {
			return false, nil
		}
		current = parent
	}
}
