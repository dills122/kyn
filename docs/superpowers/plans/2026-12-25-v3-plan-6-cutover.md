# v3 Plan 6: Cutover Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Make the `kyn` binary a v3 binary: the CLI runs on `internal/{policy,changeset,engine,render}`, v1 and v2 are gone, and exit criteria 1–9 of `07-conformance.md` pass, those that concern the CLI against the real binary.

**Architecture:** A complete v3 command tree is built and tested in `internal/cliv3`, beside the live `internal/cli`. One task then moves it into `internal/cli` and swaps the e2e projects, so the binary changes once. The conformance suite is then written in `e2e/` against the binary. The old packages, unused since the switch, are deleted last. The CLI makes no policy decision: it validates options, loads the config, collects the change set, calls the engine and picks a renderer.

**Tech Stack:** Go 1.22, `spf13/cobra` v1.8.1, `gopkg.in/yaml.v3`, standard library tests and fuzzing. No new dependency.

**Spec:** `docs/design/v3/06-cutover.md` and `07-conformance.md` (layer 2, fixtures outside the matrix, corpus, exit criteria), `02-semantics.md` §6 to §8, `03-instances-and-reports.md` §5 to §9, `04-grammar.md` (The document, Validation). Contract data: `internal/conformance`. Roadmap: `docs/superpowers/plans/2026-12-12-v3-engine-roadmap.md`, row 6.

