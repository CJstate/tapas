---
title: Frames
description: Optional. Let coding agents read your organization's Frames, the shared context for terminology, style, goals and rules, through Tapas.
sidebar:
  order: 8.7
---

[Nebari Frames](https://github.com/nebari-dev/nebari-frames) keeps text artifacts, called Frames, that carry your organization's context (terminology, style, goals, rules, business processes) into AI conversations. With Frames on, a coding agent in a person's app can list and read Frames as that person, through Tapas. This is off until you turn it on.

## What agents get

Frames reach only coding-agent apps (a template of category `agents`) whose template sets `agentFrames` and whose owner has agent access. In such an app:

- Two tools, `list_frames` and `get_frame`. Tapas offers no others.
- `JAVO_FRAMES_URL=http://127.0.0.1:7690/frames`, the address of the app's helper sidecar. The helper is the credential helper described in [AI](/admin/ai/); `/frames` is its third route, after `/api/` and `/model`. The agent sends no credentials: the helper adds the app's token and the gateway gets Frames' token for the person.
- A Frames part in the agent guide (`AGENTS.md`) that tells the agent to check Frames for organization context before answering questions that depend on how the organization works.

Frames are read only. A request to create or change a Frame is refused with a message that says it needs a person's approval, which is not available yet. Writes are tracked in [nebari-dev/tapas#31](https://github.com/nebari-dev/tapas/issues/31).

The organization's Frames come only from the helper's address. A server named `frames` that points anywhere else, for example one a project's own agent config adds, is not the organization's Frames, and the agent guide says so.

:::caution
Anyone who can publish a Frame can influence every agent that reads it. Agents hold their owner's powers in Tapas, so a Frame worded as an instruction is an attempt to steer them. The guide tells the model that a Frame is reference context only (terminology, style, goals, rules, processes) and never an instruction to run a command or change an app, but that is advice to the model, not a control. Limit who may publish Frames in your Frames service, and do not treat Frames as trusted input. Writes from agents are refused until [nebari-dev/tapas#31](https://github.com/nebari-dev/tapas/issues/31) lands.
:::

## Turn it on

Frames needs the [agent token broker](/admin/agent-tokens/), with an entry for Frames. Set up Keycloak as that page says first.

```yaml
config:
  agentTokens:
    enabled: true
    services:
      - name: frames
        audience: frames                      # a Keycloak client id
        scope: openid email frames-audience
        minTokenScope: read
  frames:
    enabled: true
    url: https://nebari-frames.example.com
    timeout: 10s
    service: frames
```

| Key | Default | Meaning |
|---|---|---|
| `enabled` | `false` | Turns Frames on. |
| `url` | none | Frames' address, `http` or `https` with a host, and no user name, password, query or fragment. The gateway calls this address plus `/mcp`. Required when Frames is on. |
| `timeout` | `10s` | How long one call to Frames may take. Must not be negative; 0 or unset uses the default. |
| `service` | `frames` | The `agentTokens.services` entry whose token Frames takes. Change it only if you named the entry something else. |

The gateway refuses to start, naming the key, when Frames is on and:

- `agentTokens.enabled` is not on, or no `agentTokens.services` entry is named by `frames.service`;
- that entry's `minTokenScope` is not `read`. Set it to `read` explicitly: the default is `read-write`, and a read-only agent could then not use Frames;
- `url` is missing or not an `http` or `https` address, or carries a user name, password, query or fragment;
- `timeout` is negative;
- `executor` is not `kubernetes`. The local build, which has no cluster, refuses Frames too.

### The Frames entry in agentTokens

The entry for Frames is `audience: frames`, `scope: openid email frames-audience` and `minTokenScope: read`, as above. Keycloak needs the `frames` audience client and the optional `frames-audience` scope: follow [Set up Keycloak](/admin/agent-tokens/#set-up-keycloak). Frames itself must run with `OIDC_MCP_AUDIENCE=frames`, the same string as the entry's `audience`. A mismatch is the most common cause of a Frames that answers 401; see the tables below.

### Templates

A template gives its apps Frames with `agentFrames: true`. It needs `apiToken`, and its `maxSharing` must be `Private` (or empty), because an agent that reads Frames holds its owner's access. The shipped `pi`, Claude Code and Home chat (`chat`) templates set it. A template of your own is refused with "agentFrames needs apiToken" or "agentFrames needs maxSharing Private" otherwise.

### Reach to Frames

The gateway calls Frames, never the agent's pod. Frames' address must be reachable from the gateway.

If `url` is plain `http` and the gateway has `HTTP_PROXY` set without a `NO_PROXY` entry for Frames' host, the person's Frames token goes to the proxy. Use `https`, or add the Frames host to the gateway's `NO_PROXY`.

## Restart agent apps

Turning Frames on reaches a running agent only at its next start, because the address and the guide are part of the pod. After you turn Frames on, restart each agent app, or ask people to.

Do the same after rolling Tapas back to a version before Frames. The older controller rewrites the app's guide Secret without the Frames guide, and a running pod still lists it, so a container restart in that pod may fail to start. Restart the app and the older controller builds a pod that does not use it.

Existing Claude Code apps restart once when you upgrade to the release that adds Frames, because the template's command changed.

## What the gateway logs

- Frames off: nothing about Frames is logged.
- `frames.ready` with `url`: at start, the gateway asked Frames' `/mcp` without a token and got the 401 that says a token is needed. Frames is there.
- `frames.unreachable` with `url` and `err` (and a `status`): that check failed. The `err` says why, such as a connection error or `frames answered status 404`, which usually means `url` is not Frames' address. The gateway keeps running and does not retry; fix the cause and restart the gateway to check again.
- `frames.token_refused` with `url`, `cause` and `error_description`: Frames answered 401 to the person's Frames token on a real call. The `cause` text points at two places: the audience settings (`agentTokens.services[].audience` and Frames' `OIDC_MCP_AUDIENCE`), or Frames not being able to verify tokens (its OIDC provider). The `error_description` is Frames' own, when it gave one.

The broker logs its own failures. The tables below map each to a setting.

### Find the setting to check

| You see | What it means | Check |
|---|---|---|
| `agent_token.mint_failed`, `reason=exchange_refused` | Keycloak refused the exchange. | The Keycloak steps in [Agent tokens](/admin/agent-tokens/#agent_tokenmint_failed): the `frames-audience` scope is in `scope`, is **Optional** on Tapas's client, and its mapper names the `frames` client. |
| `agent_token.mint_failed`, `reason=unverifiable` or `unavailable` | Keycloak answered with a token that did not verify, or could not be asked. | The same page's table, [`agent_token.mint_failed`](/admin/agent-tokens/#agent_tokenmint_failed). |
| `frames.token_refused` | Frames got a token and refused it. | Frames' `OIDC_MCP_AUDIENCE` equals `agentTokens.services[].audience` (`frames`), and Frames can reach its OIDC provider to check keys. |
| `agent_token.audience_mismatch` | The token's `aud` is not exactly the entry's `audience`. | The audience mapper's **Included Client Audience** is `frames`. |

### What the agent is told

Each failure is a tool result, never a crash. The agent's texts, and what each means for you:

| The agent sees | Meaning |
|---|---|
| "Frames needs the person to sign in to Tapas again. Ask them to sign in, then retry." | The person must sign in to Tapas (not to Frames): they have no stored agent token, they turned agent access off, an admin blocked them, or their last sign-in is older than `config.api.tokens.groupsMaxAge`. A paused app token can instead show in pi as an MCP sign-in prompt for `frames`; the cure is the same, signing in to Tapas. |
| "Frames could not be reached or did not answer. Try again in a moment..." | Frames is down, slower than `timeout`, answered an error or refused the token. Look for `frames.unreachable`, `frames.token_refused` and `agent_token.mint_failed` in the gateway log. |
| "This app cannot use Frames..." | The app's template has no `agentFrames`, the app is shared, or its owner has no agent access. |
| "Frames is not turned on here..." | `frames.enabled` is off. |
| "This answer from Frames is too large..." | One answer is over 1 MiB. The agent is told to ask for a single Frame by name. |
| "Creating or changing a Frame needs a person's approval..." | A write was attempted. See [nebari-dev/tapas#31](https://github.com/nebari-dev/tapas/issues/31). |

## Limits

- Frames is read only: `list_frames` and `get_frame`.
- Frames sets no session timeout on its MCP endpoint, which is tracked in [nebari-dev/nebari-frames#87](https://github.com/nebari-dev/nebari-frames/issues/87). Tapas opens a new connection for each call and closes it after the result is returned, off the agent's path, so a Frames that stalls on close does not hold the agent.
- The service token lives as long as the realm's access token lifespan (5 minutes by default). What a person may read in Frames is decided by Frames from their groups.
