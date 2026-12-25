# Conformance suite

Status: final. Current state only; history is in [`notes.md`](notes.md).

The suite that proves an implementation matches
[`02-semantics.md`](02-semantics.md), [`03-instances-and-reports.md`](03-instances-and-reports.md)
and [`04-grammar.md`](04-grammar.md). There is no v2 side to compare against.

## Oracles

Every expected value comes from somewhere other than the implementation under
test:

- **Hand-written expectations, checked in first.** The layer 1 table below, the
  report goldens written from the `03` §8 contracts, the invalid-config corpus
  with its exact messages, and the layer 0 rows (glob, path, expected binding)
  are data, reviewed and merged before implementation code
  ([`06-cutover.md`](06-cutover.md), order of work, step 2). The implementation
  is made to match them; they are never recorded from its output, and a test's
  update flag may only be used after a reviewed change to a contract.
- **The enumerating reference matcher** (`internal/glob/reference_test.go`) is the
  definition of binding. It is an oracle for the production matcher only
  because the production matcher must use a different algorithm (one that does
  not enumerate every parse; [`06-cutover.md`](06-cutover.md)). Comparing the
  reference with itself proves nothing. Random differential runs use bounded
  inputs (at most 8 wildcard tokens per glob, paths of at most 64 code points)
  under a work budget; a run that exhausts the budget fails as inconclusive and
  is never read as "no match".
- **Mutation check.** The suite must fail when a known bug is planted in the
  production matcher: `?` matching one byte instead of one code point,
  choosing the first parse instead of the longest, and treating repeated
  template variables as independent in the shape. A suite that stays green under
  any of these is not accepted.

## First: determinism