**Depends on:** Plan 5 (PR #62) merged to `main`. Start from a fresh branch off that commit.

## Global Constraints

- Go `1.22` floor: no range-over-func, no iterator packages. CI runs `./cmd/...` and `./internal/...` on Windows with Go 1.22.x and stable. Tests use the standard library only.
- Exit codes: `0` success, `1` rule failure or an empty run under `--fail-on-empty`, `2` usage, config, rules 9–11 and supplied input, `3` git or runtime. Take the code from `engine.ExitCode(err)` for `*policy.Error`, `*changeset.Error` and `*engine.Error`; never re-derive it.
- `explain` calls `engine.Evaluate` with `FailOnEmpty: false` and exits 0 for every result.
- Every renderer already ends its output with a newline. The CLI adds none.
- On exit 2 or 3 stdout is empty and stderr is non-empty. Diagnostics (`--verbose`) go to stderr only.
- `-ldflags -X github.com/dills122/kyn/internal/cli.{Version,Commit,Date}` must keep working (Makefile, `.goreleaser.yml`), so `version.go` stays in `internal/cli`.
- Tests must not create a file whose name contains `<`, `>`, `:`, `"`, `|`, `?`, `*`, `\` or an edge blank on Windows. Skip those rows there.
- **Goldens and `internal/conformance/data` are written by hand from the contracts.** Never record one from output. If the binary disagrees with one, stop and report which the spec supports; do not edit either to get green. The PR description names every golden it adds or changes.
- Every task ends with `gofmt -l cmd internal e2e` empty, `go vet ./...` clean, `go test ./...` green, and one commit (plus the attribution trailer the session specifies). Never `git stash`.
- Site docs, recipes, README, CHANGELOG and presets docs are Plan 7. Do not touch them.

## Review Focus

1. **An empty shell variable.** `--files "$CHANGED"` or `--base "$BASE"` with an empty value must not fall through to automatic git mode and check something else. Task 4.
2. **`--name-status` with no stream.** `kyn check --name-status` in a git repository must be a usage error, not a silent git-mode run. Task 4.
3. **A report that cannot be written** (full disk, closed descriptor) must exit 3, not 0 with truncated JSON. Task 5.
4. **A v2 config anywhere v3 now runs**, including outside a git repository with no input flags: the user sees the version message, not an input-mode error. Tasks 4 and 5.
5. **A config outside `--cwd`** (`-c ../shared/kyn.config.yaml`): errors and Checkstyle must never print an absolute path. Task 4.

## Decisions this plan makes where the spec is silent

The PR description lists these for the reviewer.

1. **`check --summary-only --format text`** is the text report without its `Instance:` blocks: headline, counts line, then `Set aside:`, `Without instances:`, `Flags:` and `Input:` by their normal rules. This mirrors JSON, where it is "the same object without `results`". With `--show-passes`, `--summary-only` wins.
2. **`--summary-only` with `--dry-run-resolve` is exit 2.** `03` §8 defines no reduced preview. `--summary-only` with `sarif`, `rdjson` or `checkstyle` stays exit 2, as in v2.
3. **A flag that is given selects its mode, even when its value is empty.** `--files ""` is an empty change set, like empty stdin. `--files-from ""` is exit 2. An empty `--base` or `--head` is exit 2. v2 treated all of them as absent.
4. **`--name-status` needs `--files-from` or `--stdin`.** With `--files`, git refs or automatic mode it is exit 2.
5. **Order of checks:** options, `--cwd`, config, input mode (automatic git detection), change set, resolution. The config comes before git detection so that a v2 config always gets the version message.
6. **Config discovery is v2's:** `kyn.config.yaml`, `kyn.config.yml`, `.kyn.yaml`, `.kyn.yml`, in that order, under `--cwd`. A relative `-c` or `--files-from` path is relative to `--cwd`.
7. **The displayed config path** (errors, Checkstyle, `--verbose`) is slash-separated and relative to `--cwd`, or the base name when the file is outside. `03` §8 says this for Checkstyle; the same rule is used everywhere. The comparison is lexical.
8. **Error prefixes.** `*policy.Error` already starts with `invalid config: `. Change-set and engine errors print exactly as the packages return them, with no prefix. Option errors start with `invalid options: `.
9. **Automatic git mode keeps v2's rules:** used when no input is selected, no `--strict-input-mode`, and `--cwd` is inside a worktree; `KYN_BASE_REF` (default `origin/main`) and `KYN_HEAD_REF` (default `HEAD`).
10. **`--verbose`** writes one line to stderr for `check`, `explain` and the preview: `config=%s rules=%d changed=%d removed=%d dropped=%d instances=%d inputMode=%s autoMode=%t`. For the text preview it also lists the files (`03` §8).
11. **Output is buffered** and written once. A write error is exit 3, `cannot write output: <error>`, and replaces a rule-failure exit.
12. **The e2e `-update` flag is removed.** `07` allows it only after a reviewed contract change, and a hand-written golden never needs it.
13. **Preset text is the `06` YAML blocks verbatim** with the `# <name>` line replaced by `version: 3` and a blank line.
14. **The recipe check** treats a fenced `bash` block as a copy when it contains `git`, `diff`, `--name-status` and `kyn check`. It covers `README.md`, `e2e/README.md` and `docs/`, except `docs/superpowers/`, plus the `Example` text of `check` and `explain` with its two-space indent removed. Rejecting leftover `--name-only` examples starts in Plan 7, which rewrites those pages.

## Open questions for the maintainer

The tasks follow the recommendation in each case.

1. **Releases between Plans 6 and 7.** After this merges, `main` builds a v3 binary while the site and README describe v2. *Recommended:* cut no tag until Plan 7 lands, and release as `v0.2.0` with the break leading the notes.
2. **The optional last v2 patch** (`06`, order of work, step 9: v2 naming the Kyn release that reads `version: 3`). It can only be built from v2 code. *Recommended:* skip it, but keep a `v2-maintenance` branch at the commit before this merge so the choice stays open. Only the maintainer creates it.
3. **Decision 3** changes what an empty `--files`, `--base` or `--head` does, beyond the spec's list of breaks. *Recommended:* accept; it fails closed.
4. **Related-shape cost** (roadmap, Known bounds). Wiring the CLI exposes it: a template such as `{dir}/{a}-{b}-{c}-{b}-{a}.ts` on a 1,000-character `--stdin` path takes seconds. *Recommended:* not in this plan; add the load-time limit as its own spec change before the release.
5. **JSON Schema** (`04`, "A schema ships once this grammar freezes"). No roadmap row owns it. *Recommended:* add it to Plan 7.

## File Structure

| File | Responsibility |
| --- | --- |
| `internal/changeset/repo.go` | `IsGitRepository`, v3's version of the check in `internal/changes` |
| `internal/render/text.go` | gains `CheckTextSummary` |
| `internal/cliv3/` → `internal/cli/` in Task 6 | the v3 CLI, below |
| `options.go` | `options`, option validation, input-mode selection |
| `config.go` | config discovery, reading, displayed path |
| `run.go` | `prepare`: options to a resolved run; `--verbose` line; buffered output |
| `execute.go` | `Execute`, `run`, error-to-exit mapping, root command |
| `check.go`, `explain.go`, `init.go`, `flags.go`, `version.go` | commands and shared flags |
| `presets.go`, `presets/*.yaml` | embedded starter configs |
| `e2e/harness_test.go` | trees, repositories, JSON decoding for the binary tests |
| `e2e/{layer1,fixtures,layer2,supplied,recipe,determinism,corpus,windows}_test.go` | conformance against the binary |

## Task order and parallelism

| Group | Tasks | Condition |
| --- | --- | --- |
| A, parallel | 1, 2, 3 | disjoint files |
| B, serial | 4, then 5, then 6 | 4 needs 1; 5 needs 2 and 4; 6 needs 3 and 5 |
| C | 7 | needs 6; produces the e2e harness |
| D, parallel | 8, 9, 10, 11 | need 7 (11 needs only 6); disjoint files |
| E | 12 | last |

Parallel tasks each need their own worktree, or must commit one at a time: they share one index otherwise.

---

### Task 1: Library gaps — repository detection and the text summary

**Files:**
- Create: `internal/changeset/repo.go`, `internal/changeset/repo_test.go`
- Modify: `internal/render/text.go`, `internal/render/text_test.go`

**Interfaces:**
- Consumes: `runGit(cwd string, args ...string) (stdout, stderr string, err error)`, `gitErr(path, msg string) *Error` and `failDetail(stderr string, err error) string` in `internal/changeset`; `(*textWriter).tail` in `internal/render`.
- Produces:
  - `func changeset.IsGitRepository(cwd string) (bool, error)`. The error is an `*Error` with `Exit: 3` and message `cannot inspect the git repository: <detail>`.
  - `func render.CheckTextSummary(w io.Writer, r *engine.Run) error`.

- [ ] **Step 1: Write the failing tests.**
  - `TestIsGitRepository`, table: a `testrepo` root gives `true`; its subdirectory `sub` (created on disk) gives `true`; a plain `t.TempDir()` gives `false, nil`; a temp directory holding a **file** `.git` with content `gitdir: nowhere` gives an `*Error` with `Exit == 3`; a repository with `t.Setenv("GIT_CONFIG_COUNT", "not-a-number")` gives exit 3; a repository with `t.Setenv("PATH", "")` gives exit 3 (git not found).
  - `TestCheckTextSummary`: build the scenario with `scenarioRun(t, goldenOpt{Command: "check"})`. The output is exactly:

```text
FAIL
Rules: 1 evaluated, 0 passed, 1 failed, 0 info; Skipped: 1
Set aside: go-test internal/orders/refund_handler_test.go
Without instances: changelog
Input: git (removal information: yes)
```

    Also: `failWriter{}` gives its error; and for each existing `Renderings()`-style run, `CheckTextSummary` equals `CheckText` with every line from an `Instance:` line through its following blank line removed.
- [ ] **Step 2: Run them.** `go test ./internal/changeset ./internal/render -run 'TestIsGitRepository|TestCheckTextSummary' -count=1`. Expected: FAIL, undefined.
- [ ] **Step 3: Implement.** `IsGitRepository` runs `git rev-parse --is-inside-work-tree` and is true when trimmed stdout is `true`. When git ran and exited non-zero, walk up from `cwd` looking for a `.git` entry: none found means `false, nil`; found means the error. Port the walk from `internal/changes/git_command.go` (`hasGitRepositoryMarker`). Any other failure is the error. In `render`, share the counts line and tail between `CheckText` and `CheckTextSummary`; `CheckText`'s signature does not change.
- [ ] **Step 4: Run** `go test ./... -count=1`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(changeset,render): repository detection and the text summary`.

---

### Task 2: The four v3 presets

**Files:**
- Create: `internal/cliv3/presets.go`, `internal/cliv3/presets_test.go`, `internal/cliv3/presets/{web-ui,api,proto,iac}.yaml`
- Modify: `.gitattributes` (add `internal/cliv3/presets/** text eol=lf`, so the embedded bytes are the same on Windows)

**Interfaces:**
- Produces, in package `cliv3`:
  - `func presetNames() []string`, always `["api", "iac", "proto", "web-ui"]`.
  - `func presetConfig(name string) ([]byte, error)`. Unknown name: `invalid --preset "x"; expected one of api, iac, proto, web-ui`.

- [ ] **Step 1: Write the failing tests.**
  - `TestPresetsMatchSpec`: read `../../docs/design/v3/06-cutover.md`, take the `yaml` block whose first line is `# <name>`, replace that line with `version: 3\n`, and require byte equality with `presetConfig(name)`. The result starts `version: 3\n\nrules:\n`. Require exactly four such blocks.
  - `TestPresetsLoad`: `policy.Parse("kyn.config.yaml", b)` succeeds, and the sorted rule IDs are: `api` → `handler-test, handler-test-bare, service-test, service-test-bare`; `iac` → `module-readme`; `proto` → `proto-gen`; `web-ui` → `story-sync, tests-sync`. Every rule has `SkipIf == "missing"`. `module-readme` and `tests-sync` have severity `warn`; the rest `error`.
  - `TestPresetRulesHaveComments`: the line before each rule ID line is a `  # ` comment (`06`, preset rule 3).
  - `TestPresetUnknown`: the exact error above.
- [ ] **Step 2: Run** `go test ./internal/cliv3 -count=1`. Expected: FAIL to compile.
- [ ] **Step 3: Implement.** Copy the four blocks from `06-cutover.md` into the YAML files. Embed them with `//go:embed presets/*.yaml`.
- [ ] **Step 4: Run** `go test ./... -count=1`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(cliv3): v3 starter presets`.

---

### Task 3: Hand-written v3 e2e projects, staged beside the v2 ones

The author of this task must not run any v3 renderer to produce a golden. Task 6 is the first time these are compared with output.

**Files:**
- Create: `e2e/projects-v3/{angular-storybook,frontend-recipe,go-api,terraform-iac}/`, each with the current project's source files copied unchanged (`git ls-files e2e/projects/<p>`, minus `kyn.config.yaml`, `scenarios.json`, `testdata/`), plus a new config, scenarios and goldens
- Create: `e2e/projects_v3_test.go` (deleted in Task 6)

**Interfaces:**
- Produces: a directory that Task 6 renames to `e2e/projects`. The `scenario` JSON fields are unchanged.

**Configs.** Each starts `version: 3`, a blank line, `rules:`.

```yaml
# angular-storybook
  # A changed component needs its existing story touched.
  storybook-sync:
    match: "libs/**/{name}.component.{ts,html}"
    related: "{dir}/{name}.stories.ts"
    expect: touched
    skipIf: missing
    message: "Component changed but story did not"
  # A component that has a Figma sidecar raises a flag.
  figma-publish-required:
    match: "libs/**/{name}.component.{ts,html}"
    related: "{dir}/figma.{name}.json"
    expect: none
    skipIf: absent
    severity: info
    flags: [figmaPublishRequired]
    message: "Figma publish may be required"
# frontend-recipe
  # A changed component needs its existing story touched.
  story-sync:
    match: "src/**/{name}.component.{ts,html}"
    related: "{dir}/{name}.stories.ts"
    expect: touched
    skipIf: missing
    message: "Component changed but its existing story did not."
  # A component that has a Figma sidecar raises a flag.
  design-review-signal:
    match: "src/**/{name}.component.{ts,html}"
    related: "{dir}/figma.{name}.json"
    expect: none
    skipIf: absent
    flags: [designReviewRequired]
    message: "A component with a Figma sidecar changed."
# go-api
  # A changed handler needs its existing test touched.
  handler-tests-sync:
    match: "internal/**/{name}_handler.go"
    related: "{dir}/{name}_handler_test.go"
    expect: touched
    skipIf: missing
    message: "Handler changed but its test file did not."
  # A changed service needs its existing test touched.
  service-tests-sync:
    match: "internal/**/{name}_service.go"
    related: "{dir}/{name}_service_test.go"
    expect: touched
    skipIf: missing
    message: "Service changed but its test file did not."
# terraform-iac
  # A changed module needs its existing README touched (advisory).
  terraform-docs-sync:
    match: "terraform/**/*.tf"
    related: "{dir}/README.md"
    expect: touched
    skipIf: missing
    severity: warn
    message: "Terraform module changed but module README did not."
```

**Scenarios.** Names, args, exits and golden names stay as they are today, except:
- `frontend-recipe/documented-story-not-updated-command` `contains`: `Instance: story-sync src/ui/button/button`, `Related:  src/ui/button/button.stories.ts (exists)`, `Reason:   not touched`, `Flags: designReviewRequired`.
- `frontend-recipe/documented-story-updated-command` keeps its three `contains` strings and adds `"headline": "PASS"`.

**Text goldens**, exact:

`angular-storybook/testdata/story-not-updated-fails.golden`

```text
FAIL
Instance: figma-publish-required libs/ui/button/button
  Status:   info (info)
  Source:   libs/ui/button/button.component.html
            libs/ui/button/button.component.ts
  Related:  libs/ui/button/figma.button.json (exists)
  Message:  Figma publish may be required
  Flags:    figmaPublishRequired

Instance: storybook-sync libs/ui/button/button
  Status:   fail (error)
  Source:   libs/ui/button/button.component.html
            libs/ui/button/button.component.ts
  Related:  libs/ui/button/button.stories.ts (exists)
  Expected: touched
  Reason:   not touched
  Message:  Component changed but story did not

Rules: 2 evaluated, 0 passed, 1 failed, 1 info; Skipped: 0
Flags: figmaPublishRequired
Input: paths (no removal information)
```

`go-api/testdata/handler-and-test-changed.golden`

```text
PASS
Instance: handler-tests-sync internal/order/order
  Status:   pass (error)
  Source:   internal/order/order_handler.go
  Related:  internal/order/order_handler_test.go (exists)

Rules: 1 evaluated, 1 passed, 0 failed, 0 info; Skipped: 0
Without instances: service-tests-sync
Input: paths (no removal information)
```

`terraform-iac/testdata/module-changed-readme-not-updated-warns-only.golden`; `strict-warn-policy-blocks.golden` is identical except that its first line is `FAIL`:

```text
NON-BLOCKING
Instance: terraform-docs-sync terraform/network
  Status:   fail (warn)
  Source:   terraform/network/main.tf
  Related:  terraform/network/README.md (exists)
  Expected: touched
  Reason:   not touched
  Message:  Terraform module changed but module README did not.

Rules: 1 evaluated, 0 passed, 1 failed, 0 info; Skipped: 0
Input: paths (no removal information)
```

**JSON goldens.** Write each with two-space indentation, one key or element per line, `[]` for an empty list, and the key order of `03` §8 (the layout of `internal/conformance/data/render/*.out`). The values, compacted:

```json
// angular-storybook/story-updated-passes
{"ok":true,"headline":"PASS","inputMode":"paths","removalInfo":false,
 "summary":{"evaluated":2,"passed":1,"failed":0,"info":1,"skipped":0,"errors":0,"warnings":0,"empty":false},
 "flags":["figmaPublishRequired"],"rulesWithoutInstances":[],"setAside":[],"results":[
 {"ruleId":"figma-publish-required","instanceName":"libs/ui/button/button","status":"info","severity":"info","message":"Figma publish may be required","sources":["libs/ui/button/button.component.html","libs/ui/button/button.component.ts"],"related":"libs/ui/button/figma.button.json","relatedState":"exists","touched":false,"flags":["figmaPublishRequired"]},
 {"ruleId":"storybook-sync","instanceName":"libs/ui/button/button","status":"pass","severity":"error","sources":["libs/ui/button/button.component.html","libs/ui/button/button.component.ts"],"related":"libs/ui/button/button.stories.ts","relatedState":"exists","touched":true,"flags":[]}]}
// angular-storybook/dry-run-resolve
{"inputMode":"paths","removalInfo":false,"changedCount":1,"changedFiles":["libs/ui/button/button.component.ts"],"removedFiles":[],"droppedFiles":[],"matchedInstances":2,"rules":[
 {"ruleId":"figma-publish-required","matchedInstances":1,"setAside":[],"instances":[{"instanceName":"libs/ui/button/button","sources":["libs/ui/button/button.component.ts"],"related":"libs/ui/button/figma.button.json","relatedState":"exists"}]},
 {"ruleId":"storybook-sync","matchedInstances":1,"setAside":[],"instances":[{"instanceName":"libs/ui/button/button","sources":["libs/ui/button/button.component.ts"],"related":"libs/ui/button/button.stories.ts","relatedState":"exists"}]}]}
// terraform-iac/module-and-readme-updated-passes
{"ok":true,"headline":"PASS","inputMode":"paths","removalInfo":false,
 "summary":{"evaluated":1,"passed":1,"failed":0,"info":0,"skipped":0,"errors":0,"warnings":0,"empty":false},
 "flags":[],"rulesWithoutInstances":[],"setAside":[],"results":[
 {"ruleId":"terraform-docs-sync","instanceName":"terraform/network","status":"pass","severity":"warn","sources":["terraform/network/main.tf"],"related":"terraform/network/README.md","relatedState":"exists","touched":true,"flags":[]}]}
```

`go-api/handler-changed-test-missing-from-changeset` (SARIF) follows the `03` §8 SARIF example: two driver rules (`handler-tests-sync`, `service-tests-sync`) whose `shortDescription` is the message, with no `fullDescription`, level `error`; one result with message `Handler changed but its test file did not. (instance: internal/order/order, not touched)`, location `internal/order/order_handler.go`, related location `internal/order/order_handler_test.go` with message `related file (exists)`, and properties `instanceName: internal/order/order`, `reason: not_touched`, `relatedState: exists`, `related`, `sources`, `severity: error`.

- [ ] **Step 1: Write `e2e/projects_v3_test.go`** with `TestStagedProjects`: for each directory, `policy.Parse` accepts the config; `scenarios.json` decodes into `[]scenario` with `DisallowUnknownFields`; every `golden` file exists and every golden is referenced; every JSON golden (first byte `{`) decodes and equals itself re-indented by `json.Indent(…, "", "  ")` plus a newline.
- [ ] **Step 2: Run** `go test ./e2e -run TestStagedProjects -count=1`. Expected: FAIL, no `projects-v3`.
- [ ] **Step 3: Write the files.** Total: 4 configs, 4 scenario files, 8 goldens.
- [ ] **Step 4: Run** `go test ./... -count=1`. Expected: PASS.
- [ ] **Step 5: Commit** `test(e2e): hand-written v3 project contracts`.

---

### Task 4: Options, config loading and change-set input (`internal/cliv3`)

**Files:**
- Create: `internal/cliv3/options.go`, `config.go`, `run.go` and their `_test.go` files

**Interfaces:**
- Consumes: `changeset.IsGitRepository` (Task 1); `changeset.FromGit(cwd, base, head string) (Set, error)`; `changeset.FromSupplied(Input) (Set, error)`; `policy.Parse(path string, src []byte) (*Policy, error)`; `engine.Resolve(p, set, opt)`.
- Produces:

```go
const ( ExitOK = 0; ExitRuleFailure = 1; ExitUsage = 2; ExitRuntime = 3 )

type codedError struct { code int; msg string } // Error() returns msg
func usageError(format string, args ...any) error   // code 2
func runtimeError(format string, args ...any) error // code 3

// given records which input flags were set on the command line, whatever
// their value (cobra's Flags().Changed).
type given struct{ Files, FilesFrom, Base, Head bool }

type options struct {
    ConfigPath, FilesCSV, FilesFrom, Base, Head, Cwd, Format, FailOn string
    Stdin, NameStatus, StrictInput, FailOnEmpty, SummaryOnly, DryRun, ShowPasses, Verbose bool
    Given given
}
type inputMode int
const ( inputAuto inputMode = iota; inputFiles; inputStream; inputGit )

func (o options) validate(command string) (inputMode, error)       // touches nothing outside o
func resolveCWD(cwd string) (string, error)                         // as v2
func loadPolicy(cwd, explicit string) (p *policy.Policy, shown string, err error)
func displayPath(cwd, abs string) string                            // Decision 7

type prepared struct {
    ConfigPath string // displayed
    Auto       bool
    Policy     *policy.Policy
    Resolution *engine.Resolution
    Options    engine.Options
}
func prepare(o options, command string, stdin io.Reader) (*prepared, error)
func (p *prepared) verbose(w io.Writer) // Decision 10
func writeOutput(w io.Writer, render func(io.Writer) error) error   // Decision 11
```

`prepare` follows Decision 5. For `explain` it sets `engine.Options.FailOnEmpty` to false.

- [ ] **Step 1: Write the failing tests.**
  - `TestValidate`, table. Each error is `usageError` and the text below follows `invalid options: `:

| Options (format `text`, fail-on `error` unless given) | Mode or error |
| --- | --- |
| none | `inputAuto` |
| none, `--strict-input-mode` | v2's `invalid input mode: expected exactly one mode, observed none.` text, three lines |
| `--files a.go`; `--files ""` | `inputFiles` |
| `--files-from x`; `--files-from -`; `--stdin` | `inputStream` |
| `--files-from ""` | `--files-from needs a path, or - for stdin` |
| `--base a --head b` | `inputGit` |
| `--base a`; `--base "" --head HEAD`; `--base "" --head ""` | v2's `invalid git input mode: expected both --base and --head, observed base="" head="HEAD".` text with the observed values |
| `--files a.go --stdin` | v2's `observed multiple (files + stdin)` text |
| `--stdin --files-from -` | `observed multiple (files-from + stdin)` |
| `--name-status --stdin`; `--name-status --files-from x` | `inputStream` |
| `--name-status` alone, with `--files a.go`, or with both refs | `--name-status applies only to --files-from and --stdin` |
| `check --format xml` | `invalid --format "xml"; expected text\|json\|sarif\|rdjson\|checkstyle` |
| `explain --format sarif` (and `rdjson`, `checkstyle`) | `invalid --format "sarif"; explain supports text\|json` |
| `--fail-on info` | `invalid --fail-on "info"; expected error\|warn` |
| `--dry-run-resolve --format sarif` | `--dry-run-resolve does not support --format sarif; use text or json` |
| `--summary-only --format sarif` | `--summary-only supports only text or json; format sarif requires per-rule diagnostics` |
| `--summary-only --dry-run-resolve` | `--summary-only does not apply to --dry-run-resolve` |

  - `TestLoadPolicy`: each default name is found, and the earlier name wins when two exist; none gives `invalid config: config file not found (searched: kyn.config.yaml, kyn.config.yml, .kyn.yaml, .kyn.yml)`; `-c nope.yaml` gives `invalid config: config file not found: nope.yaml`; `-c <directory>` gives exit 2 and no absolute path in the message; `-c ./kyn.config.yaml` and an absolute path under cwd both show `kyn.config.yaml`; `-c .kyn/k.yaml` shows `.kyn/k.yaml`; a config in a sibling directory shows its base name, and a parse error in it does not contain the temp directory's path.
  - `TestPrepareOrder`: a v2 config (`version: 2`, list-valued `rules`) in a non-repository with no input flags gives exactly `invalid config: kyn.config.yaml:1:1: this kyn reads config version 3; the file says 2; run a kyn release that reads version 2`, exit 2; the same with a valid config gives exit 2 beginning `invalid options: auto input mode unavailable`; `--cwd nope` gives exit 2 beginning `invalid --cwd: `; a bad `--format` is reported before a missing `--cwd`.
  - `TestPrepareInput`:
    - `--files ""` and a stream of `""`: mode `paths`, no touched path.
    - `--stdin` and `--files-from -` with the same bytes, good and bad, give deeply equal sets and identical error strings (both use `Source: "stdin"`).
    - `--files-from list.txt` is read relative to `--cwd`; a missing file is exit 2, `cannot open --files-from list.txt: ` plus the errno text, with no absolute path.
    - `--name-status` with `D\ta_test.go\n` and `M\ta.go\n` gives mode `name-status` and `RemovalInfo` true.
    - Automatic mode in a `testrepo` with `refs/remotes/origin/main` gives mode `git` and `Auto` true. `KYN_BASE_REF=<sha>` overrides the base. `KYN_HEAD_REF=<older sha>` is exit 3 and contains `check out the head`. `GIT_CONFIG_COUNT=not-a-number` is exit 3.
    - `--base nope --head HEAD` is exit 3, starting `cannot resolve --base nope: `.
    - A rule 9 configuration (`conformance.Invalid()` case `r9-overlap`) returns its exact `Stderr`, exit 2.
    - `explain` with `FailOnEmpty: true` in the options yields `Options.FailOnEmpty == false`.
  - `TestVerboseLine`: on the headline case `pass`, `config=kyn.config.yaml rules=1 changed=2 removed=0 dropped=0 instances=1 inputMode=paths autoMode=false` and a newline.
  - `TestWriteOutput`: a failing writer gives exit 3 and `cannot write output: `; a render function that fails after writing leaves the destination empty.
- [ ] **Step 2: Run** `go test ./internal/cliv3 -count=1`. Expected: FAIL to compile.
- [ ] **Step 3: Implement.** Pass `changeset.IsWindows` as `Input.Windows`. Give `FromSupplied` an empty reader for `--files ""`, because it rejects `Files == ""` with no stream. OS errors show only the errno text (unwrap `*fs.PathError`). Copy v2's messages from `internal/cli/check.go`.
- [ ] **Step 4: Run** `go test ./... -count=1`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(cliv3): options, config loading and change-set input`.

---

### Task 5: The v3 commands (`internal/cliv3`)

**Files:**
- Create: `internal/cliv3/execute.go`, `check.go`, `explain.go`, `init.go`, `flags.go`; tests `execute_test.go`, `conformance_test.go`, `init_test.go`, `flags_test.go`
- Create: `internal/cliv3/version.go`, `version_test.go`: byte copies of the `internal/cli` files with the package name changed. Task 6 drops them.

**Interfaces:**
- Consumes: everything Tasks 1, 2 and 4 produce; the nine `render` functions.
- Produces:
  - `func Execute() int`: `run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)`.
  - `func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int`. Pass cobra a non-nil slice: with nil it reads `os.Args`.
  - `func newRootCommand() *cobra.Command` with `check`, `explain`, `init` and `version`. There is no `config` command.

**Behavior:**
- Exit mapping: `codedError` gives its code; an error that is `*policy.Error`, `*changeset.Error` or `*engine.Error` gives `engine.ExitCode(err)`; any other error comes from cobra and gives 2. A non-empty message is written to stderr with one newline.
- `check` picks the preview, then the format, then `CheckText` or `CheckTextSummary`; the exit is `Run.Exit` or `Preview.Exit`. `Checkstyle` receives the displayed config path. `PreviewText` receives `--verbose`.
- Shared flags on `check` and `explain`: `-c/--config`, `-f/--files`, `--files-from`, `--stdin`, `--name-status`, `--base`, `--head`, `--strict-input-mode`, `--cwd`, `--verbose`, `-o/--format`, `--fail-on`. Only `check` has `--fail-on-empty`, `--summary-only`, `--dry-run-resolve` and `--show-passes`.
- Help text: `check` is `Evaluate changed files against the configured rules`; `explain` is `Show why each rule passed, failed or was skipped`. Flag texts: `--name-status` `Read git diff --name-status lines from --files-from or --stdin`; `--fail-on-empty` `Fail if no rule matches a changed file`; `--dry-run-resolve` `Resolve rules and related paths only; evaluate nothing`; `explain --fail-on` `Severity threshold for the text headline: error|warn`. The `check` example contains the `02` §6 recipe, each line indented two spaces, and the git-mode form `kyn check --base origin/main --head HEAD`. `--files` is described as a local quick try that has no deletion protection.
- `init` keeps v2's flags, path handling, quoting, `--force` rule and next steps. The help says it writes a version 3 config. Step 1 of the next steps reads `  1. Review %s and adjust its match globs and related paths.`

- [ ] **Step 1: Write the failing tests.** All call `run`.
  - `TestRenderingGoldens`: build the scenario from `conformance.Scenario()` in a `testrepo` (write `base` and the config, commit, set `ref`, apply `head`, commit). For every `conformance.Renderings()` entry, `run(append(Args, "--cwd", dir))` gives `Stdout` byte for byte and `Exit`, and stderr is empty. Run every `conformance.Empty()` entry the same way with `README.md` on disk.
  - `TestHeadlineCorpus`: each `conformance.Headlines()` case as its doc comment says: with `--format json` the `ok` and `headline`, and as given the first line of stdout and the exit.
  - `TestInvalidCorpus`: each `conformance.Invalid()` case has its `Exit`, empty stdout, and `Stderr` as the first line of stderr. Repeat each with `explain` in place of `check`, and with `--dry-run-resolve` added.
  - `TestSummaryOnly`: on the scenario, `--summary-only` prints the five lines of Task 1, exit 1; adding `--show-passes` changes nothing; `--summary-only --format json` equals the `check-json` golden without its `results` key.
  - `TestExplainExit`: the scenario exits 0; the headline case `fail-empty-guard`, run as `explain` without the guard, exits 0 and prints `PASS (nothing matched)`; `explain --fail-on-empty` and `explain --summary-only` exit 2 with `unknown flag: --fail-on-empty` and `unknown flag: --summary-only`.
  - `TestPreviewFailOnEmpty`: `--dry-run-resolve --fail-on-empty` exits 1 with no instance and still prints every rule at 0; an all-skipped run with `--fail-on-empty` exits 0.
  - `TestRemovedCommand`: `config migrate` exits 2 and stderr contains `unknown command "config"`.
  - `TestWriteFailure`: a stdout that errors gives exit 3 for a passing `check`, a failing `check`, `explain` and the preview.
  - `TestVerboseGoesToStderr`: for `check`, `explain` and the preview with `--format json --verbose`, stdout is valid JSON and stderr starts `config=`. For the text preview stdout contains `Changed files: `.
  - `TestHelp`: no help screen, command summary, flag text or example, over the whole tree, contains (as a word) `family`, `families`, `kin` or `migrate`, or the strings `version 2` or `--name-only`. Every example line is indented (port `TestCommandExamplesAreUniformlyIndented`, `TestDedentExample`). The `check` example, with two leading spaces removed per line, contains the `bash` block of `../../docs/design/v3/02-semantics.md`.
  - `init`: port `TestExecuteInitCreatesConfig`, `…ExistingWithoutForceFails`, `…SupportedPresets` (compare the file with `presetConfig`), `…InvalidPresetFails` and `TestInitSuggestsReviewAndDryRun` from `internal/cli`, with the new step 1 text.
- [ ] **Step 2: Run** `go test ./internal/cliv3 -count=1`. Expected: FAIL to compile.
- [ ] **Step 3: Implement** the files. Port `init.go`, `flags.go` and the root command from `internal/cli`, changing only what is listed above.
- [ ] **Step 4: Run** `go test ./... -count=1`. Expected: PASS. A golden mismatch here is a wiring bug or a spec question, never a reason to edit the golden.
- [ ] **Step 5: Commit** `feat(cliv3): check, explain, init and the root command`.

---

### Task 6: Switch the binary to v3

This is the one contract event. It adds no behavior.

**Files:**
- Delete: everything in `internal/cli` except `version.go` and `version_test.go`; `internal/cliv3/version.go`, `version_test.go`; `e2e/projects`; `e2e/projects_v3_test.go`
- Move: `internal/cliv3/*` to `internal/cli/`; `e2e/projects-v3` to `e2e/projects`
- Modify: `.gitattributes` (`internal/cli/presets/**`), `e2e/e2e_test.go`, `e2e/workflows_test.go`
- Unchanged: `cmd/kyn/main.go`, `internal/{config,changes,family,matcher,rules,report}` (unused from here; Task 12 deletes them)

**Interfaces:**
- Produces: the `kyn` binary is v3. `runKyn(t, dir, args) (stdout, stderr string, exitCode int)`, `runKynStdin(t, dir, args, stdin)` and `assertGolden(t, project, name, got)` keep their signatures.

- [ ] **Step 1: Edit the e2e tests first**, so they fail against the v2 binary.
  - `e2e_test.go`: remove `updateGolden` and its use in `assertGolden`, and the `-update` text in the package comment. Say instead that goldens are written by hand from `03` §8.
  - `workflows_test.go`: delete `TestE2EMigrateV1ToV2PreservesBehavior` and `copyProjectFixture`.
  - `TestE2EPresetBootstrap`: also require `"matchedInstances": 0` and `"droppedFiles": []`.
  - `TestE2EEmptyInputUsesFailOnEmptyPolicy`: without the guard, `"ok": true`, `"headline": "PASS"`, `"empty": true`, exit 0; with it, `"ok": false`, `"headline": "FAIL"`, `"results": []`, exit 1.
  - `TestE2ERejectsChangedPathOutsideCWD`: exit 2 and stderr `--files:1: ../outside.ts: a segment is ".."` plus a newline.
- [ ] **Step 2: Swap the projects** with `git rm -r` and `git mv`, then run `go test ./e2e -count=1`. Expected: FAIL (the binary is v2).
- [ ] **Step 3: Move the package** with `git rm` and `git mv`, change `package cliv3` to `package cli`, and update `.gitattributes`. `grep -rn cliv3 . --exclude-dir=.git --exclude-dir=docs --exclude-dir=.superpowers` must print nothing.
- [ ] **Step 4: Run** `go test ./... -count=1`. Expected: PASS, including `TestE2EProjects` with Task 3's goldens untouched and `TestInitGuidanceRunsInDeclaredShell`. If a golden differs, stop and report the diff.
- [ ] **Step 5: Check the build metadata.** `make build && ./bin/kyn --version` prints a version other than `dev`. `./bin/kyn check -c testdata/angular/kyn.config.yaml --files a` exits 2 with `the file says 1`.
- [ ] **Step 6: Commit** `feat(cli)!: switch kyn to the v3 configuration format`.

---

### Task 7: Binary harness, layer 1 and the fixtures outside the matrix

**Files:**
- Create: `e2e/harness_test.go`, `e2e/layer1_test.go`, `e2e/fixtures_test.go`

**Interfaces:**
- Consumes: `testrepo` (`New`, `Write`, `Remove`, `Rename`, `Symlink`, `Commit`, `Ref`, `Checkout`, `Git`, `Dir`); `conformance.Layer1Git()`, `Layer1Plain()`, `RuleTable()`, `Scenario()`.
- Produces, for Tasks 8 to 10:

```go
func writeTree(t *testing.T, dir string, paths ...string)  // each file holds its own path; parents created
func writeConfig(t *testing.T, yaml string) string         // absolute path in its own temp dir, for -c
func scenarioRepo(t *testing.T) *testrepo.Repo             // the 03 §8 scenario, config committed
func ruleYAML(id string, fields ...string) string          // "version: 3\nrules:\n  <id>:\n" + "    <field>\n"...
type jsonResult struct { /* every check and explain result key, incl. Why and Trace */ }
type jsonReport struct { /* every check and explain envelope key; OK *bool, Summary *struct */ }
type jsonPreview struct { /* every preview key */ }
func decode(t *testing.T, stdout string, v any)            // DisallowUnknownFields, no trailing data
```

Git never detects a rename of an empty file, and equal contents can pair the wrong files. Give every file in a git fixture distinct, non-empty content, and assert `git diff --name-status` where a row depends on a rename.

- [ ] **Step 1: Write `TestLayer1Binary`.** One repository per git row, one directory per plain row, as `internal/conformance/data/README.md` describes. `a.txt` has three lines so the rename is detected; the base is `refs/remotes/origin/main`. For each of the 95 and 76 cells, run `check` and `explain` with `--format json` and require one result with the cell's status, reason, message (absent when empty) and flags; the cell's exit for `check` and 0 for `explain`; `ok == (exit == 0)`; and the `explain` result equal to the `check` result once `why` and `trace` are removed. Fail unless 95 and 76 cells ran. Use `t.Parallel()` in the cells.
- [ ] **Step 2: Write the fixtures of `07`, "Fixtures outside the matrix"**, with the rule `go-test` (`match: "**/{name}.go"`, `related: "{dir}/{name}_test.go"`, `expect: touched`, plus `skipIf: missing` where stated):

| Test | Setup | Expected |
| --- | --- | --- |
| `TestHeadIdentity` | the three commits of `02` §6; `skipIf: missing` | from the oldest checkout with `--base <base> --head <head>`: exit 3, stderr `--head <head> is <7 chars> but the working tree is at <7 chars>; check out the head, or pass --head HEAD`. From a detached checkout of the head: exit 1, `not_touched` |
| `TestRemovalWithFilePresent` | head deletes `a_test.go`, then it is rewritten untracked | git mode: `removed`, exit 1. For all 19 accepted combinations in `RuleTable()`, the same change as `--name-status` gives byte-identical `explain --format json` with and without the file on disk |
| `TestAdditionAbsent` | stream `M\ta.go`, `A\ta_test.go`, the added file not on disk; then `A` for the source | exit 2, `stdin:2: a_test.go is added in the input but is not in the working tree; check out head`, empty stdout. Git mode after deleting the file from the tree: exit 3, `a_test.go is added in base...head but is not in the working tree; check out head` |
| `TestWrongCwdStream` | a stream none of whose paths exist | exit 2, starting `none of the listed paths exists under --cwd ` |
| `TestDanglingSymlink` | `a.go` changed; `a_test.go` a tracked dangling link | related state `exists`; a changed dangling link as the source gives an instance. `testrepo.Symlink` skips on Windows |
| `TestSubdirectoryCwd` | config in `svc/`; a file renamed out of `svc/` and one renamed in | with `--cwd svc`: sources are relative to `svc`, the first is in `removedFiles`, the second in `changedFiles` |
| `TestSourceRename` | `R100 old_handler.go new_handler.go`, old test kept; rule `{name}_handler.go` | with `skipIf: missing`: skipped, `related` is `new_handler_test.go`. Without: fail, `missing`, text `does not exist` |
| `TestExitCodes` | one row per code | 0 pass; 1 fail; 2 bad config, rule 9 and `../x`; 3 for `--base nope`, for a path missing from the tree, and for a matched source with an edge blank in git mode. The same edge-blank source through `--files-from` is 2. Edge-blank rows skip on Windows |

- [ ] **Step 3: Run** `go test ./e2e -count=1 -v -run 'TestLayer1Binary|TestHead|TestRemoval|TestAddition|TestWrong|TestDangling|TestSubdir|TestSourceRename|TestExitCodes'`. Expected: PASS. The behavior exists already, so prove each test can fail: temporarily change one expected value per test and see it reported. If a test fails for real, fix the owning package with a unit test there, in this task.
- [ ] **Step 4: Run** `go test ./... -count=1`. Expected: PASS. Report the `e2e` time; keep it under 60 s.
- [ ] **Step 5: Commit** `test(e2e): layer 1 and the git fixtures against the binary`.

---

### Task 8: Layer 2 and supplied paths

**Files:**
- Create: `e2e/layer2_test.go`, `e2e/supplied_test.go`

**Interfaces:**
- Consumes: Task 7's harness; `conformance.Renderings()`, `Empty()`, `Headlines()`.
- Produces: `func assertNineRenderings(t *testing.T, dir string, args []string, stdin string, want wantRun)`, where `wantRun` holds the hand-written exit, both headlines, input mode, `removalInfo`, results (rule, instance, status, severity, reason, message, sources, related, state, touched, flags), set-aside entries, rules without instances and flags.

`assertNineRenderings` runs all nine renderings and checks each against that one model:
- `check` JSON: every field, the summary recomputed from the results, `message` only on `fail` and `info`, `reason` only on `fail` and `skipped`. `--summary-only` is the same object without `results`.
- `check` text with `--show-passes`: headline, `Instance:` lines in order, one `Status:` per block, counts line, and each tail line present exactly when non-empty. Without the flag, only `fail` blocks. With `--summary-only`, no block.
- SARIF, RDJSON, Checkstyle: one diagnostic per `fail`, none otherwise, with the message `<message> (instance: <name>, <reason text>)` and the mapped severity.
- `explain` JSON and text: every result, exit 0, each with a trace; `ChangeType:`, `SkipIf:` and `Expect:` lines only where the rule has them.
- Preview JSON and text: every rule with its count, instances, set-aside paths and `changedFiles`; exit 0.

- [ ] **Step 1: Write `TestLayer2`**, one subtest per row:
  1. `renderings`: every `Renderings()` and `Empty()` entry byte for byte through the binary.
  2. `headlines`: all six `Headlines()` cases, plus `assertNineRenderings` for the five without `--fail-on-empty`.
  3. `skip-pass-info`: files on disk and in `--files`: `pay/x.go`, `src/a.go`, `src/a_test.go`, `src/b.go`. Rules: `go-test` (`src/**/{name}.go`, `{dir}/{name}_test.go`, `touched`, `skipIf: missing`); `needs-test` (same globs, `none`, `skipIf: exists`, `flags: [needsTest]`); `payments-review` (`pay/**`, `none`, `flags: [paymentsReviewRequired]`, message `Payments code changed.`). Expected: `PASS`, exit 0; `go-test src/a` pass; `go-test src/b` skipped `related_missing`; `needs-test src/a` skipped `related_exists`; `needs-test src/b` info; `payments-review (all)` info with no `related`, `relatedState` or `touched`; counts `Rules: 3 evaluated, 1 passed, 0 failed, 2 info; Skipped: 2`; `Set aside: go-test src/a_test.go, needs-test src/a_test.go`; `Flags: needsTest, paymentsReviewRequired`.
  4. `several-sources`: stream `A\tmod/new.tf`, `M\tmod/old.tf` with `mod/README.md` on disk; rules `readme-added` and `readme-renamed` (`mod/*.tf`, `{dir}/README.md`, `touched`, `changeType` `added` and `renamed`). Expected: exit 1; `readme-added mod` fails `not_touched` with both sources; `readme-renamed mod` is skipped `change_type`; `explain` text has `  ChangeType: added: matched (sources added, modified)` and `  ChangeType: renamed: not matched (sources added, modified)`.
  5. `input-modes`: base `src/a.go` and `src/a_test.go`; the change modifies the first and renames the second to `src/old.txt`; rule `go-test` as in row 3. Git and `--name-status` (`M\tsrc/a.go`, `R100\tsrc/a_test.go\tsrc/old.txt`): fail `removed`, exit 1. `--files-from` and `--files` with the two current names: skipped `related_missing`, exit 0. Last lines: `Input: git (removal information: yes)`, `Input: name-status (removal information: yes)`, and `Input: paths (no removal information)` twice.
  6. `severity`: one rule failing `exists`, for each severity and `--fail-on`: `error` with either gives `FAIL`, exit 1, `errors` 1; `warn` with `error` gives `NON-BLOCKING`, 0, `warnings` 1; `warn` with `warn` gives `FAIL`, 1, `warnings` 1; `info` with either gives `NON-BLOCKING`, 0, both 0. Machine levels: SARIF `error/warning/note`, RDJSON `ERROR/WARNING/INFO`, Checkstyle `error/warning/info`.
  7. `empty-guard`: `--dry-run-resolve --fail-on-empty` with no match exits 1 in both formats.
  8. `special-characters`: a source `src/a&b é.go` in every machine format: JSON has `&` unescaped, and Checkstyle parses with `encoding/xml` back to the same name.
- [ ] **Step 2: Write `TestPlainPathDifferences`**, the `02` §6 table, for the change that modifies `src/a.go` and deletes `src/a_test.go`:

| Row | Git mode | Plain |
| --- | --- | --- |
| 1, not listed | `touched` + `skipIf: missing`: fail `removed`; `untouched`: fail `removed` | skipped `related_missing`; pass |
| 2, listed | `touched`: fail `removed`; `untouched`: fail `removed`; `touched` + `skipIf: missing`: fail `removed` | pass; fail `touched`; skipped `related_missing` |
| 3, `changeType: added`, source added | applies | skipped `change_type` |
| 4, source listed, absent from the tree | exit 3, `src/a.go is modified in base...head but is not in the working tree; check out head` | exit 0, no instance, `droppedFiles: ["src/a.go"]` |

  On a clean checkout, `skipIf: exists` and `expect: absent` give the same result in both modes.
- [ ] **Step 3: Write `TestSuppliedPaths`.** Tree: `src/a.go`, `src/b.go`. Rule `r`: `src/**/{n}.go`, `{dir}/{n}.txt`, `touched`. Run every row with `check`, `explain` and `check --dry-run-resolve`. An error row is exit 2, empty stdout and exactly this stderr line:

| Input | Expected |
| --- | --- |
| stream `"   \t \r\n"` | no changed path |
| stream `M\tsrc/a.go`, no `--name-status` | `stdin:1: line contains a TAB; pass --name-status to read git status lines` |
| stream `M foo.go`, no `--name-status` | `changedFiles: ["M foo.go"]`, no instance |
| `--name-status`, `src/a.go` | `stdin:1: line is not a status line (expected A, M, D, T or R<score> and TAB-separated paths); remove --name-status to read plain paths` |
| `--name-status`, `C100\ta\tb` | `stdin:1: status "C100" (copy) is not supported; kyn never asks git for copies` |
| `--name-status`, `U\tsrc/a.go` | `stdin:1: status "U" (unmerged): resolve the merge first` |
| `--name-status`, `R101\tx\ty` | `stdin:1: rename score 101 is above 100` |
| `--name-status`, `M\t"src/a.go"`; plain `"src/a.go"` | contains `is git's quoted form` |
| `--files ./src/a.go`, `--files ././src/a.go`, `M\t./src/a.go\r\n` | the same report as `src/a.go`, byte for byte within its input mode |
| `--files ../x.go` | `--files:1: ../x.go: a segment is ".."` |
| `--files /abs/a.go` | `--files:1: /abs/a.go: it is absolute; paths are relative to --cwd` |
| `--files src//a.go` | `--files:1: src//a.go: it has an empty segment; did you mean "src/a.go"?` |
| `--files src/a.go,../x.go` | the `../x.go` error with `--files:2` |
| `--name-status`, `D\t../z.go`; `R100\t/x\tsrc/a.go` | the `..` error; the absolute error |
| `--files "src/a.go, src/b.go"` | contains `did you mean "src/b.go"?` |
| `--name-status`, `M\tsrc/a.go`, `D\t./src/a.go` | `stdin:2: src/a.go appears on more than one line with different statuses (lines 1 and 2)` |
| `--name-status`, `R100\tx\t./x` | `stdin:1: x is renamed to itself` |
| the same `M` line twice | one source |
| off Windows: `--files src\a.go`; stream ` src/a.go ` | not on disk: contains `did you mean "src/a.go"?` |
| off Windows: `src/w\x.go` on disk, listed | exit 2, contains `is selected as a source but is not a clean path`; the same file in git mode, exit 3. With a rule that does not match it, exit 0 |
| off Windows: `--name-status`, `M\tsrc/a.go`, `D\tsrc/gone.go ` | accepted |
| stream `src/café.go`, `src/my file.go`, `src/c,d.go`, on disk | three instances |

