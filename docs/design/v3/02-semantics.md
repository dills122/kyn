# Semantics

Status: final. Current state only; history is in
[`notes.md`](notes.md). Claims about today's behavior cite an observation (OS1,
OS2, ...) listed there.

## 1. What Kyn observes

For each related path Kyn knows two independent things.

| Fact | Source |
| --- | --- |
| Is it **touched**: part of this change? | The change set: added, modified, and rename-destination paths |
| What **state** is it in? | The working tree plus the removals in the change |

Kyn never reads content. `touched` means the path is in the change, nothing
more (OS1: an assertion on membership passes even for a path that does not
exist on disk, in plain-path input, where a listed file need not be on disk).

## 2. The three states of a related path

| State | Condition |
| --- | --- |
| `removed` | **the change record says** this change deleted it or renamed it away, whatever the working tree holds |
| `exists` | not `removed`, and present in the working tree |
| `missing` | neither: not recorded as removed, and not in the tree |

The three are checked in that order, so `removed` wins. The change record is
authoritative because the working tree can still hold a file the change deleted:
a status stream evaluated against a tree that is not the head (Kyn cannot verify
a stream's tree, §6), or a deleted file restored or regenerated on the right
commit. In both the file is `removed`, not `exists`. Otherwise the same change
would fail on one machine and pass on another, and `expect: untouched` would pass
for a file the change deleted. `skipIf` reads the same state, so a removal is
never skipped because the file is still lying around.

Today Kyn has only "exists on disk or not", so a deleted test and a test that
never existed look identical, and the rule protecting the test is skipped
either way (OS3). Renaming the test away does the same (OS8).

The `removed` state costs nothing to compute. `git diff --name-status -M`,
which Kyn already runs, prints `D path` and `R100 old new`; today the `D` line
and the `old` half of a rename are parsed and discarded
(`internal/changes/git.go:45-46` and `:47-58` at `032eb93`). Retaining them is
the whole change.

Removed paths do **not** join the change set. If they did, `expect: touched`
would pass for a file the change deleted.

## 3. `skipIf` over the three states

A removal never skips a rule that asserts anything: `missing` and `exists` each
skip on exactly the state of the same name, and `removed` falls through to the
rule. `absent` skips on `missing` and `removed` and is allowed only with
`expect: none`, which cannot fail, so skipping it silences nothing.

| `skipIf` | `exists` | `removed` | `missing` |
| --- | --- | --- | --- |
| *(omitted)* | applies | applies | applies |
| `missing` | applies | applies | skipped |
| `exists` | skipped | applies | applies |
| `absent` (`expect: none` only) | applies | skipped | skipped |

For `expect: touched`:

| Scenario | State | Touched | Today | `skipIf: missing` |
| --- | --- | --- | --- | --- |
| related untouched | `exists` | no | FAIL | FAIL |
| related updated | `exists` | yes | pass | pass |
| related **deleted** | `removed` | no | skipped | **FAIL** |
| related **renamed away** | `removed` | no | skipped | **FAIL** |
| related never existed | `missing` | no | skipped | skipped |

There is no `skipIf: exists` column: that gate applies only when the related file
is not there, so `expect: touched` under it is rejected at load (validation rule
7 in [`04-grammar.md`](04-grammar.md)). `skipIf: exists` is for `none` and
`untouched`; with `absent` it could never fail, so validation rejects it.

Against today's behavior, `skipIf: missing` changes exactly the two rows it is
meant to. The never-existed case still skips.

The state alone decides a skip. In plain-path input a related path that is listed
but not on disk is `missing` and touched (§4), so `skipIf: missing` skips it even
though it is touched.

v2's `if.kinMissing` fires on a file deleted in this change, because it tests
only whether the file is on disk. `skipIf: exists` does the same, so on a clean
checkout that behavior is preserved. (A deleted file restored to the tree is
`removed` in v3 and on disk for v2, so the two differ there.) v2's
`if.kinExists` on an emit-only rule is `skipIf: absent`: the flag is raised only
while the file is there.

## 4. `expect` over state and membership

| `expect` | Passes when |
| --- | --- |
| `touched` | the path is in the change set |
| `untouched` | the path is not in the change set **and** is not `removed` |
| `exists` | state is `exists` |
| `absent` | state is `removed` or `missing` |
| `none` | always; the result is `info` |

`absent` is named apart from the `missing` state on purpose: it is true in two
states, and `skipIf: missing` is true in one ([`04-grammar.md`](04-grammar.md)).

`untouched` means "this change did not affect the path". A deleted file was
affected, so a rule meant to keep a file frozen fails if the file is deleted as
well as if it is edited. Today's `kinUnchanged` passes for a deleted file and
its trace prints "unchanged" for a path that no longer exists (OS3).

State and membership are independent except for one constraint: a `removed`
path is never touched. In git mode and `--name-status` mode that leaves **four**
reachable combinations, because a changed path that is not in the working tree is
an error (§6).

| State | Touched | Reachable in git mode? |
| --- | --- | --- |
| `exists` | yes / no | yes |
| `removed` | no | yes (deleted or renamed away, whether or not the tree still has it) |
| `removed` | yes | no |
| `missing` | no | yes |
| `missing` | yes | **no**: the working tree must contain every added or modified path |

Plain-path input adds a fifth, `missing` and touched: a related path that is
listed but not on disk. Validation (rule 7) uses the four git-mode pairs; the fifth
exists only where removal information does not.

## 5. Result status

| Status | When |
| --- | --- |
| `skipped` | `skipIf` excluded the instance, or `changeType` excluded it |
| `fail` | the rule applied and an expectation was false |
| `pass` | the rule applied and every expectation was true |
| `info` | the rule applied and `expect` is `none` |

A `skipped` or `fail` result carries a stable **reason code**, so a custom
`message` (which says what the rule is for) never hides what actually went
wrong. A preset message such as "Component changed but its story did not" is the
wrong advice when the story was deleted; the reason says so.

| Status | `reason` | Text shown |
| --- | --- | --- |
| `skipped` | `related_missing` | `related is missing` |
| `skipped` | `related_exists` | `related exists` |
| `skipped` | `related_absent` | `related is absent` (`skipIf: absent`; the state, `missing` or `removed`, is in `relatedState`) |
| `skipped` | `change_type` | `no source has a listed changeType` |
| `fail` | `removed`, `missing`, `not_touched`, `touched`, `exists` | the table below |

`changeType` is applied before `skipIf`, so an instance both exclude reports
`change_type`. `pass` and `info` carry no reason.

`message` is present on `fail` (the authored message, else the generated one of
§9) and on `info` when the rule has one. It is absent on `pass` and `skipped`:
there is nothing wrong to describe, and no generated text for either. The text
report prints `Reason:` then `Message:`
([`03-instances-and-reports.md`](03-instances-and-reports.md) §8); JSON has both
fields.

`flags` are added whenever the rule applies, pass or fail, and never when it is
skipped. This matches v2 (`internal/rules/evaluator.go:47`) and is why
`skipIf: exists` and `skipIf: absent` exist for informational rules: "flag only
when the file is absent" and "flag only when it is there" cannot be written as
assertions.

**Reason selection.** The reason describes a **failed assertion**, never merely a
true fact about the path. Each failed `expect` value gives one cause:

| Failed `expect` | Cause given | `reason` | Text |
| --- | --- | --- | --- |
| `touched` | `removed` if the path is removed, else `missing` if it is missing, else not in the change | `removed` / `missing` / `not_touched` | `removed by this change` / `does not exist` / `not touched` |
| `exists` | `removed` if removed, else `missing` | `removed` / `missing` | as above |
| `untouched` | `removed` if removed, else in the change | `removed` / `touched` | `removed by this change` / `was touched` |
| `absent` | the path exists | `exists` | `exists but must not` |

When several values fail, the result reports the cause that comes first in this
order: `removed`, `missing`, `not_touched`, `touched`, `exists`. So `untouched`
on a listed path that is not on disk (plain input) reports `touched`, because
`untouched` is the only assertion and it failed for that reason; and
`[exists, touched]` on a missing path reports `missing`.

## 6. Input modes

| Mode | Change set | Removal information | Source statuses |
| --- | --- | --- | --- |
| Git (`--base`/`--head`, or automatic) | from the diff | yes | yes |
| `--files-from` or `--stdin` with `--name-status` | from the status lines | yes | yes |
| `--files`, or `--files-from` / `--stdin` without `--name-status` | the listed paths | **no** | all `modified` |

`--stdin` is `--files-from -`: the same reader and the same grammar, not a second
format. **The format is declared, never guessed.** Without `--name-status` every
line is a plain path, and a line containing a TAB is an error saying to pass
`--name-status`. With it every line must be a status line, and a plain path is an
error. A CI step that changes `git diff --name-status` to `--name-only` therefore
fails closed instead of quietly losing deletion protection. The report always says
which it read: `inputMode` is `git`, `name-status` or `paths`, and `removalInfo`
is false for `paths` ([`03-instances-and-reports.md`](03-instances-and-reports.md)
§8).

**Enforcement in CI uses git mode where git and Kyn run together, and otherwise
feeds the status form**, because plain paths lose deletion protection (below).
There is one recipe for the piped form. Every other document either quotes this
block byte for byte or links here; a docs check compares the copies:

```bash
set -eo pipefail
git -c core.quotePath=false diff --relative --name-status -M origin/main...HEAD |
  kyn check --stdin --name-status
```

`set -o pipefail` is part of the recipe, not decoration. Without it a `git diff`
that fails (a bad ref exits 128 and prints nothing) hands Kyn an empty stream,
which is a successful run with nothing to check. The stream form also has one
limit git mode does not: git still quotes a name containing `"`, a tab or a
newline in `--name-status` output, and Kyn rejects a quoted line rather than
guess (below), so a repository with such names needs git mode (`-z`). The
container example says so where it appears. The three-dot range needs the base
ref and enough history for a merge base: a depth-1 clone (the
`actions/checkout` default) makes `git diff` exit 128, which `pipefail` turns
into a failed step, so CI fetches with `fetch-depth: 0` or fetches the base
explicitly. `--files` is the quick way to try a rule locally. The help text and
every example in the docs follow this.

### Git mode and the working tree

Git mode runs `git diff --relative --name-status -z -M`. `-z` prints every name
literally, so no path is quoted. `--relative` makes paths relative to `--cwd` and
drops paths outside it; without it a `--cwd` below the repository root receives
root-relative paths, matches nothing and passes. `exists` and `missing` are facts
about the working tree, so **the head being evaluated must be checked out**, and
two checks enforce it.

1. **Commit identity, git mode.** Before reading the diff, Kyn resolves `--head`
   to a commit and compares it with the checked-out `HEAD`. If they differ the
   run stops with exit 3:
   `--head origin/feature is 4f2a91c but the working tree is at 9d03e77; check
   out the head, or pass --head HEAD`. Automatic git mode already uses `HEAD`
   (or `KYN_HEAD_REF`, which gets the same check). An unresolvable ref is exit 3
   as today.
2. **Path presence, git mode and `--name-status` mode.** A path the change adds,
   modifies, or renames to that is not in the working tree is an error naming
   the path (exit 3 for git mode, 2 for `--name-status` input): `src/a.go is
   added in base...head but is not in the working tree; check out head`.
   "In the working tree" means a directory entry exists (`lstat`), so a tracked
   symlink counts even when its target does not. When **no** listed path exists
   under `--cwd`, the message says to check `--cwd` instead, since the stream was
   most likely produced from another directory.

The second check alone is not enough, and the first exists because of a measured
case. Three commits: the oldest has a handler, the base adds its test, the head
modifies only the handler. From the oldest checkout the diff base to head is one
`M` line, and that path is present, so the presence check passes; but the test
is not in that tree, reads `missing`, and `skipIf: missing` skips a rule that
fails on the real head. A related file is usually not in the change at all, so
no check on changed paths can vouch for it.

What the two checks do not cover, stated rather than implied:

- **A status stream cannot be tied to a tree.** `--name-status` input carries no
  commit, so the producer of the stream and the tree Kyn reads must be the same
  checkout; that is the pipeline author's responsibility, and the CI example
  below runs both in one job for that reason. Prefer git mode where git is
  available.
- **A matching commit is not a pristine tree.** Uncommitted edits, untracked and
  generated files, and a sparse checkout all change what `exists` sees, and the
  diff is commit to commit, so uncommitted work is not in the change set. A
  sparse checkout also fails the presence check for a changed path outside the
  cone but inside `--cwd`.
- **The base is the caller's choice.** Identity is checked for `--head` only; a
  wrong `--base` (or one equal to `HEAD`) gives a wrong or empty diff.

`removed` needs neither check because the change record, not the tree, decides it
(§2). Plain input has no change record to compare against; see below.

`exists` is a working-tree fact in every sense: an untracked, ignored or
generated file counts (a `gen/*.pb.go` that CI builds first), and a sparse
checkout hides files. Like presence, `exists` is an `lstat` fact, so a dangling
symlink is `exists` (v2 followed links). A related path whose symlink components
resolve outside `--cwd` is a runtime error, as in v2.

### `--name-status` format

The status field is exactly `A`, `M`, `D` or `T` (a type change, which counts as
`modified` and touched) with one more field (the path), or `R` followed by a
score from 0 to 100, as git prints it (`R100`, `R095`), with two more (the old and
new paths). Fields are separated by TAB. Anything else is an error naming the
line: another status, a bare `R`, a score above 100, extra fields. `C` and `X` are
errors because Kyn never asks git for copies, and no other status is one it
expects; `U` (an unmerged path) is an error because a conflicted change set is not
one to enforce, and the message says to resolve the merge first. Both halves of a
rename matter: the destination joins the change set, the source is what makes a
related path `removed`.

```text
M	src/a.go
D	src/a_test.go
R100	src/old.go	src/new.go
```

Without `--name-status`, input is one path per line, so a file named `M foo.go`
is an ordinary name. If someone pipes `git status --short` into it, the lines are
read as names, are not on disk, and the sources are dropped (fact 3 below); the
report's `inputMode: "paths"` and `--fail-on-empty` are the guards.

### Supplied paths

Paths from `--files`, `--files-from` and `--stdin`, in both the plain and the
`--name-status` form, go through these steps **in this order**, in `check`,
`explain` and the preview alike, before any matching. Every error stops the run
with exit 2, names the line and, where there is one, gives the spelling that
would work.

1. **Lines.** Empty and whitespace-only lines are ignored (before any other
   test, so a line of spaces and a TAB is ignored too), and a trailing CR is
   removed, so CRLF input works. In `--files`, which is comma-separated, an item
   that begins or ends with a blank is an error showing the trimmed spelling
   (`--files "a.go, b.go"`); a real name with an edge blank goes through
   `--files-from`. A path containing a comma cannot be passed with `--files`.
2. **Format.** Without `--name-status`, a TAB is an error saying to pass
   `--name-status`; with it, the line must be a status line (below). A path
   (or a path field) that begins with `"` is git's quoted form and is an error
   saying to use git mode or `git -c core.quotePath=false`; no supplied path is
   unquoted.
3. **Repair**, the only two, in this order: on a Windows build every `\` becomes
   `/`, because there `\` is only ever a separator and a user types `src\a.go`;
   then a leading `./` is removed, repeatedly (`./src/a.go`, `././src/a.go`,
   and on Windows `.\src\a.go` are `src/a.go`), because `find .`, shell
   completion and editors print it. Both are what v2 did, and neither can make
   two different files look like one. Off Windows, `\` is a legal file-name
   character and is left alone.
4. **Structure**, for every path including `D` paths and rename sources, since
   git prints none of these forms for any path:

   | Supplied path | Error |
   | --- | --- |
   | empty, or absolute: a leading `/` (which covers a repaired UNC path), and on a Windows build a drive prefix, including drive-relative `C:x` | paths are relative to `--cwd`; the message shows the relative spelling when the path is under `--cwd` |
   | a `.` or `..` segment after repair (`src/../a.go`, `../outside.ts`) | not resolved for the user; the message shows the cleaned path when it stays inside `--cwd` |
   | an empty segment or a trailing `/` (`src//a.go`, `src/`) | names a file, with single slashes |

   Off Windows, a first segment like `Q:` is a legal name and is not structural.
5. **Consistency.** A path may appear on several lines only if the lines are
   identical after repair; otherwise (`D x` and `A x`, a rename destination also
   listed alone, `./x` and `x` with different statuses) the run fails naming the
   path, because no order of precedence is right. A rename whose old and new
   paths are the same after repair (`R100 x x`, `R100 ./x x`) is an error: it
   would make one path both removed and touched. Git never emits either.
6. **Typos.** A path that is added, modified, renamed to, or listed plain, that
   is **not clean** ([`04-grammar.md`](04-grammar.md), Matching) **and is not on
   disk**, is an error with the likely spelling: `/` for `\` off Windows, the
   trimmed form for an edge blank. It cannot name a real file there, and it would
   match nothing in silence. A non-clean path that **is** on disk is a real file
   (a tracked `Q: and A.md`, `a\b.txt`, a name ending in a space) and passes this
   step; it is checked only where a rule matches it. Removed paths are exempt.
7. **Presence** (`--name-status` only): the presence check above.
8. **Plain sources not on disk** are dropped (fact 3 below).

A path that passes these steps and that a rule's `match` selects as a source must
then be a **clean path**, or the run stops naming it. A path that no rule matches
is never evaluated, so an on-disk unusual name fails only runs where a rule would
match that file ([`06-cutover.md`](06-cutover.md)). A path that is only
**removed** (a `D` path, a rename source) is a state key and is never matched, so
it is exempt: the change that renames a bad file name away must be able to pass.

Git mode gets none of steps 1 to 6: git prints exact repository paths with `-z`,
and a path Kyn rewrote would be a path it may match differently than git does.
Reports and `changedFiles` show the repaired path.

**Exit codes.** Errors in input the user supplied are exit 2. Errors in what git
printed are exit 3: a path missing from the tree, and a matched source that is
not clean. A resolved related path that is not clean is rule 11, exit 2, in every
mode, since it follows from the policy rather than from the input.

The `git ls-files` recipe ([`04-grammar.md`](04-grammar.md)) feeds plain paths.
Plain paths cannot carry a tab or newline, and `git -c core.quotePath=false`
fixes non-ASCII names but still quotes a name containing `"` or `\`; those lines
are rejected by step 2, not skipped. Git mode does not have these limits (`-z`).
v2 reads `-z` in git mode since PR #52 (OS16), and v3 keeps it
([`06-cutover.md`](06-cutover.md)).

### What plain-path modes lose

Plain paths carry no removal information and no statuses, so a policy tried with
`--files` can pass locally and fail in git-mode CI. The differences are not a
list to memorize: the table below follows from three facts about a plain-path
line, and a difference that does not follow from them is a bug in this section.

1. The listed paths are the whole change set, and every one is `modified`.
2. Nothing is `removed`: a path that is not on disk is `missing`.
3. A listed source that is not on disk is dropped. This one is a decision, not a
   consequence: a deleted source and a mistyped path look the same in a plain
   list, and evaluating a typo would fail every run. It is limited to sources;
   dropping is never applied to a related path (see below).

| # | Difference | Git mode | `--files`, or plain `--files-from` |
| --- | --- | --- | --- |
| 1 | A related file deleted by the change and **not listed** | state `removed`: `skipIf: missing` applies, `expect: untouched` fails | state `missing`: `skipIf: missing` **skips**, `expect: untouched` **passes** |
| 2 | A related file deleted by the change and **listed** (what `git diff --name-only` prints) | `removed`, not touched: `expect: touched` **fails**, `untouched` fails | `missing` and **touched**: `expect: touched` **passes**, `untouched` fails "was touched"; `skipIf: missing` skips |
| 3 | Source statuses | `added`, `modified`, `renamed` | all `modified`, so `changeType: [added]` never matches |
| 4 | A listed **source** that is not on disk | `D`, or the old name of a rename: no instance. `A`, `M` or a rename destination that is absent is an error (above) | dropped, whatever it was, because a deleted source and a typo look the same; **no instance, so no resolve-time check, runs for it** (the same config can be fine in plain mode and stop a git-mode run under rules 9 to 11) |

Row 2 reopens the delete-to-silence hole for a policy run on `--name-only`
output: deleting the test makes `expect: touched` pass. Feed the `--name-status`
form to close it. On a clean checkout `skipIf: exists` and `expect: absent`
behave the same in both; a deleted file restored to the tree is `removed` in git
mode and `exists` in a plain list. The tutorial must say so where `--files` is introduced.
Inferring deletion from "listed but not on disk" for a related path was
considered and rejected: it would turn typos into deletions. Fact 3 applies to
sources only, and the recipe in [`04-grammar.md`](04-grammar.md) relies on it.

## 7. `changeType`

`changeType` reads the statuses of the matched **source** files; it says nothing
about the related file. A rule with `changeType: [added]` applies to an instance
if **any** of its sources was added. Instances it excludes are reported as
`skipped`, not dropped, so a rule that never applies is visible.

`changeType` is meaningful in the first two input modes. In plain-path modes
every source is `modified` (§6, row 3). It filters instances after the resolve-time
checks have run, so a rule whose `changeType` excludes an instance still reports a
broken `related` ([`04-grammar.md`](04-grammar.md), rules 9 to 11).

Deleted source files never create instances: a removed source has no
working-tree path to match or resolve from. "Delete the handler, delete its
test" is therefore not expressible in v3.0. A source that the change adds or
modifies but that is absent from the working tree never creates an instance
either: in git mode and `--name-status` mode it is the "check out head" error
(§6, exit 3 and 2), raised before resolution, and in plain-path mode it is
dropped (§6, row 4).

## 8. Severity and exit code

Unchanged: a run fails (exit 1) when a failing result's severity is at or above
`--fail-on`, which defaults to `error`.

`expect: none` rules must be `severity: info`. Measured (OS14): a v2
informational rule with `severity: error` reports `errors: 1` beside
`failed: 0` and `ok: true`, so a rule that cannot fail inflates the error
count.

`--fail-on-empty` fails the run (exit 1) when no rule produced any instance,
skipped or not. It applies to `--dry-run-resolve` too, which today exits 0 with
zero matches because preview returns before the check. `explain` takes no
`--fail-on-empty` and never exits 1 for a result. It is a global guard: it
cannot see one misspelled rule while another matches, which is what the per-rule
counts in [`03-instances-and-reports.md`](03-instances-and-reports.md) §9 are for.

## 9. Generated messages

`message` is optional. The generated text is a versioned, fixture-tested
contract containing only the rule ID and the resolved related path. It never
contains a config path or an absolute path, which would leak the CI checkout
root into review comments. The exact strings, by `reason`:

| `reason` | Generated message |
| --- | --- |
| `removed` | `<ruleId>: <related> was removed by this change` |
| `missing` | `<ruleId>: <related> does not exist` |
| `not_touched` | `<ruleId>: <related> was not touched` |
| `touched` | `<ruleId>: <related> was touched` |
| `exists` | `<ruleId>: <related> exists but must not` |

An authored `message` replaces this text in the `message` field; the `reason` code
and the reason text stay beside it.

There is no generated message for `pass`, `skipped` or `info`; those results
carry `message` only as §5 says.
