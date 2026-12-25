# v3 Plan 5: Engine and Renderers (`internal/engine`, `internal/render`) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build the v3 engine and the nine renderings as standalone packages. The engine turns a policy and a change set into instances, results, a summary and a headline, or into the first resolve-time error. The renderers write the nine `03` §8 outputs byte for byte. Gate C and layer 1 (95 git cells, 76 plain cells) pass in process against `internal/conformance`. A reference model, metamorphic properties and renderer properties check the engine on generated inputs.

**Architecture:** `engine.Resolve` does the per-path work in the fixed order of `04` "At resolve time": set aside, exclude, match, drop, clean check, rule 9, then grouping, resolution and rules 10 and 11. It also reads each related path's state. It returns a `Resolution`. `engine.Evaluate` turns a `Resolution` into a `Run`: `changeType`, `skipIf`, `expect`, reasons, messages, flags, summary, headline, `ok` and exit. `engine.NewPreview` turns a `Resolution` into the `--dry-run-resolve` model. `internal/render` writes `Run` and `Preview` values and makes no decisions of its own. A test-support package, `internal/engine/enginegen`, generates small seeded policies and change sets. The reference-model, property and renderer-property tests share it. The engine never calls git and never reads the config file. Nothing is wired into the CLI (that is Plan 6).

**Tech Stack:** Go 1.22 and the standard library (`encoding/json`, `encoding/xml`, `math/rand/v2`). It builds on `internal/glob`, `internal/policy` and `internal/changeset`. `gopkg.in/yaml.v3` is used only in tests, to read `scenario.yaml`.

**Spec:** `docs/design/v3/02-semantics.md` §2–§9; `03-instances-and-reports.md`, all of it (§1 instances, §2 names, §3 ordering, §4 report fields, §5 nothing disappears, §6 headline, `ok` and exit, §8 the nine renderings and the empty-run diagnostic, §9 preview); `04-grammar.md`, Matching, Related-shaped paths, `related`, Validation "At resolve time" and "Always"; `07-conformance.md`, Gate C, Reference algorithm, Layer 1 and Exit criteria 4, 8 and 9. Contract data: `internal/conformance` (`Layer1Git`, `Layer1Plain`, `Renderings`, `Empty`, `Headlines`, `Invalid`, `Scenario`). Roadmap: `docs/superpowers/plans/2026-12-12-v3-engine-roadmap.md`, Plan 5 row and "Known bounds carried forward".