- [ ] **Step 4: Run** `go test ./e2e -count=1 -run 'TestLayer2|TestPlain|TestSupplied'`, then `go test ./... -count=1`. Expected: PASS. Prove each test can fail, as in Task 7, Step 3.
- [ ] **Step 5: Commit** `test(e2e): layer 2 and supplied paths against the binary`.

---

### Task 9: The CI recipe, read from the spec

**Files:**
- Create: `e2e/recipe_test.go`

**Interfaces:**
- Consumes: Task 7's harness; `kynBinary`.

- [ ] **Step 1: Write `TestCIRecipe`.** Skip on Windows. Read the only `bash` block of `../docs/design/v3/02-semantics.md` and fail unless there is exactly one. Repository: config `go-test` (`internal/**/{name}.go`, `{dir}/{name}_test.go`, `touched`, `skipIf: missing`) as `kyn.config.yaml`; the base commit has `internal/orders/order_handler.go` and its test and is `refs/remotes/origin/main`; the head modifies the handler and deletes the test. Run the block unchanged with `bash -c`, with `kynBinary`'s directory first in `PATH`. Vary it only with `strings.Replace`, requiring that each replacement changed the text.

| Case | Expected |
| --- | --- |
| the producer line alone, without its pipe | `M\tinternal/orders/order_handler.go\nD\tinternal/orders/order_handler_test.go\n`, asserted first |
| recipe as written | exit 1; stdout has `Reason:   removed by this change` and `Input: name-status (removal information: yes)` |
| producer `--name-only` | exit 2, `stdin:1: line is not a status line` |
| consumer without `--name-status` | exit 2, `stdin:1: line contains a TAB` |
| both plain | exit 0, `PASS (nothing evaluated: 1 skipped)`, `Input: paths (no removal information)` |
| both plain, rule without `skipIf` | exit 0, `PASS`: `02` §6 row 2 |
| `origin/main` replaced by `origin/nope` | exit 128 |
| in a clone made with `--depth 1 --no-single-branch` of the `file://` URL | exit 128, stderr contains `no merge base` |
| the bad-ref case with the `set` line removed | exit 0: shows why `pipefail` is in the recipe |

