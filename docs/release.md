# Release and Installation

This is the maintainer runbook for releasing Kyn: what a release publishes, what to check
before the tag, and how to verify every channel after it. `vX.Y.Z` stands for the release
tag and `X.Y.Z` for the same version without the `v`, which is the form that image tags and
archive names use.

## Release Outputs

Tagged releases publish:

- a Go module installable with `go install github.com/dills122/kyn/cmd/kyn@<version>`
- GitHub release archives for Linux, macOS, and Windows
- `checksums.txt` with SHA256 sums
- GHCR container images
- a Homebrew cask in `dills122/homebrew-tap`
- a Scoop manifest in `dills122/scoop-bucket`
- a WinGet manifest PR from `dills122/winget-pkgs` to `microsoft/winget-pkgs`
- `.deb`, `.rpm`, and `.apk` packages to the public `dsteele` Fury account

## Linux Compatibility

Kyn is built as a static Go binary with `CGO_ENABLED=0`.

That means the Linux release artifacts are intended to work across:

- glibc-based distros such as Debian and Ubuntu
- musl-based distros such as Alpine

CI currently smoke-tests the Linux binary on:

- Debian (`linux/amd64`, `linux/arm64`)
- Alpine (`linux/amd64`, `linux/arm64`)

On each, it also runs `scripts/smoke-v2-config.sh`, which checks how Kyn rejects a version 2
config.

## Container Image

The container image is built from a distroless static base and exposes the CLI as the entrypoint:

```bash
docker run --rm ghcr.io/dills122/kyn:X.Y.Z --help
```

The distroless image does not include Git. Run Git on the host, pipe its status lines to
Kyn, and mount the repository so that Kyn can read the config and see which files exist:

```bash
set -eo pipefail
git -c core.quotePath=false diff --relative --name-status -M origin/main...HEAD |
  docker run --rm -i \
    -v "$PWD:/work:ro" \
    -w /work \
    ghcr.io/dills122/kyn:X.Y.Z \
    check -c kyn.config.yaml --stdin --name-status
```

- A file name containing `"` needs Git mode, with Git and Kyn installed together: Git
  quotes the name in its status lines, and Kyn rejects a quoted name.
- The job needs the base with history (`fetch-depth: 0`).

