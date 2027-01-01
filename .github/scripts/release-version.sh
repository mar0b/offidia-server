#!/usr/bin/env bash
# Reserve 0.1.x for CI. A retry of the same workflow keeps its number.
set -euo pipefail
case "$GITHUB_REF" in
  refs/heads/main)
    [[ $GITHUB_RUN_NUMBER =~ ^[1-9][0-9]*$ ]]
    version="0.1.$GITHUB_RUN_NUMBER"
    ;;
  refs/tags/v*)
    version=${GITHUB_REF#refs/tags/v}
    [[ $version =~ ^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]]
    [[ $version != 0.1.* ]] || { echo "0.1.x is reserved for automatic releases" >&2; exit 1; }
    ;;
  *) exit 1 ;;
esac
echo "version=$version" >> "$GITHUB_OUTPUT"
