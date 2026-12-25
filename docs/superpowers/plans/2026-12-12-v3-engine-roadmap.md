# Kyn v3 engine: build-out roadmap

**Spec:** `docs/design/v3/` (merged in #50). The order follows
`06-cutover.md`, "Order of work"; the gates follow `07-conformance.md`.

The design spans six subsystems, so the build is split into seven plans. Each
plan produces working, tested code on its own. Plans 1 (matcher), 2 (contracts), 3 (policy loader), 4 (change collection), 5 (engine and renderers) and 6 ([cutover](2026-12-25-v3-plan-6-cutover.md)) are written in detail, and Plan 6 has landed. Each later plan is written when its
predecessors land, against the interfaces they actually ship.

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
| 7 | **Docs and release** | 6 | — | Site docs, recipes and tutorial traps from `06`; changelog; release acceptance in `06`; the set-aside measurement in `07`; optional last v2 patch |

Plan 2 comes before any plan that consumes its data (3 and 5). That is how
`07`'s "hand-written expectations checked in first" is honored without
blocking the matcher, which has its own hand-written rows (Plan 1, Task 2).

## Known bounds carried forward

- **Related-shape check (Plan 1, updated by Plan 5, Ruling R16):** Plan 5 memoized the shape check. The template this roadmap named, `{dir}/{a}-{b}-{c}-{a}.test.ts`, is now linear: 1,026, 2,050 and 4,098 steps at 1,024, 2,048 and 4,096 code points, about 1 ms. Two shapes remain superlinear: `{dir}/{a}-{b}-{c}-{b}-{a}.ts` at about n³ (about 4.9 s at 1,000 code points) and `{z}-{a}-{b}-{c}-{a}` (about 95 ms at 1,000). The check runs twice per (rule, path), once in `SetAside` and once inside `Selector.Bind`, which doubles the worst case per path.
  - *Mitigations:* in git mode the path must exist, so NAME_MAX (255 bytes per segment) caps a free `{name}` run at about 0.08 s per path. `--files` and `--stdin` paths have no such cap, and the shape check runs before the drop step.
  - *Open spec question:* a load-time limit on repeated variables: a template that repeats a variable may not have another free `{name}` in the same segment.

## Open questions from Plan 6

None of these is decided. Each carries the recommendation of the
[Plan 6 document](2026-12-25-v3-plan-6-cutover.md), with its numbering there.

- **Question 1: releases between Plans 6 and 7** (open). `main` builds a v3 binary while
  the site and README describe v2. *Recommended:* cut no tag until Plan 7
  lands, and release as `v0.2.0` with the break leading the notes.
- **Question 2: the optional last v2 patch** (open; `06`, order of work, step 9: v2 naming
  the Kyn release that reads `version: 3`). It can only be built from v2 code.
  *Recommended:* skip it, but keep a `v2-maintenance` branch at the commit
  before the Plan 6 merge so the choice stays open. Only the maintainer creates
  it.
- **Question 4: related-shape cost** (open; see Known bounds). The CLI now exposes it: a
  template such as `{dir}/{a}-{b}-{c}-{b}-{a}.ts` on a 1,000-character
  `--stdin` path takes seconds. *Recommended:* add the load-time limit as its
  own spec change before the release.
- **Question 5: JSON Schema** (open; `04`, "A schema ships once this grammar freezes"). No
  plan row owns it. *Recommended:* add it to Plan 7.

## Standing rules for every plan

- Go `1.22` floor (`go.mod`, and the CI test matrix runs `1.22.x`): no
  range-over-func, no iterator packages.
- `gofmt`, `go vet` and golangci-lint v2 (CI) clean. Staticcheck QF rules apply
  to new code.
- Exit codes `0` success, `1` rule failure, `2` usage/config, `3`
  runtime/provider (`AGENTS.md`). `02` §6 says which error gets which.
- Deterministic ordering everywhere. Slices, never maps, in any output path.
- No CLI, config, report or golden change outside Plan 6.
