# Kyn

[![CI](https://github.com/dills122/kyn/actions/workflows/ci.yml/badge.svg)](https://github.com/dills122/kyn/actions/workflows/ci.yml)
[![Release](https://github.com/dills122/kyn/actions/workflows/release.yml/badge.svg)](https://github.com/dills122/kyn/actions/workflows/release.yml)
[![Docs](https://img.shields.io/badge/docs-github_pages-0A7EA4.svg)](https://dills122.github.io/kyn/)
[![Go Version](https://img.shields.io/badge/go-1.22%2B-00ADD8.svg)](https://go.dev/)
[![License](https://img.shields.io/badge/license-MIT-informational.svg)](LICENSE)

Kyn is a stateless CLI that turns related-file review conventions into
deterministic local and CI policy.

It answers questions like:

- A component changed—did its existing Storybook story change too?
- An API handler changed—was its test included in the same change?
- A Terraform module changed—should a missing README update warn or block?
- A design sidecar exists—should CI emit a follow-up flag?

## Why teams use Kyn

- Replace repeated review comments and brittle shell scripts with readable YAML.
- Get the same sorted results and stable exit codes locally and in CI.
- Start with advisory warnings, then tighten policy when the signal proves useful.
- Use text, JSON, SARIF, RDJSON, or Checkstyle without a daemon or hosted service.

## Install a released version

> **Upgrading from an older release?** v0.2.0 reads only `version: 3` configs and
> exits 2 on an older one. See
> [Upgrade to v0.2.0](https://dills122.github.io/kyn/upgrade/) before you upgrade.

These commands install **v0.2.0** or the newest release. WinGet can lag, because
Microsoft reviews each version.

| Environment | Recommended command |
| --- | --- |
| macOS | `brew tap dills122/tap && brew install --cask dills122/tap/kyn` |
| Linux with Homebrew | `brew tap dills122/tap && brew install --cask dills122/tap/kyn` |
| Go 1.22+ | `go install github.com/dills122/kyn/cmd/kyn@v0.2.0` |
| Windows with WinGet | `winget install --id DylanSteele.Kyn --exact` |
| Windows with Scoop | Add the [Scoop bucket](https://github.com/dills122/scoop-bucket), then `scoop install kyn` |
| Container CI (GitHub Packages / GHCR) | `docker pull ghcr.io/dills122/kyn:0.2.0` |

Kyn also publishes checksummed
[GitHub Release](https://github.com/dills122/kyn/releases/latest) archives and
native DEB/RPM/APK packages through public Fury repositories.

See **[Install Kyn](https://dills122.github.io/kyn/install/)** for every command,
upgrade instructions, architecture support, Fury's unsigned-repository caveat,
and the current recommendation for each platform.

## Quick start

Generate the closest starter config:

```bash
cd your-repository
kyn init --preset web-ui
```

Available presets are `web-ui`, `api`, `proto`, and `iac`. Adjust the generated
`match` globs and `related` paths to your repository, then preview what a source
file resolves to. Replace the paths below with your own:

```bash
kyn check -c kyn.config.yaml \
  --files src/button/button.component.ts \
  --dry-run-resolve
```

Try a change set by hand:

```bash
kyn check -c kyn.config.yaml \
  --files src/button/button.component.ts,src/button/button.stories.ts \
  --show-passes
```

A `--files` list is for a local quick try. It carries no record of what a change
deleted or renamed, so it gives no deletion protection. To enforce a policy, run
Kyn in Git mode. Inside a Git repository, `kyn check -c kyn.config.yaml` compares
`origin/main...HEAD`, and CI can keep the refs explicit:

```bash
kyn check -c kyn.config.yaml \
  --base origin/main \
  --head HEAD \
  --format json
```

`--head` must be the checked-out commit, and the job needs the base branch with
its history (`fetch-depth: 0` on GitHub Actions). See
[CI adoption](https://dills122.github.io/kyn/ci/) for complete pipelines.

## How a policy reads

A config is a set of rules. Each rule picks source files with `match`, names one
`related` file for each of them, and says what to `expect` of that file. A rule
with `expect: none` only reports the change, and may leave `related` out.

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
```

`{name}` is whatever `match` captures and `{dir}` is the handler's directory.
`skipIf: missing` skips a handler that has no test; in Git mode, changing a
handler and deleting its test still fails the rule. When a handler changes and
its existing test does not:

<!-- kyn-run: files="internal/order/order_handler.go internal/order/order_handler_test.go" exit=1 -->
```bash
kyn check -c kyn.config.yaml --files internal/order/order_handler.go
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
Input: paths (no removal information)
```

See [Configure rules](https://dills122.github.io/kyn/config/) for the complete
format.

## Core commands

```bash
# Evaluate the rules
kyn check -c kyn.config.yaml

# See why each rule passed, failed or was skipped
kyn explain -c kyn.config.yaml --base origin/main --head HEAD

# Generate a starter config
kyn init --preset api
```

Kyn's stable process contract is:

- `0`: no rule failed at the selected threshold
- `1`: a rule failed, or nothing matched under `--fail-on-empty`
- `2`: usage, config or input error
- `3`: git or runtime error

## Documentation

- [Getting started](https://dills122.github.io/kyn/getting-started/)
- [How Kyn works](https://dills122.github.io/kyn/concepts/)
- [Configuration and rules](https://dills122.github.io/kyn/config/)
- [Real-world recipes](https://dills122.github.io/kyn/recipes/frontend/)
- [CI adoption](https://dills122.github.io/kyn/ci/)
- [CLI and exit codes](https://dills122.github.io/kyn/reference/)
- [Troubleshooting](https://dills122.github.io/kyn/troubleshooting/)
- [Upgrade to v0.2.0](https://dills122.github.io/kyn/upgrade/)
- [What's new in v0.2.0](https://dills122.github.io/kyn/releases/v0.2.0/)
- [Release runbook](docs/release.md)
- [Changelog](CHANGELOG.md)

## Project scope

Kyn intentionally stays focused:

- Stateless CLI only
- Deterministic behavior and stable contracts
- No daemon/watch mode, plugin system, or PR API integrations

## Development

```bash
make hooks
make ci
```

`make ci` runs formatting checks, `golangci-lint`, vet, unit tests, the
minimum-coverage check, a build, and the black-box scenarios under
[`e2e/projects`](e2e/projects) — the same checks the GitHub Actions `lint`,
`test`, and `coverage` jobs enforce, so a passing `make ci` locally means
those jobs will pass too. It does not cover the release-config, docs-site,
cross-platform build-matrix, or containerized smoke-test jobs, which need
`goreleaser`, `mkdocs`, and Docker/QEMU. Install
[`golangci-lint`](https://golangci-lint.run/welcome/install/) before running
`make ci` or `make lint`.

## License

Kyn is available under the [MIT License](LICENSE).
