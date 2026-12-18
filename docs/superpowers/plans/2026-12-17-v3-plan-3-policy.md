# v3 Plan 3: Policy Loader (`internal/policy`) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build the v3 config loader as a standalone package. It reads `version` first, then checks the document root and validation rules 1 to 8, and returns the normalized model of `03` §7. Every validation error uses the exact one-line format, so Gate B of `07` passes against Plan 2's invalid corpus and the 36-combination rule 6/7 table.

**Architecture:** `policy.Parse(path, src)` decodes the file into a `yaml.Node` tree and walks it by hand. Walking the tree gives every key's line and column, lets the loader detect duplicate keys and resolve aliases and merge keys, and fixes the order in which errors are found. There are three passes: the document (version, top-level keys, `rules`, rule IDs), then field decoding for each rule (rule 1 and field types), then rules 2 to 8 for each rule. Within a pass, rules are processed in byte-wise ID order. Globs and templates are checked by `internal/glob` (Plan 1); this package attributes each error to a field and gives it a position. Rules 9 to 11 run at resolve time in Plan 5, which formats them with `Rule.Errorf`. Nothing is wired into the CLI.

**Tech Stack:** Go 1.22, `gopkg.in/yaml.v3` (already a dependency), `internal/glob`.

**Spec:** `docs/design/v3/04-grammar.md` (The document, Fields, Globs, Captures, Several globs, Exclude, Related-shaped paths, `related`, `expect`, `skipIf`, Informational rules, Validation, Sharing globs); `02-semantics.md` §4 (the four reachable pairs for rule 7); `03-instances-and-reports.md` §7 (normalized model); `07-conformance.md` Gate B. Contract data: `internal/conformance` (`Invalid()`, `RuleTable()`, `Scenario()`, `Headlines()`). Roadmap: `docs/superpowers/plans/2026-12-12-v3-engine-roadmap.md`.

