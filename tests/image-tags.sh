#!/usr/bin/env bash
set -euo pipefail
script=$PWD/.github/scripts/image-tags.sh
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
cd "$tmp"
export GITHUB_OUTPUT=$tmp/output GITHUB_REF=refs/heads/main GITHUB_RUN_NUMBER=17
image=ghcr.io/mar0b/offidia-server
check() {
  echo "$1 checksum" >offidia.lock
  : > "$GITHUB_OUTPUT"
  bash "$script"
  diff -u - "$GITHUB_OUTPUT" <<EXPECTED
version=$2
tags=$image:main,$image:$2,$image:offidia-$1
EXPECTED
}
check 1.4.326 build-17
GITHUB_RUN_ATTEMPT=2 check 1.4.326 build-17
GITHUB_RUN_NUMBER=18 check 1.4.349 build-18
reject() {
  : > "$GITHUB_OUTPUT"
  if bash "$script"; then exit 1; fi
  test ! -s "$GITHUB_OUTPUT"
}
: > "$GITHUB_OUTPUT"
GITHUB_REF=refs/tags/v1.0.0 bash "$script" > /dev/null
grep -Fxq 'version=v1.0.0' "$GITHUB_OUTPUT"
grep -Fxq "tags=$image:v1.0.0" "$GITHUB_OUTPUT"
GITHUB_REF=refs/tags/v01.0.0 reject
GITHUB_REF=refs/tags/v1.0.0-rc.1 reject
GITHUB_REF=refs/heads/feature reject
GITHUB_RUN_NUMBER=0 reject
echo unknown >offidia.lock
reject
echo 'Image tag checks passed'
