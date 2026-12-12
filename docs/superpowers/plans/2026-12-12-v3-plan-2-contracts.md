# v3 Plan 2: Contracts as Data (`internal/conformance`) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Check in the hand-written expected outputs that Plans 3, 5 and 6 are tested against, before any of their code exists:
- the layer 1 truth table (95 git-mode cells, 76 plain-path cells);
- the 36-combination rule 6/7 table;
- the invalid-config corpus with exact messages;
- the nine `03` §8 renderings;
- the six headline variants and the empty-run machine outputs.

**Architecture:** A test-support package `internal/conformance` embeds its data files (`embed.FS`) and exposes typed loaders. Only tests import it, so nothing reaches the binary. Every data file is reviewed by hand. The layer 1 and rule 6/7 tables also have an in-package oracle, written from the `02` and `04` text alone, and a test asserts that the data equals the oracle. Where the spec leaves copy or formatting open (validation message format, JSON indentation), this plan decides it and writes the decision back into the spec, so the contract stays in one place.

**Tech Stack:** Go 1.22, standard library (`embed`, `encoding/json`), and `gopkg.in/yaml.v3` (already a dependency) to read the scenario file.

**Spec:** `docs/design/v3/02-semantics.md` §3–§6 and §9, `03-instances-and-reports.md` §2 and §5–§9, `04-grammar.md` (Validation), `07-conformance.md` (Oracles, Gates B and C, Layer 1, Layer 2, Corpus). Roadmap: `docs/superpowers/plans/2026-12-12-v3-engine-roadmap.md`.

## Global Constraints

- `go 1.22` floor.
- No implementation code. Nothing in `internal/conformance` may import `internal/glob`, `internal/policy`, `internal/changeset`, `internal/engine` or `internal/render`. The oracle is independent by construction (`07` Oracles).
- Data is never generated from an implementation's output (`07` Oracles; `06` Fixtures: "written by hand from the contracts … never recorded from its output").
- Counts are exact:
  - 36 (`skipIf`, `expect`) combinations, 19 of them accepted;
  - 95 git-mode cells (19 × 5 rows) and 76 plain cells (19 × 4 rows);
  - nine renderings of the `03` §8 scenario;
  - six headline conditions (`03` §6).
- Every report value is exactly as `03` §8 writes it: field names, key order, generated messages (`02` §9), reason texts (`02` §5).
- Exit codes: `0` success, `1` rule failure, `2` usage/config, `3` runtime/provider.

## Review Focus

1. **Copy drift between data and spec.** A golden typed from memory instead of from `03` §8 silently becomes the contract. Task 5 diffs every golden against the text in `03`, the way Task 2 does for the tables.
2. **Rows that read the same but differ.** Removed-by-delete and removed-by-rename give the same result in every cell, but they are separate fixtures that Plan 5 must build differently. Task 2 asserts both rows exist for all 19 combinations.
3. **`skipIf: absent` cells.** They are accepted only with `none`, are new since round 2, and are the easiest to get wrong. Task 2's oracle test covers them; Task 3 asserts the 8 rule-6 rejections carry the rule-6 message, not rule 7's.
4. **The plain `untouched` reason.** A listed, missing related file under `expect: untouched` must report `touched`, not `missing` (`02` §5 reason selection). Pinned by name in Task 2.
5. **Machine-format whitespace.** Byte-for-byte goldens fail on indentation or a trailing newline unless the format is fixed. Task 5 fixes it in `03` §8 and asserts every JSON golden is canonically indented.

---

### Task 1: Package skeleton, types and loaders

**Files:**
- Create: `internal/conformance/conformance.go`, `internal/conformance/conformance_test.go`
- Create: `internal/conformance/data/README.md` (what each file is, and the rule that data is hand-written)

**Interfaces:**
- Produces (exported, for test use by later plans):