- [ ] **Step 2: Write `TestStdinIsFilesFromDash`:** with status and plain input, good and bad, `--stdin` and `--files-from -` give identical stdout, stderr and exit, in every format.
- [ ] **Step 3: Write `TestQuotedNameInGitMode`** (skip on Windows): a changed `internal/we"ird.go` is a source in git mode; the recipe on the same repository exits 2 with `is git's quoted form`.
- [ ] **Step 4: Write `TestRecipeCopies`** (Decision 14) over a helper `recipeCopies(markdown string) []string`. Unit-test the helper: an identical block passes, a block missing `set -eo pipefail` and one with `-M` dropped are reported, a `kyn check --base origin/main --head HEAD` block is ignored. Then walk the files, require every copy equal to the spec's block, and require that at least the spec's own copy was found. Check `kyn check --help` for the block as well.
- [ ] **Step 5: Run** `go test ./e2e -count=1 -run 'TestCIRecipe|TestStdin|TestQuoted|TestRecipe'`, then `go test ./... -count=1`. Expected: PASS.
- [ ] **Step 6: Commit** `test(e2e): run the CI recipe from the spec and check its copies`.

---

### Task 10: Determinism, the corpus and the presets end to end

**Files:**
- Create: `e2e/determinism_test.go`, `e2e/corpus_test.go`

