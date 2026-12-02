#!/bin/sh
# The pi template's terminal command, run by tmux in the agent's window: point
# pi at the app's model (pi-setup.mjs), then start pi, with the app's first
# prompt on the app's first start only. The prompt is passed as one argument
# from the variable, never put into a command line. Quitting pi leaves a shell.
setup=${JAVO_FILES_DIR:-/opt/javo}/agents/pi-setup.mjs
node "$setup"
# pi's colours: its light or dark palette unless the person picked a theme.
theme=$(node "$setup" theme-args 2>/dev/null || true)
# Every later start, a pod restart included, reopens pi's most recent session
# in this folder (--continue, pi 1.4.0 main.js and SessionManager.continueRecent:
# a new session when the folder has none), so the conversation is still there.
# pi saves a session from its first user message, the first prompt included,
# so a prompt pi received before the pod went away comes back with it.
#
# An app opened from a chat conversation (JAVO_AGENT_CONVERSATION, its id)
# opens that conversation's session file on every start instead: the chat
# keeps its conversations in ~/.pi/agent/chat-sessions, as <time>_<id>.jsonl
# (internal/chatbridge). The gateway stops the chat's pi for it before this
# app starts, and chat only reads it until the app has stopped, so one pi
# writes it at a time.
conversation=
case ${JAVO_AGENT_CONVERSATION:-} in
*[!0-9a-f-]*) ;;
????????-????-????-????-????????????)
  for f in "$HOME/.pi/agent/chat-sessions/"*_"$JAVO_AGENT_CONVERSATION".jsonl; do
    [ -f "$f" ] && conversation=$f
  done
  [ -n "$conversation" ] || echo "The chat conversation this app continues is gone. Starting a new pi session." >&2
  ;;
esac
if [ -n "$conversation" ]; then
  # shellcheck disable=SC2086
  pi $theme --session "$conversation"
elif [ -n "${JAVO_AGENT_CONVERSATION:-}" ]; then
  # shellcheck disable=SC2086
  pi $theme
elif [ -n "${JAVO_AGENT_PROMPT:-}" ] && node "$setup" first-start; then
  # shellcheck disable=SC2086
  pi $theme -- "$JAVO_AGENT_PROMPT"
else
  # shellcheck disable=SC2086
  pi $theme --continue
fi
exec bash
