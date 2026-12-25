package changeset

// A model-based (state-machine) test of git-mode change collection. A byte
// stream drives a sequence of plain filesystem operations, commits and
// detached checkouts on a real repository while a model tracks the same
// history; every check compares FromGit with what the model says the spec
// requires (02-semantics.md §2 and §6), and feeds git's own non -z output into
// FromSupplied, which must agree (the "one recipe" of §6).
//
// The tests in this file pin git's environment with t.Setenv (FromGit's runGit
// inherits the process environment and the user's global config), so none of
// them can call t.Parallel.

import (
	"errors"
	"fmt"
	"io/fs"
	"math/rand"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dills122/kyn/internal/testrepo"
)

// The path pool: fixed lowercase names in fixed directories. No directory name
// is ever a file name, no two names differ only in case, and every name is
// valid on Windows and printed unquoted by git with core.quotePath=false.
var (
	smDirs  = []string{"", "a", "a/b", "c"}
	smNames = []string{"f1", "f2", "g 3"}
	smPool  = func() []string {
		var out []string
		for _, d := range smDirs {
			for _, n := range smNames {
				out = append(out, path.Join(d, n))
			}
		}
		return out
	}()
)

type smKind int

const (
	smFile smKind = iota
	smLink
)

func (k smKind) String() string {
	if k == smLink {
		return "symlink"
	}
	return "file"
}

// smEntry is one path in a snapshot: a regular file and its bytes, or a
// symlink and its target. Every write and every new symlink uses fresh content,
// so no two paths in one tree ever hold the same entry and git's rename
// detection reduces to exact matches (single distinct lines share nothing, so
// no inexact pair reaches the 50% threshold).
type smEntry struct {
	kind    smKind
	content string
}

type smTree map[string]smEntry

func (t smTree) clone() smTree {
	out := make(smTree, len(t))
	for k, v := range t {
		out[k] = v
	}
	return out
}