**Interfaces:**
- Consumes: Task 7's harness; `conformance.Invalid()`.

- [ ] **Step 1: Write `TestDeterminism`.** Thirty fresh processes per row; stdout, stderr and exit must be identical across all thirty. Rows: each of the nine renderings on `scenarioRepo`; a config with three broken rules `c`, `a`, `b` (an unknown variable, a missing `related`, a `[` in `match`), which must always report rule `a` first; a config where two rules both hit rule 9 on one path, which must always report the first rule ID.
- [ ] **Step 2: Write `TestInvalidCorpusBinary`:** every `conformance.Invalid()` case through the binary gives its exit, empty stdout and exact first stderr line. Require that names starting `r1-` through `r11-` are all present, one or more per rule.
- [ ] **Step 3: Write `TestSourceSets`.** For each config, put the listed candidates on disk, pass them all through `--files-from`, and read `--dry-run-resolve --format json`. Assert the full map of rule to instance name to sources **before** any result:

| Config | Candidates | Instances |
| --- | --- | --- |
| preset `api` | `internal/orders/{handler,userhandler,order_handler,service,order_service,order,handler_test}.go` | `handler-test`: `internal/orders/user`, `internal/orders/order_`. `handler-test-bare`: `internal/orders` from `handler.go`. `service-test`: `internal/orders/order_`. `service-test-bare`: `internal/orders`. `order.go` and `handler_test.go`: none |
| preset `web-ui` | `src/button.component.ts`, `src/ui/card.component.html`, `src/ui/card.component.ts`, `src/.component.ts`, `src/ui/card.component.css` | both rules: `src/button` and `src/ui/card` (two sources). The empty stem and `.css`: none |
| preset `proto` | `proto/a/b.proto`, `proto/c.proto`, `proto/.proto` | `proto/a/b` with related `gen/proto/a/b.pb.go`; `proto/c` with `gen/proto/c.pb.go` |
| preset `iac` | `terraform/net/main.tf`, `terraform/net/vars.tf`, `terraform/root.tf` | `terraform/net` (two sources); `terraform` |
| `e2e/projects/go-api` | `internal/order/order_handler.go`, `internal/order/order_service.go`, `internal/_handler.go` | one each for the two rules, both `internal/order/order`; `_handler.go` none |
| `e2e/projects/frontend-recipe` | `src/ui/x.component.ts`, `src/.component.ts` | `src/ui/x` for both rules |
| `e2e/projects/terraform-iac` | as preset `iac` | as preset `iac` |

