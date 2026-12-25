# Rule Patterns

Working rules for common layouts, then the mistakes that are easy to make when
adapting one. To try an example, use a new, empty directory: save the config
there as `kyn.config.yaml`, create the files listed (they can be empty) and run
the command. This repository's tests do the same and check every output.

Most commands use `--files`, a quick way to try a rule by hand. A plain list of
paths carries no removal information, so it gives no deletion protection. In CI,
use Git refs or the status-line form in [CI adoption](../ci.md).

## What a rule cannot express

A rule names exactly one related path per source. These are not expressible:

- "a schema change needs any new migration"
- "a source change needs any changeset", such as some `.changeset/*.md` file
- following a renamed source to the related file of its old name
  (see [the last trap](#5-a-renamed-source-follows-its-new-name))
- deletion-triggered rules, such as "delete the handler, delete its test": a
  deleted source never creates an instance

## Patterns

### Mirrored source and test trees

`{**name}` captures any number of directories, including none, so one rule
covers a tree that mirrors another.

```yaml
version: 3

rules:
  java-test:
    match: "src/main/java/{**pkg}/{name}.java"
    related: "src/test/java/{pkg}/{name}Test.java"
    expect: touched
    skipIf: missing
```

Files present: `src/main/java/com/acme/Invoice.java`,
`src/test/java/com/acme/InvoiceTest.java`, `src/main/java/App.java`,
`src/test/java/AppTest.java`.

<!-- kyn-run: files="src/main/java/com/acme/Invoice.java src/test/java/com/acme/InvoiceTest.java src/main/java/App.java src/test/java/AppTest.java" exit=1 -->
```bash
kyn check --files src/main/java/com/acme/Invoice.java,src/main/java/App.java
```

```text
FAIL
Instance: java-test App
  Status:   fail (severity: error)
  Source:   src/main/java/App.java
  Related:  src/test/java/AppTest.java (exists)
  Expected: touched
  Reason:   not touched
  Message:  java-test: src/test/java/AppTest.java was not touched

Instance: java-test com/acme/Invoice
  Status:   fail (severity: error)
  Source:   src/main/java/com/acme/Invoice.java
  Related:  src/test/java/com/acme/InvoiceTest.java (exists)
  Expected: touched
  Reason:   not touched
  Message:  java-test: src/test/java/com/acme/InvoiceTest.java was not touched

Instances: 2 evaluated, 0 passed, 2 failed, 0 info; Skipped: 0
Input: paths (no removal information)
```

### Exclusions

`exclude` removes paths from `match`. Excluded paths are not listed in the
report.

```yaml
version: 3

rules:
  go-test:
    match: "internal/**/{name}.go"
    exclude:
      - "internal/**/mocks/**"
      - "internal/**/zz_*.go"
    related: "{dir}/{name}_test.go"
    expect: touched
```

Files present: `internal/store/store.go`, `internal/store/store_test.go`,
`internal/store/mocks/store_mock.go`, `internal/store/zz_generated.go`.

<!-- kyn-run: files="internal/store/store.go internal/store/store_test.go internal/store/mocks/store_mock.go internal/store/zz_generated.go" exit=1 -->
```bash
kyn check --files internal/store/store.go,internal/store/mocks/store_mock.go,internal/store/zz_generated.go
```

```text
FAIL
Instance: go-test internal/store/store
  Status:   fail (severity: error)
  Source:   internal/store/store.go
  Related:  internal/store/store_test.go (exists)
  Expected: touched
  Reason:   not touched
  Message:  go-test: internal/store/store_test.go was not touched

Instances: 1 evaluated, 0 passed, 1 failed, 0 info; Skipped: 0
Input: paths (no removal information)
```

The test files themselves need no `exclude`: a path with the shape of `related`
is never a source of its own rule.

### A reverse rule

To check that every changed test still has its source, turn the rule around and
set `excludeRelated: false`. Without that line Kyn rejects the rule when it
loads, because every path its `match` selects has the shape of its `related`.

```yaml
version: 3

rules:
  test-has-source:
    match: "**/{name}_test.go"
    related: "{dir}/{name}.go"
    expect: exists
    excludeRelated: false
```

Files present: `src/a_test.go`.

<!-- kyn-run: files="src/a_test.go" exit=1 -->
```bash
kyn check --files src/a_test.go
```

```text
FAIL
Instance: test-has-source src/a
  Status:   fail (severity: error)
  Source:   src/a_test.go
  Related:  src/a.go (missing)
  Expected: exists
  Reason:   does not exist
  Message:  test-has-source: src/a.go does not exist

Instances: 1 evaluated, 0 passed, 1 failed, 0 info; Skipped: 0
Input: paths (no removal information)
```

### A presence-only flag

`expect: none` never fails. It adds `flags` to the report for a later step to
read. `skipIf: absent` limits the flag to components that have the sidecar file.

```yaml
version: 3

rules:
  design-review:
    match: "src/**/{name}.component.{ts,html}"
    related: "{dir}/figma.{name}.json"
    expect: none
    skipIf: absent
    flags: [designReviewRequired]
    message: "A component with a Figma sidecar changed."
```

Files present: `src/ui/button.component.ts`, `src/ui/figma.button.json`,
`src/ui/card.component.ts`.

<!-- kyn-run: files="src/ui/button.component.ts src/ui/figma.button.json src/ui/card.component.ts" -->
```bash
kyn check --files src/ui/button.component.ts,src/ui/card.component.ts --show-passes
```

```text
PASS
Instance: design-review src/ui/button
  Status:   info (severity: info)
  Source:   src/ui/button.component.ts
  Related:  src/ui/figma.button.json (exists)
  Message:  A component with a Figma sidecar changed.
  Flags:    designReviewRequired

Instance: design-review src/ui/card
  Status:   skipped (severity: info)
  Source:   src/ui/card.component.ts
  Related:  src/ui/figma.card.json (missing)
  Reason:   related is absent

Instances: 1 evaluated, 0 passed, 0 failed, 1 info; Skipped: 1
Flags: designReviewRequired
Input: paths (no removal information)
```

### One failure for a shared changelog

An instance is keyed on the variables `related` uses. A fixed path uses none, so
any number of changed sources produce one result.

```yaml
version: 3

rules:
  changelog:
    match: "src/**"
    related: "CHANGELOG.md"
    expect: touched
    message: "Source changed; add a CHANGELOG.md entry."
```

Files present: `src/api.ts`, `src/cli.ts`, `src/store/db.ts`, `CHANGELOG.md`.

<!-- kyn-run: files="src/api.ts src/cli.ts src/store/db.ts CHANGELOG.md" exit=1 -->
```bash
kyn check --files src/api.ts,src/cli.ts,src/store/db.ts
```

```text
FAIL
Instance: changelog (all)
  Status:   fail (severity: error)
  Source:   src/api.ts
            src/cli.ts
            src/store/db.ts
  Related:  CHANGELOG.md (exists)
  Expected: touched
  Reason:   not touched
  Message:  Source changed; add a CHANGELOG.md entry.

Instances: 1 evaluated, 0 passed, 1 failed, 0 info; Skipped: 0
Input: paths (no removal information)
```

For one changelog per package, use `match: "packages/{pkg}/**"` with
`related: "packages/{pkg}/CHANGELOG.md"`.

## When the related file has no reason to change

Sometimes a change rightly leaves the related file as it was. An edit to a
`.proto` message can leave the generated `_grpc.pb.go`, which holds the service
code, byte for byte the same. Such a file cannot be part of the change, so
`expect: touched` cannot be satisfied.

Kyn has no per-change waiver: no flag, comment or commit message skips a rule for
one change. Decide in the config instead. Either give the rule `severity: warn`,
or block only on a new or renamed source with `changeType: [added, renamed]` and
warn on an edit:

```yaml
version: 3

rules:
  # A new or renamed proto must bring its gRPC file.
  grpc-new:
    match: "proto/**/{name}.proto"
    related: "gen/{dir}/{name}_grpc.pb.go"
    expect: touched
    changeType: [added, renamed]
  # An edited proto may leave it unchanged.
  grpc-edited:
    match: "proto/**/{name}.proto"
    related: "gen/{dir}/{name}_grpc.pb.go"
    expect: touched
    changeType: modified
    skipIf: missing
    severity: warn
    message: "Proto changed; check that its gRPC file is current."
```

<!-- kyn-run: files="proto/billing/invoice.proto gen/proto/billing/invoice_grpc.pb.go" -->
```bash
printf 'M\tproto/billing/invoice.proto\n' | kyn check --stdin --name-status
```

```text
NON-BLOCKING
Instance: grpc-edited proto/billing/invoice
  Status:   fail (severity: warn)
  Source:   proto/billing/invoice.proto
  Related:  gen/proto/billing/invoice_grpc.pb.go (exists)
  Expected: touched
  Reason:   not touched
  Message:  Proto changed; check that its gRPC file is current.

Instances: 1 evaluated, 0 passed, 1 failed, 0 info; Skipped: 1
Input: name-status (removal information: yes)
```

`grpc-new` has no `skipIf`, so a new proto with no generated file fails. That
includes a new proto that defines no service: Kyn reads paths, not file
contents, so list it in that rule's `exclude`. `changeType` needs
[Git or `--name-status` input](../concepts.md#change-set); a plain `--files` list
counts every path as `modified`.

## Five traps

### 1. A mirrored tree written with `{dir}`

`{dir}` is the whole directory of the source, `src/` included.

```yaml
version: 3

rules:
  py-test:
    match: "src/**/{name}.py"
    related: "tests/{dir}/test_{name}.py"
    expect: touched
```

Files present: `src/acme/billing.py`, `tests/acme/test_billing.py`.

<!-- kyn-run: files="src/acme/billing.py tests/acme/test_billing.py" exit=1 -->
```bash
kyn check --files src/acme/billing.py,tests/acme/test_billing.py
```

```text
FAIL
Instance: py-test src/acme/billing
  Status:   fail (severity: error)
  Source:   src/acme/billing.py
  Related:  tests/src/acme/test_billing.py (missing)
  Expected: touched
  Reason:   does not exist
  Message:  py-test: tests/src/acme/test_billing.py does not exist

Instances: 1 evaluated, 0 passed, 1 failed, 0 info; Skipped: 0
Input: paths (no removal information)
```

Capture the directories below `src/` instead:

```yaml
version: 3

rules:
  py-test:
    match: "src/{**pkg}/{name}.py"
    related: "tests/{pkg}/test_{name}.py"
    expect: touched
```

Files present: `src/acme/billing.py`, `tests/acme/test_billing.py`.

<!-- kyn-run: files="src/acme/billing.py tests/acme/test_billing.py" -->
```bash
kyn check --files src/acme/billing.py,tests/acme/test_billing.py --show-passes
```

```text
PASS
Instance: py-test acme/billing
  Status:   pass (severity: error)
  Source:   src/acme/billing.py
  Related:  tests/acme/test_billing.py (exists)

Instances: 1 evaluated, 1 passed, 0 failed, 0 info; Skipped: 0
Input: paths (no removal information)
```

### 2. One rule over two extensions

`{ts,tsx}` matches either extension but does not capture it, so `related` cannot
follow it. `Button.test.tsx` does not have the shape of `{name}.test.ts`, so it
is taken for a source.

```yaml
version: 3

rules:
  tests-sync:
    match: "src/**/{name}.{ts,tsx}"
    related: "{dir}/{name}.test.ts"
    expect: touched
```

Files present: `src/Button.tsx`, `src/Button.test.tsx`.

<!-- kyn-run: files="src/Button.tsx src/Button.test.tsx" exit=1 -->
```bash
kyn check --files src/Button.tsx,src/Button.test.tsx
```

```text
FAIL
Instance: tests-sync src/Button
  Status:   fail (severity: error)
  Source:   src/Button.tsx
  Related:  src/Button.test.ts (missing)
  Expected: touched
  Reason:   does not exist
  Message:  tests-sync: src/Button.test.ts does not exist

Instance: tests-sync src/Button.test
  Status:   fail (severity: error)
  Source:   src/Button.test.tsx
  Related:  src/Button.test.test.ts (missing)
  Expected: touched
  Reason:   does not exist
  Message:  tests-sync: src/Button.test.test.ts does not exist

Instances: 2 evaluated, 0 passed, 2 failed, 0 info; Skipped: 0
Input: paths (no removal information)
```

Write one rule per extension. Each test file then has the shape of its own
rule's `related`, so it is set aside instead of taken for a source:

```yaml
version: 3

rules:
  ts-test:
    match: "src/**/{name}.ts"
    related: "{dir}/{name}.test.ts"
    expect: touched
  tsx-test:
    match: "src/**/{name}.tsx"
    related: "{dir}/{name}.test.tsx"
    expect: touched
```

Files present: `src/Button.tsx`, `src/Button.test.tsx`.

<!-- kyn-run: files="src/Button.tsx src/Button.test.tsx" -->
```bash
kyn check --files src/Button.tsx,src/Button.test.tsx --show-passes
```

```text
PASS
Instance: tsx-test src/Button
  Status:   pass (severity: error)
  Source:   src/Button.tsx
  Related:  src/Button.test.tsx (exists)

Instances: 1 evaluated, 1 passed, 0 failed, 0 info; Skipped: 0
Set aside: tsx-test src/Button.test.tsx
Without instances: ts-test
Input: paths (no removal information)
```

### 3. A strict Python rule and `__init__.py`

A rule without `skipIf` demands a related file for every source it selects,
package markers included.

```yaml
version: 3

rules:
  py-test:
    match: "src/{**pkg}/{name}.py"
    related: "tests/{pkg}/test_{name}.py"
    expect: touched
```

Files present: `src/acme/__init__.py`.

<!-- kyn-run: files="src/acme/__init__.py" exit=1 -->
```bash
kyn check --files src/acme/__init__.py
```

```text
FAIL
Instance: py-test acme/__init__
  Status:   fail (severity: error)
  Source:   src/acme/__init__.py
  Related:  tests/acme/test___init__.py (missing)
  Expected: touched
  Reason:   does not exist
  Message:  py-test: tests/acme/test___init__.py does not exist

Instances: 1 evaluated, 0 passed, 1 failed, 0 info; Skipped: 0
Input: paths (no removal information)
```

Exclude them:

```yaml
version: 3

rules:
  py-test:
    match: "src/{**pkg}/{name}.py"
    exclude: "**/__init__.py"
    related: "tests/{pkg}/test_{name}.py"
    expect: touched
```

Files present: `src/acme/__init__.py`.

<!-- kyn-run: files="src/acme/__init__.py" -->
```bash
kyn check --files src/acme/__init__.py
```

```text
PASS (nothing matched)
Instances: 0 evaluated, 0 passed, 0 failed, 0 info; Skipped: 0
Without instances: py-test
Input: paths (no removal information)
```

### 4. Strict presence under `--files`

With Git refs or `--name-status`, `expect: touched` without `skipIf` also
requires the related file to exist, because a touched path must be in the
working tree. A `--files` list
is taken at its word: a listed path counts as touched even when there is no such
file. Here `src/api_test.go` is listed and does not exist, and the rule passes:

```yaml
version: 3

rules:
  go-test:
    match: "src/{name}.go"
    related: "{dir}/{name}_test.go"
    expect: touched
```

Files present: `src/api.go`.

<!-- kyn-run: files="src/api.go" -->
```bash
kyn check --files src/api.go,src/api_test.go --show-passes
```

```text
PASS
Instance: go-test src/api
  Status:   pass (severity: error)
  Source:   src/api.go
  Related:  src/api_test.go (missing)

Instances: 1 evaluated, 1 passed, 0 failed, 0 info; Skipped: 0
Set aside: go-test src/api_test.go
Input: paths (no removal information)
```

Ask for both when a plain list must be strict:

```yaml
version: 3

rules:
  go-test:
    match: "src/{name}.go"
    related: "{dir}/{name}_test.go"
    expect: [exists, touched]
```

Files present: `src/api.go`.

<!-- kyn-run: files="src/api.go" exit=1 -->
```bash
kyn check --files src/api.go,src/api_test.go --show-passes
```

```text
FAIL
Instance: go-test src/api
  Status:   fail (severity: error)
  Source:   src/api.go
  Related:  src/api_test.go (missing)
  Expected: [exists, touched]
  Reason:   does not exist
  Message:  go-test: src/api_test.go does not exist

Instances: 1 evaluated, 0 passed, 1 failed, 0 info; Skipped: 0
Set aside: go-test src/api_test.go
Input: paths (no removal information)
```

### 5. A renamed source follows its new name

A change renames `order_handler.go` to `orders_handler.go` and leaves the old
test behind. The `printf` below supplies the line that
`git diff --name-status` prints for that rename. Kyn looks for the test of the
new name, finds none, and `skipIf: missing` skips the rule:

```yaml
version: 3

rules:
  handler-test:
    match: "internal/**/{name}_handler.go"
    related: "{dir}/{name}_handler_test.go"
    expect: touched
    skipIf: missing
```

Files present: `internal/orders/orders_handler.go`,
`internal/orders/order_handler_test.go`.

<!-- kyn-run: files="internal/orders/orders_handler.go internal/orders/order_handler_test.go" -->
```bash
printf 'R100\tinternal/orders/order_handler.go\tinternal/orders/orders_handler.go\n' |
  kyn check --stdin --name-status --show-passes
```

```text
PASS (nothing evaluated: 1 skipped)
Instance: handler-test internal/orders/orders
  Status:   skipped (severity: error)
  Source:   internal/orders/orders_handler.go
  Related:  internal/orders/orders_handler_test.go (missing)
  Reason:   related is missing

Instances: 0 evaluated, 0 passed, 0 failed, 0 info; Skipped: 1
Input: name-status (removal information: yes)
```

Drop `skipIf` where a rename must bring its test along. Every handler then needs
a test. The old test is still not looked at; the failure names the new one:

```yaml
version: 3

rules:
  handler-test:
    match: "internal/**/{name}_handler.go"
    related: "{dir}/{name}_handler_test.go"
    expect: touched
```

Files present: `internal/orders/orders_handler.go`,
`internal/orders/order_handler_test.go`.

<!-- kyn-run: files="internal/orders/orders_handler.go internal/orders/order_handler_test.go" exit=1 -->
```bash
printf 'R100\tinternal/orders/order_handler.go\tinternal/orders/orders_handler.go\n' |
  kyn check --stdin --name-status --show-passes
```

```text
FAIL
Instance: handler-test internal/orders/orders
  Status:   fail (severity: error)
  Source:   internal/orders/orders_handler.go
  Related:  internal/orders/orders_handler_test.go (missing)
  Expected: touched
  Reason:   does not exist
  Message:  handler-test: internal/orders/orders_handler_test.go does not exist

Instances: 1 evaluated, 0 passed, 1 failed, 0 info; Skipped: 0
Input: name-status (removal information: yes)
```
