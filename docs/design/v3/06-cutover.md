# Cutover

Status: final. Kyn has no users yet, so v1 and v2 are removed outright
rather than migrated. There is no `v2 → v3` converter and no deprecation
window.

## Inventory

Measured by searching the repository, not listed from memory.

### Code

| Component | Action |
| --- | --- |
| `internal/config`: v1/v2 structs, aliases, `Validate`, `MigrateV1ToV2` | Replace with the v3 document and the normalized model in [`03-instances-and-reports.md`](03-instances-and-reports.md) §7 |
| `internal/family` | Replace: captures, template resolution, instance keys |
| `internal/matcher` | Replace doublestar with the v3 dialect in [`04-grammar.md`](04-grammar.md): captures, longest-first binding (with the rule that a capture may not sit between two `**`), code-point matching, related-shaped paths set aside as non-sources (so no rule needs an `exclude` for its own related files; repeated template variables must agree; `excludeRelated: false` turns it off; a glob that can only select related-shaped paths, or with the opt-out only itself, is rejected at load), a matcher that computes the longest binding without enumerating every parse (the enumerating reference is for bounded test inputs only), and rejection of the constructs v2 accepted (`[ ]`, `\`, nested braces, wildcards in alternatives, repeated alternatives, partial-segment `**`, `{**x}` before `**`, `.`/`..`/empty segments, whitespace-padded globs). Measured against this repository, no configuration uses a rejected form; `src/**` no longer matches a file named `src`. The oracle is the reference algorithm in [`07-conformance.md`](07-conformance.md) |
| `internal/changes` | Retain deleted paths and rename sources. Git mode runs `git diff --relative --name-status -z -M`: `-z` prints every name literally (`-c core.quotePath=false` alone still quotes a name containing `"`), which also keeps the OS16 fix; `--relative` makes a `--cwd` below the repository root work (today it matches nothing and passes). Count git `T` as `modified` and touched. Add the `--name-status` flag: `--files-from` and `--stdin` (the same thing as `--files-from -`) read plain paths without it and status lines with it, never a guess; a TAB line without the flag, and a plain line with it, are errors. In git and `--name-status` mode an added, modified or renamed-to path absent from the working tree is an error (exit 3 for git, 2 for input). Drop plain-mode sources that are not on disk. Reject conflicting lines and non-clean paths ([`02-semantics.md`](02-semantics.md) §6). **Compatibility break, narrowed:** `NormalizePath` today trims whitespace, turns `\` into `/`, strips `./` and cleans the path. v3 keeps two of those for paths the user supplies (`--files`, `--files-from`, `--stdin`): on a Windows build `\` becomes `/`, then a leading `./` is removed ([`02-semantics.md`](02-semantics.md) §6, steps 1 to 8). Measured on the v2 binary, `--files ./internal/order/order_handler.go` and `--files internal\order\order_handler.go` both work today. Trimming and cleaning `.`/`..` are dropped and replaced by errors (exit 2) that run **before matching**: structural forms for every supplied path (absolute, including a Windows drive or UNC path on a Windows build; `.`/`..`/empty segments), and a path that is not clean and not on disk (off Windows, a typed `src\a.go` gets "did you mean src/a.go"; a padded line gets its trimmed spelling). Measured on v2 (macOS): `internal\orders\handler.go` and a padded stdin line were repaired and enforced, `C:\repo\...` was rejected; without the typo step v3 would pass all three in silence. A leading `"` in supplied input is rejected (git's quoted form). Duplicate lines are compared after repair, and `R100 x x` is rejected. The existing `../outside.ts` rejection in `e2e/workflows_test.go` is kept. Git-mode paths are never repaired. Blank lines and CRLF are tolerated. `--files` is comma-separated, so a path containing a comma needs `--files-from`. Presence and `exists` use `lstat`, so a tracked dangling symlink is present (v2 used `stat`). A non-clean path that **is** on disk (an edge blank, a backslash off Windows, a control character, a first segment like `Q:`, legal on Linux and macOS) is checked only where a rule matches it: exit 3 when git printed it, 2 when supplied. Deleted paths and rename sources are exempt, so the change that fixes a bad name can pass. No file in this repository is affected |
| `internal/rules`, `internal/report` | The three states, `skipIf`, skipped status, headline, renamed fields |
| `internal/cli/config_migrate.go`, `kyn config migrate`, `internal/cli/config.go` | Delete the command; the `config` parent has no other subcommand and goes with it. A CLI surface removal, justified because both ends of the migration are gone |
| `internal/cli/run_context.go` | The `families=%d` verbose line and the `family resolution failed` error text |
| `internal/config` load path | A step of its own, after the matcher (step 4 of the order of work): `version` read before anything else, the document root, rules 1 to 8 ([`04`](04-grammar.md)) |
| `internal/cli/init.go` | Four presets rewritten; the `kin` and `families` wording in its help and next-steps text |
| `internal/cli/check.go` | `--dry-run-resolve` returns before the empty check today, so `--fail-on-empty` exits 0 with zero matches: v3 applies it to the preview, prints per-rule counts, and has the headline say when nothing matched or everything skipped ([`03`](03-instances-and-reports.md) §8, §9) |
| `internal/changes`: head identity | Git mode resolves `--head` and compares it with the checked-out `HEAD` before diffing; a mismatch is exit 3 ([`02`](02-semantics.md) §6). The per-path presence check stays, and is the only guard `--name-status` input has |
| `internal/rules`, `internal/changes`: the `removed` state | The change record decides it before the working tree is read ([`02`](02-semantics.md) §2), so a stale checkout cannot hide a deletion |
| `internal/cli/check.go`, `explain.go` | Help text and flag descriptions that say "family" and "kin": command summaries, `--fail-on-empty` ("no family instances match"), `--dry-run-resolve` ("Resolve families/kin only") |
| `internal/cli/explain.go` flags | **CLI removals:** `explain --fail-on-empty` and `explain --summary-only` go (explain never exits 1 for a result and has no counts object, [`03`](03-instances-and-reports.md) §8); each gets the unknown-flag error, exit 2. `explain --fail-on` stays and sets the text headline only. `check --name-status` and the `excludeRelated` field are the additions |

### Fixtures and tests

| Item | Count |
| --- | --- |
| `e2e/projects/*/kyn.config.yaml` | 4 (one, `angular-storybook`, is still `version: 1`). `figma-publish-required` is an emit-only rule with `severity: warn` gated on the sidecar existing; v3 writes it `expect: none`, `skipIf: absent`, `severity: info` (rule 8), so the rewrite changes that golden |
| `e2e/workflows_test.go` | the migration test is deleted; the preset-bootstrap and empty-input tests assert the v2 JSON shape (`"ok": true`) and are rewritten |
| `e2e/projects/*/testdata/*.golden` | 8 |
| `e2e/projects/*/scenarios.json` | 4 |
| `internal/report/testdata/*.golden` | 13 |
| `testdata/angular/kyn.config.yaml` | 1 |
| Inline v1/v2 configs in `internal/cli/execute_test.go` | 16 |
| Inline in `internal/cli/output_stream_test.go` | 2 |
| Inline in `internal/config/load_test.go` | 3 |
| `e2e/workflows_test.go` v1→v2 migration test | delete |
| Struct-based tests of the packages being replaced: `internal/config/validate_test.go`, `internal/config/migrate_test.go`, `internal/family/resolver_test.go`, `internal/rules/evaluator_test.go`, `internal/rules/explain_test.go` | rewritten or deleted with their packages |

Every golden changes. One example,
`e2e/projects/terraform-iac/testdata/module-changed-readme-not-updated-warns-only.golden`,
changes three ways at once: `PASS` becomes `NON-BLOCKING`, the `Family:` line
goes, and `Instance: terraform/network/main` becomes `terraform/network`. That
file currently records the OS12 defect as a contract fixture.

Goldens are external-contract fixtures under the repository steering. The new
goldens are written **by hand from the contracts** in
[`03-instances-and-reports.md`](03-instances-and-reports.md) §8 before the
implementation exists, reviewed as one event, and the implementation is made to
match them; they are never recorded from its output.

### Documentation

Found by sweeping the repository for `family`, `kin`, `groups`, `version: 2`,
`--name-only` and `config migrate`; the table is the inventory, not a sample.

| File | Action |
| --- | --- |
| `docs/site/ci.md` (the container job pipes `git diff --name-only` into `--stdin`), `docs/site/reference.md:43`, CLI help examples | Switch every enforcement example to the one recipe in [`02-semantics.md`](02-semantics.md) §6, as a byte-for-byte copy of that block or a link to it (a docs check compares every copy). Bare `--stdin` rejects status lines, so the flag is not optional. Beside each copy: a name containing `"` needs git mode, and the job needs the base fetched with history (`fetch-depth: 0`). Keep `--files` as the local quick start. Plain paths lose deletion protection ([`02`](02-semantics.md) §6) |
| `README.md`, `docs/site/config.md`, `docs/site/concepts.md`, `docs/site/troubleshooting.md`, `docs/site/recipes/*.md` | Rewrite for v3. The frontend recipe's Figma rule becomes `expect: none`, `skipIf: absent`. The tutorial carries the worked traps listed under Release acceptance |
| `docs/site/getting-started.md` | Rewrite for v3 (the v2 walkthrough is PR #49) |
| `docs/site/install.md`, `docs/site/index.md`, `docs/site/presets.md`, `docs/site/reference.md`, `mkdocs.yml`, `e2e/README.md`, `.codex/steering/repository-steering.md` | Rewrite or update for v3 wording; `install.md` and `docs/release.md` carry the `--name-only | --stdin` container job and switch to the status form |
| `docs/ci.md`, `docs/presets.md`, `docs/troubleshooting.md`, `docs/ergonomics.md`, `docs/cli-validation-matrix.md`, `docs/release.md` | Update, or banner as historical like `docs/spec.md` |
| `CHANGELOG.md` | The v3 entry leads with the break and the pin instructions |
| `docs/spec.md`, `docs/mvp-v2.md`, `docs/mvp-v2-tasks.md`, `docs/mvp-tasks.md`, `docs/related-file-policy-exploration.md` | Historical; add a superseded banner |
| `docs/migration-v1-to-v2.md`, `docs/decisions.md` | Bannered as slated for removal. The v1 to v2 guide stays the live workflow until the release that removes it ships. The `decisions.md` banner says that excluding `D` paths from the change set is kept, while their removal metadata is now used |
| `docs/site/releases/v0.1.3.md` | Leave; it describes a past release |

## `e2e/projects` becomes the conformance corpus

`e2e/e2e_test.go` already walks each project, runs the real binary, and
compares rendered output and exit codes across output modes. That is the
harness [`07-conformance.md`](07-conformance.md) needs, and it is extended, not
duplicated.

It is not enough as it stands. Its projects are static directories driven by
`--files`, with no git support, and the conformance matrix needs repositories
with deletions, renames, and a checkout missing a file that exists on the head
ref. The extension is a small helper that builds those repositories from a
description, so each cell is data and not a hand-made directory. The four
existing projects are rewritten for v3 and keep their static form.

## Presets

All four are rewritten by hand.

```yaml
# web-ui
rules:
  # A changed component needs its existing story touched.
  story-sync:
    match: "src/**/{name}.component.{ts,html}"
    related: "{dir}/{name}.stories.ts"
    expect: touched
    skipIf: missing
    message: "Component changed but its story did not."
  # A changed component needs its existing spec touched (advisory).
  tests-sync:
    match: "src/**/{name}.component.{ts,html}"
    related: "{dir}/{name}.spec.ts"
    expect: touched
    skipIf: missing
    severity: warn
    message: "Component changed but its test did not."
```

The v2 `api` preset contradicts itself and fails with exit 2 when a handler and
a service change together (OS11). It is not transcribed. The v3 preset uses
**focused tests per source**, matching the published Go recipe, and keeps
**every file the v2 preset matched**: v2's `internal/**/*handler.go` also matches
`handler.go` and `userhandler.go`, so each suffix gets a captured rule and a
bare-file rule.

```yaml
# api
rules:
  # A changed *handler.go needs its own test touched.
  handler-test:
    match: "internal/**/{name}handler.go"
    related: "{dir}/{name}handler_test.go"
    expect: touched
    skipIf: missing
  # A changed handler.go needs handler_test.go touched.
  handler-test-bare:
    match: "internal/**/handler.go"
    related: "{dir}/handler_test.go"
    expect: touched
    skipIf: missing
  # A changed *service.go needs its own test touched.
  service-test:
    match: "internal/**/{name}service.go"
    related: "{dir}/{name}service_test.go"
    expect: touched
    skipIf: missing
  # A changed service.go needs service_test.go touched.
  service-test-bare:
    match: "internal/**/service.go"
    related: "{dir}/service_test.go"
    expect: touched
    skipIf: missing
```

`order_handler.go` binds `name=order_`, so it needs `order_handler_test.go` and
its instance is named `internal/orders/order_`. A change touching
`order_handler.go` and `order_service.go` gives two focused results, where v2
exited 2. The shared-test form (`{name}_{handler,service}.go` to
`{dir}/{name}_test.go`) is documented as an explicit variant, not the default.

```yaml
# proto
rules:
  # A changed .proto needs its generated Go file touched.
  proto-gen:
    match: "proto/**/{name}.proto"
    related: "gen/{dir}/{name}.pb.go"
    expect: touched
    skipIf: missing
```

The proto preset keeps v2's output layout (`gen/proto/a/b.pb.go`). The docs show
the `{**pkg}` variant (`proto/{**pkg}/{name}.proto` to `gen/{pkg}/{name}.pb.go`)
for the common layout without the `proto/` prefix, and say that output generated
in CI and never committed needs `expect: exists` with no `skipIf`, run after the
generator: `touched` can never pass for a file that is not in the commit.

```yaml
# iac
rules:
  # A changed module needs its README touched (advisory).
  module-readme:
    match: "terraform/**/*.tf"
    related: "{dir}/README.md"
    expect: touched
    skipIf: missing
    severity: warn
    message: "Module changed but its README did not."
```

Preset rules:

1. Nothing decorative. v2 accepted three constructs that do nothing (OS6,
   OS10), and the presets taught two of them.
2. Presets are **lenient**: every rule has `skipIf: missing`, so a repository
   that has no story, test or README for a file is not failed for it, and the
   preset is where people learn what `skipIf` means. Removing the line makes a
   rule strict. A first run therefore needs a related file to exist.
3. Each preset carries a one-line comment per rule saying what it enforces.

### Compatibility, by source set

Measured on the v2 binary and the matcher prototype (then `internal/globv3`).
Source sets are compared before results.

| v2 policy | v3 source set | Result differences |
| --- | --- | --- |
| `web-ui` | same, except a file with an empty stem (`src/.component.ts`) | deleted story or spec: v2 skip, v3 fail; failing `tests-sync` (warn) headline `PASS` becomes `NON-BLOCKING` |
| `api` | same, including `handler.go`, `userhandler.go`, `service.go` | handler and service together: v2 exit 2, v3 two results; deleted test fails |
| `proto` | same, except `proto/.proto` | deleted generated file fails |
| `iac` | same | one result per module directory instead of one per `.tf` file (OS13); `NON-BLOCKING` headline |
| frontend recipe | same, except empty stems | the Figma rule is `expect: none`, `skipIf: absent`: the flag still means "sidecar is there", including after a deletion |
| Go recipe | same, except `internal/_handler.go` | `{name}` now excludes `_handler`: copying v2's `{dir}/{name}_test.go` would look for `order_test.go` |
| Terraform recipe | same | as `iac` |

Empty stems are dropped because a `{name}` capture is one or more characters.
None exists in this repository; a repository that has one adds a literal rule
for it.

## Order of work

1. OS7 (sorted iteration) is fixed in v2 (PR #51); keep its determinism guard
   and build everything else on it.
2. **The contracts as data**: the hand-written expected outputs of
   [`07-conformance.md`](07-conformance.md) (layer 1 table, report goldens from
   [`03`](03-instances-and-reports.md) §8, invalid corpus) checked in and reviewed
   before implementation code.
3. The v3 matcher (dialect, captures, binding, related shape, rule 3's coverage
   test) with layer 0 passing against the independent oracle.
4. The config document and load-time validation (rules 1 to 8), then instance
   keys and resolve-time rules 9 to 11.
5. Change collection: removals, rename sources, `--relative`, `--name-status`
   input, the supplied-path steps, head identity and presence.
6. Evaluation and reports.
7. Presets, e2e projects.
8. Documentation and release notes.
9. Optional, before the v3 release: a last v2 patch that reads `version: 3` and
   says which Kyn release reads it, instead of today's
   `cannot unmarshal !!map into []config.Rule` (measured).

## Release acceptance

Beyond the conformance suite, a v3 release is accepted when these work end to
end, because the matrix alone cannot prove them:

1. **First run.** In a repository that already has the related file,
   `kyn init --preset <p>`, preview with `--dry-run-resolve`, change only the
   source and see it fail (for `iac`, which is advisory, with `--fail-on warn`;
   by default it exits 0 with `NON-BLOCKING`), touch both and see it pass, and
   modify the source while deleting the related file and see it fail with
   `removed by this change`. The tutorial then shows what `skipIf: missing` does
   on a copy with no related file: every rule is reported as skipped.
2. **Container workflow.** The `docs/site/ci.md` distroless pipeline, with the
   repository mounted and the recipe of [`02`](02-semantics.md) §6 as the
   producer, run on a committed change that modifies a handler and deletes its
   test: the producer prints the `M` and `D` lines (asserted first), and the step
   exits 1 with reason `removed`. The same step fed `--name-only` fails with the
   declared-format error; with a bad ref the step fails because of `pipefail`.
3. **Stale checkout.** In git mode, a `--head` that is not the checked-out
   commit exits 3 naming both commits, including the case where every changed
   path exists in the stale tree and only an unchanged related file differs (the
   three-commit fixture in [`02`](02-semantics.md) §6). On the right commit, a
   deleted related file restored to the tree is still `removed`. For a status
   stream, a deletion evaluated against a tree that still has the file gives the
   same results as a fresh checkout, and an addition evaluated against a tree
   that lacks it exits 2 with the "check out head" error.
4. **Upgrade from a pinned v2 setup.** A v3 binary given a v2 config exits 2 with
   the unsupported-version message, not a YAML shape error; the docs show
   pinning the binary and config together and staying on the last v2 release
   during an upgrade, and list the report field changes below. Unpinned users
   (`brew upgrade`, `:latest`, `go install @latest`) get exit 2 and that message
   on their v2 config; the release notes lead with it. Each release channel in
   `docs/site/install.md` is smoke-tested with a v2 config as part of the
   release checklist (not the conformance suite).
5. **Failure messages.** A failing result names the source that triggered the
   rule, the exact related path, what happened to it (`reason`), and what would
   satisfy the rule (the `Expected:` line). An overlapping-glob error (rule 9)
   shows the path and both bindings. A reverse rule without the opt-out is
   rejected naming `excludeRelated: false`.
6. **The natural rule and the reverse rule.** `**/{name}.go` with
   `{dir}/{name}_test.go` and `src/**/{name}.ts` with `{dir}/{name}.spec.ts`,
   each with no `exclude`, load, fail when only the source changes, pass when the
   test changes too, and produce no instance (and a `Set aside:` line) when only
   the test changes. `**/{name}_test.go` with `{dir}/{name}.go`,
   `expect: exists` and `excludeRelated: false`, run on a change to
   `src/a_test.go` with no `src/a.go` and an unrelated passing rule present,
   fails with `does not exist`; without the opt-out it is rejected at load.
7. **Typed paths.** `--files ./src/a.go` works on every platform and
   `--files src\a.go` works on Windows, each giving the same result as
   `src/a.go`. `--files ../x.go`, an absolute path, `src//a.go`,
   `--files "a.go, b.go"`, and on a Windows build `C:\repo\src\a.go` and
   `C:src\a.go`, each exit 2 naming the path, in `check`, `explain` and the
   preview, whether or not any rule would match, and also when mixed with a valid
   path that does match. Off Windows, `--files src\a.go` and a `--files-from`
   line ` src/a.go ` (neither on disk) exit 2 with the corrected spelling.

Documentation for cutover also carries working recipes with expected output for
mirrored trees (`{**name}`), exclusions, a reverse rule, a presence-only flag
(`skipIf: absent`) and one failure for a shared changelog, and states the limits
early: "any new migration", "any changeset", following a renamed source and
deletion-triggered rules are not expressible. The tutorial works through the
traps reviewers hit when adapting the first example:

- `tests/{dir}/test_{name}.py` gives `tests/src/acme/test_a.py`; a mirrored tree
  needs `src/{**pkg}/{name}.py` with `tests/{pkg}/test_{name}.py`.
- One rule over `{ts,tsx}` with `{dir}/{name}.test.ts` makes `Button.test.tsx` a
  source needing `Button.test.test.ts`; write one rule per extension.
- A strict Python rule needs `exclude: "**/__init__.py"`.
- Under plain `--files`, strict presence needs `expect: [exists, touched]`.
- Renaming a source follows the new name; the old test is not checked.

## Field and meaning changes to document

Every v2 key that is removed or renamed, by surface. There is no compatibility
shim.

| Surface | v2 | v3 |
| --- | --- | --- |
| `check` JSON top level | `ok` | `ok`, now exactly "exit code is 0" |
| | `passed`, `failed`, `warnings`, `errors`, `infos` | `summary.passed`, `summary.failed`, `summary.warnings`, `summary.errors`, `summary.info`; `warnings` and `errors` now count failed results only |
| | `flags` | `flags` (also under `--summary-only`) |
| | *(none)* | `headline`, `inputMode`, `removalInfo`, `summary.evaluated`, `summary.skipped`, `summary.empty`, `rulesWithoutInstances`, `setAside` |
| `check` JSON result | `ruleId`, `severity`, `status`, `message` | kept; `status` gains `skipped`; `message` absent on `pass` and `skipped` |
| | `familyId`, `familyName` | `instanceName` |
| | `changedFiles` (array) | `sources` (array) |
| | `expectedFiles` (array) | `related` (string) |
| | *(none)* | `reason`, `relatedState`, `touched`, `flags` |
| `check` text | `kyn check` title, `Rules failed:`/`Warnings:`/`Infos:` lines, `[ERROR] id` block header, `Family:`, `Changed files:`, `Expected files:` | headline first, `Instance: <ruleId> <instanceName>` blocks with `Status:`, `Source:`, `Related:`, `Expected:`, `Reason:`, `Message:`; one `Instances:` counts line; `Set aside:`, `Without instances:`, `Flags:`, `Input:` lines |
| `explain` JSON | per result `familyId`, `familyName`, `if`/`assert` traces | envelope `inputMode`, `removalInfo`, `rulesWithoutInstances`, `setAside`, `results`; result = `check` result + `why` + `trace` (`changeType`, `skipIf`, `expect`) |
| `explain` text | `If:`, `Assert:`, `Emitted flags:` | `ChangeType:`, `SkipIf:`, `Expect:`, `Why:` |
| `explain` flags | `--fail-on-empty`, `--summary-only` | removed |
| `--dry-run-resolve` JSON | `mode`, `changedCount`, `matchedInstances`, `changedFiles`, `instances[]` with `familyId`, `name`, `sourceFiles`, `kin` | `inputMode`, `removalInfo`, `changedCount`, `changedFiles`, `removedFiles`, `droppedFiles`, `matchedInstances`, `rules[]` with `ruleId`, `matchedInstances`, `setAside`, `instances[]` (`instanceName`, `sources`, `related`, `relatedState`) |
| SARIF | result `properties.familyId`, `familyName`, `expectedFiles`, `status`; rule `properties.familyId`; both descriptions = first failing message | result `properties.instanceName`, `reason`, `relatedState`, `related`, `sources`, `severity`; rule `shortDescription` = message or ID, `fullDescription` = `why` |
| RDJSON, Checkstyle | suffix `(family instance: <name>)`; location falls back to the family name | suffix `(instance: <name>, <reason text>)`; no fallback |

`{name}` changes meaning. In v2 it is the whole file stem (`order_handler`); in
v3 it is whatever the glob captures, so `{name}_handler.go` gives `order`. Every
recipe that used `{name}` is rewritten, and there is no converter to do it.
