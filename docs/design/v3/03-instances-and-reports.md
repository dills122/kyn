# Instances and reports

Status: final. Current state only; history is in
[`notes.md`](notes.md).

## 1. What an instance is

A rule is evaluated once per **instance**: the group of changed source files
that agree on every variable the rule's `related` template uses.

> A rule's instance key is the values of **exactly the variables its `related`
> template uses**.

| `related` | Variables used | Instances |
| --- | --- | --- |
| `{dir}/{name}.stories.ts` | `dir`, `name` | one per component |
| `{dir}/README.md` | `dir` | one per directory |
| `locales/fr/{name}.json` | `name` | one per file name |
| `CHANGELOG.md` | none | one for the whole rule |
| *(no `related`)* | none | one for the whole rule |

Today the key is always `{dir}/{base}`, taken from the source file, so a
template that ignores the file name demands the same path once per source file
(OS13: three changed files under `CHANGELOG.md` produce three identical
failures). Deriving the key from the template makes that one failure listing
three sources.

Consequences:

- Source files that agree on every variable `related` uses resolve to the same
  path. The "template resolves differently within one instance" error
  (`internal/family/resolver.go:117`) cannot occur, and neither can the
  contradiction in the shipped `api` preset (OS11).
- Instances belong to a rule. Two rules with the same `match` and templates
  that use the same variables produce their own, identically named, instances.
  Rules whose templates use different variables group differently (`{dir}/README.md`
  gives one instance per directory, `CHANGELOG.md` one for the whole rule), so
  result counts follow each rule's key, not v2's rules × file instances (OS9).
- The converse is not guaranteed. Two instances can demand the same path when
  `related` joins variables with text that can also occur inside their values
  (`docs/{a}-{b}.md`). That is reported as two failures, not hidden; see the
  limits in [`04-grammar.md`](04-grammar.md).

`related` may not contain `..`, so a template cannot reach the same file from
different directories by walking back up. The resolved path is checked too: a
captured value can itself be `..`, and a result with a `.` or `..` segment is an
error ([`04-grammar.md`](04-grammar.md), rule 11).

## 2. Instance names

`instanceName` is the key rendered for people: the variable values joined with
`/`, in the order the variables first appear in `related`, with empty values
left out. If nothing is left, the name is `.`. A rule that uses no variables has
a single instance named `(all)`.

| Case | Name |
| --- | --- |
| `{dir}/{name}.stories.ts`, `src/ui/button.component.ts` | `src/ui/button` |
| `{dir}/README.md`, `terraform/vpc/main.tf` | `terraform/vpc` |
| `{dir}/package-lock.json`, `package.json` at the root | `.` |
| `{dir}/{name}.test.tsx`, `page.tsx` at the root | `page` |
| `tests/{pkg}/test_{name}.py`, `src/app.py` | `app` |
| `src/test/java/{pkg}/{name}Test.java` | `com/acme/billing/Invoice` |
| no variables | `(all)` |

The name is unique within a rule. At most one variable in a template can contain
`/` (`{dir}` or a `{**name}` capture; validation enforces this), so every other
value is a single segment. The number of single-segment values is fixed by the
template, which makes the join unambiguous: whatever remains after taking them
is the one variable that can span segments, and an empty value contributes no
component. The name `.` means every value was empty, with one exception: a
`{name}` capture can itself be `.` (`..component.ts` under
`{name}.component.ts`), which also renders `.`. Within one rule the two cannot
both occur, because a template whose only single-segment value is non-empty
never has every value empty. An earlier draft rendered the root as `(root)`,
which collides with a real directory of that name (`(root)` is a common
Next.js route group).

Without the one-variable rule, two multi-segment values could render the same
string (`p/q` + `r` and `p` + `q/r`).

Internally the key is the NUL-joined values; it is never reported. Names are
derived from source-side variables only, never from the resolved related path.

## 3. Ordering

Results sort by `ruleId`, then `instanceName`, byte-wise. Source files within an
instance are sorted. Rule IDs are processed in sorted order, so the first error
reported is also stable (OS7 is the record of what happens otherwise).

## 4. Report fields

v3 removes the family vocabulary, and fields are named for what they are. The
names below are **final**: the examples in §8 are the contract, and goldens are
written from them. The full v2-to-v3 key list is in
[`06-cutover.md`](06-cutover.md).

