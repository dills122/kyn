# v3 Plan 4: Change Collection (`internal/changeset`) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build v3 change collection as a standalone package. It covers three input modes (git, `--name-status` stream, plain paths), the removal record, the eight supplied-path steps, head identity and path presence. Every error carries its exit code (2 supplied, 3 git). It comes with a reusable git-fixture helper.

**Architecture:** `internal/changeset` returns one value, `Set`, that says what changed, what was removed, what was dropped, and which mode produced it. The engine (Plan 5) reads it and never calls git. Supplied input passes through pure, table-tested step functions. The git provider runs a bounded git command, adapted from v2's `internal/changes/git_command.go`, which is deleted at cutover. A small test helper, `internal/testrepo`, builds real repositories from code. It replaces the three copy-pasted `runGit` helpers going forward, and Plan 6 reuses it for the end-to-end fixtures. Nothing is wired into the CLI.

**Tech Stack:** Go 1.22, standard library, `git` on `PATH` (as v2 already requires).

**Spec:** `docs/design/v3/02-semantics.md` §2, §4 and §6 (all of it: input modes, git mode and the working tree, the `--name-status` format, Supplied paths steps 1–8, What plain-path modes lose), `06-cutover.md` (`internal/changes` and head-identity rows), `07-conformance.md` (fixtures outside the matrix; layer 2 supplied paths). Roadmap: `docs/superpowers/plans/2026-12-12-v3-engine-roadmap.md`.