- [ ] **Step 4: Write `TestPresetFirstRun`** (`06`, release acceptance 1). For each preset, `kyn init --preset <p>` in a repository with one source and its related file (`web-ui`: `src/button.component.ts` and its story, no spec; `api`: `internal/orders/order_handler.go`; `proto`: `proto/a/b.proto`; `iac`: `terraform/net/main.tf`). In git mode: the preview exits 0 and shows one instance per matching rule; changing only the source exits 1 (`iac`: exit 0 and `NON-BLOCKING`, and 1 with `--fail-on warn`); touching both exits 0 with `PASS`; changing the source and deleting the related file fails with `removed by this change`; with no related file, exit 0 and `PASS (nothing evaluated: N skipped)`, where N is 2 for `web-ui` and 1 for the rest.
- [ ] **Step 5: Write `TestNaturalAndReverseRules`** (`06`, release acceptance 6). `**/{name}.go` with `{dir}/{name}_test.go` and `src/**/{name}.ts` with `{dir}/{name}.spec.ts`: source only fails; both pass; only the test gives no instance and a `Set aside:` line. The reverse rule `**/{name}_test.go`, `{dir}/{name}.go`, `expect: exists`: rejected at load, exit 2, message ending `set excludeRelated: false`; with the opt-out, `src/a_test.go` without `src/a.go` fails `does not exist`, with an unrelated passing rule in the same config.
- [ ] **Step 6: Run** `go test ./e2e -count=1 -run 'TestDeterminism|TestInvalidCorpus|TestSourceSets|TestPresetFirstRun|TestNatural'`, then `go test ./... -count=1`. Expected: PASS.
- [ ] **Step 7: Commit** `test(e2e): determinism, corpus source sets and preset first runs`.