| Output | v3 |
| --- | --- |
| `check` JSON | top level `ok`, `headline`, `inputMode`, `removalInfo`, `summary` (`evaluated`, `passed`, `failed`, `info`, `skipped`, `errors`, `warnings`, `empty`), `flags`, `rulesWithoutInstances`, `setAside`, `results`; per result `ruleId`, `instanceName`, `status`, `severity`, `message`, `reason`, `sources`, `related`, `relatedState`, `touched`, `flags` |
| `check` text | headline line, one `Instance:` block per listed result, a counts line, `Set aside:`, `Without instances:`, `Flags:` and `Input:` lines |
| `explain` JSON | top level `inputMode`, `removalInfo`, `rulesWithoutInstances`, `setAside`, `results`; each result is the `check` result plus `why` (when the rule has one) and `trace` |
| `explain` text | the `check` text block for every result, with `ChangeType:`, `SkipIf:` and `Expect:` trace lines (`Expect:` replaces `Expected:` and is absent when the instance was skipped) and `Why:` |
| `--dry-run-resolve` JSON and text | `inputMode`, `removalInfo`, `changedCount`, `changedFiles`, `removedFiles`, `droppedFiles`, `matchedInstances`, `rules` (per rule `ruleId`, `matchedInstances`, `setAside`, `instances`) |
| SARIF | failures only; result `properties`: `instanceName`, `reason`, `relatedState`, `related`, `sources`, `severity`; `relatedLocations` for the related path; rule `fullDescription` = `why`, never an instance's message |
| RDJSON, Checkstyle | failures only; message suffix `(instance: <name>, <reason text>)`, and in Checkstyle then ` Related: <path>`; location = first source, never a fallback, since an instance name is not a path |

`explain` traces name the fields the author wrote: `ChangeType:`, `SkipIf:` and
`Expect:` in text; `changeType`, `skipIf` and `expect` in JSON; clause strings
`skipIf.missing`, `expect.touched`, and so on. A `skipIf` trace states which of
the three states it saw.

`why` is carried into SARIF `fullDescription` and `explain`. Today
`description` is accepted and read by nothing, while SARIF fills both
description slots with the message (OS10).

## 5. Nothing disappears silently

Today `check` has no representation for a skipped rule: no status, no counter,
and the result is absent from JSON. Only `explain` shows it. A rule that never
applies is indistinguishable from a rule that passed. v3 reports:

- **Skips.** `check` counts them in text (`Skipped: N`) and JSON
  (`summary.skipped`), always; JSON `results` include skipped entries with
  `status: "skipped"` and a `reason`, and text lists them with `--show-passes`,
  alongside passes. `explain` lists every skipped result with its trace. This
  covers `changeType` as well as `skipIf`. The preview evaluates nothing, so it
  has no skips.
- **Set-aside paths**, in `check`, `explain` and the preview: every changed path
  a rule's `match` selected but set aside because it has the shape of that
  rule's `related` ([`04-grammar.md`](04-grammar.md)): JSON `setAside`
  (`{ruleId, path}`, sorted by rule, then path) and a text `Set aside:` line.
  Paths removed by `exclude` are the author's explicit choice and are not listed.
- **Rules without instances**: in `check` and `explain`, JSON
  `rulesWithoutInstances` and a text `Without instances:` line; in the preview,
  a count of 0 for the rule.

The machine formats that carry only failures (SARIF, RDJSON, Checkstyle) carry
none of these.

## 6. Headline, `ok` and exit

`ok` is true exactly when the exit code is 0. The JSON `headline` is one of three
words; the text headline adds a parenthesis that tells apart outcomes a reader
can confuse.

| Condition | Exit | `ok` | JSON `headline` | Text headline |
| --- | --- | --- | --- | --- |
| a failure at or above `--fail-on` | 1 | false | `FAIL` | `FAIL` |
| `--fail-on-empty` and no rule produced an instance | 1 | false | `FAIL` | `FAIL (nothing matched: --fail-on-empty)` |
| failures exist, none at or above `--fail-on` | 0 | true | `NON-BLOCKING` | `NON-BLOCKING` |
| no failures, at least one result evaluated | 0 | true | `PASS` | `PASS` |
| no failures, instances exist but all were skipped | 0 | true | `PASS` | `PASS (nothing evaluated: N skipped)` |
| no rule produced an instance, no `--fail-on-empty` | 0 | true | `PASS` | `PASS (nothing matched)` |