```go
type Cell struct {
    SkipIf  string   `json:"skipIf"`  // "", "missing", "exists", "absent"
    Expect  []string `json:"expect"`  // sorted; ["none"] for none
    Row     string   `json:"row"`     // see RowsGit / RowsPlain
    Status  string   `json:"status"`  // "pass", "fail", "info", "skipped"
    Reason  string   `json:"reason"`  // "" on pass and info
    Message string   `json:"message"` // generated message on fail, "" otherwise
    Flags   bool     `json:"flags"`   // the rule's flags were added
    Exit    int      `json:"exit"`    // check exit with --fail-on error
}
type Combo struct {
    SkipIf   string   `json:"skipIf"`
    Expect   []string `json:"expect"`
    Accepted bool     `json:"accepted"`
    Rule     int      `json:"rule"`    // 0 when accepted, else 6 or 7
    Message  string   `json:"message"` // exact validation message when rejected
}
type InvalidCase struct {
    Name   string   // directory name
    Config []byte   // kyn.config.yaml
    Args   []string // kyn arguments after "check"
    Files  []string // changed paths (plain input), when the case needs some
    Disk   []string // paths to create before running
    Exit   int
    Stderr string   // exact first line of stderr
}
type Rendering struct {
    Name   string   // file stem, e.g. "check-json"
    Args   []string // kyn arguments
    Exit   int
    Stdout []byte
}
var RowsGit = []string{"present-touched", "present-untouched", "removed-delete", "removed-rename", "missing-untouched"}
var RowsPlain = []string{"present-touched", "present-untouched", "missing-touched", "missing-untouched"}
func Layer1Git() []Cell
func Layer1Plain() []Cell
func RuleTable() []Combo
func Invalid() []InvalidCase
func Renderings() []Rendering
func Headlines() []Rendering
func Scenario() []byte // the 03 §8 scenario description (YAML), see Task 5
```

  Each loader panics on malformed embedded data; `TestLoaders` catches that. Data files live under `internal/conformance/data/`, embedded with `//go:embed data`.

- [ ] **Step 1: Write `TestLoaders`.** It calls every loader. It asserts `len(Layer1Git()) == 95`, `len(Layer1Plain()) == 76`, `len(RuleTable()) == 36`, `len(Renderings()) == 10` (nine renderings; check text has a default and a `--show-passes` golden), `len(Headlines()) == 6` and `len(Invalid()) >= 30`. Until the data exists the counts fail, so mark the count assertions with `t.Skip("data lands in Tasks 2–6")` keyed on an empty file, and remove the skip in Task 6.
- [ ] **Step 2: Run it.** `go test ./internal/conformance/ -run TestLoaders -count=1` should FAIL (undefined loaders).
- [ ] **Step 3: Implement** `conformance.go` with the types, the row lists and the loaders. Seed each data file empty (`[]`, or an empty directory with `.gitkeep`).
- [ ] **Step 4: Run it.** `go test ./internal/conformance/ -count=1` should PASS (counts skipped).
- [ ] **Step 5: Commit.** `git commit -m "test(conformance): package skeleton and loaders for v3 contract data"`

---

### Task 2: Layer 1 truth table and its oracle

**Files:**
- Create: `internal/conformance/data/layer1-git.json` (95 cells), `internal/conformance/data/layer1-plain.json` (76 cells)
- Create: `internal/conformance/oracle_test.go`

**Interfaces:**
- Consumes: `Cell`, `RowsGit`, `RowsPlain`, `Layer1Git`, `Layer1Plain` (Task 1).

The fixture rule for every cell is rule ID `r`, `match: "{n}.go"`, `related: "{n}.txt"`, `flags: [f]`, severity error (info for `none`, with `message` absent and `flags: [f]`). The change touches `a.go` (present on disk). So the related path is `a.txt` and a failure's generated message is `r: a.txt <text>`.

Rows:
- **Git.** `present-touched`: `a.txt` modified. `present-untouched`: `a.txt` exists, unchanged. `removed-delete`: `D a.txt`. `removed-rename`: `R100 a.txt b.txt`. `missing-untouched`: `a.txt` never existed.
- **Plain.** `missing-touched`: `a.txt` is listed but not on disk.

- [ ] **Step 1: Write `TestLayer1MatchesOracle`.** Implement `oracle(skipIf string, expect []string, state string, touched bool) (accepted bool, c Cell)` from `02` §3–§5 text only. It covers:
  - `skipIf` skipping;
  - each `expect` value over (state, touched): `untouched` = not touched **and** not removed; `absent` = removed or missing;
  - the AND of a list;
  - `none` giving `info`;
  - flags added exactly when the rule applies (not skipped);
  - the reason chosen among **failed** assertions by the `02` §5 table and order (`removed` < `missing` < `not_touched` < `touched` < `exists`);
  - the generated message per `02` §9;
  - exit 1 exactly on `fail`.

  It also enumerates acceptance by rule 6 (`absent` only with `none`) and rule 7 (pass and fail both reachable over the four git pairs). It maps each row to (state, touched) and asserts the JSON cells equal the oracle's for every accepted combination × row, in order. Order: `skipIf` in `"", "missing", "exists", "absent"` order; `expect` sets in the `07` Layer 1 table's order; rows in `RowsGit`/`RowsPlain` order.
