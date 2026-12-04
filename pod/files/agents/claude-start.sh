#!/bin/sh
# The claude-code template's terminal command, run by tmux in the agent's
# window: start Claude Code, reopening the folder's most recent conversation
# (claude --continue; with none it exits 1 with "No conversation found to
# continue" and a new one starts), then leave a shell when it quits.
#
# With JAVO_FRAMES_URL (the credential helper's /frames address, set only on
# Frames apps) Claude Code is also given a "frames" MCP server at that address
# (--mcp-config, a JSON string) and may run its two read tools without a
# prompt (--allowedTools, tools named mcp__<server>__<tool>). The person's own
# MCP servers stay: no --strict-mcp-config. The config holds no credential;
# the helper adds it. Without the variable no flag is added.
set -u
set --
if [ -n "${JAVO_FRAMES_URL:-}" ]; then
  # node writes the JSON, so a URL is escaped as a JSON string.
  cfg=$(node -e 'process.stdout.write(JSON.stringify({ mcpServers: { frames: { type: "http", url: process.argv[1] } } }))' "$JAVO_FRAMES_URL") || cfg=
  if [ -n "$cfg" ]; then
    set -- --mcp-config "$cfg" --allowedTools mcp__frames__list_frames,mcp__frames__get_frame
  fi
fi
claude "$@" --continue || claude "$@"
exec bash