**Depends on:** Plan 1 (#54) and Plan 2 (#55), both merged. It is independent of Plan 4.

## Global Constraints

- `go 1.22` floor. `internal/policy` imports `internal/glob` and `gopkg.in/yaml.v3`, and nothing else from this module. Only its tests import `internal/conformance`.
- Every validation error is `*policy.Error`, and the caller maps it to exit **2**. `Error()` is one line, verbatim from `04` Validation: `invalid config: <path>:<line>:<column>: rule "<id>": <field>: <text>`.
  - `<path>` is the `path` argument passed to `Parse`, which the caller makes relative to `--cwd`.
  - `<line>:<column>` are those of the field's YAML key. An absent document key (`version`, `rules`) reports `1:1`. An absent rule field reports the position of the rule's ID key.
  - The `<field>: ` prefix is left out when the text starts with the field name followed by a space or a colon.
  - Document-level errors leave out `rule "<id>": `. A bad or duplicate rule ID uses field `rules`. The version error has no field prefix.
- The corpus messages in `internal/conformance/data/invalid/*/case.json` are the contract. Copy them exactly. Never edit the corpus to fit the code.
- Determinism (`04` Validation, Always): rule IDs are processed in byte-wise order. `exclude`, `expect`, `changeType` and `flags` are de-duplicated and sorted; duplicates are not errors. `match` keeps its authored order. `Parse` returns the first error found, and that error is the same on every run.
- Errors from `internal/glob` are used verbatim as `<text>`. A text that starts with `match ` or `exclude ` belongs to that field; any other template error belongs to `related`.
- The defaults: `excludeRelated` is true. `severity` is `error`, or `info` when `expect: none`. `skipIf` is never.
- No CLI, report, golden or corpus change in this plan.

## Review Focus

1. **Shared globs through anchors and merge keys.** `04` Sharing globs promises that anchors work (OS15), and a team that shares globs often also shares rule fields with `<<: *defaults`. Both must decode, and an explicit key must override a merged one without being reported as a duplicate. Task 2.
2. **Files that are not one YAML mapping.** An empty file, a file of only comments, two documents, a YAML syntax error and a top-level list must each give one `invalid config:` line, never a panic or an empty policy. Task 1.
3. **Fields with the wrong YAML type.** `excludeRelated: "false"` (a quoted string), `match: {a: b}`, `flags: [[x]]` and `message: [a]` must be rejected and name the field, never coerced. A quoted `"false"` that read as true would silently invert the rule. Task 2.
4. **A field written twice in one rule.** Two `expect:` keys in one rule are a rule 1 error at the second key, not last-one-wins. Task 2.
5. **Error order with several bad rules.** A config whose rule `b` (first in the file) and rule `a` are both invalid reports `a`'s error, and the same error on every run (OS7). Task 3.

---

### Task 1: The error type and the document

**Files:**
- Create: `internal/policy/error.go`, `internal/policy/yaml.go` (node helpers), `internal/policy/policy.go` (types and `Parse`), `internal/policy/document_test.go`, `internal/policy/error_test.go`

**Interfaces:**
- Produces:

```go
type Position struct{ Line, Column int }
type Error struct {
    Path  string
    Pos   Position
    Rule  string // "" for document-level errors
    Field string // "" only for the version error and a rule that is not a mapping
    Text  string
}
func (e *Error) Error() string  // "invalid config: " + Path + ":" + line:col + ": " + e.Detail()
func (e *Error) Detail() string // `rule "<id>": <field>: <text>`, with the omissions above
func Parse(path string, src []byte) (*Policy, error) // error is always *Error
type Policy struct{ Rules []*Rule } // sorted by ID
type Rule struct{ ID string; Origin Position /* more fields from Task 2 */ }
// yaml.go (unexported):
type pair struct{ key, value *yaml.Node }
func mappingPairs(n *yaml.Node) (pairs []pair, dup *yaml.Node, err *Error)
// Resolves aliases and expands `<<` merge keys (a mapping or a list of
// mappings). Explicit keys override merged ones. dup is the first explicit
// key written twice (the caller words that error). A merge value of any other
// kind gives the field `<<` error `a merge key takes a mapping or a list of
// mappings, not <kind>`.
func resolve(n *yaml.Node) *yaml.Node            // follows AliasNode
func describeKind(n *yaml.Node) string           // "a list", "a mapping", "null", "a scalar"
```

  Document order and texts. Each check runs only if the ones before it passed.
  1. **YAML syntax.** A `yaml.v3` syntax error (`yaml: line N: <msg>`) gives `invalid config: <path>:<N>:1: <msg>`. With no line number in the error, it gives `<path>:1:1:`.
  2. **More than one document.** Read every document with `yaml.NewDecoder`. A second document is an error at its first node: `a config file holds one YAML document; remove the "---" separator and what follows`.
  3. **`version` is read first.** An empty file, a file of only comments, or a root that is not a mapping all count as no version. An absent version gives `this kyn reads config version 3; the file has no version` at `1:1`. Any value other than the integer `3` gives `this kyn reads config version 3; the file says <v>` at the `version` key. The only accepted value is a scalar with tag `!!int` that decodes to 3.
     - `<v>` is the scalar exactly as written. A double-quoted value prints as `"…"` and a single-quoted one as `'…'`. A non-scalar prints as `a list` or `a mapping`, and an empty value prints as `null`.
     - An integer `1` or `2` adds `; run a kyn release that reads version <v>`. An integer above 3 adds `; upgrade to a kyn release that reads version <v>`. Any other value adds nothing.
  4. **Top-level keys,** in document order. A key other than `version` or `rules` gives field `<key>` with the text `unknown top-level key; a config has only version and rules`. A `version` or `rules` key written twice gives `<key>: appears twice; keep one` at the second key.
  5. **`rules`.** An absent key gives `rules: is required; write a non-empty mapping of rule IDs to rules` at `1:1`. A null, `{}`, list or scalar value gives `rules: must be a non-empty mapping of rule IDs to rules, not <null|an empty mapping|a list|a scalar>` at the `rules` key.
  6. **Rule IDs,** in document order. An ID that does not match `^[A-Za-z0-9][A-Za-z0-9._-]*$` gives `rules: rule ID "<id>" is not allowed; use ASCII letters, digits, ".", "_" and "-", starting with a letter or digit`. A repeat gives `rules: rule ID "<id>" appears twice; give each rule a unique ID` at the second key. Both use the ID key's position.

- [ ] **Step 1: Write the tests.**
  - `TestErrorDetail` is a table over `Detail()` and `Error()`:
    - field `expect`, text `missing is …` gives `rule "r": expect: missing is …`
    - field `skipIf`, text `skipIf: absent is …` gives `rule "r": skipIf: absent is …`
    - field `match`, text `match glob "x": …` gives no prefix
    - field `severity`, text `expect: none rules …` gives `severity: expect: none rules …` (the text starts with another field's name)
    - document level: rule `""`, field `rules` gives `rules: …`
    - the version error has no field
  - `TestDocumentCorpus` runs every `conformance.Invalid()` case whose name starts with `doc-`, plus `r1-duplicate-id`: `Parse("kyn.config.yaml", c.Config)` must return an error whose `Error()` equals `c.Stderr`.
  - `TestDocumentEdges` checks exact strings:
    - an empty file and a comments-only file each give `…:1:1: this kyn reads config version 3; the file has no version`
    - `version: 4` gives `…; the file says 4; upgrade to a kyn release that reads version 4`
    - `version: 1` gives the `run a kyn release that reads version 1` suffix
    - `version: '3'` gives `the file says '3'`
    - `version: [3]` gives `the file says a list`
    - a top-level list gives the no-version message
    - a second document (`---`) gives the one-document error at its line
    - an unclosed `[` gives an `invalid config: kyn.config.yaml:<n>:1:` syntax error
    - `version` written twice gives `version: appears twice; keep one` at the second key
- [ ] **Step 2: Run them.** `go test ./internal/policy/ -count=1` should FAIL to compile.
- [ ] **Step 3: Implement** `error.go`, `yaml.go`, and `Parse`'s document pass. In this task, `Parse` returns a `Policy` whose rules carry only `ID` and `Origin`.
- [ ] **Step 4: Run them again.** They should PASS.
- [ ] **Step 5: Commit.** `git commit -m "feat(policy): error format and the config document"`

---

### Task 2: Decoding rule fields (rule 1 and field types)

**Files:**
- Create: `internal/policy/decode.go`, `internal/policy/decode_test.go`
- Modify: `internal/policy/policy.go` (the full `Rule`), and `docs/design/v3/04-grammar.md` under "Sharing globs", adding one sentence: merge keys (`<<: *defaults`) work too, and a key written in the rule overrides a merged one.

**Interfaces:**
- Consumes: Task 1's `mappingPairs`, `resolve`, `describeKind`, `Error` and `Position`.
- Produces the full model. Plan 5 relies on these names:

```go
type Assertion string // "touched", "untouched", "exists", "absent", "none"
type Gate string      // "never", "missing", "exists", "absent"
type ChangeType string // "added", "modified", "renamed"; the same strings as changeset.Status, so Plan 5 compares string values (no import of the unmerged Plan 4)
type Severity string  // "info", "warn", "error"
type Rule struct {
    ID             string
    Match          []string       // authored order, as written
    Exclude        []string       // sorted, de-duplicated
    Selector       *glob.Selector // set by Task 3
    Related        *glob.Template // nil when the rule has no related
    RelatedText    string
    ExcludeRelated bool           // default true
    Expect         []Assertion    // sorted, de-duplicated; exactly [none] for an informational rule
    SkipIf         Gate           // default "never"
    ChangeType     []ChangeType   // sorted, de-duplicated; empty means all
    Severity       Severity       // default error, or info with expect: none
    Message, Why   string
    Flags          []string       // sorted, de-duplicated
    Origin         Position       // the rule ID key
    MatchPos, RelatedPos Position // the field keys; zero when absent
    // unexported: field positions for later checks, the path
}
func (r *Rule) Errorf(field, text string) *Error // positions at that field's key ("match" → MatchPos, "related" → RelatedPos, otherwise that key or Origin); Plan 5 uses it for rules 9 to 11
```

  Field decoding is pass 1 and runs over every rule, in ID order, before any rule 2–8 check runs anywhere. Within a rule, checks run in document order.
  - **Unknown field:** corpus text `<key>: unknown field; the rule fields are match, exclude, excludeRelated, related, expect, skipIf, changeType, severity, message, why, flags`.
  - **A field written twice:** `<field>: appears twice in the rule; keep one`, at the second key. Explicit keys only; see Task 1's merge rule.
  - **A rule that is not a mapping:** `rule "<id>": must be a mapping of rule fields, not <kind>`, with no field.
  - **Types.**
    - `match`, `exclude`, `expect`, `changeType` and `flags` take a string or a list of strings. Anything else gives `<field>: must be a string or a list of strings, not <kind>`. A list item that is not a scalar gives `<field>: every item must be a string, not <kind>`.
    - `related`, `skipIf`, `severity`, `message` and `why` take a string. A non-scalar gives `<field>: must be a string, not <kind>`. A list-valued `related` instead gives the corpus `r3-list-related` text.
    - `excludeRelated` takes only `!!bool` `true` or `false`. Anything else, including the quoted `"false"`, gives `excludeRelated: must be true or false, not <the value as written>`.
    - A null value for any field gives `<field>: has no value; remove the key or give it one`.
    - Scalars of other tags are read as their written text (`match: 3` is the glob `3`).
  - **Empty values:** an empty string in `flags` gives `flags: a flag name cannot be empty`. An empty `message` or `why` counts as absent.

- [ ] **Step 1: Write the tests.**
  - The corpus cases `r1-unknown-field` and `r3-list-related` give their exact `Stderr`.
  - `TestDecodeTypes` is a table of exact errors: `excludeRelated: "false"`, `excludeRelated: yes` (yaml.v3 reads `yes` as a string), `match: {a: b}`, `flags: [[x]]`, `message: [a]`, `skipIf: [missing]`, `related:` (null), and `expect:` written twice.
  - `TestDecodeModel`: a full rule using every field decodes to the exact `Rule`. Set fields arrive sorted and de-duplicated (`flags: [b, a, b]` gives `[a, b]`), and `match` keeps its written order. Every default is checked once.
  - `TestAnchorsAndMerge`:
    - The `04` "Sharing globs" config parses, and both rules' `Match` is the two globs.
    - Rule `a: &d {match: a.go, related: docs/x.md, expect: touched, skipIf: missing}` and rule `b: {<<: *d, match: b.go, expect: exists}` decode `b` as `Match [b.go]`, `RelatedText docs/x.md`, `Expect [exists]` and `SkipIf missing`. Explicit keys override merged ones with no duplicate error.
    - `<<: 3` gives the merge-key error from Task 1.
  - `TestPassOrder`: an unknown field in rule `z` is reported before a bad glob in rule `a`. Pass 1 runs before pass 2.
- [ ] **Step 2: Run them.** They should FAIL.
- [ ] **Step 3: Implement** `decode.go`. The Selector and Related stay nil until Task 3.
- [ ] **Step 4: Run them again.** They should PASS.
- [ ] **Step 5: Commit.** `git commit -m "feat(policy): decode rule fields with positions, anchors and merge keys"`

---

### Task 3: Rules 2 to 6 and 8

**Files:**
- Create: `internal/policy/validate.go`, `internal/policy/validate_test.go`

**Interfaces:**
- Consumes: Task 2's `Rule`. From `internal/glob`: `Compile(g string, allowCaptures bool) (*Glob, error)`, `NewSelector(match, exclude []string) (*Selector, error)`, `(*Selector).Captures() []Capture`, `ParseTemplateWith(tpl string, s *Selector, opt Options) (*Template, error)` and `Options{ExcludeRelated bool}`.
- Produces: `func validate(r *Rule) *Error` (rules 2–6 and 8; Task 4 inserts rule 7). On success it sets `r.Selector` and `r.Related`.

  The order within a rule is fixed and is the contract for which error is reported first:
  1. **Rule 2, `match`.**
     - An absent key gives the corpus text `match: is required; write at least one glob that selects the rule's source files` at the rule ID.
     - An empty list gives `match: is empty; write at least one glob that selects the rule's source files` at the `match` key.
     - Each `match` glob goes through `glob.Compile(g, true)` and each `exclude` glob through `glob.Compile(g, false)`, so an error is attributed to its own field.
     - Then `glob.NewSelector`. Its text is reported under `exclude` when it starts with `exclude `, and under `match` otherwise.
  2. **Rule 5, `expect`.**
     - An absent key gives the corpus `r5-expect-absent` text.
     - An empty list gives `expect: is empty; write what must be true of the related file (touched, untouched, exists or absent), or none for a rule that only reports`.
     - `missing` gives the corpus text. Another unknown value gives `expect: "<v>" is not an expect value; use touched, untouched, exists, absent or none`.
     - `none` with other values gives `expect: none stands alone; remove it or the other values`.
     - Contradictions: `touched` with `untouched` gives `expect: touched and untouched contradict each other; keep one of them`, and `exists` with `absent` gives `expect: exists and absent contradict each other; keep one of them`.
  3. **Rule 6.** These use the corpus texts where they exist:
     - `related` absent unless `expect: none`
     - `skipIf` without `related`
     - `excludeRelated` without `related`
     - `skipIf: removed`, and `skipIf: absent` with any `expect` but `none`, both give the `r6-skipif-absent-asserting` text
     - another `skipIf` value gives `skipIf: "<v>" is not a skipIf value; use missing or exists, or absent with expect: none`
     - a `changeType` value outside the three gives `changeType: "<v>" is not a change type; use added, modified or renamed`
     - a `severity` value outside the three gives `severity: "<v>" is not a severity; use info, warn or error`
  4. **Rules 3 and 4, `related`.**
     - With `related`: `glob.ParseTemplateWith(r.RelatedText, sel, glob.Options{ExcludeRelated: r.ExcludeRelated})`. A text starting with `match ` goes under field `match` at the `match` key; any other text goes under `related`.
     - Without `related`, a selector with captures gives the corpus `r4-capture-without-related` text at the `match` key. It names the first glob that has a capture, and that glob's first capture.
  5. **Rule 8** (only with `expect: none`). An explicit severity other than `info` gives the corpus `r8-none-severity` text at the `severity` key. No `message` and no `flags` gives the corpus `r8-none-silent` text at the `expect` key.

- [ ] **Step 1: Write the tests.**
  - `TestValidateCorpus` runs every corpus case named `r2-*`, `r3-coverage`, `r3-self`, `r4-*`, `r5-*`, `r6-*` and `r8-*`. The `Error()` must equal `Stderr`.
  - `TestValidateAuthored` checks the exact texts of each new message above: the empty `match`, the empty `expect`, the unknown expect, skipIf, changeType and severity values, `none` with `touched`, and `exists` with `absent`. It also checks a capture in `exclude` (field `exclude`, the glob's own text) and an `exclude` identical to a `match` glob.
  - `TestValidateOrder`:
    - In one rule with a bad glob and a bad `expect`, the glob error wins.
    - With `expect: touched` and no `related` plus a capture, rule 6 wins over rule 4.
    - Across rules, invalid `b` is first in the file and invalid `a` is second, and `a`'s error is reported. Parsing the same config 30 times gives the same string every time.
  - `TestValidateSets`:
    - A valid rule has a non-nil `Selector` and `Related`.
    - For `go-test` (`**/{name}.go` with `{dir}/{name}_test.go`), `Selector.SetAside("a_test.go")` is true.
    - `expect: none` with no severity gives `Severity == "info"`.
- [ ] **Step 2: Run them.** They should FAIL.
- [ ] **Step 3: Implement** `validate.go` and call it from `Parse` in pass 2.
- [ ] **Step 4: Run them again.** They should PASS.
- [ ] **Step 5: Commit.** `git commit -m "feat(policy): validation rules 2 to 6 and 8 with exact messages"`

---

### Task 4: Rule 7 and the 36-combination table

**Files:**
- Create: `internal/policy/gate.go`, `internal/policy/gate_test.go`
- Modify: `internal/policy/validate.go` (rule 7 runs after step 4 of Task 3 and before rule 8)

**Interfaces:**
- Produces: `func reachable(e []Assertion, g Gate) (canPass, canFail bool)`. It is evaluated over the four pairs of `02` §4: (exists, touched), (exists, not touched), (removed, not touched) and (missing, not touched).
  - `skipIf: missing` drops (missing, not touched), and `skipIf: exists` drops both exists pairs.
  - An `expect` list passes on a pair when every assertion holds there: `touched` means touched; `untouched` means not touched and not removed; `exists` means the state is exists; `absent` means removed or missing.
  - `expect: none` is exempt and never reaches this function.
  - The messages are verbatim from `04`:
    - `expect <x> can never pass with <gate>, so the rule could only fail; change expect or skipIf`
    - `expect <x> can never fail with <gate>, so it checks nothing; use expect: none with flags to report without failing`
  - `<x>` is the bare value, or the sorted flow list `[a, b]`. `<gate>` is `skipIf: <v>`, or `no skipIf`. Both use field `expect` at the `expect` key.

- [ ] **Step 1: Write the tests.**
  - `TestRuleTable` runs every `conformance.RuleTable()` combination. Each builds the rule `match: "a.go"` with `related: "docs/a.md"`, the combination's `skipIf` and `expect`, and `message: "m"` when the expect is `none`.
    - An accepted combination gives no error.
    - A rejected one gives an error whose `Detail()` equals `rule "r": ` followed by `Message`.
    - The test fails when the table does not have 36 rows.
  - The corpus `r7-never-passes` and `r7-never-fails` give their exact `Stderr`.
  - `TestReachable` is a table of (expect, gate) giving (canPass, canFail), taken from the examples in `04` rule 7:
    - `skipIf: exists` with `[exists]` gives (false, true), and with `[absent]` gives (true, false).
    - `[absent, touched]` gives (false, true) both with no gate and with `skipIf: missing`.
    - `skipIf: missing` with `[absent]` and with `[exists]` both give (true, true). These are vacuous in plain mode but needed in git mode, so both are accepted.
- [ ] **Step 2: Run them.** They should FAIL.
- [ ] **Step 3: Implement** `gate.go` and insert rule 7.
- [ ] **Step 4: Run them again.** They should PASS.
- [ ] **Step 5: Commit.** `git commit -m "feat(policy): rule 7 over the reachable states"`

---

### Task 5: Gate B over the whole corpus, and errors at resolve time

**Files:**
- Create: `internal/policy/gate_b_test.go`

**Interfaces:**
- Consumes: everything above, plus `conformance.Invalid()`, `conformance.Scenario()` and `conformance.Headlines()`.

- [ ] **Step 1: Write the tests.**
  - `TestInvalidCorpus` runs every `conformance.Invalid()` case.
    - For a load-time case (every name except `r9-*`, `r10-*` and `r11-*`), `Parse("kyn.config.yaml", c.Config)` gives `Error() == c.Stderr`.
    - For the three resolve-time cases, `Parse` succeeds. Then `rule.Errorf(field, text).Error() == c.Stderr`, where the field and text are hardcoded in the test from the corpus:
      - `r9-overlap`: field `match`, text `"internal/order_handler.go" matches two match globs …`
      - `r10-self` and `r11-dotdot`: field `related`, with the text after `rule "r": `
    - This pins the positions Plan 5 needs.
    - The test fails if a corpus case belongs to neither group.
  - `TestValidConfigs`: each of these parses with no error:
    - the `config` of `conformance.Scenario()`, decoded with yaml.v3 as in `internal/conformance/conformance_test.go`
    - every `conformance.Headlines()` `Config`
    - each `04` example rule, taken from the spec text and hardcoded in the test file: the common rule, `story-sync`, `py-test`, `go-test`, `test-source` (with `excludeRelated: false`), `payments-review`, `needs-story`, `design-review-signal`, and `match: "**"` with `related: "CHANGELOG.md"`
- [ ] **Step 2: Run them.** Fix any mismatch in the code, never in the corpus. If a corpus line contradicts `04`, stop and report it.
- [ ] **Step 3: Commit.** `git commit -m "test(policy): Gate B over the invalid corpus and the spec examples"`

---

### Task 6: Sign-off

- [ ] **Step 1: Run the checks.** `test -z "$(gofmt -l internal/policy)" && go vet ./internal/policy/ && go test -race -count=1 ./internal/policy/ && go test ./... -count=1`. Every package should report `ok`.
- [ ] **Step 2: Check the package boundaries.** Run `go list -deps ./internal/policy/ | grep 'github.com/dills122/kyn/'`. It should print exactly `internal/glob` and `internal/policy`. Then run `go list -deps -test ./internal/policy/ | grep -E 'kyn/internal/(config|family|rules|report|changes|changeset)$'`, which should print nothing.
- [ ] **Step 3: Update `04`'s status line.** It should name the built packages: the matcher (`internal/glob`) and the loader (`internal/policy`).
- [ ] **Step 4: Open the PR,** `feat(policy): v3 config loader (Plan 3)`. The description lists the messages this plan authored (Tasks 1–3), the pass and field order, and the merge-key decision.