func (t smTree) keys() []string {
	out := make([]string, 0, len(t))
	for k := range t {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

type smCommit struct {
	sha    string
	parent int // index in machine.commits, -1 for the root
	tree   smTree
}

// smBytes turns the driving byte stream into choices. Once the stream is
// exhausted every choice is 0, so any input is a valid, finite sequence and
// the fuzzer's minimizer can shrink a failure by dropping bytes.
type smBytes struct {
	data []byte
	pos  int
}

func (b *smBytes) more() bool { return b.pos < len(b.data) }

func (b *smBytes) pick(n int) int {
	if !b.more() || n <= 0 {
		return 0
	}
	v := int(b.data[b.pos]) % n
	b.pos++
	return v
}

type smMachine struct {
	t        testing.TB
	r        *testrepo.Repo
	symlinks bool
	commits  []smCommit
	head     int // index in commits; -1 while HEAD is unborn
	wt       smTree
	dirty    bool
	fresh    int
	log      []string
	data     []byte
	replay   string
	stats    *smStats

	unbornChecked bool
}

// smStats counts what the checks covered, so a run can show it was not
// vacuous (logged with -v).
type smStats struct {
	sequences, checks, unborn, headMismatch, presence, presenceNoneExist int
	ok, okEmpty, renamed, added, modified, removed, subdir               int
}

func (s *smStats) String() string {
	return fmt.Sprintf("%d sequences, %d checks: %d ok (%d empty), %d presence errors (%d none-exist), %d head mismatches, %d unborn; "+
		"%d from a subdirectory; expected %d renamed, %d added, %d modified, %d removed",
		s.sequences, s.checks, s.ok, s.okEmpty, s.presence, s.presenceNoneExist, s.headMismatch, s.unborn,
		s.subdir, s.renamed, s.added, s.modified, s.removed)
}

func (m *smMachine) logf(format string, args ...any) {
	m.log = append(m.log, fmt.Sprintf(format, args...))
}

func (m *smMachine) fatalf(format string, args ...any) {
	m.t.Helper()
	var b strings.Builder
	fmt.Fprintf(&b, format, args...)
	b.WriteString("\n\noperations:\n")
	for i, l := range m.log {
		fmt.Fprintf(&b, "  %3d  %s\n", i, l)
	}
	fmt.Fprintf(&b, "input: %q\n", m.data)
	if m.replay != "" {
		b.WriteString("replay: " + m.replay + "\n")
	}
	m.t.Fatal(b.String())
}

func (m *smMachine) abs(p string) string {
	return filepath.Join(m.r.Dir(), filepath.FromSlash(p))
}

func (m *smMachine) token(prefix string) string {
	m.fresh++
	return prefix + "-" + strconv.Itoa(m.fresh)
}

func (m *smMachine) must(err error) {
	m.t.Helper()
	if err != nil {
		m.fatalf("filesystem: %v", err)
	}
}

func (m *smMachine) mkParent(p string) {
	m.t.Helper()
	m.must(os.MkdirAll(filepath.Dir(m.abs(p)), 0o755))
}

// write creates or overwrites p with fresh content. A symlink at p is removed
// first (os.WriteFile would follow it), which makes this a type change.
func (m *smMachine) write(p string) {
	if e, ok := m.wt[p]; ok && e.kind == smLink {
		m.must(os.Remove(m.abs(p)))
	}
	m.mkParent(p)
	c := m.token("content") + "\n"
	m.must(os.WriteFile(m.abs(p), []byte(c), 0o644))
	m.wt[p] = smEntry{smFile, c}
	m.dirty = true
	m.logf("write %q", p)
}

// symlink replaces whatever is at p with a dangling symlink to a fresh target.
func (m *smMachine) symlink(p string) {
	if !m.symlinks {
		m.logf("symlink %q skipped: symlinks unavailable", p)
		return
	}
	if _, ok := m.wt[p]; ok {
		m.must(os.Remove(m.abs(p)))
	}
	m.mkParent(p)
	target := m.token("target")
	m.must(os.Symlink(target, m.abs(p)))
	m.wt[p] = smEntry{smLink, target}
	m.dirty = true
	m.logf("symlink %q -> %q", p, target)
}

func (m *smMachine) remove(p string) {
	m.must(os.Remove(m.abs(p)))
	delete(m.wt, p)
	m.dirty = true
	m.logf("delete %q", p)
}

func (m *smMachine) rename(from, to string) {
	m.mkParent(to)
	m.must(os.Rename(m.abs(from), m.abs(to)))
	m.wt[to] = m.wt[from]
	delete(m.wt, from)
	m.dirty = true
	m.logf("rename %q -> %q", from, to)
}

func (m *smMachine) commit() {
	msg := "c" + strconv.Itoa(len(m.commits)) // unique, so no two commits share a SHA
	sha := m.r.Commit(msg)
	m.commits = append(m.commits, smCommit{sha: sha, parent: m.head, tree: m.wt.clone()})
	m.head = len(m.commits) - 1
	m.dirty = false
	m.logf("commit c%d (parent c%d) %s", m.head, m.commits[m.head].parent, short(sha))
}

func (m *smMachine) checkout(i int) {
	if m.dirty {
		m.commit()
	}
	m.r.Checkout(m.commits[i].sha)
	m.head = i
	m.wt = m.commits[i].tree.clone()
	m.logf("checkout --detach c%d", i)
	m.verifyDisk()
}

// verifyDisk compares the working tree on disk with the model, so a checkout
// that leaves the model behind fails here and not as a confusing diff later.
func (m *smMachine) verifyDisk() {
	m.t.Helper()
	got := smTree{}
	root := m.r.Dir()
	err := filepath.WalkDir(root, func(full string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, full)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == ".git" && d.IsDir() {
			return filepath.SkipDir
		}
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			target, err := os.Readlink(full)
			if err != nil {
				return err
			}
			got[rel] = smEntry{smLink, filepath.ToSlash(target)}
		case d.Type().IsRegular():
			b, err := os.ReadFile(full)
			if err != nil {
				return err
			}
			got[rel] = smEntry{smFile, string(b)}
		}
		return nil
	})
	m.must(err)
	if !reflect.DeepEqual(got, m.wt) {
		m.fatalf("working tree on disk differs from the model\ndisk:  %v\nmodel: %v", got, m.wt)
	}
}

