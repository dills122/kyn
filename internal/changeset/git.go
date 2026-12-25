package changeset

import (
	"errors"
	"sort"
	"strings"
)

func gitErr(path, msg string) *Error {
	return &Error{Exit: 3, Path: path, Msg: msg}
}

// failDetail turns a runGit failure into message text: git's trimmed stderr,
// or the runner's own error (timeout, output limit, git not found).
func failDetail(stderr string, err error) string {
	if errors.Is(err, errGitCommandTimeout) || errors.Is(err, errGitOutputLimit) {
		return err.Error()
	}
	if s := strings.TrimSpace(stderr); s != "" {
		return s
	}
	return err.Error()
}

func short(sha string) string {
	sha = strings.TrimSpace(sha)
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

// FromGit collects the change set from git (02-semantics.md §6, Git mode).
// It runs `git diff --relative --name-status -z -M <baseSHA>...<headSHA>` from
// cwd and applies no repair. cwd must be an absolute path. Errors are *Error
// with Exit 3.
func FromGit(cwd, base, head string) (Set, error) {
	if strings.HasPrefix(head, "-") {
		return Set{}, gitErr("", `cannot resolve --head `+head+`: a ref cannot begin with "-"`)
	}
	if strings.HasPrefix(base, "-") {
		return Set{}, gitErr("", `cannot resolve --base `+base+`: a ref cannot begin with "-"`)
	}
	headSHA, stderr, err := runGit(cwd, "rev-parse", "--verify", head+"^{commit}")
	if err != nil {
		return Set{}, gitErr("", "cannot resolve --head "+head+": "+failDetail(stderr, err))
	}
	cur, stderr, err := runGit(cwd, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return Set{}, gitErr("", "cannot resolve HEAD: "+failDetail(stderr, err))
	}
	headSHA, cur = strings.TrimSpace(headSHA), strings.TrimSpace(cur)
	if headSHA != cur {
		return Set{}, gitErr("", "--head "+head+" is "+short(headSHA)+" but the working tree is at "+short(cur)+"; check out the head, or pass --head HEAD")
	}
	baseSHA, stderr, err := runGit(cwd, "rev-parse", "--verify", base+"^{commit}")
	if err != nil {
		return Set{}, gitErr("", "cannot resolve --base "+base+": "+failDetail(stderr, err))
	}
	baseSHA = strings.TrimSpace(baseSHA)

	out, stderr, err := runGit(cwd, "diff", "--relative", "--name-status", "-z", "-M", baseSHA+"..."+headSHA)
	if err != nil {
		return Set{}, gitErr("", "git diff failed: "+failDetail(stderr, err))
	}

	set, renameSrc, perr := parseGitZ(out)
	if perr != nil {
		return Set{}, perr
	}

	// Presence: stream order, so the first report is deterministic.
	for _, c := range set.Touched {
		if exists(cwd, c.Path) {
			continue
		}
		var msg string
		d := display(c.Path)
		switch c.Status {
		case Renamed:
			msg = display(renameSrc[c.Path]) + " is renamed to " + d + " in base...head but " + d + " is not in the working tree; check out head"
		case Added:
			msg = d + " is added in base...head but is not in the working tree; check out head"
		default:
			msg = d + " is modified in base...head but is not in the working tree; check out head"
		}
		return Set{}, gitErr(c.Path, msg)
	}

	sort.Slice(set.Touched, func(i, j int) bool { return set.Touched[i].Path < set.Touched[j].Path })
	sort.Strings(set.Removed)
	return set, nil
}

// parseGitZ parses `git diff --name-status -z` output: NUL-separated fields,
// a status token then one path, or two for R<score>. Paths are taken as
// printed. Touched is in stream order and unsorted; renameSrc maps each
// rename destination to its source.
func parseGitZ(out string) (set Set, renameSrc map[string]string, err *Error) {
	set = Set{Mode: ModeGit, RemovalInfo: true}
	renameSrc = map[string]string{}
	seenT, seenR := map[string]bool{}, map[string]bool{}
	add := func(p string, st Status) {
		if !seenT[p] {
			seenT[p] = true
			set.Touched = append(set.Touched, Change{Path: p, Status: st})
		}
	}
	removed := func(p string) {
		if !seenR[p] {
			seenR[p] = true
			set.Removed = append(set.Removed, p)
		}
	}

	fields := strings.Split(out, "\x00")
	if n := len(fields); n > 0 && fields[n-1] == "" {
		fields = fields[:n-1]
	}
	next := func(status string) (string, *Error) {
		if len(fields) == 0 {
			return "", gitErr("", "git printed truncated output after status "+quote(status))
		}
		p := fields[0]
		fields = fields[1:]
		return p, nil
	}
	for len(fields) > 0 {
		status := fields[0]
		fields = fields[1:]
		switch {
		case status == "A" || status == "M" || status == "T" || status == "D":
			p, e := next(status)
			if e != nil {
				return Set{}, nil, e
			}
			switch status {
			case "A":
				add(p, Added)
			case "D":
				removed(p)
			default:
				add(p, Modified)
			}
		case strings.HasPrefix(status, "R"):
			from, e := next(status)
			if e != nil {
				return Set{}, nil, e
			}
			to, e := next(status)
			if e != nil {
				return Set{}, nil, e
			}
			add(to, Renamed)
			renameSrc[to] = from
			removed(from)
		default:
			return Set{}, nil, gitErr("", "git printed unexpected status "+quote(status))
		}
	}
	return set, renameSrc, nil
}

func quote(s string) string { return "\"" + s + "\"" }
