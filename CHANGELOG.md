# Changelog

All notable changes to this project will be documented in this file.

## v0.2.0 - 2026-12-25

**Breaking: Kyn reads only `version: 3` configs.** With a version 1 or 2 config, `kyn check` and
`kyn explain` exit 2 with `this kyn reads config version 3`. There is no converter. This reaches
you without a config change if you use `brew upgrade`, the `latest` image or
`go install ...@latest`.

**To keep your current config, pin v0.1.3**, the last release that reads it:
`go install github.com/dills122/kyn/cmd/kyn@v0.1.3`, or the image `ghcr.io/dills122/kyn:0.1.3`.
The [upgrade guide](https://dills122.github.io/kyn/upgrade/) covers the other channels and shows
how to rewrite a config.

### Added

- the version 3 config format: each rule has a `match` glob with captures, one `related` path
  template, and `expect`, with optional `skipIf`, `changeType`, `exclude`, `flags` and `why`
- `--name-status` on `check` and `explain`, which reads `git diff --name-status` lines from
  `--stdin` or `--files-from`, so that piped input carries deletions and renames
- paths with the shape of a rule's own `related` file are set aside instead of used as sources, and
  listed in the report; `excludeRelated: false` turns this off
- a JSON Schema for version 3 configs at <https://dills122.github.io/kyn/schema/v3.json>
- reports name the reason for each result, the state of the related file, skipped results, rules
  that matched nothing, and whether the input carried deletions
- an upgrade guide, a page of rule patterns, and documentation examples that the test suite runs

### Changed

- **breaking:** `{name}` in a path template is the text that the glob captures, not the whole file
  stem
- **breaking:** a related file that the change deletes or renames away fails the rule; it used to
  count as a file that never existed. This needs git or `--name-status` input
- **breaking:** JSON, text, SARIF, RDJSON, Checkstyle, `explain` and `--dry-run-resolve` reports
  have new fields and wording; the upgrade guide has the full table
- **breaking:** any flag given twice on `check`, `explain` or `init` is exit 2; the last one used to
  win
- **breaking:** an empty value for `--base`, `--head`, `--files-from`, `--cwd` or `--config` is exit 2
- **breaking:** in git mode, a `--head` that is not the checked-out commit is exit 3
- **breaking:** supplied paths are no longer trimmed or cleaned; blanks at the edges, `.`, `..` and
  empty segments are exit 2. A leading `./`, and `\` on Windows, are still accepted
- **breaking:** a `related` template that uses a variable more than once may not have another
  variable in a segment that holds it
- a source in a plain path list that is not on disk is dropped
- the headline is `NON-BLOCKING`, not `PASS`, when rules failed below the `--fail-on` threshold; the
  exit code is still 0
- sources that share a related file give one result, for example one per Terraform module
- `kyn init` without `--force` refuses any existing entry at the target path, including a dangling
  symlink, and writes the file with mode `0644`. With `--force` it still follows symlinks
- the four `kyn init` presets are rewritten for version 3
- the documentation site has a new look: a real landing page with a live `kyn check` example,
  dark and light themes that follow the system setting, syntax-highlighted examples, and a
  styled 404 page
- release binaries are built with Go 1.27.5; Go 1.22 is still the supported minimum

### Removed

- **breaking:** support for version 1 and version 2 configs
- **breaking:** `kyn config migrate`
- **breaking:** `--fail-on-empty` and `--summary-only` on `kyn explain`

### Fixed

- changed files whose names contain non-ASCII or special characters (`café.go`, `日本語.go`, a name
  with a quote) are read from git literally instead of as quoted, escaped strings, so they match
  rules and exist on disk. Piped status lines need `-c core.quotePath=false`, and a name with a
  quote needs git mode
- a config with several problems reports the same one on every run; it used to vary with Go map
  iteration order
- `--cwd` below the repository root works in git mode; it used to match nothing and pass
- the `api` preset no longer stops with exit 2 when a handler and a service change together

## v0.1.3 - 2026-09-05

### Added

- first-run guidance that leads from reviewing a generated policy through previewing,
  enforcing, and diagnosing it, with shell-safe commands for POSIX shells and PowerShell
- practical installation, CI-adoption, and frontend, Go API, and Terraform recipes on the
  documentation site
- automated WinGet manifest generation for Windows `amd64` and `arm64` archives, while keeping
  the other release channels independent of WinGet credentials
- documented, explicitly unapproved candidates for future related-file policy capabilities

### Changed

- empty change sets pass by default; use `--fail-on-empty` when an empty input must fail
- verbose execution diagnostics are written to stderr so JSON, SARIF, RDJSON, and Checkstyle
  stdout remains machine-readable
- `--summary-only` now emits a genuinely compact JSON object and is limited to text and JSON;
  SARIF, RDJSON, and Checkstyle continue to require per-rule diagnostics
- configuration validation now rejects unsupported or conflicting v1/v2 clauses instead of
  silently accepting policy the evaluator cannot enforce
- ambiguous kin templates that resolve differently across source files now fail with an
  actionable error instead of depending on input order
- release containers use GoReleaser's multi-platform Docker v2 pipeline while preserving the
  version, `latest`, and architecture-specific image tags
- local `make ci` now includes the same lint and minimum-coverage gates enforced by CI
- release validation and publishing use the same pinned GoReleaser version, and CI tests both
  Go 1.22 and the current stable Go toolchain
- release artifacts are compiled with the latest patched stable Go toolchain while `go.mod`
  continues to declare Go 1.22 as Kyn's supported minimum
- live documentation now states the current named-group, change-status, and source-anchored
  evaluation boundaries

### Fixed

- expected-file reports now identify only the missing kin from multi-name assertions instead of
  over-reporting every requested kin
- absolute, parent-traversing, and symlink-escaping changed or resolved kin paths are rejected
  when they leave `--cwd`
- Git repository probes and diffs are bounded by execution time and captured output
- Git-provider failures now return runtime/provider exit code `3`, while invalid config,
  change input, and family resolution return usage/config exit code `2`
- end-to-end Git fixtures are isolated from developer commit-signing configuration
- every command renders multi-line help examples with consistent indentation
- documentation deployment also runs when its workflow or pinned dependencies change

## v0.1.2 - 2026-08-21

### Added

- native installation through `go install github.com/dills122/kyn/cmd/kyn@latest`
- a CI release gate that verifies the canonical Go module path

### Fixed

- corrected the module identity and release linker paths so tagged versions can be fetched and installed by the Go toolchain
- report the embedded module version for binaries installed with `go install`, which do not receive GoReleaser linker metadata

## v0.1.1 - 2026-08-21

### Added

- `kyn version` command and `--version` flag, with version/commit/date stamped via ldflags at build and release time
- LICENSE file (MIT), matching the license already advertised in the README badge
- Homebrew cask (`dills122/tap/kyn`) and Scoop bucket (`dills122/scoop-bucket`) publishing on release
- `.deb`/`.rpm`/`.apk` packages built via nfpm and attached to GitHub Releases, plus an optional free push to a Fury.io repo once `FURY_ACCOUNT`/`FURY_TOKEN` secrets are configured

### Changed

- improved release-note generation with grouped changelog categories and curated release header/footer
- refreshed README structure and visual polish, including a dedicated docs-site link
- added a focused GitHub Pages docs site scaffold for quick-start and CI/reference paths

### CI / Docs

- added GitHub Pages deployment workflow to publish static docs to `gh-pages`
- added strict docs validation in CI via `mkdocs build --strict`
- added release-note authoring guidance for consistent, meaningful changelog entries
- migrated `golangci-lint` config and CI job to v2
- updated `docs/decisions.md` to reflect v2 `if`/`assert`/`actions` rule naming

## v0.1.0 - 2026-04-26

First public release of Kyn.

### Added

- `kyn check` for CI policy enforcement over changed file families
- v1 and v2 config support, including `if` / `assert` / `actions`
- source-anchored family groups and status-aware matching for retained Git paths
- `kyn explain` for per-rule diagnostics
- `kyn init` with starter presets for `web-ui`, `api`, `proto`, and `iac`
- `kyn config migrate --from v1 --to v2`
- text, json, SARIF, reviewdog `rdjson`, and checkstyle reporters
- auto git mode, `--strict-input-mode`, `--summary-only`, and `--dry-run-resolve`
- GitHub Actions CI, release workflow, GoReleaser config, and container packaging
- migration, troubleshooting, CI, release, and preset documentation

### Quality

- deterministic output coverage for CLI and reporter paths
- overall test coverage raised to 85.4%
