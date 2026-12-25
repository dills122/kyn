# Presets

A preset is a starter config for a common repository layout. `kyn init` writes
it to `kyn.config.yaml`, and from then on it is an ordinary file that you edit.

```bash
kyn init --preset api
```

| Preset | When this changes | This is expected to change | Severity |
| --- | --- | --- | --- |
| `web-ui` (default) | A `*.component.ts` or `*.component.html` file (Angular naming) | Its story, and its spec | Story `error`, spec `warn` |
| `api` | A Go handler or service | Its own test | `error` |
| `proto` | A `.proto` file | Its generated Go file | `error` |
| `iac` | A Terraform file | The README in the same directory | `warn` |

`kyn init` refuses to replace anything that already exists at the target path
unless you pass `--force`. Write to another path with
`kyn init --preset iac --config .kyn/kyn.config.yaml`; that path is not searched
by default, so pass it to `kyn check` with `-c`.

## What `skipIf: missing` means here

Every preset rule has `skipIf: missing`. A component that never had a story is
skipped, not failed, so you can adopt a preset in a repository with gaps. The
rule applies as soon as the related file exists, and it still applies when a
change edits the source and deletes that file:

| The related file | Result |
| --- | --- |
| exists, and the change does not touch it | fail |
| exists, and the change touches it | pass |
| is deleted or renamed away by the change | fail |
| never existed | skipped |

