#!/usr/bin/env bash
# Run internal/frames/framesmcp against nebari-frames' real MCP handler: the
# Frames server built at a pinned commit, in dev mode (no token check), with its
# dev fixture. The input schemas Frames lists for list_frames and get_frame must
# equal framesmcp's static ones, and a list_frames forwarded through framesmcp's
# client must work.
#
# Frames runs in dev mode with authentication off and listens on every
# interface, so the server and the test run in their own network namespace
# (unshare --user --net), where only loopback exists. Nothing is reachable from
# outside, and the namespace goes away with the script.
#
# The pinned commit is built in a fresh temporary repository: the script
# never checks out, resets, stashes, cleans or builds in a NEBARI_FRAMES_DIR
# checkout, so a working tree with uncommitted changes is left as it is.
#
# NEBARI_FRAMES_DIR: a nebari-frames clone to take the pinned commit from
#   (read only). Without it, or when the commit is not there, it is fetched
#   from GitHub.
# FRAMES_REF: the nebari-frames commit to test against (defaults to the pin).
#
# Needs git, go, curl, unshare and ip (Linux, with unprivileged user namespaces).
#
# Usage: scripts/test/frames-integration.sh
set -euo pipefail

# The nebari-frames commit framesmcp's schemas are mirrored from: main at
# ae0718e (2026-12). It has list_frames and get_frame (name, version, source)
# in backend/internal/mcp/resources.go and OIDC_MCP_AUDIENCE in
# backend/cmd/server/main.go. Run this script whenever this pin moves (Q55):
# CI only vets the frames build tag and never runs the test.
FRAMES_REF="${FRAMES_REF:-ae0718eaad20c19aa8f07adf53f0ba419936c5a2}"
FRAMES_REPO="https://github.com/nebari-dev/nebari-frames"

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
tmp="$(mktemp -d)"
cleanup() { rm -rf "$tmp"; }
trap cleanup EXIT

fail() { echo "FRAMES INTEGRATION FAIL: $*" >&2; exit 1; }

for tool in git go unshare ip curl; do
  command -v "$tool" >/dev/null || fail "$tool is not installed"
done
unshare --user --map-root-user --net true 2>/dev/null \
  || fail "cannot make a user and network namespace (unshare --user --net); Frames must not run in dev mode on a shared network"

echo "== fetch nebari-frames $FRAMES_REF"
src="$tmp/nebari-frames"
git init -q "$src"
from="$FRAMES_REPO"
if [ -n "${NEBARI_FRAMES_DIR:-}" ] && git -C "$NEBARI_FRAMES_DIR" cat-file -e "$FRAMES_REF^{commit}" 2>/dev/null; then
  # A clone's objects, read only; its working tree and refs are not touched.
  from="$(cd "$NEBARI_FRAMES_DIR" && pwd)"
fi
git -C "$src" fetch -q --depth 1 "$from" "$FRAMES_REF" \
  || fail "cannot fetch $FRAMES_REF from $from"
git -C "$src" checkout -q --detach FETCH_HEAD
[ "$(git -C "$src" rev-parse HEAD)" = "$(git -C "$src" rev-parse "$FRAMES_REF^{commit}")" ] \
  || fail "fetched commit is not $FRAMES_REF"
grep -q '"list_frames"' "$src/backend/internal/mcp/resources.go" \
  && grep -q '"get_frame"' "$src/backend/internal/mcp/resources.go" \
  || fail "nebari-frames $FRAMES_REF has no list_frames and get_frame MCP tools"
grep -q 'OIDC_MCP_AUDIENCE' "$src/backend/cmd/server/main.go" \
  || fail "nebari-frames $FRAMES_REF has no OIDC_MCP_AUDIENCE setting"

echo "== build"
(cd "$src" && CGO_ENABLED=0 go build -o "$tmp/frames-server" ./backend/cmd/server) \
  || fail "nebari-frames does not build"
# Build the test now, while the network is there; in the namespace go only
# reads its caches (GOPROXY=off).
(cd "$root" && go test -tags frames -count=1 -run '^$' ./internal/frames/framesmcp/ >/dev/null) \
  || fail "the framesmcp test does not build"

echo "== run Frames (dev mode, loopback only) and go test"
PORT=18080
export PORT FRAMES_DEV_MODE=true DB_PATH="$tmp/frames.db" \
  SEED_ORG_SLUG=dev-org SEED_ORG_DISPLAY_NAME="Dev Org" SEED_ADMIN_SUB=dev-user SEED_DEV_FIXTURE=true \
  FRAMES_URL="http://127.0.0.1:$PORT" tmp root
unshare --user --map-root-user --net bash -euo pipefail -c '
  ip link set lo up
  "$tmp/frames-server" >"$tmp/frames.log" 2>&1 &
  pid=$!
  trap "kill $pid 2>/dev/null || true" EXIT
  for _ in $(seq 60); do
    # Any status from /mcp means the server is up (it answers a GET with 4xx).
    code="$(curl -s -o /dev/null -w "%{http_code}" "$FRAMES_URL/mcp" || true)"
    [ "$code" != 000 ] && break
    kill -0 "$pid" 2>/dev/null || { cat "$tmp/frames.log" >&2; echo "FRAMES INTEGRATION FAIL: Frames exited" >&2; exit 1; }
    sleep 0.5
  done
  [ "$code" != 000 ] || { cat "$tmp/frames.log" >&2; echo "FRAMES INTEGRATION FAIL: Frames did not start" >&2; exit 1; }
  cd "$root"
  GOPROXY=off go test -tags frames -count=1 -v -run Integration ./internal/frames/framesmcp/ \
    || { cat "$tmp/frames.log" >&2; exit 1; }
'
