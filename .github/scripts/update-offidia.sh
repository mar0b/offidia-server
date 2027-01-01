#!/usr/bin/env bash
# Run from the repository root. Only discovery uses "latest".
set -euo pipefail
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
curl -fsSL --connect-timeout 10 --max-time 30 --retry 3 https://api.github.com/repos/cr545l/offidia/releases/latest > "$tmp/release.json"
tag=$(jq -er 'select(.draft == false and .prerelease == false) | .tag_name' "$tmp/release.json")
[[ $tag =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]
version=${tag#v}
read -r current checksum < offidia.lock
[[ $current =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]
digest=$(jq -er '[.assets[] | select(.name == "offidia.html" and .state == "uploaded")] | select(length == 1) | .[0].digest' "$tmp/release.json")
[[ $digest =~ ^sha256:[a-f0-9]{64}$ ]]
if [[ $version == "$current" ]]; then
  [[ $digest == "sha256:$checksum" ]] || { echo "Published checksum changed for $tag" >&2; exit 1; }
  echo "Already at $tag"
  exit 0
fi
printf '%s\n' "$current" "$version" | sort -V -C || { echo "Refusing downgrade to $tag" >&2; exit 1; }
printf '%s %s\n' "$version" "${digest#sha256:}" > "$tmp/offidia.lock"
bash scripts/fetch-offidia.sh "$tmp/offidia.lock" "$tmp/offidia.html"
cp "$tmp/offidia.lock" offidia.lock
echo "Updated offidia $current to $version"
if [[ -n ${GITHUB_OUTPUT:-} ]]; then echo "tag=$tag" >> "$GITHUB_OUTPUT"; fi
