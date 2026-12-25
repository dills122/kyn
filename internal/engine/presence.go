package engine

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

const maxSymlinks = 255

// Lstat returns the default presence function: a directory entry for rel, a
// clean slash-separated path, exists under cwd. It is lstat on the last
// component, so a dangling symlink exists. A directory component that is a
// symlink is followed, and must stay inside EvalSymlinks(cwd), or the call
// returns an *Error with exit 3. A not-found or ENOTDIR error is
// (false, nil). Any other error is an *Error with exit 3.
func Lstat(cwd string) func(rel string) (bool, error) {
	return func(rel string) (bool, error) {
		root, err := filepath.Abs(cwd)
		if err != nil {
			return false, readError(rel, err)
		}
		root, err = filepath.EvalSymlinks(root)
		if err != nil {
			return false, readError(rel, err)
		}

		pending := strings.Split(rel, "/")
		current := root
		symlinks := 0
		for len(pending) > 0 {
			next := filepath.Join(current, pending[0])
			pending = pending[1:]
			info, err := os.Lstat(next)
			if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
				return false, nil
			}
			if err != nil {
				return false, readError(rel, err)
			}
			if len(pending) == 0 {
				break
			}
			if info.Mode()&os.ModeSymlink == 0 {
				current = next
				continue
			}

			// Where the link resolves, trust the OS: a ".." in a target
			// cannot be cleaned lexically when it follows another link.
			if resolved, err := filepath.EvalSymlinks(next); err == nil {
				if !within(root, resolved) {
					return false, escapeError(rel)
				}
				current = resolved
				continue
			}

			// A dangling or looping link: follow it one step at a time, so
			// that one leading outside is still an error.
			symlinks++
			if symlinks > maxSymlinks {
				return false, readError(rel, syscall.ELOOP)
			}
			target, err := os.Readlink(next)
			if err != nil {
				return false, readError(rel, err)
			}
			if !filepath.IsAbs(target) {
				target = filepath.Join(current, target)
			}
			target = filepath.Clean(target)
			if !within(root, target) {
				return false, escapeError(rel)
			}
			relTarget, err := filepath.Rel(root, target)
			if err != nil {
				return false, readError(rel, err)
			}
			if relTarget != "." {
				pending = append(strings.Split(relTarget, string(filepath.Separator)), pending...)
			}
			current = root
		}
		return true, nil
	}
}

func within(root, candidate string) bool {
	rel, err := filepath.Rel(root, candidate)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func escapeError(rel string) *Error {
	return &Error{Exit: 3, Msg: fmt.Sprintf("related path %q leaves --cwd through a symbolic link", rel)}
}

// readError keeps only the errno text of an OS error, never the absolute path
// it carries.
func readError(rel string, err error) *Error {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		err = pathErr.Err
	}
	return &Error{Exit: 3, Msg: fmt.Sprintf("cannot read the working tree at %q: %v", rel, err)}
}
