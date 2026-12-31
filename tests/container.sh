#!/bin/sh
set -eu
engine=${ENGINE:-docker}
volume=$("$engine" volume create)
name=offidia-test-$$
url=http://127.0.0.1:18087/offidia.html
cleanup() {
  "$engine" rm -f "$name" >/dev/null 2>&1 || true
  "$engine" volume rm "$volume" >/dev/null
}
trap cleanup EXIT
ready() {
  for i in $(seq 1 30); do
    if "$engine" exec "$name" /offidia health 2>/dev/null; then return; fi
    sleep 1
  done
  "$engine" logs "$name"
  exit 1
}
start() {
  "$engine" run -d --name "$name" --read-only --cap-drop ALL \
    --security-opt no-new-privileges -p 127.0.0.1:18087:8080 \
    -e OFFIDIA_AUTH=none -v "$volume:/data:Z" "$1"
  ready
}
digest() { curl -fsS "$url" | sha256sum | cut -d' ' -f1; }
start "$1"
test "$(digest)" = "$(cut -d' ' -f1 offidia.sha256)"
timeout 75 node tests/browser.mjs
saved=$(digest)
test "$saved" != "$(cut -d' ' -f1 offidia.sha256)"
"$engine" restart "$name"
ready
test "$(digest)" = "$saved"
"$engine" stop "$name"
"$engine" rm "$name"
start "$2"
test "$(digest)" = "$saved"
