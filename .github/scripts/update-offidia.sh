#!/usr/bin/env bash
# Run from the repository root. Only discovery uses "latest".
set -euo pipefail
repo=https://github.com/cr545l/offidia
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
curl -fsSL --retry 3 https://api.github.com/repos/cr545l/offidia/releases/latest > "$tmp/release.json"
tag=$(jq -er 'select(.draft == false and .prerelease == false) | .tag_name' "$tmp/release.json")
[[ $tag =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]
version=${tag#v}
current=$(sed -n 's/^const upstream = "\(.*\)"$/\1/p' main.go)
[[ $current =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]
digest=$(jq -er '[.assets[] | select(.name == "offidia.html" and .state == "uploaded")] | select(length == 1) | .[0].digest' "$tmp/release.json")
[[ $digest =~ ^sha256:[a-f0-9]{64}$ ]]
printf '%s  offidia.html\n' "${digest#sha256:}" > "$tmp/offidia.sha256"
sha256sum -c offidia.sha256
if [[ $version == "$current" ]]; then
  cmp "$tmp/offidia.sha256" offidia.sha256 || { echo "Published checksum changed for $tag" >&2; exit 1; }
  echo "Already at $tag"
  exit 0
fi
printf '%s\n' "$current" "$version" | sort -V -C || { echo "Refusing downgrade to $tag" >&2; exit 1; }
curl -fsSL --retry 3 "$repo/releases/download/$tag/offidia.html" > "$tmp/offidia.html"
(cd "$tmp" && sha256sum -c offidia.sha256)
grep -Fxq "const APP_VERSION = '$version'" "$tmp/offidia.html"
cp "$tmp/offidia.html" "$tmp/offidia.sha256" .
sed -i "s/^const upstream = .*/const upstream = \"$version\"/" main.go
echo "Updated Offidia $current to $version"
if [[ -n ${GITHUB_OUTPUT:-} ]]; then echo "tag=$tag" >> "$GITHUB_OUTPUT"; fi