OS7 measured v2 reporting three different errors across thirty identical runs.
It is fixed in v2 (PR #51, sorted iteration) and v3 reuses that code, so the
guard stays. The first test written runs the same input in fresh processes
repeatedly and requires byte-identical stdout, stderr and exit code, for valid
configs and for configs with several errors. It is the only criterion that can
fail intermittently, so nothing else is trustworthy until it passes.

## Harness

`e2e/e2e_test.go` already walks `e2e/projects/*`, runs the real binary and
compares rendered output and exit codes. The suite extends that harness; it does
not build a second one. Tests are table-driven and goldens sit beside the
existing ones.

The existing harness cannot run layer 1 as it stands: its projects are static
directories driven by `--files`, with no git. The extension is a helper that
builds a repository from a description (commits, deletions, renames, and a
checkout that lacks a file present on the head ref), so each cell is a row of
data. See [`06-cutover.md`](06-cutover.md).

Assert on rendered output. Two policies can normalize identically and still
print different text, and the text is what people and CI consume.
`--show-passes` is on, so a failure flipping to a pass or a skip shows up as a
changed line rather than a missing one.

## Observables

| Observable | Notes |
| --- | --- |
| `check` exit code | under each `--fail-on` value; `ok` equals "exit is 0" |
| `check` text | the rules for the text form in [`03`](03-instances-and-reports.md) §8: headline and its parenthesised variants, `Instance:` blocks with `Status:`, `Source:`, `Related:`, `Expected:`, `Reason:`, `Message:`, `Flags:`; the counts line; `Set aside:`, `Without instances:`, `Flags:`, `Input:`; the exact generated messages of `02` §9 |
| `check` JSON | every key of the `03` §8 examples, in order: `summary` (and what `evaluated`, `errors`, `warnings`, `empty` mean), `rulesWithoutInstances`, `setAside`, per result `message` present only on `fail` and `info`, `reason` only on `fail` and `skipped`; `--summary-only`; the empty run with and without `--fail-on-empty` |
| SARIF, RDJSON, Checkstyle | failures only; `(instance: …, <reason text>)` suffix; SARIF result properties and `relatedLocations`; `why` as rule `fullDescription`; level and severity mapping; the synthetic `kyn/fail-on-empty` diagnostic and its location rule |
| `explain` text and JSON | the envelope; each result equal to the `check` result plus `why` and `trace`; `ChangeType:`, `SkipIf:`, `Expect:` lines and clause strings; the state a `skipIf` saw; list-valued `expect`; a `changeType` skip; the removed `--fail-on-empty` and `--summary-only` flags (exit 2) |
| exit codes | 0, 1, 2 and 3 each reached: a bad git ref, a path missing from the tree, and a matched source with an edge blank in git mode (3); a bad config, a resolve-time error, and bad supplied input including the same edge-blank source supplied by `--files-from` (2) |
| `--dry-run-resolve` | JSON and text: per rule count (zeros included), instances, set-aside paths, `changedFiles`, `removedFiles`, `droppedFiles`; exit code with `--fail-on-empty` |
| ordering | `ruleId`, then `instanceName`; `setAside` by rule, then path |

## Gates

Each gate needs only what the gates before it built, so they run in this order.

### Gate A: the matcher (layer 0)

Run on the matcher in isolation. Each row is a glob (or a rule's globs and
template), a path, and the expected bindings, set-aside, rejection or no-match.

| Group | Cases |
| --- | --- |
| Binding | the longest-first rule: `{name}.{kind}.ts` on `user.profile.component.ts`; the same with a `**/` before it; a capture with `**` or `{**x}` on both sides is rejected; `TestBindingIsTotal` (random accepted globs, no two longest parses that bind differently); every row also checked against the reference. Counting capture length in bytes or code points cannot change a binding (every capture's candidates share an anchor), so it is not tested. |
| Captures | `{name}` within a segment; leading dot; dotted values; a value of `.` or `..`; a lazy `*` next to a greedy capture (`src/*-{n}.go`) |
| Characters | a non-ASCII literal; `?` against one multi-byte character; NFD input against an NFC glob does not match; `*` and `?` match a leading dot; a literal U+200B in a glob matches only a path with U+200B there; U+200B inside `{}` is an invalid capture name |
| `{**name}` | zero segments; one; many; trailing form needs one or more; a file at the root |
| Alternation | `{ts,html}` is not captured; `{ts}` is a capture; order of alternatives never changes a binding; `{a,a}` is rejected |
| `**` | `src/**` does not match the file `src`; `**/x` matches `x`; a bare `**` matches every path |
| Several globs | agreeing bindings **bind, asserted on the value**; disagreeing bindings are an error whose message is asserted whole (the path, both globs and both bindings, in authored glob order), checked with the list in both orders; the same name as `{x}` and `{**x}` is an error in either order; reordering the list changes no binding |
| Exclude | a path that binds without the exclude (positive control) and does not bind with it |
| Related shape | one case per row of the shape table in [`04-grammar.md`](04-grammar.md): the natural TS and Go rules with no `exclude`; a per-package changelog (`packages/ui/CHANGELOG.md` set aside, `packages/ui/docs/CHANGELOG.md` a source); `**` with a constant `CHANGELOG.md`; a mirrored tree with no overlap; a bracketed literal segment; `src/{n}.ts` with `src/{n}-{n}.ts` sets aside `src/a-a.ts` and binds `src/a-b.ts`; `_test.go` and `.spec.ts` (empty stems) are sources. Property test over random accepted rules: every resolved related path is related-shaped. A related-shaped path is still a source of another rule. With `excludeRelated: false` nothing is set aside |
| Coverage (rule 3) | rejected: `**/{n}_test.go` with `{dir}/{n}.go`; `**/{n}.spec.ts` with `{dir}/{n}.ts`; `db/{name}.sql` with `{dir}/{name}.sql` and with `db/{name}.sql`; `{**p}/{n}.go` with `{p}/{n}.go`; the arm `src/{n}.ts` of `["src/{n}.ts", "lib/{n}.ts"]` with `src/{n}.ts` (message names that glob); with `excludeRelated: false`, `**/{n}.go` with `{dir}/{n}.go`. Accepted: `**/{n}_test.go` with `{dir}/{n}.go` and `excludeRelated: false`; `src/*.ts` with `{dir}/x.ts` (only some paths shaped) |
| Invalid globs | one case per load-time glob error in [`04-grammar.md`](04-grammar.md): unclosed or unmatched brace, nested braces, `[`, `\`, wildcard, empty or repeated alternative, partial-segment `**` or `{**x}`, `{**x}` before `**`, `.`/`..`/empty segment, `{..,a}` and `{.,a}`, leading or trailing `/`, a `/` inside `{}`, whitespace inside `{}` (`{ts, html}`), edge whitespace, a control character or BOM, invalid name, `dir`, duplicate capture, a capture touching another capture, `*`, `?` or an alternation, capture in exclude, two `{**x}`, exclude identical to a match |
| Invalid templates | invalid UTF-8 (an error, never a panic, including a YAML `!!binary` scalar), empty, an empty segment (`tests//{name}.spec.ts`, `docs//API.md`, `{dir}//{dir}/{name}.x`), a wildcard (`*`, `?`; `[` and `]` are legal), `\`, `.` or `..`, absolute, trailing `/`, unknown variable (with the v2-variable message for `{name}`, `{base}`, `{ext}`, `{file}`), `{ name }` (reported as whitespace inside `{}`), adjacent variables, two variables that can contain `/`, `{dir}` or `{**x}` in part of a segment, a template made only of those, unused capture, a repeated variable beside another variable in a segment (`{a}-{b}-{a}`) |
| Resolution | one-pass substitution (a value of `{dir}` stays literal); empty segments dropped; a resolved path that is empty, has a `.`/`..` segment, a `\` or a drive prefix is an error |
| Work | the production matcher binds a 4,096-code-point path against the worst accepted globs (`*a*a*a*a*a*a*a*b`, `{n}-*-*-*-*-*-*-*-*.go`, many `**/`) within 100 ms, matching and near-miss |

### Gate B: the loader

| Group | Cases |
| --- | --- |
| Document | `version` as the string `"3"`, a float, `2` or absent; a real v2 file (list-valued `rules`) gets the version message, not a shape error; `rules` absent, `null`, `{}`, a list or a scalar; an unknown top-level key; a bad rule ID; YAML anchors (OS15) |
| Rules 1 to 8 | one invalid config per rule with its exact message; `relatd:` is reported as an unknown field, not a missing `related`; duplicate IDs; a related-less rule with a capture; a list-valued `related`; `expect: missing` names `absent`; `skipIf: absent` on an asserting rule and `skipIf: removed` give the "a removal never skips an assertion" message; `excludeRelated` without `related`; the full rule 7 table below |

### Gate C: grouping and resolve time

| Group | Cases |
| --- | --- |
| Instance names | one case per row of [`03-instances-and-reports.md`](03-instances-and-reports.md) §2, including a root file next to a directory literally named `(root)` and a `{name}` capture of `.` |
| Rules 9 to 11 | each fires, stops the whole run with exit 2, and also fires where `changeType` or `skipIf` would skip the instance; rule 10 with `excludeRelated: false` and a rule whose match lists overlap its template; a set-aside path never reaches rule 9 |

## Reference algorithm

The specification of what layer 1 expects, written independently of the
implementation. (A throwaway simulator that modelled matching existed at commit
`3918223`; it predates the `removed` and working-tree rules and is not the oracle.)

1. **Parses.** A glob compiles to segments: literal text, `*`, `?`, `{a,b}`, a
   capture, `**`, `{**name}`. A path matches by enumerating **every** way the
   segments cover its code points; each way is a parse.
2. **Binding.** Among a path's parses, keep those whose capture values are
   longest comparing the first capture first, then the second. Totality follows
   from the load-time rejection of a capture between two `**`. Several globs must
   agree on the binding of a path (rule 9).
3. **Set aside.** With `excludeRelated: true`, a path that has the shape of the
   rule's `related` (repeated variables equal) is not a source; exclude removes
   paths too. Both happen before matching, so neither path reaches the clean
   check on a matched source (exit 3 from git, 2 when supplied), which in turn
   comes before step 2's rule 9 comparison.
4. **State.** `removed` if the change record deleted or renamed away the path;
   else `exists` if a directory entry is there (`lstat`); else `missing`.
   `touched` is membership in the change set (added, modified, rename
   destination).
5. **Instance.** Group source files by the values of exactly the variables
   `related` uses; resolve `related` in one pass; apply rules 10 and 11.
6. **Evaluate.** `changeType` first, then `skipIf` over the state, then each
   `expect` over (state, touched), AND-combined; the reason is chosen among the
   **failed** assertions by the `02` §5 table and order.

## Layer 1: semantics, exhaustive

The independent truth table, git mode. Columns are the four reachable
(state, touched) pairs: present and touched, present and untouched, removed,
missing and untouched. `P` pass, `F` fail, `I` info, `-` skipped; "reject" means
the combination fails to load (rule 7, or rule 6 for `skipIf: absent`).

| `expect` | no `skipIf` | `skipIf: missing` | `skipIf: exists` | `skipIf: absent` |
| --- | --- | --- | --- | --- |
| `touched` | PFFF | PFF- | reject | reject |
| `untouched` | FPFP | FPF- | --FP | reject |
| `exists` | PPFF | PPF- | reject | reject |
| `absent` | FFPP | FFP- | reject | reject |
| `none` | IIII | III- | --II | II-- |
| `[exists, touched]` | PFFF | PFF- | reject | reject |
| `[absent, touched]` | reject | reject | reject | reject |
| `[exists, untouched]` | FPFF | FPF- | reject | reject |
| `[absent, untouched]` | FFFP | reject | --FP | reject |

That is 36 (`skipIf`, `expect`) combinations, every `expect` value set that
passes rule 5, of which **19 are accepted**. Each accepted combination runs
against five related-path rows (present and touched, present and untouched,
removed by delete, removed by rename, missing and untouched): **95 cells**, each
asserted on `explain` JSON, `check` JSON and the exit code, with the reason the
`02` §5 table gives. The 17 rejected combinations are the rule 7 table of gate
B, asserted on the exact message (rule 7, or rule 6 for the eight `skipIf: absent` rows).

The related-path rows are the reachable combinations of git mode from
[`02-semantics.md`](02-semantics.md) §4. `missing`+touched is unreachable there:
the fixtures for it are the **error** cases (below), and the plain-path table
covers the one place it exists.

**Plain-path table.** The 19 accepted combinations against the four plain pairs
(present and touched, present and untouched, missing and touched, missing and
untouched): 76 cells, expected values derived from the three facts of `02` §6,
including `untouched` on a listed missing path failing with reason `touched`.

Required assertions, stated positively so the suite fails if the behavior is
absent:

- `removed` rows **apply** under `skipIf: missing` and `skipIf: exists`, and
  **fail** under `skipIf: missing` with `expect: touched`. Reopening the
  delete-to-silence hole (OS3, OS8) must turn the suite red.
- `skipIf: missing` skips only `missing`; `skipIf: exists` skips only `exists`;
  `skipIf: absent` skips `missing` and `removed`.
- `expect: untouched` **fails** on both `removed` rows.
- every **applied** `expect: none` cell reports `info`, never fails, and adds its
  flags; a skipped `none` cell is `skipped` and adds none. Flags are also added
  when a non-`none` rule fails or passes, and never when it is skipped.
- the reason is chosen among the failed assertions, in the `02` §5 order.

Plus the related-less informational rule, which has no related-path dimension.

Fixtures outside the matrix, each its own test:

- **Head identity.** Git mode with `--head` naming a commit other than the
  checked-out one exits 3 naming both commits. The fixture that must exist is
  the three-commit one (oldest: handler; base: adds its test; head: modifies the
  handler), run from the oldest checkout: every changed path is present there,
  so only the commit comparison can catch it, and without it `skipIf: missing`
  skips. The same diff from the head checkout fails the rule. A detached
  checkout of the head commit passes identity.
- **Removal with the file still present.** On the head commit, a deleted related
  file restored to the tree (untracked) is `removed`; and the same deletion as a
  `--name-status` stream, evaluated against a tree that has the file and one
  that does not, gives identical results for every `expect` value and every
  `skipIf` value.
- **Addition absent from the tree.** A `--name-status` stream adding a file,
  evaluated from a tree that lacks it, exits 2 with the "check out head" error
  naming the path, for a source and for a related file; git mode reaches the
  same message (exit 3) when the path was removed from the tree after checkout.
  No instance is created in either case. A stream none of whose paths exist
  under `--cwd` gets the "check --cwd" message.
- **Presence and symlinks.** A changed tracked symlink whose target does not
  exist is present, and as a related path is `exists`.
- **Subdirectory `--cwd`.** A monorepo with the config in `svc/`: git mode with
  `--relative` matches; a rename across the `svc/` boundary arrives as `A` or
  `D`.
- **Source rename.** `R100 old_handler.go new_handler.go` with the old test left
  in place: under `skipIf: missing` the instance resolves `new_handler_test.go`
  and is skipped; without it, it fails `does not exist`.

## Layer 2: shape and projection

Applied across every output surface: `check` text, JSON, SARIF, RDJSON,
Checkstyle; `explain` text and JSON; the preview in JSON and text: nine
renderings in all.

The rows are fixed, not sampled at random:

| Row | What it pins |
| --- | --- |
| each of the six headline conditions of `03` §6 | headline, `ok`, exit |
| a failure from a deletion, with a custom message and `why` | the §8 examples |
| a skip, a pass, an info result with flags, a related-less info result | which keys and lines appear |
| a set-aside path and a rule without instances | `setAside`, `rulesWithoutInstances` and their text lines |
| an instance with several sources, and a `changeType` mixed within one instance | source lists, `changeType` trace |
| each input mode: git; `--name-status` with a rename; plain `--files-from`; `--files` | `inputMode`, `removalInfo`, `Input:` line |
| severity `info`/`warn`/`error` × `--fail-on` `error`/`warn` | counts and headline |
| the empty run with `--fail-on-empty` | the synthetic diagnostic in each machine format |

Input mode is where the plain-path loss in [`02-semantics.md`](02-semantics.md)
§6 is pinned down, both halves: a deleted related file that is **not listed** is
skipped under `skipIf: missing` and passes `untouched`, where git mode fails
both; one that **is listed** passes `touched` and fails `untouched` with reason
`touched`, where git mode fails both. On a clean checkout `skipIf: exists` and
`expect: absent` behave the same in both.

**Supplied paths**, the steps of `02` §6 in order, each in `check`, `explain` and
the preview:

- Lines: whitespace-only lines (including one with a TAB) are ignored; CRLF is
  tolerated; a padded `--files` item is an error with the trimmed spelling.
- Format: without `--name-status` a TAB line is an error and `M foo.go` is an
  ordinary name; with it a plain line is an error; a leading `"` is an error in
  both. Status lines: an unknown status, including `C`, is an error naming the
  line; `U` says to resolve the merge; a rename score above 100 is rejected.
- Repair: a leading `./` (once and repeated) is removed in both forms and never
  in git mode; on a Windows build `\` becomes `/` before `./` is stripped
  (`.\src\a.go` is `src/a.go`).
- Structure: an absolute path, a `.`/`..` segment after repair, an empty segment
  or trailing `/`, and on a Windows build `C:\x\a.go`, `C:x` and a UNC path, each
  exit 2 when **no rule matches**, when mixed with a valid matching path, and on a
  `D` line and a rename source.
- Consistency: identical repeated lines are harmless; conflicting lines for one
  path, including `./x` and `x` with different statuses, are errors; `R100 x x`
  is an error.
- Typos: off Windows, `src\a.go` and ` src/a.go ` not on disk exit 2 with the
  corrected spelling, with and without a rule that would match; the same names
  **on disk** are accepted and are rejected only where a rule matches them (exit
  2 supplied, 3 from git); a deleted path or rename source with an edge blank is
  accepted.
- A non-ASCII filename matches its rule (OS16); a name with a space; a name
  containing a comma passed with `--files-from`.

The four plain-path differences in [`02-semantics.md`](02-semantics.md) §6 are
asserted as a table, including a plain-mode source that is not on disk creating
no instance while the same source in git mode is the "check out head" error
(exit 3), not an instance.

## Corpus

- the four rewritten presets and the documented recipes, each with the source
  sets of the compatibility table in [`06-cutover.md`](06-cutover.md) asserted
  before results (`handler.go`, `userhandler.go`, `order_handler.go`,
  `service.go`, `order_service.go` for `api`)
- one invalid config per validation rule in [`04-grammar.md`](04-grammar.md),
  asserted to be rejected with exit 2 and the expected message; rules 9 to 11
  as (config, change, expected message) triples

## Exit criteria

1. The determinism guard passes.
2. Gate A passes against the hand-written rows and the bounded reference, and
   the mutation check fails the suite for every planted bug.
3. Gates B and C pass.
4. Layer 1 passes: 95 git-mode cells, 76 plain-path cells, the positive
   assertions, and every fixture outside the matrix.
5. Layer 2 passes for every fixed row across the nine renderings.
6. Every invalid corpus config is rejected with the expected message.
7. **The CI recipe.** The test reads the `bash` block of
   [`02-semantics.md`](02-semantics.md) §6 from the file, so it runs exactly the
   recipe, in a repository with full history and a clean tree whose committed
   change modifies a handler and deletes its test. It asserts the producer's
   `M` and `D` lines first, then exit 1 and reason `removed`. Each half is then
   switched alone: the producer changed to `--name-only` fails with the
   declared-format error; the consumer changed to bare `--stdin` fails with the
   TAB error. `--name-only` into bare `--stdin` is a valid plain-path run with
   the deletion protection lost as `02` §6 row 2 says. A bad ref and a depth-1
   clone each make the step fail through `pipefail`. `--stdin` and
   `--files-from -` give byte-identical output. A name containing `"` is read
   correctly in git mode. A docs check finds every copy of the recipe in the
   repository and compares it byte for byte.
8. The empty-run and preview contracts of `03` §6, §8 and §9, including
   `--dry-run-resolve --fail-on-empty` exiting 1 on zero matches and an
   all-skipped run exiting 0 with the guard.
9. The goldens are the hand-written expectations of the Oracles section; the
   suite passes without regenerating them.

Release acceptance in [`06-cutover.md`](06-cutover.md) is a separate release
gate: it needs real container images and release channels, which the suite does
not.

## Before release: a measurement

Not a pass/fail criterion, but run once and recorded in the release notes: the
four presets and the natural Go, TS, Python and Kotlin/Java rules replayed over a
year of commits of a handful of public repositories (Go, Angular, a Kotlin or
Java project with tests beside sources, a pnpm monorepo, Next.js), counting the
set-aside paths that are not tests, rule 9 to 11 stops, and rules that never had
an instance. If set-aside production files turn out to be common, the related
shape is revisited before the release, not after.