// mergeBase is the lowest common ancestor: the history is a tree of commits
// with no merges.
func (m *smMachine) mergeBase(a, b int) int {
	anc := map[int]bool{}
	for i := a; i >= 0; i = m.commits[i].parent {
		anc[i] = true
	}
	for i := b; i >= 0; i = m.commits[i].parent {
		if anc[i] {
			return i
		}
	}
	m.fatalf("commits c%d and c%d share no ancestor", a, b)
	return -1
}

// under returns the entries of t below dir, with dir/ stripped: what
// --relative leaves of a tree.
func under(t smTree, dir string) smTree {
	if dir == "" {
		return t
	}
	out := smTree{}
	for p, e := range t {
		if rest, ok := strings.CutPrefix(p, dir+"/"); ok {
			out[rest] = e
		}
	}
	return out
}

// smDiff is the model of `git diff --name-status -M` between two snapshots
// already restricted to the cwd: a rename is a deleted path and an added path
// with the same entry (kind and content), a path in both with a different
// entry is M or T (both "modified"), and anything else is A or D. Without -B a
// path present on both sides is never a rename source or destination.
func smDiff(from, to smTree) (touched []Change, removed []string, renameSrc map[string]string) {
	renameSrc = map[string]string{}
	deleted := map[smEntry]string{}
	for p, e := range from {
		if _, ok := to[p]; !ok {
			deleted[e] = p
		}
	}
	for _, p := range to.keys() {
		e := to[p]
		old, ok := from[p]
		switch {
		case ok && old != e:
			touched = append(touched, Change{p, Modified})
		case ok:
		default:
			if src, ok := deleted[e]; ok {
				touched = append(touched, Change{p, Renamed})
				renameSrc[p] = src
				removed = append(removed, src)
				delete(deleted, e)
			} else {
				touched = append(touched, Change{p, Added})
			}
		}
	}
	for _, p := range deleted {
		removed = append(removed, p)
	}
	sort.Strings(removed)
	return touched, removed, renameSrc
}

func smPresenceMsg(c Change, renameSrc map[string]string) string {
	d := display(c.Path)
	switch c.Status {
	case Renamed:
		return display(renameSrc[c.Path]) + " is renamed to " + d + " in base...head but " + d + " is not in the working tree; check out head"
	case Added:
		return d + " is added in base...head but is not in the working tree; check out head"
	default:
		return d + " is modified in base...head but is not in the working tree; check out head"
	}
}

// checkInvariants holds for every successful Set, model or not.
func (m *smMachine) checkInvariants(what string, s Set) {
	m.t.Helper()
	touched := map[string]bool{}
	for i, c := range s.Touched {
		if i > 0 && s.Touched[i-1].Path >= c.Path {
			m.fatalf("%s: Touched not strictly sorted at %q", what, c.Path)
		}
		touched[c.Path] = true
	}
	for i, p := range s.Removed {
		if i > 0 && s.Removed[i-1] >= p {
			m.fatalf("%s: Removed not strictly sorted at %q", what, p)
		}
		if touched[p] {
			m.fatalf("%s: %q is both touched and removed", what, p)
		}
	}
}

func asErr(err error) *Error {
	var ce *Error
	if errors.As(err, &ce) {
		return ce
	}
	return nil
}

func nilIfEmpty[T any](s []T) []T {
	if len(s) == 0 {
		return nil
	}
	return s
}

