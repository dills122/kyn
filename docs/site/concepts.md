# How Kyn Works

Kyn checks one thing: when some files change, did the files that belong with
them change too? You describe the relationships as rules in a YAML file, and
Kyn compares them with the files in a change. It reads paths, never file
contents, and it does not call a service or modify files.

A rule reads almost like a sentence:

```yaml
version: 3

rules:
  handler-test:
    match: "internal/**/{name}_handler.go"
    related: "{dir}/{name}_handler_test.go"
    expect: touched
    skipIf: missing
```

> When a handler changes, its test is expected to be touched in the same
> change. A handler that has no test yet is skipped.

## What a run does

1. Collect the **change set**: which files the change added, modified, renamed
   or removed.
2. For each rule, find the changed files that `match` selects. These are the
   **sources**.
3. Resolve `related` for each source. Sources that lead to the same place form
   one **instance**.
4. Look up the **state** of each related file and whether the change touched it.
5. Apply `changeType` and `skipIf`, then test `expect`.
6. Print a report and exit with a [stable code](reference.md#exit-codes).

Change a handler and leave its test alone, and the rule above fails:

<!-- kyn-run: files="internal/order/order_handler.go internal/order/order_handler_test.go" exit=1 -->
```bash
kyn check --files internal/order/order_handler.go
```

```text
FAIL
Instance: handler-test internal/order/order
  Status:   fail (severity: error)
  Source:   internal/order/order_handler.go
  Related:  internal/order/order_handler_test.go (exists)
  Expected: touched
  Reason:   not touched
  Message:  handler-test: internal/order/order_handler_test.go was not touched

Instances: 1 evaluated, 0 passed, 1 failed, 0 info; Skipped: 0
Input: paths (no removal information)
```

## What Kyn cannot express

Some policies do not fit the model. The common ones to know before you start:

- **"A schema change needs some new migration", or "needs a changeset".**
  `related` names exactly one path, never a pattern.
- **Following a renamed source.** Checks use the source's new path. A test left
  behind under the old name is not checked.
- **Rules triggered by a deletion**, such as "delete the handler, delete its
  test". A removed file is never a source, so deleting a file never triggers a
  rule on its own: a change that only deletes a handler's test passes, and with
  `skipIf: missing` that handler is skipped afterwards.

[What Kyn cannot express](config.md#what-kyn-cannot-express) has the full list.

## Change set

The change set comes from one input mode per run. The report names it on the
`Input:` line and in the JSON `inputMode` field.

| Input | `inputMode` | Change set | Removal information | Source statuses |
| --- | --- | --- | --- | --- |
| Git: `--base` and `--head`, or no input flag inside a repository | `git` | From the diff | Yes | Yes |
| `--stdin` or `--files-from` with `--name-status` | `name-status` | From the status lines | Yes | Yes |
| `--files`, or `--stdin` / `--files-from` without `--name-status` | `paths` | The listed paths | **No** | All `modified` |

**Removal information** is what lets Kyn tell a file that this change deleted
from a file that never existed. Use one of the first two forms in CI. The
[CLI reference](reference.md#input-modes) shows each one.

Git mode compares commits: uncommitted edits are not part of the change set.
Renamed files join it under their new path, and the old path counts as removed.

### What a plain path list loses

A policy tried with `--files` can pass on your machine and fail in CI, because a
plain list says less than a diff:

- Every listed path counts as `modified`, so `changeType: [added]` never
  applies.
- Nothing is ever `removed`. A deleted related file is `missing`, as if it had
  never existed.
- Every listed path counts as touched, even one that is not on disk. If the list
  names a deleted related file, as a list of changed names from git does,
  `expect: touched` **passes** for it. If you have to use a plain list, write
  `expect: [exists, touched]` and leave out `skipIf`.
- A listed source that is not on disk is dropped, because a deleted file and a
  typing mistake look the same.

Here a change modifies the handler and deletes its test. With status lines, the
rule fails:

<!-- kyn-run: files="internal/order/order_handler.go" exit=1 -->
```bash
printf 'M\tinternal/order/order_handler.go\nD\tinternal/order/order_handler_test.go\n' |
  kyn check --stdin --name-status
```

```text
FAIL
Instance: handler-test internal/order/order
  Status:   fail (severity: error)
  Source:   internal/order/order_handler.go
  Related:  internal/order/order_handler_test.go (removed)
  Expected: touched
  Reason:   removed by this change
  Message:  handler-test: internal/order/order_handler_test.go was removed by this change

Instances: 1 evaluated, 0 passed, 1 failed, 0 info; Skipped: 0
Input: name-status (removal information: yes)
```

The same two paths as a plain list, and the rule is skipped:

<!-- kyn-run: files="internal/order/order_handler.go" -->
```bash
kyn check --files internal/order/order_handler.go,internal/order/order_handler_test.go
```

```text
PASS (nothing evaluated: 1 skipped)
Instances: 0 evaluated, 0 passed, 0 failed, 0 info; Skipped: 1
Input: paths (no removal information)
```

## Match

`match` is a glob, or a list of globs, that selects the source files. A name in
braces, such as `{name}`, **captures** the text it matches so that `related` can
use it. For `internal/order/order_handler.go`, the glob
`internal/**/{name}_handler.go` captures `name=order`.

A path that has the shape of the rule's own `related` template is **set aside**:
it is not a source of that rule. That is why a rule over `**/{name}.go` does not
ask for a test of `order_test.go`. The report lists what it set aside. See
[Related-shaped paths](config.md#related-shaped-paths).

## Related

`related` is a template for exactly one path. It can use the captured names and
`{dir}`, the directory of the source.

An **instance** is the set of changed sources that agree on every variable the
template uses. Each instance is evaluated once:

| `related` | One result per |
| --- | --- |
| `{dir}/{name}.stories.ts` | component |
| `{dir}/README.md` | directory |
| `CHANGELOG.md` | rule, however many files changed |

## State

Kyn knows two separate facts about a related file. **Touched** means the change
added it, modified it, or renamed something to it. Its **state** is one of three:

| State | Meaning |
| --- | --- |
| `removed` | This change deleted it or renamed it away |
| `exists` | Not removed by this change, and present in the working tree |
| `missing` | Neither: not in the tree, and not recorded as removed |

A removed file is `removed` even if a copy is still on disk, and it is never
touched. `exists` is a fact about the working tree, so generated, ignored and
untracked files count.

Git mode therefore needs the head commit checked out, and
[stops with exit 3](troubleshooting.md#head-is-not-checked-out) when it is not.

## skipIf

`skipIf` skips a rule because of the related file's state:

| `skipIf` | `exists` | `removed` | `missing` |
| --- | --- | --- | --- |
| *(omitted)* | applies | applies | applies |
| `missing` | applies | applies | skipped |
| `exists` | skipped | applies | applies |
| `absent` (only with `expect: none`) | applies | skipped | skipped |

A `removed` file never skips a rule that asserts something. With git or
`--name-status` input, a change that edits a source and deletes its related file
therefore cannot silence the rule. A deletion with no changed source
[triggers no rule](#what-kyn-cannot-express), and a plain path list
[cannot see the deletion](#what-a-plain-path-list-loses).

The protection covers one change: a test deleted earlier is `missing` now, and
`skipIf: missing` skips it. Leave `skipIf` out if every changed source must have
its related file. With a plain path list, that also needs
`expect: [exists, touched]`.

## expect

`expect` says what must be true of the related file:

| `expect` | Passes when the related file |
| --- | --- |
| `touched` | is part of the change |
| `untouched` | is not part of the change and was not removed by it |
| `exists` | is in state `exists` |
| `absent` | is in state `removed` or `missing` |
| `none` | always: the rule reports and never fails |

A list means all of them. Touched does not mean correct: Kyn does not look
inside the file.

Each instance ends with one status:

| Status | When |
| --- | --- |
| `pass` | The rule applied and every expectation was true |
| `fail` | The rule applied and an expectation was false |
| `info` | The rule applied and `expect` is `none` |
| `skipped` | `skipIf` or `changeType` excluded the instance |

## Severity and exit code

A rule's `severity` is part of its result. Whether a failure blocks is decided
by `--fail-on`, which defaults to `error`:

| Failed rule | `--fail-on error` (default) | `--fail-on warn` |
| --- | --- | --- |
| `severity: error` | Exit 1 | Exit 1 |
| `severity: warn` | Exit 0 | Exit 1 |
| `severity: info` | Exit 0 | Exit 0 |

When something failed but nothing blocked, the headline is `NON-BLOCKING`, not
`PASS`:

<!-- kyn-run: project=terraform-iac -->
```bash
kyn check --files terraform/network/main.tf
```

```text
NON-BLOCKING
Instance: terraform-docs-sync terraform/network
  Status:   fail (severity: warn)
  Source:   terraform/network/main.tf
  Related:  terraform/network/README.md (exists)
  Expected: touched
  Reason:   not touched
  Message:  Terraform module changed but module README did not.

Instances: 1 evaluated, 0 passed, 1 failed, 0 info; Skipped: 0
Input: paths (no removal information)
```

## Same input, same output

Results are sorted by rule ID and then by instance name. The same config,
change set and working tree give the same report and the same exit code on every
machine.

## Next

- [Configure rules](config.md): every field, the glob syntax and the limits.
- [Presets](presets.md): four starting points.
- [CLI and exit codes](reference.md): flags, reports and exit codes.
