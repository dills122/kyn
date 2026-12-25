package cli

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/dills122/kyn/internal/policy"
)

// defaultConfigNames are searched under --cwd, in this order.
var defaultConfigNames = []string{
	"kyn.config.yaml",
	"kyn.config.yml",
	".kyn.yaml",
	".kyn.yml",
}

// loadPolicy finds, reads and parses the config. cwd is absolute; explicit is
// the --config value, relative to cwd, or "" to search the default names.
// shown is the path as messages and reports name it, and is what policy errors
// carry. A *policy.Error is returned as is; every other error is exit 2.
func loadPolicy(cwd, explicit string) (p *policy.Policy, shown string, err error) {
	path, err := findConfig(cwd, explicit)
	if err != nil {
		return nil, "", err
	}
	shown = displayPath(cwd, path)
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, "", configError(shown, err)
	}
	p, err = policy.Parse(shown, src)
	if err != nil {
		return nil, "", err
	}
	return p, shown, nil
}

// findConfig returns the absolute path of the config to read.
func findConfig(cwd, explicit string) (string, error) {
	names := defaultConfigNames
	if explicit != "" {
		names = []string{explicit}
	}
	for _, name := range names {
		path := name
		if !filepath.IsAbs(path) {
			path = filepath.Join(cwd, path)
		}
		path = filepath.Clean(path)
		// Lstat: a dangling link is found here and fails to read, rather than
		// giving way to the next name.
		_, err := os.Lstat(path)
		switch {
		case err == nil:
			return path, nil
		case !errors.Is(err, fs.ErrNotExist):
			return "", configError(displayPath(cwd, path), err)
		case explicit != "":
			return "", usageError("invalid config: config file not found: %s", displayPath(cwd, path))
		}
	}
	return "", usageError("invalid config: config file not found (searched: %s)", strings.Join(names, ", "))
}

func configError(shown string, err error) error {
	return usageError("invalid config: cannot read config %s: %v", shown, osCause(err))
}

// displayPath is how a config path is shown: slash-separated and relative to
// cwd, or the base name when the file is outside it. Both paths are absolute
// and the comparison is lexical.
func displayPath(cwd, abs string) string {
	rel, err := filepath.Rel(cwd, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return filepath.Base(abs)
	}
	return filepath.ToSlash(rel)
}

// osCause drops the operation and the path, which may be absolute, from a file
// system error and leaves the errno text.
func osCause(err error) error {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		return pathErr.Err
	}
	return err
}