---

### Task 11: CLI fuzzing and the Windows rows

**Files:**
- Create: `internal/cli/fuzz_test.go`, `e2e/windows_test.go`
- Modify: `.github/workflows/ci.yml` (one `-run` pattern)

**Interfaces:**
- Consumes: `run(args []string, stdin io.Reader, stdout, stderr io.Writer) int` in `internal/cli`.

The nightly workflow in PR #59 finds `Fuzz*` targets by itself. Add no workflow.

- [ ] **Step 1: Write `FuzzSuppliedInput(f *testing.F)`** with arguments `(data []byte, nameStatus bool, explain bool)`. The working directory is one temp tree per process with `kyn.config.yaml` (rule `r` of Task 8, Step 3) and `src/a.go`. Seeds: every stream in Task 8, Step 3, an empty input, a UTF-8 BOM, a NUL byte and invalid UTF-8. For each input run `--stdin --format json` and `--files-from - --format json`. Require:
  - identical stdout, stderr and exit from the two runs;
  - exit 0, 1 or 2, or exit 3 only when stderr starts `cannot read the working tree at ` (a name too long for the OS, or one Windows cannot hold);
  - on 0 and 1: stdout is one valid JSON value ending in a newline and stderr is empty; `explain` never gives 1;
  - on 2 and 3: stdout is empty and stderr is exactly one line.
