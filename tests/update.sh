#!/usr/bin/env bash
# Exercise the real updater with small offline release fixtures.
set -euo pipefail
script=$PWD/.github/scripts/update-offidia.sh
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
mkdir "$tmp/scripts"
cp scripts/fetch-offidia.sh "$tmp/scripts/"
cd "$tmp"
export GITHUB_OUTPUT=$tmp/output
cat >curl <<'MOCK'
#!/usr/bin/env bash
case "${!#}" in
  https://api.github.com/repos/cr545l/offidia/releases/latest) cat release.json ;;
  https://github.com/cr545l/offidia/releases/download/v*/offidia.html) cat candidate ;;
  *) exit 1 ;;
esac
MOCK
chmod +x curl
export PATH="$tmp:$PATH"

release() {
  printf "const APP_VERSION = '%s'\n" "$1" > candidate
  digest=$(sha256sum candidate | cut -d' ' -f1)
  jq -n --arg tag "v$1" --arg digest "sha256:$digest" \
    '{tag_name:$tag,draft:false,prerelease:false,assets:[{name:"offidia.html",state:"uploaded",digest:$digest}]}' > release.json
}
reject() {
  if bash "$script" >log 2>&1; then
    echo "Unexpected acceptance of $1" >&2
    exit 1
  fi
  sha256sum --quiet -c snapshot
}

release 1.0.9
echo "1.0.9 $digest" >offidia.lock
release 1.0.10
bash "$script"
grep -Fxq "1.0.10 $digest" offidia.lock
bash scripts/fetch-offidia.sh
cmp candidate .cache/offidia.html
grep -Fxq 'tag=v1.0.10' output
sha256sum offidia.lock .cache/offidia.html output >snapshot
bash "$script"
sha256sum --quiet -c snapshot

release 1.0.9
reject downgrade
release 1.0.11
echo damaged >>candidate
reject 'bad download'
release 1.0.11
sed -i 's/v1.0.11/v1.0.12/' release.json
reject 'wrong embedded version'
release 1.0.11
sed -i 's/"prerelease": false/"prerelease": true/' release.json
reject prerelease
release 1.0.11
sed -i 's/v1.0.11/v1.0.10/' release.json
reject 'republished version'
echo 'Offline updater checks passed'