The third row needs git or `--name-status` input. With `--files`, a deleted file
[looks as if it never existed](concepts.md#what-a-plain-path-list-loses).

Delete the `skipIf` line to make a rule strict: every changed source must then
have its related file. This holds for git and `--name-status` input only. A
plain list that names a deleted related file counts it as touched, and the rule
passes unless it says `expect: [exists, touched]`.

A run where every rule is skipped passes, and says so. If you see this after
`kyn init`, no related file exists where the preset looks for it:

```yaml
version: 3

rules:
  handler-test:
    match: "internal/**/{name}handler.go"
    related: "{dir}/{name}handler_test.go"
    expect: touched
    skipIf: missing
```

<!-- kyn-run: files="internal/order/order_handler.go" -->
```bash
kyn check --files internal/order/order_handler.go --show-passes
```

```text
PASS (nothing evaluated: 1 skipped)
Instance: handler-test internal/order/order_
  Status:   skipped (severity: error)
  Source:   internal/order/order_handler.go
  Related:  internal/order/order_handler_test.go (missing)
  Reason:   related is missing

Instances: 0 evaluated, 0 passed, 0 failed, 0 info; Skipped: 1
Input: paths (no removal information)
```

## web-ui

```yaml
version: 3

rules:
  # A changed component needs its existing story touched.
  story-sync:
    match: "src/**/{name}.component.{ts,html}"
    related: "{dir}/{name}.stories.ts"
    expect: touched
    skipIf: missing
    message: "Component changed but its story did not."
  # A changed component needs its existing spec touched (advisory).
  tests-sync:
    match: "src/**/{name}.component.{ts,html}"
    related: "{dir}/{name}.spec.ts"
    expect: touched
    skipIf: missing
    severity: warn
    message: "Component changed but its test did not."
```

Both rules look at the same components, `*.component.{ts,html}`. They do not
check React `.tsx` components; for those, start from the
[React example](recipes/frontend.md#react-components).

The story blocks; the spec is advisory until you remove `severity: warn` or run
with `--fail-on warn`:

<!-- kyn-run: files="src/ui/button.component.ts src/ui/button.stories.ts src/ui/button.spec.ts" exit=1 -->
```bash
kyn check --files src/ui/button.component.ts
```

```text
FAIL
Instance: story-sync src/ui/button
  Status:   fail (severity: error)
  Source:   src/ui/button.component.ts
  Related:  src/ui/button.stories.ts (exists)
  Expected: touched
  Reason:   not touched
  Message:  Component changed but its story did not.

Instance: tests-sync src/ui/button
  Status:   fail (severity: warn)
  Source:   src/ui/button.component.ts
  Related:  src/ui/button.spec.ts (exists)
  Expected: touched
  Reason:   not touched
  Message:  Component changed but its test did not.

Instances: 2 evaluated, 0 passed, 2 failed, 0 info; Skipped: 0
Input: paths (no removal information)
```

## api

```yaml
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

Each suffix has two rules because a capture needs at least one character:
`{name}handler.go` matches `order_handler.go` and `userhandler.go`, but not
`handler.go`. Keep only the ones your repository uses.

A handler and a service in the same directory each need their own test. If your
`order_handler.go` and `order_service.go` share `order_test.go`, use this rule for
them:

```yaml
version: 3

rules:
  shared-test:
    match: "internal/**/{name}_{handler,service}.go"
    related: "{dir}/{name}_test.go"
    expect: touched
    skipIf: missing
```

It covers only names with an underscore before `handler` or `service`. It does
not match `handler.go`, `service.go` or `userhandler.go`, so keep the preset's
rules next to it if you have such files. For `order_handler.go`, the preset's rule
is then skipped as long as there is no `order_handler_test.go`.

## proto

```yaml
version: 3

rules:
  # A changed .proto needs its generated Go file touched.
  proto-gen:
    match: "proto/**/{name}.proto"
    related: "gen/{dir}/{name}.pb.go"
    expect: touched
    skipIf: missing
```

`{dir}` includes the leading `proto`, so `proto/billing/v1/invoice.proto` is
paired with `gen/proto/billing/v1/invoice.pb.go`.

If your generated tree does not repeat `proto/`, capture the directories below it
with `{**pkg}`. The same file is then paired with
`gen/billing/v1/invoice.pb.go`:

```yaml
version: 3

rules:
  proto-gen:
    match: "proto/{**pkg}/{name}.proto"
    related: "gen/{pkg}/{name}.pb.go"
    expect: touched
    skipIf: missing
```

<!-- kyn-run: files="proto/billing/v1/invoice.proto gen/billing/v1/invoice.pb.go" -->
```bash
kyn check --files proto/billing/v1/invoice.proto --dry-run-resolve
```

```text
Input: paths (no removal information)
Changed: 1; removed: 0; dropped: 0
proto-gen: 1
  billing/v1/invoice: proto/billing/v1/invoice.proto -> gen/billing/v1/invoice.pb.go (exists)
```

### Generated files that are not committed

A file that CI generates and nobody commits is never part of a change, so
`expect: touched` can never pass for it. Ask for its presence instead, without
`skipIf`, and run Kyn after the generator:

```yaml
version: 3

rules:
  proto-gen:
    match: "proto/**/{name}.proto"
    related: "gen/{dir}/{name}.pb.go"
    expect: exists
```

If the generator did not produce the file, the rule fails:

<!-- kyn-run: files="proto/billing/v1/invoice.proto" exit=1 -->
```bash
kyn check --files proto/billing/v1/invoice.proto
```

```text
FAIL
Instance: proto-gen proto/billing/v1/invoice
  Status:   fail (severity: error)
  Source:   proto/billing/v1/invoice.proto
  Related:  gen/proto/billing/v1/invoice.pb.go (missing)
  Expected: exists
  Reason:   does not exist
  Message:  proto-gen: gen/proto/billing/v1/invoice.pb.go does not exist

Instances: 1 evaluated, 0 passed, 1 failed, 0 info; Skipped: 0
Input: paths (no removal information)
```

## iac

```yaml
version: 3

rules:
  # A changed module needs its README touched (advisory).
  module-readme:
    match: "terraform/**/*.tf"
    related: "{dir}/README.md"
    expect: touched
    skipIf: missing
    severity: warn
    message: "Module changed but its README did not."
```

`related` uses only `{dir}`, so a change to several `.tf` files in one directory
gives one result. The rule is advisory: it reports `NON-BLOCKING` and exits 0
unless you run with `--fail-on warn`.

## Adapt a preset

1. Change the `match` globs to your real source paths, and `related` to your
   naming.
2. Preview what one real file resolves to:

    ```bash
    kyn check --dry-run-resolve --files path/to/a/source/file
    ```

3. Try a change that should fail and one that should pass.
4. Start a rule at `severity: warn` if you expect noise, and remove the line when
   it has proved useful.

[Configure rules](config.md) describes every field. The recipes for
[frontend](recipes/frontend.md), [Go](recipes/go-api.md) and
[Terraform](recipes/terraform.md) repositories work through full examples.
