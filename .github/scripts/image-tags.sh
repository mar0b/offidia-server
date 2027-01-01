#!/usr/bin/env bash
set -euo pipefail
image=ghcr.io/mar0b/offidia-server
read -r editor _ < offidia.lock
[[ $editor =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]

if [[ $GITHUB_REF == refs/heads/main ]]; then
  [[ $GITHUB_RUN_NUMBER =~ ^[1-9][0-9]*$ ]]
  version="build-$GITHUB_RUN_NUMBER"
  tags="$image:main,$image:$version,$image:offidia-$editor"
elif [[ $GITHUB_REF =~ ^refs/tags/v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]]; then
  version=${GITHUB_REF#refs/tags/}
  tags="$image:$version"
else
  echo 'Expected main or a stable vMAJOR.MINOR.PATCH tag' >&2
  exit 1
fi
echo "version=$version" >> "$GITHUB_OUTPUT"
echo "tags=$tags" >> "$GITHUB_OUTPUT"