// check runs FromGit against the model and returns the expected touched paths,
// relative to the repository root (nil when the run is expected to fail).
func (m *smMachine) check(b *smBytes) []string {
	m.t.Helper()
	cwdRel := "" // half the checks run from the root
	if i := b.pick(2 * len(smDirs)); i < len(smDirs) {
		cwdRel = smDirs[i]
	}
	cwd := m.abs(cwdRel)
	m.must(os.MkdirAll(cwd, 0o755)) // an empty directory is invisible to git
	m.stats.checks++
	if cwdRel != "" {
		m.stats.subdir++
	}

	if len(m.commits) == 0 {
		if m.unbornChecked {
			return nil // once per sequence is enough
		}
		m.unbornChecked = true
		m.logf("check (unborn HEAD) cwd=%q", cwdRel)
		_, err := FromGit(cwd, "HEAD", "HEAD")
		if ce := asErr(err); ce == nil || ce.Exit != 3 || !strings.HasPrefix(ce.Msg, "cannot resolve --head HEAD: ") {
			m.fatalf("unborn HEAD: want exit-3 \"cannot resolve --head HEAD\", got %v", err)
		}
		m.stats.unborn++
		return nil
	}

	// Half the bases are strict ancestors of HEAD (a non-empty range more
	// often), half any commit (a descendant of HEAD, or a side branch).
	var baseIdx int
	if b.pick(2) == 0 {
		var chain []int // strict ancestors, root first
		for i := m.commits[m.head].parent; i >= 0; i = m.commits[i].parent {
			chain = append([]int{i}, chain...)
		}
		if len(chain) == 0 {
			chain = []int{m.head}
		}
		baseIdx = chain[b.pick(len(chain))]
	} else {
		baseIdx = b.pick(len(m.commits))
	}
	headIdx, headArg := m.head, "HEAD"
	if b.pick(8) == 7 { // not 0: an exhausted stream checks HEAD
		headIdx = b.pick(len(m.commits))
		headArg = m.commits[headIdx].sha
	}
	base := m.commits[baseIdx].sha
	m.logf("check base=c%d head=%s (c%d) cwd=%q, HEAD at c%d", baseIdx, short(headArg), headIdx, cwdRel, m.head)

	got, err := FromGit(cwd, base, headArg)
	if err == nil {
		m.logf("  -> touched %v removed %v", got.Touched, got.Removed)
	}

	if headIdx != m.head {
		cur := m.commits[m.head].sha
		want := "--head " + headArg + " is " + headArg[:7] + " but the working tree is at " + cur[:7] + "; check out the head, or pass --head HEAD"
		if ce := asErr(err); ce == nil || ce.Exit != 3 || ce.Msg != want {
			m.fatalf("head mismatch: want exit 3 %q, got %v", want, err)
		}
		m.stats.headMismatch++
		return nil
	}

	mb := m.mergeBase(baseIdx, m.head)
	touched, removed, renameSrc := smDiff(under(m.commits[mb].tree, cwdRel), under(m.commits[m.head].tree, cwdRel))
	wantSet := Set{Mode: ModeGit, RemovalInfo: true, Touched: nilIfEmpty(touched), Removed: nilIfEmpty(removed)}
	for _, c := range touched {
		switch c.Status {
		case Renamed:
			m.stats.renamed++
		case Added:
			m.stats.added++
		default:
			m.stats.modified++
		}
	}
	m.stats.removed += len(removed)

	// Presence (§6, check 2): lstat in the working tree; the model's working
	// tree is exactly the set of entries on disk.
	wtCwd := under(m.wt, cwdRel)
	missing := map[string]string{}
	for _, c := range touched {
		if _, ok := wtCwd[c.Path]; !ok {
			missing[c.Path] = smPresenceMsg(c, renameSrc)
		}
	}

	stream := m.recipe(cwd, base)

	if len(missing) > 0 {
		ce := asErr(err)
		if ce == nil || ce.Exit != 3 {
			m.fatalf("want an exit-3 presence error naming one of %v, got %v (set %#v)", missing, err, got)
		}
		if want, ok := missing[ce.Path]; !ok || ce.Msg != want {
			m.fatalf("presence error %+v; want Path in %v with its message", ce, missing)
		}
		m.stats.presence++
		m.differentialPresence(cwd, stream, ce.Path, wtCwd, touched, removed)
		return nil
	}
	if err != nil {
		m.fatalf("FromGit: unexpected error %v\nwant %#v", err, wantSet)
	}
	got.Touched, got.Removed = nilIfEmpty(got.Touched), nilIfEmpty(got.Removed)
	m.checkInvariants("FromGit", got)
	if !reflect.DeepEqual(got, wantSet) {
		m.fatalf("FromGit differs from the model\n got:  %#v\n want: %#v\nmerge base c%d", got, wantSet, mb)
	}
	m.differential(cwd, stream, got)
	m.stats.ok++
	if len(touched)+len(removed) == 0 {
		m.stats.okEmpty++
	}

	var rootRel []string
	for _, c := range touched {
		rootRel = append(rootRel, path.Join(cwdRel, c.Path))
	}
	return rootRel
}