**Depends on:** Plan 1 merged (#54). This plan uses `internal/glob`'s `WhyNotStructural`, `WhyNotClean`, `RepairSupplied` and `LikelySpelling`.

## Global Constraints

- `go 1.22` floor.
- Exit codes: errors in input the user supplied exit **2**. Errors in what git printed (a bad ref, head not checked out, a path missing from the tree, a non-clean matched source) exit **3** (`02` §6, Exit codes).
- Git mode runs exactly `git diff --relative --name-status -z -M <base>...<head>` and gets **no** repair (`02` §6).
- Presence and existence use `lstat`: a tracked dangling symlink is present (`02` §6).
- A path removed by the change (a `D` path, a rename source) is never in the touched set (`02` §2).
- Deterministic: the touched, removed and dropped lists are sorted byte-wise.
- Messages the spec fixes are used verbatim:
  - head mismatch: `--head <ref> is <short head> but the working tree is at <short HEAD>; check out the head, or pass --head HEAD`
  - presence: `<path> is added in base...head but is not in the working tree; check out head`, with "modified" or "renamed to" in place of "added" as the status says.
- No CLI, config, report or golden change in this plan.

## Review Focus

1. **The `-z` record grammar.** Rename records have three NUL fields, all others two. A parser off by one field silently pairs paths with the wrong statuses. Task 4 tests a mixed stream of `M`, `D`, `R100`, `T`, `A` with names containing a tab, a quote, a newline and non-ASCII.
2. **A rename source that is also a later path.** `R100 a b` with `M a` in the same stream is a conflict (`02` §6 step 5). In git output it cannot occur without `-B`, but a stream can contain it. Task 3.
3. **A Windows-only repair running off Windows.** `\` must reach the typo step untouched on Linux and macOS. Tests pass `windows` explicitly and never read `runtime.GOOS`, so all of Task 2 runs on every CI OS.
4. **A `--cwd` mismatch reported as "check out head".** When **no** supplied path exists under `--cwd`, the message must say to check `--cwd` instead (`02` §6). Task 3.
5. **Shallow clones and a missing merge base.** `git diff` exits 128. That is exit 3 with git's stderr, never an empty change set. Task 4.

---

### Task 1: `internal/testrepo`, a git fixture helper

**Files:**
- Create: `internal/testrepo/testrepo.go`, `internal/testrepo/testrepo_test.go`

**Interfaces:**
- Produces (test support; imported only from `_test.go` files):

```go
type Repo struct{ /* dir, *testing.T */ }
func New(t testing.TB) *Repo                    // git init -b main in t.TempDir(); author/committer env fixed
func (r *Repo) Dir() string
func (r *Repo) Write(path, content string)      // creates parent dirs; slash paths
func (r *Repo) Remove(path string)              // git rm
func (r *Repo) Rename(from, to string)          // git mv
func (r *Repo) Symlink(path, target string)
func (r *Repo) Commit(msg string) string         // git add -A; commit; returns full SHA
func (r *Repo) Ref(name, sha string)            // git update-ref
func (r *Repo) Checkout(rev string)             // detached checkout
func (r *Repo) Git(args ...string) string        // runs git -C dir, t.Fatal on error, trimmed stdout
```

  Each call fixes `GIT_AUTHOR_*`/`GIT_COMMITTER_*` names, emails and dates, and passes `-c core.autocrlf=false -c core.quotePath=false`. Commits are reproducible apart from the SHA's dependence on the tree.

- [ ] **Step 1: Write `TestRepoRoundTrip`.** It writes `a.go`, commits, renames to `b.go`, commits, and asserts `r.Git("diff", "--name-status", "-M", c1, c2)` equals `R100\ta.go\tb.go`. A symlink to a missing target is committed and `os.Lstat` finds it.
- [ ] **Step 2: Run it.** `go test ./internal/testrepo/ -count=1` should FAIL to compile.
- [ ] **Step 3: Implement it.**
- [ ] **Step 4: Run it again.** It should PASS (on Windows the symlink case is skipped when `os.Symlink` fails with a privilege error).
- [ ] **Step 5: Commit.** `git commit -m "test(testrepo): reusable git fixture helper"`

---

### Task 2: Types, errors and the supplied-path steps (pure)

**Files:**
- Create: `internal/changeset/changeset.go` (types, errors), `internal/changeset/supplied.go` (steps 1–6 as pure functions), `internal/changeset/supplied_test.go`

**Interfaces:**
- Consumes: `glob.WhyNotStructural(p string, windows bool) string`, `glob.WhyNotClean(p string) string`, `glob.RepairSupplied(p string, windows bool) string`, `glob.LikelySpelling(p string) string`.
- Produces:

```go
type Mode string
const ( ModeGit Mode = "git"; ModeNameStatus Mode = "name-status"; ModePaths Mode = "paths" )
type Status string
const ( Added Status = "added"; Modified Status = "modified"; Renamed Status = "renamed" )
type Change struct{ Path string; Status Status }
type Set struct {
    Mode        Mode
    RemovalInfo bool     // false only for ModePaths
    Touched     []Change // sorted by Path; added, modified (incl. T), rename destinations
    Removed     []string // sorted; D paths and rename sources; empty for ModePaths
    Dropped     []string // sorted; ModePaths sources not on disk (fact 3); filled by the caller
}
type Error struct{ Exit int; Source string; Line int; Path string; Msg string }
// The engine (Plan 5) raises the non-clean-matched-source error itself and
// picks exit 3 when Set.Mode == ModeGit, else 2 (02 §6, Exit codes).
func (e *Error) Error() string // "<source>:<line>: <msg>" when Line > 0, else "<msg>"
// step functions; each returns (*Error) or nil
type entry struct{ status byte; score int; paths []string; line int }
func splitFiles(csv string) ([]string, *Error)                 // step 1 for --files: comma split, edge-blank items rejected
func parseLine(line string, nameStatus bool, src string, n int) (entry, bool, *Error) // steps 1–2; bool=false for an ignored blank line
func repair(e entry, windows bool) entry                       // step 3
func structure(e entry, windows bool, src string) *Error      // step 4, every path incl. D and rename sources
func consistent(es []entry, src string) *Error                // step 5
func typos(es []entry, cwd, src string) *Error                // step 6, A/M/T/R-destination and plain paths only
```

  Exact error texts (exit 2):
  - **Padded `--files` item:** `--files item " a.go" has leading or trailing whitespace; did you mean "a.go"? (a real name with an edge blank goes through --files-from)`
  - **TAB without `--name-status`:** `line contains a TAB; pass --name-status to read git status lines`
  - **Plain line with `--name-status`:** `line is not a status line (expected A, M, D, T or R<score> and TAB-separated paths); remove --name-status to read plain paths`
  - **Unknown status `X`:** `unknown status "X"`. For `C`: `status "C" (copy) is not supported; kyn never asks git for copies`. For `U`: `status "U" (unmerged): resolve the merge first`. Score above 100: `rename score 101 is above 100`.
  - **Leading `"`:** `"…" is git's quoted form; use git mode, or git -c core.quotePath=false (a name containing a quote, tab, newline or backslash needs git mode)`
  - **Structure:** `<path>: ` followed by `glob.WhyNotStructural`'s reason. If the path is absolute and inside `cwd`, add `; did you mean "<relative>"?`. If a `.`/`..` cleaning stays inside `cwd`, add `; did you mean "<cleaned>"?`.
  - **Conflict:** `<path> appears on more than one line with different statuses (lines <a> and <b>)`. Rename to itself: `<path> is renamed to itself`.
  - **Typo:** `<path> is not a clean path (<WhyNotClean reason>) and is not on disk; did you mean "<LikelySpelling>"?`

- [ ] **Step 1: Write the table-driven tests.** One table per function, with these rows and their exact errors:
  - `splitFiles`: `"a.go,b.go"` → 2 items; `"a.go, b.go"` → padded error with `"b.go"`; a trailing comma gives an empty item, which is ignored.
  - `parseLine`: empty and whitespace-only lines are ignored, including `" \t "`; a trailing `\r` is stripped; plain with TAB → the TAB error; name-status rows `M\ta`, `D\ta`, `T\ta`, `A\ta`, `R100\ta\tb` and `R095\ta\tb` parse; `R\ta\tb` (bare R), `R101`, `C100\ta\tb`, `U\ta`, `Q\ta`, `M\ta\tb` (extra field) and `M` (no field) are errors; `"\"a.go\""` → the quoted-form error in both modes.
  - `repair`: `././a.go` → `a.go`; `.\a.go` → `a.go` with `windows=true` only; `src\a.go` is unchanged with `windows=false`.
  - `structure`: `/r/a.go` (cwd `/r`) → absolute, did you mean `a.go`; `../x`, `src/../a.go` → did you mean `a.go`; `src//a.go` and `src/`; on `windows=true` `C:/r/a.go`, `C:a.go` and a UNC path (`\\s\h\a.go` repaired to `//s/h/a.go`) are absolute; `Q: and A.md` with `windows=false` passes. A `D` line with `../x` is still an error.
  - `consistent`: identical duplicate lines pass; `D x` + `A x` → conflict; `./x` (repaired) + `x` with different statuses → conflict; `R100 x x` → renamed to itself; `R100 a b` + `M a` → conflict.
  - `typos` (with a temp dir as cwd): `src\a.go` not on disk → typo error with `"src/a.go"`; the same name **on disk** passes; ` a.go ` (from `--files-from`) not on disk → typo with `"a.go"`; a `D` path with an edge blank passes.
- [ ] **Step 2: Run them.** `go test ./internal/changeset/ -count=1` should FAIL.
- [ ] **Step 3: Implement** `changeset.go` and `supplied.go`. `windows` and `cwd` are always parameters; there is no `runtime.GOOS` in this package except one exported default, `var IsWindows = runtime.GOOS == "windows"`, which the CLI passes in.
- [ ] **Step 4: Run them again.** They should PASS.
- [ ] **Step 5: Commit.** `git commit -m "feat(changeset): supplied-path steps 1 to 6 with exact errors"`

---

### Task 3: Supplied providers: plain paths and `--name-status` streams

**Files:**
- Create: `internal/changeset/supplied_provider.go`, `internal/changeset/supplied_provider_test.go`

**Interfaces:**
- Consumes: Task 2's step functions and types.
- Produces:

```go
type Input struct {
    Cwd        string
    Files      string    // --files (comma-separated); "" if unused
    Stream     io.Reader // --files-from / --stdin; nil if unused
    Source     string    // "--files", "--files-from <path>" or "stdin", for messages
    NameStatus bool      // --name-status
    Windows    bool
}
func FromSupplied(in Input) (Set, error) // steps 1–7; errors are *Error with Exit 2
```

  Order: steps 1–6 per line and across lines. Then step 7, presence (name-status only): every A, M, T or rename destination must be present (`lstat`). The error is the presence message with "in the input" for "in base...head": `<path> is added in the input but is not in the working tree; check out head`. When **no** listed path (touched or removed) exists under `Cwd`, the message is instead `none of the listed paths exists under --cwd <cwd>; was the list produced from another directory?`.
  Step 8 is not done here. `FromSupplied` returns every plain path in `Touched` (status `modified`). The engine does the dropping, because only it knows which paths are sources, and it fills `Dropped`.

- [ ] **Step 1: Write the tests.**
  - Plain `--files a.go,b.go` → `ModePaths`, `RemovalInfo` false, two `modified`.
  - Plain stream with CRLF and blank lines.
  - A name-status stream `M\tsrc/a.go`, `D\tsrc/a_test.go`, `R100\tsrc/old.go\tsrc/new.go` (with `src/a.go` and `src/new.go` on disk) → Touched `[new.go renamed, a.go modified]` sorted by path, Removed `[a_test.go, old.go]`.
  - Presence: `A\tsrc/x.go` not on disk → the "added in the input" message, exit 2.
  - A stream of only absent paths → the `--cwd` message.
  - A dangling symlink listed `M` → present.
  - The same input given as `--stdin` and `--files-from <file>` → identical `Set`.
- [ ] **Step 2: Run them.** They should FAIL.
- [ ] **Step 3: Implement it.**
- [ ] **Step 4: Run them again.** They should PASS.
- [ ] **Step 5: Commit.** `git commit -m "feat(changeset): plain and name-status providers with presence check"`

---

### Task 4: Git provider

**Files:**
- Create: `internal/changeset/git.go`, `internal/changeset/gitcmd.go` (bounded runner adapted from `internal/changes/git_command.go`: same 30 s timeout and 16 MiB limit, and a header comment saying v2's copy is deleted at cutover), `internal/changeset/git_test.go`

**Interfaces:**
- Consumes: `internal/testrepo` (tests), Task 2 types.
- Produces: `func FromGit(cwd, base, head string) (Set, error)`. Errors are `*Error` with `Exit: 3`.

Steps, in order:
1. Resolve `head` (`git rev-parse --verify --end-of-options <head>^{commit}`) and `HEAD` (`git rev-parse --verify HEAD`). If they differ, return the head-mismatch message with 7-character short SHAs. A failure to resolve is `cannot resolve --head <ref>: <git stderr>`, or `cannot resolve --base <ref>: …` (the base is checked the same way, before the diff).
2. Run `git diff --relative --name-status -z -M <base>...<head>`. On a non-zero exit, return `git diff failed: <stderr>`. This covers a missing merge base in a shallow clone.
3. Parse NUL-separated records. A status token is followed by one path, or by two for `R<score>`. `T` counts as modified. `A`, `M` and `D` map directly. `C`, `U` or anything else is an error, `git printed unexpected status "<s>"`. The paths are taken as printed: no repair, no structure step.
4. Presence: every A, M, T or rename destination must be present (`lstat`) under `cwd`. Otherwise return the presence message with "base...head".

- [ ] **Step 1: Write the tests** with `testrepo`:
  - Modify plus delete plus rename → Touched and Removed exact.
  - `T` (a file replaced by a symlink) → modified.
  - Names with a tab, a quote, a newline, a backslash and `café.go` are read literally.
  - The three-commit fixture: oldest has the handler, base adds its test, head modifies the handler. Checked out at the oldest commit with `--head <head sha>` → the mismatch message, exit 3. At head → no error.
  - A detached checkout of head passes.
  - A deleted file restored to the tree (untracked) after checkout still appears in `Removed`.
  - An added file deleted from the tree after checkout → the presence message, exit 3.
  - A subdirectory `cwd` `svc/` → paths relative to `svc/`; a rename across the boundary arrives as `A` in `Touched` or `D` in `Removed`.
  - A bad base ref → `cannot resolve --base`, exit 3.
  - A depth-1 clone (`git clone --depth 1 file://…`) with a base that is not in history → exit 3, `git diff failed` or `cannot resolve --base`.
- [ ] **Step 2: Run them.** They should FAIL.
- [ ] **Step 3: Implement it.**
- [ ] **Step 4: Run them again.** `go test ./internal/changeset/ ./internal/testrepo/ -count=1` should PASS.
- [ ] **Step 5: Commit.** `git commit -m "feat(changeset): git mode with head identity, removals and presence"`

---

### Task 5: Sign-off

- [ ] **Step 1: Run the checks.** `test -z "$(gofmt -l internal/changeset internal/testrepo)" && go vet ./internal/changeset/ ./internal/testrepo/ && go test -race -count=1 ./internal/changeset/ ./internal/testrepo/ && go test ./... -count=1`. Expected: all clean, every package `ok`.
- [ ] **Step 2: Check the package boundaries.** `go list -deps ./internal/changeset/ | grep -E 'kyn/internal/(changes|cli|config|family|rules|report)'`. Expected: no output. The v3 package stands apart from v2.
- [ ] **Step 3: Open the PR,** `feat(changeset): v3 change collection (Plan 4)`. In the description, list which `02` §6 step each test file covers, and the error texts this plan authored.
