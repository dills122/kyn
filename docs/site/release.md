# Release Operations

This page is for Kyn maintainers. To install Kyn, use the
[installation guide](install.md).

Releases publish:

- A Go module installable with `go install`
- Multi-OS archives
- SHA256 checksums
- GHCR images
- A Homebrew cask and Scoop manifest
- A WinGet community-catalog manifest PR, which Microsoft reviews before the version appears
- DEB, RPM, and APK packages in the public `dsteele` Fury repositories

Releases are tag-driven:

```bash
git tag vX.Y.Z
git push origin vX.Y.Z
```

Every release has a page with its highlights and compatibility notes, under **Release notes**
in this section's navigation. The
[latest GitHub release](https://github.com/dills122/kyn/releases/latest) links to its page.

The workflow updates Homebrew and Scoop, opens a WinGet catalog PR when its
token is configured, publishes GHCR images and GitHub assets, then uploads Linux
packages to Fury. Afterwards, every channel is installed once and checked, including how
the new version rejects a config of an older format.

See the repository
[release runbook](https://github.com/dills122/kyn/blob/main/docs/release.md) for
credentials, retry behavior, and channel verification.
