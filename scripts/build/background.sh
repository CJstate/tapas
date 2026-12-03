#!/bin/sh
# Run a command in the background across CI steps, then wait for it with
# its output shown, failing as it failed. Files go to $RUNNER_TEMP (or
# $TMPDIR): <name>.log, <name>.pid and, once it ends, <name>.status.
#
# Usage: scripts/build/background.sh start <name> <command> [args...]
#        scripts/build/background.sh wait <name>
set -eu
step=${1:?start or wait}
name=${2:?name}
shift 2
dir=${RUNNER_TEMP:-${TMPDIR:-/tmp}}

case "$step" in
start)
  rm -f "$dir/$name.status"
  (
    status=0
    "$@" || status=$?
    echo "$status" > "$dir/$name.status"
  ) > "$dir/$name.log" 2>&1 &
  echo $! > "$dir/$name.pid"
  ;;
wait)
  tail -n +1 --pid="$(cat "$dir/$name.pid")" -f "$dir/$name.log"
  status=$(cat "$dir/$name.status")
  echo "$name exited with $status"
  exit "$status"
  ;;
*)
  echo "unknown step $step (start or wait)" >&2
  exit 2
  ;;
esac