An all-skipped run is not empty, so `--fail-on-empty` does not fail it.
`summary.empty` is always present and true exactly when no rule produced an
instance.

Today a failing `severity: warn` rule prints `PASS` directly above
`Rules failed: 1` (OS12), and the shipped `web-ui` preset triggers it. `PASS`
becomes a claim that nothing failed.

## 7. Normalized model

Ordered slices, never maps.

```go
type Policy struct {
    Rules []Rule // sorted by ID
}

type Rule struct {
    ID             string
    Match          []Glob      // compiled, in authored order (messages only)
    Exclude        []Glob
    ExcludeRelated bool        // default true
    Related        Template    // empty for a related-less informational rule
    Expect         []Assertion // sorted; or the single value none
    SkipIf         Gate        // never | missing | exists | absent
    ChangeType     []changes.Status
    Severity       string
    Message        string // authored; generated text is chosen per reason
    Why            string
    Flags          []string
    Origin         Position // file, line, column, for validation errors
}
```

The block is a sketch; the authoritative model is `internal/policy` (`Policy`, `Rule`), which keeps `match` as written plus a compiled `glob.Selector`, uses its own `ChangeType` strings (`added`, `modified`, `renamed`), and carries field positions for errors.

## 8. Report contracts

The examples below are the contract; golden fixtures are written from them by
hand before the implementation exists ([`07-conformance.md`](07-conformance.md)).
Keys are listed in the order they are written. Arrays are ordered as §3 says;
`flags`, `rulesWithoutInstances` and `setAside` are sorted and deduplicated. A
key marked *absent* below is omitted, never written as `null`.

JSON outputs (`check`, `explain`, preview, SARIF, RDJSON) are written with
two-space indentation, one key per line, in the key order shown, and a trailing
newline; the examples below are compacted for reading. JSON is written without
HTML escaping: `<`, `>` and `&` appear as themselves, never as `\u003c`,
`\u003e` or `\u0026`. Checkstyle is written
with two-space indentation and a trailing newline. Text outputs are exactly as
shown, ending in a newline.

All examples use this policy and change (git mode, `--base origin/main
--head HEAD`), except the empty run, which uses the same policy with plain
input:

```yaml
version: 3
rules:
  changelog:
    match: "packages/{pkg}/**"
    related: "packages/{pkg}/CHANGELOG.md"
    expect: touched
  go-test:
    match: "internal/**/{name}.go"
    related: "{dir}/{name}_test.go"
    expect: touched
    skipIf: missing
    message: "Go file changed but its test did not."
    why: "Tests document behavior; change them together."
  story-sync:
    match: "src/**/{name}.component.ts"
    related: "{dir}/{name}.stories.ts"
    expect: touched
    skipIf: missing
```

```text
M	internal/orders/order_handler.go
D	internal/orders/order_handler_test.go
M	internal/orders/refund_handler_test.go
M	src/ui/button.component.ts
```

`src/ui/button.stories.ts` has never existed.

### `check --format json`

```json
{
  "ok": false,
  "headline": "FAIL",
  "inputMode": "git",
  "removalInfo": true,
  "summary": {"evaluated": 1, "passed": 0, "failed": 1, "info": 0, "skipped": 1, "errors": 1, "warnings": 0, "empty": false},
  "flags": [],
  "rulesWithoutInstances": ["changelog"],
  "setAside": [{"ruleId": "go-test", "path": "internal/orders/refund_handler_test.go"}],
  "results": [
    {
      "ruleId": "go-test",
      "instanceName": "internal/orders/order_handler",
      "status": "fail",
      "severity": "error",
      "message": "Go file changed but its test did not.",
      "reason": "removed",
      "sources": ["internal/orders/order_handler.go"],
      "related": "internal/orders/order_handler_test.go",
      "relatedState": "removed",
      "touched": false,
      "flags": []
    },
    {
      "ruleId": "story-sync",
      "instanceName": "src/ui/button",
      "status": "skipped",
      "severity": "error",
      "reason": "related_missing",
      "sources": ["src/ui/button.component.ts"],
      "related": "src/ui/button.stories.ts",
      "relatedState": "missing",
      "touched": false,
      "flags": []
    }
  ]
}
```

