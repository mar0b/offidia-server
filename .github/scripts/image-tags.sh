#!/usr/bin/env bash
set -euo pipefail
[[ $GITHUB_REF == refs/heads/main && $GITHUB_RUN_NUMBER =~ ^[1-9][0-9]*$ ]]
editor=$(sed -n 's/^const upstream = "\(.*\)"$/\1/p' main.go)
[[ $editor =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]
version="0.1.$GITHUB_RUN_NUMBER"
image=ghcr.io/mar0b/offidia-server
echo "version=$version" >> "$GITHUB_OUTPUT"
echo "tags=$image:main,$image:$version,$image:offidia-$editor" >> "$GITHUB_OUTPUT"
