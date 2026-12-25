package engine

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
)

const maxSymlinks = 255

// The roles a presence check names in its escape error (Ruling R18).
const (
	roleSource  = "source"
	roleRelated = "related"
)

// Lstat returns the default presence function: a directory entry for rel, a
// clean slash-separated path, exists under cwd. It is lstat on the last
// component, so a dangling symlink exists. A directory component that is a
// symlink is followed, and the directory it leads to must be inside cwd, or
// the call returns an *Error with exit 3 that names rel as a related path. A
// not-found or ENOTDIR error is (false, nil). Any other error is an *Error
// with exit 3.
func Lstat(cwd string) func(rel string) (bool, error) {
	exists := lstat(cwd)
	return func(rel string) (bool, error) { return exists(roleRelated, rel) }
}

// lstat is Lstat with the role its escape error names: roleSource when the
// drop step checks a plain-mode source, roleRelated for a related path. cwd
// is resolved to its physical root once, on the first call; an error there is
// returned, as a read error for rel, from that call and every later one.
func lstat(cwd string) func(role, rel string) (bool, error) {
	var (
		once     sync.Once
		root     string
		rootInfo fs.FileInfo
		rootErr  error
	)
	resolveRoot := func() {
		if root, rootErr = filepath.Abs(cwd); rootErr != nil {
			return
		}
		if root, rootErr = filepath.EvalSymlinks(root); rootErr != nil {
			return
		}
		rootInfo, rootErr = os.Stat(root)
	}
	return func(role, rel string) (bool, error) {
		once.Do(resolveRoot)
		if rootErr != nil {
			return false, readError(rel, rootErr)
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
				return false, escapeError(role, rel)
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

// escapeError names rel by its role: "related path ..." (Decision 4) or
// "source path ..." (Ruling R18).
func escapeError(role, rel string) *Error {
	return &Error{Exit: 3, Msg: fmt.Sprintf("%s path %q leaves --cwd through a symbolic link", role, rel)}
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
