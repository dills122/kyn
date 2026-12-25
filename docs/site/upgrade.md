# Upgrade to v0.2.0

Kyn v0.2.0 reads only `version: 3` configs. A config written for v0.1.3 or
earlier (`version: 1` or `version: 2`) stops every `kyn check` and
`kyn explain` with exit 2.

**There is no converter.** You rewrite the config by hand, or stay on v0.1.3
until you do.

## Are you affected?

You are if you have such a config and something installs the newest Kyn for you:

- `brew upgrade`, `scoop update`, `winget upgrade`, or an update from the Fury
  APT, DNF or APK repository
- the container tag `latest` (also `latest-amd64` and `latest-arm64`)
- `go install github.com/dills122/kyn/cmd/kyn@latest`

A job that pins v0.1.3 keeps working. After the upgrade, an old config gives
this error:

<!-- kyn-run: session=old-config exit=2 -->
```bash
printf 'version: 2\n' > kyn.config.yaml
kyn check 2>&1
```

```text
invalid config: kyn.config.yaml:1:1: this kyn reads config version 3; the file says 2; run a kyn release that reads version 2
```

## Stay on v0.1.3 for now

v0.1.3 is the last release that reads version 1 and 2 configs. Keep the binary
and the config together: pin v0.1.3 wherever Kyn runs, on developer machines as
well as in CI, and change the pin in the same pull request that rewrites the
config.

