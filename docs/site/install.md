# Install Kyn

Kyn is a single executable. Choose the channel that fits how your machine or CI
environment already manages tools.

## Recommended by platform

| Environment | Recommended channel | Why |
| --- | --- | --- |
| macOS | Homebrew | Native upgrades and both Apple Silicon and Intel support |
| Linux with Homebrew | Homebrew | Native upgrades on `amd64` and `arm64` |
| Linux with Go 1.22+ | Pinned `go install` | Simple, reproducible, and does not add a repository |
| Windows | Scoop or WinGet | Native upgrades; Scoop usually has a new release first |
| Container CI | Pinned GHCR image | No host installation and an immutable version tag |
| Locked-down environment | Checksummed GitHub Release | Inspect and verify the exact artifact before installation |

!!! tip "Pin releases in CI"
    Examples below use v0.2.0. Replace it when you intentionally upgrade. Avoid `latest`
    in reproducible jobs.

!!! warning "Upgrading from an older release"
    v0.2.0 reads only `version: 3` configs and exits 2 on an older one. Before you
    upgrade, read [Upgrade to v0.2.0](upgrade.md). It also says how to stay on the older
    release in each channel.

## Homebrew

Recommended for macOS and for Linux machines that already use Homebrew:

```bash
brew tap dills122/tap
brew install --cask dills122/tap/kyn
kyn --version
```

Upgrade later with:

```bash
brew upgrade --cask dills122/tap/kyn
```

Kyn's tap contains release archives for macOS and Linux on both `amd64` and
`arm64`.

## Go toolchain

With Go 1.22 or newer:

```bash
go install github.com/dills122/kyn/cmd/kyn@v0.2.0
kyn --version
```

Go places the binary in `GOBIN`, or `GOPATH/bin` when `GOBIN` is unset.
Put that directory on your `PATH`. Use `@latest` only when you deliberately
want the newest release.

## Windows

### Scoop

```powershell
scoop bucket add dills122 https://github.com/dills122/scoop-bucket
scoop install kyn
kyn --version
```

Upgrade with `scoop update kyn`.

### WinGet

Kyn is in the WinGet community catalog as `DylanSteele.Kyn`:

```powershell
winget install --id DylanSteele.Kyn --exact
kyn --version
```

Upgrade with `winget upgrade --id DylanSteele.Kyn --exact`. Microsoft reviews
each new version before it appears in the catalog, so WinGet can lag behind a
release. If you need the new version sooner, use Scoop or a Windows zip from
GitHub Releases.

## Container image (GitHub Packages / GHCR)

[GitHub Container Registry](https://github.com/dills122/kyn/pkgs/container/kyn)
publishes Linux images for `amd64` and `arm64`:

```bash
docker pull ghcr.io/dills122/kyn:0.2.0
docker run --rm ghcr.io/dills122/kyn:0.2.0 --version
```

The image is deliberately minimal and does not contain Git. To check a
repository, run Git on the host, pipe its status lines to Kyn, and mount the
repository so that Kyn can read the config and see which files exist. Run this
from the repository root:

```bash
set -eo pipefail
git -c core.quotePath=false diff --relative --name-status -M origin/main...HEAD |
  docker run --rm -i \
    -v "$PWD:/work:ro" \
    -w /work \
    ghcr.io/dills122/kyn:0.2.0 \
    check -c kyn.config.yaml --stdin --name-status
```

- A file name containing `"` needs [Git mode](ci.md#4-check-out-the-head-with-history),
  with Git and Kyn installed together: Git quotes the name in its status lines,
  and Kyn rejects a quoted name.
- The checkout needs the base with history. In CI, use `fetch-depth: 0`.

Keep `set -eo pipefail`, `-i` and both `--name-status` flags. The
[container job](ci.md#container-job) in the CI guide explains what each one
protects.

## GitHub Release archives

Every [GitHub Release](https://github.com/dills122/kyn/releases/latest) includes:

- `.tar.gz` archives for macOS and Linux on `amd64` and `arm64`
- `.zip` archives for Windows on `amd64` and `arm64`
- DEB, RPM, and APK packages
- `checksums.txt` with SHA-256 hashes

Download the archive and `checksums.txt`, then verify the exact filename:

```bash
VERSION=0.2.0
OS=darwin
ARCH=arm64
ARCHIVE="kyn_${VERSION}_${OS}_${ARCH}.tar.gz"

curl -LO "https://github.com/dills122/kyn/releases/download/v${VERSION}/${ARCHIVE}"
curl -LO "https://github.com/dills122/kyn/releases/download/v${VERSION}/checksums.txt"
grep "  ${ARCHIVE}$" checksums.txt | shasum -a 256 -c -

tar -xzf "${ARCHIVE}"
sudo install -m 0755 kyn /usr/local/bin/kyn
kyn --version
```

On Linux, replace `shasum -a 256` with `sha256sum` when needed. On Windows,
use `Get-FileHash -Algorithm SHA256` and compare the result with
`checksums.txt`.

## Fury Linux repositories

Fury provides APT, DNF/YUM, and Alpine packages under the public `dsteele`
account. The repositories are currently unsigned, so these commands explicitly
trust them. Prefer a checksummed GitHub Release if your environment requires
signed repository metadata.

### Debian and Ubuntu

```bash
sudo apt-get update
sudo apt-get install -y ca-certificates
echo 'deb [trusted=yes] https://apt.fury.io/dsteele/ * *' \
  | sudo tee /etc/apt/sources.list.d/kyn-fury.list >/dev/null
sudo apt-get update
sudo apt-get install -y kyn
kyn --version
```

### Fedora and RHEL

```bash
sudo tee /etc/yum.repos.d/kyn-fury.repo >/dev/null <<'EOF'
[fury-kyn]
name=Gemfury Kyn
baseurl=https://yum.fury.io/dsteele/
enabled=1
gpgcheck=0
EOF
sudo dnf install -y kyn
kyn --version
```

### Alpine

```bash
echo 'https://alpine.fury.io/dsteele/' \
  | sudo tee -a /etc/apk/repositories >/dev/null
sudo apk update --allow-untrusted
sudo apk add --allow-untrusted kyn
kyn --version
```

## Build the current checkout

This is for contributors. It does not install an immutable release:

```bash
go build -o ./bin/kyn ./cmd/kyn
./bin/kyn --version
```
