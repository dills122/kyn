# Troubleshooting

Errors go to standard error, and the exit code says who has to act: `2` for a
command, config or input problem, `3` for git or the file system. A failed rule
is exit `1` and is explained in the report. See
[exit codes](reference.md#exit-codes).

Two commands answer most questions:

```bash
# Which rules select this file, and what does related resolve to?
kyn check --dry-run-resolve --files path/to/file

# Why did each rule pass, fail or get skipped?
kyn explain
```

## Config errors

### Unsupported config version

<!-- kyn-run: session=old-version exit=2 -->
```bash
printf 'version: %s\n' 2 > kyn.config.yaml
kyn check 2>&1
```

```text
invalid config: kyn.config.yaml:1:1: this kyn reads config version 3; the file says 2; run a kyn release that reads version 2
```

This Kyn reads config version 3 only, and nothing converts an older file.
[Upgrade to v0.2.0](upgrade.md) shows how to rewrite the config. Until you do, stay
on Kyn v0.1.3, the last release that reads the older format; the same page says how
to pin it in each channel. Its documentation is
[in the v0.1.3 tag](https://github.com/dills122/kyn/tree/v0.1.3/docs/site). Pin
the Kyn version in CI so that the binary and the config change together.

### Overlapping globs

Two globs of one rule match the same path and capture different text:

<!-- kyn-run: session=overlap exit=2 -->
```bash
cat > kyn.config.yaml <<'YAML'
version: 3
rules:
  go-test:
    match: ["internal/**/{name}_{handler,service}.go", "internal/**/{name}.go"]
    related: "{dir}/{name}_test.go"
    expect: touched
YAML
mkdir internal
touch internal/order_handler.go
kyn check --files internal/order_handler.go 2>&1
```

```text
invalid config: kyn.config.yaml:4:5: rule "go-test": match: "internal/order_handler.go" matches two match globs with different bindings: "internal/**/{name}_{handler,service}.go" binds name=order, "internal/**/{name}.go" binds name=order_handler; make the globs not overlap
```

The config loads, and the error appears the first time such a file changes. Make
the globs not overlap, or split them into two rules. To test every tracked file
now, see [Check a config](config.md#check-a-config).

### No config file

<!-- kyn-run: session=no-config exit=2 -->
```bash
kyn check 2>&1
```

```text
invalid config: config file not found (searched: kyn.config.yaml, kyn.config.yml, .kyn.yaml, .kyn.yml)
```

Run Kyn in the directory that holds the config, or pass `--cwd` or `-c`. Kyn does
not search parent directories.

## Git errors

The examples in this section share one small repository, with a commit on `main`
and another on `feature`. The dates are fixed so that the commit IDs are too:

<!-- kyn-run: session=git -->
```bash
export GIT_AUTHOR_DATE='2026-01-01T00:00:00Z' GIT_COMMITTER_DATE='2026-01-01T00:00:00Z'
git init -q -b main shop
cd shop
kyn init --preset api > /dev/null
mkdir internal
touch internal/order_handler.go internal/order_handler_test.go
git add .
git commit -q -m "Add the order handler"
git switch -q -c feature
echo 'package internal' > internal/order_handler.go
git commit -q -a -m "Change the order handler"
git switch -q main
```

### Head is not checked out

<!-- kyn-run: session=git exit=3 -->
```bash
cd shop
kyn check --base main --head feature 2>&1
```

```text
--head feature is fcc93a3 but the working tree is at cacc0dc; check out the head, or pass --head HEAD
```

Kyn reads related files from the working tree, so the tree has to be the commit
you are checking. Check it out, or pass `--head HEAD`. In GitHub Actions, a pull
request job checks out a merge commit, not the branch head: use `--head HEAD`
there.

### The base is missing: shallow clones

CI systems often fetch one commit and no other branch:

<!-- kyn-run: session=git exit=3 -->
```bash
git clone -q --depth 1 --branch feature "file://$PWD/shop" shallow
cd shallow
kyn check 2>&1
```

```text
cannot resolve --base origin/main: fatal: Needed a single revision
```

Fetch the base branch and its history. With `actions/checkout`, set
`fetch-depth: 0`. With another tool, run `git fetch --unshallow` and fetch the
base branch. If the base is there but the shared history is not, the message is
`git diff failed:` with git's `no merge base`; the fix is the same.

If your default branch is not `main`, pass `--base`, or set `KYN_BASE_REF`.

### Not a git repository

Without an input flag, Kyn needs a repository:

<!-- kyn-run: project=go-api exit=2 -->
```bash
kyn check 2>&1
```

```text
invalid options: auto input mode unavailable: no explicit mode provided and --cwd is not a git repository.
Choose one: --files | --files-from | --stdin | --base+--head.
Try: kyn check --stdin --name-status
```

### Git takes too long

A git command that runs longer than 30 seconds or prints more than 16 MiB stops
the run with exit 3. Produce the status lines yourself and
[pipe them in](reference.md#status-lines).

## Input errors

### A path is not in the working tree

<!-- kyn-run: project=go-api exit=2 -->
```bash
printf 'M\tinternal/order/order_handler.go\nA\tinternal/order/refund_handler.go\n' |
  kyn check --stdin --name-status 2>&1
```

```text
stdin:2: internal/order/refund_handler.go is added in the input but is not in the working tree; check out head
```

The status lines and the working tree come from different commits. Run
`git diff` and Kyn in the same checkout. In git mode, the same problem is exit 3;
the usual cause there is a sparse checkout or a file you deleted without
committing.

If *none* of the paths exists, the message suggests that the list was produced
from another directory. Run git where `--cwd` points, with `--relative`.

### A line contains a TAB

Status lines without `--name-status`:

<!-- kyn-run: project=go-api exit=2 -->
```bash
printf 'M\tinternal/order/order_handler.go\n' | kyn check --stdin 2>&1
```

```text
stdin:1: line contains a TAB; pass --name-status to read git status lines
```

Add `--name-status`. Kyn never guesses the format, because reading the lines as
plain paths would lose the deletions.

### A line is not a status line

The reverse: `--name-status` with plain paths.

<!-- kyn-run: project=go-api exit=2 -->
```bash
echo internal/order/order_handler.go | kyn check --stdin --name-status 2>&1
```

```text
stdin:1: line is not a status line (expected A, M, D, T or R<score> and TAB-separated paths); remove --name-status to read plain paths
```

In CI, fix the command that produces the list so that it prints status lines.
Remove `--name-status` only for a local try:
[plain paths carry no deletions](concepts.md#what-a-plain-path-list-loses).

### A path is rejected

Paths are relative to `--cwd`, with `/` between directories. Kyn removes a
leading `./`, and on Windows it turns `\` into `/`. It does not correct anything
else:

<!-- kyn-run: project=go-api exit=2 -->
```bash
kyn check --files internal//order/order_handler.go 2>&1
```

```text
--files:1: internal//order/order_handler.go: it has an empty segment; did you mean "internal/order/order_handler.go"?
```

The same happens to absolute paths, `..`, blanks around a comma in `--files`, and
names that git printed in quotes. For names with quotes, backslashes, tabs or
newlines, use git mode.

## Unexpected results

### PASS (nothing matched)

No rule found a source in the change:

<!-- kyn-run: project=go-api -->
```bash
kyn check --files README.md
```

```text
PASS (nothing matched)
Instances: 0 evaluated, 0 passed, 0 failed, 0 info; Skipped: 0
Without instances: handler-tests-sync, service-tests-sync
Input: paths (no removal information)
```

That is normal for a change that no rule covers. If you expected a match:

- Compare the path with the rule's `match`. Globs are case-sensitive and start at
  `--cwd`.
- Look for a `Set aside:` line. The file may have the
  [shape of the related file](#a-source-was-set-aside).
- Run with `--dry-run-resolve --verbose`. It lists the paths Kyn read, and the
  ones it dropped because they are not on disk.
- In git mode, commit first. Uncommitted edits are not part of the change.

To make an empty run fail, add `--fail-on-empty`. It looks at all rules together,
so it does not notice one misspelled rule while another matches.

### PASS (nothing evaluated)

Rules matched, but every instance was skipped. Add `--show-passes` to see why:

<!-- kyn-run: project=go-api -->
```bash
rm internal/order/order_handler_test.go
kyn check --files internal/order/order_handler.go --show-passes
```

```text
PASS (nothing evaluated: 1 skipped)
Instance: handler-tests-sync internal/order/order
  Status:   skipped (severity: error)
  Source:   internal/order/order_handler.go
  Related:  internal/order/order_handler_test.go (missing)
  Reason:   related is missing

Instances: 0 evaluated, 0 passed, 0 failed, 0 info; Skipped: 1
Without instances: service-tests-sync
Input: paths (no removal information)
```

`related is missing` means that no file exists at that path and that Kyn has no
record of a deletion. Check the naming in `related`. If the file was deleted by
this change, as here, use git mode or `--name-status`, and the rule fails.

### A source was set aside

A path that has the shape of the rule's own `related` template is not a source.
That is right for `OrderTest.kt`, and wrong for a production class that happens
to be called `ABTest.kt`:

```yaml
version: 3

rules:
  kotlin-test:
    match: "src/**/{name}.kt"
    related: "{dir}/{name}Test.kt"
    expect: touched
```

<!-- kyn-run: files="src/exp/ABTest.kt" -->
```bash
kyn explain --files src/exp/ABTest.kt
```

```text
PASS (nothing matched)
Set aside: kotlin-test src/exp/ABTest.kt has the shape of {dir}/{name}Test.kt, so it is not a source
Without instances: kotlin-test
Input: paths (no removal information)
```

Add a rule for the one file. Its `related` has no variable, so nothing else has
its shape:

```yaml
version: 3

rules:
  kotlin-test:
    match: "src/**/{name}.kt"
    related: "{dir}/{name}Test.kt"
    expect: touched
  ab-test:
    match: "src/exp/ABTest.kt"
    related: "src/exp/ABTestTest.kt"
    expect: touched
```

<!-- kyn-run: files="src/exp/ABTest.kt src/exp/ABTestTest.kt" exit=1 -->
```bash
kyn check --files src/exp/ABTest.kt
```

```text
FAIL
Instance: ab-test (all)
  Status:   fail (severity: error)
  Source:   src/exp/ABTest.kt
  Related:  src/exp/ABTestTest.kt (exists)
  Expected: touched
  Reason:   not touched
  Message:  ab-test: src/exp/ABTestTest.kt was not touched

Instances: 1 evaluated, 0 passed, 1 failed, 0 info; Skipped: 0
Set aside: kotlin-test src/exp/ABTest.kt
Without instances: kotlin-test
Input: paths (no removal information)
```

If there are many such files, set `excludeRelated: false` on the rule and list the
real tests in `exclude`. Every test you miss becomes a source and needs a test of
its own.

### A rule failed, but the exit code is 0

The headline is `NON-BLOCKING`: the failed rules have `severity: warn` or `info`,
which is below the default `--fail-on error`. Run with `--fail-on warn` to block
on warnings.

`kyn explain` also exits 0 when a rule fails. It is a diagnosis, not a gate. Use
`kyn check` in CI.

### It passes locally and fails in CI

`--files` carries no deletions and calls every file `modified`. Commit, then run
the same thing as CI:

```bash
kyn check --base origin/main --head HEAD
```

## Report problems

### A tool rejects the report

Pick the format the tool reads: `sarif` for GitHub code scanning, `rdjson` for
reviewdog, `checkstyle` for Checkstyle readers, `json` for your own scripts. Only
`kyn check` writes the first three.

The report goes to standard output and `--verbose` diagnostics go to standard
error. Keep them apart:

```bash
kyn check --format json --verbose > kyn.json 2> kyn-debug.log
```
