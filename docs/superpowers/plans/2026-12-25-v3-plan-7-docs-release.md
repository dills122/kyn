# v3 Plan 7: Docs and Release Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Everything that must be true before the maintainer can tag `v0.2.0`: every live page describes the v3 binary and is checked against it, the release tooling produces correct notes, and the release acceptance list of `06-cutover.md` has evidence for each item.

**Architecture:** One e2e test file, `e2e/docs_test.go`, makes the documentation executable: it loads every complete config in the live pages, runs marked command blocks and compares their output, and rejects v2 vocabulary, unknown flags and mismatched version pins. It is written before the pages, with a list of not-yet-rewritten files that later tasks shrink to nothing. Changes to behavior (Tasks 1 and 2) and the set-aside measurement (Task 3) come first, because the docs must describe their outcome.

**Tech Stack:** Go 1.22, standard library tests, MkDocs Material (pinned in `requirements-docs.txt`), GoReleaser v2.17.1 (the CI pin). No new Go dependency.

**Spec:** `docs/design/v3/06-cutover.md` (Documentation inventory, Release acceptance, Field and meaning changes), `07-conformance.md` (Before release: a measurement), `04-grammar.md` (What v3 cannot express, JSON Schema), `02-semantics.md` §6 (the CI recipe). Roadmap: `docs/superpowers/plans/2026-12-12-v3-engine-roadmap.md`, row 7.

