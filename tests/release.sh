#!/usr/bin/env bash
set -euo pipefail
GITHUB_OUTPUT=$(mktemp)
export GITHUB_OUTPUT
trap 'rm -f "$GITHUB_OUTPUT"' EXIT
export GITHUB_RUN_NUMBER=17
check() {
  : > "$GITHUB_OUTPUT"
  GITHUB_REF=$1 bash .github/scripts/release-version.sh
  grep -Fxq "version=$2" "$GITHUB_OUTPUT"
}
check refs/heads/main 0.1.17
GITHUB_RUN_ATTEMPT=2 check refs/heads/main 0.1.17
GITHUB_RUN_NUMBER=18 check refs/heads/main 0.1.18
check refs/tags/v1.2.3 1.2.3
for ref in heads/other tags/v0.1.17 tags/v1.2.x tags/v01.2.3 tags/v1.2.3-rc1; do
  if GITHUB_REF=refs/$ref bash .github/scripts/release-version.sh 2>/dev/null; then
    echo "Unexpected release for $ref" >&2
    exit 1
  fi
done
echo 'Release numbering checks passed'