- [ ] **Step 2: Add `TestLayer1Pinned`.** It looks up these exact cells by (skipIf, expect, row) and asserts them field by field:
  - `""`, `[untouched]`, plain `missing-touched` → `fail`, reason `touched`, message `r: a.txt was touched`, exit 1 (Review Focus 4)
  - `missing`, `[touched]`, git `removed-delete` → `fail`, `removed`, `r: a.txt was removed by this change`
  - `missing`, `[touched]`, git `missing-untouched` → `skipped`, `related_missing`, flags false, exit 0
  - `absent`, `[none]`, git `removed-rename` → `skipped`, `related_absent`, flags false
  - `""`, `[absent]`, git `present-untouched` → `fail`, `exists`, `r: a.txt exists but must not`
  - `""`, `[exists, touched]`, git `missing-untouched` → `fail`, `missing`
  - `exists`, `[absent, untouched]`, git `removed-delete` → `fail`, `removed`
- [ ] **Step 3: Run both.** `go test ./internal/conformance/ -run 'TestLayer1' -count=1` should FAIL (empty data).
- [ ] **Step 4: Write the two JSON files by hand** from the `07` Layer 1 table (the P/F/I/– strings), the `02` §5 reason table and the `02` §9 messages. One object per line, in the order of Step 1. Do not print the oracle's output into the file. Write it from the spec, then let the test arbitrate. A disagreement is resolved by re-reading the spec; if the spec is ambiguous, stop and report.
- [ ] **Step 5: Run both again.** They should PASS.
- [ ] **Step 6: Commit.** `git commit -m "test(conformance): layer 1 truth table, 95 git and 76 plain cells"`

---

### Task 3: Rule 6/7 table and the validation message format

**Files:**
- Create: `internal/conformance/data/rule-table.json` (36 combos)
- Modify: `internal/conformance/oracle_test.go` (add `TestRuleTableMatchesOracle`)
- Modify: `docs/design/v3/04-grammar.md`, Validation: add a "Message format" paragraph after the first paragraph of the section

**Interfaces:**
- Consumes: `Combo`, `RuleTable`; the oracle's acceptance function from Task 2.

**Decisions this task writes into `04` (the spec leaves them open):**
- **Every validation error.** One line on stderr: `invalid config: <config path relative to --cwd>:<line>:<column>: rule "<id>": <field>: <text>`. `<line>:<column>` are those of the field's YAML key. Document-level errors (`version`, `rules`, top-level keys) omit `rule "<id>": ` and use the key's position.
- **Rule 7 text.** Only the gate wording changes: "`skipIf: <value>`", or "no skipIf" when there is none. `<expect>` is written as the YAML flow list in canonical order (`[exists, touched]`), or the bare value when there is one.
  - never passes: `expect <expect> can never pass with <gate>, so the rule could only fail; change expect or skipIf`
  - never fails: `expect <expect> can never fail with <gate>, so it checks nothing; use expect: none with flags to report without failing`
- **Rule 6 text for `skipIf: absent` on an asserting rule:** `skipIf: absent is allowed only with expect: none; a removal never skips a rule that asserts something`. Field `skipIf`.

- [ ] **Step 1: Edit `04-grammar.md`** with the paragraph and the three texts, verbatim as above.
- [ ] **Step 2: Write `TestRuleTableMatchesOracle`.** For all 4 `skipIf` values × the 9 `expect` sets of `07` (`none`, four singles, four non-contradictory pairs), it asserts the data's `Accepted` and `Rule` equal the oracle's. It also asserts `Message` equals the rule-7 or rule-6 text built from the formats above, with field `expect` for rule 7 and `skipIf` for rule 6. `Message` holds only the `<text>` part. The full line is the invalid corpus's job (Task 4).
- [ ] **Step 3: Run it.** `go test ./internal/conformance/ -run TestRuleTable -count=1` should FAIL.
- [ ] **Step 4: Write `rule-table.json` by hand:** 36 objects, 19 accepted (`rule: 0`, `message: ""`), 9 rejected by rule 7 and 8 by rule 6.
- [ ] **Step 5: Run it again.** It should PASS, with exactly 19 accepted.
- [ ] **Step 6: Commit.** `git commit -m "test(conformance): rule 6/7 table and the validation message format"`

