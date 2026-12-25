#!/bin/sh
# Check that an installed kyn rejects a version 2 config with the documented
# exit code and message. docs/release.md runs it on every release channel.
#
#   scripts/smoke-v2-config.sh kyn
#   scripts/smoke-v2-config.sh ./bin/kyn
#   scripts/smoke-v2-config.sh --image ghcr.io/OWNER/kyn:TAG
#
# It is POSIX sh, so it also runs inside Debian, Fedora and Alpine containers.
# Pull an image first: the script does not, so that nothing but kyn writes to
# stderr. For an image of another architecture, set DOCKER_DEFAULT_PLATFORM.
# scripts/smoke-v2-config.ps1 is the same check for Windows.
set -eu

want='invalid config: kyn.config.yaml:1:1: this kyn reads config version 3; the file says 2; run a kyn release that reads version 2'

usage() {
  echo "usage: $0 <kyn command> | --image <ref>" >&2
  exit 64
}

image=
case "$#:${1-}" in
2:--image) image=$2 ;;
1:-* | 1:) usage ;;
1:*) ;;
*) usage ;;
esac

# The check runs in another directory, so make a relative path absolute.
kyn=$1
case "$kyn" in
/*) ;;
*/*) kyn=$PWD/$kyn ;;
esac

tmp=$(mktemp -d)
cleanup() {
  rm -f "$tmp/work/kyn.config.yaml" "$tmp/stdout" "$tmp/stderr"
  rmdir "$tmp/work" "$tmp"
}
trap cleanup EXIT

mkdir "$tmp/work"
# A config that v0.1.3 accepts.
cat >"$tmp/work/kyn.config.yaml" <<'CONFIG'
version: 2

families:
  - id: go-handler
    groups:
      source:
        include:
          - "internal/**/*_handler.go"
    kin:
      test: "{dir}/{name}_test.go"

rules:
  - id: handler-tests-sync
    family: go-handler
    severity: error
    if:
      changedAny: [source]
    assert:
      kinChanged: [test]
    message: "Handler changed but its test did not."
CONFIG
# The image runs as a non-root user, which must be able to read the mount.
chmod 755 "$tmp/work"
chmod 644 "$tmp/work/kyn.config.yaml"

set -- check -c kyn.config.yaml --files internal/order/order_handler.go
code=0
if [ -n "$image" ]; then
  docker run --rm --pull=never -v "$tmp/work:/work:ro" -w /work "$image" "$@" \
    >"$tmp/stdout" 2>"$tmp/stderr" || code=$?
else
  (cd "$tmp/work" && "$kyn" "$@") >"$tmp/stdout" 2>"$tmp/stderr" || code=$?
fi

if [ "$code" -ne 2 ] || [ -s "$tmp/stdout" ] || [ "$(cat "$tmp/stderr")" != "$want" ]; then
  {
    echo "FAILED: ${image:-$kyn} does not reject a version 2 config as documented"
    echo "want exit 2, empty stdout, and on stderr:"
    echo "$want"
    echo "got exit $code"
    echo "--- stdout ---"
    cat "$tmp/stdout"
    echo "--- stderr ---"
    cat "$tmp/stderr"
  } >&2
  exit 1
fi
echo "ok: ${image:-$kyn} rejects a version 2 config with exit 2"
