package changeset

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Input is one supplied-path request (--files, --files-from or --stdin).
type Input struct {
	Cwd        string    // must be an absolute path
	Files      string    // --files (comma-separated); "" if unused
	Stream     io.Reader // --files-from / --stdin; nil if unused
	Source     string    // "--files", "--files-from <path>" or "stdin", for messages
	NameStatus bool      // --name-status
	Windows    bool
}

// FromSupplied runs steps 1 to 7 of 02-semantics.md §6. Errors are *Error
// with Exit 2. Plain mode returns every path as Modified, with RemovalInfo
// false, nil Removed and nil Dropped (step 8 belongs to the engine).
func FromSupplied(in Input) (Set, error) {
	src := in.Source
	if (in.Files != "") == (in.Stream != nil) {
		return Set{}, supplied(src, 0, "", "internal: exactly one of --files or a stream must be given")
	}

	if in.Files != "" && in.NameStatus {
		return Set{}, supplied(src, 0, "", "internal: --name-status applies only to --files-from and --stdin")
	}

	var es []entry
	add := func(e entry, ok bool, err *Error) *Error {
		if err != nil {
			return err
		}
		if !ok {
			return nil
		}
		e = repair(e, in.Windows)
		if err := structure(e, in.Cwd, in.Windows, src); err != nil {
			return err
		}
		es = append(es, e)
		return nil
	}

	if in.Files != "" {
		items, idx, err := splitFilesIndexed(in.Files)
		if err != nil {
			return Set{}, err
		}
		for i, item := range items {
			e, ok, perr := parseLine(item, false, src, idx[i])
			if err := add(e, ok, perr); err != nil {
				return Set{}, err
			}
		}
	} else {
		r := bufio.NewReader(in.Stream)
		for n := 1; ; n++ {
			line, rerr := r.ReadString('\n')
			if line != "" {
				line = strings.TrimSuffix(line, "\n")
				e, ok, perr := parseLine(line, in.NameStatus, src, n)
				if err := add(e, ok, perr); err != nil {
					return Set{}, err
				}
			}
			if rerr == io.EOF {
				break
			}
			if rerr != nil {
				return Set{}, supplied(src, 0, "", "reading "+src+": "+rerr.Error())
			}
		}
	}

	if err := consistent(es, src); err != nil {
		return Set{}, err
	}
	if err := typos(es, in.Cwd, src); err != nil {
		return Set{}, err
	}

	set := Set{Mode: ModePaths, RemovalInfo: in.NameStatus}
	if in.NameStatus {
		set.Mode = ModeNameStatus
	}
	seenT, seenR := map[string]bool{}, map[string]bool{}
	addTouched := func(p string, st Status) {
		if !seenT[p] {
			seenT[p] = true
			set.Touched = append(set.Touched, Change{Path: p, Status: st})
		}
	}
	addRemoved := func(p string) {
		if !seenR[p] {
			seenR[p] = true
			set.Removed = append(set.Removed, p)
		}
	}
	for _, e := range es {
		switch e.status {
		case 'A':
			addTouched(e.paths[0], Added)
		case 'M', 'T':
			addTouched(e.paths[0], Modified)
		case 'R':
			addTouched(e.paths[1], Renamed)
			addRemoved(e.paths[0])
		case 'D':
			addRemoved(e.paths[0])
		}
	}
	sort.Slice(set.Touched, func(i, j int) bool { return set.Touched[i].Path < set.Touched[j].Path })
	sort.Strings(set.Removed)

	if in.NameStatus {
		if err := presence(es, in.Cwd, src); err != nil {
			return Set{}, err
		}
	}
	return set, nil
}

func exists(cwd, p string) bool {
	_, err := os.Lstat(filepath.Join(cwd, filepath.FromSlash(p)))
	return err == nil
}

// presence is step 7. A, M, T and rename destinations must exist (lstat). When
// one is missing and no listed path at all exists under cwd, the likely cause
// is a wrong --cwd.
func presence(es []entry, cwd, src string) *Error {
	var missing *Error
	anyExists := false
	for _, e := range es {
		for _, p := range e.paths {
			if exists(cwd, p) {
				anyExists = true
			}
		}
		if missing != nil {
			continue
		}
		var p, word, rename string
		switch e.status {
		case 'A':
			p, word = e.paths[0], "added"
		case 'M':
			p, word = e.paths[0], "modified"
		case 'T':
			p, word = e.paths[0], "modified"
		case 'R':
			p, word = e.paths[1], "renamed to"
			rename = e.paths[0]
		default:
			continue
		}
		if !exists(cwd, p) {
			d := display(p)
			msg := d + " is " + word + " in the input but is not in the working tree; check out head"
			if rename != "" {
				msg = display(rename) + " is renamed to " + d + " in the input but " + d + " is not in the working tree; check out head"
			}
			missing = supplied(src, e.line, p, msg)
		}
	}
	if missing == nil {
		return nil
	}
	if !anyExists {
		return supplied(src, 0, "", "none of the listed paths exists under --cwd "+cwd+"; was the list produced from another directory?")
	}
	return missing
}
