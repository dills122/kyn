# Kyn v3 engine: build-out roadmap

**Spec:** `docs/design/v3/` (merged in #50). The order follows
`06-cutover.md`, "Order of work"; the gates follow `07-conformance.md`.

The design spans six subsystems, so the build is split into seven plans. Each
plan produces working, tested code on its own. Plans 1 (matcher), 2 (contracts), 3 (policy loader), 4 (change collection), 5 (engine and renderers), 6 ([cutover](2026-12-25-v3-plan-6-cutover.md)) and 7 ([docs and release](2026-12-25-v3-plan-7-docs-release.md)) are written in detail, and all have landed. Each plan was written when its
predecessors landed, against the interfaces they actually shipped.

## Approach: build beside v2, cut over once

v2 stays on `main`, shippable, until the cutover plan. Each v3 subsystem lands
as a new package with its own tests and no CLI wiring. Plan 6 then does
everything at once: it wires the CLI to the new packages, deletes v1 and v2,
rewrites presets and e2e projects, and replaces the goldens. That is the one
reviewed contract event that `06-cutover.md` asks for. Nothing user-visible
changes before Plan 6.

| v3 package | Replaces at cutover | Owns |
| --- | --- | --- |
| `internal/glob` (renamed from `internal/globv3` in Plan 1) | `internal/matcher` | dialect, captures, binding, templates, related shape, path predicates |
| `internal/policy` | `internal/config` | document decode, normalized model (`03` §7), rules 1–8 |
| `internal/changeset` | `internal/changes` | git (`--relative -z`, removals, head identity, presence), `--name-status`, supplied-path steps 1–8 |
| `internal/engine` | `internal/family`, `internal/rules` | set aside, instances, rules 9–11, states, skipIf/expect, reasons, flags, summary, headline |
| `internal/render` | `internal/report` | the nine renderings of `03` §8 |
| `internal/conformance` (test-only data) | — | hand-written layer 1 table, rule 6/7 table, report goldens, headline variants, invalid corpus |

## Plans

| # | Plan | Depends on | Parallel with | Done when |
| --- | --- | --- | --- | --- |
| 1 | **Matcher** (`internal/glob`) | — | 2 | Gate A of `07` passes against the hand-written rows and the bounded reference; the mutation check is red for every planted bug; the work bound holds |
| 2 | **Contracts as data** (`internal/conformance`) | — | 1, 3, 4 | 95 git-mode and 76 plain-path cells, the nine `03` §8 renderings, the six empty/headline variants, and one invalid config per rule (with exact messages) are checked in and reviewed. No implementation yet |
| 3 | **Policy loader** (`internal/policy`) | 1 | 4 | Gate B passes: version read first, document root, rules 1–8, the 36-combination rule 6/7 table |
| 4 | **Change collection** (`internal/changeset`) | 1 (path helpers only) | 2, 3 | git, name-status and plain providers; steps 1–8 of `02` §6; head identity and presence (`lstat`); exit 2 vs 3 classification. Tested on repositories built by a fixture helper (the same helper Plan 6 needs) |
| 5 | **Engine and renderers** (`internal/engine`, `internal/render`) | 1, 2, 3, 4 | — | Gate C plus layer 1 (95 + 76 cells) pass in-process against Plan 2's table; the nine renderings match Plan 2's goldens byte for byte |
| 6 | **[Cutover](2026-12-25-v3-plan-6-cutover.md)** (written, landed) | 5 | — | CLI wired: `--name-status` added, `explain --fail-on-empty`/`--summary-only` removed, `config migrate` deleted. v1, v2 and the old packages deleted. Presets and e2e projects rewritten. Layer 2 rows and the fixtures outside the matrix run against the real binary. The CI-recipe test reads `02` §6 from disk. The docs check compares every recipe copy. Exit criteria 1–9 of `07` pass |
| 7 | **[Docs and release](2026-12-25-v3-plan-7-docs-release.md)** (written, landed) | 6 | — | Site docs, recipes and tutorial traps from `06`; changelog; release acceptance in `06`; the set-aside measurement in `07`; the JSON Schema. The tag is a separate maintainer step |

Plan 2 comes before any plan that consumes its data (3 and 5). That is how
`07`'s "hand-written expectations checked in first" is honored without
blocking the matcher, which has its own hand-written rows (Plan 1, Task 2).

## Known bounds carried forward

- **Related-shape check (Plan 1, updated by Plan 5, Ruling R16):** Plan 5 memoized the shape check. The template this roadmap named, `{dir}/{a}-{b}-{c}-{a}.test.ts`, is now linear: 1,026, 2,050 and 4,098 steps at 1,024, 2,048 and 4,096 code points, about 1 ms. Two shapes remain superlinear: `{dir}/{a}-{b}-{c}-{b}-{a}.ts` at about n³ (about 4.9 s at 1,000 code points) and `{z}-{a}-{b}-{c}-{a}` (about 95 ms at 1,000). The check runs twice per (rule, path), once in `SetAside` and once inside `Selector.Bind`, which doubles the worst case per path.
  - *Closed by Plan 7:* rule 3 of `04` now rejects both shapes at load. A
    variable used more than once must be the only variable in every segment that
    contains it. What remains is quadratic in path length: an accepted template
    with 32 free variables takes about 114 ms on a 4,096-code-point path.

## Open questions from Plan 6: answered

The maintainer accepted the recommendations of the
[Plan 7 document](2026-12-25-v3-plan-7-docs-release.md), questions 1 to 7, on
2026-12-25. The numbers below are those of the
[Plan 6 document](2026-12-25-v3-plan-6-cutover.md).

- **Question 1: releases between Plans 6 and 7.** No tag before Plan 7 lands.
  The release is `v0.2.0`, and the break leads its notes.
- **Question 2: the optional last v2 patch.** No patch. A `v2-maintenance`
  branch can be cut at any time from `91e9506`, the last commit with the v2 CLI.
- **Question 4: related-shape cost.** The load-time limit is in `04`, rule 3
  (see Known bounds).
- **Question 5: JSON Schema.** Part of Plan 7: `docs/site/schema/v3.json`,
  tested against the loader.

Plan 7 also settled three questions of its own: a flag given twice is an error,
`kyn init` refuses a dangling symlink without `--force`, and it writes the
config with mode `0644`.

## Still open

- **The JVM repository of the set-aside measurement.** `07` asks for "a Kotlin or
  Java project with tests beside sources". The run used okhttp, which keeps its
  tests in a separate tree. Whether that satisfies `07` is not decided.
- **PR #49**, the v2 walkthrough that Plan 7 replaces. Whether to close it is not
  decided.
- **The release itself.** The maintainer tags `v0.2.0` and then runs the
  version 2 config smoke test on every channel (`06`, release acceptance 4).

## Standing rules for every plan

- Go `1.22` floor (`go.mod`, and the CI test matrix runs `1.22.x`): no
  range-over-func, no iterator packages.
- `gofmt`, `go vet` and golangci-lint v2 (CI) clean. Staticcheck QF rules apply
  to new code.
- Exit codes `0` success, `1` rule failure, `2` usage/config, `3`
  runtime/provider (`AGENTS.md`). `02` §6 says which error gets which.
- Deterministic ordering everywhere. Slices, never maps, in any output path.
- No CLI, config, report or golden change outside Plan 6.