---

### Task 4: Invalid-config corpus

**Files:**
- Create: `internal/conformance/data/invalid/<case>/kyn.config.yaml` and `internal/conformance/data/invalid/<case>/case.json` for each case below
- Modify: `internal/conformance/conformance_test.go` (add `TestInvalidCorpusShape`)

**Interfaces:**
- Consumes: `InvalidCase`, `Invalid`. `case.json` keys: `args`, `files`, `disk`, `exit`, `stderr`.

Every case uses `args: ["-c", "kyn.config.yaml", "--files", <files joined by ",">]` (just `["-c", "kyn.config.yaml", "--files", "a.go"]` when no files are given) and `disk: ["a.go"]` unless stated. `exit: 2` for all. The `stderr` line follows Task 3's format, with path `kyn.config.yaml`. The texts already fixed by the spec are used verbatim: the version message (`04` The document), the rule 3 coverage messages (`04` Related-shaped paths), the rule 9 message (`04` At resolve time), the `expect: missing` hint and the v2-variable hint. Each case's config is the smallest that triggers only its rule.

| Case | Triggers |
| --- | --- |
| `doc-version-2` | a real v2 file (the shipped `api` preset) → the version message, not a shape error |
| `doc-version-string` | `version: "3"` |
| `doc-version-float` | `version: 3.0` |
| `doc-version-absent` | no `version` |
| `doc-rules-absent`, `doc-rules-null`, `doc-rules-empty`, `doc-rules-list`, `doc-rules-scalar` | `rules` absent, `null`, `{}`, a list, `x` |
| `doc-unknown-key` | top-level `families:` |
| `doc-bad-rule-id` | rule ID `my rule` |
| `r1-unknown-field` | `relatd:` (reported as unknown, not as missing `related`) |
| `r1-duplicate-id` | the same ID twice |
| `r2-bracket` | `match: "app/[slug]/page.tsx"` (the bracket message of `04` Globs) |
| `r2-repeated-alternative` | `{a,a}` |
| `r2-capture-between-stars` | `src/**/{n}/**` |
| `r3-coverage` | the reverse rule without the opt-out (`04`'s example message) |
| `r3-self` | `db/{name}.sql` with `{dir}/{name}.sql` (forbid-edits message) |
| `r3-list-related` | `related: [a, b]` |
| `r4-unused-capture` | `{ts}` written where `{ts,html}` was meant |
| `r4-v2-variable` | `src/**/*.component.ts` with `{dir}/{name}.stories.ts` (the v2-variable hint) |
| `r4-blank-in-braces` | `{dir}/{ name }_test.go` (whitespace inside `{}`) |
| `r5-contradiction` | `expect: [touched, untouched]` |
| `r5-expect-missing` | `expect: missing` (says to write `absent`) |
| `r6-skipif-no-related` | `skipIf: missing` with `expect: none` and no `related` |
| `r6-skipif-absent-asserting` | `skipIf: absent`, `expect: touched` (Task 3 text) |
| `r6-skipif-removed` | `skipIf: removed` (same text as the previous case) |
| `r6-excluderelated-no-related` | `excludeRelated: false` on a related-less rule |
| `r7-never-passes` | `skipIf: exists`, `expect: touched` |
| `r7-never-fails` | `skipIf: exists`, `expect: absent` |
| `r8-none-severity` | `expect: none`, `severity: error`, `flags: [f]` |
| `r8-none-silent` | `expect: none`, no `message`, no `flags` |
| `r9-overlap` | `match: ["internal/**/{name}_{handler,service}.go", "internal/**/{name}.go"]`, `files: ["internal/order_handler.go"]`, disk the same |
| `r10-self` | `excludeRelated: false`, `match: "src/*.go"`, `related: "src/main.go"`, `expect: touched`; `files: ["src/main.go"]`, disk the same. Rule 3 accepts it, because only some paths of `src/*.go` resolve to themselves; `src/main.go` does, so rule 10 fires |
| `r11-dotdot` | `match: "src/{n}x.go"`, `related: "{n}/{n}/x.txt"`, `files: ["src/..x.go"]` |

  If `r10-self` triggers rule 3 instead of rule 10 when Plan 3 runs it, the spec's rule 3 or rule 10 text is wrong: report it then. Do not change the case.

- [ ] **Step 1: Write `TestInvalidCorpusShape`.** Every case directory has both files. `exit` is 2. `stderr` starts with `invalid config: kyn.config.yaml:`, except `doc-version-*`, whose message names versions. There is one case per row above, and no others.
- [ ] **Step 2: Run it.** `go test ./internal/conformance/ -run TestInvalidCorpus -count=1` should FAIL.
- [ ] **Step 3: Write the corpus by hand.** Write each `stderr` from Task 3's format and the spec texts; line and column come from the case's own YAML. Glob and template errors (`r2-*`, `r3-*`, `r4-*`) use the `internal/glob` error text verbatim after the `<field>: ` prefix; that text was reviewed in #54 and is part of the contract from here on. Where the spec fixes no text for a case (bad rule ID, rules not a mapping, unknown top-level key, duplicate ID, list-valued related, contradiction, rule 8, rule 10, rule 11), write one plain sentence that names the field and what to do. Then list those authored sentences in the commit message body, so the reviewer sees every new piece of copy.
- [ ] **Step 4: Run it again.** It should PASS.
- [ ] **Step 5: Commit.** `git commit -m "test(conformance): one invalid config per validation rule"`, with the body listing the authored sentences.

---

### Task 5: The nine renderings of the `03` §8 scenario

**Files:**
- Create: `internal/conformance/data/scenario.yaml`
- Create: `internal/conformance/data/render/<name>.{out,json}`: one output file plus one `<name>.json` holding `{args, exit}` for each of `check-json`, `check-text`, `check-text-show-passes`, `explain-json`, `explain-text`, `preview-json`, `preview-text`, `sarif`, `rdjson`, plus `checkstyle` (`checkstyle.out`)
- Modify: `docs/design/v3/03-instances-and-reports.md` §8: add the formatting paragraph below
- Modify: `internal/conformance/conformance_test.go` (add `TestRenderingsMatchSpec`)

That makes ten goldens for nine renderings: check text is one rendering with two goldens (default and `--show-passes`), which is why Task 1 counts 10.

**Decision written into `03` §8:**
> JSON outputs (`check`, `explain`, preview, SARIF, RDJSON) are written with two-space indentation, one key per line, in the key order shown, and a trailing newline; the examples above are compacted for reading. Checkstyle is written with two-space indentation and a trailing newline. Text outputs are exactly as shown, ending in a newline.

**`scenario.yaml`** describes the fixture Plan 6 builds:
- the `03` §8 policy, verbatim, as `kyn.config.yaml`;
- **base files:** `internal/orders/order_handler.go`, `internal/orders/order_handler_test.go`, `internal/orders/refund_handler_test.go`, `src/ui/button.component.ts`;
- **head change:** modify `order_handler.go`, delete `order_handler_test.go`, modify `refund_handler_test.go`, modify `button.component.ts`;
- the ref `refs/remotes/origin/main` at the base commit, with head checked out.

Args (all also take `-c kyn.config.yaml --base origin/main --head HEAD`):

| Name | Extra args | Exit |
| --- | --- | --- |
| `check-json` | `--format json` | 1 |
| `check-text` | (none) | 1 |
| `check-text-show-passes` | `--show-passes` | 1 |
| `explain-json` | `explain --format json` (command `explain` replaces `check`) | 0 |
| `explain-text` | `explain` | 0 |
| `preview-json` | `--dry-run-resolve --format json` | 0 |
| `preview-text` | `--dry-run-resolve` | 0 |
| `sarif` | `--format sarif` | 1 |
| `rdjson` | `--format rdjson` | 1 |
| `checkstyle` | `--format checkstyle` | 1 |

- [ ] **Step 1: Edit `03` §8** with the formatting paragraph.
- [ ] **Step 2: Write `TestRenderingsMatchSpec`.** It extracts every fenced block that follows a `### …` heading in `03` §8 (from the `docs/design/v3/03-instances-and-reports.md` file, read at test time relative to the module root). For JSON blocks it re-indents with `json.Indent` (two spaces) and appends a newline, then asserts equality with the corresponding golden. Text and XML blocks are compared exactly, after appending a newline. The mapping from heading to golden name is a literal table in the test, and the `--show-passes` block is spliced into `check-text-show-passes` per the `03` text rules. It also asserts every JSON golden is already in canonical two-space form: `json.Indent` of the golden equals the golden.
- [ ] **Step 3: Run it.** `go test ./internal/conformance/ -run TestRenderings -count=1` should FAIL.
- [ ] **Step 4: Write the scenario and the ten goldens by hand** from `03` §8. `check-text-show-passes` has the failure block, then the skipped block, then the trailer, following "Rules for the text form". If a golden needs a value `03` §8 does not show, stop and report the gap rather than invent it.
- [ ] **Step 5: Run it again.** It should PASS.
- [ ] **Step 6: Commit.** `git commit -m "test(conformance): goldens for the nine 03 §8 renderings"`

---

### Task 6: Headline variants and the empty run

**Files:**
- Create: `internal/conformance/data/headline/<name>/kyn.config.yaml` and `internal/conformance/data/headline/<name>/case.json` (`{args, files, disk, exit, ok, jsonHeadline, textHeadline}`) for the six conditions of `03` §6
- Create: `internal/conformance/data/empty/{empty-json,empty-fail-on-empty-json,empty-sarif,empty-rdjson,empty-checkstyle}.{json,out}`
- Modify: `internal/conformance/conformance.go` (`Headlines()` reads the six cases; add `Empty() []Rendering`), `conformance_test.go` (remove Task 1's skip; add `TestHeadlinesShape`, `TestEmptyMatchesSpec`)

Every headline case uses one rule, `r`: `match: "{n}.go"`, `related: "{n}.txt"`, `expect: touched`. Plain input is `--files a.go`.

| Case | Setup | Exit | `ok` | JSON headline | Text headline |
| --- | --- | --- | --- | --- | --- |
| `fail` | `a.txt` on disk | 1 | false | `FAIL` | `FAIL` |
| `fail-empty-guard` | `--files b.md --fail-on-empty` | 1 | false | `FAIL` | `FAIL (nothing matched: --fail-on-empty)` |
| `non-blocking` | `severity: warn`, `a.txt` on disk | 0 | true | `NON-BLOCKING` | `NON-BLOCKING` |
| `pass` | `--files a.go,a.txt`, both on disk | 0 | true | `PASS` | `PASS` |
| `all-skipped` | `skipIf: missing`, no `a.txt` | 0 | true | `PASS` | `PASS (nothing evaluated: 1 skipped)` |
| `nothing-matched` | `--files b.md` | 0 | true | `PASS` | `PASS (nothing matched)` |

Empty run, using the `03` §8 policy with `--files README.md --format …`:
- `empty-json` is `03`'s empty-run object, re-indented.
- `empty-fail-on-empty-json` is the same object with `ok` false and `headline` `FAIL`.
- `empty-sarif`, `empty-rdjson` and `empty-checkstyle` carry the `kyn/fail-on-empty` synthetic diagnostic per `03` §8, "The empty-run diagnostic". There is no SARIF `locations` and no RDJSON `location`. Checkstyle uses `<file name="kyn.config.yaml">` with message `no rule produced an instance`.

- [ ] **Step 1: Write `TestHeadlinesShape`.** Six cases, the exact values of the table above. Also write `TestEmptyMatchesSpec`, which compares `empty-json` with `03`'s empty-run block, re-indented as in Task 5.
- [ ] **Step 2: Run them.** They should FAIL.
- [ ] **Step 3: Write the data by hand.**
- [ ] **Step 4: Remove Task 1's count skip.** Run `go test ./internal/conformance/ -count=1`; it should PASS, with every count exact.
- [ ] **Step 5: Commit.** `git commit -m "test(conformance): headline variants and empty-run outputs"`

---

### Task 7: Review sign-off

- [ ] **Step 1: Run the checks.** `test -z "$(gofmt -l internal/conformance)" && go vet ./internal/conformance/ && go test ./... -count=1`. Expected: silent, silent, every package `ok`.
- [ ] **Step 2: Check independence.** `go list -deps ./internal/conformance/ | grep -E 'kyn/internal/(glob|policy|changeset|engine|render)'`. Expected: no output.
- [ ] **Step 3: Open the PR,** `test(conformance): v3 contract data (Plan 2)`. The description lists every piece of copy this plan authored (Tasks 3 and 4) and the two spec edits (`04` message format, `03` §8 formatting), so the maintainer reviews them as one contract event. This review is the "reviewed before implementation" gate of `06` step 2.