**Depends on:** Plan 6 (PR #63) merged to `main`. Start from a fresh branch off that commit. **Open questions 1 to 4 need an answer first**; they decide Tasks 1, 2 and 9.

## Global Constraints

- Go `1.22` floor. Tests use the standard library and the repository's existing dependencies only.
- **Tagging, publishing, pushing a tag and changing another repository are never part of a task.** See "Final maintainer step".
- Goldens and `internal/conformance/data` stay hand-written from the contracts. A docs example that disagrees with the binary is fixed in the docs, unless the spec says the binary is wrong; then stop and report.
- Output shown in a page is the whole stdout, not an excerpt, and is checked by the docs test. No page shows output that nobody runs.
- Every piped CI example is the `02` §6 block byte for byte, or links to it. Its two required notes sit beside each copy: a name containing `"` needs git mode, and the job needs the base with history (`fetch-depth: 0`).
- Prose follows the spec's words: rule, source, related file, instance, set aside. Not family, kin or group.
- Contract text in `docs/design/v3` changes only in Task 2, and only if its question is accepted.
- Every task ends with `gofmt -l cmd internal e2e scripts` empty, `go vet ./...` clean, `go test ./...` green, and one commit. Never `git stash`.
- Docs build: `uvx --with-requirements requirements-docs.txt mkdocs build --strict --site-dir "$(mktemp -d)"`, exit 0 with no `WARNING` line. (`mkdocs` is not installed locally; CI's `docs` job runs the same build.)

## Review Focus

1. **A page that teaches a silent pass.** Any CI example using plain paths loses deletion protection. Tasks 4 and 8.
2. **An upgrader with a v2 config.** Unpinned users get exit 2. The first screen of the release notes, changelog and upgrade page must say so and how to pin. Tasks 11 and 12.
3. **Docs published before the binary.** `docs-pages.yml` deploys on every push to `main` that touches `docs/**`, so merging this work changes the live site before `v0.2.0` exists. Decision 1.
4. **The breaking commits in the generated notes.** Today they land under "Other". Task 11.
5. **The container path.** It is the one flow the conformance suite cannot prove. Task 8.

## Verified starting state

Checked on `2249a76`, 2026-12-25, with a binary built from it.

**Stale, live (rewrite or edit):**

| File | What is stale |
| --- | --- |
| `README.md` | v2 policy, `config migrate`, "kin", v0.1.3 pins, WinGet "under review" |
| `docs/site/{config,concepts,presets,getting-started,reference,troubleshooting}.md` | v2 format, families and kin, `config migrate`; `reference.md` also `--name-only` |
| `docs/site/recipes/{frontend,go-api,terraform}.md` | v2 configs and v2 report text |
| `docs/site/{ci,install}.md` | `--name-only \| … --stdin` container job; "deleted paths are not evaluated"; pins; WinGet |
| `docs/site/release.md`, `docs/release.md` | "v2 distribution story", `--name-only` container job, v0.1.3 hard-coded 16 times, WinGet pending |
| `docs/overrides/home.html` | v2 terminal output (two tabs), v2 YAML, Families and Kin steps and link text |
| `docs/overrides/404.html`, `docs/overrides/partials/logo.html` | "kin" wordplay |
| `mkdocs.yml` | nav label "Configure families and rules"; release version and nav |
| `docs/README.md` | design section says v3 is unapproved; lists the migration guide |
| `docs/release-notes.md` | commit examples use v2 field names; no `!` convention; its claim that `chore:`/`test:` commits are filtered is false for scoped ones |
| `.goreleaser.yml` | changelog regexes (below); release header does not mention the break |
| `CHANGELOG.md` | no v3 entry; its Unreleased `Fixed` items name kin and the `--name-only` list |

**Stale, historical (banner or delete, Task 10):** `docs/{ci,presets,troubleshooting,ergonomics,mvp-v2,mvp-v2-tasks,mvp-v2-finish-tasks,mvp-tasks,related-file-policy-exploration,decisions,migration-v1-to-v2}.md`. `docs/spec.md` and `docs/cli-validation-matrix.md` already have banners.

**Checked and not stale:** `.github/workflows/*`, `scripts/`, `Makefile`, `.codex/steering/`, `e2e/README.md`, `AGENTS.md`. There is no `examples/` directory. `.githooks/pre-commit` uses `git diff --name-only` for formatting, which is unrelated. `docs/site/releases/v0.1.3.md` describes a past release and stays.

**Facts the tasks rely on:**

- The changelog group regexes match commit subjects. `feat(cli)!:` and `refactor!:` fall to "Other". Scoped `test(e2e):` commits are not excluded, because the filter is `^test:`.
- WinGet admitted `DylanSteele.Kyn` 0.1.3 on 2026-10-22 (microsoft/winget-pkgs#430084 is merged). Every "pending review" sentence is wrong.
- The release workflow pins Go 1.27.1. go.dev lists 1.27.5.
- A v2 config gives exit 2 and `invalid config: kyn.config.yaml:1:1: this kyn reads config version 3; the file says 2; run a kyn release that reads version 2`.
- `goreleaser check` passes. Snapshot builds need Docker, whose daemon was not running here.
- The last `main` CI run is red only because GitHub had no macOS runner.
- PR #49 (v2 walkthrough) is open and conflicting. Task 7 replaces it.

## Decisions this plan makes

1. **One branch, one PR, merged when the maintainer is ready to tag.** The live site then describes v0.2.0 for minutes, not weeks. v0.1.3 did the same. The upgrade page links the v2 docs at `https://github.com/dills122/kyn/tree/v0.1.3/docs/site`, so pinned users keep a reference.
2. **Release number `v0.2.0`**, as Plan 6 recommended.
3. **Docs examples run through markers.** An HTML comment directly above a `bash` block makes it a test: `<!-- kyn-run: project=go-api exit=1 -->`. Exactly one of these selects the directory:
   - `project=<name>`: a copy of `e2e/projects/<name>`;
   - `files="a b"`: empty files at those paths, plus the nearest complete config above the block as `kyn.config.yaml`;
   - `session=<name>`: one directory shared by all blocks of that name on the page, starting empty.

   `exit` defaults to 0. If the next fence is `text`, it must equal stdout.
4. **A complete config** is a `yaml` fence whose first line is `version: 3`. Fragments start with anything else and are not loaded; use them sparingly.
5. **The 404 and logo wordplay goes**, so the vocabulary check needs no exception.
6. **`docs/migration-v1-to-v2.md` is deleted.** `06` keeps it only until the release that removes v1 and v2, which is this one. `docs/site/upgrade.md` replaces it.
7. **Old maintainer pages get a historical banner instead of a rewrite.** `docs/site/` is the canonical source; two copies of the CI guide would drift.
8. **The measurement tool is committed** at `scripts/setaside/`, outside `internal/`, so that it does not count toward the coverage gate and the run can be repeated.
9. **Channel smoke tests are a maintainer checklist with one script**, not a workflow. `06` puts them in the release checklist, and they need published artifacts.

## Open questions for the maintainer

**Answered 2026-12-25:** the maintainer accepted the recommendation for questions 1 to 7. Question 8 (closing PR #49) is still open and needs a separate yes.

Tasks 1, 2 and 9 are written for the recommended answer. A "no" removes that part and nothing else depends on it, except that the docs then describe today's behavior. Questions 1 to 3 tighten behavior, so accepting them after `v0.2.0` would be a new break.

1. **Repeated flags.** `--fail-on`, `--fail-on-empty`, `--stdin` and `--name-status` are last-one-wins, while `--files`, `--files-from`, `--base`, `--head`, `--config` and `--cwd` reject a repeat. Verified: `--fail-on warn` exits 1, and adding `--fail-on error` makes it exit 0 with `NON-BLOCKING`. `--format`, `--preset` and `--strict-input-mode` have the same gap. *Recommended:* reject any flag given twice, on every command. One rule is easier to state than a list, and a wrapper script can no longer relax a gate.
2. **`kyn init` and a dangling symlink.** Verified: without `--force`, init follows the link and creates the file it points to. It cannot overwrite existing content, so the harm is a file in an unexpected place. *Recommended:* fix it with Task 1; create the file exclusively, so any existing entry is refused.
3. **No load-time limit on repeated variables in `related`.** The spec is silent: `04` allows a variable to repeat (`src/{n}-{n}.ts` is one of its examples), and the work bound in `07` covers binding, not the shape check. The roadmap records the gap as an open spec question. Measured: `{dir}/{a}-{b}-{c}-{b}-{a}.ts` against one supplied path with a 1,000-character name takes 10.4 s, 500 takes 1.2 s, 250 takes 0.14 s. Git mode is capped by the 255-byte file name limit; `--stdin` and `--files-from` are not. *Recommended:* accept the roadmap's limit before the tag: a template that uses a variable more than once may not have another variable in a segment that contains the repeated one. It rejects `{a}-{b}-{a}` too, which is fast today, but it is simple to explain and can be relaxed later.
4. **JSON Schema: is it a release gate?** `04` says a schema "ships once this grammar freezes" and `notes.md` item 4 says it ships with the loader. The grammar is marked final, so this plan reads it as required and includes Task 9. It is not in the acceptance list of `06`. *Recommended:* include it, but let it slip to v0.2.1 if it is the only thing left.
5. **Measurement threshold.** `07` says to revisit the related shape if set-aside production files are "common", without a number. *Recommended:* stop if they exceed 1% of the distinct paths a natural rule selects or sets aside, in any one repository.
6. **The last v2 patch and a `v2-maintenance` branch** (Plan 6, question 2). *Recommended:* no patch. The branch can be cut at any time from `91e9506`, the last commit with the v2 CLI, so nothing is lost by waiting.
7. **`kyn init` writes the config with mode `0600`**, and the container image runs as a non-root user. On a Linux host, a config fresh from `init` should therefore be unreadable inside the container; a CI checkout is not affected. *Recommended:* write `0644`, as for any other repository file. Task 8 confirms the failure and documents a `chmod` if the answer is no.
8. **PR #49.** *Recommended:* close it as superseded when this lands.

## Task order

| Group | Tasks | Condition |
| --- | --- | --- |
| A | 1, 2, 3 | 1 and 2 need answers; 3 needs 2 (same matcher) |
| B | 4 | the harness |
| C, parallel | 5, 6, 7, 8, 9, 10 | need 4; disjoint pages, but each edits the pending list in `e2e/docs_test.go` and some edit `mkdocs.yml`, so commit one at a time |
| D, serial | 11, then 12, then 13 | need all of C |

---

### Task 1: Fail closed on repeated flags and on an existing init target

Only the parts accepted in questions 1, 2 and 7.

**Files:** Modify `internal/cli/{flags,options,check,explain,init}.go` and their tests.

**True afterwards:**
- Any flag given twice on `check`, `explain` or `init` exits 2 with `invalid options: --<name> may be given only once`, in the existing order of checks. This holds for `--stdin --stdin=false`, for a shorthand mixed with its long form, and for equal values.
- Help output is unchanged: booleans still show no type and `--flag` alone still means true. Shell completion still works with a flag already on the line (`singleString`'s comment explains why `Set` cannot reject).
- `kyn init` without `--force` creates its target with exclusive creation. A dangling symlink gets the "config already exists" message, exit 2, and the link's target is not created. `--force` behaves as before.

- [ ] **Step 1:** Write failing table tests: one row per flag per command, the two examples above, and the symlink case (skipped on Windows).
- [ ] **Step 2:** Implement. Derive the flag list from the command, not from a second hand-kept list.
- [ ] **Step 3: Verify.** `go test ./internal/cli ./e2e -count=1` passes. Then, in a directory with the `iac` preset, `terraform/n/main.tf` and `terraform/n/README.md`: `kyn check -f terraform/n/main.tf --fail-on warn --fail-on error; echo $?` prints the message on stderr and `2`.
- [ ] **Step 4: Commit** `fix(cli)!: reject every repeated flag; never write through a symlink in init`.

---

### Task 2: Load-time limit on repeated variables

Only if question 3 is accepted. This is a spec change, reviewed as one.

**Files:** Modify `docs/design/v3/04-grammar.md` (validation rule 3 and the limits table), `docs/design/v3/07-conformance.md` (invalid templates row), `docs/design/v3/notes.md` (one line), `internal/glob/template.go`, `internal/glob/testdata/layer0.json`, affected tests in `internal/glob`. Add one case under `internal/conformance/data/invalid/`.

**True afterwards:**
- The rule and its message are in the spec before the code, and the new invalid case has the exact message, written by hand.
- Still accepted: `src/{n}-{n}.ts`, and `{dir}/{name}/{name}.test.ts` (`{dir}` is alone in its segment).
- Rejected with exit 2: `{dir}/{a}-{b}-{c}-{b}-{a}.ts`, `{z}-{a}-{b}-{c}-{a}` and `{a}-{b}-{a}`.
- Tests and fuzz generators that use now-invalid templates (at least `{dir}/{a}-{b}-{c}-{a}.test.ts`) either call the matcher below validation or change templates. No work-bound test is deleted. Say in the PR which ones moved.
- No preset, e2e project or documented recipe is affected.

- [ ] **Step 1:** Change the spec, then the data, then see the tests fail.
- [ ] **Step 2:** Implement, and add a work test: every accepted template with a repeated variable stays under 100 ms on a 4,096-code-point path. If one does not, the rule is wrong; stop and report.
- [ ] **Step 3: Verify.** `go test ./internal/... ./e2e -count=1` passes, and `time kyn check` with the first rejected template exits 2 in well under a second.
- [ ] **Step 4: Commit** `feat(glob)!: reject repeated variables beside another variable`.

---

### Task 3: The set-aside measurement

**Files:** Create `scripts/setaside/main.go` and `scripts/setaside/README.md` (usage, repositories, commits, date). Results go into the PR description now and the release page in Task 12.

**Method:** For each first-parent commit of the last year, check it out in a throwaway clone and run `kyn check --base <parent> --head HEAD --format json` with one config per rule set. Collect `setAside`, instance counts, `rulesWithoutInstances`, and exit 2 stops by rule 9, 10 or 11. A set-aside path whose source counterpart exists in that tree counts as a real related file; list the rest for classification by hand. The tool only reads what kyn prints; it does not reimplement matching.

- **Rule sets:** the four presets, and the natural Go, TS, Python and Kotlin/Java rules.
- **Repositories** (`07`): one Go, one Angular, one Kotlin or Java with tests beside sources, one pnpm monorepo, Next.js, plus a Python one for the Python rule. Choose ones where the natural rule has instances, and record name, URL and commit range. Suggested start: `cli/cli`, `angular/components`, `vercel/next.js`.
- Cloning is network access to public repositories. Use `--filter=blob:none`, keep clones in a temporary directory, run nothing from them, and set `core.hooksPath` to an empty directory.

**True afterwards:** a table with one row per repository and rule set: commits, instances, set-aside paths, set-aside paths that are not tests (count, percentage, examples), stops by rule number, rules that never had an instance.

- [ ] **Step 1:** Build the tool. Check it on a small fixture repository with one real test change and one `ABTest.kt`-style production file; it must report exactly one path for hand classification.
- [ ] **Step 2:** Run it and classify.
- [ ] **Step 3: Gate.** Over the threshold of question 5, **stop the plan**: `07` requires the related shape to be revisited before the release.
- [ ] **Step 4: Commit** `build(release): measure set-aside paths on public repositories`.

---

### Task 4: The documentation harness

**Files:** Create `e2e/docs_test.go`. Modify `e2e/recipe_test.go`, `e2e/README.md`.

**Live pages:** `README.md`, `e2e/README.md`, `docs/README.md`, `docs/release.md`, `docs/release-notes.md`, `docs/site/**/*.md` except `releases/v0.1.3.md`, `docs/overrides/**/*.html`, `mkdocs.yml`, and the release header and footer in `.goreleaser.yml`.

**True afterwards**, one test each:

| Test | Checks |
| --- | --- |
| `TestDocsConfigsLoad` | every complete config loads (`check --files ""` exits 0) |
| `TestDocsExamplesRun` | every marked block, as in decision 3 |
| `TestDocsOutputIsRun` | a `text` fence starting with `PASS`, `FAIL` or `NON-BLOCKING` follows a marked block |
| `TestDocsFlagsExist` | in any code fence, every flag after `kyn check`, `explain` or `init`, or after a kyn image reference, appears in that command's `--help` |
| `TestDocsVocabulary` | no `family`, `families`, `kin`, `version: 1` or `2`, `config migrate`, v2 field names (`changedAny`, `kinExists`, `kinChanged`, `stripSuffixes`, `familyId`, `expectedFiles`), `{base}`, `{ext}` or `{file}`; URLs are ignored; `upgrade.md` and `releases/v0.2.0.md` are exempt by name |
| `TestDocsPipedInput` | no fence contains `--name-only`; any fence, whatever its language, that pipes git into kyn has the `02` §6 producer lines verbatim (this closes Plan 6's gap for `sh` fences and YAML `run:` steps) |
| `TestDocsVersionPins` | every kyn version pin equals `extra.release.version` in `mkdocs.yml`; `upgrade.md` and `releases/` are exempt |

- A `docsPending` list names the live files not yet rewritten. A listed file is skipped, and **a listed file that would pass is an error**, so the list only shrinks. Task 13 deletes it.
- Marked blocks run with `recipeEnv` plus a git author and committer identity, and `KYN_BASE_REF` and `KYN_HEAD_REF` unset.
- Each checker has a small table test on inline Markdown, including one case that must fail.

- [ ] **Step 1:** Write the checkers and their table tests, then the walk with every stale file in `docsPending`.
- [ ] **Step 2:** Describe the markers in `e2e/README.md`.
- [ ] **Step 3: Verify.** `go test ./e2e -run 'TestDocs|TestRecipe' -count=1` passes. Removing `docs/site/config.md` from `docsPending` makes it fail and name that file; restore it.
- [ ] **Step 4: Commit** `test(e2e): run the documentation's configs and commands`.

---

### Task 5: The three recipes

**Files:** Rewrite `docs/site/recipes/{frontend,go-api,terraform}.md`. Modify `e2e/docs_test.go`.

**True afterwards:**
- Each page's policy equals the matching `e2e/projects/{frontend-recipe,go-api,terraform-iac}/kyn.config.yaml` byte for byte, checked by a new `TestRecipeConfigsMatchProjects`. The projects are the source; do not edit them.
- Each page shows the failing and the passing command with real output, through `project=` markers. The Terraform page shows exit 0 with `NON-BLOCKING`, then exit 1 with `--fail-on warn`.
- The frontend page explains the Figma rule (`expect: none`, `skipIf: absent`): a flag, never a failure.
- The Go page explains that `{name}` is what the glob captures (`order`, not `order_handler`) and shows the shared-test variant from `06`, Presets.
- "Adapt the recipe" uses v3 terms: remove `skipIf: missing` to make a rule strict.

- [ ] **Step 1:** Rewrite, and remove the pages from `docsPending`.
- [ ] **Step 2: Verify.** `go test ./e2e -run 'TestDocs|TestRecipeConfigs' -count=1` passes.
- [ ] **Step 3: Commit** `docs(recipes): rewrite for the v3 format`.

---

### Task 6: Concepts and reference pages

**Files:** Rewrite `docs/site/{config,concepts,presets,reference,troubleshooting}.md`.

**True afterwards:**
- **`config.md`:** every field of `04` with its type, values and default; captures and `{dir}`; the glob dialect and what it rejects; the related shape and `excludeRelated`; YAML anchors; the config search order; and a "What Kyn cannot express" section. The limits `06` wants stated early (any new migration, any changeset, following a renamed source, deletion-triggered rules) appear in `concepts.md` and link there.
- **`concepts.md`:** change set, match, related, state (`exists`, `missing`, `removed`), `skipIf`, `expect`, severity against exit code, and the input-mode table from `02` §6 with its "removal information" column.
- **`presets.md`:** the four presets as embedded (compare with `internal/cli/presets/*.yaml` in the docs test), what `skipIf: missing` means, the `{**pkg}` proto variant, and `expect: exists` for generated files that are not committed.
- **`reference.md`:** commands without `config migrate`; `--name-status`; explain's own flag set; the report fields per format from `03` §8; what each exit code means. It states the CLI rules that go beyond the spec: an empty `--base`, `--head`, `--files-from`, `--cwd` or `-c` is an error, `--files ""` is an empty change set, and repeated flags are rejected (as decided in Task 1).
- **`troubleshooting.md`:** real messages, each from a run: unsupported version, overlapping globs (rule 9), `--head` not checked out (exit 3), path not in the working tree, TAB line without `--name-status`, plain line with it, shallow clone, `PASS (nothing matched)`, an unexpected set-aside path. The migration section goes.

- [ ] **Step 1:** Rewrite, with markers on every example that shows output, and shrink `docsPending`.
- [ ] **Step 2: Verify.** `go test ./e2e -run TestDocs -count=1` passes and the docs build is clean. For each flag in `kyn check --help` and `kyn explain --help`, `grep -c -- '--<flag>' docs/site/reference.md` is at least 1.
- [ ] **Step 3: Commit** `docs(site): describe the v3 format, reports and errors`.

---

### Task 7: The tutorial and the patterns page

**Files:** Rewrite `docs/site/getting-started.md`. Create `docs/site/recipes/patterns.md`. Modify `mkdocs.yml` (nav).

**True afterwards:**
- **Getting started** is one `session=` exercise that a reader can paste from an empty directory: create a repository with a handler and its test, `kyn init --preset api`, preview, change only the handler (fails), touch both (passes), change the handler and delete the test (`removed by this change`), then the same change with no test at all (skipped, with an explanation of `skipIf: missing`). This is release acceptance 1 as a tutorial. It ends with `kyn explain`.
- **Patterns** has a working config, command and output for each item `06` lists: mirrored trees (`{**name}`), exclusions, a reverse rule with `excludeRelated: false`, a presence-only flag (`skipIf: absent`), and one failure for a shared changelog.
- **Patterns** also shows the five traps, each with the wrong form, what kyn prints for it, and the right form: the Python mirrored tree, one rule over `{ts,tsx}`, `__init__.py`, strict presence under `--files`, and a renamed source.

- [ ] **Step 1:** Write both pages with markers and update the nav.
- [ ] **Step 2: Verify.** `go test ./e2e -run TestDocs -count=1 -v` lists the session blocks and at least ten pattern blocks as run, and passes. The docs build is clean.
- [ ] **Step 3: Commit** `docs(site): a runnable first-run tutorial and rule patterns`.

---

### Task 8: CI and container docs, proven with a real image

**Files:** Rewrite `docs/site/ci.md`; modify `docs/site/install.md`. Create `e2e/container_test.go`. Modify `.github/workflows/ci.yml`.

**True afterwards:**
- `ci.md` recommends git mode where git and kyn run together. The container job uses the `02` §6 producer lines and `check --stdin --name-status`, with both required notes. "Existing change detector" asks for status lines and says exactly what plain paths lose. The GitHub Actions and GitLab examples keep full history. The page warns that `--head` must be the checked-out commit.
- `install.md` has the same container command, lists WinGet as available (new versions can lag while Microsoft reviews them), and has no "pending" text.
- `TestContainerRecipe` runs only when `KYN_CONTAINER_TEST=1`. It extracts the container block from `ci.md`, builds the image from the repository's `Dockerfile` (context layout `linux/<arch>/kyn`) under the exact tag the block names, and runs the block unchanged in a repository whose committed change modifies a handler and deletes its test. It proves release acceptance 2:
  1. the producer alone prints the `M` and `D` lines, asserted first;
  2. the block exits 1 with reason `removed`;
  3. with `--name-only` in the producer, exit 2 and the "not a status line" error;
  4. with a bad ref, the step fails through `pipefail`.
- The mounted files must be readable by the image's non-root user; set modes in the fixture. Also run once with a config created by `kyn init` and record the result for question 7.
- CI has a `container-acceptance` job on `ubuntu-latest` that runs this test.

- [ ] **Step 1:** Write the test, then the pages.
- [ ] **Step 2: Verify.** With Docker running: `KYN_CONTAINER_TEST=1 go test ./e2e -run TestContainerRecipe -count=1 -v` prints `--- PASS` for all four cases. Without the variable it reports `SKIP`. `actionlint .github/workflows/ci.yml` prints nothing.
- [ ] **Step 3: Commit** `docs(ci): keep deletion protection in every CI example; test the image`.

---

### Task 9: The JSON Schema

Severable (question 4).

**Files:** Create `docs/site/schema/v3.json` (served at `https://dills122.github.io/kyn/schema/v3.json`) and `internal/policy/schema_test.go`. Modify `docs/site/config.md` (editor setup).

**True afterwards:**
- The schema covers shape and enums only: top-level keys, the rule ID pattern, field names, string-or-list fields, enum values, booleans. The cross-field rules stay with the loader (`04`), and the schema's description says so.
- It is hand-written and checked against the loader. The test has a validator for just the keywords the schema uses, and fails on any other keyword, so no dependency is needed. It asserts:
  - every config the loader accepts among the presets, e2e projects and headline cases validates;
  - of the invalid corpus, the shape and enum cases fail and the cross-field cases pass, listed by name in the test, so that a new case must be classified;
  - the schema's field and enum lists equal what the loader accepts, probed one value at a time.
- The one deliberate difference is documented: the loader reads an unquoted number as a string (`message: 42`); the schema asks for quotes.

- [ ] **Step 1:** Write the failing test, then the schema.
- [ ] **Step 2: Verify.** `go test ./internal/policy -run TestSchema -count=1` passes. Deleting `untouched` from the schema's enum makes it fail and name the value.
- [ ] **Step 3: Commit** `feat(policy): publish a JSON Schema for version 3 configs`.

---

### Task 10: README, landing page and repository docs

**Files:** Modify `README.md`, `docs/overrides/home.html`, `docs/overrides/404.html`, `docs/overrides/partials/logo.html`, `mkdocs.yml` (labels), `docs/README.md`, and the historical pages. Delete `docs/migration-v1-to-v2.md`.

**True afterwards:**
- `README.md` shows the go-api policy (its handler rule), the core commands without `config migrate`, and the WinGet status as it is.
- `home.html`: both terminal tabs show the real output of the two `frontend-recipe` commands, and the YAML panel shows a config that loads. The docs test strips the tags and compares these with the binary and the loader. The steps read: change set, match, related file, rule, report. Class names in the CSS may stay.
- Each historical page in the list above opens with a banner like the one in `docs/spec.md`, linking to the site. `decisions.md` already has one; change it from planned to done, and keep what `06` requires it to say about `D` paths.
- `docs/README.md` moves `design/v3` from "Active, unapproved" to the current contract, drops the migration guide, and lists the pages by their real status.

- [ ] **Step 1:** Edit, and shrink `docsPending`.
- [ ] **Step 2: Verify.** `go test ./e2e -run TestDocs -count=1` passes; the docs build is clean; `git grep -n 'migration-v1-to-v2' -- ':!docs/superpowers' ':!docs/design'` prints nothing. Look at the landing page in a browser, light and dark, at phone and desktop width.
- [ ] **Step 3: Commit** `docs: move the README and landing page to v3; mark old pages historical`.

---

### Task 11: Release tooling and the runbook

**Files:** Modify `.goreleaser.yml`, `.github/workflows/release.yml`, `.github/workflows/ci.yml`, `e2e/release_config_test.go`, `docs/release.md`, `docs/release-notes.md`, `docs/site/release.md`. Create `scripts/smoke-v2-config.sh`.

**True afterwards:**
- **Changelog groups:** "Breaking changes" comes first and matches `^[a-z]+(\([^)]*\))?!:`. Every group has an explicit `order`. The excludes also cover scoped `test(...)` and `chore(...)`, and `docs(plans)` and `docs(design)`. A new `TestReleaseNoteGroups` applies the filters and groups, in file order, to a table of subjects, including `feat(cli)!: v3 cutover (Plan 6) (#63)`, `refactor!: x`, `feat(glob): x`, `fix: x`, `test(e2e): x` and `Round 2: x`. Snapshot mode does not render the changelog, so this test is the evidence.
- **Release header:** the first lines say that v0.2.0 reads only `version: 3` configs, that a v1 or v2 config exits 2, and how to stay on v0.1.3, with a link to the upgrade page. The "Stable CLI behavior" bullet goes. The runbook says to restore a neutral header after this release.
- **Go pin:** the newest 1.27 patch (1.27.5 today) in `release.yml`, `TestReleaseWorkflowUsesStableGoToolchain` and `docs/release.md`.
- **`scripts/smoke-v2-config.sh <kyn command>`**, or `--image <ref>` for the container: writes a v2 config in a temporary directory, runs `check`, and requires exit 2, empty stdout and the exact message from "Verified starting state". CI's `linux-smoke` job runs it against the static binary.
- **`docs/release.md`:** written for `vX.Y.Z` rather than one version; container example as in Task 8; WinGet admitted. Its post-release table has one row per channel of `install.md`: Homebrew (macOS, Linux), `go install @vX.Y.Z` and `@latest`, Scoop, WinGet, the three GHCR tags, a checksummed archive, and Fury's APT, DNF and APK. Each row has the install command, `kyn --version`, and the v2-config smoke test, with a PowerShell form for Windows. This is release acceptance 4.
- **`docs/release-notes.md`** explains the `!` marker and uses v3 examples. `docs/site/release.md` no longer names a fixed release.

- [ ] **Step 1:** Write the failing group test, then change the configuration, script and runbook.
- [ ] **Step 2: Verify.** `go test ./e2e -run 'TestRelease|TestGoReleaser' -count=1` passes; `goreleaser check` reports `1 configuration file(s) validated`; `actionlint .github/workflows/*.yml` prints nothing; `go build -o ./bin/kyn ./cmd/kyn && scripts/smoke-v2-config.sh "$PWD/bin/kyn"` exits 0, and the same script given `/bin/echo` exits non-zero.
- [ ] **Step 3: Commit** `build(release): group breaking changes; smoke-test channels with a v2 config`.

---

### Task 12: Upgrade page, changelog and release page

**Files:** Create `docs/site/upgrade.md` and `docs/site/releases/v0.2.0.md`. Modify `CHANGELOG.md`, `mkdocs.yml` (nav, `extra.release`), and every version pin.

**True afterwards:**
- **`upgrade.md`** opens with who is affected (`brew upgrade`, `:latest`, `go install @latest`), the exact error, and how to pin binary and config together on v0.1.3, per channel. Then: a v2 rule beside its v3 rewrite (the Go recipe), the full table from `06`, "Field and meaning changes to document", the changed meaning of `{name}`, removed commands and flags, and results that change with the same intent (a deleted related file now fails, `NON-BLOCKING`, one result per Terraform module). It says plainly that there is no converter.
- **`CHANGELOG.md`** has a `v0.2.0` section that leads with the break and the pin instructions, then Added, Changed, Removed, Fixed. The current Unreleased entries move into it, reworded for v3 where v3 replaced the behavior. The date reads `Unreleased` until the final step.
- **`releases/v0.2.0.md`** has the same lead, highlights, the report field changes, the measurement results of Task 3, and channel status. It says "prepared", not "verified".
- `extra.release` is `v0.2.0` with its notes path, and `TestDocsVersionPins` passes. The page exists at the URL the release header uses.

- [ ] **Step 1:** Write the pages and move the pins.
- [ ] **Step 2: Verify.** `go test ./e2e -run TestDocs -count=1` passes and the docs build is clean. `git grep -nE 'v?0\.1\.3' -- README.md docs mkdocs.yml ':!docs/superpowers' ':!docs/design'` lists only `upgrade.md`, the two release pages, and historical pages. Every row of the `06` table appears in `upgrade.md`; check them one by one.
- [ ] **Step 3: Commit** `docs(release): prepare v0.2.0`.

---

### Task 13: Acceptance

**Files:** Modify `e2e/docs_test.go` (delete `docsPending`), the roadmap (Plan 7 written and landed; close its open questions with the answers given), `docs/design/v3/notes.md` (open items 3 to 5).

- [ ] **Step 1:** Delete `docsPending` and its handling. `go test ./e2e -run TestDocs -count=1` passes.
- [ ] **Step 2:** Collect the evidence for `06`, Release acceptance, in the PR description:

| Item | Evidence |
| --- | --- |
| 1 first run | `TestPresetFirstRun`; the getting-started session |
| 2 container | `TestContainerRecipe`, locally or in the `container-acceptance` job |
| 3 stale checkout | `TestHeadIdentity`, `TestRemovalWithFilePresent`, `TestAdditionAbsent` |
| 4 upgrade | the smoke script on the snapshot binary; `upgrade.md`; **channels after the tag** |
| 5 messages | `TestLayer2`, `TestInvalidCorpusBinary`, `TestNaturalAndReverseRules` |
| 6 natural and reverse | `TestNaturalAndReverseRules` |
| 7 typed paths | `TestSuppliedPaths`, `TestWindowsSuppliedPaths` |

  Read each test against its item's wording rather than trusting this table. Add a case where one is missing.
- [ ] **Step 3:** Run the pre-tag gate: `make ci`; `go test ./... -race -count=1`; the docs build; `goreleaser check`; and, with Docker running, `GITHUB_REPOSITORY_OWNER=dills122 goreleaser release --snapshot --clean`. Expected in `dist/`: six archives, `checksums.txt`, and DEB, RPM and APK packages for two architectures. Snapshot mode publishes nothing. Run the smoke script on the snapshot's host binary.
- [ ] **Step 4: Commit** `docs(plans): close v3 Plan 7`, and open the PR, listing the answered questions and anything a reviewer must confirm.

## Final maintainer step: tag and release

Not a task, and not for an agent. When the PR is approved and `main` is green on every platform:

1. Set the date in `CHANGELOG.md` and re-check the Go pin and the credentials (`docs/release.md`, Pre-Tag Checklist).
2. Merge, wait for `main`, tag `v0.2.0` from that commit, and push the tag.
3. Work through the channel table, including the v2-config smoke test on each.
4. Change "prepared" to "verified" on the release page and restore the neutral release header.

## Not in this plan

Any new policy feature, a v2 converter, signing the Fury repositories, and updating the GitHub Actions versions that GitHub now runs on a newer Node than they target (a warning, not a failure).