**Depends on:** Plans 1 (#54), 2 (#55), 3 (#57) and 4 (#56), all merged. Task 1 depends only on `internal/glob`.

## Global Constraints

- Go `1.22` floor: no range-over-func, no iterator packages. Tests use the standard library only (no `rapid`, no `testify`). Seeded generators use `math/rand/v2` with `rand.NewPCG(seed, 0)`.
- Package boundaries:
  - `internal/engine` imports `internal/glob`, `internal/policy` and `internal/changeset`, and nothing else from this module.
  - `internal/render` imports `internal/engine`, `internal/policy` and `internal/changeset`.
  - `internal/engine/enginegen` imports `internal/engine`, `internal/policy` and `internal/changeset`, and only tests import it.
  - `internal/conformance` still imports no implementation package, test files included.
- Exit codes (`AGENTS.md`, `02` §6):
  - Rules 9, 10 and 11 return `*policy.Error`, built with `Rule.Errorf`, exit **2**.
  - A matched source that is not clean returns `*engine.Error` with exit **3** when `Set.Mode == changeset.ModeGit`, else **2**.
  - A presence failure (a symlink that escapes `--cwd`, an `lstat` error other than not-found) is exit **3**.
  - A blocking failure, or `--fail-on-empty` with no instance, is exit **1**.
- Resolve-time order (`04`, "At resolve time"), with the nesting this plan fixes: rules in byte-wise ID order. Within a rule, touched paths in byte-wise order. Each path finishes every step before the next path starts.
- Ordering (`03` §3, §8): results by `ruleId`, then `instanceName`, byte-wise. Sources sorted. `setAside` sorted by rule, then path. `flags`, `rulesWithoutInstances` and `setAside` sorted and de-duplicated. Every output list is a slice, never a map. Every list the renderers write is non-nil, so it prints `[]` and not `null`.
- JSON (`03` §8): written by `json.Encoder` with `SetEscapeHTML(false)` and `SetIndent("", "  ")`, which also gives the trailing newline. Keys come in struct-field order, matching the §8 key order. An absent key is omitted with `omitempty` or a nil pointer, never written as `null`. Checkstyle uses `xml.MarshalIndent` with two-space indentation, after `xml.Header`, with a trailing newline.
- Exact texts are used verbatim:
  - the reason texts of `02` §5 (`related is missing`, `related exists`, `related is absent`, `no source has a listed changeType`, `removed by this change`, `does not exist`, `not touched`, `was touched`, `exists but must not`)
  - the generated messages of `02` §9
  - the corpus `stderr` lines for r9, r10 and r11
  - every `03` §8 golden
- **The oracles are reviewed by a human, not by the implementer.** A change to a golden or corpus file, to a property listed in Tasks 10 and 11, or to the generator pools or the reference model in Task 9 needs a human reviewer's approval. The PR description must name each such change. Never edit a golden, the corpus or an oracle to make a test pass. If one contradicts the spec, stop and report.
- Generated tests:
  - The whole generated suite must take at most 5 s on Linux under plain `go test`.
  - The iteration count can be overridden with `KYN_GEN_ITERATIONS`, and `KYN_GEN_SEED` replays one seed.
  - Every failure prints its seed and the generated config and change set.
  - There are no wall-clock assertions inside generated tests. The only timed test is Task 1's `TestShapeWorkBound`, which the roadmap requires.
- No CLI, config, preset, e2e or golden change in this plan.

## Review Focus

1. **A related path under a symlinked directory that points outside `--cwd`.** It must stop the run with exit 3, as v2 did. It must never read as `exists`. A related path below a regular file (`a.go/x.txt`, `ENOTDIR`) is `missing`, not an error. Task 2.
2. **A path that is a source of one rule and the related file of another.** For example, `a_test.go` is set aside by `go-test` but is a source of a reverse rule with `excludeRelated: false`. Each rule must decide on its own: set-aside listing, state and touched are per rule. Task 3.
3. **Paths containing `<`, `>`, `&`, `"` and non-ASCII text.** JSON must carry them unescaped. Checkstyle must escape them so the output still parses as XML. SARIF and RDJSON URIs must stay the repository path as written. Tasks 6 and 8 pin one such path in each format, and Task 11 generates them.
4. **An instance with several sources of mixed status.** `changeType: [added]` applies when **any** source was added (`02` §7). There is one result that lists every source sorted, not one per source (OS13). The trace names the statuses. Task 4.
5. **A related path that is a directory.** It is `exists` and never `touched` (`04`, "Things Kyn does not detect"). It must not error. Tasks 2 and 3.

## Decisions this plan makes where the spec is silent

The implementer follows these. The PR description lists them for the human reviewer.

1. **Resolve-time nesting.** Rules are the outer loop (ID order) and paths the inner (byte order), as in Global Constraints. Rule 10 is checked per path: the path's own resolved `related` equals the path. Any other source of the same instance has the same key and resolves to the same path, so it is caught when that source is processed. The "for the source" in the r10 and r11 messages is the path being processed.
2. **What `setAside` lists.** A path is listed when the rule keeps `excludeRelated: true`, the path is related-shaped, **and** some `match` glob selects it (`03` §5: "a changed path a rule's `match` selected"). This holds whether or not an `exclude` also covers it, because the shape step comes first in `04`'s order. A shaped path that no `match` glob selects is not listed.
3. **What is dropped.** In `ModePaths` only, a touched path is dropped when it is not on disk and some rule's `Selector.Bind` selects it: either `ok` or a rule 9 error. Set-aside and exclude still come first. A dropped path is never clean-checked or rule-9-compared, because `02` §6 row 4 says no resolve-time check runs for it. It stays in `Touched`, since fact 1 says the listed paths are the change set. It appears once in `Set.Dropped`.
4. **Authored messages** (exit 3 or 2, `*engine.Error`):
   - A non-clean matched source: `rule "<id>": match: "<path>" is selected as a source but is not a clean path (<glob.WhyNotClean reason>); rename the file, or exclude it from that rule`.
   - A symlink escape: `related path "<path>" leaves --cwd through a symbolic link`.
   - Another `lstat` failure: `cannot read the working tree at "<path>": <error>`, where `<error>` is only the underlying errno text (`(*fs.PathError).Err`). It never includes the absolute path the OS error carries.
   - In each of these, `"<path>"` is written with `%q`, the form `glob.Selector.Bind` and the r9–r11 corpus already use, so every engine error stays on one printable line (Decision 8).
5. **The `explain` trace when `changeType` excludes an instance.** The `skipIf` trace is still present, because `03` §8 says it is present when the rule has one. It reports the state seen and whether `skipIf` alone would skip. `expect` is `[]`, and the status reason is `change_type`.
6. **Text forms `03` §8 does not show:**
   - Labels are padded to a ten-character column (`"  %-10s"`). A longer label (`ChangeType:`) is followed by one space. Each continuation line (more sources, more `Expect:` values) is indented 12 spaces.
   - `Expected:` writes one value bare, and several as the flow list `[exists, touched]`.
   - `explain` writes one `Expect:` line per value: `<value>: pass`, or `<value>: fail (<cause text>)`.
   - The `ChangeType:` line is `<values joined ", ">: matched|not matched (source <status>)`. When the instance's sources have more than one distinct status, it is `(sources <s1>, <s2>)`, sorted.
   - The `SkipIf:` line is `<value>: applies|skipped (related is missing)`, `(related is removed)` or `(related exists)`.
   - A blank line follows each `Instance:` block. With no blocks, the counts line (or, in `explain`, the first tail line) follows the headline directly.
   - The `explain` tail is `Set aside:`, `Without instances:`, `Flags:` and `Input:`, each only when non-empty except `Input:`. `Set aside:` entries are joined with `; `, because each entry contains a comma.
   - In preview text, a related-less instance prints `  <name>: <sources>` with no arrow. `--verbose` adds `Changed files:`, `Removed files:` and `Dropped files:` lines after the `Changed:` line, each only when non-empty, entries joined with `, `.
7. **`explain`'s headline** is computed with `explain`'s own `--fail-on` and with `FailOnEmpty` false.
8. **One printable line.** `policy` and `changeset` never let a path break an error line: `changeset`'s unexported `display` writes a path bare when every rune is `unicode.IsPrint`, and as `strconv.Quote` otherwise. The engine follows the same rule in two places.
   - **Errors.** Every path in an engine error (Decision 4, and rules 9–11 through `Rule.Errorf`) is written with `%q`, which is `strconv.Quote` inside the quotes the messages already have.
   - **Text renderings.** Sources and related paths are clean, so they never hold a non-printable rune. Paths that skip the clean check can: set-aside paths, which are set aside before it, and the preview's removed and changed files. The text renderers write every path through `engine.Display`, an exported copy of `display`'s rule. JSON, SARIF, RDJSON and Checkstyle carry the exact path, because their encoders escape it.

---

### Task 1: Entry condition — memoize the related-shape check

**Files:**
- Modify: `internal/glob/template.go` (the shape matcher and a new `Template.Substitute`)
- Create: `internal/glob/shape_reference_test.go`, which takes the existing backtracking `matchSegs` and `matchParts` unchanged, as the oracle for `TestShapeAgreesWithBacktracking`
- Modify: `internal/glob/work_test.go` (`TestShapeWorkBound` gets the new cases, plus a new `TestShapeSteps`) and `internal/glob/glob_test.go` (`TestResolve` gets the `Substitute` rows)

Touch no other glob test file. Lane C is adding glob fuzz targets in parallel.

**Interfaces:**
- Produces:
  - `func (t *Template) Substitute(b Bindings) string` substitutes in one pass and drops empty segments, with no clean check. `Resolve` becomes `Substitute` plus the existing checks, with its messages unchanged. The engine uses `Substitute` to name the resolved path in the r11 message.
  - Unexported: `func (sp *shapePattern) matchCounted(p string) (ok bool, steps int)`. `match` calls it and drops `steps`.

**Algorithm (not determined by the tests):**
- Keep `lin` as the linear pre-filter.
- When `repeated` is set, replace the backtracking with a memoized search.
  - Flatten the segments into one part sequence over `p`: a `/` literal before each non-multi segment, as `glob()` does, with multi-segment variables as parts.
  - Memoize `(part index, byte offset, live)` to bool. `live` is the NUL-joined values of the variables bound so far that occur again at or after that part index. A variable used once is never in the key.
  - `steps` counts state expansions (memo misses).
  - `mut.shapeIndependent` must still plant its bug in the new path, so `TestMutationsAreCaught` stays red under it.

**Risk, stated up front:** for `{a}-{b}-{c}-{a}`, `a` stays live across the free `{b}` and `{c}`, so each `a` value can still visit a quadratic number of states, which makes the whole search cubic. Step 1's growth test detects that. If the test fails, see Step 4.

- [ ] **Step 1: Write the failing tests.**
  - `TestShapeWorkBound` gets two cases, both with match `src/**/{a}-{b}-{c}.ts`, related `{dir}/{a}-{b}-{c}-{a}.test.ts`, 4,096 code points, and under 100 ms (min of 5, as the existing cases):
    - `repeat-free-match`: path `"src/" + "x" + strings.Repeat("-", 4082) + "x.test.ts"`, want `true`.
    - `repeat-free-near-miss`: path `"src/" + "x" + strings.Repeat("-", 4082) + "y.test.ts"`, want `false`. `lin` passes it, so the memoized search runs.
  - `TestShapeSteps`:
    - On the near-miss shape at lengths 1,024, 2,048 and 4,096 (the dash run scaled), require `steps(2n) <= 4.5 * steps(n)` for both doublings, which bounds the growth at quadratic.
    - Require `steps(4096) <= 20_000_000`.
    - Log the three counts.
  - `TestResolve` gets `Substitute` rows: `{n}/{n}/x.txt` with `n=..` gives `../../x.txt`; `{dir}/{name}.md` with `dir=""` gives `a.md`.
- [ ] **Step 2: Run them.** `go test ./internal/glob/ -run 'TestShape|TestResolve' -count=1` should FAIL: `matchCounted` and `Substitute` are undefined.
- [ ] **Step 3: Implement** the memoized search and `Substitute`. Move `matchSegs` and `matchParts` to `shape_reference_test.go`, unchanged.
- [ ] **Step 4: Run the whole package.** Run `go test ./internal/glob/ -count=1 -race`. Expected: PASS, including `TestShapeAgreesWithBacktracking` (memoized against backtracking) and `TestMutationsAreCaught`.
  - **If `TestShapeSteps` or the 100 ms case cannot pass:** stop and report BLOCKED with the three step counts. Do not weaken the test. Per the roadmap, the lead then raises a spec change for a load-time limit instead: a template that repeats a variable may not have another free `{name}` variable in the same segment.
  - Tasks 2 onward do not depend on this task's speed and may proceed while that change is reviewed. Plan 5 is not done until this task passes, or until the spec change lands with its own test.
- [ ] **Step 5: Commit.** `git commit -m "perf(glob): memoize the related-shape check for repeated variables"`

---

### Task 2: Engine types, errors and presence

**Files:**
- Create: `internal/engine/engine.go` (types, `Options`, `Error`, `ExitCode`), `internal/engine/presence.go`, `internal/engine/presence_test.go`

**Interfaces:**
- Produces:

```go
type State string // "exists", "removed", "missing"
const ( StateExists State = "exists"; StateRemoved State = "removed"; StateMissing State = "missing" )

type Options struct {
    Cwd         string                          // absolute
    Exists      func(rel string) (bool, error) // nil means Lstat(Cwd)
    FailOn      policy.Severity                 // "error" (also the zero value) or "warn"
    FailOnEmpty bool
}

type Error struct{ Exit int; Msg string }
func (e *Error) Error() string { return e.Msg }

// ExitCode maps an engine-path error to its exit code: nil gives 0,
// *policy.Error 2, *changeset.Error its Exit, *Error its Exit, and anything else 3.
func ExitCode(err error) int

// Display is changeset's display rule (Decision 8): p unchanged when every
// rune is unicode.IsPrint, else strconv.Quote(p). The text renderers use it.
func Display(p string) string

// Lstat returns the default presence function: a directory entry for rel exists
// under cwd. It is lstat on the last component, so a dangling symlink exists. A
// directory component that is a symlink is followed, and must stay inside
// EvalSymlinks(cwd), or the call returns the Decision 4 escape error (exit 3). A
// not-found or ENOTDIR error is (false, nil). Any other error is the Decision 4
// read error (exit 3). The walk follows v2's internal/rules repositoryPath, with
// at most 255 symlinks.
func Lstat(cwd string) func(rel string) (bool, error)
```

- [ ] **Step 1: Write `TestLstat`,** a table over a `t.TempDir()`:
  - A file gives true.
  - An absent path gives false.
  - A dangling symlink gives true.
  - A directory gives true.
  - `a.go/x.txt` with `a.go` a file gives false, nil.
  - `link/x.txt`, where `link` points to a sibling of the temp dir, gives an `*Error` with exit 3 and message `related path "link/x.txt" leaves --cwd through a symbolic link`.
  - `inner/x.txt`, where `inner` points to a directory inside cwd, follows it.

  On Windows the symlink rows are skipped when `os.Symlink` fails with a privilege error. Also write `TestExitCode`, a table over the five cases of `ExitCode`, and `TestDisplay`: `src/a.go` and `src/ü a.go` come back unchanged, and `a\nb.go` and `a\tb.go` come back quoted (`"a\\nb.go"`). An `lstat` failure message contains neither the absolute temp dir nor a newline.
- [ ] **Step 2: Run them.** `go test ./internal/engine/ -count=1` should FAIL to compile.
- [ ] **Step 3: Implement** `engine.go` and `presence.go`.
- [ ] **Step 4: Run them again.** They should PASS.
- [ ] **Step 5: Commit.** `git commit -m "feat(engine): types, exit codes and working-tree presence"`

---

### Task 3: Resolve — matching, set aside, rules 9–11, instances, states, and the preview

**Files:**
- Create: `internal/engine/resolve.go`, `internal/engine/preview.go`, `internal/engine/resolve_test.go`, `internal/engine/gate_c_test.go`, `internal/engine/fixture_test.go` (shared test helpers)

**Interfaces:**
- Consumes:
  - `policy.Policy{Rules []*policy.Rule}`, with `Rule.Selector`, `Rule.Related`, `Rule.RelatedText`, `Rule.Match`, `Rule.ExcludeRelated` and `Rule.Errorf(field, text) *policy.Error`
  - `glob.Compile(g, true)` and `(*glob.Glob).Bind`, to decide whether a `match` glob selects a shaped path (Decision 2)
  - `(*glob.Selector).SetAside`, `(*glob.Selector).Bind`, `(*glob.Template).Vars`, `(*glob.Template).Substitute` and `glob.WhyNotClean`
  - `changeset.Set`, `changeset.Change` and `changeset.Mode*`
- Produces:

```go
type Instance struct {
    Rule    *policy.Rule
    Name    string             // 03 §2
    Sources []changeset.Change // sorted by Path; Status is the source's status
    Related string             // "" when the rule has no related
    State   State              // "" when the rule has no related
    Touched bool               // the related path is in Set.Touched
}
type SetAside struct{ RuleID, Path, Template string }
type Resolution struct {
    Set       changeset.Set  // a copy, with Dropped filled (sorted, de-duplicated)
    Rules     []*policy.Rule // the policy's rules, in ID order
    Instances []Instance     // sorted by rule ID, then Name
    SetAside  []SetAside     // sorted by rule ID, then Path
}
func Resolve(p *policy.Policy, set changeset.Set, opt Options) (*Resolution, error)

type RulePreview struct {
    RuleID    string
    SetAside  []string   // sorted paths
    Instances []Instance // sorted by Name
}
type Preview struct {
    Mode             changeset.Mode
    RemovalInfo      bool
    ChangedFiles     []string      // Set.Touched paths, every one (dropped included)
    RemovedFiles     []string      // Set.Removed
    DroppedFiles     []string      // Set.Dropped
    MatchedInstances int
    Rules            []RulePreview // every rule, zeros included
    Exit             int           // 1 when opt.FailOnEmpty and MatchedInstances == 0, else 0
}
func NewPreview(r *Resolution, opt Options) *Preview
```

Each touched path `p` of rule `r` goes through these steps in order (`04` "At resolve time"; `07` Reference algorithm steps 3 to 5):
1. **Set aside.** `r.Selector.SetAside(p)`. Record a `SetAside{r.ID, p, r.RelatedText}` when some compiled `match` glob binds `p` (Decision 2), then stop. `Selector.Bind` itself also stops at the shape and the exclude.
2. **Bind.** `b, ok, err := r.Selector.Bind(p)`. With `!ok && err == nil`, the path is excluded or unmatched: stop.
3. **Drop.** In `ModePaths`, when `!exists(p)`, add `p` to the dropped set and stop (Decision 3).
4. **Clean check.** `glob.WhyNotClean(p) != ""` gives the Decision 4 error, exit 3 in git mode, else 2.
5. **Rule 9.** `err != nil` gives `r.Errorf("match", err.Error())`.
6. **Group.**
   - The key is the NUL-joined values of `r.Related.Vars()`, read from `b`. With no related, there is one key, `""`.
   - The name is the values in `Vars()` order with the empty ones left out, joined with `/`. When nothing is left the name is `.`, and a rule with no variables names its single instance `(all)`.
7. **Resolve.**
   - `q := r.Related.Substitute(b)`.
   - **Rule 11:** `glob.WhyNotClean(q) != ""` gives `r.Errorf("related", fmt.Sprintf("related %q resolves to %q for the source %q, which is not a clean path (%s); change match or related so that every value a capture can take resolves to a clean path", r.RelatedText, q, p, why))`.
   - **Rule 10:** with `!r.ExcludeRelated` and `q == p`, it gives `r.Errorf("related", fmt.Sprintf("related %q resolves to %q for the source %q, so a file would be related to itself; exclude that path from match or change related", r.RelatedText, q, p))`.
8. **State.** `removed` when `q` is in `Set.Removed`; else `exists` when `opt.Exists(q)`; else `missing`. An `Exists` error is returned as is. `Touched` is membership of `q` in `Set.Touched`. Each distinct `q` is read once per run.

Removed paths are never matched (`02` §6). A rule with no instance is not an error.

- [ ] **Step 1: Write the fixture helpers** in `fixture_test.go`:
  - `parse(t, yaml string) *policy.Policy`, which fails the test on a parse error.
  - `diskSet(paths ...string) func(string) (bool, error)`, a presence function over a sorted slice.
  - `gitSet(touched []changeset.Change, removed []string) changeset.Set`.
  - `plainSet(paths ...string) changeset.Set`.
- [ ] **Step 2: Write `TestInstanceNames`** (Gate C). There is one row per `03` §2 row, and the test asserts `Instances[0].Name` and `Related`:
  - match `src/**/{name}.component.ts`, related `{dir}/{name}.stories.ts`, source `src/ui/button.component.ts`: name `src/ui/button`
  - match `terraform/**/*.tf`, related `{dir}/README.md`, source `terraform/vpc/main.tf`: name `terraform/vpc`
  - match `**/package.json`, related `{dir}/package-lock.json`, source `package.json`: name `.`
  - match `**/{name}.tsx`, related `{dir}/{name}.test.tsx`, source `page.tsx`: name `page`
  - match `src/{**pkg}/{name}.py`, related `tests/{pkg}/test_{name}.py`, source `src/app.py`: name `app`, related `tests/test_app.py`
  - match `src/main/java/{**pkg}/{name}.java`, related `src/test/java/{pkg}/{name}Test.java`, source `src/main/java/com/acme/billing/Invoice.java`: name `com/acme/billing/Invoice`
  - match `**`, related `CHANGELOG.md`, sources `a.go` and `b/c.go`: one instance named `(all)` with both sources
  - the root next to a directory named `(root)`: `package.json` and `(root)/package.json` give names `.` and `(root)`, in that order
  - a `{name}` of `.`: match `{name}.component.ts`, related `stories/{name}.stories.ts`, source `..component.ts`: name `.`, related `stories/..stories.ts`
- [ ] **Step 3: Write `TestResolveTimeCorpus`** (Gate C). For each `conformance.Invalid()` case named `r9-*`, `r10-*` or `r11-*`:
  - create `c.Disk` under a temp dir
  - build the `Set` with `changeset.FromSupplied(changeset.Input{Cwd: dir, Files: strings.Join(c.Files, ","), Source: "--files"})`
  - parse with `policy.Parse("kyn.config.yaml", c.Config)`
  - `Resolve` must give `err.Error() == c.Stderr` and `ExitCode(err) == c.Exit`

  The test fails when the three groups do not each have at least one case.
- [ ] **Step 4: Write `TestResolveTimeBeforeSkips`** (Gate C, "also fires where `changeType` or `skipIf` would skip"). Each corpus config is extended with `changeType: [added]` (the source is `modified`), and r9's again with `skipIf: missing` (the related is absent). The same exact error comes back.
- [ ] **Step 5: Write `TestRule10OverlappingMatchList`.** With match `["src/*.go", "lib/*.go"]`, related `src/main.go`, `excludeRelated: false` and touched `src/main.go`, the error is the rule 10 text. With touched `lib/a.go` only, there is one instance, related `src/main.go`, and no error.
- [ ] **Step 6: Write `TestSetAsideNeverReachesRule9`.** With match `["internal/**/{name}_{handler,service}.go", "internal/**/{name}.go"]` and related `{dir}/{name}_handler.go`:
  - Touched `internal/order_handler.go` gives no error. `SetAside` is `[{r, internal/order_handler.go, {dir}/{name}_handler.go}]`.
  - Touched `internal/order_service.go` gives the rule 9 error naming `name=order` and `name=order_service`. This is the positive control.
- [ ] **Step 7: Write `TestResolveOrderAndChecks`,** a table of exact outcomes:
  - **Clean check.** Git mode with touched `src/ a.go` under match `src/*.go` gives the Decision 4 message and exit 3. The same in `ModePaths` with the path on disk gives exit 2. With `exclude: ["src/ *"]` there is no error and no instance.
  - **Clean before rule 9.** With the r9 globs and an on-disk `internal/ x_handler.go`, the clean error is reported, not rule 9.
  - **Rule order.** Rules `b` (rule 11 on `src/..x.go`) and `a` (rule 9 on another path) report `a`'s error. Thirty runs give the same string.
  - **Path order within a rule.** Two rule 11 paths: the error names the byte-wise first.
  - **Drop.** In `ModePaths`, touched `src/gone.go` (not on disk) under `src/*.go` gives no instance and `Set.Dropped == [src/gone.go]`. With the r9 globs and an absent `internal/order_handler.go`, it is dropped with no rule 9 error. A path dropped by two rules is listed once. A path no rule selects is not dropped.
  - **Set aside.** A shaped path that no `match` glob selects (`docs/a_test.go` under match `internal/**/{name}.go`, related `{dir}/{name}_test.go`) is not listed. A shaped path also covered by `exclude` is listed.
  - **State.** For related `a.txt`:
    - in `Set.Removed` and on disk gives `removed`
    - on disk only gives `exists`
    - neither gives `missing`
    - in `Touched` gives `Touched == true`
    - a directory gives `exists`, not touched
  - **Several sources.** An instance's sources come out sorted, with their statuses. `Instances` are sorted by rule, then name.
  - **Cross-rule roles (Review Focus 2).** Rules `go-test` (`**/{name}.go` with `{dir}/{name}_test.go`) and `test-source` (`**/{name}_test.go` with `{dir}/{name}.go`, `excludeRelated: false`), with touched `a.go` and `a_test.go`. `go-test` has one instance, `a` with source `a.go`, and sets aside `a_test.go`. `test-source` has instance `a` with source `a_test.go`, related `a.go`, `Touched` true, and no set-aside.
- [ ] **Step 8: Write `TestPreviewScenario`.** `scenarioSet(t)` in `fixture_test.go` builds the scenario from `conformance.Scenario()`, decoded with yaml.v3:
  - Mode git.
  - Touched is every `modify` op, as `modified`. Removed is every `delete` op.
  - Disk is `base` minus the deletes, and `absent` is not on disk.

  `NewPreview` gives:
  - `ChangedFiles` `[internal/orders/order_handler.go internal/orders/refund_handler_test.go src/ui/button.component.ts]`
  - `RemovedFiles` `[internal/orders/order_handler_test.go]`
  - `DroppedFiles` `[]`
  - `MatchedInstances` 2
  - rules `changelog` (0), `go-test` (1, set aside `internal/orders/refund_handler_test.go`, related state `removed`) and `story-sync` (1, state `missing`)
  - `Exit` 0

  With `FailOnEmpty` and `plainSet("README.md")`, `MatchedInstances` is 0 and `Exit` is 1.
- [ ] **Step 9: Run them.** `go test ./internal/engine/ -count=1` should FAIL.
- [ ] **Step 10: Implement** `resolve.go` and `preview.go`.
- [ ] **Step 11: Run them again.** They should PASS.
- [ ] **Step 12: Commit.** `git commit -m "feat(engine): resolve instances, set-aside and rules 9 to 11"`

---

### Task 4: Evaluate — results, summary, headline and exit

**Files:**
- Create: `internal/engine/evaluate.go`, `internal/engine/evaluate_test.go`, `internal/engine/layer1_test.go`

**Interfaces:**
- Consumes: Task 3's `Resolution` and `Instance`. From `policy.Rule`: `Expect`, `SkipIf`, `ChangeType`, `Severity`, `Message` and `Flags`.
- Produces:

```go
type Status string // "pass", "fail", "info", "skipped"
type Reason string // the 02 §5 codes: "related_missing", "related_exists", "related_absent",
                   // "change_type", "removed", "missing", "not_touched", "touched", "exists"
func (r Reason) Text() string // the 02 §5 text
type ChangeTypeTrace struct{ Value []policy.ChangeType; Matched bool }
type SkipIfTrace struct{ Value policy.Gate; State State; Skipped bool }
type ExpectTrace struct{ Value policy.Assertion; Passed bool; Cause Reason } // Cause "" when Passed
type Trace struct {
    ChangeType *ChangeTypeTrace // nil when the rule has no changeType
    SkipIf     *SkipIfTrace     // nil when SkipIf == "never"
    Expect     []ExpectTrace    // non-nil; empty when the instance was skipped
}
type Result struct {
    Instance
    Status  Status
    Reason  Reason   // "" on pass and info
    Message string   // fail: authored, else the 02 §9 text; info: authored or ""; otherwise ""
    Flags   []string // the rule's flags when it applied, else empty (non-nil)
    Trace   Trace
}
type Summary struct{ Evaluated, Passed, Failed, Info, Skipped, Errors, Warnings int; Empty bool }
type Run struct {
    Mode                  changeset.Mode
    RemovalInfo           bool
    Rules                 []*policy.Rule // every rule, in ID order (SARIF lists them all)
    Summary               Summary
    Flags                 []string   // sorted union over applied results
    RulesWithoutInstances []string   // sorted IDs
    SetAside              []SetAside
    Results               []Result   // the Instances order
    FailOnEmpty           bool
    Headline              string     // "PASS", "FAIL" or "NON-BLOCKING"
    HeadlineText          string     // the 03 §6 text headline
    OK                    bool       // Exit == 0
    Exit                  int        // 0 or 1
}
func Evaluate(r *Resolution, opt Options) *Run
```

Per instance (`02` §3–§5, §7; `07` Reference algorithm step 6):
- `changeType` first. It matches when any source's status is listed.
- Then `skipIf` over the state, using the `02` §3 table.
- Then each `expect` value over (state, touched), AND-combined. The reason is the failed values' causes, earliest first in the order `removed`, `missing`, `not_touched`, `touched`, `exists`.
- A related-less rule (`expect: none`) is `info`, or `skipped`/`change_type` when excluded.
- Both trace clauses are always computed (Decision 5).

Summary, as `03` §8 defines it:
- `Evaluated` is `Passed + Failed + Info`.
- `Errors` and `Warnings` count failed results of severity `error` and `warn`.
- `Empty` is true when there are no instances.

Headline, using `03` §6 rows in this order:

| Condition | Exit | `Headline` | `HeadlineText` |
| --- | --- | --- | --- |
| a failure blocks: severity `error`, or `warn` when `FailOn` is `warn` | 1 | `FAIL` | `FAIL` |
| `FailOnEmpty` and `Empty` | 1 | `FAIL` | `FAIL (nothing matched: --fail-on-empty)` |
| failures, none blocking | 0 | `NON-BLOCKING` | `NON-BLOCKING` |
| `Evaluated > 0` | 0 | `PASS` | `PASS` |
| results exist, all skipped | 0 | `PASS` | `PASS (nothing evaluated: <N> skipped)` |
| empty | 0 | `PASS` | `PASS (nothing matched)` |

- [ ] **Step 1: Write `TestLayer1Git` and `TestLayer1Plain`.** Every cell of `conformance.Layer1Git()` and `Layer1Plain()` uses the README fixture rule: `r`, match `{n}.go`, related `{n}.txt`, `flags: [f]`, the cell's `skipIf` and `expect`. It runs with these row sets:

  | Row | `Set` and disk |
  | --- | --- |
  | `present-touched` | Touched `a.go`, `a.txt`; disk `a.go`, `a.txt` |
  | `present-untouched` | Touched `a.go`; disk both |
  | `removed-delete` | Touched `a.go`; Removed `a.txt`; disk `a.go` |
  | `removed-rename` | Touched `a.go` and `b.txt` (`renamed`); Removed `a.txt`; disk `a.go`, `b.txt` |
  | `missing-untouched` | Touched `a.go`; disk `a.go` |
  | `missing-touched` (plain) | Touched `a.go`, `a.txt`; disk `a.go` |

  Git rows use `ModeGit`; plain rows use `ModePaths` with every status `modified` and no `Removed`. Each cell asserts:
  - the one result's `Status`, `Reason` and `Message` equal the cell's
  - `len(Result.Flags) > 0` equals `cell.Flags`
  - `Run.Exit` equals `cell.Exit`

  The tests fail unless 95 and 76 cells ran.
- [ ] **Step 2: Write `TestLayer1Positive`,** the `07` "Required assertions", over the same fixture:
  - Under `skipIf: missing` and `skipIf: exists`, both removed rows apply.
  - `skipIf: missing` with `expect: touched` on a removed row is `fail`/`removed`.
  - `expect: untouched` fails on both removed rows.
  - A skipped `none` result has no flags. Every applied one is `info` with flags.
- [ ] **Step 3: Write `TestRelatedLessInfo`.** With `payments-review` from `04` (match `internal/payments/**`, `expect: none`, `flags: [paymentsReviewRequired]`, `message: "Payments code changed."`), touching two payment files gives one `info` result named `(all)` with both sources, empty `Related` and `State`, the authored message, and top-level `Flags` `[paymentsReviewRequired]`. With `changeType: [added]` and `modified` sources the result is `skipped`/`change_type` with no flags.
- [ ] **Step 4: Write `TestChangeTypeMixed`** (Review Focus 4). Rule `changelog` (match `packages/{pkg}/**`, related `packages/{pkg}/CHANGELOG.md`, `expect: touched`, `changeType: [added]`), with touched `packages/ui/a.ts` (`added`) and `packages/ui/b.ts` (`modified`):
  - One result, sources `[a.ts, b.ts]`, `fail`/`not_touched`, message `changelog: packages/ui/CHANGELOG.md was not touched`.
  - `Trace.ChangeType == {[added], true}`.
  - With both sources `modified`: `skipped`/`change_type`. `Trace.SkipIf` is nil (the rule has no `skipIf`), `Trace.Expect` is empty, and the message is empty.
- [ ] **Step 5: Write `TestHeadlines`.** For each `conformance.Headlines()` case:
  - create the disk files and build the `Set` with `changeset.FromSupplied` (`--files` from `c.Files`)
  - set `FailOnEmpty` from `c.Args` containing `--fail-on-empty`
  - assert `Headline == c.JSONHeadline`, `OK == c.OK`, `Exit == c.Exit` and `HeadlineText == c.TextHeadline`
- [ ] **Step 6: Write `TestSeverityFailOn`,** a table of severity (`info`, `warn`, `error`) on a failing rule × `FailOn` (`error`, `warn`):
  - `error` gives exit 1 under both.
  - `warn` gives exit 1 only under `warn`, else `NON-BLOCKING`.
  - `info` gives `NON-BLOCKING` under both.
  - `Errors` and `Warnings` count by severity. An `info` failure counts in neither.
- [ ] **Step 7: Write `TestScenarioRun`.** From `scenarioSet(t)`, `Evaluate` matches the `03` §8 check JSON values:
  - summary `{1, 0, 1, 0, 1, 1, 0, false}`
  - `RulesWithoutInstances` `[changelog]`
  - one `SetAside`
  - the `go-test` result `fail`/`removed` with the authored message
  - the `story-sync` result `skipped`/`related_missing`
  - `Headline` `FAIL`, `Exit` 1
- [ ] **Step 8: Run them.** They should FAIL.
- [ ] **Step 9: Implement** `evaluate.go`.
- [ ] **Step 10: Run them again.** `go test ./internal/engine/ -count=1` should PASS.
- [ ] **Step 11: Commit.** `git commit -m "feat(engine): evaluate instances, summary and headline"`

---

### Task 5: Export the layer 1 oracle from `internal/conformance`

**Files:**
- Create: `internal/conformance/oracle.go`
- Modify: `internal/conformance/oracle_test.go` (it keeps its tests and calls the exported functions)

**Interfaces:**
- Produces. These are moved, not rewritten: the bodies are those of `oracle_test.go` at this plan's base, now exported. No implementation package is imported.

```go
func Skips(skipIf, state string) bool
func SkipReason(skipIf string) string
func Holds(value, state string, touched bool) bool
func Cause(value, state string) string
func Accepts(skipIf string, expect []string) bool
// Outcome is the oracle's per-pair evaluation: "skipped" with the skip reason,
// "info", "pass", or "fail" with the earliest cause (02 §5 order).
func Outcome(skipIf string, expect []string, state string, touched bool) (status, reason string)
// GeneratedMessage is the 02 §9 text: "<ruleID>: <related> <text>".
func GeneratedMessage(ruleID, related, reason string) string
```

  `oracle()`, `ruleTableMessage()` and the order tables stay in `oracle_test.go`. `oracle()` becomes a wrapper over `Outcome` and `GeneratedMessage`.

- [ ] **Step 1: Move the functions.** `go test ./internal/conformance/ -count=1` should still PASS, with every existing test unchanged in what it asserts.
- [ ] **Step 2: Check the boundary.** `go list -deps ./internal/conformance/ | grep 'kyn/internal/'` should print only `internal/conformance`.
- [ ] **Step 3: Commit.** `git commit -m "refactor(conformance): export the pure layer 1 oracle"`

---

### Task 6: JSON renderings — `check`, `explain` and preview

**Files:**
- Create: `internal/render/json.go`, `internal/render/golden_test.go` (harness), `internal/render/json_test.go`

**Interfaces:**
- Consumes: `engine.Run`, `engine.Result`, `engine.Preview` and `engine.Instance`; `Reason.Text()`.
- Produces:

```go
func CheckJSON(w io.Writer, r *engine.Run, summaryOnly bool) error
func ExplainJSON(w io.Writer, r *engine.Run) error
func PreviewJSON(w io.Writer, p *engine.Preview) error
// unexported: writeJSON(w, v) applies the Global Constraints encoder settings.
```

Shapes come from `03` §8, keys in the order shown:
- **A result:** `ruleId`, `instanceName`, `status`, `severity`, `message` (omitempty), `reason` (omitempty), `sources`, `related` (omitempty), `relatedState` (omitempty), `touched` (`*bool`, nil when related-less) and `flags`.
- **`explain`:** each result adds `why` (omitempty) and `trace`.
  - `trace.changeType` is `{value, matched}` and `trace.skipIf` is `{value, relatedState, skipped, clause: "skipIf.<v>"}`. Both are pointers.
  - `trace.expect` is a list of `{value, passed, clause: "expect.<v>"}`.
  - `setAside` entries add `template`.
- **`check`:** `--summary-only` writes the same object without `results`.
- **Preview:** each instance is `{instanceName, sources (paths), related (omitempty), relatedState (omitempty)}`.

The golden harness in `golden_test.go`:
- `scenarioRun(t, opt) (*engine.Run, *engine.Preview)` builds the scenario as Task 3's `scenarioSet` does (copy the helper; render tests cannot import engine test files), parses `scenario.yaml`'s `config`, and runs `Resolve`, then `Evaluate` and `NewPreview`.
- `goldenOpts(args)` reads `explain`, `--format <f>`, `--show-passes`, `--dry-run-resolve`, `--fail-on-empty` and `--files` from a golden's `Args`.
- `render(t, args) (out []byte, exit int)` dispatches to the renderer that the arguments select:
  - `exit` is `Run.Exit` for `check` and `Preview.Exit` for the preview
  - it is 0 for `explain`
  - `--files README.md` builds the plain empty-run set

- [ ] **Step 1: Write `TestJSONGoldens`.** For `check-json`, `explain-json` and `preview-json` from `conformance.Renderings()`, and `empty-json` and `empty-fail-on-empty-json` from `conformance.Empty()`, assert `bytes.Equal(out, golden.Stdout)` (print a line diff on failure) and `exit == golden.Exit`.
- [ ] **Step 2: Write `TestJSONShapes`,** a table on hand-built `Run`s:
  - A `pass` result has no `message` and no `reason`.
  - An `info` result has `message` only when the rule has one.
  - A related-less result has no `related`, `relatedState` or `touched` key.
  - `--summary-only` has no `results` key.
  - **Review Focus 3:** a source `src/<a&b>"é.ts` is written as `"src/<a&b>\"é.ts"`, with no `\u003c`, `\u003e` or `\u0026` anywhere in the output.
  - An `explain` result with `changeType` has its `trace.changeType` before `trace.skipIf`.
- [ ] **Step 3: Run them.** `go test ./internal/render/ -count=1` should FAIL.
- [ ] **Step 4: Implement** `json.go` with unexported structs whose field order is the key order.
- [ ] **Step 5: Run them again.** They should PASS.
- [ ] **Step 6: Commit.** `git commit -m "feat(render): check, explain and preview JSON"`

---

### Task 7: Text renderings — `check`, `explain` and preview

**Files:**
- Create: `internal/render/text.go`, `internal/render/text_test.go`
- Modify: `internal/render/golden_test.go` (dispatch for the text goldens)

**Interfaces:**
- Consumes: `engine.Display` (Task 2), which every path in text output goes through (Decision 8).
- Produces:

```go
func CheckText(w io.Writer, r *engine.Run, showPasses bool) error
func ExplainText(w io.Writer, r *engine.Run) error
func PreviewText(w io.Writer, p *engine.Preview, verbose bool) error
```

The rules are `03` §8 "Rules for the text form", plus Decision 6.
- **`check`:**
  - It writes `HeadlineText`. By default it lists `fail` results; `showPasses` lists every result.
  - Each block is `Instance: <ruleId> <instanceName>`, then `Status:   <status> (<severity>)`, one `Source:` line per source, `Related:  <path> (<state>)`, `Expected:` (on fail), `Reason:` (fail and skipped), `Message:` and `Flags:`.
  - After the blocks: `Rules: <e> evaluated, <p> passed, <f> failed, <i> info; Skipped: <s>`, then `Set aside: <id> <path>, …`, `Without instances: …` and `Flags: …`, each when non-empty.
  - Last comes `Input: git (removal information: yes)`, `Input: name-status (removal information: yes)` or `Input: paths (no removal information)`.
- **`explain`:** it writes the headline and then every result's block, with `ChangeType:`, `SkipIf:` and `Expect:` after `Related:`, and `Why:` last. There is no counts line. The tail entries read `<id> <path> has the shape of <template>, so it is not a source`.
- **Preview:**
  - `Input: …`, then `Changed: <n>; removed: <n>; dropped: <n>`.
  - Then per rule `<id>: <count>`, its instances as `  <name>: <sources joined ", "> -> <related> (<state>)`, then `  set aside: <paths joined ", ">` when non-empty.

- [ ] **Step 1: Write `TestTextGoldens`.** `check-text`, `check-text-show-passes`, `explain-text` and `preview-text` from `conformance.Renderings()` must match byte for byte, with their exits.
- [ ] **Step 2: Write `TestTextForms`,** with an exact expected string per row, on hand-built values:
  - two sources, with the continuation aligned at column 12
  - `Expected:   [exists, touched]`
  - a block with `Flags:   a, b`
  - a related-less `info` block with no `Related:` line
  - an empty run, `PASS (nothing matched)` followed directly by the counts line
  - the `ChangeType:` line for one status and for mixed statuses
  - `SkipIf:   exists: skipped (related exists)`
  - two `explain` set-aside entries joined with `; `
  - the preview `--verbose` lines
  - a related-less preview instance
  - the `Input:` line for each of the three modes
  - **Decision 8:** a set-aside path `src/a\nb_test.go` prints as `Set aside: r "src/a\\nb_test.go"`, and a removed file `a\tb.txt` in the preview `--verbose` list prints quoted. Every text output stays one entry per line
- [ ] **Step 3: Run them.** They should FAIL.
- [ ] **Step 4: Implement** `text.go`.
- [ ] **Step 5: Run them again.** They should PASS.
- [ ] **Step 6: Commit.** `git commit -m "feat(render): check, explain and preview text"`

---

### Task 8: Machine formats — SARIF, RDJSON and Checkstyle, plus the empty-run diagnostic

**Files:**
- Create: `internal/render/machine.go`, `internal/render/machine_test.go`
- Modify: `internal/render/golden_test.go` (dispatch, plus `TestEveryGoldenCovered`)

**Interfaces:**
- Produces:

```go
func SARIF(w io.Writer, r *engine.Run) error
func RDJSON(w io.Writer, r *engine.Run) error
func Checkstyle(w io.Writer, r *engine.Run, configPath string) error // configPath: relative to --cwd, or its base name; Plan 6 computes it
```

These carry failures only, in `Results` order.
- **The message** is `<Message> (instance: <name>, <reason text>)`. Checkstyle adds ` Related: <path>`.
- **SARIF:**
  - `tool.driver.rules` lists every `Run.Rules`. `shortDescription` is the authored message, else the ID. `fullDescription` is `why`, absent without one. `defaultConfiguration.level` maps `error` to `error`, `warn` to `warning` and `info` to `note`.
  - `locations` holds the first source, with message `source`. `relatedLocations` holds the related path, with message `related file (<state>)`.
  - `properties` are in the `03` §8 key order.
- **RDJSON:** `location` is the first source at line 1, column 1. Severity is `ERROR`, `WARNING` or `INFO`. `originalOutput` is `<first source>:1:1: [<ruleId>] <Message>`.
- **Checkstyle:**
  - Files are sorted by first-source path. Errors within a file are sorted by rule ID, then instance name.
  - Severity is `error`, `warning` or `info`. `source` is `kyn.<ruleId>`.
  - `line` and `column` are `omitempty` ints.
- **The empty-run diagnostic.** When `r.FailOnEmpty && r.Summary.Empty`, each format carries one synthetic diagnostic: rule `kyn/fail-on-empty`, message `no rule produced an instance`, level and severity error. Its exact shapes are in `03` §8: Checkstyle puts it under `<file name="<configPath>">`.

- [ ] **Step 1: Write `TestMachineGoldens`.** `sarif`, `rdjson` and `checkstyle` from `Renderings()`, and `empty-sarif`, `empty-rdjson` and `empty-checkstyle` from `Empty()` (`configPath` `kyn.config.yaml`), match byte for byte, with their exits.
- [ ] **Step 2: Write `TestEveryGoldenCovered`.** Every `Renderings()` and `Empty()` entry dispatches to a renderer: 10 renderings plus 5 empty cases. An unknown argument combination fails the test.
- [ ] **Step 3: Write `TestMachineEdges`:**
  - A `warn` failure maps to `warning`, `WARNING` and `warning`.
  - With no failures and no `FailOnEmpty`, SARIF `results` is `[]`, RDJSON `diagnostics` is `[]`, and Checkstyle has no `<file>`.
  - **Review Focus 3:** a source `src/<a&b>"é.ts`:
    - In Checkstyle it is escaped in `name` and `message`, and `xml.Unmarshal` of the output gives back the exact path.
    - SARIF and RDJSON hold it unescaped.
  - Two failures in one file are ordered by rule, then instance.
- [ ] **Step 4: Run them.** They should FAIL.
- [ ] **Step 5: Implement** `machine.go`.
- [ ] **Step 6: Run them again.** They should PASS.
- [ ] **Step 7: Commit.** `git commit -m "feat(render): SARIF, RDJSON and Checkstyle with the empty-run diagnostic"`

---

### Task 9: Generators and the reference-model test

**Files:**
- Create: `internal/engine/enginegen/gen.go`, `internal/engine/enginegen/gen_test.go`, `internal/engine/reference_test.go`

**Interfaces:**
- Produces (`enginegen`, test support):

```go
type RuleSpec struct {
    ID, Related, SkipIf, Severity, Message string
    Match, Exclude, Expect, ChangeType, Flags []string
    ExcludeRelated bool
}
type Case struct {
    Seed  uint64
    Rules []RuleSpec
    Set   changeset.Set   // Dropped empty; invariants below
    Disk  []string        // sorted paths present on disk
}
func Generate(seed uint64) Case
func (c Case) Config() []byte                          // "version: 3\nrules:\n…", every value double-quoted
func (c Case) Exists(rel string) (bool, error)         // membership in Disk
func (c Case) String() string                          // seed, config and change set, for failure messages
func Iterations(def int) int                           // KYN_GEN_ITERATIONS, else def
func Seeds(base uint64, n int) []uint64                // KYN_GEN_SEED alone when set, else base..base+n-1
func Project(res *engine.Resolution, run *engine.Run) string // canonical text of every observable field, one line each
```

**Generator pools (fixed, need human review; see Global Constraints).** Each rule picks:
- one `(skipIf, expect)` pair from the 19 accepted rows of `conformance.RuleTable()`
- one pool entry
- `changeType` (none, or a random non-empty subset of the three)
- `severity` (default, `warn` or `error`; `info` for `none`)
- `flags` (none or `[f<n>]`)
- `message` (none or `"m<n>"`)
- with probability 1/4, `exclude: "**/vendor/**"`

Rule IDs are `r1`…`r3`, with 1–3 rules per case. The pool entries (match, then related) are:
1. `{n}.go` → `{n}.txt`
2. `src/**/{name}.ts` → `{dir}/{name}.spec.ts`
3. `packages/{pkg}/**` → `packages/{pkg}/CHANGELOG.md`
4. `**` → `CHANGELOG.md`
5. `src/{**pkg}/{name}.py` → `tests/{pkg}/test_{name}.py`
6. `src/{n}.ts` → `src/{n}-{n}.ts`
7. `["internal/**/{name}_{handler,service}.go", "internal/**/{name}.go"]` → `{dir}/{name}_test.go` (rule 9)
8. `src/*.go` → `src/main.go` with `excludeRelated: false` (rule 10)
9. `src/{n}x.go` → `{n}/{n}/x.txt` (rule 11)
10. `app/**/{name}.{ts,tsx}` → `docs/{name}.md` (alternation; `**` without `{dir}`)
11. `internal/**`, related-less: forces `expect: [none]`, no `skipIf`, `flags: [f0]`

Paths are drawn from this pool:
- `a.go`, `a.txt`, `b.go`, `src/x.ts`, `src/x.spec.ts`, `src/ui/btn.ts`, `src/ui/btn.spec.ts`, `src/vendor/v.ts`
- `packages/ui/a.ts`, `packages/ui/b.ts`, `packages/ui/CHANGELOG.md`, `packages/ui/docs/CHANGELOG.md`, `CHANGELOG.md`
- `src/acme/b.py`, `tests/acme/test_b.py`, `src/app.py`, `tests/test_app.py`
- `src/a.ts`, `src/a-a.ts`, `src/a-b.ts`
- `internal/order_handler.go`, `internal/order_service.go`, `internal/order_handler_test.go`, `internal/payments/p.go`
- `src/main.go`, `src/util.go`
- `app/r/page.tsx`, `app/[slug]/page.ts`, `docs/page.md`
- `src/<a&b>.ts`, `src/<a&b>.spec.ts`, `src/ü.ts`
- The risky paths, each included with probability 1/10: `src/..x.go` (rule 11) and `src/ x.go` (not clean)

**Invariants.** Each case picks a mode uniformly from git, name-status and paths.
- **Git and name-status:** Touched paths get a random status, and every touched path is in `Disk`. Removed paths are drawn from the remaining pool paths, and each is on disk with probability 1/2. A path is never both touched and removed.
- **Paths:** every status is `modified`, `Removed` is nil, and a non-clean touched path is always in `Disk`, as step 6 of Plan 4 guarantees.
- Other pool paths are on disk with probability 1/2.
- Every generated config must pass `policy.Parse`. A rejection is a generator bug, and `TestGenerateParses` fails on it.

**Reference model** (`reference_test.go`, package `engine_test`). It is written from `07` Reference algorithm steps 3 to 6 and `03` §1–§3. It may use `glob.Selector.Bind`, `SetAside`, `Template.Vars`, `Template.Substitute` and `glob.WhyNotClean`, all of which Gate A checks. It uses the Task 5 oracle functions for every decision:
- `conformance.Skips`, `SkipReason` and `Outcome` decide skip and status.
- `conformance.GeneratedMessage` gives the message.
- It does its own map-based grouping, naming, state lookup, set-aside listing (Decision 2), dropping (Decision 3), `changeType` and flags, with the same error texts as Task 3.
- It never calls `engine` functions. It builds `*engine.Resolution` and `*engine.Run` values as struct literals, so both sides go through `Project`.

- [ ] **Step 1: Write `TestGenerateParses`** (`enginegen`). For `Seeds(1, Iterations(500))`, every `Config()` parses and every invariant holds. It also checks coverage: across the default seeds each pool entry, each mode and each of the 19 combinations appears at least once, and at least 5% of cases and at most 40% end in a resolve-time or clean error.
- [ ] **Step 2: Write `TestReferenceModel`.** For `Seeds(20261224, Iterations(1500))`, run both the reference model and `engine.Resolve` plus `Evaluate`. They must agree in one of two ways:
  - both fail with equal `Error()` and `ExitCode`
  - both succeed with equal `Project(res, run)`, which covers results (rule, name, status, reason, message, sources with statuses, related, state, touched, flags), summary, flags, `rulesWithoutInstances`, set-aside entries, `Set.Dropped`, headline and exit

  On a mismatch, `t.Fatalf` with `c.String()`, both projections, and `rerun: KYN_GEN_SEED=<seed> go test ./internal/engine -run TestReferenceModel`.
- [ ] **Step 3: Run them.** They should FAIL to compile, then PASS once `enginegen` exists. The engine is already built. A real disagreement is debugged against the spec, never by changing the reference to match the engine.
- [ ] **Step 4: Commit.** `git commit -m "test(engine): seeded generators and a reference-model comparison"`

---

### Task 10: Metamorphic properties

**Files:**
- Create: `internal/engine/property_test.go`

Each property quotes the spec line it comes from, as a comment above the test. A property may not be weakened to pass. Each runs on `Seeds(<distinct base>, Iterations(300))` and prints the seed and `Case.String()` on failure.

- [ ] **Step 1: Write the properties.**
  - `TestPropGlobAndAlternativeOrder`. The spec says "Nothing else has a preference: `*`, `**` and the choice of alternative do not influence which way is chosen, and the order of alternatives and of globs never matters" (`04` Binding). Reversing every `{a,b}` alternation and every `match` list gives an equal `Project`. When the original run fails with rule 9, the transformed one fails with rule 9 naming the same path, because the glob order shows only in that message.
  - `TestPropMatchListOrder`. The spec says "Order never decides a binding or a result, so reordering the list cannot change a policy" (`04` Several globs in one rule). Every permutation of each multi-glob `match` list gives an equal `Project`, or the same rule 9 path.
  - `TestPropUnrelatedDirectoryRename`. The spec says "Sliding also makes the binding depend on directory-name length, so renaming an unrelated directory could move a file to another instance" (`04` Binding); the load-time rule exists so that it cannot.
    - The test applies to rules from pool entries 2, 3 and 10.
    - It renames a directory segment that `**` matched (never one a capture matched) to a different name of a different length, in every touched path and every disk path under it.
    - Every non-`dir` capture is unchanged: the instance names of entries 3 and 10 are unchanged, and for entry 2 (whose name includes `{dir}`) they change only in the renamed component, with status and reason unchanged.
  - `TestPropSetAsideNeverReachesRule9`. The spec says "a set-aside path never reaches rule 9" (`07` Gate C). A path in `Run.SetAside` for rule `r` is never the path in a rule 9 error for `r`. Adding a set-aside path of `r` to a successful case's touched set never introduces a rule 9 error.
  - `TestPropNamesFromSourceVariables`. The spec says "Names are derived from source-side variables only, never from the resolved related path" (`03` §2). Replacing the literal text of a rule's `related` with other literal text, so that the variables are the same and no touched path becomes newly related-shaped, leaves every instance name and source list unchanged.
  - `TestPropFlagsOnlyWhenApplied`. The spec says "`flags` are added whenever the rule applies, pass or fail, and never when it is skipped" (`02` §5). For every result, `len(Flags) > 0` exactly when `Status != "skipped"` and the rule has flags. `Run.Flags` is the sorted union over those results.
  - `TestPropStdinEqualsFilesFrom`. The spec says "`--stdin` and `--files-from -` give byte-identical output" (`07` Exit criterion 7).
    - For 50 cases in name-status and paths mode, write the disk under a temp dir and serialize the `Set` as input lines (`M\tp`, `D\tp`, `R100\told\tnew`, or plain paths).
    - Read it twice through `changeset.FromSupplied`: once with `Source: "stdin"`, once from a file with `Source: "--files-from list.txt"`.
    - Both `Set`s are equal. `render.CheckJSON` and `render.ExplainText` of the two runs are byte-identical. An error is equal apart from its source prefix.
- [ ] **Step 2: Run them.** `go test ./internal/engine/ -run TestProp -count=1` should PASS. A failure is a bug in the engine, or a property that misreads the spec. The second is fixed only with a human reviewer.
- [ ] **Step 3: Commit.** `git commit -m "test(engine): metamorphic properties from the spec"`

---

### Task 11: Renderer properties

**Files:**
- Create: `internal/render/property_test.go`

Run on `Seeds(<base>, Iterations(200))`, rendering every successful generated `Run` and `Preview` with all nine renderers. Checkstyle uses `configPath` `kyn.config.yaml`. Runs use `FailOnEmpty` true and false alternately.

- [ ] **Step 1: Write the properties.**
  - `TestPropOutputsParse`. Check JSON, `explain` JSON, preview JSON, SARIF and RDJSON decode with `encoding/json` into `map[string]any`. Checkstyle decodes with `encoding/xml`, and every `<file name>` it holds is a source path of the run (or `configPath` for the synthetic diagnostic).
  - `TestPropTextCountsEqualJSON`. The check text `Rules:` line, parsed with `fmt.Sscanf`, equals the JSON `summary` counts. Its headline line equals `HeadlineText`. The text `Set aside:` and `Without instances:` entries equal the JSON lists.
  - `TestPropDeterministic`. Each renderer called twice on the same value gives byte-identical output, and so do two `Resolve`/`Evaluate` runs on the same case.
  - `TestPropNoHTMLEscaping`. No JSON output contains `\u003c`, `\u003e` or `\u0026`, and the pool's `src/<a&b>.ts` appears literally whenever it is a source.
  - `TestPropMachineFormatsFailuresOnly`. The SARIF result count, the RDJSON diagnostic count and the number of Checkstyle `<error>` elements each equal `Summary.Failed`, plus one when `FailOnEmpty && Empty`.
- [ ] **Step 2: Run them.** `go test ./internal/render/ -run TestProp -count=1` should PASS.
- [ ] **Step 3: Commit.** `git commit -m "test(render): renderer properties over generated runs"`

---

### Task 12: Sign-off

- [ ] **Step 1: Run the checks.** `test -z "$(gofmt -l internal/glob internal/engine internal/render internal/conformance)" && go vet ./... && go test -race -count=1 ./internal/glob/ ./internal/engine/... ./internal/render/ ./internal/conformance/ && go test ./... -count=1`. Expected: clean, and every package `ok`.
- [ ] **Step 2: Check the generated-test budget.** `time go test -count=1 -run 'TestGenerate|TestReferenceModel|TestProp' ./internal/engine/... ./internal/render/` should report under 5 s of test time on Linux (CI or a Linux container). If it does not, lower the defaults passed to `Iterations`, keeping each test's coverage assertion green, and record the new defaults in the PR.
- [ ] **Step 3: Check the package boundaries.**
  - `go list -deps ./internal/engine/ | grep 'github.com/dills122/kyn/'` should print exactly `internal/changeset`, `internal/engine`, `internal/glob` and `internal/policy`.
  - `go list -deps ./internal/render/ | grep 'github.com/dills122/kyn/'` should add `internal/render` to that list.
  - `go list -deps -test ./internal/conformance/ | grep -E 'kyn/internal/(glob|policy|changeset|engine|render)$'` should print nothing.
- [ ] **Step 4: Check the exit criteria this plan owns.** Gate C passes (Task 3). Layer 1 passes: 95 git cells, 76 plain cells, and the positive assertions (Task 4). The empty-run and preview contracts of `03` §6, §8 and §9 pass in process (Tasks 3, 4 and 8). All nine renderings and five empty outputs match without regeneration (Tasks 6–8). Every invalid resolve-time corpus case gives its exact stderr (Task 3).
- [ ] **Step 5: Open the PR,** `feat(engine,render): v3 engine and renderers (Plan 5)`. The description must include:
  - the Task 1 step counts and the 100 ms timings
  - Decisions 1 to 8, for review
  - the authored messages (Decision 4)
  - the generator pools, the properties and the reference model, flagged as oracles needing human review
  - the measured generated-test time