- [ ] **Step 2: Write `FuzzArgs(f *testing.F)`** with argument `picks []byte`. Each byte indexes a fixed vocabulary, modulo its length, and at most 12 tokens are used. The vocabulary: every `check` and `explain` flag except `--cwd`, `-c`, `--config`, `--head` and `--verbose`; the values `json`, `text`, `sarif`, `rdjson`, `checkstyle`, `xml`, `error`, `warn`, `info`, `src/a.go`, `../x`, `-`, the empty string; and `--`, `-o`, `-f`, `--nope`. Prepend `check` or `explain` by the first byte, and append `--strict-input-mode --cwd <dir>`, so no input starts git or reads outside the tree. `--help` is not in the vocabulary. Require: no panic; exit 0, 1 or 2; on 2, empty stdout and non-empty stderr; on 0 and 1, non-empty stdout.
- [ ] **Step 3: Run** `go test ./internal/cli -run '^Fuzz' -count=1`, then each target for 60 s: `go test ./internal/cli -run '^$' -fuzz '^FuzzSuppliedInput$' -fuzztime 60s`, and the same for `FuzzArgs`. Expected: PASS. A finding is fixed in the package that owns it, with a unit test and the failing input committed under `testdata/fuzz/`.
- [ ] **Step 4: Write `TestWindowsSuppliedPaths`** in `e2e/windows_test.go`; skip unless `runtime.GOOS == "windows"`. With `src/a.go` on disk: `--files src\a.go` and `--files .\src\a.go` give the same report as `src/a.go`; `C:\repo\src\a.go`, `C:src\a.go` and `\\host\share\a.go` each exit 2 naming the repaired path, in `check`, `explain` and the preview, when no rule matches and when listed beside `src/a.go`, and on a `D` line and as a rename source with `--name-status`.
- [ ] **Step 5: Change the `windows-onboarding-e2e` job's command** to `go test ./e2e -run 'TestInitGuidanceRunsInDeclaredShell|TestWindowsSuppliedPaths' -count=1 -v`, and its step name to `Run Windows E2E`. Keep the job name; branch protection may refer to it.
- [ ] **Step 6: Run** `go test ./... -count=1` and `GOOS=windows go vet ./...`. Expected: clean. The Windows test itself first runs in CI; say so in the report.
- [ ] **Step 7: Commit** `test(cli): fuzz arguments and supplied input; cover Windows paths in e2e`.

---

### Task 12: Delete v1 and v2, and close the plan

**Files:**
- Delete: `internal/config`, `internal/changes`, `internal/family`, `internal/matcher`, `internal/rules`, `internal/report`, `testdata/angular`
- Modify: `go.mod`, `go.sum` (`go mod tidy`); package comments that say v3 is not wired or that v2 still exists (`internal/glob/glob.go`, `internal/changeset/gitcmd.go`, and whatever Step 2's search finds)
- Modify: `e2e/README.md`, `.codex/steering/repository-steering.md`, `docs/design/v3/{README,04-grammar,notes}.md` (status lines only), `docs/superpowers/plans/2026-12-12-v3-engine-roadmap.md`

- [ ] **Step 1: Prove they are unused.** `go list -deps ./cmd/kyn ./internal/cli | grep -E 'kyn/internal/(config|changes|family|matcher|rules|report)$'` prints nothing. Before deleting, list any test in those packages whose behavior v3 still needs and that no v3 package covers, in particular `internal/changes/git_command_test.go` (timeout and output limit). Port what is missing to `internal/changeset`, and report what you ported.
- [ ] **Step 2: Delete, tidy and search.** `grep -rnE 'internal/(config|changes|family|matcher|rules|report)\b|stripSuffixes|MigrateV1' cmd internal e2e Makefile .github .goreleaser.yml` prints nothing. `github.com/bmatcuk/doublestar/v4` stays in `go.mod`: `internal/glob/glob_test.go` compares the dialect with it, and no shipped package imports it. Check that with `go list -deps ./cmd/kyn | grep doublestar`, which prints nothing.
- [ ] **Step 3: Update the documents that describe the code.**
  - `e2e/README.md`: the v3 layout and test files, goldens written by hand with no `-update`, no `config migrate`.
  - Steering: the package list becomes `internal/glob`, `policy`, `changeset`, `engine`, `render` and `conformance`; "configuration schema and migration behavior" becomes "configuration schema".
  - `docs/design/v3`: replace "only the matcher is built" and "nothing else is implemented" with "implemented; the CLI reads this format". Change no contract text.
  - Roadmap: mark Plan 6 written and landed, link this file, and carry forward open questions 1, 2, 4 and 5.
- [ ] **Step 4: Verify the exit criteria.** Run each row and paste the results in the PR description:

| `07` criterion | Evidence |
| --- | --- |
| 1 determinism | `TestDeterminism` |
| 2 gate A, mutation check | `go test ./internal/glob -count=1` |
| 3 gates B and C | `go test ./internal/policy ./internal/engine -count=1` |
| 4 layer 1 and the fixtures | `TestLayer1Git`, `TestLayer1Plain`, `TestLayer1Positive`, `TestLayer1Binary`, Task 7's fixtures |
| 5 layer 2 | `TestLayer2`, `TestPlainPathDifferences`, `TestSuppliedPaths` |
| 6 invalid corpus | `TestInvalidCorpusBinary` |
| 7 CI recipe | Task 9 |
| 8 empty run and preview | `TestPreviewFailOnEmpty`, `TestLayer2/empty-guard`, `TestE2EEmptyInputUsesFailOnEmptyPolicy` |
| 9 hand-written goldens | `grep -rn 'flag.Bool("update"' internal e2e` prints nothing; `git diff --stat main -- internal/conformance/data` is empty |

- [ ] **Step 5: Run the full local gate:** `make ci`, or, without golangci-lint, `make module-path test coverage build e2e` plus `go vet ./...`, noting that lint is left to CI. Coverage must stay at or above 80%. Then run `go test ./... -race -count=1`.
- [ ] **Step 6: Commit** `refactor!: delete the v1 and v2 packages`.

## Left to Plan 7

README, CHANGELOG, `docs/site/`, the other `docs/*.md` pages and `mkdocs.yml`; the ban on `--name-only` examples; recipe configs in the docs compared with their e2e projects; the container workflow, channel smoke tests and pinned-upgrade check (`06`, release acceptance 2 and 4); the set-aside measurement (`07`); the JSON Schema, if open question 5 is accepted.