// recipe runs the piped form of §6 from cwd and returns its stdout.
func (m *smMachine) recipe(cwd, base string) string {
	m.t.Helper()
	cmd := exec.Command("git", "-c", "core.quotePath=false", "diff", "--relative", "--name-status", "-M", base+"...HEAD")
	cmd.Dir = cwd
	out, err := cmd.Output()
	if err != nil {
		var stderr []byte
		if ee := (*exec.ExitError)(nil); errors.As(err, &ee) {
			stderr = ee.Stderr
		}
		m.fatalf("recipe git diff: %v\n%s", err, stderr)
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.Contains(line, `"`) {
			// The pool has no name git would quote; a quoted line means the
			// pool or git changed, not that FromSupplied is wrong.
			m.fatalf("recipe printed a quoted line %q", line)
		}
	}
	return string(out)
}

func (m *smMachine) supplied(cwd, stream string) (Set, error) {
	return FromSupplied(Input{Cwd: cwd, Stream: strings.NewReader(stream), Source: "stdin", NameStatus: true, Windows: IsWindows})
}

// differential: the stream form must give the same Touched and Removed as git
// mode for the same range and cwd.
func (m *smMachine) differential(cwd, stream string, git Set) {
	m.t.Helper()
	got, err := m.supplied(cwd, stream)
	if err != nil {
		m.fatalf("FromSupplied on the recipe output: %v\nstream:\n%s", err, stream)
	}
	got.Touched, got.Removed = nilIfEmpty(got.Touched), nilIfEmpty(got.Removed)
	m.checkInvariants("FromSupplied", got)
	if got.Mode != ModeNameStatus || !got.RemovalInfo {
		m.fatalf("FromSupplied: mode %q removalInfo %v", got.Mode, got.RemovalInfo)
	}
	if !reflect.DeepEqual(got.Touched, git.Touched) || !reflect.DeepEqual(got.Removed, git.Removed) {
		m.fatalf("stream form differs from git mode\n stream: %#v\n git:    %#v\nrecipe output:\n%s", got, git, stream)
	}
}

// differentialPresence: when git mode reports a missing path, the stream form
// reports the same path (exit 2), or, when no listed path at all is under
// cwd, says to check --cwd.
func (m *smMachine) differentialPresence(cwd, stream, gitPath string, wtCwd smTree, touched []Change, removed []string) {
	m.t.Helper()
	anyExists := false
	for _, c := range touched {
		_, ok := wtCwd[c.Path]
		anyExists = anyExists || ok
	}
	for _, p := range removed {
		_, ok := wtCwd[p]
		anyExists = anyExists || ok
	}
	_, err := m.supplied(cwd, stream)
	ce := asErr(err)
	switch {
	case ce == nil || ce.Exit != 2:
		m.fatalf("stream form: want an exit-2 presence error, got %v\nrecipe output:\n%s", err, stream)
	case anyExists && ce.Path != gitPath:
		m.fatalf("stream form names %q (%v); git mode named %q\nrecipe output:\n%s", ce.Path, ce, gitPath, stream)
	case !anyExists && (ce.Path != "" || !strings.Contains(ce.Msg, "none of the listed paths exists")):
		m.fatalf("stream form: want the check---cwd error, got %v\nrecipe output:\n%s", ce, stream)
	case !anyExists:
		m.stats.presenceNoneExist++
	}
}

