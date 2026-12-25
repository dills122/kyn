# Getting Started

This tutorial builds a small repository from nothing, adds one policy, and
makes it fail and pass. You need Kyn 0.2.0 or newer (an older `kyn init` writes
the old config format), Git 2.28 or newer with `user.name` and `user.email` set,
and a POSIX shell. This repository's tests run the tutorial and check every
output shown.

## 1. Install

Follow the [platform recommendation](install.md), then confirm the binary:

```bash
kyn --version
```

## 2. Create a repository

Start in an empty directory:

```bash
mkdir kyn-tutorial
cd kyn-tutorial
```

Add an API handler and its test:

<!-- kyn-run: session=tutorial -->
```bash
git init -b main
mkdir -p internal/orders
echo 'package orders' > internal/orders/order_handler.go
echo 'package orders' > internal/orders/order_handler_test.go
```

## 3. Generate a starter policy

<!-- kyn-run: session=tutorial -->
```bash
kyn init --preset api
```

This writes `kyn.config.yaml` and prints what to run next. Read it:

<!-- kyn-run: session=tutorial -->
```bash
cat kyn.config.yaml
```

```text
version: 3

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

Each rule says: when a file that `match` selects changes, the file named by
`related` must be part of the change too (`expect: touched`). In the first rule,
`{name}` captures whatever precedes `handler.go`, and `{dir}` is the handler's
directory. `skipIf: missing` is covered [below](#8-a-handler-with-no-test).

Commit everything, so there is a base to compare against:

<!-- kyn-run: session=tutorial -->
```bash
git add .
git commit -qm "Add order handler"
```

## 4. Preview what resolves

Before enforcing anything, ask what a change to the handler would look for:

<!-- kyn-run: session=tutorial -->
```bash
kyn check --dry-run-resolve --files internal/orders/order_handler.go
```

```text
Input: paths (no removal information)
Changed: 1; removed: 0; dropped: 0
handler-test: 1
  internal/orders/order_: internal/orders/order_handler.go -> internal/orders/order_handler_test.go (exists)
handler-test-bare: 0
service-test: 0
service-test-bare: 0
```

The first rule found one instance, a group of changed sources that share one
related file. It is named `internal/orders/order_` after what the rule
captured. Its related file is `order_handler_test.go`, which exists. The other
rules matched nothing.

`--files` names the changed files by hand. It is a quick way to try a rule, and
it gives no deletion protection: a plain list of paths cannot say that a file
was deleted. The steps below read the change from Git, which can.

## 5. Change only the handler

<!-- kyn-run: session=tutorial -->
```bash
git switch -q -c change-handler
echo '// Support refunds.' >> internal/orders/order_handler.go
git commit -qam "Change the handler"
```

Compare the branch with `main`. The command exits 1:

<!-- kyn-run: session=tutorial exit=1 -->
```bash
kyn check --base main --head HEAD
```

```text
FAIL
Instance: handler-test internal/orders/order_
  Status:   fail (severity: error)
  Source:   internal/orders/order_handler.go
  Related:  internal/orders/order_handler_test.go (exists)
  Expected: touched
  Reason:   not touched
  Message:  handler-test: internal/orders/order_handler_test.go was not touched

Instances: 1 evaluated, 0 passed, 1 failed, 0 info; Skipped: 0
Without instances: handler-test-bare, service-test, service-test-bare
Input: git (removal information: yes)
```

The report names the source that triggered the rule, the related file, what
happened to it and what would satisfy the rule (`Expected:`).

## 6. Change the test too

<!-- kyn-run: session=tutorial -->
```bash
echo '// Cover refunds.' >> internal/orders/order_handler_test.go
git commit -qam "Cover the change"
```

<!-- kyn-run: session=tutorial -->
```bash
kyn check --base main --head HEAD --show-passes
```

```text
PASS
Instance: handler-test internal/orders/order_
  Status:   pass (severity: error)
  Source:   internal/orders/order_handler.go
  Related:  internal/orders/order_handler_test.go (exists)

