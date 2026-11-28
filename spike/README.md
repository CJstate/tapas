# Chat spike (issue #26)

Throwaway work. Nothing here is meant to merge as is.

- `pi-rpc/`: raw output of `pi --mode rpc` (pi 1.4.0, model `moonshotai/kimi-k3` through the helper sidecar), recorded in a pi app's pod on a local dev cluster on November 28, 2026. Test data for the bridge in #28.
  - `reply-with-tool.jsonl`: one prompt answered with thinking, text and three tool calls, then `get_messages` and `get_state`.
  - `stopped-reply.jsonl`: a reply stopped with `abort`, a second prompt, and a prompt refused while a reply streamed.
  - `reopen.jsonl`: a new process reopening that session with `--session`, plus a malformed line and an unknown command.
  - `run1.sh`, `run2.sh`: the commands that produced them, run with `kubectl exec -i <pod> -c app -- sh -s`.
- `ui/src/features/spike/`, `ui/src/components/ai-elements/`, `ui/src/components/ui/`, `ui/src/styles/tailwind.css`: Tailwind, shadcn on Base UI, AI Elements and Streamdown with canned data, at `/spike-chat`.

Findings are in the comments of #26.
