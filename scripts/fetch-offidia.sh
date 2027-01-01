#!/usr/bin/env bash
# Materialize the exact release pinned by the checkout. Never read a live notebook.
set -euo pipefail
lock=${1:-offidia.lock}
dest=${2:-.cache/offidia.html}
read -r version digest extra < "$lock"
if [[ ! $version =~ ^[0-9]+\.[0-9]+\.[0-9]+$ || ! $digest =~ ^[a-f0-9]{64}$ || -n $extra ]]; then
  echo "Invalid offidia release pin in $lock" >&2
  exit 1
fi

verify() {
  [[ $(sha256sum < "$1") == "$digest  -" ]] &&
    grep -Fxq "const APP_VERSION = '$version'" "$1"
}
if [[ -f $dest ]] && verify "$dest" 2>/dev/null; then exit 0; fi
mkdir -p "$(dirname "$dest")"
tmp=$(mktemp "$dest.XXXXXX")
trap 'rm -f "$tmp"' EXIT
curl -fsSL --proto '=https' --connect-timeout 10 --max-time 120 --retry 3 \
  "https://github.com/cr545l/offidia/releases/download/v$version/offidia.html" > "$tmp"
verify "$tmp" || { echo "Checksum or embedded version mismatch for offidia $version" >&2; exit 1; }
mv -f "$tmp" "$dest"
