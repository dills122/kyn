# Recipe: Require Tests with Go Handler Changes

## The review problem

An API handler changes without its focused test file. The full suite may still
pass, but reviewers must notice that the behavioral contract was not updated.

Kyn can require the existing test to be part of the same change, for handlers
and for services.

## Example layout

```
internal/order/
├── order_handler.go
├── order_handler_test.go
└── order_service.go
```

## Policy

```yaml
version: 3

rules:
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
```

`{name}` is what the glob captures, not the whole file name. For
`internal/order/order_handler.go`, `{name}_handler.go` captures `order`, not
`order_handler`. That is why `related` repeats the suffix:
`{dir}/{name}_handler_test.go` is `internal/order/order_handler_test.go`. The
instance is named after the captures too: `internal/order/order`.

## Reproduce the missing-test failure

<!-- kyn-run: project=go-api exit=1 -->
```bash
kyn check --files internal/order/order_handler.go
```

```text
FAIL
Instance: handler-tests-sync internal/order/order
  Status:   fail (severity: error)
  Source:   internal/order/order_handler.go
  Related:  internal/order/order_handler_test.go (exists)
  Expected: touched
  Reason:   not touched
  Message:  Handler changed but its test file did not.

Instances: 1 evaluated, 0 passed, 1 failed, 0 info; Skipped: 0
Without instances: service-tests-sync
Input: paths (no removal information)
```

The command exits 1. `Without instances` names the rules that no changed file
matched.

## Pass with the test change

<!-- kyn-run: project=go-api -->
```bash
kyn check --files internal/order/order_handler.go,internal/order/order_handler_test.go \
  --show-passes
```

```text
PASS
Instance: handler-tests-sync internal/order/order
  Status:   pass (severity: error)
  Source:   internal/order/order_handler.go
  Related:  internal/order/order_handler_test.go (exists)

Instances: 1 evaluated, 1 passed, 0 failed, 0 info; Skipped: 0
Without instances: service-tests-sync
Input: paths (no removal information)
```

The command exits 0. The layout has no `order_service_test.go`, so a change to
`order_service.go` alone is skipped, not failed.

## Variant: one test for the handler and the service

If `order_test.go` covers both files, capture the shared part of their names
with one rule:

```yaml
version: 3

rules:
  # A changed handler or service needs the shared test touched.
  order-tests-sync:
    match: "internal/**/{name}_{handler,service}.go"
    related: "{dir}/{name}_test.go"
    expect: touched
    skipIf: missing
    message: "Handler or service changed but the shared test did not."
```

The handler and the service form one instance, with both as sources:

<!-- kyn-run: files="internal/order/order_handler.go internal/order/order_service.go internal/order/order_test.go" exit=1 -->
```bash
kyn check --files internal/order/order_handler.go,internal/order/order_service.go
```

```text
FAIL
Instance: order-tests-sync internal/order/order
  Status:   fail (severity: error)
  Source:   internal/order/order_handler.go
            internal/order/order_service.go
  Related:  internal/order/order_test.go (exists)
  Expected: touched
  Reason:   not touched
  Message:  Handler or service changed but the shared test did not.

Instances: 1 evaluated, 0 passed, 1 failed, 0 info; Skipped: 0
Input: paths (no removal information)
```

Use this variant only where the shared tests exist. It does not look for
`order_handler_test.go`, and with `skipIf: missing` a handler or service is
skipped when its own `{name}_test.go` does not exist.

## Surface the failure in code scanning

Use SARIF when your provider accepts it:

```bash
kyn check --base origin/main --head HEAD --format sarif > kyn.sarif
```

The report identifies the changed handler as the primary location and the
expected test as a related location. Git mode needs the base with its history
(`fetch-depth: 0`), and the commit passed as `--head` must be the checked-out
one; see [CI integration](../ci.md).

## Adapt the recipe

- To make a rule strict, remove `skipIf: missing`. Every changed handler or
  service then needs its test, and one without it fails with `does not exist`.
  If you try the strict rule with `--files`, write `expect: [exists, touched]`,
  because a listed path counts as touched there even when the file is not on
  disk.
- Add a rule for each other suffix, such as `_repository.go`.
- Start with `severity: warn` in a legacy service, then tighten after measuring
  the existing exceptions.
- Use `exclude` to leave out generated code.

The repository's
[executable Go API fixture](https://github.com/dills122/kyn/tree/main/e2e/projects/go-api)
runs this policy and checks both the failed SARIF report and the passing text
report.