// smRun plays one sequence. The caller has pinned git's environment.
func smRun(t testing.TB, data []byte, replay string, stats *smStats) {
	t.Helper()
	stats.sequences++
	m := &smMachine{t: t, r: testrepo.New(t), head: -1, wt: smTree{}, data: data, replay: replay, stats: stats}
	m.symlinks = smSymlinksWork(t)
	if m.symlinks && runtime.GOOS == "windows" {
		m.r.Git("config", "core.symlinks", "true")
	}
	b := &smBytes{data: data}
	for b.more() {
		switch op := b.pick(16); {
		case op < 4:
			// Half the writes overwrite a path that exists (M or T), half
			// pick from the whole pool.
			if keys := m.wt.keys(); b.pick(2) == 0 && len(keys) > 0 {
				m.write(keys[b.pick(len(keys))])
			} else {
				m.write(smPool[b.pick(len(smPool))])
			}
		case op < 6:
			if keys := m.wt.keys(); len(keys) > 0 {
				m.remove(keys[b.pick(len(keys))])
			}
		case op < 9:
			keys := m.wt.keys()
			var free []string
			for _, p := range smPool {
				if _, ok := m.wt[p]; !ok {
					free = append(free, p)
				}
			}
			if len(keys) > 0 && len(free) > 0 {
				m.rename(keys[b.pick(len(keys))], free[b.pick(len(free))])
			}
		case op < 10:
			m.symlink(smPool[b.pick(len(smPool))])
		case op < 12:
			if m.dirty || len(m.commits) == 0 {
				m.commit()
			}
		case op < 13:
			if len(m.commits) > 0 {
				m.checkout(b.pick(len(m.commits)))
			}
		default:
			m.check(b)
		}
	}
	// Final phase: one check from the root, HEAD against the root commit (an
	// exhausted stream picks 0 everywhere), then delete a path that check
	// expects to be touched, without committing, so every sequence that
	// touches anything also exercises the presence error.
	touched := m.check(b)
	if len(touched) > 0 {
		m.remove(touched[0])
		m.check(b)
	}
	if os.Getenv("KYN_STATEMACHINE_TRACE") != "" {
		t.Logf("sequence %q:\n  %s", data, strings.Join(m.log, "\n  "))
	}
}

var smSymlinkProbe struct {
	done bool
	ok   bool
}

// smSymlinksWork reports whether os.Symlink works here: always outside
// Windows, and on Windows only with the privilege or developer mode.
func smSymlinksWork(t testing.TB) bool {
	if runtime.GOOS != "windows" {
		return true
	}
	if !smSymlinkProbe.done {
		dir := t.TempDir()
		smSymlinkProbe.done = true
		smSymlinkProbe.ok = os.Symlink("target", filepath.Join(dir, "link")) == nil
	}
	return smSymlinkProbe.ok
}

