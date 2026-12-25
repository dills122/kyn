# Adopt Kyn in CI

The safest rollout starts with one proven local policy, reports it in CI, and
tightens the blocking threshold only after the team trusts the signal.

**Where Git and Kyn run together, use Git mode:** `--base` and `--head`. Kyn
then reads the diff itself, so it knows which files were added, renamed and
deleted. Where they cannot run together, pipe Git's status lines, as in the
[container job](#container-job). Do not gate on a plain list of paths: it says
nothing about deletions, so deleting a test can satisfy the rule that asks for
it.

## 1. Prove the policy locally

Use explicit paths while tuning:

```bash
kyn check -c kyn.config.yaml \
  --files path/to/source,path/to/related-file \
  --show-passes
```

`--files` is a quick try, not the gate: it is a plain list of paths. Add
`--dry-run-resolve` to preview which rules and related files the paths resolve
to. Use `kyn explain` to see why a rule passed, failed or was skipped.

## 2. Choose the rollout threshold

| Rollout | Config/flags | Behavior |
| --- | --- | --- |
| Observe | Use `severity: warn` and the default `--fail-on error` | Reports failed warnings without blocking |
| Enforce critical rules | Mix `warn` and `error` severities | Only failed errors block |
| Enforce everything | Add `--fail-on warn` | Failed warnings and errors block |
| Detect a broken scope | Add `--fail-on-empty` | Blocks when no rule matches a changed file |

`--fail-on-empty` also blocks a change that touches only files no rule is
about, such as a documentation fix. Use it where every change should match a
rule.

## 3. Pin the tool

CI should use an immutable release:

```bash
go install github.com/dills122/kyn/cmd/kyn@v0.2.0
```

If the job should not install Go, use the pinned
`ghcr.io/dills122/kyn:0.2.0` image or a checksummed release archive. See
[Install Kyn](install.md) for every channel.

## 4. Check out the head, with history

The canonical gate is:

```bash
kyn check -c kyn.config.yaml --base origin/main --head HEAD
```

It needs two things from the checkout:

- **The base ref and enough history to find the merge base.** Shallow checkouts
  usually have neither, and Kyn exits 3. Fetch full history (`fetch-depth: 0`
  in GitHub Actions, `GIT_DEPTH: "0"` in GitLab). Replace `main` when changes
  target a different branch.
- **The head itself, checked out.** Whether a related file exists is read from
  the working tree, so `--head` must be the checked-out commit.

!!! warning "`--head` must be the checked-out commit"
    If `--head` names any other commit, Kyn exits 3 instead of judging one
    commit by the files of another. `--head HEAD` is always right. In
    particular, GitHub checks out a merge commit for `pull_request`, so the
    pull request's head SHA is not the checked-out commit.

## GitHub Actions

```yaml
name: related-file-policy

on:
  pull_request:

jobs:
  kyn:
    runs-on: ubuntu-latest
    permissions:
      contents: read
    steps:
      - uses: actions/checkout@v7
        with:
          fetch-depth: 0

      - uses: actions/setup-go@v7
        with:
          go-version: "1.27.x"

      - name: Install Kyn
        run: go install github.com/dills122/kyn/cmd/kyn@v0.2.0

      - name: Check related-file policy
        run: kyn check -c kyn.config.yaml --base origin/main --head HEAD
```

## GitLab CI

```yaml
kyn:
  image: golang:1.27
  rules:
    - if: $CI_PIPELINE_SOURCE == "merge_request_event"
  variables:
    GIT_DEPTH: "0"
  before_script:
    - go install github.com/dills122/kyn/cmd/kyn@v0.2.0
  script:
    - kyn check -c kyn.config.yaml --base origin/main --head HEAD
```

## Container job

The Kyn image does not contain Git. Run Git on the host, pipe its status lines
to Kyn, and mount the repository so that Kyn can read the config and see which
files exist. Run this from the repository root:

```bash
set -eo pipefail
git -c core.quotePath=false diff --relative --name-status -M origin/main...HEAD |
  docker run --rm -i \
    -v "$PWD:/work:ro" \
    -w /work \
    ghcr.io/dills122/kyn:0.2.0 \
    check -c kyn.config.yaml --stdin --name-status
```

Two limits come with the piped form:

- **A file name containing `"` needs Git mode.** Git quotes such a name, and a
  name containing a tab or a newline, in its status lines. Kyn rejects a quoted
  name with exit 2.
- **The job needs the base with history** (`fetch-depth: 0`). Otherwise
  `git diff` fails.

Keep every part of the command:

- `set -eo pipefail` fails the step when `git diff` fails. Without it, Kyn gets
  an empty list, has nothing to check, and passes.
- `-i` connects the pipe to the container. Without it, Kyn also gets an empty
  list, and the step can pass.
- `--name-status` appears twice: Git writes the statuses and Kyn reads them. If
  only one side has it, Kyn exits 2.

The diff and the mounted files must come from the same checkout; status lines do
not say which commit they describe, so Kyn cannot check that for you. The image
runs as a non-root user, so the config must be readable by every user and the
directories must be open to them. A normal CI checkout is.

## Existing change detector

If CI already computes the change, Kyn does not need a second Git diff. Ask the
detector for **status lines**, in the format of `git diff --name-status`:

```bash
set -eo pipefail
your-change-detector | kyn check -c kyn.config.yaml --stdin --name-status
```

Each line is a status and a path, separated by a tab: `A` (added), `M`
(modified), `D` (deleted) or `T` (type changed). A rename is `R` with a score,
such as `R100`, then the old path and the new path. Paths are relative to the
directory Kyn runs in. As in the [container job](#container-job), the status
lines must describe the tree that is checked out, and Kyn rejects a quoted name
(exit 2).

If the detector can only print paths, leave out `--name-status` and know what is
lost:

| In the change | With status lines | With plain paths |
| --- | --- | --- |
| A related file is deleted, and its path is listed | `expect: touched` fails | `expect: touched` **passes**: the path counts as touched |
| A related file is deleted, and its path is not listed | It is `removed`: `skipIf: missing` does not skip, and `expect: untouched` fails | It is `missing`: `skipIf: missing` **skips** the rule, and `expect: untouched` **passes** |
| A source file is added or renamed | `changeType` sees `added` or `renamed` | Every source counts as `modified`, so `changeType: [added]` never matches |
| A listed source file is not on disk | A deleted file is not evaluated; any other status is an error | It is dropped, whether it was deleted or misspelled |

Text output ends with an `Input:` line, and JSON has `removalInfo`, so a log
shows whether a run had deletion protection.

## Machine-output integrations

Use `--format json` for a downstream script, and the formats below for tools
that annotate a change.

### GitHub code scanning

Add this permission block to the job or workflow. `actions: read` is required
for private repositories and may be omitted for public repositories; grant no
broader permissions than the surrounding workflow needs.

```yaml
permissions:
  contents: read
  security-events: write
  actions: read # Required for private repositories only.
```

```yaml
- name: Run Kyn as SARIF
  id: kyn
  continue-on-error: true
  run: kyn check -c kyn.config.yaml --base origin/main --head HEAD --format sarif > kyn.sarif

- name: Upload Kyn SARIF
  uses: github/codeql-action/upload-sarif@v4
  with:
    sarif_file: kyn.sarif

- name: Fail if Kyn failed
  if: always() && steps.kyn.outcome == 'failure'
  run: exit 1
```

`continue-on-error` lets the upload run after a policy failure. It also turns
that failure into a passing step, so keep the last step, which fails the job.

### reviewdog

```bash
set -eo pipefail
kyn check -c kyn.config.yaml \
  --base origin/main \
  --head HEAD \
  --format rdjson \
  | reviewdog -f=rdjson -reporter=github-pr-review
```

Without `pipefail` the step has reviewdog's exit code, and a Kyn failure can
pass.

### Checkstyle

```bash
kyn check -c kyn.config.yaml \
  --base origin/main \
  --head HEAD \
  --format checkstyle > kyn-checkstyle.xml
```

## Handle exit codes deliberately

| Code | CI classification |
| --- | --- |
| 0 | Policy passed at the chosen threshold |
| 1 | Policy failure, or nothing matched under `--fail-on-empty` |
| 2 | Command, config or supplied input is invalid |
| 3 | Checkout, Git, filesystem, or runtime setup failed |

Codes 2 and 3 indicate a broken pipeline or tool setup, not a developer choosing
the wrong related files.

## Debug a failed job

Check out the commit that failed, then run the same refs with more detail:

```bash
kyn check -c kyn.config.yaml \
  --base origin/main \
  --head HEAD \
  --verbose \
  --show-passes

kyn explain -c kyn.config.yaml --base origin/main --head HEAD
```
