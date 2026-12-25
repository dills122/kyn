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
// symlink is followed, and the directory it leads to must be inside cwd, or
// the call returns an *Error with exit 3. A not-found or ENOTDIR error is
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
		rootInfo, err := os.Stat(root)
		if err != nil {
			return false, readError(rel, err)
		}

		// The walk is physical: current never names a symlink, so its parent
		// is what ".." means to the OS. Link targets are never cleaned.
		current := root
		// stop ends the walk in current: found or not, it must be inside cwd.
		stop := func(found bool) (bool, error) {
			inside, err := within(rootInfo, current)
			if err != nil {
				return false, readError(rel, err)
			}
			if !inside {
				return false, escapeError(rel)
			}
			return found, nil
		}

		pending := strings.Split(rel, "/")
		symlinks := 0
		for len(pending) > 0 {
			name := pending[0]
			pending = pending[1:]
			switch name {
			case "", ".":
				continue
			case "..":
				current = filepath.Dir(current)
				continue
			}

			next := filepath.Join(current, name)
			info, err := os.Lstat(next)
			if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
				return stop(false)
			}
			if err != nil {
				return false, readError(rel, err)
			}
			if len(pending) == 0 {
				return stop(true)
			}
			if info.Mode()&os.ModeSymlink == 0 {
				if info.Mode().IsRegular() {
					return stop(false)
				}
				current = next
				continue
			}

			symlinks++
			if symlinks > maxSymlinks {
				return false, readError(rel, syscall.ELOOP)
			}
			target, err := os.Readlink(next)
			if err != nil {
				return false, readError(rel, err)
			}
			volume := filepath.VolumeName(target)
			rest := filepath.ToSlash(target[len(volume):])
			if filepath.IsAbs(target) || strings.HasPrefix(rest, "/") {
				if volume == "" {
					volume = filepath.VolumeName(current)
				}
				current = volume + string(filepath.Separator)
			}
			pending = append(strings.Split(rest, "/"), pending...)
		}
		return stop(true)
	}
}

// within reports whether dir, a physical path, is the root directory or below
// it. It compares files, not spellings, so letter case, Windows short names and
// aliases of cwd in an absolute link target do not matter.
func within(root fs.FileInfo, dir string) (bool, error) {
	for {
		info, err := os.Lstat(dir)
		if err != nil {
			return false, err
		}
		if os.SameFile(root, info) {
			return true, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false, nil
		}
		dir = parent
	}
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