Definitions. In `summary`, `evaluated` is `passed + failed + info` (skipped
results are not evaluated); `errors` and `warnings` count **failed** results by
severity (v2 counted every result by severity, which inflated `errors` for
informational rules, OS14). Top-level `flags` is the union of every applied
rule's flags. `message` follows [`02-semantics.md`](02-semantics.md) §5: present
on `fail` and on `info` when the rule has one, absent on `pass` and `skipped`.
`reason` is absent on `pass` and `info`. A related-less informational result has
no `related`, `relatedState` or `touched`. A rule with no instance appears in
`rulesWithoutInstances`, never as a result. `--summary-only` is the same object
without `results`.

An **empty run** (no instance at all). It is the same policy run with
`--files README.md` (plain input), so `inputMode` is `paths` and `removalInfo`
is false ([`02-semantics.md`](02-semantics.md) §6):

```json
{"ok": true, "headline": "PASS", "inputMode": "paths", "removalInfo": false, "summary": {"evaluated": 0, "passed": 0, "failed": 0, "info": 0, "skipped": 0, "errors": 0, "warnings": 0, "empty": true}, "flags": [], "rulesWithoutInstances": ["changelog", "go-test", "story-sync"], "setAside": [], "results": []}
```

With `--fail-on-empty` the same run exits 1 with `"ok": false` and
`"headline": "FAIL"`.

### `check --format text`

Default output lists failures; `--show-passes` adds passed, info and skipped
results in the same order.

```text
FAIL
Instance: go-test internal/orders/order_handler
  Status:   fail (severity: error)
  Source:   internal/orders/order_handler.go
  Related:  internal/orders/order_handler_test.go (removed)
  Expected: touched
  Reason:   removed by this change
  Message:  Go file changed but its test did not.

Instances: 1 evaluated, 0 passed, 1 failed, 0 info; Skipped: 1
Set aside: go-test internal/orders/refund_handler_test.go
Without instances: changelog
Input: git (removal information: yes)
```

With `--show-passes` the skipped result follows the failure:

```text
Instance: story-sync src/ui/button
  Status:   skipped (severity: error)
  Source:   src/ui/button.component.ts
  Related:  src/ui/button.stories.ts (missing)
  Reason:   related is missing
```

Rules for the text form: blocks are separated by one blank line; a block has
`Status:`, written `<status> (severity: <severity>)`, then one `Source:` line
per source (the label only on the first, the rest aligned under it), `Related:`
with the state in parentheses (absent for a related-less rule), `Expected:` (the
`expect` value, only on `fail`), `Reason:` (on `fail` and `skipped`),
`Message:` (when the result has one) and `Flags:` (when the rule added any).
After the blocks: the counts line,
`Instances: <e> evaluated, <p> passed, <f> failed, <i> info; Skipped: <s>`,
which counts instances and not rules (one rule with two changed components reads
`Instances: 2 evaluated`); then
`Set aside:`, `Without instances:` and `Flags:` lines, each only when non-empty,
listing entries separated by `, `; then `Input:`, which says
`paths (no removal information)` for plain input.

### `explain --format json`

`explain` evaluates the same input as `check` and returns every result,
including skipped ones, each being the `check` result plus `why` (when the rule
has one) and `trace`.

```json
{
  "inputMode": "git",
  "removalInfo": true,
  "rulesWithoutInstances": ["changelog"],
  "setAside": [{"ruleId": "go-test", "path": "internal/orders/refund_handler_test.go", "template": "{dir}/{name}_test.go"}],
  "results": [
    {
      "ruleId": "go-test",
      "instanceName": "internal/orders/order_handler",
      "status": "fail",
      "severity": "error",
      "message": "Go file changed but its test did not.",
      "reason": "removed",
      "sources": ["internal/orders/order_handler.go"],
      "related": "internal/orders/order_handler_test.go",
      "relatedState": "removed",
      "touched": false,
      "flags": [],
      "why": "Tests document behavior; change them together.",
      "trace": {
        "skipIf": {"value": "missing", "relatedState": "removed", "skipped": false, "clause": "skipIf.missing"},
        "expect": [{"value": "touched", "passed": false, "clause": "expect.touched"}]
      }
    },
    {
      "ruleId": "story-sync",
      "instanceName": "src/ui/button",
      "status": "skipped",
      "severity": "error",
      "reason": "related_missing",
      "sources": ["src/ui/button.component.ts"],
      "related": "src/ui/button.stories.ts",
      "relatedState": "missing",
      "touched": false,
      "flags": [],
      "trace": {
        "skipIf": {"value": "missing", "relatedState": "missing", "skipped": true, "clause": "skipIf.missing"},
        "expect": []
      }
    }
  ]
}
```