Instances: 1 evaluated, 1 passed, 0 failed, 0 info; Skipped: 0
Without instances: handler-test-bare, service-test, service-test-bare
Input: git (removal information: yes)
```

Passing results are listed only with `--show-passes`.

## 7. Delete the test

Changing a handler and deleting its test does not get around the rule. On a new
branch, do both:

<!-- kyn-run: session=tutorial -->
```bash
git switch -q -c delete-test main
echo '// Support refunds.' >> internal/orders/order_handler.go
git rm -q internal/orders/order_handler_test.go
git commit -qam "Change the handler and delete its test"
```

<!-- kyn-run: session=tutorial exit=1 -->
```bash
kyn check --base main --head HEAD
```

```text
FAIL
Instance: handler-test internal/orders/order_
  Status:   fail (severity: error)
  Source:   internal/orders/order_handler.go
  Related:  internal/orders/order_handler_test.go (removed)
  Expected: touched
  Reason:   removed by this change
  Message:  handler-test: internal/orders/order_handler_test.go was removed by this change

Instances: 1 evaluated, 0 passed, 1 failed, 0 info; Skipped: 0
Without instances: handler-test-bare, service-test, service-test-bare
Input: git (removal information: yes)
```

The rule ran because the change also touches the handler. Deleting a file never
triggers a rule on its own: a change that only deletes the test passes, and
afterwards `skipIf: missing` skips that handler, as in step 8.

The same change given as a plain list passes, because the test now looks like
one that never existed:

<!-- kyn-run: session=tutorial -->
```bash
kyn check --files internal/orders/order_handler.go
```

```text
PASS (nothing evaluated: 1 skipped)
Instances: 0 evaluated, 0 passed, 0 failed, 0 info; Skipped: 1
Without instances: handler-test-bare, service-test, service-test-bare
Input: paths (no removal information)
```

Enforce with Git refs as above, or in CI with the status-line form described in
[CI adoption](ci.md).

## 8. A handler with no test

Now start over with the test already gone before the change begins, and make the
same handler change:

<!-- kyn-run: session=tutorial -->
```bash
git switch -q -c no-test main
git rm -q internal/orders/order_handler_test.go
git commit -qm "Start without a test"
git switch -q -c no-test-change
echo '// Support refunds.' >> internal/orders/order_handler.go
git commit -qam "Change the handler"
```

<!-- kyn-run: session=tutorial -->
```bash
kyn check --base no-test --head HEAD --show-passes
```

```text
PASS (nothing evaluated: 1 skipped)
Instance: handler-test internal/orders/order_
  Status:   skipped (severity: error)
  Source:   internal/orders/order_handler.go
  Related:  internal/orders/order_handler_test.go (missing)
  Reason:   related is missing

Instances: 0 evaluated, 0 passed, 0 failed, 0 info; Skipped: 1
Without instances: handler-test-bare, service-test, service-test-bare
Input: git (removal information: yes)
```

The command exits 0. The preset's rules carry `skipIf: missing`, so a handler
with no test is not failed for it. The skip is reported, not hidden: the
headline and the counts line both say so.

This differs from step 7. There the test was `removed` by the change under
review, and a removal is never skipped. Here it was `missing` before the change
started. To require a test for every handler, delete the `skipIf: missing` line
from both `handler-test` and `handler-test-bare`.

## 9. Ask why

`kyn explain` takes the same input as `check` and shows how each rule reached
its result, including the skipped ones. It is a diagnosis, not a gate: it exits
0 whatever the results are.

<!-- kyn-run: session=tutorial -->
```bash
kyn explain --base no-test --head HEAD
```

```text
PASS (nothing evaluated: 1 skipped)
Instance: handler-test internal/orders/order_
  Status:   skipped (severity: error)
  Source:   internal/orders/order_handler.go
  Related:  internal/orders/order_handler_test.go (missing)
  SkipIf:   missing: skipped (related is missing)
  Reason:   related is missing

Without instances: handler-test-bare, service-test, service-test-bare
Input: git (removal information: yes)
```

## Next steps

- Adapt the rules to your layout. [Rule patterns](recipes/patterns.md) has
  working examples, and [five traps](recipes/patterns.md#five-traps) worth
  reading before you edit a preset.
- [Configuration](config.md) describes each field.
- [CI adoption](ci.md) runs the same check on every pull request.