| Channel | How to stay on v0.1.3, or go back to it |
| --- | --- |
| Go | `go install github.com/dills122/kyn/cmd/kyn@v0.1.3` |
| Container image | `ghcr.io/dills122/kyn:0.1.3` in place of `latest` |
| GitHub Release | Download from the [v0.1.3 release](https://github.com/dills122/kyn/releases/tag/v0.1.3), not `releases/latest`. The [archive commands](install.md#github-release-archives) work with `VERSION=0.1.3` |
| Homebrew | The tap has only the newest release. Before upgrading: `brew pin --cask kyn` (needs a recent Homebrew). After: `brew uninstall --cask kyn`, then use Go or the archive |
| Scoop | The bucket has only the newest release. Before upgrading: `scoop hold kyn`. After: `scoop uninstall kyn`, then use the Windows zip |
| WinGet | `winget install --id DylanSteele.Kyn --exact --version 0.1.3`, after uninstalling a newer version. Then `winget pin add --id DylanSteele.Kyn --exact --blocking` |
| Fury APT, DNF, APK | Remove a newer `kyn` package first. Install the DEB, RPM or APK from the [v0.1.3 release](https://github.com/dills122/kyn/releases/tag/v0.1.3). Then hold the package (`apt-mark hold kyn` on Debian and Ubuntu) or remove the Fury repository, or the next system upgrade replaces it |

Check the result with `kyn --version`. The documentation for v0.1.3 is
[in its tag](https://github.com/dills122/kyn/tree/v0.1.3/docs/site).

## Upgrade in one pull request

1. Pin v0.1.3 first, so that nothing breaks while you work.
2. On a branch, install v0.2.0 and rewrite the config
   ([below](#rewrite-the-config)).
3. Resolve every tracked file. This loads the config and prints a count for each
   rule, so a glob that matches nothing shows up as `0`:

    ```bash
    git -c core.quotePath=false ls-files | kyn check --stdin --dry-run-resolve --fail-on-empty
    ```

4. If CI pipes a list of changed files into Kyn,
   [pipe status lines instead](#input-and-command-line).
5. If a script reads Kyn's reports, [update the field names](#report-fields).
6. Commit the config and the new pin together.

## Rewrite the config

This is the Go handler rule from the v0.1.3 documentation:

```yaml
version: 2

families:
  - id: go-handler
    groups:
      source:
        include:
          - "internal/**/*_handler.go"
      tests:
        include:
          - "internal/**/*_handler_test.go"
    kin:
      test: "{dir}/{name}_test.go"

rules:
  - id: handler-tests-sync
    family: go-handler
    severity: error
    if:
      changedAny: [source]
      kinExists: [test]
    assert:
      kinChanged: [test]
    message: "Handler changed but its existing test file did not."
```

The same rule in version 3:

```yaml
version: 3

rules:
  # A changed handler needs its existing test touched.
  handler-tests-sync:
    match: "internal/**/{name}_handler.go"
    related: "{dir}/{name}_handler_test.go"
    expect: touched
    skipIf: missing
    message: "Handler changed but its existing test file did not."
```

### `{name}` means something else

Check every template that uses `{name}`. In version 2 it was the whole file stem:
`order_handler` for `order_handler.go`. In version 3 it is what the glob
captures, so `{name}_handler.go` gives `order`.

That is why `related` above says `{name}_handler_test.go`. If you copy the old
`{dir}/{name}_test.go`, the rule looks for `order_test.go`. With
`skipIf: missing` it is then skipped, and the run passes without checking
anything. The preview in step 3 shows the path that each source resolves to.

### Where each field went

| Version 1 or 2 | Version 3 |
| --- | --- |
| `families` with `groups.source.include` and `exclude`, or `include` and `exclude` directly on the family (version 1) | `match` and `exclude` on each rule. Rules do not share a definition; [a YAML anchor](config.md#share-globs) can |
| `groups` other than `source` | Gone. They had no effect |
| `kin` with several names | One `related` path per rule. Write one rule for each related file, and check [the condition](#a-condition-on-another-related-file) of each |
| `rules` as a list with `id` | `rules` as a mapping from ID to rule |
| `{name}` | The text that `{name}` captures in `match` |
| `baseName.stripSuffixes` and `{base}` | A capture: `{name}.component.ts` captures the name without the suffix |
| `{ext}` and `{file}` | No equivalent. Capture the part you need |
| `if.changedAny: [source]` (`when` in version 1) | Implied: a rule applies when a source changed |
| `if.changedStatusAny` | `changeType` |
| `if.kinExists` | `skipIf: missing`, only on the rule for that same file. For any other file that the old rule asserted, [leave `skipIf` out](#a-condition-on-another-related-file) |
| `if.kinMissing` | `skipIf: exists`, with the same limit |
| `assert.kinChanged` (`require` in version 1) | `expect: touched` |
| `assert.kinUnchanged` | `expect: untouched` |
| `assert.kinExists` | `expect: exists` |
| `assert.kinMissing` | `expect: absent` |
| `actions.emit` (`require.emitFlag` in version 1) | `flags` |
| A rule that only emits | `expect: none`. To emit only while a related file is there, add `skipIf: absent` |
| `description` | `why` |
| `severity`, `message` (required) | Both optional. `severity` defaults to `error`, or to `info` with `expect: none` |

Globs are stricter too. `[ab]`, `\` and nested braces are errors, and `src/**` does
not match a file named `src`. When
`related` uses a variable more than once, no other variable may be in a segment
that holds it: `{a}-{b}-{a}` is rejected. [Configure rules](config.md) has the
full format, and [Presets](presets.md) has the four starter configs in version 3.

### Rewrites that check less

These three rewrites load and look right, but can pass a change that v0.1.3 failed.

#### A condition on another related file

`skipIf` reads only the rule's own related file. Take an old rule with
`if.kinExists: [story]` and `assert.kinChanged: [story, spec]`. A component and its
story change, and there is no spec: v0.1.3 fails. Two rules that both have
`skipIf: missing` pass, because the spec rule is skipped.

Keep `skipIf: missing` on the story rule and leave it out of the spec rule. That is
stricter than before: a component with no story now needs a spec too. "Only if the
story exists, the spec must change" is something
[Kyn cannot express](config.md#what-kyn-cannot-express).

#### Sources that look like related files

By default, a path with the shape of the rule's own `related` is
[set aside](config.md#related-shaped-paths) and not checked. An old rule over
`src/**/*.kt` with the related path `{dir}/{name}Test.kt` also checked
`ABTest.kt`, and failed if `ABTestTest.kt` did not exist. In version 3,
`src/**/{name}.kt` sets `ABTest.kt` aside, and the run passes.

- That is usually what you want, because most such files are tests. Look at the
  `set aside:` lines of the preview for files that are not.
- To check them all as before, add `excludeRelated: false`. Real tests are then
  sources too, so list them in `exclude` if they should not be.
- A rule from a test to its source, such as `{name}Test.kt` to `{dir}/{name}.kt`,
  does not load without `excludeRelated: false`.

#### `*` that matched nothing

A capture is at least one character, and `*` can be empty. `*handler.go`, which the
`api` preset of v0.1.3 used, matched `handler.go`; `{name}handler.go` does not, so a
change to that file passes unchecked. Add a second rule with
`match: "internal/**/handler.go"` and `related: "{dir}/handler_test.go"`, as the
[version 3 preset](presets.md#api) does.

## Results that change with the same intent

A faithful rewrite can still give a different result.

- **A deleted related file now fails.** v0.1.3 skipped a rule with
  `if.kinExists` when the change deleted the test, so deleting the test silenced
  the rule. In version 3, `skipIf: missing` skips only a file that never existed.
  This needs git mode or `--name-status` input.
- **A failed warning is no longer called `PASS`.** When rules fail but none
  blocks, the headline is `NON-BLOCKING`. The exit code is still 0.
- **One result per Terraform module.** v0.1.3 reported a missing README update
  once for each changed `.tf` file. With `related: "{dir}/README.md"`, version 3
  reports it once for each directory.
- **A handler and a service that change together** each get a result. The
  `api` preset of v0.1.3 stopped with exit 2.
- **`--cwd` below the repository root works in git mode.** v0.1.3 matched
  nothing there and passed, so such a job can start to fail.

With the version 3 rule above, a change that edits the handler and deletes its
test fails. v0.1.3 passed it:

<!-- kyn-run: files="internal/order/order_handler.go" exit=1 -->
```bash
printf 'M\tinternal/order/order_handler.go\nD\tinternal/order/order_handler_test.go\n' |
  kyn check --stdin --name-status
```

```text
FAIL
Instance: handler-tests-sync internal/order/order
  Status:   fail (severity: error)
  Source:   internal/order/order_handler.go
  Related:  internal/order/order_handler_test.go (removed)
  Expected: touched
  Reason:   removed by this change
  Message:  Handler changed but its existing test file did not.

Instances: 1 evaluated, 0 passed, 1 failed, 0 info; Skipped: 0
Input: name-status (removal information: yes)
```

## Input and command line

### Removed

| Removed | Instead |
| --- | --- |
| `kyn config migrate` | Nothing. v0.1.3 still has it, for version 1 to version 2 |
| `--fail-on-empty` on `kyn explain` | Use it with `kyn check`. `explain` never exits 1 |
| `--summary-only` on `kyn explain` | Use it with `kyn check` |

Using one of them is exit 2.

### Changed

- **Piped file names.** The v0.1.3 examples piped a plain list of changed names
  from git. That still runs, but it cannot tell Kyn what was deleted, and a
  deleted test in the list counts as touched. Pipe status lines and add
  `--name-status`, as in the [container job](ci.md#container-job), or use
  `--base` and `--head`.
- **`--head` must be the checked-out commit.** Any other commit is exit 3.
- **Paths are not repaired.** Blanks around a path, `..`, `.` and empty segments
  are exit 2. Kyn still removes a leading `./`, and on Windows still turns `\`
  into `/`.
- **A source in a plain list that is not on disk is dropped.**
- **A flag given twice is exit 2**, for every flag of `check`, `explain` and
  `init`. In v0.1.3 the last one won, so an extra `--fail-on error` could relax a
  gate. Look for wrapper scripts that append flags.
- **An empty value is exit 2** for `--base`, `--head`, `--files-from`, `--cwd`
  and `--config`.
- **`kyn init` without `--force` refuses anything that already exists** at the
  target path, including a symlink that points nowhere. The file it writes has
  mode `0644`, not `0600`. With `--force` it still follows a symlink.

The exit codes keep their meaning: 0 success, 1 rule failure, 2 usage, config or
input error, 3 git or runtime error.

## Report fields

Every removed or renamed key, by report. There is no compatibility mode, so
update scripts that read these. The [CLI reference](reference.md#reports) shows
the new reports in full.

| Report | v0.1.3 | v0.2.0 |
| --- | --- | --- |
| `check` JSON top level | `ok` | `ok`, now exactly "exit code is 0" |
| | `passed`, `failed`, `warnings`, `errors`, `infos` | `summary.passed`, `summary.failed`, `summary.warnings`, `summary.errors`, `summary.info`; `warnings` and `errors` now count failed results only |
| | `flags` | `flags` (also under `--summary-only`) |
| | *(none)* | `headline`, `inputMode`, `removalInfo`, `summary.evaluated`, `summary.skipped`, `summary.empty`, `rulesWithoutInstances`, `setAside` |
| `check` JSON result | `ruleId`, `severity`, `status`, `message` | kept; `status` gains `skipped`; `message` absent on `pass` and `skipped` |
| | `familyId`, `familyName` | `instanceName` |
| | `changedFiles` (array) | `sources` (array) |
| | `expectedFiles` (array) | `related` (string) |
| | *(none)* | `reason`, `relatedState`, `touched`, `flags` |
| `check` text | `kyn check` title, `Rules failed:`/`Warnings:`/`Infos:` lines, `[ERROR] id` block header, `Family:`, `Changed files:`, `Expected files:` | headline first, `Instance: <ruleId> <instanceName>` blocks with `Status:`, `Source:`, `Related:`, `Expected:`, `Reason:`, `Message:`; one `Instances:` counts line; `Set aside:`, `Without instances:`, `Flags:`, `Input:` lines |
| `explain` JSON | `ok` and the counts; per result `familyId`, `familyName`, `if`/`assert` traces | no `ok` or counts; `inputMode`, `removalInfo`, `rulesWithoutInstances`, `setAside`, `results`; result = `check` result + `why` + `trace` (`changeType`, `skipIf`, `expect`) |
| `explain` text | `If:`, `Assert:`, `Emitted flags:` | `ChangeType:`, `SkipIf:`, `Expect:`, `Why:` |
| `explain` flags | `--fail-on-empty`, `--summary-only` | removed |
| `--dry-run-resolve` JSON | `mode`, `changedCount`, `matchedInstances`, `changedFiles`, `instances[]` with `familyId`, `name`, `sourceFiles`, `kin` | `inputMode`, `removalInfo`, `changedCount`, `changedFiles`, `removedFiles`, `droppedFiles`, `matchedInstances`, `rules[]` with `ruleId`, `matchedInstances`, `setAside`, `instances[]` (`instanceName`, `sources`, `related`, `relatedState`) |
| SARIF | result `properties.familyId`, `familyName`, `expectedFiles`, `status`; rule `properties.familyId`; both descriptions = first failing message | result `properties.instanceName`, `reason`, `relatedState`, `related`, `sources`, `severity`; rule `shortDescription` = message or ID, `fullDescription` = `why` |
| RDJSON, Checkstyle | suffix `(family instance: <name>)`; location falls back to the family name | suffix `(instance: <name>, <reason text>)`; no fallback |