`why` is present when the rule has one. In `trace`, `changeType` (shape
`{"value": ["added"], "matched": true}`) and `skipIf` are present when the rule
has them; `expect` is always a list, one entry per listed value, empty when the
instance was skipped before evaluation. `setAside` entries add the `template`.
`explain` takes no `--fail-on-empty`, has no headline in JSON, and never exits 1
for a result. `--summary-only` is not accepted by `explain`.

### `explain --format text`

```text
FAIL
Instance: go-test internal/orders/order_handler
  Status:   fail (severity: error)
  Source:   internal/orders/order_handler.go
  Related:  internal/orders/order_handler_test.go (removed)
  SkipIf:   missing: applies (related is removed)
  Expect:   touched: fail (removed by this change)
  Reason:   removed by this change
  Message:  Go file changed but its test did not.
  Why:      Tests document behavior; change them together.

Instance: story-sync src/ui/button
  Status:   skipped (severity: error)
  Source:   src/ui/button.component.ts
  Related:  src/ui/button.stories.ts (missing)
  SkipIf:   missing: skipped (related is missing)
  Reason:   related is missing

Set aside: go-test internal/orders/refund_handler_test.go has the shape of {dir}/{name}_test.go, so it is not a source
Without instances: changelog
Input: git (removal information: yes)
```

The headline is the `check` headline, shown for orientation; the exit is 0.
`ChangeType:` (`added: matched (source added)`) comes before `SkipIf:` when the
rule has one.

### `--dry-run-resolve --format json`

The preview runs matching, binding and resolution (rules 9 to 11 included) and
evaluates nothing. It lists every rule, zeros included.

```json
{
  "inputMode": "git",
  "removalInfo": true,
  "changedCount": 3,
  "changedFiles": ["internal/orders/order_handler.go", "internal/orders/refund_handler_test.go", "src/ui/button.component.ts"],
  "removedFiles": ["internal/orders/order_handler_test.go"],
  "droppedFiles": [],
  "matchedInstances": 2,
  "rules": [
    {"ruleId": "changelog", "matchedInstances": 0, "setAside": [], "instances": []},
    {"ruleId": "go-test", "matchedInstances": 1, "setAside": ["internal/orders/refund_handler_test.go"], "instances": [
      {"instanceName": "internal/orders/order_handler", "sources": ["internal/orders/order_handler.go"], "related": "internal/orders/order_handler_test.go", "relatedState": "removed"}
    ]},
    {"ruleId": "story-sync", "matchedInstances": 1, "setAside": [], "instances": [
      {"instanceName": "src/ui/button", "sources": ["src/ui/button.component.ts"], "related": "src/ui/button.stories.ts", "relatedState": "missing"}
    ]}
  ]
}
```

`changedFiles` is how a user debugs a stream: the touched paths as read, after
repair (added, modified, rename destinations, or every plain line).
`removedFiles` are the `D` paths and rename sources (always empty for plain
input). `droppedFiles` are plain-input sources dropped because they are not on
disk ([`02-semantics.md`](02-semantics.md) §6, fact 3). `changedCount` is the
length of `changedFiles`.

### `--dry-run-resolve --format text`

```text
Input: git (removal information: yes)
Changed: 3; removed: 1; dropped: 0
changelog: 0
go-test: 1
  internal/orders/order_handler: internal/orders/order_handler.go -> internal/orders/order_handler_test.go (removed)
  set aside: internal/orders/refund_handler_test.go
story-sync: 1
  src/ui/button: src/ui/button.component.ts -> src/ui/button.stories.ts (missing)
```

An instance with several sources lists them separated by `, `. `--verbose` adds
the `changedFiles`, `removedFiles` and `droppedFiles` lists.

### SARIF

Failures only. Every rule in the policy appears in `tool.driver.rules`, sorted.