// smHermeticGit pins the environment FromGit's git inherits: no user or
// system config (a developer's diff.renames=copies or diff.relative must not
// change results) and no inherited GIT_* variables (a git hook sets GIT_DIR).
// t.Setenv rules out t.Parallel for the caller.
func smHermeticGit(t testing.TB) {
	t.Helper()
	home := t.TempDir()
	cfg := filepath.Join(home, "gitconfig")
	if err := os.WriteFile(cfg, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if name != "" && strings.HasPrefix(strings.ToUpper(name), "GIT_") {
			t.Setenv(name, "") // registers the restore
			if err := os.Unsetenv(name); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Setenv("GIT_CONFIG_GLOBAL", cfg)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", home)
}

func smEnvInt(t *testing.T, name string, def int64) int64 {
	t.Helper()
	s := os.Getenv(name)
	if s == "" {
		return def
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		t.Fatalf("%s=%q: %v", name, s, err)
	}
	return n
}

// TestGitStateMachine plays KYN_STATEMACHINE_RUNS seeded random sequences
// (default 12; 4 on Windows, where each git process costs several times more;
// 3 with -short). Sequence i uses seed KYN_STATEMACHINE_SEED+i
// (default seed 1), so a failure names the exact seed to replay.
func TestGitStateMachine(t *testing.T) {
	smHermeticGit(t)
	def := int64(12)
	if runtime.GOOS == "windows" {
		def = 4
	}
	if testing.Short() {
		def = 3
	}
	runs := smEnvInt(t, "KYN_STATEMACHINE_RUNS", def)
	seed := smEnvInt(t, "KYN_STATEMACHINE_SEED", 1)
	start := time.Now()
	stats := &smStats{}
	for i := int64(0); i < runs; i++ {
		s := seed + i
		rng := rand.New(rand.NewSource(s))
		data := make([]byte, 40+rng.Intn(80))
		rng.Read(data)
		smRun(t, data, fmt.Sprintf("KYN_STATEMACHINE_SEED=%d KYN_STATEMACHINE_RUNS=1 go test -run '^TestGitStateMachine$' ./internal/changeset/", s), stats)
	}
	t.Logf("%s in %s", stats, time.Since(start).Round(time.Millisecond))
}

// FuzzGitStateMachine lets `go test -fuzz` search operation sequences and
// minimize a failing one. Inputs are capped at 256 bytes to bound each run.
func FuzzGitStateMachine(f *testing.F) {
	smHermeticGit(f)
	// Op bytes (mod 16): 0-3 write, 4-5 delete, 6-8 rename, 9 symlink,
	// 10-11 commit, 12 checkout, 13-15 check. Each op then reads its own
	// choices: write (existing mod 2, path), delete (path), rename (path,
	// free path), symlink (pool path), checkout (commit), check (cwd mod 8,
	// base kind mod 2, base, head mod 8 [, head commit]).
	// Pool indices: 0 f1, 1 f2, 2 "g 3", 3 a/f1, ... 9 c/f1, 10 c/f2, 11 c/g 3.
	// A rename across the cwd boundary, checked from both sides.
	f.Add([]byte{
		0, 1, 3, // write a/f1
		0, 1, 9, // write c/f1
		10,      // commit c0
		6, 0, 8, // rename a/f1 -> c/f2
		10,             // commit c1
		13, 1, 0, 0, 0, // check cwd=a, base c0, head HEAD: D f1
		13, 3, 0, 0, 0, // check cwd=c: A f2
	})
	// A type change both ways, and a base that descends from HEAD.
	f.Add([]byte{
		0, 1, 0, // write f1
		10,   // commit c0
		9, 0, // symlink f1
		10,             // commit c1
		13, 4, 0, 0, 0, // check from the root: T f1
		0, 0, 0, // write f1 (existing) again
		10,    // commit c2
		12, 0, // checkout c0
		13, 4, 1, 2, 0, // check base c2 (a descendant): empty
	})
	// A dirty delete of a rename destination, then a head mismatch.
	f.Add([]byte{
		0, 1, 0, // write f1
		0, 1, 6, // write a/b/f1
		10,      // commit c0
		0, 0, 1, // write f1 (existing: a/b/f1 sorts first)
		6, 0, 0, // rename a/b/f1 -> f2
		10,   // commit c1
		4, 1, // delete f2 without committing
		13, 4, 0, 0, 0, // check: presence error for f2
		13, 4, 1, 0, 7, 0, // check --head c0 while HEAD is c1
	})
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 256 {
			data = data[:256]
		}
		smRun(t, data, "", &smStats{})
	})
}
