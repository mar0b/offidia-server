#!/bin/sh
set -eu
engine=${ENGINE:-docker}
scratch=$(mktemp -d)
volume=$("$engine" volume create)
name=offidia-test-$$
url=http://127.0.0.1:18087/offidia.html
cleanup() {
  status=$?
  if [ "$status" -ne 0 ]; then
    "$engine" logs --tail 50 "$name" >&2 || true
  fi
  rm -f "$scratch/document"
  rmdir "$scratch"
  "$engine" rm -f "$name" >/dev/null 2>&1 || true
  "$engine" volume rm "$volume" >/dev/null
}
trap cleanup EXIT
ready() {
  for i in $(seq 1 30); do
    if "$engine" exec "$name" /offidia health 2>/dev/null; then return; fi
    sleep 1
  done
  exit 1
}
start() {
  "$engine" run -d --name "$name" --read-only --cap-drop ALL \
    --security-opt no-new-privileges -p 127.0.0.1:18087:8080 \
    -e OFFIDIA_AUTH=none -v "$volume:/data:Z" "$1"
  ready
}
digest() {
  curl -fsS --max-time 15 "$url" -o "$scratch/document" || return 1
  sha256sum "$scratch/document" | cut -d' ' -f1
}
start "$1"
test "$(digest)" = "$(cut -d' ' -f2 offidia.lock)"
timeout 75 node tests/browser.mjs
saved=$(digest)
test "$saved" != "$(cut -d' ' -f2 offidia.lock)"
"$engine" restart "$name"
ready
actual=$(digest)
test "$actual" = "$saved"
"$engine" stop "$name"
"$engine" rm "$name"
start "$2"
actual=$(digest)
test "$actual" = "$saved"