```json
{
  "version": "2.1.0",
  "$schema": "https://json.schemastore.org/sarif-2.1.0.json",
  "runs": [{
    "tool": {"driver": {"name": "kyn", "informationUri": "https://github.com/dills122/kyn", "rules": [
      {"id": "changelog", "shortDescription": {"text": "changelog"}, "defaultConfiguration": {"level": "error"}},
      {"id": "go-test", "shortDescription": {"text": "Go file changed but its test did not."}, "fullDescription": {"text": "Tests document behavior; change them together."}, "defaultConfiguration": {"level": "error"}},
      {"id": "story-sync", "shortDescription": {"text": "story-sync"}, "defaultConfiguration": {"level": "error"}}
    ]}},
    "results": [{
      "ruleId": "go-test",
      "level": "error",
      "message": {"text": "Go file changed but its test did not. (instance: internal/orders/order_handler, removed by this change)"},
      "locations": [{"physicalLocation": {"artifactLocation": {"uri": "internal/orders/order_handler.go"}}, "message": {"text": "source"}}],
      "relatedLocations": [{"physicalLocation": {"artifactLocation": {"uri": "internal/orders/order_handler_test.go"}}, "message": {"text": "related file (removed)"}}],
      "properties": {"instanceName": "internal/orders/order_handler", "reason": "removed", "relatedState": "removed", "related": "internal/orders/order_handler_test.go", "sources": ["internal/orders/order_handler.go"], "severity": "error"}
    }]
  }]
}
```

`shortDescription` is the authored message, else the rule ID; `fullDescription`
is `why` and is absent without one. Level: `error` → `error`, `warn` →
`warning`, `info` → `note`. `locations` holds the first source (sorted);
a related-less rule never fails, so every failure result has a related location
(the synthetic empty-run diagnostic below has none).

### RDJSON

```json
{
  "source": {"name": "kyn"},
  "diagnostics": [{
    "message": "Go file changed but its test did not. (instance: internal/orders/order_handler, removed by this change)",
    "location": {"path": "internal/orders/order_handler.go", "range": {"start": {"line": 1, "column": 1}}},
    "severity": "ERROR",
    "source": {"name": "kyn"},
    "code": {"value": "go-test"},
    "originalOutput": "internal/orders/order_handler.go:1:1: [go-test] Go file changed but its test did not.",
    "relatedLocations": [{"message": "related file (removed)", "location": {"path": "internal/orders/order_handler_test.go", "range": {"start": {"line": 1, "column": 1}}}}]
  }]
}
```

Severity: `ERROR`, `WARNING`, `INFO`.

### Checkstyle

```xml
<?xml version="1.0" encoding="UTF-8"?>
<checkstyle version="10.0">
  <file name="internal/orders/order_handler.go">
    <error line="1" column="1" severity="error" message="Go file changed but its test did not. (instance: internal/orders/order_handler, removed by this change) Related: internal/orders/order_handler_test.go" source="kyn.go-test"></error>
  </file>
</checkstyle>
```

Severity: `error`, `warning`, `info`. Files are sorted by name, errors within a
file by rule ID, then instance name.

### The empty-run diagnostic

With `--fail-on-empty` and no instance, SARIF, RDJSON and Checkstyle carry one
synthetic diagnostic, rule `kyn/fail-on-empty`, level/severity error, message
`no rule produced an instance`, as v2 does, so a failing exit is never without a
diagnostic. It has no source, so: SARIF has no `locations`; RDJSON has no
`location`; Checkstyle puts it under `<file name="kyn.config.yaml">`, using the
config path relative to `--cwd` (its base name when the config is outside
`--cwd`), never an absolute path.

The shapes are exact. The SARIF result has only `ruleId`, `level` and `message`
(no `locations`, `relatedLocations` or `properties`). The RDJSON diagnostic has
only `message`, `severity`, `source` and `code` (no `location`, `range` or
`originalOutput`). The Checkstyle `<error>` has only `severity`, `message` and
`source` (no `line` or `column`), and its `source` is `kyn.kyn/fail-on-empty`,
the `kyn.<ruleId>` form of every Checkstyle error.

## 9. Resolve preview

`--dry-run-resolve` runs matching, binding and resolution (rules 9 to 11
included) and stops before evaluation. Exit codes: 0 when it resolved; 2 for a
config error, a resolve-time error or bad supplied input; 3 for a git or runtime
error (a bad ref, a path missing from the tree, a non-clean matched source in
git mode); 1 with `--fail-on-empty` when no rule produced an instance. It prints one line per rule with its instance count, so a misspelled
rule shows as `go-tset: 0` even when another rule matched, and lists each
rule's set-aside paths. This is what the recipe in
[`04-grammar.md`](04-grammar.md) relies on.

`explain` names the rule and template that set a path aside, as in §8:
`go-test internal/orders/refund_handler_test.go has the shape of
{dir}/{name}_test.go, so it is not a source`.
