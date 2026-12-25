# v3 design notes

Status: final design, implemented; the CLI reads this format. This
file is the condensed record behind the specs. The long form (decision log D1 to
D80, the first nine independent reviews recorded verbatim, 17 measurement
scripts, a 172-scenario simulator) is in the git history of PR #50
(`design/v3-config`, last full commit `3918223`).

## Measured v2 behavior (OS)

Observed on the shipped binary. The specs cite these ids.

| Id | Finding | Where addressed |
| --- | --- | --- |
| OS1, OS2 | Assertions read two orthogonal axes: exists-on-disk and in-the-change-set | `02` §1, §4 |
| OS3, OS8 | Deleting or renaming away the related file is invisible, so a rule is silenced by the change that should trip it | `02` §2, §3 |
| OS4, OS11 | `stripSuffixes` decides grouping; the shipped `api` preset contradicts itself | `04` captures, `03` §1 |
| OS5 | The common form matches its own related file, hidden by OS3 | `04` related-shaped paths |
| OS6, OS10 | Non-`source` groups are inert; `description` is parsed and never read | removed, or made functional (`why`) |
| OS7 | Error selection was non-deterministic; **fixed in v2** (PR #51), determinism guard kept | `06`, `07` |
| OS9 | Result count is rules × instances | `03` §1 |
| OS12 | A report can print `PASS` above `Rules failed: 1` | `03` §6 |
| OS13 | The instance key over-partitions when `related` ignores the file name | `03` §1 |
| OS14 | Informational rules affect severity counters | `02` §5, §8 |
| OS15 | YAML anchors work through the strict loader | `04` sharing globs |
| OS16 | Non-ASCII filenames never matched any rule (git quoting); **fixed in v2** (PR #52, `-z`) | `02` §6, `06` |

## Decisions that shape the specs

- **Rule-centric.** `rules:` is a mapping keyed by ID (D3). No `patterns`, no
  `use`; rules repeat their `match`, and YAML anchors cover sharing (D28).
- **`match` binds variables.** `{name}` within a segment, `{**name}` across
  segments, `{dir}` built in. `stripSuffixes`, `{base}`, `{ext}`, `{file}` are
  gone (D27). `expect` is required (D36).
- **Instance key = the variables `related` uses** (D17), so a constant related
  path gives one failure, not one per source; this makes OS11 impossible and fixes
  OS13. Names are the values joined by `/`; `.` at the root; `(all)` for none
  (D31, D44).
- **Three related states: `exists`, `removed`, `missing`** (D23). A removal never
  causes a skip (D40); `untouched` fails on a removed file (D43). Deletion data
  comes from git output Kyn already runs (D5).
- **Input.** `--files-from` accepts `git diff --name-status -M` lines (D24); git
  mode reads paths with quoting disabled (D48).
- **Reports.** `ruleId` + `instanceName`; skips are visible (D32, D46); headlines
  `FAIL` / `NON-BLOCKING` / `PASS` (D18). Messages are a fixture-tested contract
  (D7).
- **One `related` per rule** (D15). Atomic multi-path rules, a glob-valued
  `related`, and forbidding edits with no related path are out; the grammar's
  limits list is the honest accounting (D33, D47).
- **Own glob dialect, narrow and loud** (D51). It is not doublestar. Anything
  outside the table is rejected at load by name rather than silently narrowing.
  Matching is on Unicode code points, no normalization (D61).
- **Binding is total by rejection** (D66, D75): longest captures win, first capture
  first; a capture between two `**` is rejected, so no tie exists.
- **The change record decides `removed`** (review: Codex, after review 9): a
  path the diff deletes or renames away is `removed` whatever the working tree
  holds, so a stale checkout cannot hide a deletion; `skipIf` reads the same
  state.
- **CI feeds status lines.** `--stdin` is `--files-from -`; enforcement examples
  use `git diff --name-status -M`; plain paths are for local trials. Git mode
  reads `git diff --name-status -z -M` (lossless); `T` counts as `modified`.
- **Results carry a stable `reason`** beside the authored message; the preview
  prints a count per rule, zeros included, and `--fail-on-empty` applies to it.
- **Resolve-time rules 9 to 11 run before `changeType` and `skipIf`** (D55), and
  each stops the whole run.
- **Rule 7 is general** (D62, D68): enumerate the four reachable (state, touched)
  pairs, reject a rule that can never pass or never fail. Layer 1 conformance was
  70 cells (90 less 20); after round 2 it covers every accepted combination, 95
  git-mode cells.
- **Plain-path modes follow three facts** (D60, D67): the list is the whole change
  set, all `modified`; nothing is `removed`; a listed source not on disk is dropped.
- **One clean-path predicate** (D69, D72): blank = White_Space or Cc (Cf is not
  blank, so format characters are legal in names; a pasted zero-width space in a
  glob silently never matches, a stated limit); applied to globs, `related`, input paths and resolved paths. Input
  cleaning is a stated compatibility break (D64); a bad changed path aborts the
  run only where a rule would match it or a related path resolves to it (D74,
  narrowed by review 10), except removed paths and rename sources (D77), and
  except a supplied path that is not clean and not on disk, which round 2 made a
  typo error whether or not a rule matches.
- **Input format is declared** (review 10, replacing D71 and D76): `--name-status`
  says a stream is status lines; without it every line is a path and a TAB line is
  an error. No sniffing, no status-token list. The report records `inputMode`.
- **Git mode requires the head to be checked out**: `--head` must resolve to the
  checked-out commit, an added or modified path absent from the tree is an
  error, and git is read with `--relative -z`.

## Review history

| Review | Verdict | Main finding |
| --- | --- | --- |
| 1, 2, 3 | advance, with conditions | decisions had not reached every doc; three related states; skips invisible |
| 4 | not approvable until 5 P1s closed | capture grammar under-specified; `skipIf: exists` contradicted its prose |
| 5 | not implementable from the text (7 P1) | binding undefined, silent glob narrowing, capture binding `..` escaped `--cwd` |
| 6 | 2 P1, 9 P2 | binding not total; plain-path differences wrong a third time |
| 7 | 1 P1, 4 P2 | plain-path row contradicted its derivation; loose line grammar |
| 8 | no P0/P1, 2 P2 | status line with spaces read as a path; zero-width chars not blank |
| 9 | no P0/P1, 1 P2 | two-letter git status codes still read as paths; fix-PR blocked by abort |
| 10 (whole design) | no P0/P1, 11 P2 | added related file still machine-dependent; subdirectory `--cwd` silent pass; format sniffing; rule 7 text rejected `none`; report fields dropped; cutover inventory incomplete |

Decisions closed after review 10 (maintainer, 2026-11-19): drop the Cf and
Unicode-15.0-pin rule (blank is White_Space or Cc); keep list-valued `expect`;
keep rule 7 as pair enumeration; presets are lenient with `api` as two focused
rules; the release is a hard cutover with a loud unsupported-version error and
release notes, no compatibility window. (The report field names were then
provisional; they were frozen after the round-2 reviews, below.)

Recurring failure mode: "exactly N" or "complete" claims, and fixes that opened
new gaps. The last fixes (D76 to D80) were not independently re-reviewed or
mutation-tested.

Decisions from the ergonomics review (2026-12-11), which ran the design against
ported e2e projects and about thirty real-repository scenarios on a throwaway
simulator built over the matcher prototype (then `internal/globv3`). Not
independently re-reviewed.

- **Related-shaped paths are not sources**, replacing rule 10. The natural rule
  (`**/{name}.go` with `{dir}/{name}_test.go`) exited 2 on the first matching
  change in every ecosystem tried, and the grammar's claim that it failed only
  when a test file changed was wrong: it failed on any source change. The shape
  is a property of the path and the rule alone, over-approximates on purpose,
  and makes a self-matching related path impossible rather than an error. Rule
  number 10 is left unused.
- **`expect: absent`, not `expect: missing`.** `skipIf: missing` tests one state
  and `expect: missing` tested two under the same word. `skipIf` values stay
  state names.
- **Two input repairs kept** for user-supplied paths: leading `./`, and `\` on
  Windows. Measured: v2 accepts both. Narrows the D64 break; trimming and `..`
  cleaning stay rejected, and git-mode paths are never repaired.
- **Brackets.** `related` may contain `[` and `]`; globs still reject them, with
  a message that gives the `?` and `**` ways to reach a bracketed directory.
  A `related` identical to a `match` glob is rejected with a message naming the
  forbid-edits limit (round 2 widened this to every glob that can only select
  related-shaped paths).

Decisions from a second independent review of `cd160e7` (2026-12-11, external;
every claim re-verified against the specs and the prototype before being taken).

- **Head identity.** Path presence could not prove the head was checked out: a
  stale tree that holds every changed path but lacks an unchanged related file
  skipped under `skipIf: missing`. Git mode now compares `--head` with `HEAD`. A
  status stream cannot be tied to a tree, and a matching commit is not a
  pristine tree; both are stated.
- **One CI recipe.** The cutover table omitted `--name-status` and conformance
  criterion 6 expected a format error from a valid plain stream. The recipe now
  lives in `02` §6 with `pipefail`, and each half of the pipeline is switched
  alone in the acceptance test.
- **Supplied paths are checked before matching.** The clean-path check ran only
  on matched sources, and an unclean path matches nothing, so a bad typed path
  vanished instead of failing. Forms git never prints are now fatal up front;
  unusual real names keep the matched-only policy.
- **Smaller.** A literal `//` in `related` is rejected instead of collapsed; the
  rule 9 message carries both globs and both bindings; an absent added source is
  an error and never an instance (two passages disagreed); two prototype tests
  that asserted nothing now assert.

Raised by that review and left for the maintainer then: the `api` preset
matching fewer files than v2's, and `explain` losing `--fail-on-empty` without
the cutover inventory listing it. Both were resolved in round 2 (below): the
preset keeps v2's coverage, and the removal is inventoried.

## Round 2: three independent reviews of `b04d37a` (2026-12-11)

Three reviewers worked from the same brief, each predicting before testing,
labelling evidence as executed, derived or unverified, and reading this file
last. None found a P0. Two rated the related-shape set-aside and the `api`
preset P1; one rated the Figma recipe port and Windows absolute paths P1. Every
claim taken was re-verified against the prototype or the v2 binary. Decisions
(maintainer, 2026-12-11), which make the design final:

- **Related shape: precise and loud.** Repeated template variables must agree
  (`src/{n}-{n}.ts` no longer sets aside `src/a-b.ts`). Rule 3 rejects a match
  glob every path of which is related-shaped, which catches the reverse rule
  (`**/{n}_test.go` to `{dir}/{n}.go`) and every spelling of a self-reference, not
  only the identical one. New field `excludeRelated: false` for reverse rules,
  with rule 10 revived for that case only. Every report lists set-aside paths
  (`setAside`), because a production file can have the related shape
  (`ABTest.kt` under `{name}Test.kt`).
- **`api` preset: four rules**, keeping every file v2's `*handler.go` and
  `*service.go` matched (`handler.go`, `userhandler.go`), so the cutover narrows
  nothing. The compatibility table in `06` now compares source sets first.
- **`skipIf: absent`**, allowed only with `expect: none`, so a flag can mean "the
  file is there now" after a deletion without letting any assertion be
  silenced. The frontend recipe and `angular-storybook` port use it.
- **Report field names frozen**, with contracts for every output surface in `03`
  §8, one example scenario, `ok` defined as exit 0, `summary.empty` always
  present, `message` only on `fail` and `info`, `explain` as an envelope whose
  results are the `check` results plus `why` and `trace`, and the complete v2-to-v3 key
  table in `06`.
- **Supplied paths**: on a Windows build a drive or UNC path is absolute; a path
  that is not clean and not on disk is a typo error with the likely spelling
  (closing the silent fall-through of `src\a.go` off Windows and padded lines,
  which v2 accepted); a leading `"` is always rejected; duplicates are compared
  after repair; `R100 x x` is rejected; `\` is repaired before `./` is stripped.
  Presence and `exists` use `lstat`.
- **Exit codes**: a non-clean matched source is exit 3 from git and 2 when
  supplied; rules 9 to 11 are 2.
- **Reasons** are chosen among the failed assertions (`untouched` on a listed
  missing path reports `touched`, not `missing`).
- **Matcher**: repeated alternatives and `{**x}` before `**` are rejected; the
  production matcher must not enumerate parses; the reference is an oracle only
  on bounded inputs. Template parsing no longer panics on invalid UTF-8.
- **Conformance**: hand-written expectations checked in before implementation;
  gates in build order (matcher, loader, grouping); the full truth table (36
  combinations, 19 accepted, 95 git cells, 76 plain cells); fixed layer 2 rows;
  the CI test reads the recipe from `02` itself; channel smoke tests moved to
  the release checklist; a mutation check.
- **Stated limits added**: following a renamed source, deletion-triggered rules,
  production files with the related shape, the base ref being the caller's
  choice, sparse checkouts and the presence check.

One review's rule 7 finding (that `skipIf: missing` with `[untouched, absent]`
was a missing plain-mode vacuity) was wrong: `untouched` is false on `removed`,
so the combination is rejected outright, as the other two reviews' tables show.

## Text report wording (2026-12-25)

The usability trials showed two lines being misread before anything was
released, so the text form of `check` and `explain` changed. `Rules: 2
evaluated` in a one-rule config counted instances; the counts line is now
labelled `Instances:`. `Status: skipped (error)` read as a failure; the
parenthesis is the rule's severity and now says so, `(severity: error)`. JSON,
SARIF, RDJSON and Checkstyle, key names included, are unchanged (`03` §8).

## Open items

1. OS7 and OS16 are fixed in v2 (PRs #51 and #52). OS11 (`api` preset) and OS12
   (`PASS` above a failure count) remain in v2 and are resolved by the cutover.
2. A glob-valued `related` is deferred (D47).
3. (Done, Plan 7.) `docs/site/getting-started.md` teaches v3, and the e2e docs
   test runs it.
4. (Done, Plan 7.) The JSON Schema (D20) is `docs/site/schema/v3.json`, tested
   against the loader.
5. (Run, Plan 7; one point open.) The set-aside measurement in `07` covered
   9,070 commits of six repositories and found no production file set aside, so
   the shape stays; the results are in `docs/site/releases/v0.2.0.md`. Not
   decided: whether okhttp, which keeps its tests in a separate tree, satisfies
   "a Kotlin or Java project with tests beside sources".
6. (Decided, maintainer, 2026-12-25.) A `related` variable used more than once
   is the only variable in every segment that contains it (`04` rule 3). Without
   the limit, the related shape of `{dir}/{a}-{b}-{c}-{b}-{a}.ts` took 10 s on
   one supplied path with a 1,000-character name.
7. (Decided, maintainer, 2026-12-25.) Deletion-triggered rules are the next design
   work after `v0.2.0`, as an opt-in: under `expect: touched` a removed related file
   never counts as touched, so triggering on removals by default would fail a change
   that deletes a source with its test. Unsettled: how a rule avoids firing when a
   whole module is removed. Per-change waivers wait for a user who needs one. Both
   came out of the usability trials
   (`docs/superpowers/specs/2026-12-25-v3-usability-trials-design.md`).
