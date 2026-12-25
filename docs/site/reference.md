# CLI and Exit-Code Reference

## Commands

| Command | Purpose |
| --- | --- |
| `kyn check` | Evaluate the rules and return an exit code for CI |
| `kyn explain` | Show why each rule passed, failed or was skipped |
| `kyn init` | Write a [starter config](presets.md) |
| `kyn completion <shell>` | Print a completion script for `bash`, `fish`, `powershell` or `zsh` |
| `kyn version`, `kyn --version` | Print the version |

`kyn <command> --help` lists the flags of a command.
`kyn completion <shell> --help` explains how to install the script.

## Exit codes

| Code | Meaning | What to do |
| --- | --- | --- |
| 0 | No failure at or above `--fail-on` | Continue |
| 1 | A rule failed at or above `--fail-on`, or nothing matched under `--fail-on-empty` | Update the related file, or review the rule |
| 2 | The command line, the config or the supplied paths are wrong | Fix the command, YAML or list |
| 3 | Git or the file system failed, or the checkout does not match the change | Fix the checkout or the ref |

Only `kyn check` returns 1. `kyn explain` returns 0 even when a rule failed. The
codes are stable, so CI can tell a policy failure from a broken setup.

## Input modes

A run uses at most one of these. [Change set](concepts.md#change-set) compares
what they know.

### Git refs

The form to use in CI:

```bash
kyn check --base origin/main --head HEAD
```

Kyn compares the head with its merge base, like `git diff origin/main...HEAD`.
The head must be the checked-out commit, and the clone needs the base branch and
enough history to find the merge base.

With no input flag, inside a git repository, Kyn uses `origin/main` and `HEAD`.
The environment variables `KYN_BASE_REF` and `KYN_HEAD_REF` replace those
defaults; they do not affect `--base` and `--head`. `--strict-input-mode` turns
the automatic mode off, so a run without an input flag is an error.

### Status lines

For setups where git and Kyn cannot run together, such as a container without
git:

```bash
set -eo pipefail
git -c core.quotePath=false diff --relative --name-status -M origin/main...HEAD |
  kyn check --stdin --name-status
```

- A name that contains `"` needs git mode. Git quotes it here, and Kyn rejects a
  quoted name.
- The job needs the base with its history: `fetch-depth: 0` in
  `actions/checkout`. Without it `git diff` fails, and `pipefail` turns that into
  a failed step.

Git and Kyn must see the same checkout. `--files-from <file>` reads the same
lines from a file, and `--files-from -` is the same as `--stdin`.

Each line is a status and one path, or two for a rename, separated by TABs:

| Status | Meaning |
| --- | --- |
| `A` | Added |
| `M`, `T` | Modified |
| `D` | Removed |
| `R` and a score from 0 to 100, as in `R100` | Renamed: the old path, then the new one |

Any other status is an error.

### Plain paths

For a quick local try. A plain list
[has no deletion protection](concepts.md#what-a-plain-path-list-loses), so do not
enforce with it.

```bash
kyn check --files src/a.go,src/b.go
kyn check --files-from changed-files.txt
```

`--files` is split at commas. A path that contains a comma needs `--files-from`,
which reads one path per line.

## Flags

### `kyn check` and `kyn explain`

| Flag | Default | Effect |
| --- | --- | --- |
| `--base`, `--head` | None | The two git refs. Both are needed |
| `--stdin` | Off | Read paths from standard input |
| `--files-from` | None | Read paths from a file; `-` is standard input |
| `--name-status` | Off | The lines of `--stdin` or `--files-from` are status lines |
| `-f`, `--files` | None | Comma-separated paths |
| `--strict-input-mode` | Off | Require an input flag |
| `-c`, `--config` | [Searched](config.md#where-kyn-looks-for-the-config) | The config file, relative to `--cwd` |
| `--cwd` | `.` | The directory that all paths are relative to |
| `-o`, `--format` | `text` | For `check`: `text`, `json`, `sarif`, `rdjson` or `checkstyle`. For `explain`: `text` or `json` |
| `--fail-on` | `error` | `error` or `warn`: the lowest severity that blocks. For `explain`, it changes only the headline |
| `--verbose` | Off | Print one line of diagnostics to standard error. With `--dry-run-resolve`, also list the paths Kyn read |
| `-h`, `--help` | | Show the help |

### Only `kyn check`

| Flag | Default | Effect |
| --- | --- | --- |
| `--fail-on-empty` | Off | Exit 1 if no rule produced an instance. Skipped instances count as produced |
| `--show-passes` | Off | List passed, informational and skipped results in the text report |
| `--summary-only` | Off | Leave out the individual results. `text` and `json` only |
| `--dry-run-resolve` | Off | Show what the rules resolve to and evaluate nothing. `text` and `json` only, and not with `--summary-only` |

### `kyn init`

| Flag | Default | Effect |
| --- | --- | --- |
| `--preset` | `web-ui` | `web-ui`, `api`, `proto` or `iac` |
| `-c`, `--config` | `kyn.config.yaml` | Where to write the file |
| `--cwd` | `.` | The directory that `--config` is relative to |
| `--force` | Off | Replace what is already at that path |

### Values that are errors

Kyn does not guess what a doubtful command line meant. These exit 2:

- Any flag of `check`, `explain` or `init` given twice. A script that adds a second `--fail-on`
  cannot relax the first.
- More than one input mode, or `--name-status` without `--stdin` or
  `--files-from`.
- An empty value for `--base`, `--head`, `--files-from`, `--cwd` or `-c`. This
  usually means that a variable in the script was not set.

`--files ""` is different: it is an empty change set, and the run passes with
nothing matched unless you add `--fail-on-empty`.

<!-- kyn-run: project=go-api exit=2 -->
```bash
kyn check --fail-on warn --fail-on error 2>&1
```

```text
invalid options: --fail-on may be given only once
```

## Reports

The report goes to standard output. Errors and `--verbose` diagnostics go to
standard error, so redirected reports stay parseable.

The examples below use this config and change:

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

- `internal/orders/order_handler.go` is modified, and its test is deleted.
- `internal/orders/refund_handler_test.go` is modified.
- `src/ui/button.component.ts` is modified, and it never had a story.

### Headline

| Headline | Exit code | When |
| --- | --- | --- |
| `FAIL` | 1 | A rule failed at or above `--fail-on` |
| `FAIL (nothing matched: --fail-on-empty)` | 1 | No rule produced an instance |
| `NON-BLOCKING` | 0 | Rules failed, all below `--fail-on` |
| `PASS` | 0 | Nothing failed |
| `PASS (nothing evaluated: N skipped)` | 0 | Every instance was skipped |
| `PASS (nothing matched)` | 0 | No rule produced an instance |

The JSON `headline` is only the word: `FAIL`, `NON-BLOCKING` or `PASS`.

### Text

<!-- kyn-run: files="internal/orders/order_handler.go internal/orders/refund_handler_test.go src/ui/button.component.ts" exit=1 -->
```bash
printf '%s\t%s\n' \
  M internal/orders/order_handler.go \
  D internal/orders/order_handler_test.go \
  M internal/orders/refund_handler_test.go \
  M src/ui/button.component.ts |
  kyn check --stdin --name-status
```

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
Input: name-status (removal information: yes)
```

| Line | Shows |
| --- | --- |
| `Instance:` | The rule ID and the instance name |
| `Status:` | `pass`, `fail`, `info` or `skipped`, then the rule's severity, as `(severity: error)` |
| `Source:` | The changed files that the rule matched |
| `Related:` | The related path and its [state](concepts.md#state) |
| `Expected:` | The rule's `expect`, on a failure |
| `Reason:` | What went wrong, or why the rule was skipped |
| `Message:` | The rule's `message`, or a generated one |
| `Flags:` | The flags the rule raised. At the end of the report, those of all rules |
| `Instances:` | Counts of instances, not of rules: one rule can have several. Skipped instances are not evaluated |
| `Set aside:` | Paths that are [not a source](config.md#related-shaped-paths) of a rule because they have the shape of its related file |
| `Without instances:` | Rules that matched nothing |
| `Input:` | The input mode, and whether it carries deletions |

### JSON

The same run with `--format json`:

<!-- kyn-run: files="internal/orders/order_handler.go internal/orders/refund_handler_test.go src/ui/button.component.ts" exit=1 -->
```bash
printf '%s\t%s\n' \
  M internal/orders/order_handler.go \
  D internal/orders/order_handler_test.go \
  M internal/orders/refund_handler_test.go \
  M src/ui/button.component.ts |
  kyn check --stdin --name-status --format json
```

```json
{
  "ok": false,
  "headline": "FAIL",
  "inputMode": "name-status",
  "removalInfo": true,
  "summary": {
    "evaluated": 1,
    "passed": 0,
    "failed": 1,
    "info": 0,
    "skipped": 1,
    "errors": 1,
    "warnings": 0,
    "empty": false
  },
  "flags": [],
  "rulesWithoutInstances": [
    "changelog"
  ],
  "setAside": [
    {
      "ruleId": "go-test",
      "path": "internal/orders/refund_handler_test.go"
    }
  ],
  "results": [
    {
      "ruleId": "go-test",
      "instanceName": "internal/orders/order_handler",
      "status": "fail",
      "severity": "error",
      "message": "Go file changed but its test did not.",
      "reason": "removed",
      "sources": [
        "internal/orders/order_handler.go"
      ],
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
      "sources": [
        "src/ui/button.component.ts"
      ],
      "related": "src/ui/button.stories.ts",
      "relatedState": "missing",
      "touched": false,
      "flags": []
    }
  ]
}
```

| Field | Value |
| --- | --- |
| `ok` | `true` exactly when the exit code is 0 |
| `headline` | `PASS`, `NON-BLOCKING` or `FAIL` |
| `inputMode` | `git`, `name-status` or `paths` |
| `removalInfo` | `false` for `paths` |
| `summary` | `evaluated` is `passed` + `failed` + `info`. `errors` and `warnings` count failed results by severity. `empty` is `true` when no rule produced an instance |
| `flags` | The flags of every rule that applied |
| `rulesWithoutInstances` | Rule IDs |
| `setAside` | Objects with `ruleId` and `path` |
| `results` | One object per instance, skipped ones included. Left out with `--summary-only` |

Each result has `ruleId`, `instanceName`, `status`, `severity`, `sources` and
`flags`, and these when they apply:

| Field | Present |
| --- | --- |
| `message` | On `fail`, and on `info` when the rule has one |
| `reason` | On `fail`: `removed`, `missing`, `not_touched`, `touched` or `exists`. On `skipped`: `related_missing`, `related_exists`, `related_absent` or `change_type` |
| `related`, `relatedState`, `touched` | When the rule has a `related` path |

### SARIF, RDJSON and Checkstyle

These carry failures only, not skipped results or the lists above.

| | `sarif` | `rdjson` | `checkstyle` |
| --- | --- | --- | --- |
| Reader | GitHub code scanning | reviewdog | Checkstyle readers |
| Location | First source | First source | First source |
| Related file | `relatedLocations` and `properties.related` | `relatedLocations` | At the end of the message |
| Instance and reason | In the message and in `properties` | In the message | In the message |
| Severity `error`, `warn`, `info` | `error`, `warning`, `note` | `ERROR`, `WARNING`, `INFO` | `error`, `warning`, `info` |
| Rule | `ruleId`, with `why` as `fullDescription` | `code.value` | `source`, as `kyn.<rule ID>` |

SARIF result `properties` are `instanceName`, `reason`, `relatedState`, `related`,
`sources` and `severity`. When `--fail-on-empty` fails a run, each format carries
one diagnostic of the rule `kyn/fail-on-empty`.

### Explain

`kyn explain` lists every result, with a line for each field that decided it:

<!-- kyn-run: files="internal/orders/order_handler.go internal/orders/refund_handler_test.go src/ui/button.component.ts" -->
```bash
printf '%s\t%s\n' \
  M internal/orders/order_handler.go \
  D internal/orders/order_handler_test.go \
  M internal/orders/refund_handler_test.go \
  M src/ui/button.component.ts |
  kyn explain --stdin --name-status
```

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
Input: name-status (removal information: yes)
```

A rule with `changeType` also has a `ChangeType:` line.

In JSON, the top level is `inputMode`, `removalInfo`, `rulesWithoutInstances`,
`setAside` (with the `template` of each path) and `results`. Each result is the
`check` result plus `why`, when the rule has one, and `trace`. `trace` has
`changeType` and `skipIf` when the rule has them, and `expect`, a list with one
entry per value that is empty for a skipped result.

### Preview

`--dry-run-resolve` shows what each rule selects, with a count for every rule:

<!-- kyn-run: files="internal/orders/order_handler.go internal/orders/refund_handler_test.go src/ui/button.component.ts" -->
```bash
printf '%s\t%s\n' \
  M internal/orders/order_handler.go \
  D internal/orders/order_handler_test.go \
  M internal/orders/refund_handler_test.go \
  M src/ui/button.component.ts |
  kyn check --stdin --name-status --dry-run-resolve
```

```text
Input: name-status (removal information: yes)
Changed: 3; removed: 1; dropped: 0
changelog: 0
go-test: 1
  internal/orders/order_handler: internal/orders/order_handler.go -> internal/orders/order_handler_test.go (removed)
  set aside: internal/orders/refund_handler_test.go
story-sync: 1
  src/ui/button: src/ui/button.component.ts -> src/ui/button.stories.ts (missing)
```

Its exit codes are those of `kyn check`, except that a rule cannot fail: 1 occurs
only with `--fail-on-empty`.

In JSON, the top level is `inputMode`, `removalInfo`, `changedCount`,
`changedFiles`, `removedFiles`, `droppedFiles` (sources in a plain list that are
not on disk), `matchedInstances` and `rules`. Each rule has `ruleId`,
`matchedInstances`, `setAside` and `instances`, and each instance has
`instanceName`, `sources`, and `related` with `relatedState`.
