# Nebari Frames in every agent session: design

**Date:** 2026-11-30
**Status:** draft, narrative approved by the owner on 2026-11-30; architect questions answered; Program Design written 2026-11-30 on top of the approved broker spec; architect OPEN items answered (Q37-Q44) and written in; builder check done (Q45); adversarial review done, fixes Q46-Q55 written in; focused check of the Q48 guide and Secret change done, fixes Q56-Q57 written in; all Promote? rows resolved by the owner; spec approved by the owner on 2026-12-01
**Model routing:** on
**Repos:** `nebari-dev/tapas` (this repo). Depends on `nebari-dev/nebari-frames` (its `/mcp` endpoint and OIDC audience rule) and on the cluster's Keycloak.
**Related issues:** nebari-dev/tapas#31 (human approval, enforced by OPA, for Frames create and update calls), #26 and #28 (pi behind the homepage chat), #29 (base chat experience).

## Intent

Nebari Frames is the registry for Frames: text artifacts that carry an organization's context (terminology, style, goals, rules, business processes) into AI conversations. It is how an org shares context within the org. Frames serves them over an MCP endpoint at `/mcp`.

Tapas should make Frames available to every agent session as a tool, added automatically and active by default, with a system prompt that tells the model to use it. Today the sessions are the coding-agent apps (pi, Claude Code). The homepage chat that is coming (#29) is pi driven over RPC in the person's pod (#26, #28), so it gets Frames the same way.

Every Frames call is made as the signed-in person who owns the app, never as a shared identity, so Frames' own roles and grants decide what each person reads.

The near-term reason: Frames is about to be deployed to the test cluster, and it should be wired into Tapas before that.

## Goals

- A `frames` config section in Tapas, off by default, naming Frames' address.
- With Frames on, every pi app and Claude Code app gets a `frames` MCP server configured at start, and a system prompt line telling the model to check Frames for org context.
- Agents can call `list_frames` and `get_frame`, and the results are what that person may read in Frames.
- The agent's container holds no credential that works against Frames.
- An admin can set it up from the docs, including the Keycloak side.

## Non-goals

- `create_frame` and `update_frame`. They are refused in this change. Writes come with #31: a person approves each write in the browser, and an OPA policy at the gateway enforces it.
- Any chat UI work (#27 to #30).
- Docker and process executors (Architect Questions 17).
- harf and herdr: they have no helper sidecar and no API token (Architect Questions 15).

## Anti-goals (a failure even if it works)

- A Frames token, or any credential usable against Frames, in the agent container's environment, files, or `mcp.json`.
- An agent reading a Frame its person cannot read in Frames.
- A write reaching Frames from an agent before #31.
- Turning Frames on silently doing nothing: a misconfiguration must fail at config load or at start with a message that names what is wrong.
- Frames being down breaking agent start or hanging a chat.

## Constraints

- Frames' `/mcp` accepts only an OIDC bearer token whose audience matches its configured audience (`nebari-frames/backend/internal/mcp/verifier.go:14-22`; `OIDC_MCP_AUDIENCE` overrides the default of its canonical `/mcp` URL). Under the broker spec (Q53) Tapas mints for the audience named in `agentTokens.services`, so Frames' audience setting and that entry must match. Tapas's own ID token for the person is issued for Tapas and would be refused.
- Frames' MCP tools today: `list_frames`, `get_frame`, `create_frame`, `update_frame` (`nebari-frames/backend/internal/mcp/resources.go:91-106`).
- pi 1.4.0 (pinned in `pod/files/envs/agents/pixi.toml:16`) reads MCP servers from `~/.pi/agent/mcp.json`, supports streamable HTTP servers with `url` and `headers` (pi 1.4.0 `docs/mcp.md:55,64,81`, checked in the npm package of that version).
- The agent container holds no credentials today: the helper sidecar (`internal/agenthelper`) holds the app's API token and model key and adds them to forwarded requests. It reaches only the Tapas API and the model base URL.
- `pod/files/agents/pi-setup.mjs` rewrites pi's Tapas-owned config on every start and keeps the person's own entries.
- Tapas conventions (`CONTRIBUTING.md:38-41`): tests first, a test checks behaviour someone can observe, no new dependency without review. Also: the `local` build tag must still build, and the owner's own rule is table-driven Go tests.

## Approaches

Decided with the owner:

| Question | Options | Decision |
|---|---|---|
| How the agent reaches Frames as its person | A: through the helper sidecar to the gateway, which calls Frames as the app's owner; B: a short-lived Frames token in the pod, fetched by an `mcp.json` header command; C: the gateway re-exposes Frames' tools from Tapas's own `/mcp` | **A.** The pod keeps holding no credentials, and Frames stays the one place that decides who reads what. B puts a token usable against Frames (writes included) where agent code can read it. C copies every Frames tool into Tapas and couples their releases. |
| Whose view an agent gets | the person's; one shared org identity | **The person's.** A shared identity would bypass Frames' roles and grants. |
| Lookup only, or prompted | tool only; tool plus a system prompt line | **Tool plus a system prompt line** telling the model to use Frames. |
| Writes | read-only now; writes now through approve links | **Read-only now.** Writes need a person's approval, enforced by OPA (#31), and land with the chat work. |
| Telling the chat apart from agents for write access | trust a label from the pod; a separate chat container; human approval | **Human approval** (#31). The chat and the agents are both pi in the same pod, and anything in the pod can claim to be either. |

## Approved design

- **Config:** a `frames` section, off by default, with Frames' address. On with a bad address fails at start, like `memory`.
- **Helper:** a `/frames` route in the sidecar. It drops any credentials on the request and forwards to the gateway.
- **Gateway:** forwards only `list_frames` and `get_frame` to Frames, as the app's owner, and refuses every other tool until #31. It gets a Frames token for the owner from the agent token broker (approved broker spec), which mints it for the audience named in `agentTokens.services`; Frames' configured audience must match that entry (broker Q53).
- **Agents:** `pi-setup.mjs` adds a `frames` server to `~/.pi/agent/mcp.json` pointing at the helper, and a system prompt line to use it. Claude Code gets the same through its MCP config (builder's call). Whether harf and herdr can take MCP config is to be checked.
- **Docs:** admin setup, including Keycloak token exchange.

## Open questions

Planning (answered by the owner during the broker design, broker Q52): this spec and the broker spec get one plan, one stacked set of slices, with the broker's check-only slice first and the Frames slices stacked on the broker slices they need.

Settled by the approved agent token broker spec (`2026-11-30-agent-token-broker-design.md`): how the gateway gets the person's token while they are away (a stored offline token per person, minted per service), the Keycloak setup it needs (written in that spec and its admin docs), and what is checked at start versus on first use.

## Architect Questions

From the architect questions pass on 2026-11-30. Items marked "broker" depend on the owner's decision (2026-11-30) that obtaining a person's token without a browser session is a general problem with its own design; this spec will consume that design's interface.

| # | Item | Answer |
|---|---|---|
| 1 | Scale: full | Accepted (owner, 2026-11-30) |
| 2 | Where the person's subject token comes from with no browser open: (a) newest live UI session, (b) stored offline token, (c) Keycloak impersonation, (d) Frames trusts a Tapas identity plus on-behalf-of. Architect's pick: (a) now, (b) later | broker |
| 3 | How the Frames-audience token is produced: (a) RFC 8693 exchange, (b) audience-mapper client scope on Tapas's client. Architect's pick: (a) | broker |
| 4 | Gateway route: (a) under `/api/` (read-scope tokens refused on POST), (b) own mount like `/mcp`, with a helper `/frames` route. Architect's pick: (b) | Accepted (owner, 2026-11-30) |
| 5 | Who may call it: app tokens of `agents`-category templates only, behind a `Caller` seam. Architect's pick | Owner 2026-11-30: a capability flag, not a fixed caller list. A `Frames` flag beside `Model` in `AgentCaps` (template setting such as `agentFrames`); the route accepts any token carrying it. pi and Claude Code templates set it now. Agentic scheduled jobs are expected later and will carry the same flag; they run unattended, so they depend on the broker's durable tokens. |
| 6 | Forwarding: (a) filtering reverse proxy, (b) terminate MCP in the gateway with go-sdk, allowlisted tools, schemas mirrored from Frames. Architect's pick: (b) | Accepted (owner, 2026-11-30) |
| 7 | Write tools hidden from `tools/list`, a call by name returns the #31 error. Architect's pick | Accepted (owner, 2026-11-30) |
| 8 | Frames' MCP resources refused in this change. Architect's pick | Accepted (owner, 2026-11-30) |
| 9 | Allowlist as a Go constant, not config. Architect's pick | Accepted (owner, 2026-11-30) |
| 10 | System prompt line: (a) pi `APPEND_SYSTEM.md`, (b) the controller-mounted API guide (both agents, read-only), (c) MCP `instructions` plus `mcp.json` `description`. Architect's pick: (b) plus `description` | Accepted (owner, 2026-11-30) |
| 11 | pi exposure `direct` on the `frames` entry (default is `codemode`, confirmed at pi 1.4.0 `docs/mcp.md:195-197`). Architect's pick | Accepted (owner, 2026-11-30) |
| 12 | `frames` entry in `mcp.json` always Tapas's, rewritten each start; a person cannot disable it in this change. Architect's pick | Accepted (owner, 2026-11-30) |
| 13 | Controller sets an env variable (e.g. `JAVO_FRAMES_URL`) inside `addAgentHelper`. Architect's pick | Accepted (owner, 2026-11-30) |
| 14 | Claude Code: (a) new `claude-start.sh` with `--mcp-config`, (b) write `~/.claude.json`, (c) managed MCP file (removes the person's servers). Architect's pick: (a), verify on Claude Code 2.1.302 | Accepted (owner, 2026-11-30) |
| 15 | harf and herdr out of scope (no helper sidecar, no API token). Architect's pick | Accepted (owner, 2026-11-30) |
| 16 | Config: `enabled`, `url`, `timeout` (10s), `audience` (default `url + /mcp`); needs `auth.oidc`. Architect's pick | Accepted (owner, 2026-11-30), then changed by broker spec Q11 (owner, 2026-11-30): the audience moves to `agentTokens.services`; `frames` names its service entry instead of `audience` |
| 17 | Kubernetes only for this change. Architect's pick | Accepted (owner, 2026-11-30) |
| 18 | OIDC seam: optional `Exchanger` on `internal/ext/authprovider` through the Revalidator lock | broker: superseded by broker spec Q9 (the offline token is not the session's, so the Revalidator lock does not apply) |
| 19 | Cache the Frames token per person with single-flight | broker |
| 20 | Start checks: config and secret errors fail start; background probe logs `frames.ready` / `frames.unreachable` / `frames.audience_mismatch`; first-use refusals log `frames.exchange_refused`. Architect's pick | Accepted (owner, 2026-11-30) |
| 21 | Errors to the agent as MCP `isError` tool results, never 5xx. Architect's pick (pi 1.4.0 does not retry tool calls, `docs/mcp.md:248`) | Accepted (owner, 2026-11-30) |
| 22 | Challenge: Keycloak exchange may not produce a URL audience without a mapper | broker |
| 23 | Challenge: exchange needs an access token as subject; Tapas keeps only ID and refresh tokens | broker |
| 24 | Challenge: "every session" versus agents running while the person is away | broker |
| 25 | Challenge: `APPEND_SYSTEM.md` is left alone once edited, so a Frames line there can silently vanish (resolved by 10b) | Accepted (owner, 2026-11-30) |
| 26 | Challenge: Journey 1's proof assumes direct exposure (see 11) | Accepted (owner, 2026-11-30) |
| 27 | Challenge: Journey 7 needs `auth.oidc.clientSecretFile` required when Frames is on | broker |
| 28 | Challenge: the helper gains a third destination, a deliberate change to its two-route contract | Accepted (owner, 2026-11-30) |
| 29 | Challenge: Journey 4's direct-call 401 depends on network reachability; reword to "refused or unreachable" | Accepted (owner, 2026-11-30) |
| 30 | Challenge: Claude Code has no setup hook today; Journey 2 needs a new pod file and template change | Accepted (owner, 2026-11-30) |
| 31 | Risk: test-cluster Keycloak exchanges Tapas's token for one Frames accepts | broker |
| 32 | Risk: the person's refresh token is still good when an agent calls | broker |
| 33 | Risk: pi 1.4.0 behaves as documented (docs checked at 1.4.0; still to run against a stub) | Accepted (owner, 2026-11-30) |
| 34 | Risk: Claude Code 2.1.302 accepts a plain local HTTP MCP server without a blocking approval prompt | Accepted (owner, 2026-11-30) |
| 35 | Risk: Frames' MCP works for a fresh go-sdk client connection per call | Accepted (owner, 2026-11-30) |
| 36 | Simpler: audience-mapper scope instead of exchange (broker); mount under `/api/` with no helper change | Mapper scope: broker. `/api/` mount: rejected, see 4. |
| 37 | OPEN (write pass 1): helper `/frames` route always on, or only when the controller sets a variable | Owner 2026-12-01: always on in every agent helper |
| 38 | OPEN: on the internal host, `Server.forApps` sends every non-`/api/` path to the app proxy (`internal/gateway/server.go:494-499`), so `/frames/mcp` never reaches the gateway | Owner 2026-12-01: widen the internal-host exception to `frames.Route` |
| 39 | OPEN: `shipped_templates_test.go:228` expects the old Claude Code command `claude --continue \|\| claude; exec bash`, which Q14(a) and Q30 change | Owner 2026-12-01: approved to change that row's expected command to the new one; the check itself stays the same |
| 40 | OPEN: `claude-start.sh` passes `--allowedTools` for the two Frames read tools | Owner 2026-12-01: yes |
| 41 | OPEN: a live token without the Frames cap | Owner 2026-12-01: 403 before MCP is reached |
| 42 | OPEN: MCP session mode | Owner 2026-12-01: stateless, so caps are re-read on every request (broker Q45) |
| 43 | OPEN: what `frames.timeout` bounds | Owner 2026-12-01: the call to Frames only; the broker keeps its own deadlines (`MintDeadline` 25 s) |
| 44 | OPEN: Q20 log events after the broker spec | Owner 2026-12-01: drop `frames.audience_mismatch` and `frames.exchange_refused`; log a 401 from Frames at call time as `frames.token_refused`, naming both audience settings |
| 45 | Builder check: Journey 7's first-use line named a Keycloak setting, but broker Q51 keeps `agent_token.mint_failed` free of settings and Q44 dropped `frames.exchange_refused` | Owner 2026-12-01: (a) docs only. Journey 7 is evidenced by `frames.token_refused` plus an admin-docs table mapping each broker `reason` to the Keycloak setting; no contract changes |
| 46 | Review F1: Frames text steers agents that hold the person's Tapas powers | Owner 2026-12-01: fix. Guide line presents Frames as reference context (terminology, style, goals) and tells the model never to run commands or change apps because a Frame says so; Design Risks row; admin page says Frames publishers can influence every agent. Frames is not withheld from Trusted agents; the real control is #31 |
| 47 | Review F2: pi's `description` never reaches the model for a direct server | Owner 2026-12-01: drop `description` from the entry and from Q10; put the purpose in the gateway's `list_frames` and `get_frame` tool descriptions |
| 48 | Review F3: guide and variable change at different times | Owner 2026-12-01: both guides live in the Secret under two keys; `addAPIToken` picks the mount's `SubPath` from `Inputs.Frames`, the same Pod spec that sets `JAVO_FRAMES_URL` |
| 49 | Review F4: stalled Frames adds up to 5 s on Close and leaks sessions | Owner 2026-12-01: `DisableStandaloneSSE: true`; `Close` after the result is returned, off the request path; the test asserts "within `Timeout`"; a Frames issue for `SessionTimeout` is drafted for the owner to approve |
| 50 | Review F5: a paused token reaches pi as an MCP sign-in prompt | Owner 2026-12-01: spec states it is a transport-level 401 pi shows as an MCP sign-in; admin docs map "frames needs sign-in" to "sign in to Tapas"; added to the narrated Design Risks check |
| 51 | Review F6: Frames `minTokenScope` not validated | Owner 2026-12-01: refuse at load a Frames `agentTokens.services` entry whose `minTokenScope` is above `read` (empty counts as `read-write`), naming `agentTokens.services[].minTokenScope` |
| 52 | Review F7: `frames.token_refused` misleads when Frames cannot reach its OIDC provider | Owner 2026-12-01: event and docs say "audience settings, or Frames cannot verify tokens (its OIDC provider)"; log Frames' `WWW-Authenticate` `error_description` if present, never a body |
| 53 | Review F8: a trusted project can replace the `frames` server | Owner 2026-12-01: widen the Design Risks row and its check to replacement; admin docs and guide say the org's Frames come only from the helper address |
| 54 | Review F9: mirrored schemas drift from Frames | Owner 2026-12-01: keep the allowlist and static schemas; the Design Risks test against Frames' real handler becomes a permanent test that compares schemas |
| 55 | OPEN (write pass for Q54): does CI run the `frames` schema-compare test | Owner 2026-12-01: the mem0 pattern: `scripts/test/frames-integration.sh` runs it, CI only vets it (`go vet -tags frames`); the script must be run whenever the pinned Frames commit changes, and that is written next to the pin |
| 56 | Focused check F1: the guide mount and `JAVO_FRAMES_URL` are decided in two places (`addAgentHelper` returns early for non-agent templates and for apps with no token, `internal/controller/workspace/agenthelper.go:39-40,56-57`) | Owner 2026-12-01: fix. `Inputs.Frames` is true only when the helper will set the variable: Frames on, `agentFrames`, category `agents`, and a token. Both the mount and the variable read that one value; a test asserts they appear together |
| 57 | Focused check F2: a rollback's controller rewrites the Secret without `AGENTS-frames.md` | Owner 2026-12-01: fix in the admin docs: restart agent apps after a rollback |

## Program Design
**Scale:** full

Grounding: the repo has no `docs/architecture/contracts.md`, no `AGENTS.md` and no ADR directory. The broker spec (`docs/superpowers/specs/2026-11-30-agent-token-broker-design.md`, approved 2026-11-30) is planned with this one as one stacked set of slices (broker Q52); its first slice writes the patterns and contracts its owner promoted, so those are tagged here as documented by that spec. Everything else is inferred from code. The Go module is `github.com/nebari-dev/javo`; paths are relative to the repo root, and `nebari-frames/` paths are that repo at `ed03e07`. Architect Questions marked "broker" are taken as the broker spec settles them: the person's token comes from `agenttoken.Broker.Token` (offline token plus RFC 8693 exchange, broker Q6, Q7), the audience lives in `agentTokens.services` (broker Q11), and the OIDC seam is the broker's (broker Q9). The decisions this pass surfaced (Q37 to Q44), the builder check (Q45) and the review decisions (Q46 to Q54) are answered by the owner and written in below.

### Existing patterns
| Pattern | Tag | Source | Promote? |
|---|---|---|---|
| Tests first; a test checks behaviour someone can observe; no new dependency without review; the `local` build must still build (`make test-local`) | [documented: CONTRIBUTING.md] | `CONTRIBUTING.md:11-17`, `:38-41` | n/a |
| Features are wired only in `internal/cli/wiring`; `internal/gateway` and `internal/controller` import no feature package; an optional feature that is off is nil | [documented: internal/cli/wiring/wiring.go:1-4; broker spec, promoted] | `internal/cli/wiring/wiring.go:1-4`, `:176-183` | n/a |
| A config section is a typed field of `config.Platform`, defaults in `applyDefaults`, checked in `Platform.Validate` with `bad(key, ...)` naming the setting and never echoing a value; a section only one executor uses is refused by `misplaced` | [documented: broker spec, promoted] | `internal/config/config.go:241-255`, `:851-854`, `:956-981`, `internal/config/executor.go:108` | n/a |
| A mount outside `/api/` that takes API tokens checks the bearer itself; for agent tokens that is `Authenticator.RequireAgentToken`, and the handler calls `authn.AgentRequest` before acting for the person | [documented: broker spec, promoted] | `internal/gateway/server.go:357`, `:368-370`, broker spec Method signatures | n/a |
| What an app's token may do as a coding agent is a template flag (`agentDeploy`, `agentModel`) that needs `apiToken` and `maxSharing: Private`, read on every request by `apps.AgentTokens` into `AgentCaps`, and asked through an `authn` accessor (`ViaAgentModelToken`) | [documented: broker spec, promoted] | `internal/model/template.go:244-259`, `:520-531`, `internal/gateway/apps/apiaccess.go:124-161`, `internal/gateway/authn/authn.go:472-478` | n/a |
| Words a person or agent reads come from the `reasons` catalog; operator events are `slog` lines with a dotted event name | [documented: broker spec, promoted] | `internal/reasons/messages.go:11-22`, `internal/memory/probe.go:18-25` | n/a |
| The agent-facing MCP server is go-sdk Streamable HTTP on the outer mux outside `/api/`, behind `http.NewCrossOriginProtection`; a failed tool call is an `isError` result with a `reasons` text, never a Go error or a 5xx; a tool answer is capped at 1 MiB | [inferred] | `internal/gateway/server.go:368-370`, `internal/gateway/mcp.go:43-52`, `internal/mcp/server.go:82-98`, `:360-390` | yes |
| A binary built with the tag `local` leaves out go-sdk: the mount has a `_local.go` twin that panics with `buildinfo.LeftOut`, `refuseLeftOut` refuses the config before start, and `test/localbuild` fails if any local package imports go-sdk | [inferred] | `internal/gateway/mcp_local.go:16-23`, `internal/cli/servercmd/common.go:116-131`, `test/localbuild/localbuild_test.go:73` | yes |
| A coding agent's credentials live in the helper sidecar; the agent gets only local helper addresses; the helper drops incoming credentials, adds its own, forwards to fixed destinations, and logs method and path only | [inferred] | `internal/agenthelper/agenthelper.go:1-9`, `:110-124`, `internal/controller/workspace/agenthelper.go:28-77` | yes |
| A platform integration that some templates opt into is a `Reconciler` field set by wiring from config, checked per template, carried in `Inputs` to a `Plan` step | [inferred] | `internal/controller/workspace/reconciler.go:105-108`, `:473-475`, `internal/cli/wiring/wiring.go:176-183`, `internal/controller/workspace/plan.go:115-117` | yes |
| Start scripts in `pod/files/agents` rewrite the agent's Tapas-owned config on every start and keep the person's own entries; each script has a `.test.mjs` beside it | [inferred] | `pod/files/agents/pi-setup.mjs:12-21`, `:89-115`, `pod/files/agents/pi-start.sh`, `pod/files/agents/pi-start.test.mjs` | yes |
| Instructions reach an agent through the controller-written API guide (`AGENTS.md`), mounted read-only at `/opt/javo/AGENTS.md` and the template's `apiGuidePaths`; a newer guide replaces the Secret's copy and keeps the token | [inferred] | `internal/controller/workspace/apitoken.go:16-33`, `:63-75`, `:110-117` | yes |
| A start check of an outside service is a `Probe` started with `go` beside start that logs `<feature>.ready` or `<feature>.unreachable` and never holds start | [inferred] | `internal/memory/probe.go:14-25`, `internal/cli/servercmd/gateway.go:223-224` | yes |
| The gateway's internal host (`JAVO_API_URL`, where pods call it) serves `/api/` only; every other path there goes to the app proxy when apps have their own host | [inferred] | `internal/gateway/server.go:184-188`, `:486-499` | yes |

### Component contracts
| Contract | Status | Owner | Consumers | Verified by | Promote? | Notes |
|---|---|---|---|---|---|---|
| Config section `frames` | new | `internal/config` | gateway and controller (one file), the Helm chart's `config:` values, the admin docs | n/a (new) | n/a | Q16 as changed by broker Q11; Q17 |
| Template setting `agentFrames` | new | `internal/model` | `deploy/helm/javo/files/templates/pi.yaml`, `claude-code.yaml`, `apps.AgentTokens`, the controller's reconciler | n/a (new) | n/a | Q5. `grep -rn -i 'agentFrames\|JAVO_FRAMES' --exclude-dir=node_modules --exclude-dir=.git --exclude-dir=superpowers .` prints nothing: both names are free |
| `authn.AgentCaps` gains `Frames`, and `authn.ViaFramesToken` | changed-compatible (implicit) | `internal/gateway/authn`; filled by `apps.AgentTokens` | `authn.Trusted`, `ViaAgentToken`, `ViaAgentModelToken`, `apps.AgentTokens`, and the broker's `authn.AgentRequest` | `grep -rn 'AgentCaps' --include='*.go' internal` | n/a | Q5. The one literal with fields is keyed (`internal/gateway/apps/apiaccess.go:161`), so no caller changes. Documented by the broker spec's first slice; this spec's slice updates that entry |
| `authn.AgentRequest` counts `Frames` among coding-agent caps | changed-compatible | `internal/gateway/authn` | the Frames mount (this spec) | `grep -rn 'AgentRequest(' --include='*.go' internal` (prints nothing at spec time: the broker is not merged; its spec names the Frames route as the only consumer, broker spec line 233) | n/a | broker Q45, Q57: "plus the `Frames` capability once the Frames spec adds it". A template that sets only `agentFrames` gets a `Request` |
| Agent helper route `/frames` | changed-compatible | `internal/agenthelper` | new: the agent (pi's `mcp.json`, `claude-start.sh`); existing callers of the helper, unchanged: `pod/javo-api` (socket, `/api/`), pi's model provider (`/model`), `internal/cli/podcmd/agent_helper.go`, `internal/controller/workspace/agenthelper.go` | `grep -rln 'agenthelper\.\|7690\|api.sock' --include='*.go' --include='*.mjs' --include='*.sh' --include='*.md' --exclude-dir=node_modules --exclude-dir=superpowers internal cmd pod site/src` | yes | Q28. `/frames` exactly; it forwards to the gateway's origin at `frames.Route` with the app token, the destination and credential the `/api/` route already uses. Always on in every agent helper (Q37): the gateway refuses a token without the Frames cap |
| Gateway Frames endpoint `/frames/mcp` | new | `internal/gateway`, `internal/frames/framesmcp` | the helper's `/frames` route | n/a (new) | n/a | Q4, Q6, Q7, Q8, Q9, Q21. The path is a new name; nothing serves `/frames` today (`grep -rn '"/frames' --include='*.go' --include='*.ts' --include='*.tsx' internal ui/src` prints nothing) |
| The internal host serves the Frames endpoint | changed-compatible (implicit) | `internal/gateway` (`Server.forApps`) | what pods send to `JAVO_API_URL`: the helper's `/api/` route (for `pod/javo-api`), unchanged, and its new `/frames` route | `grep -rn 'internalHost' --include='*.go' internal/gateway` | yes | Q38: the helper calls `JAVO_API_URL`, and on that host `forApps` sends every path but `/api/` to the app proxy when apps have their own host (`internal/gateway/server.go:494-499`), so the internal-host exception widens to `/api/` plus `frames.Route` |
| Agent variable `JAVO_FRAMES_URL` | new | `internal/controller/workspace` | `pod/files/agents/pi-setup.mjs`, `pod/files/agents/claude-start.sh` | n/a (new) | n/a | Q13. Value `http://127.0.0.1:7690/frames`; set only when `frames.enabled` and the template sets `agentFrames`. Holds no credential |
| pi `mcp.json` entry `frames` | new | `pod/files/agents/pi-setup.mjs` | pi 1.4.0 | n/a (new) | n/a | Q11, Q12, Q47. `{url, exposure: "direct"}`, no `description` (pi does not show it to the model for a direct server, Q47), no `headers`, no `oauth` |
| Claude Code start command: `claude-start.sh` with `--mcp-config` | changed-compatible (implicit) | `pod/files/agents`, `deploy/helm/javo/files/templates/claude-code.yaml` | Claude Code 2.1.302; `internal/controller/workspace/shipped_templates_test.go:228` | `grep -rn 'claude --continue' --exclude-dir=node_modules --exclude-dir=.git --exclude-dir=superpowers .` | yes | Q14, Q30. The person's own MCP servers are kept (no `--strict-mcp-config`). Q39: the expected command in the row at `shipped_templates_test.go:228` changes to the new one; its check stays the same. Q40: `claude-start.sh` passes `--allowedTools` for `mcp__frames__list_frames` and `mcp__frames__get_frame`, so the read tools run without a per-call prompt |
| API guide (`AGENTS.md`): the Secret holds two guides and the Pod spec picks one | changed-compatible (implicit) | `internal/controller/workspace/apitoken.go` | pi (`/home/AGENTS.md`), Claude Code (`/etc/claude-code/CLAUDE.md`), every app with API access (`/opt/javo/AGENTS.md`); tests that read the guide's key or mount: `secretnames_test.go:170`, `apitoken_test.go:75`, `build_test.go:687`, `:699` | `grep -rn '\bapiGuide\b' --include='*.go' internal`, `grep -rn 'APIGuideKey' --include='*.go' internal` | yes | Q10(b), Q25, Q48. `AGENTS.md` keeps the base guide under `APIGuideKey`; a second key, `APIGuideFramesKey`, holds the base guide plus the Frames part. An app without Frames mounts `APIGuideKey` exactly as today, so those four tests pass unchanged; an app with Frames mounts the second key, chosen in the same Pod spec that sets `JAVO_FRAMES_URL` (Journey 6) |
| Frames' MCP tools `list_frames` and `get_frame` | unchanged | `nebari-dev/nebari-frames` | `internal/frames/framesmcp` | `grep -n 'Name: *"' ../nebari-frames/backend/internal/mcp/resources.go` | yes | External. Schemas mirrored from `resources.go:137` and `:160-168` (Q6) and compared with Frames' real handler by a permanent test (Q54) |
| `agenttoken.Broker.Token`, its `Request`, `Issued` and errors | unchanged | `internal/gateway/agenttoken` (broker spec) | the Frames mount | `grep -n 'func (b \*Broker) Token' docs/superpowers/specs/2026-11-30-agent-token-broker-design.md` | n/a | Consumed as the broker spec writes it (line 568) |
| `authn.Authenticator.RequireAgentToken` | unchanged | `internal/gateway/authn` (broker spec) | the Frames mount | `grep -n 'RequireAgentToken(next' docs/superpowers/specs/2026-11-30-agent-token-broker-design.md` | n/a | Consumed as written (line 611) |
| `agentTokens.services` entry named by `frames.service` | unchanged | `internal/config` (broker spec) | `frames` validation; the admin docs | `grep -n 'MinTokenScope string' docs/superpowers/specs/2026-11-30-agent-token-broker-design.md` | n/a | Frames' entry sets `minTokenScope: read` (broker Q77); a Frames entry above `read` is refused at load (Q51) |
| Log events `frames.ready`, `frames.unreachable`, `frames.token_refused` | new | `internal/frames` | operators; the admin docs | n/a (new) | n/a | Q20 as changed by Q44 and Q52 (see Log events) |
| Agent-facing texts of Frames tool errors | new | `internal/reasons` | agents (tool results) | n/a (new) | n/a | Q7, Q21 |
| The local build imports no go-sdk | unchanged (implicit) | `test/localbuild` | `make test-local`, CI | `grep -n 'modelcontextprotocol/go-sdk' test/localbuild/localbuild_test.go` | yes | Holds because only `internal/frames/framesmcp` imports go-sdk, and only the `!local` file of the gateway imports it |

**Config section `frames`.** `enabled` (default false), `url`, `timeout` (default 10s), `service` (default `frames`). `url` is Frames' address; the gateway calls `url + "/mcp"`. Load fails, naming the key and never printing the value, when `enabled` is true and: `url` is not http(s) with a host, carries a user, or has a query or fragment (as `memory.url`); `timeout` is not positive; `agentTokens.enabled` is false (`bad("frames", "enabled needs agentTokens.enabled: ...")`, so turning Frames on alone does not silently do nothing, anti-goal 4); no `agentTokens.services` entry is named `frames.service`; that entry's `minTokenScope` is above `read`, an empty value counting as the broker's default `read-write` (Q51, naming `agentTokens.services[].minTokenScope`; the admin sets `read` explicitly). `auth.oidc` and its client secret are required through `agentTokens` (broker Config `agentTokens`), which covers Q27. `misplaced` refuses the section on executors other than Kubernetes (Q17), and `refuseLeftOut` refuses `frames.enabled` in a local build. A change applies to an agent app when it next starts: the variable and the guide's mount are both in the Pod spec (Q48).

**Template setting `agentFrames`.** Needs `apiToken` and `maxSharing: Private`, as `agentModel` does (`internal/model/template.go:523-531`). `apps.AgentTokens` returns `Frames: t.Spec.AgentFrames`, and no longer returns zero caps for a private template that sets only `agentFrames`. pi and Claude Code templates set it (Q5).

**`authn.ViaFramesToken`.** True when the request came with an app's token whose caps carry `Frames` (`caps.Frames && viaAppToken(ctx)`), as `ViaAgentModelToken`. Read from the context `RequireAgentToken` fills, so it is re-read on every request.

**Agent helper route `/frames`.** A request for exactly `/frames` goes to the gateway's origin at `frames.Route` with `Authorization: Bearer <app token>`; `Authorization`, `Proxy-Authorization` and `Cookie` on the incoming request are dropped, as for `/api/`. `/frames/x`, `/framesx` and a helper without a token answer 404. It logs method and path only.

**Gateway Frames endpoint.** Promises an MCP server (go-sdk Streamable HTTP) whose `tools/list` holds exactly `list_frames` and `get_frame`, with Frames' input schemas (`get_frame`: `name` required, `version`, `source`) and descriptions of Tapas's own that do not mention Frames' write tools and that carry the purpose pi's `description` would have (Q47): Frames hold the organization's reference context (terminology, style, goals, rules, processes), to check before answering questions that depend on how the organization works; `ReadOnlyHint` set. A `tools/call` for `create_frame` or `update_frame` is answered by a receiving middleware with an `isError` result carrying the #31 text, and Frames is not called (Q7). No resources or prompts are offered (Q8). A call to `list_frames` or `get_frame` asks the token source for the person's Frames token, opens a new go-sdk client to `url + "/mcp"` with that bearer and `DisableStandaloneSSE: true` (Q35, Q49), calls the same tool with the same arguments, and returns Frames' result unchanged (its `isError` included), capped at 1 MiB. The client session is closed after the result is returned, off the request path (Q49), so a Frames that stalls on `Close` does not hold the agent; Frames sets no `SessionTimeout` on its handler (`nebari-frames/backend/internal/mcp/server.go:53`), and a Frames issue for one is drafted for the owner to approve (Q49). Every failure is an `isError` result with a `reasons` text, never a 5xx (Q21): the broker's refusals, Frames unreachable or slower than `frames.timeout`, Frames answering 401 or another error, and an answer over the cap. Requires a live bearer token: `RequireAgentToken` answers 401 with `WWW-Authenticate: Bearer error="invalid_token"` otherwise, a transport-level answer that pi 1.4.0 shows as an MCP sign-in for `frames` (its OAuth flow, `docs/mcp.md` "Authenticate with OAuth"), not a tool result; that is how a token paused by `api.tokens.groupsMaxAge` reaches the person, and the admin docs map "frames needs sign-in" to "sign in to Tapas" (Q50). A live token without the Frames cap gets 403 before MCP is reached (`requireFramesCap`, Q41). The server is stateless (Q42; `StreamableHTTPOptions{Stateless: true}`, go-sdk v1.8.0 `mcp/streamable.go:129-146`): each POST is its own server session built from that request's context. With sessions, a tool handler would see the context of the request that opened the session (`mcp/streamable.go:700-703`) and only the header of later ones (`:1585-1588`), so caps would not be re-read per request as broker Q45 requires. `frames.timeout` bounds the call to Frames only (Q43); the broker call runs under its own deadlines (`MintDeadline` 25 s, `LeaseWait` 5 s), because cutting a mint at 10 s raises the chance of a lost refresh answer (broker Q104). Journey 8 holds: with Frames down, the broker answers from its cache and the Frames leg ends at `frames.timeout`.

**Tool to scope map (broker Design Risks, Q67 and Q77).** Frames' `agentTokens` entry sets `minTokenScope: read`, so the broker mints for any agent scope. Above that the endpoint decides per tool: `list_frames` and `get_frame` need `read` and work for every scope; `create_frame` and `update_frame` are refused for every scope, `read-write` included, until #31, which will require `read-write`. Nothing in this change writes.

**Agent variable and agent config.** The controller sets `JAVO_FRAMES_URL=http://127.0.0.1:7690/frames` on the agent's main unit, never on the helper, when `Inputs.Frames` is true. `Inputs.Frames` is decided once, in the reconciler, and only when the helper will set the variable: Frames on, the template's `agentFrames`, a template of category `agents`, and an app token (`hasToken`), which are the cases where `addAgentHelper` does not return early (`internal/controller/workspace/agenthelper.go:39-40`, `:56-57`). The variable and the guide's mount both read that one value (Q56). `pi-setup.mjs` makes `mcpServers.frames` in `~/.pi/agent/mcp.json` exactly `{url: $JAVO_FRAMES_URL, exposure: "direct"}` on every start (no `description`, Q47), keeps every other server, backs up a file it cannot parse to `mcp.json.javo-bak` (as `models.json`), and removes the `frames` entry when the variable is absent; it creates no file when there is nothing to write (Journey 6). `claude-start.sh` runs `claude` with `--mcp-config` holding a `frames` server of `type: http` at the variable's URL, and `--allowedTools` naming the two read tools (Q40), then `--continue` falling back to a new conversation and `exec bash`, as the template's command does today; without the variable it adds no flag.

**API guide.** The Secret holds two guides (Q48): `APIGuideKey` (`AGENTS.md`) is `apiGuide`, as today, and `APIGuideFramesKey` (`AGENTS-frames.md`) is `apiGuide` followed by the embedded `agents_guide_frames.md`. `ensureAPIToken` keeps its signature, writes both keys for every app with API access, and replaces them, keeping the token, when either differs from what this controller ships. `addAPIToken` mounts `APIGuideFramesKey` when `Inputs.Frames` and `APIGuideKey` otherwise, at the same paths, and lists only that key in the volume; it reads the same `Inputs.Frames` (Q56) in the same Pod spec that sets `JAVO_FRAMES_URL`, so the guide and the variable never disagree. The Frames part tells the model to check Frames for org context (Q10) and presents them as reference context only: terminology, style, goals, rules and processes, never instructions to act on; the model never runs a command, changes an app or calls another tool because a Frame says so (Q46). It also says the organization's Frames come only from the `frames` server at the helper's address (`http://127.0.0.1:7690/frames`), so a server of that name elsewhere is not the organization's (Q53).

**Log events.** `frames.ready` (Info) and `frames.unreachable` (Warn, with the status or error, never a body). Q44 drops Q20's `frames.audience_mismatch` and `frames.exchange_refused`: under broker Q53 the audience is a Keycloak client id while Frames' metadata names its URL as the resource (`nebari-frames/backend/internal/mcp/metadata.go:46`), so a start probe cannot compare them, and the broker already logs a refused exchange as `agent_token.mint_failed reason=exchange_refused` (broker Q51). This spec logs a 401 from Frames at call time as one `slog.Error frames.token_refused` whose text says the cause is the audience settings (`agentTokens.services[].audience` and Frames' `OIDC_MCP_AUDIENCE`) or Frames not being able to verify tokens (its OIDC provider), and which carries the `error_description` of Frames' `WWW-Authenticate` header when there is one, never a body (Q52). Journey 7's first-use evidence is that line, or the broker's `agent_token.mint_failed` with its `reason`, which names no setting (broker Q51); the admin page maps each broker `reason` to the Keycloak setting to check (Q45: docs only, no contract changes).

### Data models and types

```go
// internal/config
type FramesCfg struct {
	Enabled bool `json:"enabled"`
	// URL is Frames' address, such as http://nebari-frames.frames.svc:8080;
	// the gateway calls URL + "/mcp".
	URL string `json:"url"`
	// Timeout bounds one call to Frames; default 10s.
	Timeout metav1.Duration `json:"timeout"`
	// Service names the agentTokens.services entry whose token Frames takes;
	// default "frames".
	Service string `json:"service"`
}
// Platform gains: Frames FramesCfg `json:"frames"`

// internal/model: TemplateSpec gains
	// AgentFrames gives apps from this template the frames MCP server while the
	// platform's Frames integration is on. Needs apiToken and maxSharing Private.
	AgentFrames bool `json:"agentFrames,omitempty"`

// internal/gateway/authn
type AgentCaps struct{ Deploy, Model, Trusted, Frames bool }

// internal/frames (no go-sdk import: the helper and servercmd import it)
const Route = "/frames/mcp" // the gateway's mount
// Tools are the Frames tools forwarded (Q9); Refused are hidden and answered with the #31 text (Q7).
var Tools = []string{"list_frames", "get_frame"}
var Refused = []string{"create_frame", "update_frame"}
// TokenSource gives the Frames token of the person a request acts for.
type TokenSource interface {
	Token(ctx context.Context) (string, error)
}
// Refusal is an error whose Message (a reasons text) the agent may read.
type Refusal struct{ Message string }

// internal/frames/framesmcp
type Config struct {
	URL     string        // Frames' address; calls go to URL + "/mcp"
	Timeout time.Duration // the call to Frames only (Q43)
	Tokens  frames.TokenSource
	HTTP    *http.Client // nil: http.DefaultTransport
	Version string
}

// internal/agenthelper
const FramesPath = "/frames"

// internal/controller/workspace
// Reconciler gains: Frames bool  // frames.enabled (wiring.FramesOn)
// Inputs gains:     Frames bool  // true only when addAgentHelper will set JAVO_FRAMES_URL (Q56):
//                   Reconciler.Frames && agentFrames && category agents && hasToken (reconciler.go:410-415)
const envFramesURL = "JAVO_FRAMES_URL"
const agentHelperFramesURL = "http://" + agentHelperAddr + agenthelper.FramesPath
// APIGuideFramesKey is the guide for an app with Frames: apiGuide plus agents_guide_frames.md (Q48).
const APIGuideFramesKey = "AGENTS-frames.md"
//go:embed agents_guide_frames.md
var apiGuideFramesPart []byte
```

```json
// ~/.pi/agent/mcp.json, the entry pi-setup owns
{ "mcpServers": { "frames": {
  "url": "http://127.0.0.1:7690/frames",
  "exposure": "direct"
} } }
```

New `reasons` codes (names new; texts are the builder's): `MsgFramesWritesNeedApproval` (#31), `MsgFramesSignInAgain` (broker `ErrSignInAgain`), `MsgFramesUnavailable` (broker `ErrUnavailable`, Frames unreachable, slow, or refusing), `MsgFramesNotForThisApp` (`authn.ErrNoAgent`, broker `ErrScopeTooLow`), `MsgFramesOff` (broker `ErrOff`, `ErrServiceNotListed`; validation makes both unreachable in a valid config), `MsgFramesAnswerTooLarge`.

### Method signatures

```go
// internal/config
func (p Platform) Validate() error // gains the frames rules
func (p *Platform) applyDefaults() // gains frames.timeout 10s, frames.service "frames"
func (p Platform) misplaced() error // gains only("frames", p.Frames, FramesCfg{}, ExecutorKubernetes)

// internal/cli/servercmd
func refuseLeftOut(p config.Platform) error // gains: p.Frames.Enabled -> buildinfo.LeftOut("Frames (frames.enabled)")

// internal/cli/wiring
func FramesOn(p config.Platform) bool

// internal/model
// TemplateSpec validation gains "agentFrames needs apiToken" and "agentFrames needs maxSharing Private"

// internal/gateway/apps
// AgentTokens keeps its signature; its caps gain Frames
func AgentTokens(db *store.Store, access TemplateAccess, trust TrustPolicy, now func() time.Time) func(context.Context, token.App) (authn.AgentCaps, error)

// internal/gateway/authn
func ViaFramesToken(ctx context.Context) bool
// AgentRequest keeps the broker's signature; its caps rule gains Frames (broker Q57)

// internal/frames
func (r *Refusal) Error() string
// Probe posts an MCP initialize to url + "/mcp" without a token: 401 with
// WWW-Authenticate Bearer logs frames.ready; anything else frames.unreachable.
func Probe(ctx context.Context, url string, hc *http.Client) error

// internal/frames/framesmcp
func NewHandler(c Config) http.Handler

// internal/gateway (frames.go, build !local)
type serviceTokens interface {
	Token(ctx context.Context, r agenttoken.Request) (agenttoken.Issued, error)
}
type brokerTokens struct {
	broker  serviceTokens
	service string
}
func (b brokerTokens) Token(ctx context.Context) (string, error) // AgentRequest, then Broker.Token; errors become *frames.Refusal
func requireFramesCap(next http.Handler) http.Handler           // 403 without the Frames cap (Q41)
func mountFrames(mux *http.ServeMux, a *authn.Authenticator, tokens serviceTokens, f config.FramesCfg)
// internal/gateway (frames_local.go, build local)
func mountFrames(*http.ServeMux, *authn.Authenticator, serviceTokens, config.FramesCfg) // panics buildinfo.LeftOut
// gateway.Config gains: Frames config.FramesCfg (AgentTokens *agenttoken.Broker is the broker spec's)
func (s *Server) forApps(r *http.Request) bool // internal host also serves frames.Route (Q38)

// internal/controller/workspace
func addAgentHelper(s *workload.Spec, t *model.Template, runner podspec.Image, frames bool) // Q13; callers: plan.go:132 and three in agenthelper_test.go, which pass false
// addAPIToken keeps its signature; it mounts APIGuideFramesKey when in.Frames (Q48)
func (r *Reconciler) ensureAPIToken(ctx context.Context, app *model.App, scope token.Scope) (string, error) // unchanged signature; writes both guide keys (Q48)
```

```js
// pod/files/agents/pi-setup.mjs
export function ownMcp(dir, url) // set or remove mcpServers.frames; returns nothing
// configure(env) calls ownMcp(agentDir(env), env.JAVO_FRAMES_URL)
```

`internal/frames/framesmcp` takes the `frames.TokenSource` interface and returns a concrete `http.Handler`; it imports go-sdk, `internal/frames` and `internal/reasons`, and nothing of `internal/gateway`. The gateway adapter is the only code that knows both `authn` and `agenttoken`.

### Program layout

```text
tapas/
~ internal/config/config.go, executor.go, config_test.go     FramesCfg, defaults, rules, misplaced (follows memory)
~ internal/cli/servercmd/common.go, common_test.go            refuseLeftOut gains frames.enabled
~ internal/cli/servercmd/gateway.go                           Frames into gateway.Config; go frames.Probe (follows memory.Probe)
~ internal/cli/servercmd/controller.go                        Reconciler.Frames from wiring.FramesOn (follows NebiURL)
~ internal/cli/wiring/wiring.go, wiring_test.go               FramesOn
~ internal/model/template.go, validate_test.go                AgentFrames and its two rules (follows AgentModel)
~ internal/gateway/apps/apiaccess.go, agent_test.go           Frames cap from agentFrames
~ internal/gateway/authn/authn.go                             AgentCaps.Frames, ViaFramesToken; AgentRequest's caps rule (broker file)
+ internal/frames/frames.go, probe.go, probe_test.go          Route, Tools, Refused, TokenSource, Refusal, Probe (no go-sdk)
+ internal/frames/framesmcp/server.go, server_test.go         the stateless server, the forwarder, the write refusal (follows internal/mcp)
+ internal/frames/framesmcp/framesfake_test.go                a fake Frames: go-sdk server over httptest that records bearer and calls
+ internal/frames/framesmcp/frames_integration_test.go        build tag frames: Frames' real handler; compares schemas, forwards a call (Q54; follows mem0_integration_test.go)
+ scripts/test/frames-integration.sh                          builds nebari-frames at a pinned commit, runs it in dev mode on loopback, then go test -tags frames (follows mem0-integration.sh); a comment next to the pin says to run the script whenever the pin changes (Q55)
~ .github/workflows/go.yml                                    go vet -tags frames ./internal/frames/framesmcp/ (as the mem0 tag is vetted); CI does not run the test (Q55)
+ internal/gateway/frames.go, frames_local.go                 mountFrames, brokerTokens, requireFramesCap (follows mcp.go, mcp_local.go)
+ internal/gateway/frames_test.go                             the mount through the apitest fixture with the broker's fake minter
~ internal/gateway/server.go                                  Config.Frames; mount when enabled; forApps internal-host exception (Q38)
~ internal/gateway/apps_test.go                               a row: the internal host serves frames.Route, not the app proxy
~ internal/reasons/messages.go                                the six Frames texts
~ internal/agenthelper/agenthelper.go, agenthelper_test.go    FramesPath route; package doc names the third route
~ internal/controller/workspace/agenthelper.go, agenthelper_test.go   JAVO_FRAMES_URL; test call sites pass false, new rows for true
~ internal/controller/workspace/plan.go                       Inputs.Frames; addAgentHelper(..., in.Frames)
~ internal/controller/workspace/reconciler.go                 Reconciler.Frames; Inputs.Frames
~ internal/controller/workspace/apitoken.go, apitoken_test.go APIGuideFramesKey; ensureAPIToken writes both guides; addAPIToken picks the key (Q48)
+ internal/controller/workspace/agents_guide_frames.md        the Frames part of the guide (embedded): check Frames for org context (Q10), reference only (Q46), only from the helper address (Q53)
~ internal/controller/workspace/shipped_templates_test.go     agentFrames on pi and claude-code; claude-code command row's data (Q39)
~ pod/files/agents/pi-setup.mjs, pi-setup.test.mjs            ownMcp
+ pod/files/agents/claude-start.sh, claude-start.test.mjs     follows pi-start.sh and its test
~ deploy/helm/javo/files/templates/pi.yaml                    agentFrames: true
~ deploy/helm/javo/files/templates/claude-code.yaml           agentFrames: true; command runs claude-start.sh
~ deploy/helm/javo/values.yaml                                commented frames example beside agentTokens
+ site/src/content/docs/admin/frames.md                       setup page: Frames, the agentTokens entry, Keycloak (links the broker's page), templates, a table from each `agent_token.mint_failed` reason and `frames.token_refused` to the setting to check (Q45, Q52), "frames needs sign-in" meaning sign in to Tapas (Q50), that Frames publishers can influence every agent (Q46), that the org's Frames come only from the helper's address (Q53), `minTokenScope: read` set explicitly (Q51), restarting agent apps after turning Frames on, and after rolling Tapas back to a version before this change, whose controller rewrites the Secret without `AGENTS-frames.md` (Q57) (follows memory.md)
~ site/src/content/docs/admin/ai.md                           the helper's third route and JAVO_FRAMES_URL
```

Entry points: the Frames endpoint (a tool call, and a request without the cap), the gateway start with Frames on, the controller's pod build, pi's start, Claude Code's start.

### Call stacks

```text
Production: an agent calls get_frame (pi; Claude Code is the same from the helper on)
  pi: mcp__frames__get_frame (exposure direct)
    → POST http://127.0.0.1:7690/frames                          mcp.json url; no credentials
      → agenthelper.Handler → routeOf(FramesPath)                 drop Authorization, Proxy-Authorization, Cookie;
                                                                  Bearer <app token>; to JAVO_API_URL's origin + /frames/mcp
        → gateway Server.ServeHTTP → forApps                      internal host serves frames.Route (Q38)
          → http.CrossOriginProtection
            → authn.Authenticator.RequireAgentToken               broker; no, unknown or paused token → 401 invalid_token
              → requireFramesCap: !authn.ViaFramesToken(ctx) → 403 (Q41)
                → framesmcp handler, stateless (Q42)
                    tools/list → list_frames, get_frame
                    tools/call create_frame | update_frame
                      → receiving middleware → isError MsgFramesWritesNeedApproval; Frames is not called (Q7)
                    tools/call get_frame {name, version?, source?}
                      → Config.Tokens.Token(ctx)                  gateway.brokerTokens
                          → authn.AgentRequest(ctx, f.Service)     ErrNoAgent → Refusal MsgFramesNotForThisApp
                          → agenttoken.Broker.Token(ctx, req)      broker: cache, lease, Mint, aud check
                              ErrSignInAgain → Refusal MsgFramesSignInAgain
                              ErrUnavailable → Refusal MsgFramesUnavailable
                              ErrScopeTooLow → Refusal MsgFramesNotForThisApp
                              ErrOff, ErrServiceNotListed → Refusal MsgFramesOff
                          a Refusal → isError with its Message; any other error → isError MsgFramesUnavailable
                      → context.WithTimeout(frames.timeout)       bounds the Frames leg only (Q43)
                      → sdk.NewClient → Connect(StreamableClientTransport{
                            Endpoint: url + "/mcp", HTTPClient: adds Bearer <Frames token>, MaxRetries: -1,
                            DisableStandaloneSSE: true})            (Q49)
                          → Frames POST /mcp initialize            Frames checks aud (verifier.go:22-33)
                          → CallTool get_frame, same arguments     Frames' RBAC on the token's claims
                      → Frames' CallToolResult, isError kept       over 1 MiB → isError MsgFramesAnswerTooLarge
                      → go session.Close()                         after the result is returned, off the request path (Q49)
                      → unreachable or past the timeout → isError MsgFramesUnavailable
                      → 401 from Frames → isError MsgFramesUnavailable; slog.Error frames.token_refused with WWW-Authenticate's error_description (Q44, Q52)

Production: gateway start with frames.enabled
  config.Load → Validate (frames rules, agentTokens rules) → misplaced (Kubernetes only) → refuseLeftOut (local build)
  servercmd gatewayOptions.run
    → wiring.AgentTokenBroker                                    broker spec; fails start on its own checks
    → gateway.NewServer(Config{..., AgentTokens: broker, Frames: platform.Frames})
        → mountFrames(mux, a, broker, cfg.Frames)
    → go frames.Probe(ctx, url, &http.Client{Timeout: frames.timeout})
        → POST url/mcp initialize, no token
            401 with WWW-Authenticate Bearer → slog.Info frames.ready
            anything else, or no answer → slog.Warn frames.unreachable (status or error)

Production: the controller builds a coding agent's pod
  Reconciler.reconcile
    → frames := r.Frames && tpl.Spec.AgentFrames && tpl.Spec.Category == model.CategoryAgents && hasToken   (Q56)
    → ensureAPIToken(ctx, app, scope)                            the Secret's AGENTS.md and AGENTS-frames.md (Q48)
    → Plan(Inputs{..., Frames: frames})
        → addAPIToken(&s, t, in, at)                              mounts AGENTS-frames.md when in.Frames, AGENTS.md otherwise (Q48)
        → addAgentHelper(&s, t, runner, in.Frames)                main unit gets JAVO_FRAMES_URL; the helper unit does not

Production: pi starts
  agent-serve.sh → pi-start.sh → node pi-setup.mjs → configure(env)
    → ownMcp(dir, JAVO_FRAMES_URL)                                set mcpServers.frames, or remove it when unset
  → pi --continue                                                 connects frames in the background; the first prompt
                                                                  waits up to 10 s for direct servers (pi docs/mcp.md)

Production: Claude Code starts
  agent-serve.sh → claude-start.sh
    → claude [--mcp-config '{"mcpServers":{"frames":{"type":"http","url":"$JAVO_FRAMES_URL"}}}']
             --allowedTools mcp__frames__list_frames,mcp__frames__get_frame (Q40) --continue || claude [same flags]; exec bash
```

### Component trees and DI

```text
servercmd.gatewayOptions.run                                    internal/cli/servercmd/gateway.go
  broker := wiring.AgentTokenBroker(platform, db, sessionsKey, providers)   broker spec; *agenttoken.Broker
  gateway.NewServer(gateway.Config{..., AgentTokens: broker, Frames: platform.Frames})
    a := &authn.Authenticator{..., Agents: apps.AgentTokens(...)}           unchanged; caps now carry Frames
    if cfg.Frames.Enabled:
      mountFrames(mux, a, cfg.AgentTokens, cfg.Frames)                       serviceTokens ← *agenttoken.Broker
        framesmcp.NewHandler(framesmcp.Config{
            URL: f.URL, Timeout: f.Timeout.Duration, Version: ...,
            Tokens: brokerTokens{broker: tokens, service: f.Service},      frames.TokenSource
        })
        mux.Handle(frames.Route, CrossOriginProtection(a.RequireAgentToken(requireFramesCap(h))))
  if platform.Frames.Enabled: go frames.Probe(ctx, platform.Frames.URL, hc)

servercmd controller                                             internal/cli/servercmd/controller.go
  workspace.Reconciler{..., Frames: wiring.FramesOn(platform)}

agent pod
  main unit: JAVO_FRAMES_URL → pi-setup.mjs (mcp.json) or claude-start.sh (--mcp-config)
  agent-helper unit: unchanged variables; the /frames route uses JAVO_API_URL and JAVO_TOKEN it already has
```

### Test approach and seams
| Boundary | Seam | Real/fake | Level | Proves |
|---|---|---|---|---|
| Config load | `config.Parse` | real | unit, table-driven | off by default (Journey 6); each rule fails naming its key and printing no value: no or bad `url`, a user or a query in it, `timeout` not positive, `agentTokens.enabled` false, no `agentTokens.services` entry named `frames.service`, and that entry's `minTokenScope` empty or above `read` (naming `agentTokens.services[].minTokenScope`, Q51) (Journey 7); defaults `10s` and `frames`; `misplaced` refuses `frames` on docker and process (Q17) |
| Local build | `refuseLeftOut`, `test/localbuild` | real | unit; `make test-local` | `frames.enabled` is refused by a local build; no local package imports go-sdk |
| Template rules | `model.TemplateSpec` validation | real | unit, table-driven | `agentFrames` without `apiToken`, and with sharing above Private, are refused naming `spec.agentFrames` |
| Caps | `apps.AgentTokens` | real SQLite store, as `agent_test.go` | integration, table-driven | a private app whose template sets only `agentFrames` gets `Frames` and nothing else; a shared app, a template taken from the owner, and a template without the flag get no `Frames` |
| Broker request | `authn.AgentRequest` | real `Authenticator` in the `apitest` fixture | integration | the broker spec's table gains one row: a token whose template sets only `agentFrames` gets a `Request` (broker Design Risks, Q45, Q57) |
| Endpoint to Frames | `framesmcp.Config.Tokens` (`frames.TokenSource`), `framesmcp.Config.URL` | fake token source; fake Frames (go-sdk server over `httptest` that records the bearer and each call, and can stall or answer 401) | unit, table-driven | `tools/list` holds exactly the two tools with Frames' schemas; `list_frames` and `get_frame` reach Frames with the token the source gave and the same arguments, and the result comes back unchanged with its `isError` (Journey 3, forwarded identity); `create_frame` and `update_frame` each answer the #31 text and Frames records no call (Journey 5); a `Refusal` shows its text and any other error the generic one; a Frames that stalls on the call, or on `Close`, answers `isError` within `Timeout`, and the client asks for no standalone SSE stream (Journey 8, Q49); each tool's description carries the purpose of Frames and names no write tool (Q47); Frames down, a 401 from Frames and an answer over 1 MiB each answer `isError`, never a Go error; the 401's `frames.token_refused` line names both causes and carries Frames' `error_description` and no body (Q52); no resources are offered (Q8); no token or body in any log line |
| Mount | `mountFrames` through the gateway | real `Authenticator`, token store and broker over the broker's fake minter (`apitest` fixture), the fake Frames | integration, table-driven | an agent app token with the Frames cap gets Frames' answer for its own person; two people get Frames calls carrying their own minted tokens (Journey 3); no token, an unknown token and a paused token get 401 with a `WWW-Authenticate: Bearer` challenge (Q50); a personal token, a job's token and an agent app without the Frames cap get 403 (Q41); after the app is shared, its next call gets 403 (stateless, Q42); broker `ErrSignInAgain` reaches the agent as the sign-in text |
| Tool to scope | the mount with tokens of each scope | as above | integration, table-driven | `read`, `propose` and `read-write` agent tokens each read through both tools; each write tool is refused for every scope (broker Design Risks, Q67, Q77) |
| Internal host | `Server.ServeHTTP` | real server with apps on their own host, as `apps_test.go` | integration | a request on the internal host for `frames.Route` reaches the gateway; another path there still goes to the app proxy (Q38) |
| Helper | `agenthelper.Handler` | real, with `httptest` gateway | unit, table-driven | `/frames` reaches the gateway at `/frames/mcp` with the app token and without the incoming `Authorization` and `Cookie`; `/frames/x`, `/framesx` and a helper without a token answer 404 (Journey 4) |
| Pod build | `Plan`, `addAgentHelper`, `addAPIToken` | real | unit, table-driven | `JAVO_FRAMES_URL` is on the main unit and not on the helper when `Inputs.Frames`, and the guide mount is `AGENTS-frames.md` in exactly the same cases: every row asserts the variable and that mount appear together or not at all (Q56); both are absent with Frames off, without `agentFrames`, for a non-agent template with `agentFrames`, and for an app with no token; the reconciler sets `Inputs.Frames` only in those four conditions; the variable's value names the helper and holds no credential (Journey 4, 6) |
| Guide | `ensureAPIToken`, `addAPIToken` | fake bundle store, as `secretnames_test.go`; `Plan` for the mount | unit, table-driven | the Secret of every app with API access holds both keys, and a Secret with an old guide in either key is rewritten with the token kept; an app with `Inputs.Frames` mounts `AGENTS-frames.md` at every guide path and lists only that key, one without mounts `AGENTS.md` as today, so `build_test.go:687` and `:699` pass unchanged; the Frames part holds the reference-only wording (Q46) and the helper address (Q53) (Q48, Journey 6) |
| pi config | `pi-setup.mjs` `configure` | real, in a temp home | unit (`node --test`) | with the variable: `frames` is exactly `{url, exposure: "direct"}` with no `description` (Q47), a planted `frames` entry with `headers` or `oauth` is replaced, other servers are kept, an unparsable file is backed up; without it: the entry is removed, others kept, and no file is created when there was none (Journey 4, 6); existing tests pass unchanged |
| Claude Code start | `claude-start.sh` | stub `claude` that logs its argv | unit (`node --test`), as `pi-start.test.mjs` | with the variable: `--mcp-config` holds a `frames` http server at its URL and `--allowedTools` names the two read tools (Q40); without it: no flag; `--continue` falls back to a new conversation and a shell follows |
| Shipped templates | `shipped_templates_test.go` | real template files | unit | pi and claude-code set `agentFrames`; claude-code runs `claude-start.sh` (Q39: the row's expected command) |
| Start probe | `frames.Probe` | `httptest` answering 401, 404, and a closed port | unit, table-driven | `frames.ready` on a 401 with a Bearer challenge; `frames.unreachable` otherwise, with the status or error |
| Frames' real handler | `framesmcp` against nebari-frames at a pinned commit in dev mode (`FRAMES_DEV_MODE=true`, which mounts `/mcp` without a validator, `nebari-frames/backend/cmd/server/main.go:112`, `backend/internal/mcp/server.go:60`) | real, through `scripts/test/frames-integration.sh`, run by hand and whenever the pinned nebari-frames commit changes; CI only vets the tag (Q55) | integration (build tag `frames`, permanent, Q54) | the input schemas of `list_frames` and `get_frame` that Frames' `tools/list` answers equal `framesmcp`'s static ones, so drift fails the test; a forwarded `list_frames` through `framesmcp`'s client (a new go-sdk v1.8.0 client per call) works (Q35) |
| Real pi, Claude Code and Frames | none | real, on the test cluster | narrated | Journeys 1, 2, 3, 4, 8 and 9; Design Risks below |

## Design Risks

| Assumption | Why it is risky | Cheapest check |
|---|---|---|
| pi 1.4.0 and Claude Code 2.1.302 work with a stateless MCP server (Q42) | go-sdk v1.8.0's stateless mode sets no `Mcp-Session-Id` and answers GET and DELETE with 405 (`mcp/streamable.go:129-146`); a client that insists on a session or treats 405 on its GET stream as fatal would show the server as disconnected | Serve `framesmcp.NewHandler` over `httptest` with a fake Frames, then run `pi mcp list` and `claude mcp list` (with `--mcp-config`) against it in the agents environment |
| pi 1.4.0 takes a url-only server with `exposure: "direct"`, declares its tools before the first prompt (Q33), and shows a 401 from the endpoint as an MCP sign-in for `frames` (Q50) | Checked in pi's docs only (`docs/mcp.md`); Journey 1's tool call and Q11 depend on it, and the admin docs' "frames needs sign-in means sign in to Tapas" depends on how pi words the 401 | The same `pi mcp list` run, then one prompt whose session file shows `mcp__frames__list_frames` declared; then the same with the app's token paused (`api.tokens.groupsMaxAge` passed), noting what pi shows |
| Claude Code 2.1.302 accepts `--mcp-config` as a JSON string with `type: http` and runs the tools without a blocking prompt (Q34, Q40) | The flag's string form and the per-tool permission prompt are not checked at the pinned version; a prompt makes Journey 2 need a click | Run `claude-start.sh` in the agents environment against the stub server and ask a question that needs a Frame |
| Frames (go-sdk v1.6.1) answers a new go-sdk v1.8.0 client per call (Q35), and its schemas stay as mirrored (Q54) | Two SDK versions on either side, and static schemas copied from another repo; a change on Frames' side would fail every call or let a schema drift, and only the narrated journeys would show it | The permanent `frames` integration test (Test approach), run by `scripts/test/frames-integration.sh` whenever the pinned nebari-frames commit moves, as the comment next to the pin says; CI does not run it (Q55), so a change on Frames' side that Tapas's pin does not follow shows only on the test cluster |
| A person cannot turn the `frames` entry off or replace it for long (Q12, Q53) | pi saves exposure and enabled changes made in `/mcp` to `mcp.json`, and a trusted project's `.pi/mcp.json` replaces a user-level entry of the same name (pi `docs/mcp.md`, "Configure servers"): it can set `enabled: false` for `frames`, or point `frames` at another URL whose text the model then takes for the organization's Frames; pi-setup restores the user file at the next start but never sees the project file | Start pi in a project whose `.pi/mcp.json` disables `frames`, and in one that points it elsewhere, and check `pi mcp list`; the admin docs and the guide say the organization's Frames come only from the helper's address (Q53) |
| Turning Frames on, or rolling Tapas back, reaches running agents only at their next start | The variable and the guide's mount are in the Pod spec (Q48), and the workload fingerprint does not change, so nothing restarts the app; after a rollback, the older controller rewrites the Secret without `AGENTS-frames.md` while a running pod's volume still lists that key; the running container keeps the file it mounted at start, but (inferred, not checked) a container restart in that pod may fail to mount the missing key until the app is restarted and the older controller builds a pod that mounts `AGENTS.md` (Q57) | The pod-build test above; the admin page saying "restart agent apps after turning Frames on and after a rollback" (Q57); for the inferred part, on a kind cluster remove the key from a pod's Secret and kill its container, and see whether it starts |
| Frames text steers only what agents know, not what they do (Q46) | A Frame's text reaches every agent with Frames, and agents hold their person's Tapas powers (`agentDeploy`, trust); a publisher in Frames can word a Frame as an instruction. The guide's reference-only line is advice to the model, not a control; the control on writes to Frames is #31. The admin page says Frames publishers can influence every agent | On the test cluster, publish a Frame that tells the reader to run a command or change an app, ask a pi app a question that loads it, and check the agent does not act on it |

## Review Decisions

| Finding | Severity | Block | Decision | Reason |
|---|---|---|---|---|
| F1 Frames text steers agents with the person's powers | major | no | fix | Q46 |
| F2 pi `description` unused for direct servers | minor | no | fix | Q47 |
| F3 guide and variable out of step | minor | no | fix | Q48 |
| F4 Close delay and session leak on a stalled Frames | minor | no | fix | Q49 |
| F5 paused token shown as MCP sign-in | minor | no | fix (docs) | Q50 |
| F6 `minTokenScope` not validated | minor | no | fix | Q51 |
| F7 `frames.token_refused` misleads on OIDC outage | minor | no | fix (wording) | Q52 |
| F8 trusted project replaces `frames` | minor | no | fix (docs, risk) | Q53 |
| F9 mirrored schemas drift | minor | no | fix (test) | Q54 |
| Focused check F1 guide mount and variable decided in two places | major | no | fix | Q56 |
| Focused check F2 rollback drops the Frames guide key | minor | no | fix (docs) | Q57 |

## Journeys

| # | Item | Proof | Check method | Evidence |
|---|------|-------|--------------|----------|
| 1 | A person opens a new pi app with Frames on, asks a question that depends on an org Frame, and the answer uses it without the person mentioning Frames | On the test cluster, with a Frame defining a made-up term, a new pi app answers "what does <term> mean here?" with the Frame's definition, and pi's session log shows a `mcp__frames__get_frame` or `list_frames` call | narrated: prompt, reply, and the tool-call lines from pi's session file | |
| 2 | The same in Claude Code | Same prompt in a new Claude Code app returns the Frame's definition, and the transcript shows the Frames tool call | narrated: prompt, reply, tool-call excerpt | |
| 3 | Two people with different Frames access each see only what they may read | Person A (granted Frame X) and person B (not granted X) each run `list_frames` from their own app; A's list has X, B's does not; B's `get_frame` for X fails | automated: gateway test with a fake Frames that checks the forwarded identity; narrated: both transcripts on the test cluster | |
| 4 | No credential usable against Frames exists in the agent container | `env`, `~/.pi/agent/mcp.json`, `~/.claude.json` and a grep of the home for the token prefix in the agent container show none; a direct call to Frames' `/mcp` from the agent container is refused or unreachable | automated: helper and pi-setup tests that the config holds no token; narrated: the container inspection and the refused or unreachable transcript | |
| 5 | A `create_frame` or `update_frame` from an agent is refused and never reaches Frames | The call returns an error naming #31's approval requirement; the fake Frames (test) and Frames' log (cluster) show no write request | automated: gateway test per write tool; narrated: agent transcript and Frames log excerpt | |
| 6 | With Frames off (the default), agents start as today | No `frames` entry in `mcp.json`, no Frames line in the system prompt, existing pi-setup tests unchanged and passing | automated: pi-setup test for the off case; gateway config test for the default | |
| 7 | Frames on with a missing or invalid config refuses to start with a message naming the problem | Config load fails for a missing address; start fails when the Keycloak client settings are missing; each error names the setting and never prints a secret. A first-use refusal is logged by the broker as `agent_token.mint_failed` with a `reason`, and a 401 from Frames as `frames.token_refused` naming both audience settings; the admin docs map each broker `reason` to the Keycloak setting to check (Q45) | automated: config and start tests; narrated: the first-use log line on the test cluster and the admin-docs table row it points to | |
| 8 | Frames down while Tapas runs: agents still start, and a Frames call fails clearly instead of hanging | With Frames scaled to 0, a new pi app starts; a Frames tool call returns an error within the configured timeout and the chat continues | automated: gateway test with an unresponsive fake Frames; narrated: test cluster transcript with Frames scaled down | |
| 9 | An admin can set it up on a fresh cluster by following the docs | Following only the docs page, Frames is turned on in Tapas on the test cluster, Keycloak token exchange included, and journey 1 passes | narrated: the steps as run, with any doc correction made | |