The [CI guide](site/ci.md#container-job) explains what each part of the command protects.
The `container-acceptance` CI job runs that guide's command against a real image.

## Installing a Release Binary

With Go 1.22 or newer, install a released version directly from the module:

```bash
go install github.com/dills122/kyn/cmd/kyn@latest
```

Use an explicit tag such as `@vX.Y.Z` for reproducible installation. This path
depends on `go.mod` declaring the public repository as the canonical module path;
the `make module-path` release gate prevents that identity from drifting.

To install a prebuilt archive instead:

```bash
VERSION=X.Y.Z
OS=darwin
ARCH=arm64
ARCHIVE="kyn_${VERSION}_${OS}_${ARCH}.tar.gz"

curl -LO "https://github.com/dills122/kyn/releases/download/v${VERSION}/${ARCHIVE}"
curl -LO "https://github.com/dills122/kyn/releases/download/v${VERSION}/checksums.txt"
grep "  ${ARCHIVE}$" checksums.txt | shasum -a 256 -c -

tar -xzf "${ARCHIVE}"
./kyn --help
```

On Linux, replace `shasum -a 256` with `sha256sum`. Filtering the checksum
manifest to the downloaded archive avoids false failures for release assets
that are not present locally.

## Pre-Tag Checklist

Run the complete release gate from the release-preparation branch before merging:

```bash
make ci
goreleaser check
GITHUB_REPOSITORY_OWNER=dills122 goreleaser release --snapshot --clean
uvx --with-requirements requirements-docs.txt \
  mkdocs build --strict --site-dir "$(mktemp -d)"
actionlint .github/workflows/*.yml
git diff --check origin/main...HEAD
```

The snapshot must contain macOS, Linux, and Windows archives, `checksums.txt`, and
DEB, RPM, and APK packages. Snapshot mode must not publish a GitHub release, package,
container, tap, bucket, or catalog pull request. It does not render the changelog either;
`TestReleaseNoteGroups` in `e2e/` checks how commit subjects are grouped.

Run the smoke test on the snapshot's binary for this machine, under `dist/`:

```bash
scripts/smoke-v2-config.sh dist/PATH_TO_BINARY/kyn
```

Before tagging, also confirm:

- the version and date are closed in `CHANGELOG.md`, and the matching release-notes page
  describes upgrade-impacting behavior;
- `extra.release` in `mkdocs.yml` names the new version and its release-notes page.
  `TestDocsVersionPins` then requires the same version in every pinned example;
- the release header in `.goreleaser.yml` fits this release (see
  [After the release](#after-the-release));
- any upgrade guidance linked from the release header is already published;
- a breaking change that is squash-merged has `!` in its PR title, such as `feat!:`. The
  release notes list commit subjects, and only a `!` puts one under Breaking changes;
- the candidate PR is merged, required `main` checks are green, and local `main` exactly
  matches `origin/main` with no working-tree changes;
- the release workflow pins the latest patched stable Go toolchain (1.27.5 on
  2026-12-25). Check the official Go release history and vulnerability database, and change
  the pin in the workflow and in `TestReleaseWorkflowUsesStableGoToolchain` together.
  `go.mod` declares the supported minimum and must not select the release compiler;
- no `vX.Y.Z` tag or GitHub release already exists;
- `TAP_GITHUB_TOKEN`, `FURY_ACCOUNT`, and `FURY_TOKEN` are configured, and
  `WINGET_GITHUB_TOKEN` is configured if this release should open a WinGet PR;
- the unsigned-repository warning for Fury in the installation guide is still accurate.

GitHub does not reveal secret values after they are stored. Confirm their presence and least
required access without copying credentials into logs or issue comments.

## Creating a Release

Releases are driven by Git tags.

Merge the release-preparation pull request and wait for every required
`main` check to pass. Then create the tag from the exact, clean `origin/main` commit:

```bash
git fetch --prune origin
git checkout main
git pull --ff-only origin main
test -z "$(git status --porcelain)"
test "$(git rev-parse HEAD)" = "$(git rev-parse origin/main)"
git tag vX.Y.Z
git push origin vX.Y.Z
```

Do not tag the release branch or move an existing published tag.

The release workflow uses GoReleaser to:

- build archives
- generate checksums
- publish GitHub release artifacts
- publish GHCR images and manifests
- update the Homebrew tap
- update the Scoop bucket
- generate WinGet manifests and open a community-catalog pull request when the
  WinGet token is configured

After GoReleaser succeeds, a separate job downloads the Linux packages from the
GitHub release and publishes them to Fury. Keeping Fury separate makes a failed
upload retryable without rebuilding or republishing an existing release.

## Post-Release Verification

Treat the release as complete only after checking every channel. First confirm that
the Release workflow completed and that the GitHub release has six archives, DEB, RPM
and APK packages for two architectures, and `checksums.txt`.

Then work through the table, one row per channel of the
[installation guide](site/install.md). In each row:

1. Install Kyn on a machine or in a container that has no other `kyn` on its `PATH`.
2. Run the version command. It must report the new version. `go install` builds report it
   with a leading `v`.
3. Run the smoke test from a checkout of the tag. It gives Kyn a version 2 config and
   requires exit 2, empty stdout, and the message that tells an upgrader what to do. It
   prints `ok:` and exits 0, or prints what differed and exits 1.

| Channel | Install | Version | Version 2 config smoke test |
| --- | --- | --- | --- |
| Homebrew, macOS | `brew tap dills122/tap`, then `brew install --cask dills122/tap/kyn` | `kyn --version` | `scripts/smoke-v2-config.sh kyn` |
| Homebrew, Linux | `brew tap dills122/tap`, then `brew install --cask dills122/tap/kyn` | `kyn --version` | `scripts/smoke-v2-config.sh kyn` |
| Go, pinned | `go install github.com/dills122/kyn/cmd/kyn@vX.Y.Z` | `kyn --version` | `scripts/smoke-v2-config.sh kyn` |
| Go, latest | `go install github.com/dills122/kyn/cmd/kyn@latest` | `kyn --version` | `scripts/smoke-v2-config.sh kyn` |
| Scoop | `scoop bucket add dills122 https://github.com/dills122/scoop-bucket`, then `scoop install kyn` | `kyn --version` | PowerShell form, below |
| WinGet | `winget install --id DylanSteele.Kyn --exact` | `kyn --version` | PowerShell form, below |
| GHCR, `X.Y.Z` | `docker pull ghcr.io/dills122/kyn:X.Y.Z` | `docker run --rm ghcr.io/dills122/kyn:X.Y.Z --version` | `scripts/smoke-v2-config.sh --image ghcr.io/dills122/kyn:X.Y.Z` |
| GHCR, `X.Y.Z-amd64` | `docker pull ghcr.io/dills122/kyn:X.Y.Z-amd64` | `docker run --rm ghcr.io/dills122/kyn:X.Y.Z-amd64 --version` | `scripts/smoke-v2-config.sh --image ghcr.io/dills122/kyn:X.Y.Z-amd64` |
| GHCR, `X.Y.Z-arm64` | `docker pull ghcr.io/dills122/kyn:X.Y.Z-arm64` | `docker run --rm ghcr.io/dills122/kyn:X.Y.Z-arm64 --version` | `scripts/smoke-v2-config.sh --image ghcr.io/dills122/kyn:X.Y.Z-arm64` |
| Release archive | [Download it and verify its checksum](#installing-a-release-binary) | `./kyn --version` | `scripts/smoke-v2-config.sh /path/to/kyn` |
| Fury APT | [Add the repository](site/install.md#debian-and-ubuntu), then `apt-get install -y kyn` | `kyn --version` | `sh scripts/smoke-v2-config.sh kyn` |
| Fury DNF | [Add the repository](site/install.md#fedora-and-rhel), then `dnf install -y kyn` | `kyn --version` | `sh scripts/smoke-v2-config.sh kyn` |
| Fury APK | [Add the repository](site/install.md#alpine), then `apk add --allow-untrusted kyn` | `kyn --version` | `sh scripts/smoke-v2-config.sh kyn` |

Notes on the rows:

- **Windows.** The PowerShell form of the smoke test is:

  ```powershell
  powershell -ExecutionPolicy Bypass -File scripts\smoke-v2-config.ps1 kyn
  ```

- **WinGet.** Microsoft reviews each new version, so until the catalog pull request is
  merged, `winget` installs the previous release. On release day, confirm that the pull
  request was opened; come back to this row when it is merged.
- **`@latest`.** The Go module proxy can serve the previous version for a while after the
  tag is pushed. It can also briefly cache "not found" for the pinned `@vX.Y.Z` if that
  version is requested before the tag exists. Retry later rather than changing anything.
- **Container images.** To run an image of the other architecture, set
  `DOCKER_DEFAULT_PLATFORM` (`linux/amd64` or `linux/arm64`) for all three commands. The
  smoke test never pulls, so run `docker pull` first. The unpinned `latest` tag must have
  the same digest as `X.Y.Z`.
- **Fury.** The packages can be checked in throwaway containers. Mount the scripts, and
  leave `sudo` out of the installation commands:

  ```bash
  docker run --rm -it -v "$PWD/scripts:/scripts:ro" debian:stable-slim
  docker run --rm -it -v "$PWD/scripts:/scripts:ro" fedora:latest
  docker run --rm -it -v "$PWD/scripts:/scripts:ro" alpine:latest
  ```

  Inside, the script is `/scripts/smoke-v2-config.sh`.

### After the release

When the checks pass:

- change wording such as "prepared" to "verified" on the release page, and record the
  verification date;
- restore a neutral release header in `.goreleaser.yml` if this release's header carried a
  notice of its own. Keep the notice on the published release and its documentation page.

## Failure and Recovery

- Do not blindly rerun a failed GoReleaser job. First inspect the GitHub release and every
  configured external channel to determine what was already published. If nothing was created,
  GitHub's **Re-run failed jobs** action is safe; if any asset or channel was published, do not
  rerun the whole GoReleaser job against the same immutable tag.
- If only Fury fails, use the retry procedure below; it reuses the existing GitHub release
  packages and does not republish other channels.
- If GoReleaser partially publishes otherwise valid artifacts, preserve the tag and release,
  record the affected channels, and repair only a channel with a documented, channel-specific
  procedure. If no such procedure exists, publish the correction in the next patch release.
- If a source, archive, checksum, or already-published package is wrong, do not overwrite the
  immutable release artifacts. Document the affected channel, fix forward on `main`, and publish
  the next patch version.
- If external package-manager review is delayed, keep the GitHub release available and document
  the delayed channel rather than rebuilding the same version.

### Recover a missing package manifest

Use this procedure only for a published release with intact assets when the package
format and install instructions are unchanged. Work on the failed channels only.

1. Check the tag, the release workflow log, the current package versions and any
   open WinGet submission. Stop if another release has superseded this version.
2. Download the archives and `checksums.txt` from the existing GitHub release.
   Verify every archive against the checksum file and the asset digests on GitHub.
   Check the archive paths and architectures against the published manifest.
3. Start with the previous generated manifest for each missing channel. Keep the
   install directives intact and change only the release and schema metadata below.
   Review the diff and recheck the current revision before publishing. Never force an update.

   - **Homebrew** — In `dills122/homebrew-tap`, update `Casks/kyn.rb` on `main`.
     Set the version without the leading `v` and the four SHA-256 values for
     the macOS and Linux archives on Intel and ARM.
   - **Scoop** — In `dills122/scoop-bucket`, update `kyn.json` on `main`. Set
     the version and the Windows zip URLs and hashes for `64bit` and `arm64`.
   - **WinGet** — Create a new branch in `dills122/winget-pkgs` from the
     upstream `master` commit. Add a new directory under
     `manifests/d/DylanSteele/Kyn/` named for the version without the `v`.
     Update the version in all three manifests, the release date and notes URL,
     and the x64 and ARM64 installer URLs and hashes. Check the schema version and
     header URLs against the current catalog submission guidelines. Validate with
     `winget validate --manifest <directory>`. Open one PR to
     `microsoft/winget-pkgs` and track it until the catalog has the version.
4. Read back each published manifest and perform the corresponding
   [installation checks](#post-release-verification). Record pending catalog
   approval separately from a successful local manifest test.

If the Fury job was skipped, first confirm that none of the packages was uploaded,
then follow [Retry a Fury Upload](#retry-a-fury-upload).

## Package Manager Credentials

Configure these repository secrets under **Settings > Secrets and variables >
Actions**:

- `TAP_GITHUB_TOKEN`: a fine-grained GitHub personal access token with
  `Contents: Read and write` access to `dills122/homebrew-tap` and
  `dills122/scoop-bucket`.
- `WINGET_GITHUB_TOKEN`: a GitHub personal access token that can push version
  branches to the public `dills122/winget-pkgs` fork and open pull requests
  against `microsoft/winget-pkgs`. Keep this separate from the release
  repository's default `GITHUB_TOKEN`, which cannot write across repositories.
- `FURY_ACCOUNT`: the exact Fury account username from the account's push URL.
- `FURY_TOKEN`: an upload-capable token assigned to that Fury account. A
  read-only deploy token cannot publish packages.

The Fury API authenticates with `FURY_ACCOUNT:FURY_TOKEN` and publishes to the
account named by `FURY_ACCOUNT`. A `403` response means that token is not allowed
to upload to that account; recreate an upload-capable token or correct the
account username.

## WinGet Publishing

The permanent package identifier is `DylanSteele.Kyn`. The one-time setup is:

1. Fork `microsoft/winget-pkgs` to `dills122/winget-pkgs`.
2. Add the fork/PR-capable token as the `WINGET_GITHUB_TOKEN` repository secret.

The package was admitted to the community catalog on 2026-10-22
([microsoft/winget-pkgs#430084](https://github.com/microsoft/winget-pkgs/pull/430084)).
Each new version still needs its own catalog pull request.

On each stable tag, GoReleaser generates portable manifests from the Windows
`amd64` and `arm64` zip archives, pushes a version-specific branch to the fork,
and opens a pull request against Microsoft's `master` branch. If the secret is
absent, the other release channels continue and only the WinGet upload is
skipped. Microsoft validates each manifest and installer and may conduct a
manual review before the version appears in the community catalog, so WinGet can
lag behind the other channels.

## Retry a Fury Upload

Do not create a new version tag just to retry Fury. In GitHub:

1. Open **Actions > Release**.
2. Choose **Run workflow**.
3. Enter the existing release tag, `vX.Y.Z`.
4. Run the workflow.

The manual run downloads the existing `.deb`, `.rpm`, and `.apk` release assets
and publishes only those packages to Fury.

## Fury Repositories

The public repositories are:

- APT: `https://apt.fury.io/dsteele/`
- YUM/DNF: `https://yum.fury.io/dsteele/`
- Alpine: `https://alpine.fury.io/dsteele/`

Repository signing is not configured yet, so clients must explicitly trust these
repositories. The [installation guide](site/install.md#fury-linux-repositories) has the
commands and states that tradeoff.
