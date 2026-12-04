#!/bin/sh
# The chat template's command: point pi at the app's model (pi-setup.mjs), as
# pi-start.sh does for the terminal, then serve chat with pi (javo
# chat-bridge, internal/chatbridge) with the arguments given. The javo binary
# is the one the environment's install step copied beside the activation
# (internal/pixienv). The bridge starts pi from PATH, where pod-user.sh put
# the environment's, with chat-results.mjs, which keeps a pending approval or
# a policy denial in the saved conversation.
set -e
files="${JAVO_FILES_DIR:-/opt/javo}"
node "$files/agents/pi-setup.mjs"
exec "${JAVO_ENV_DIR:-/opt/javo-env}/javo" chat-bridge --pi-extension="$files/agents/chat-results.mjs" "$@"
