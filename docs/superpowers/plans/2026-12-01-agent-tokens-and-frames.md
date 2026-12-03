# Agent token broker and Frames integration Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** With an admin switch on, Tapas keeps one sealed Keycloak offline token per person and a gateway broker mints short-lived, single-audience tokens from it, and every pi and Claude Code app gets a read-only `frames` MCP server that calls Nebari Frames as its person through the helper sidecar and that broker.

**Architecture:** A second `prompt=none` request after each sign-in collects an offline token, which `internal/store` keeps sealed in `person_offline_tokens` under a per-person write lock and a database-clock refresh lease. `internal/gateway/agenttoken` refreshes it and exchanges (RFC 8693) for the audience listed in `agentTokens.services`, behind `authprovider.OfflineMinter` implemented by `authoidc`; revocations wait in `person_offline_revocations` until Keycloak gives a final answer, and a janitor and a switch-off `Purge` end tokens at Keycloak. The Frames endpoint `/frames/mcp` (outside `/api/`, behind `RequireAgentToken`) forwards `list_frames` and `get_frame` to Frames with the broker's token; agents reach it at the helper's `/frames` route, so the agent container holds no credential.

**Tech Stack:** Go (module `github.com/nebari-dev/javo`), goose + sqlc on SQLite and Postgres, Tink AEAD, go-oidc v3.21.0, golang.org/x/oauth2 v0.37.0, huma, go-sdk (MCP) v1.8.0, React + vitest (UI), Node `node --test` (pod scripts), Helm chart tests, Astro docs site, `curl` and `jq` against Keycloak on the test cluster.

**Spec:** `docs/superpowers/specs/2026-11-30-agent-token-broker-design.md` (slices 1-19) and `docs/superpowers/specs/2026-11-30-frames-integration-design.md` (slices 20-25). Executors read the spec of their slice. Where a task says "the spec's test row X", that row of the spec's "Test approach and seams" table is the test list and its assertions; where it names a signature, the spec's "Method signatures" or "Data models and types" block is the exact source.

## Journeys

Copied from both specs. The broker spec's items keep their numbers 1-11. The Frames spec's items 1-9 are numbered 12-20 here (Frames N is item N+11), because `Advances journeys:` takes plain integers; the rows are otherwise verbatim.

| # | Item | Proof | Check method | Evidence |
|---|------|-------|--------------|----------|
| 1 | (Evidenced at the Frames slice, Q52) With the switch on, a person signs in, closes the browser, and later (past Keycloak's SSO idle timeout) their pi app still reads a Frame as them | On the test cluster with the realm's SSO idle shortened to 2 minutes: sign in, close the browser, wait 5 minutes, `list_frames` from the person's pi app returns their Frames; Frames' log shows the call with the person's subject | narrated: timestamps, pi transcript, Frames log excerpt | |
| 2 | (Evidenced at the Frames slice, Q52) The same holds well beyond the browser session, while the offline token is within Keycloak's offline limits and the last sign-in is within `api.tokens.groupsMaxAge` (default 7 days, configurable) | Same as 1 after the next day (or with the realm's SSO max shortened to 5 minutes and a 10-minute wait) | narrated: timestamps and transcript | |
| 3 | The token a service receives names the person as subject, carries the claims the service decides permissions with, and is issued for that service only | Decoded token: `sub` is the person, `email` and the groups claim are present, a person in a group sees that group's Frames, `aud` is exactly Frames' audience; the broker refuses a minted token whose `aud` is anything else; Frames refuses a token minted for a second test audience | automated: broker test against a fake token endpoint returning a wrong or extra audience; narrated: decoded token and Frames' refusal of the other-audience token on the test cluster | Partial (2026-12-03, demo cluster `powershift`, Tapas `integration/all-open-prs` at 17232af): agent calls reached Frames as the person (`agent_token.issued` with `person=<owner>`, row 5). Still open: decoded token (`sub`, `email`, groups, `aud`) and Frames refusing a token minted for a second audience. |
| 4 | No offline token outside the sealed database column | Grep of gateway and controller logs for the token and its prefix finds nothing; the API responses for Settings and admin views carry no token; agent pod env and home carry none; the database column holds only sealed values (`v1.` prefix), and opening it without the key fails | automated: storage test that the column is sealed and bound to the row; log-redaction test; narrated: grep transcripts on the test cluster | Partial (2026-12-03, demo cluster): the gateway log (`kubectl -n javo logs deploy/javo -c javo --since=4h`, 95 lines) has no `eyJ` (gateway and controller run in one pod). Still open: API responses, agent pod env and home, the sealed column. |
| 5 | Every token handed out is logged with person, agent and service, never contents | One structured log line per mint with those three fields; no token bytes in it | automated: broker test capturing slog output | Narrated (2026-12-03, demo cluster): gateway log lines `agent_token.issued` at 15:20:23Z and 15:28:20Z, one per Frames call, each with `person`, `agent_kind=app`, `agent_id=javo-apps/<owner>-pi-coding-agent-app`, `service=frames` and `cached` (first false, then true within the burst); no token bytes. Automated broker test: not re-run here. |
| 6 | The broker refuses a service the admin has not listed | A request for an unlisted service returns an error and makes no call to Keycloak | automated: broker test with a fake Keycloak that fails the test on any call | |
| 7 | Revoked in Settings, revoked by an admin, person removed, revoked in Keycloak (the user disabled, or their offline sessions for Tapas's client ended, Q91): the next agent call fails with "sign in to Tapas again" and the stored token is gone | Each of the four cases: the row is deleted, the cached service token is dropped, the agent's next call returns the sign-in error | automated: table-driven test of the four cases; narrated: Keycloak-side revoke on the test cluster | |
| 8 | A person who has not signed in since the switch was turned on gets the sign-in error, and after signing in it works | Agent call before sign-in returns the error; after one sign-in the same call succeeds | automated: broker test with no stored token; narrated: test cluster transcript | |
| 9 | With the switch off (the default), sign-in requests no offline token, nothing is stored, and the broker hands out nothing | Sign-in request has no `offline_access`; no rows; the broker answers "off" | automated: sign-in and broker tests for the off case | |
| 10 | Switch on without the needed Keycloak settings fails at start naming the setting | Config load or start fails with an error naming the missing setting, printing no secret | automated: config and start tests | |
| 11 | Two people's agents at once each get only their own person's token | Concurrent requests for persons A and B from their own agents: each receives a token whose `sub` is its own person; an agent of A cannot request for B | automated: concurrent broker test with `-race`; gateway test that the person comes from the caller's token, not the request | |
| 12 | A person opens a new pi app with Frames on, asks a question that depends on an org Frame, and the answer uses it without the person mentioning Frames | On the test cluster, with a Frame defining a made-up term, a new pi app answers "what does <term> mean here?" with the Frame's definition, and pi's session log shows a `mcp__frames__get_frame` or `list_frames` call | narrated: prompt, reply, and the tool-call lines from pi's session file | Partial (2026-12-03 15:28Z, demo cluster, owner's pi app): prompt "what days should we deploy a new app on"; with no mention of Frames, pi called `mcp__frames__get_frame` for `operating-manual`, `program-core`, `nebari-engineering-context`, `gtm-delivery` (78-129 ms each) and answered "None of your organization's Frames set a deploy-day policy. I checked the operating manual, program-core, the Nebari engineering context and the go-to-market Frame." Tempo: `POST /frames/mcp` spans from service `javo` at 15:17:14Z, 15:20:23Z, 15:20:25Z and 4 at 15:28:20Z. Screenshot from the owner. Still open: the made-up-term Frame named in Proof. |
| 13 | The same in Claude Code | Same prompt in a new Claude Code app returns the Frame's definition, and the transcript shows the Frames tool call | narrated: prompt, reply, tool-call excerpt | |
| 14 | Two people with different Frames access each see only what they may read | Person A (granted Frame X) and person B (not granted X) each run `list_frames` from their own app; A's list has X, B's does not; B's `get_frame` for X fails | automated: gateway test with a fake Frames that checks the forwarded identity; narrated: both transcripts on the test cluster | |
| 15 | No credential usable against Frames exists in the agent container | `env`, `~/.pi/agent/mcp.json`, `~/.claude.json` and a grep of the home for the token prefix in the agent container show none; a direct call to Frames' `/mcp` from the agent container is refused or unreachable | automated: helper and pi-setup tests that the config holds no token; narrated: the container inspection and the refused or unreachable transcript | |
| 16 | A `create_frame` or `update_frame` from an agent is refused and never reaches Frames | The call returns an error naming #31's approval requirement; the fake Frames (test) and Frames' log (cluster) show no write request | automated: gateway test per write tool; narrated: agent transcript and Frames log excerpt | |
| 17 | With Frames off (the default), agents start as today | No `frames` entry in `mcp.json`, no Frames line in the system prompt, existing pi-setup tests unchanged and passing | automated: pi-setup test for the off case; gateway config test for the default | |
| 18 | Frames on with a missing or invalid config refuses to start with a message naming the problem | Config load fails for a missing address; start fails when the Keycloak client settings are missing; each error names the setting and never prints a secret. A first-use refusal is logged by the broker as `agent_token.mint_failed` with a `reason`, and a 401 from Frames as `frames.token_refused` naming both audience settings; the admin docs map each broker `reason` to the Keycloak setting to check (Q45) | automated: config and start tests; narrated: the first-use log line on the test cluster and the admin-docs table row it points to | |
| 19 | Frames down while Tapas runs: agents still start, and a Frames call fails clearly instead of hanging | With Frames scaled to 0, a new pi app starts; a Frames tool call returns an error within the configured timeout and the chat continues | automated: gateway test with an unresponsive fake Frames; narrated: test cluster transcript with Frames scaled down | |
| 20 | An admin can set it up on a fresh cluster by following the docs | Following only the docs page, Frames is turned on in Tapas on the test cluster, Keycloak token exchange included, and journey 1 passes | narrated: the steps as run, with any doc correction made | Partial (2026-12-03, demo cluster): Frames turned on in Tapas with Keycloak token exchange, set up from `agent-tokens.md` through the deployment repo's `setup.sh` (not by following the docs page alone); `frames.ready` at start; the one failure (409 adding an optional scope already present) was in that script, not in the docs. Doc correction found: `frames.md` names only `OIDC_MCP_AUDIENCE`; the nebari-frames chart sets it with `mcp.audience` since v0.1.8 (nebari-frames#89). Journey 1 not yet passed. |

## Global Constraints

- No new Go or npm dependency (go-sdk v1.8.0, go-oidc v3.21.0, oauth2 v0.37.0 and Tink are already in `go.mod`). Tests first; a test checks behaviour someone can observe; Go tests table-driven wherever there are several cases; behaviour-sentence test names.
- `make test-local` keeps passing after every slice: go-sdk only in `internal/frames/framesmcp` and the `!local` gateway file; OIDC-only code stays out of the `local` build (`wiring/auth_oidc_local.go` keeps panicking).
- `ui/openapi.json` and `ui/src/api/` are regenerated (`make openapi`, `cd ui && pnpm gen:api`) in the slice that changes an HTTP operation.
- Migration number `00028` (`internal/store/migrations/00028_person_offline_tokens.sql`), all three tables in it plus `refreshing_until`.
- Broker values: `LeaseFor` 30s, `MintDeadline` 25s, `LeaseRecheck` 250ms, `LeaseWait` 5s, `JanitorEvery` 1h, `JanitorFirst` 2m, `PurgeOptions{Every: 5s, Wait: 2m}`, `Config.MaxAge` = `api.tokens.groupsMaxAge` (default 7 days). Per-person lock key: FNV-1a over the prefix `javo person offline tokens` and the person's name.
- `agentTokens.services[].scope` default `openid email` (unless Slice 1's check corrects it); `minTokenScope` default `read-write`, allowed `read`, `propose`, `read-write`; Frames' entry sets `read`. Scope order `read` < `propose` < `read-write` < `admin`.
- Flow cookie key `k`: absent for a sign-in, `offline` for the second request.
- Log events exactly: `agent_token.issued`, `agent_token.mint_failed` (`reason` in `exchange_refused`, `unverifiable`, `unavailable`), `agent_token.audience_mismatch`, `agent_token.revoke_waits` and `agent_token.revoke_not_sent` (`person`, `err`; Slice 10, approved 2026-12-02), `agent_token.collect_failed`, `agent_token.purged` (`rows`, `revoked`, `not_revoked`, `kept`), `agent_token.purge_failed`, `frames.ready`, `frames.unreachable`, `frames.token_refused`. Audit actions `agent_access.revoke`, `agent_access.unblock`; system actors `system:gateway`, `system:cli`.
- Frames: `frames.timeout` default 10s, `frames.service` default `frames`, `frames.Route = "/frames/mcp"`, helper path `/frames`, `JAVO_FRAMES_URL=http://127.0.0.1:7690/frames`, guide key `AGENTS-frames.md`, tool answer cap 1 MiB, tools `list_frames` and `get_frame`; `create_frame` and `update_frame` refused.
- No offline token, service token, response body or client secret in any log line, error text, API response, audit row or test failure message.
- Commit prefixes as in history (`feat:`, `fix:`, `docs:`, `test:`); no em dashes; no AI attribution. One PR per slice on `nebari-dev/tapas`, stacked; do not merge.

## Review Focus

1. A token-exchange response whose `aud` is a single string, a one-element array, or an array holding the audience plus another (`account`): the first two are accepted, the third refused with `agent_token.audience_mismatch` (Task 12 tests).
2. A token response whose `scope` lists `offline_access` in another order or with repeated spaces (`"email  offline_access openid"`): read as a space-separated set, both for Q5 (store only with it) and for Q92 (refuse a sign-in with it) (Tasks 3, 16 and 18 tests).
3. An exchanged token that is already within the cache margin of its `exp` (Keycloak's access token lifespan set to seconds): handed out, never cached, and the next call mints again (Task 12 tests).
4. Two sign-ins for one person landing at once (two browsers): exactly one live row remains, with the `gen` of the last commit, and no error (Task 7 tests).
5. A `~/.pi/agent/mcp.json` whose `mcpServers` is not an object (an array, `null`, a string): backed up to `mcp.json.javo-bak` and rewritten with the `frames` entry, never a crash at start (Task 35 tests).

---

## Slice Map
| # | Slice | Repos | PRs | Depends on | Journeys |
|---|---|---|---|---|---|
| 1 | Keycloak checks on the test cluster | tapas | #39 | - | none (rationale: check-only; confirms the realm can do what the design assumes before code is written) |
| 2 | Architecture registries | tapas | #41 | Slice 1 | none (rationale: docs scaffolding of promoted patterns and contracts) |
| 3 | Warn about offline_access in sign-in (expand) | tapas | #42 | Slice 2 | none (rationale: compat step of a breaking contract; operators see the warning before the refusal ships) |
| 4 | Upgrade notes for offline_access (migrate) | tapas | #43 | Slice 3 | none (rationale: docs that move installs off the old form) |
| 5 | agentTokens config and scope order | tapas | #44 | Slice 4 | 9, 10 |
| 6 | Offline token tables and the per-person lock | tapas | #45 | Slice 5 | 4, 11 |
| 7 | Waiting revocations and the refresh lease in the store | tapas | #50 | Slice 6 | 7 |
| 8 | OfflineMinter in authoidc | tapas | #51 | Slice 7 | 3 |
| 9 | Broker: Token | tapas | #57 | Slice 8 | 3, 5, 6, 8, 9, 11 |
| 10 | Broker: collection and revocation | tapas | #59 | Slice 9 | 7 |
| 11 | Janitor, switch-off Purge and person removal | tapas | #60 | Slice 10 | 4, 7, 9 |
| 12 | Refuse offline_access in sign-in (contract) | tapas | #62 | Slice 11 | 4 |
| 13 | Collect the offline token at sign-in | tapas | #64 | Slice 12 | 8, 9 |
| 14 | AgentRequest and RequireAgentToken | tapas | #66 | Slice 13 | 11 |
| 15 | Wiring and gateway start | tapas | #67 | Slice 14 | 9, 10 |
| 16 | Agent-access routes | tapas | #68 | Slice 15 | 4, 7 |
| 17 | Agent access in the UI | tapas | #69 | Slice 16 | 7 |
| 18 | Backups and restores hold no offline token | tapas | #82 | Slice 7 | 4 |
| 19 | Dev realm, chart values and broker admin docs | tapas | #83 | Slice 18 | 10 |
| 20 | Frames config, template flag and Frames cap | tapas | #84 | Slice 19 | 17, 18 |
| 21 | The Frames MCP forwarder | tapas | #85 | Slice 20 | 14, 16, 19 |
| 22 | Frames endpoint in the gateway | tapas | #86 | Slice 21 | 14, 16, 18, 19 |
| 23 | Helper route and agent pod wiring | tapas | #87 | Slice 22 | 15, 17 |
| 24 | pi and Claude Code configuration | tapas | #88 | Slice 23 | 15, 17 |
| 25 | Frames docs and the test cluster | tapas | tapas#A25 | Slice 24 | 1, 2, 3, 4, 7, 8, 12, 13, 14, 15, 16, 18, 19, 20 |

Merge order: the spec branch `docs/frames-and-agent-token-broker-specs` (its PR carries both specs and this plan) -> A1 -> A2 -> ... -> A25. Every slice stacks on the one before it (one linear stack), including Slice 18, which needs only Slice 7 but stays in line so the stack has one order. The switch (`agentTokens.enabled`) is safe to merge off from Slice 5 on and does nothing useful until Slice 22 (Q52). Do not turn the switch on in any install running a build that has Slice 13 but not Slice 18: until Slice 18, database backups copy stored offline tokens as they are (Slice 6 checkpoint C3).

## Slice 1: Keycloak checks on the test cluster
**Goal:** Every Keycloak assumption the broker design rests on is checked against the test cluster's realm with `curl`, and the outcomes are written into the broker spec before any code depends on them.
**Repos / branches:** tapas: `slice/agent-tokens-01-keycloak-checks` (base: `docs/frames-and-agent-token-broker-specs`)
**PRs:** #39 "Keycloak checks for the agent token broker"
**Depends on:** -
**Contracts touched:** What Tapas asks of the identity provider with the switch on
**Docs updated:** `docs/superpowers/specs/2026-11-30-agent-token-broker-design.md` (One revocation, several tokens; Config `agentTokens` default scope; Design Risks rows the checks answer), `docs/superpowers/specs/2026-11-30-agent-token-broker-design.keycloak-checks.md` (new)
**Advances journeys:** none (rationale: check-only; confirms the realm can do what the design assumes before code is written)
**Validation:**
| Step | Command / action | Expected |
|---|---|---|
| record | the checks file has one section per check C1-C11 with command (secret as `$KC_SECRET`), HTTP status, decoded claims where relevant, and an outcome line | every check has an outcome; no secret, refresh token or access token in the file (`grep -nE 'eyJ|[A-Za-z0-9_-]{40,}' <file>` finds only placeholders) |
| gate | C1, C3 and C11 outcomes | pass; any failure stops the plan and goes to the owner (approach A fails as answered in Q6) |
| spec | `git diff` of the broker spec | the Q90 paragraph states the outcome; the default `scope` confirmed or corrected; offline session values named |

**Evidence (2026-12-01, int-hub-test, Keycloak 26.8.1):** record: 11 check rows C1-C11 with outcomes; `grep -nE 'eyJ|[A-Za-z0-9_-]{40,}'` on the checks file finds nothing. Gate: C1 pass (offline refresh 200), C3 pass after the realm gained the optional `frames-audience` scope (`aud: "frames"`, `email`, `groups`), C11 pass (RS256, verifies against `jwks_uri`). Spec: 17 dated outcomes; Q90 paragraph says one revocation ends the whole offline session and the Keycloak SSO session (race paths send nothing); default `scope` stays `openid email` with each service adding its audience scope (Frames: `openid email frames-audience`); realm has Offline Session Idle 30 days and no Offline Session Max.

### Task 1: Run the Keycloak checks and write their outcomes into the spec
**Rating:** complex

**Files:**
- Create: `docs/superpowers/specs/2026-11-30-agent-token-broker-design.keycloak-checks.md`
- Modify: `docs/superpowers/specs/2026-11-30-agent-token-broker-design.md` (paragraphs "One revocation, several tokens", "Config `agentTokens`", and the Design Risks rows each check names)

**Interfaces:**
- Produces: the C6 outcome ("one revocation ends only the token sent" or "ends more") that Task 13 reads to decide whether the Q48 path revokes; the confirmed default `scope` that Task 5 uses; the realm values ("Offline Session Idle", "Offline Session Max", access token lifespan, "Revoke Refresh Token") that Task 23 writes into the admin docs.

- [ ] **Step 1: Set up the realm by hand** on the test cluster as "What Tapas asks of the identity provider" items 1-5 say: `offline_access` an optional client scope of Tapas's client, token exchange permitted for Tapas's client, and a client whose id is Frames' audience (to become Frames' `OIDC_MCP_AUDIENCE`, Q53), plus a second test audience client. Write each admin-console step into the checks file (it seeds the admin docs in Task 23). Keep the client secret in `$KC_SECRET` only.
- [ ] **Step 2: Run the checks** with `curl` and `jq` against the realm's endpoints from discovery, one test user per check, writing command, status and outcome:
  - C1 (Q32): authorization code with `scope=openid offline_access`, then `grant_type=refresh_token` with the offline token: 200, a new refresh token.
  - C2 (Q34): in a signed-in browser, open the authorization URL with `scope=openid offline_access&prompt=none`; the browser comes back to the callback without a screen and the token response's `scope` lists `offline_access`; repeat with the scope removed from the client and record where the browser lands.
  - C3 (Q32, Q35, Q53, Q54, Q62): token exchange with the refreshed access token as `subject_token`, `audience=<frames client id>`, once with `scope=openid email`, once with no `scope`, once with a groups scope; decode each: `aud` exactly the client id, `sub` the user, `email` and `groups` present or not.
  - C4 (Q36, Q69): read "Revoke Refresh Token" and whether it covers offline tokens; two concurrent refreshes with one offline token; whether the newer token still refreshes.
  - C5 (Q78): collect an offline token, remove the user from a group, refresh and exchange, read `groups`.
  - C6 (Q90): one user, one browser session and two offline tokens; revoke one at `revocation_endpoint`; refresh the other and the browser session's refresh token; record which still work.
  - C7 (Q91): disable a user holding an offline token and refresh (expect `invalid_grant`); for a second user end their offline sessions for Tapas's client in the console and refresh.
  - C8 (Q92): a normal sign-in's token response `scope` does not list `offline_access`.
  - C9 (Q102): revoke one offline token twice, revoke one already ended in the console, revoke with a wrong secret; record each HTTP status.
  - C10 (Q70, Q75): the realm's "Offline Session Idle" and "Offline Session Max"; collect two offline tokens for one user from one browser session and from two, and count the user's offline sessions in the console.
  - C11 (Design Risks, JWT): the exchanged access token is a JWT that verifies against the realm's JWKS (`jq` the header `kid`, match it in `jwks_uri`).
- [ ] **Step 3: Gate.** If C1, C3 or C11 fails, stop and report to the owner with the transcript; do not start Slice 2.
- [ ] **Step 4: Write outcomes into the spec.** In "One revocation, several tokens", replace "The plan writes the check's outcome into this paragraph" with C6's result and which branch the design takes. In "Config `agentTokens`", confirm `openid email` or name the scope C3 shows is needed. In each Design Risks row C1-C11 answer, append "Checked <date of the run>: <outcome>". If C9 shows a non-2xx for an already-ended token, stop and ask the owner (Q102's rule would keep such rows for good).
- [ ] **Step 5: Commit** `docs: Keycloak checks for the agent token broker` (the checks file and the spec).

**Checkpoint (controller, after the last task; implementers ignore):** run validation, paste evidence, open PR(s), STOP for go-ahead.

## Slice 2: Architecture registries
**Goal:** The patterns and contracts the owner promoted in both specs are written down where every later review reads them, so the rest of the stack is reviewed against them.
**Repos / branches:** tapas: `slice/agent-tokens-02-registries` (base: `slice/agent-tokens-01-keycloak-checks`)
**PRs:** #41 "Document Tapas's architecture patterns and contracts"
**Depends on:** Slice 1
**Contracts touched:** none
**Docs updated:** `docs/architecture/patterns.md` (Features are wired only in `internal/cli/wiring`; `internal/gateway` and `internal/controller` import no feature package (test-support packages `apitest` and `gatewaytest` excepted); extension points are interfaces in `internal/ext/*`; A provider's optional ability is a second interface in `internal/ext/authprovider` that the host finds by type assertion, never by provider id; Only `internal/store` touches SQL (goose migration plus sqlc query file plus one Go file per table); a write goes through `mutate`, which commits its audit row in the same transaction; writes that are not audited are listed in one comment; Identity-provider tokens at rest are sealed by the layer above the store with the sessions key (`tink.AEAD`), stored as `v1.` plus base64, with associated data that binds the value to its row and column; a value that does not open is deleted and the person signs in again; A row that changes on every write carries a revision that replicas compare: an integer `version` checked by the update (`ErrConflict`), or a `rev` text that is new on every write; Work that spends a rotating refresh token is serialised per key in the process; those that waited re-read what the first one stored and do not ask the provider again; An optional feature that is off is a nil component whose methods are safe on nil; `internal/cli/wiring` returns nil for it; A config section is a typed field of `config.Platform`, decoded strictly and checked in `Platform.Validate` with `bad(key, ...)` naming the setting and never echoing a secret; what is not in the file (keys, Secrets) is checked at start in `internal/cli/servercmd`; HTTP operations are huma operations registered by an `*API` struct's `Register`; an admin operation is added only through `authn.RegisterAdmin`; every operation accepts API tokens unless its path is in `authn.sessionOnlyRoutes` and its `Security` is `authn.SessionOnly` (a test walks the OpenAPI document); Who a request acts as is read from the request context by `authn` accessors (`User`, `APIToken`, `Actor`), never from the request body; a package outside `authn` is handed that through a small seam; `RequireUser` wraps `/api/` only, so the context values the `authn` accessors read exist nowhere else; a mount outside `/api/` that takes API tokens checks the bearer token itself, with the same liveness checks (`Authenticator.LiveToken`); What an app's token may do as a coding agent is read on every request by `Authenticator.Agents` (a private app, a private template its owner may still use) and carried in the request context as `AgentCaps`; code asks through `authn` accessors and never looks at the app or its template itself; Words a person reads come from the `reasons` catalog (`reasons.Msg(MessageCode)`); log events for operators are `slog` lines with a dotted event name; an identity-provider error is logged through `errText`, which drops the response body; Components are structs with their dependencies as fields (interfaces where a fake is needed), a `Now func() time.Time` whose nil means `time.Now`; tests run against real SQLite from `storetest`, a fake OpenID provider over `httptest`, and capture logs with `slog.SetDefault`; Clean-up that repeats is a `RunJanitor(ctx, every)` loop over a `Sweep`, started with `go` in `servercmd`; every gateway replica runs it and its deletes are idempotent; a failed sweep is one `slog.Error`; `store.Open` picks what differs by engine once (the change notifier, the backup method, the migration locker), and nothing else branches on the engine; SQL that only one engine has is run on the transaction by hand, outside sqlc, as `pg_notify` is; every query sqlc generates runs on both engines; Write transactions: SQLite takes the write lock when the transaction begins (`_txlock=immediate`), so its writes are serialised; Postgres runs at the driver's default isolation, READ COMMITTED (`BeginTx(ctx, nil)`); no store write takes an advisory lock, and every time a query compares with is passed in from Go (`now()`), so no query reads the database's clock; A database backup is one file: `javo-*.db` from `VACUUM INTO` with SQLite, `javo-*.dump` from the chart's `pg_dump --format=custom` with Postgres. Every copy to the bucket goes through `backup.DatabaseCopier.copy`, which streams the file as it is; code that opens a backup as a store works on a scratch copy beside it, a check that only reads opens the file itself read-only, and neither changes the backup; The agent-facing MCP server is go-sdk Streamable HTTP on the outer mux outside `/api/`, behind `http.NewCrossOriginProtection`; a failed tool call is an `isError` result with a `reasons` text, never a Go error or a 5xx; a tool answer is capped at 1 MiB; A binary built with the tag `local` leaves out go-sdk: the mount has a `_local.go` twin that panics with `buildinfo.LeftOut`, `refuseLeftOut` refuses the config before start, and `test/localbuild` fails if any local package imports go-sdk; A coding agent's credentials live in the helper sidecar; the agent gets only local helper addresses; the helper drops incoming credentials, adds its own, forwards to fixed destinations, and logs method and path only; A platform integration that some templates opt into is a `Reconciler` field set by wiring from config, checked per template, carried in `Inputs` to a `Plan` step; Start scripts in `pod/files/agents` rewrite the agent's Tapas-owned config on every start and keep the person's own entries; each script has a `.test.mjs` beside it; Instructions reach an agent through the controller-written API guide (`AGENTS.md`), mounted read-only at `/opt/javo/AGENTS.md` and the template's `apiGuidePaths`; a newer guide replaces the Secret's copy and keeps the token; A start check of an outside service is a `Probe` started with `go` beside start that logs `<feature>.ready` or `<feature>.unreachable` and never holds start; The gateway's internal host (`JAVO_API_URL`, where pods call it) serves `/api/` only; every other path there goes to the app proxy when apps have their own host), `docs/architecture/contracts.md` (`authprovider.Mounter` gains `WantsOfflineToken` and `KeepOfflineToken`; `authprovider.Provider`; `authn.People` gains `BySubject`; `authn.AgentCaps` in the request context (`Authenticator.Agents`); Platform config `auth.oidc.scopes`, and the sign-in callback's answer to a token response listing `offline_access`; `authn.sessionOnlyRoutes` gains the agent-access paths; OpenID Connect redirect address `/auth/oidc/callback`; Sign-in flow cookie value (`s`, `v`, `n`, `x`) gains `k`; The sessions key (`--sessions-key-secret`, `secrets.existingSessionsKeySecret`); Sign-in page query parameters (`next`, `error`, `signedOut`) gain `agents`; The database copy in the backup bucket (what `backup.DatabaseCopier` uploads); The SQLite backup file that `store.Store.Backup` writes; `store.RestoreSQLite` and the `<database>.before-restore` file it keeps; The chart's Postgres backup (`pg_dump` in the `javo-db-backup` CronJob); Agent helper route `/frames`; The internal host serves the Frames endpoint; Claude Code start command: `claude-start.sh` with `--mcp-config`; API guide (`AGENTS.md`): the Secret holds two guides and the Pod spec picks one; Frames' MCP tools `list_frames` and `get_frame`; The local build imports no go-sdk), `AGENTS.md`
**Advances journeys:** none (rationale: docs scaffolding of promoted patterns and contracts)
**Validation:**
| Step | Command / action | Expected |
|---|---|---|
| entries | `grep -c '^### ' docs/architecture/patterns.md docs/architecture/contracts.md` | 26 patterns; one contract entry per promoted contract row of both specs |
| pointer | `cat AGENTS.md` | the contracts pointer sentence |
| docs | `make docs` | builds (no site page changes, so unchanged count) |

**Evidence (2026-12-01):** `grep -c '^### '`: patterns.md 26, contracts.md 20 (every `Promote? = yes` row of both specs, headings compared verbatim by script); `cat AGENTS.md`: the pointer sentence; task review approved (spot-checked nine contract entries against code). `make docs` not run here: local Node v22.23.1 is below Astro's >=22.23.4, and this slice changes nothing under `site/`; CI's Docs build is the check.

### Task 2: Write patterns.md, contracts.md and the AGENTS.md pointer
**Rating:** routine

**Files:**
- Create: `docs/architecture/patterns.md`, `docs/architecture/contracts.md`, `AGENTS.md`

**Interfaces:**
- Produces: one `### <name>` entry per promoted row. Later slices edit these entries in the same PR that changes the contract or pattern.

- [ ] **Step 1:** In `patterns.md`, one entry per `Promote? = yes` row of both specs' "Existing patterns" tables, titled with the row's Pattern text verbatim, body = its Source column, plus `**Confirmed:** 2026-11-30 (spec: <spec path>)`.
- [ ] **Step 2:** In `contracts.md`, one entry per `Promote? = yes` row of both specs' "Component contracts" tables as they are today (before this change): title = the Contract text verbatim, `**Owner:**`, `**Consumers:**` with the row's Verified-by command, `**Promises:**` describing current behaviour from the code the row cites, `**Since:**` 2026-11-30 with the spec path. The change each spec makes is not written yet: the slice that makes it updates the entry.
- [ ] **Step 3:** `AGENTS.md` with exactly: "Contracts are documented in `docs/architecture/contracts.md`. Changing a contract updates that file in the same PR."
- [ ] **Step 4:** Run the Validation rows. Expected: counts match.
- [ ] **Step 5: Commit** `docs: architecture patterns and contracts registries`.

**Checkpoint (controller, after the last task; implementers ignore):** run validation, paste evidence, open PR(s), STOP for go-ahead.

## Slice 3: Warn about offline_access in sign-in (expand)
**Goal:** An install whose `auth.oidc.scopes`, or whose realm, puts `offline_access` on a normal sign-in still signs in, and the operator sees a warning naming the setting that will be refused.
**Repos / branches:** tapas: `slice/agent-tokens-03-offline-access-warn` (base: `slice/agent-tokens-02-registries`)
**PRs:** #42 "Warn when a sign-in asks for or gets offline_access"
**Depends on:** Slice 2
**Contracts touched:** Platform config `auth.oidc.scopes`, and the sign-in callback's answer to a token response listing `offline_access` (expand)
**Docs updated:** `docs/architecture/contracts.md` (Platform config `auth.oidc.scopes`, and the sign-in callback's answer to a token response listing `offline_access`: deprecated form and the warning)
**Advances journeys:** none (rationale: compat step of a breaking contract; operators see the warning before the refusal ships)
**Validation:**
| Step | Command / action | Expected |
|---|---|---|
| unit | `go test -count=1 ./internal/config/... ./internal/features/authoidc/...` | ok |
| local | `make test-local` | ok |
| vet | `go vet ./...` | clean |

**Evidence (2026-12-01, working tree on db73f13):** `go test -count=1 ./internal/config/... ./internal/features/authoidc/...`: ok, ok; `make test-local`: exit 0; `go vet ./...`: exit 0. Task review: one fix round (multi-scope YAML item now warns; contracts entry updated), then approved.

**Checkpoint review:** (fable-reviewer, 2026-12-01) no blocking findings. C1 minor: the two warnings have different event names and texts (`config.deprecated_scope` with `key=auth.oidc.scopes`; `auth.offline_access_in_sign_in`), so Task 4's note quotes both. C2 minor: a token response whose `scope` is a JSON array reads as no scope; Keycloak sends a string (C8), and Task 16 decides it for the refusal. C3 minor: the config warning prints on every config load, CLI commands included, until Task 16 replaces it. Undeclared deviations recorded in `## Deviations`.

### Task 3: Warn on offline_access at load and in the callback
**Rating:** complex

**Files:**
- Modify: `internal/config/config.go` (a load-time warning, not an error), `internal/config/config_test.go`, `internal/features/authoidc/oidc.go` (callback without `k`), `internal/features/authoidc/oidc_test.go`

**Interfaces:**
- Produces: `func scopeLists(scope, want string) bool` in `authoidc` (space-separated set membership; Tasks 16 and 18 reuse it). Config keeps loading; the warning is `slog.Warn` with `key=auth.oidc.scopes` and the text "offline_access will be refused in a later release".

- [ ] **Step 1: Failing tests.** `TestLoadWarnsAboutOfflineAccessInScopes` (table: `[openid, offline_access]`, `[offline_access]` warn once naming `auth.oidc.scopes`; `[openid, email]` no warning; load succeeds in all). `TestCallbackWarnsWhenTokenResponseListsOfflineAccess` (fake provider answers `scope` of `"openid offline_access"`, `"email  offline_access openid"`, `"openid email"`, and no `scope`: the first two sign in and log one warning carrying no token; the last two sign in with no warning). `TestScopeLists` table for the set rule.
- [ ] **Step 2:** `go test ./internal/config ./internal/features/authoidc -run 'OfflineAccess|ScopeLists'`. Expected: FAIL.
- [ ] **Step 3:** Implement: the config check where `Platform.Validate` already reads `auth.oidc`; the callback check after the token response is decoded at `oidc.go:461`, before the session is made, reading `oauth2.Token.Extra("scope")`.
- [ ] **Step 4:** Re-run, then the Validation rows. Expected: PASS.
- [ ] **Step 5:** Update the `contracts.md` entry: the old form still works and now warns. **Commit** `feat(auth): warn when a sign-in asks for or gets offline_access`.

**Checkpoint (controller, after the last task; implementers ignore):** run validation, paste evidence, open PR(s), STOP for go-ahead.

## Slice 4: Upgrade notes for offline_access (migrate)
**Goal:** Admins know before the refusal ships to take `offline_access` out of `auth.oidc.scopes` and keep it an optional (not default) scope of Tapas's client, and the test cluster is already in that state.
**Repos / branches:** tapas: `slice/agent-tokens-04-offline-access-notes` (base: `slice/agent-tokens-03-offline-access-warn`)
**PRs:** #43 "Upgrade notes: offline_access in sign-in"
**Depends on:** Slice 3
**Contracts touched:** Platform config `auth.oidc.scopes`, and the sign-in callback's answer to a token response listing `offline_access` (migrate)
**Docs updated:** `site/src/content/docs/admin/sign-in.mdx` (offline_access must not be in `auth.oidc.scopes` and must stay optional on the client), `docs/architecture/contracts.md` (Platform config `auth.oidc.scopes`, and the sign-in callback's answer to a token response listing `offline_access`: the migration step)
**Advances journeys:** none (rationale: docs that move installs off the old form)
**Validation:**
| Step | Command / action | Expected |
|---|---|---|
| repo | `grep -rn -i 'offline_access' --exclude-dir=node_modules --exclude-dir=.git --exclude-dir=superpowers deploy site/src internal --include='*.yaml' --include='*.json' --include='*.md' --include='*.mdx'` | only the new doc text |
| cluster | the test cluster's Tapas config and Slice 1's C8 | no `offline_access` in `auth.oidc.scopes`; normal sign-in does not list it |
| docs | `make docs` | builds |

**Evidence (2026-12-01, working tree on ba7ac1b):** repo grep: hits only in `site/src/content/docs/admin/sign-in.mdx` (the upgrade note, 7 lines). Cluster: int-hub-test's `auth.oidc.scopes` is `[profile, email]`; Slice 1's C8 shows a normal sign-in's `scope` without `offline_access`, and `offline_access` is an optional client scope of `javo-javo`. Docs: `make docs` not run (local Node v22.23.1 is below Astro's >=22.23.4); CI's Docs build is the check. Task review: one fix round (the contracts Consumers line), then approved. Open: the note's Keycloak console path is checked during Slice 25's docs walk-through.

### Task 4: Write the upgrade note
**Rating:** routine

**Files:**
- Modify: `site/src/content/docs/admin/sign-in.mdx`, `docs/architecture/contracts.md`

**Interfaces:**
- Consumes: Task 3's warnings (quote both event names, `config.deprecated_scope` with `key=auth.oidc.scopes` and `auth.offline_access_in_sign_in`, so admins can grep their logs; Slice 3 checkpoint C1).

- [ ] **Step 1:** Add an "Upgrading" note to `sign-in.mdx`: the warning text, what to remove from `auth.oidc.scopes`, how to check in the Keycloak console that `offline_access` is an optional client scope of Tapas's client, and that a later release refuses both.
- [ ] **Step 2:** Check the test cluster's values file and record the result in the PR body.
- [ ] **Step 3:** `make docs`. Expected: builds.
- [ ] **Step 4: Commit** `docs: upgrade note for offline_access in sign-in`.

**Checkpoint (controller, after the last task; implementers ignore):** run validation, paste evidence, open PR(s), STOP for go-ahead.

## Slice 5: agentTokens config and scope order
**Goal:** An admin can write an `agentTokens` section; it is off by default, and turning it on without what it needs fails at load naming the setting.
**Repos / branches:** tapas: `slice/agent-tokens-05-config` (base: `slice/agent-tokens-04-offline-access-notes`)
**PRs:** #44 "agentTokens config section"
**Depends on:** Slice 4
**Contracts touched:** Platform config file: new top-level `agentTokens` section, `token.Scope.AtLeast`
**Docs updated:** `docs/architecture/contracts.md` (`token.Scope.AtLeast`)
**Advances journeys:** 9, 10
**Validation:**
| Step | Command / action | Expected |
|---|---|---|
| unit | `go test -count=1 ./internal/config/... ./internal/auth/token/...` | ok |
| local | `make test-local` | ok |
| vet | `go vet ./...` | clean |

**Evidence (2026-12-01, working tree on a686225):** `go test -count=1 ./internal/config/... ./internal/auth/token/...`: ok, ok; `make test-local`: exit 0; `go vet ./...`: exit 0. Task review approved (every rule of the spec's Config `agentTokens` paragraph has a code path and a test row; no error echoes a value; the new `config` to `auth/token` import is acyclic).

### Task 5: Scope.AtLeast and the agentTokens section
**Rating:** routine

**Files:**
- Modify: `internal/auth/token/token.go`, `internal/auth/token/token_test.go`, `internal/config/config.go`, `internal/config/config_test.go`

**Interfaces:**
- Produces: `func (s Scope) AtLeast(min Scope) bool`; `config.AgentTokensCfg{Enabled bool; Services []AgentTokenService}`, `config.AgentTokenService{Name, Audience, Scope, MinTokenScope string}` (json `name`, `audience`, `scope`, `minTokenScope`), `Platform.AgentTokens` (json `agentTokens`), `func (c AgentTokensCfg) validate(oidc *OIDC, bad func(key, format string, a ...any))`. Exact field comments: broker spec "Data models and types", `internal/config` block.

- [ ] **Step 1: Failing tests.** `TestScopeAtLeast`: every pair of the four scopes, and an unknown scope on either side is false. The broker spec's "Config load" test row, all of it except the `offline_access` refusal (that is Task 16): off by default (Journey 9); each missing setting fails naming its key and printing no secret (`auth.oidc`, `auth.oidc.clientSecretFile`, `agentTokens.services` empty, a service's `name` empty or repeated, `audience` empty, `minTokenScope` `admin` or unknown); empty `scope` loads as the Slice 1 default; empty `minTokenScope` loads as `read-write`; with `enabled: false` a malformed service still fails.
- [ ] **Step 2:** `go test ./internal/config ./internal/auth/token -run 'AgentTokens|AtLeast'`. Expected: FAIL.
- [ ] **Step 3:** Implement following `LimitsCfg.validate` and `applyDefaults` (`config.go:848`).
- [ ] **Step 4:** Re-run, then Validation rows. Expected: PASS.
- [ ] **Step 5:** Add the `contracts.md` entry for `token.Scope.AtLeast`. **Commit** `feat(config): agentTokens section and scope order`.

**Checkpoint (controller, after the last task; implementers ignore):** run validation, paste evidence, open PR(s), STOP for go-ahead.

## Slice 6: Offline token tables and the per-person lock
**Goal:** `internal/store` keeps one sealed offline token per person and admin blocks, every write for one person is serialised on both engines, and a sign-in racing a block never leaves a blocked person a live token.
**Repos / branches:** tapas: `slice/agent-tokens-06-store-tokens` (base: `slice/agent-tokens-05-config`)
**PRs:** #45 "Store offline tokens and agent blocks"
**Depends on:** Slice 5
**Contracts touched:** Tables `person_offline_tokens`, `person_offline_revocations` and `person_agent_blocks`, and `store.OfflineTokens`, Per-person write lock and the lease's database clock in `internal/store`, Audit action `agent_access.revoke`, Audit action `agent_access.unblock`
**Docs updated:** `docs/architecture/contracts.md` (the tables and `store.OfflineTokens`; the per-person lock; both audit actions), `docs/architecture/patterns.md` (Write transactions: SQLite takes the write lock when the transaction begins (`_txlock=immediate`), so its writes are serialised; Postgres runs at the driver's default isolation, READ COMMITTED (`BeginTx(ctx, nil)`); no store write takes an advisory lock, and every time a query compares with is passed in from Go (`now()`), so no query reads the database's clock: amended for the per-person lock)
**Advances journeys:** 4, 11
**Validation:**
| Step | Command / action | Expected |
|---|---|---|
| sqlite | `go test -count=1 -race ./internal/store/...` | ok (Postgres-only tests skip) |
| postgres | `make test-postgres` | ok, including the Postgres-only lock tests |
| sqlc | `make generate-sql && git diff --exit-code internal/store/sqlcgen` | no drift |
| local | `make test-local` | ok |

**Evidence (2026-12-01, working tree on 8263862):** `go test -count=1 -race ./internal/store/...`: ok; `make test-postgres` (store and backup on Postgres, Docker): exit 0, all ok, including the Postgres-only Put/Block race (200 rounds) and the lock-first test over every write method; sqlc drift: generated files staged, `make generate-sql` (with a `shasum` shim, the host lacks it), then `git diff --exit-code internal/store/sqlcgen`: exit 0; `make test-local`: exit 0; `go vet ./...`: exit 0. Task reviews: Task 6 and Task 7 approved first time, minors in the ledger.

**Checkpoint review:** (fable-reviewer, 2026-12-01) no blocking findings. C1 minor: the first evidence ran a narrower Postgres command and a substituted sqlc check; both re-run as written above. C2 minor: Review Focus 4's test cannot name the last commit's `gen` because `Put` returns none; the single-statement upsert under the person lock makes a mixed row impossible today (in Deviations). C3 minor, plan-level: from Slice 13 on tokens can be stored, and backups strip them only from Slice 18 (merge-order note added to the Slice Map).

### Task 6: Migration 00028 and the per-person lock statement
**Rating:** complex

**Files:**
- Create: `internal/store/migrations/00028_person_offline_tokens.sql`, `internal/store/queries/offline_tokens.sql`
- Modify: `internal/store/open.go` (per-engine lock statement and lease clock expression), `internal/store/sqlcgen/` (generated)
- Test: `internal/store/offline_tokens_test.go`

**Interfaces:**
- Produces: the three tables exactly as the broker spec's `CREATE TABLE` blocks (Data models and types); an unexported `func (s *Store) lockPerson(ctx context.Context, tx *sql.Tx, person string) error` (Postgres: `SELECT pg_advisory_xact_lock($1)` with the FNV-1a key; SQLite: no statement) and the unexported lease-clock SQL fragment chosen in `Open` (`clock_timestamp()` / `julianday('now')`, both to Unix ms). Unexported `func (s *Store) mutatePerson(ctx, actor, person string, fn func(tx) error) error` that locks then runs inside `mutate`.

- [ ] **Step 1: Failing tests.** `TestPersonLockKeyIsStable` (same name same key, prefix applied, table of names). Postgres-only `TestPersonLockWaitsForTheHolder`: a second connection holding `pg_advisory_lock(key)` keeps `mutatePerson` for that person from finishing until released, while another person's finishes at once (skips under SQLite). `TestMigration00028` up and down on both engines.
- [ ] **Step 2:** `go test ./internal/store -run 'PersonLock|Migration00028'`. Expected: FAIL.
- [ ] **Step 3:** Implement following `notify_postgres.go:53` for the by-hand statement and `open.go:94-103` for the per-engine choice.
- [ ] **Step 4:** Re-run on both engines. Expected: PASS.
- [ ] **Step 5: Commit** `feat(store): offline token tables and a per-person write lock`.

### Task 7: store.OfflineTokens live rows and blocks
**Rating:** complex

**Files:**
- Create: `internal/store/offline_tokens.go`
- Modify: `internal/store/write.go` (the comment listing unaudited writes), `internal/store/offline_tokens_test.go`

**Interfaces:**
- Consumes: Task 6's `mutatePerson`.
- Produces: `store.OfflineToken`, `store.OfflineRevocation`, `store.ErrBlocked`, `func (s *Store) OfflineTokens() *OfflineTokens`, and `Put`, `Get`, `Rotate`, `Delete`, `DeleteRev`, `List`, `Block`, `Unblock`, `Blocked`, `Expired`, `DeleteGen`, with the exact signatures of the broker spec's `internal/store` block. `Put` for a blocked person writes no live row and adds a waiting row (Q109); `Block` moves the live row with `DELETE ... RETURNING` (needs the revocations table, which exists from Task 6). Every write method uses `mutatePerson`.

- [ ] **Step 1: Failing tests,** table-driven, from the broker spec's "Broker to database" test row, the parts that name these methods: compare-and-swap on `rev`; `Rotate` keeps `gen`, `Put` changes it; new `rev` and `gen` after delete and re-collect; `Rotate` `ErrNotFound` after a delete; `Delete` audits in the same transaction; `Block` sets the block, moves the row and audits together; `Put` then `ErrBlocked` with one waiting row and no audit row until `Unblock`; `Unblock` audits `agent_access.unblock` only when a block went; `Expired` answers only rows before the time; `DeleteGen` deletes and audits only for the row's `gen`, false with no audit after a `Put` replaced the row. Postgres-only: a `Put` and a `Block` for one person started together with a barrier, 200 times, never leave a live row for the blocked person (Q100). Review Focus 4: two `Put`s for one person at once leave one live row whose `gen` is the last commit's. Journey 4: the stored column holds exactly what was passed (sealing is the broker's, Task 12).
- [ ] **Step 2:** `go test ./internal/store -run OfflineTokens`, then `make test-postgres`. Expected: FAIL.
- [ ] **Step 3:** Implement following `nebi_tokens.go`; IDs and revs with `newID` (`write.go:15`).
- [ ] **Step 4:** Re-run both engines with `-race`. Expected: PASS.
- [ ] **Step 5:** Update `contracts.md` (tables, lock, audit actions) and the Write transactions entry in `patterns.md`. **Commit** `feat(store): offline tokens and agent blocks`.

**Checkpoint (controller, after the last task; implementers ignore):** run validation, paste evidence, open PR(s), STOP for go-ahead.

## Slice 7: Waiting revocations and the refresh lease in the store
**Goal:** A revoke moves exactly the token row it deletes into `person_offline_revocations`, where it waits until Keycloak answers, and two replicas never refresh one person's token at the same moment, judged by the database's clock.
**Repos / branches:** tapas: `slice/agent-tokens-07-store-revocations` (base: `slice/agent-tokens-06-store-tokens`)
**PRs:** #50 "Waiting revocations and a refresh lease"
**Depends on:** Slice 6
**Contracts touched:** Tables `person_offline_tokens`, `person_offline_revocations` and `person_agent_blocks`, and `store.OfflineTokens`, Per-person write lock and the lease's database clock in `internal/store`
**Docs updated:** `docs/architecture/contracts.md` (the tables and `store.OfflineTokens`: revocations and lease; the lease's database clock)
**Advances journeys:** 7
**Validation:**
| Step | Command / action | Expected |
|---|---|---|
| sqlite | `go test -count=1 -race ./internal/store/...` | ok |
| postgres | `make test-postgres` | ok |
| sqlc | `make generate-sql && git diff --exit-code internal/store/sqlcgen` | no drift |

### Task 8: MarkRevoking, AddRevoking, DeleteRevoking, Revoking
**Rating:** complex

**Files:**
- Modify: `internal/store/offline_tokens.go`, `internal/store/queries/offline_tokens.sql`, `internal/store/write.go`, `internal/store/offline_tokens_test.go`

**Interfaces:**
- Produces: `MarkRevoking`, `AddRevoking`, `DeleteRevoking`, `Revoking` with the broker spec's signatures. `MarkRevoking` is `DELETE ... RETURNING` then an insert of exactly the returned row with a new `id`, plus the audit row, in one `mutatePerson`.

- [ ] **Step 1: Failing tests** from the "Broker to database" row: `MarkRevoking` moves the sealed value byte for byte with its `gen` and a new `id` and audits, all in one transaction (made to fail part-way: neither table changes, no audit); `ErrNotFound` with no audit when there is no live row; `Get`, `Expired`, `List` never answer a waiting row and `Revoking` answers only waiting rows; `DeleteRevoking` deletes only the given `id`; `AddRevoking` adds a row beside one with the same `gen`, no audit; a `Put` after `MarkRevoking` leaves the waiting row, and a second revoke adds a second one; on both engines, `MarkRevoking` racing a `Put` never leaves the newer token in neither table (Q101); two `MarkRevoking` at once move one row once with one audit row; add every new write method to the Postgres lock-wait table of Task 6.
- [ ] **Step 2:** Run. Expected: FAIL.
- [ ] **Step 3:** Implement following `internal/store/queries/sessions.sql:19`.
- [ ] **Step 4:** Re-run on both engines. Expected: PASS.
- [ ] **Step 5: Commit** `feat(store): revocations that wait for Keycloak`.

### Task 9: Lease and Release on the database clock
**Rating:** complex

**Files:**
- Modify: `internal/store/offline_tokens.go` (by-hand update for `Lease`, as Task 6's fragment), `internal/store/offline_tokens_test.go`

**Interfaces:**
- Produces: `Lease(ctx, person, rev string, leaseFor time.Duration) (bool, error)`, `Release(ctx, person, rev string) error`; `Rotate` clears `refreshing_until`.

- [ ] **Step 1: Failing tests:** `Lease` succeeds once while held and again after it passed, fails on another `rev`, changes neither `rev` nor `gen`; `Rotate` and `Release` clear it; `Release` on another `rev` does nothing; after a move, `Lease` is false and `Rotate` `ErrNotFound`; `refreshing_until` after `Lease` is within one second of the database's now plus `leaseFor`, read with the engine's own clock function in the test (Q105); add `Lease` and `Release` to the lock-wait table.
- [ ] **Step 2:** Run. Expected: FAIL.
- [ ] **Step 3:** Implement; the replica passes only `leaseFor`.
- [ ] **Step 4:** Re-run on both engines. Expected: PASS.
- [ ] **Step 5:** Update `contracts.md`. **Commit** `feat(store): a refresh lease judged by the database clock`.

**Checkpoint (controller, after the last task; implementers ignore):** run validation, paste evidence, open PR(s), STOP for go-ahead.

**Evidence (2026-12-02, working tree on 2d3b6c1):** `go test -count=1 -race ./internal/store/...`: ok; `make test-postgres` (Docker): exit 0, store, dbtime, storetest, backup and restic all ok, including the new Postgres lock-first rows for MarkRevoking, AddRevoking, DeleteRevoking, Lease and Release, the MarkRevoking-versus-Put race and the concurrent MarkRevoking test; sqlc drift: generated files staged, `make generate-sql` (with the `shasum` shim), then `git diff --exit-code internal/store/sqlcgen`: exit 0 (staging undone afterwards; the checkpoint review's read-only `bin/sqlc diff` also prints nothing). Stress: `go test -run 'TestOfflineTokensLease/a_lease_taken_for_a_moment' -count=3000` failed once before the fix round (the test's wait used a different engine clock function than Lease); after it, `-count=5000`: ok. Task reviews: Task 8 approved first time; Task 9 approved after one fix round; minors in the ledger.

**Checkpoint review:** (fable-reviewer, 2026-12-02) no blocking code findings. C1 (process): the Task 8 deviation (`DeleteRevoking` matches `id` and `person`) needs the owner's approval; if approved, `contracts.md` says "for that person" too. C2 minor: the sqlc row needs the generated files staged on an uncommitted tree (evidence notes it). C3 minor: `Lease` truncates `leaseFor` to whole milliseconds; the only planned caller passes 30 s. C4 minor, for Slice 9: `OfflineToken.RefreshingUntil` is on the database's clock, so the broker must never compare it with its own clock (Q105). C5 minor, for Slice 9: `Lease` can answer `(true, err)` when the commit fails, as `Delete` does; the broker checks `err` first. Four undeclared deviations recorded in `## Deviations`.

## Slice 8: OfflineMinter in authoidc
**Goal:** Given an offline token, the OIDC provider refreshes it, exchanges for one audience and scope, verifies what Keycloak issued, and revokes offline tokens with Q102's rule for final answers.
**Repos / branches:** tapas: `slice/agent-tokens-08-minter` (base: `slice/agent-tokens-07-store-revocations`)
**PRs:** #51 "Mint and revoke with an offline token"
**Depends on:** Slice 7
**Contracts touched:** `authprovider.OfflineMinter` (`Mint`, `RevokeOffline`), `authprovider.Minted`, `authprovider.ErrExchangeRefused`, `authprovider.ErrUnverifiable`
**Docs updated:** `docs/architecture/contracts.md` (`authprovider.OfflineMinter` and its errors)
**Advances journeys:** 3
**Validation:**
| Step | Command / action | Expected |
|---|---|---|
| unit | `go test -count=1 -race ./internal/features/authoidc/... ./internal/ext/...` | ok |
| libs | `go mod download && grep -rn 'SkipClientIDCheck\|func SetAuthURLParam\|func (t \*Token) Extra' $(go env GOMODCACHE)/github.com/coreos/go-oidc/v3@v3.21.0 $(go env GOMODCACHE)/golang.org/x/oauth2@v0.37.0` | all three found |
| local | `make test-local` | ok |

### Task 10: The OfflineMinter interface and Mint
**Rating:** complex

**Files:**
- Modify: `internal/ext/authprovider/authprovider.go`, `internal/features/authoidc/oidc.go` (`build()` reads `revocation_endpoint`, makes the access-token verifier), `internal/features/authoidc/op_test.go` (fake provider: refresh rotation, exchange, `aud` choices)
- Create: `internal/features/authoidc/offline.go`, `internal/features/authoidc/offline_test.go`

**Interfaces:**
- Produces: `authprovider.OfflineMinter`, `authprovider.Minted`, `ErrExchangeRefused`, `ErrUnverifiable` (and the existing `ErrRevoked`, `ErrUnavailable` it uses), `func (p *Provider) Mint(ctx context.Context, offline, audience, scope string) (authprovider.Minted, error)`; exact shapes from the broker spec's `internal/ext/authprovider` and `internal/features/authoidc` blocks. The exchange is a plain form POST (oauth2 has no exchange grant).

- [ ] **Step 0:** Run the Validation "libs" row first; if a name is missing at the pinned version, stop and report.
- [ ] **Step 1: Failing tests** from the "`authoidc` to Keycloak" row: refresh then exchange with the right form values (`subject_token`, `audience`, `scope`); `invalid_grant` is `ErrRevoked`; a refused exchange `ErrExchangeRefused`; an issued token that does not verify, or names another subject, `ErrUnverifiable`; `Minted.Offline` is set whenever the refresh succeeded, also when the exchange then fails; `aud` returned as issued for a string and for an array (Review Focus 1: `Mint` does not judge it); no response body or token in any error or log line (Journey 4).
- [ ] **Step 2:** `go test ./internal/features/authoidc -run Mint`. Expected: FAIL.
- [ ] **Step 3:** Implement with the provider client's 10-second timeout (`oidc.go:49`); errors through `errText`.
- [ ] **Step 4:** Re-run with `-race`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(authoidc): mint a service token from an offline token`.

### Task 11: RevokeOffline with Q102's final answers
**Rating:** complex

**Files:**
- Modify: `internal/features/authoidc/offline.go`, `internal/features/authoidc/offline_test.go`, `internal/features/authoidc/op_test.go`

**Interfaces:**
- Produces: `func (p *Provider) RevokeOffline(ctx context.Context, offline string) error`: nil for 2xx; a plain error (not `ErrUnavailable`) when discovery has no `revocation_endpoint`; `ErrUnavailable` wrapped with "revocation endpoint answered <status>" for every other answer.

- [ ] **Step 1: Failing table test** `TestRevokeOfflineAnswers`: 200 nil; 400, 401, 403, 429, 500, 503 each `ErrUnavailable` with the status in the text and no body; a closed connection and a timeout `ErrUnavailable`; discovery not finished `ErrUnavailable`; no `revocation_endpoint` an error that is not `ErrUnavailable`.
- [ ] **Step 2:** Run. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Re-run. Expected: PASS.
- [ ] **Step 5:** Add the `contracts.md` entry for `authprovider.OfflineMinter`. **Commit** `feat(authoidc): revoke offline tokens`.

**Checkpoint (controller, after the last task; implementers ignore):** run validation, paste evidence, open PR(s), STOP for go-ahead.

**Evidence (2026-12-02, working tree on cac3eea):** libs (run before Task 10): all three found at the pinned versions: `SkipClientIDCheck` (`go-oidc/v3@v3.21.0/oidc/verify.go:92`), `SetAuthURLParam` (`oauth2@v0.37.0/oauth2.go:139`), `(*Token).Extra` (`oauth2@v0.37.0/token.go:108`). `go test -count=1 -race ./internal/features/authoidc/... ./internal/ext/...`: ok; `make test-local`: exit 0; `go vet ./...`: exit 0. The exchange's client authentication (HTTP Basic) matches the request Slice 1 sent for C3 (`curl -u client:secret`, in the session's `flow.sh`; the checks file does not record it). Task reviews: Task 10 approved after one fix round (any non-2xx exchange answer is `ErrExchangeRefused`, per the spec's "answers the exchange with an error"); Task 11 approved first time; minors in the ledger. Not proven here: that Keycloak's refreshed access token verifies with the access verifier (C11 checked only the exchanged token); Slice 25's live mint proves it.

**Checkpoint review:** (fable-reviewer, 2026-12-02) C1 major, blocking: `p.client` follows redirects, so a 3xx from the revocation endpoint could end on a 200 page and answer nil (a final answer under Q102), and a 307/308 re-posts the token; fixed in a checkpoint fix round (see the Evidence addendum). C2 minor, a design decision for the owner: oauth2's auth-style probe re-sends a failed Mint refresh with the secret in the form, so a timeout costs two 10 s waits and a lost answer can present an already-rotated token. C3 minor: a JWKS outage during verification reads as `unverifiable`, not `unavailable`. C4 minor: that Keycloak's refreshed access token is a JWT with `sub` is unproven until Slice 25. C5 minor: the refused-exchange text carries the provider's `error` field without a length cap. Six undeclared deviations recorded in `## Deviations`.

**Evidence addendum (checkpoint fix round 1, 2026-12-02):** `exchange` and `RevokeOffline` send through a copy of the provider client that does not follow redirects (same transport and 10 s timeout); a 3xx is the existing non-2xx answer (`ErrUnavailable` "revocation endpoint answered <status>" for a revoke, `ErrExchangeRefused` for the exchange). New rows for 302 and 307 on both calls failed before the fix (revoke answered nil, the exchange reached the landing page) and pass after it, with the redirect target never reached. `go test -count=1 -race ./internal/features/authoidc/... ./internal/ext/...`: ok; `make test-local`: exit 0; `go vet ./...`: exit 0. Scoped re-review: addressed. **Checkpoint fix round 2 (owner's choice for C2 and that minor):** Mint's refresh pins oauth2's auth style (Authorization header for a confidential client, `client_id` in the form for a public one), so a failed refresh is sent once, and runs through the no-redirect client, so a 3xx is `ErrUnavailable` and its target is never reached; sign-in, `Revalidate` and discovery are unchanged. Every refresh-failure row of `TestMintFailures` now asserts exactly one refresh request (each failed before, with two), and new 302/307 refresh rows assert the target is never reached. `go test -count=1 -race ./internal/features/authoidc/... ./internal/ext/...`: ok; `make test-local`: exit 0; `go vet ./...`: exit 0. Scoped re-review: both addressed, checked against `oauth2@v0.37.0/internal/token.go:187-245`.

## Slice 9: Broker: Token
**Goal:** `agenttoken.Broker.Token` hands a listed service a short-lived token whose `aud` is exactly its audience, for the person in the request only, logging each hand-out, and the offline token never leaves it.
**Repos / branches:** tapas: `slice/agent-tokens-09-broker-token` (base: `slice/agent-tokens-08-minter`)
**PRs:** #57 "Agent token broker: mint per service"
**Depends on:** Slice 8
**Contracts touched:** `agenttoken.Broker.Token` with `Request`, `Agent`, `Issued`, `Service` and the five errors, Log event `agent_token.issued`, Log event `agent_token.mint_failed`
**Docs updated:** `docs/architecture/contracts.md` (`agenttoken.Broker.Token`; both log events), `docs/architecture/patterns.md` (Work that spends a rotating refresh token is serialised per key in the process; those that waited re-read what the first one stored and do not ask the provider again: across replicas by the lease)
**Advances journeys:** 3, 5, 6, 8, 9, 11
**Validation:**
| Step | Command / action | Expected |
|---|---|---|
| unit | `go test -count=1 -race ./internal/gateway/agenttoken/...` | ok |
| postgres | `make test-postgres` | ok (two-broker tests on Postgres too) |
| local | `make test-local` | ok |

### Task 12: Vault, cache and Broker.Token
**Rating:** complex

**Files:**
- Create: `internal/gateway/agenttoken/agenttoken.go`, `vault.go`, `cache.go`, `agenttoken_test.go`, `vault_test.go`

**Interfaces:**
- Consumes: `*store.OfflineTokens` (Slices 6-7), `authprovider.OfflineMinter` (Slice 8), `token.Scope.AtLeast` (Slice 5).
- Produces: `agenttoken.Config`, `New`, `Broker.Token`, `Broker.Enabled`, types `Request`, `Agent`, `Issued`, `Service`, `AgentApp`, errors `ErrOff`, `ErrServiceNotListed`, `ErrScopeTooLow`, `ErrSignInAgain`, `ErrUnavailable`, constants `LeaseFor`, `MintDeadline`, `LeaseRecheck`, `LeaseWait`; exact shapes from the broker spec's `internal/gateway/agenttoken` blocks. A nil `*Broker`'s `Token` answers `ErrOff`. Seal and open follow `session.DBStore.seal` and `open` with associated data binding the value to the person and the column.

- [ ] **Step 1: Failing tests** from the broker spec's "Broker to identity provider" and "Sealing" rows, the parts about `Token`: wrong or extra `aud` refused with `agent_token.audience_mismatch` and Review Focus 1 (string and one-element array accepted); the service's `scope` is what `Mint` is given; one `agent_token.issued` with person, agent and service, no token bytes, cache hits included (Journey 5); unlisted service makes no call (Journey 6); off and nil broker answer `ErrOff` (Journey 9); no row is `ErrSignInAgain` (Journey 8); two people at once with `-race` (Journey 11); a rotated token is kept when the exchange fails; `invalid_grant` re-reads once before deleting; a cache hit after a rotation makes no `Mint` (Q47); each of `ErrExchangeRefused`, `ErrUnverifiable`, `ErrUnavailable` gives one `agent_token.mint_failed` with its reason; scope minimum both sides and scope in no cache key (Q67, Q77); a row past `MaxAge` is `ErrSignInAgain` with no `Mint` even with a fresh cached token, and stays (Q75); two brokers over one database make one `Mint`, the second mints with the rotated token or answers `ErrUnavailable` past `LeaseWait`, also with their `Now` an hour apart (Q89, Q105); a lease left by a stopped broker is taken once passed; a `Mint` that does not rotate, or fails, leaves no lease; a revoke or `DeleteRev` landing during `Mint` gives `ErrSignInAgain`, caches nothing, and the rotated token is added with `AddRevoking` and sent to `RevokeOffline` (final answer deletes it, `ErrUnavailable` leaves it), unless Slice 1's C6 says one revocation ends more than the token sent, in which case nothing is added or sent (Q90, Q103); Review Focus 3: a token within the cache margin of `exp` is handed out and not cached. Sealing: the column holds only `v1.` values; a value moved to another person's row does not open; another key does not open it (Journey 4).
- [ ] **Step 2:** `go test -race ./internal/gateway/agenttoken`. Expected: FAIL.
- [ ] **Step 3:** Implement following the broker spec's `Broker.Token` call stack; the per-person lock is the same shape as `authn`'s `keyedLock` (copied, Design Risks row).
- [ ] **Step 4:** Re-run with `-race` on both engines. Expected: PASS.
- [ ] **Step 5:** Update `contracts.md` and the rotating-token entry in `patterns.md`. **Commit** `feat(agenttoken): mint a short-lived token per listed service`.

**Checkpoint (controller, after the last task; implementers ignore):** run validation, paste evidence, open PR(s), STOP for go-ahead.

**Evidence (2026-12-02, working tree on 9fe42c4):** `go test -count=1 -race ./internal/gateway/agenttoken/...`: ok (25 tests); stress `-count=30 -race` before the fix round and `-count=10 -race` after it: ok. `make test-postgres`: exit 0, but it runs only store and backup, so the two-broker tests were run on Postgres with `scripts/test/postgres-test.sh env JAVO_TEST_DB=postgres go test -count=1 -race ./internal/gateway/agenttoken/...`: ok. `make test-local`: exit 0; `go vet ./...`: exit 0. Slice 1's C6 branch taken: a revoke or `DeleteRev` landing during `Mint` answers `ErrSignInAgain`, caches nothing, and calls neither `AddRevoking` nor `RevokeOffline` (the fake minter fails the test on any `RevokeOffline`). The implementer broke the code 19 ways, one at a time; each break failed a test. Task review: one fix round (the writes after `Mint` run without the caller's cancel but are bounded at the lease's start plus `LeaseFor`, so a stalled database cannot hold the per-person lock), then approved; minors in the ledger.

**Checkpoint review:** (fable-reviewer, 2026-12-02) No defect in the call stack's logic. C1 blocking: the sealing context string was `javo agent offline token v1` where spec line 453 says `javo person offline token v1`, unpinned by any test, and a stored format from Slice 13 on; fixed to the spec's string with a test pinning the bytes. C2 major, owner's decision: `make test-postgres` (`Makefile:39` `PG_PACKAGES`, also CI's list) does not run `internal/gateway/agenttoken`, so CI never runs the two-broker tests on Postgres. C3 minor, fixed: Mint's deadline was measured after `Lease` returned, so a slow lease commit could let the lease pass while Mint still talked to Keycloak (spec line 302); now measured from the lease's start. C4 minor, owner's decision: a caller that disconnects during Mint logs `agent_token.mint_failed reason=unavailable`. C5 minor, fixed: the `mint_failed` entry in `contracts.md` now says it is written when the call answered `ErrUnavailable`. C6 minor: queued calls for one person each wait their own `LeaseWait` behind a dead replica's lease; check Journey 19 in Slice 22 with several queued calls. C7 minor, fixed: a duplicate test row and a secret prefix in a test failure message. Undeclared deviations recorded in `## Deviations`.

**Evidence addendum (2026-12-02, after the checkpoint fixes and the owner's two decisions):** the sealing context is the spec's `javo person offline token v1`, pinned by `TestVaultAssociatedDataIsTheSpecs`; Mint's deadline counts from the lease's start (`TestTokenMintDeadlineCountsFromTheLease`); a caller that went away during Mint gets its context's error and no `mint_failed` line (`TestTokenCancelledCallerIsNotMintFailed`); each new test failed before its change. `PG_PACKAGES` now includes `./internal/gateway/agenttoken/...`, so `make test-postgres`: exit 0 with `ok .../internal/gateway/agenttoken` among store and backup (the Validation row is met as written). `go test -count=5 -race ./internal/gateway/agenttoken/...`: ok (28 tests); `make test-local`: exit 0; `go vet ./...`: exit 0. Scoped re-reviews: all addressed.

## Slice 10: Broker: collection and revocation
**Goal:** The broker stores a token a sign-in collected (unless the person is blocked), reports a person's agent access, and a person's or an admin's revoke stops agents at once while the token waits until Keycloak ends it.
**Repos / branches:** tapas: `slice/agent-tokens-10-broker-revoke` (base: `slice/agent-tokens-09-broker-token`)
**PRs:** #59 "Agent token broker: keep, status, revoke, block"
**Depends on:** Slice 9
**Contracts touched:** `agenttoken.Broker.Token` with `Request`, `Agent`, `Issued`, `Service` and the five errors
**Docs updated:** `docs/architecture/contracts.md` (`agenttoken.Broker.Token`: Keep, Wanted, Status, Revoke, Block, Unblock)
**Advances journeys:** 7
**Validation:**
| Step | Command / action | Expected |
|---|---|---|
| unit | `go test -count=1 -race ./internal/gateway/agenttoken/...` | ok |
| postgres | `make test-postgres` | ok |

### Task 13: Keep, Wanted, Status, Revoke, Block, Unblock
**Rating:** complex

**Files:**
- Modify: `internal/gateway/agenttoken/agenttoken.go`, `agenttoken_test.go`

**Interfaces:**
- Produces: `Wanted`, `Keep`, `Status`, `Revoke`, `Block`, `Unblock`, type `Status`, `agenttoken.ErrBlocked`, exact signatures from the broker spec. Each is safe on a nil broker (Wanted false, Status `Enabled: false`, the rest no-ops).

- [ ] **Step 1: Failing tests** from the "Broker to identity provider" row, the parts about these methods: `Keep` that replaces a row makes no `RevokeOffline` call (Q70); `Keep` for a person blocked after the host was asked stores no live row, leaves the token waiting and sends it (final answer deletes it, `ErrUnavailable` leaves it) (Q46, Q109); `Wanted` false for a blocked person and on nil (Q60); after a revoke `Token` is `ErrSignInAgain` with no `Mint` even with a fresh cache, and `Status` not active (Q87, Q95); `Revoke` and `Block` with a minter answering `ErrUnavailable` leave the token waiting, return nil, log one warning naming the status; with nil or no endpoint they delete the waiting row; `Keep` after a revoke whose token still waits stores the new token and leaves the waiting one; Journey 7 table: Settings revoke and admin revoke each drop the cache and the next call is `ErrSignInAgain` (the removal case is Task 15; the Keycloak case is Task 12's `invalid_grant` row).
- [ ] **Step 2:** Run. Expected: FAIL.
- [ ] **Step 3:** Implement following the broker spec's revoke and sign-in call stacks.
- [ ] **Step 4:** Re-run with `-race`. Expected: PASS.
- [ ] **Step 5:** Update `contracts.md`. **Commit** `feat(agenttoken): keep, report and revoke a person's agent access`.

**Checkpoint (controller, after the last task; implementers ignore):** run validation, paste evidence, open PR(s), STOP for go-ahead.

**Evidence (2026-12-02, working tree on 7522da4):** `go test -count=1 -race ./internal/gateway/agenttoken/...`: ok (repeated `-count=5` and `-count=3`: ok); `make test-postgres`: exit 0, 7 packages ok including agenttoken; `make test-local`: exit 0; `go vet ./...`: exit 0. Revokes a person, an admin or a mid-sign-in block ask for are sent (Q90, Q98); a final answer (2xx, or no revocation endpoint) deletes the waiting row and `ErrUnavailable` leaves it for the janitor. Task review: one fix round (`TestRevokeStopsAnotherReplica`: a second replica's warm cache is not served after a revoke or block; it fails when `token()` reads the cache before the row, which the old test did not catch), then approved; minors in the ledger.

**Checkpoint review:** (fable-reviewer, 2026-12-02) no critical or major defect; the slice follows the spec's sign-in, revoke, block, unblock and status call stacks. C1 minor, owner's decision: `Revoke` and `Block` send to Keycloak on the request's context, so a browser that disconnects right after the move leaves the token waiting for the janitor (up to an hour) instead of sent at once. C2 minor, owner's decision (or Slice 16): a store error deleting the waiting row after Keycloak's 2xx makes an effective revoke return an error, so the route would answer 500. C3: the three Slice 10 deviation rows await the owner; if the two new log event names are approved, add them to Global Constraints so Slice 11 reuses them verbatim. C4 minor, fixed: the `contracts.md` heading is back to the spec's contract name. Undeclared deviation recorded in `## Deviations`.

## Slice 11: Janitor, switch-off Purge and person removal
**Goal:** Stored tokens past `api.tokens.groupsMaxAge`, waiting revocations, every token when the switch goes off, and the token of a removed person are all ended at Keycloak and deleted, retrying until Keycloak gives a final answer.
**Repos / branches:** tapas: `slice/agent-tokens-11-janitor` (base: `slice/agent-tokens-10-broker-revoke`)
**PRs:** #60 "End stored tokens: janitor, switch-off clean-up, user removal"
**Depends on:** Slice 10
**Contracts touched:** `agenttoken.Broker.RunJanitor` and `Sweep`, `agenttoken.Purge`, Log event `agent_token.purged`, `javo user remove`
**Docs updated:** `docs/architecture/contracts.md` (`agenttoken.Broker.RunJanitor` and `Sweep`; `agenttoken.Purge`; `agent_token.purged`), `docs/architecture/patterns.md` (Clean-up that repeats is a `RunJanitor(ctx, every)` loop over a `Sweep`, started with `go` in `servercmd`; every gateway replica runs it and its deletes are idempotent; a failed sweep is one `slog.Error`: the first-sweep delay)
**Advances journeys:** 4, 7, 9
**Validation:**
| Step | Command / action | Expected |
|---|---|---|
| unit | `go test -count=1 -race ./internal/gateway/agenttoken/... ./internal/cli/usercmd/...` | ok |
| postgres | `make test-postgres` | ok |
| local | `make test-local` | ok |

### Task 14: Sweep, RunJanitor and Purge
**Rating:** complex

**Files:**
- Create: `internal/gateway/agenttoken/janitor.go`, `purge.go`, `janitor_test.go`, `purge_test.go`

**Interfaces:**
- Produces: `Broker.Sweep(ctx) (int, error)`, `Broker.RunJanitor(ctx, first, every time.Duration)`, `JanitorEvery`, `JanitorFirst`, `Purge(ctx, rows *store.OfflineTokens, key tink.AEAD, minter authprovider.OfflineMinter, o PurgeOptions) error`, `PurgeOptions{Every, Wait time.Duration}` (zero values default to 5s and 2m).

- [ ] **Step 1: Failing tests:** every case of the broker spec's "Janitor" row and "Switch-off clean-up" row, with the clock and `PurgeOptions` set short.
- [ ] **Step 2:** Run. Expected: FAIL.
- [ ] **Step 3:** Implement following `session.DBStore.RunJanitor` (`internal/auth/session/store.go:416-425`) plus a first sweep after `first`.
- [ ] **Step 4:** Re-run with `-race`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(agenttoken): janitor and switch-off clean-up`.

### Task 15: javo user remove marks the person's token
**Rating:** complex

**Files:**
- Modify: `internal/cli/usercmd/remove.go`, its test file

**Interfaces:**
- Consumes: `store.OfflineTokens.MarkRevoking` with `model.Actor{System: model.SystemCLI}` (add the constant if missing, beside `SystemGateway` in `internal/model/actor.go`).

- [ ] **Step 1: Failing tests** from the broker spec's "Person removal" row (the gateway's-next-call case is covered by Task 13's revoke test over the same store state).
- [ ] **Step 2:** Run. Expected: FAIL.
- [ ] **Step 3:** Implement: after API tokens are revoked, `MarkRevoking`; "agent access revoked" in the summary only when a row moved; `ErrNotFound` is not an error.
- [ ] **Step 4:** Re-run. Expected: PASS.
- [ ] **Step 5:** Update `contracts.md` and the janitor entry in `patterns.md`. **Commit** `feat(cli): user remove marks the person's agent token for revocation`.

**Checkpoint (controller, after the last task; implementers ignore):** run validation, paste evidence, open PR(s), STOP for go-ahead.

**Evidence (2026-12-02, working tree on 98d987c):** `go test -count=1 -race ./internal/gateway/agenttoken/... ./internal/cli/usercmd/...`: ok (also `-count=3`); `make test-postgres`: exit 0, 7 packages ok including agenttoken; `usercmd`'s `TestUserRemove*` on Postgres by hand through `scripts/test/postgres-test.sh` (the package is not in `PG_PACKAGES`): 11 ok; `make test-local`: exit 0; `go vet ./...`: exit 0. Every case of the spec's "Janitor", "Switch-off clean-up" and "Person removal" rows has a test; the implementer's five deliberate breaks of Sweep and Purge each failed a test. The rule for a `RevokeOffline` answer (final deletes, `ErrUnavailable` keeps) is one function shared by the broker and `Purge`. Task reviews: Task 14 and Task 15 approved first time; minors in the ledger.

**Checkpoint review:** (fable-reviewer, 2026-12-02) no critical or major findings. C1 minor, a spec question for the owner: `Purge` deletes a live row by person (`Delete`, as spec lines 506 and 528 prescribe), so during a rolling switch-off a token an old replica stores after `Purge`'s read is deleted unrevoked; deleting by the `gen` read would close it. C2 minor, fixed with the owner's revoke decisions: a row whose delete fails is counted as kept. C3 minor: `TestRunJanitor` has a wall-clock upper bound that could flake on a loaded runner. C4 minor: `usercmd` is not in `PG_PACKAGES` (the store's `MarkRevoking` tests are). Four undeclared deviations recorded in `## Deviations`.

**Evidence addendum (owner's decisions, 2026-12-02):** `Revoke`, `Block` and `Keep`'s blocked path send the moved token and delete its waiting row on a context detached from the caller's cancel, bounded at 15 s (the provider client's own timeout is 10 s); a store error after a committed move and a final answer is one `agent_token.revoke_waits` line, the row stays for the janitor, and `Revoke` and `Block` answer nil (`Keep` answers `ErrBlocked`); a store error before the move is still returned. `Purge` counts a row whose delete failed as kept (checkpoint C2). Three new tests failed before the change. `go test -count=3 -race ./internal/gateway/agenttoken/... ./internal/cli/usercmd/...`: ok; `make test-postgres`: exit 0, 7 packages ok; `make test-local`: exit 0; `go vet ./...`: exit 0. C3 checked: `TestRunJanitor` 200 runs with every core busy: pass. Scoped re-review: all three addressed.

## Slice 12: Refuse offline_access in sign-in (contract)
**Goal:** A normal sign-in can never put an offline token in a browser session: `offline_access` in `auth.oidc.scopes` fails at load, and a callback whose token response lists it makes no session.
**Repos / branches:** tapas: `slice/agent-tokens-12-offline-access-refuse` (base: `slice/agent-tokens-11-janitor`)
**PRs:** #62 "Refuse offline_access in sign-in"
**Depends on:** Slice 11
**Contracts touched:** Platform config `auth.oidc.scopes`, and the sign-in callback's answer to a token response listing `offline_access` (contract)
**Docs updated:** `docs/architecture/contracts.md` (Platform config `auth.oidc.scopes`, and the sign-in callback's answer to a token response listing `offline_access`: refused), `site/src/content/docs/admin/sign-in.mdx` (the note says it is now refused)
**Advances journeys:** 4
**Validation:**
| Step | Command / action | Expected |
|---|---|---|
| unit | `go test -count=1 ./internal/config/... ./internal/features/authoidc/...` | ok |
| local | `make test-local` | ok |
| docs | `make docs` | builds |

### Task 16: Turn Slice 3's warnings into refusals
**Rating:** complex

**Files:**
- Modify: `internal/config/config.go`, `config_test.go`, `internal/features/authoidc/oidc.go`, `oidc_test.go`, `site/src/content/docs/admin/sign-in.mdx`, `docs/architecture/contracts.md`

**Interfaces:**
- Consumes: `scopeLists` (Task 3).

- [ ] **Step 0:** Decide with the owner what a token response whose `scope` is a JSON array means (Slice 3 checkpoint C2: today it reads as no scope and passes); add a fake-provider row for it either way.
- [ ] **Step 1: Change Task 3's tests** to the new contract (this is the planned contract step, not weakening a test): `TestLoadRefusesOfflineAccessInScopes` fails naming `auth.oidc.scopes`, switch on and off (Q99); the callback rows of the "`authoidc` to Keycloak" test row for Q92: a token response listing `offline_access` (both spellings of Review Focus 2) makes no session, shows the `reasons.SignInLinkExpired` start-again page, logs one warning with no token; no `scope` signs in as today.
- [ ] **Step 2:** Run. Expected: FAIL.
- [ ] **Step 3:** Replace the warnings with `bad(...)` and the refusal page.
- [ ] **Step 4:** Re-run. Expected: PASS.
- [ ] **Step 5: Commit** `feat(auth): refuse offline_access in a normal sign-in`.

**Checkpoint (controller, after the last task; implementers ignore):** run validation, paste evidence, open PR(s), STOP for go-ahead.

**Evidence (2026-12-02, working tree on 8895c6e):** Step 0 decided by the owner: a JSON-array `scope` is read as a list (refused when it contains `offline_access`); other non-string types read as no scope. `go test -count=1 ./internal/config/... ./internal/features/authoidc/...`: ok; `go test -race ./internal/features/authoidc/...`: ok; `make test-local`: exit 0; `go vet ./...`: exit 0. The changed tests failed before the code change. Docs: `make docs` not run (local Node below Astro's floor); CI's Docs build is the check. Task review approved first time; minors in the ledger.

**Checkpoint review:** (fable-reviewer, 2026-12-02) no blocking findings; the refusal does what Q92 and Q99 say at both points. C1 minor, fixed: the "Remove a person" docs sentence (Slice 11 behaviour, carried here by a controller ruling) now holds only when agent tokens are on. C2 minor, fixed in the plan: Task 18 Step 1 now carries the switch-on refusal row Slice 12's deviation promises. C3 minor: a form-encoded token response with `scope` repeated is read by its first value only (oauth2's `Extra`); Keycloak answers JSON with one string, so it does not arise there. Undeclared deviations recorded in `## Deviations`.

## Slice 13: Collect the offline token at sign-in
**Goal:** With the switch on, every sign-in also collects an offline token through a second `prompt=none` request and the host stores it for the person, a blocked person's sign-in creates nothing at Keycloak, and a failed collection never fails the sign-in.
**Repos / branches:** tapas: `slice/agent-tokens-13-collect` (base: `slice/agent-tokens-12-offline-access-refuse`)
**PRs:** #64 "Collect an offline token after sign-in"
**Depends on:** Slice 12
**Contracts touched:** `authprovider.Mounter` gains `WantsOfflineToken` and `KeepOfflineToken`, `authn.People` gains `BySubject`, Sign-in flow cookie value (`s`, `v`, `n`, `x`) gains `k`
**Docs updated:** `docs/architecture/contracts.md` (`authprovider.Mounter` gains `WantsOfflineToken` and `KeepOfflineToken`; `authn.People` gains `BySubject`; Sign-in flow cookie value (`s`, `v`, `n`, `x`) gains `k`; OpenID Connect redirect address `/auth/oidc/callback` reused by the second request)
**Advances journeys:** 8, 9
**Validation:**
| Step | Command / action | Expected |
|---|---|---|
| unit | `go test -count=1 -race ./internal/features/... ./internal/gateway/authn/...` | ok |
| vet | `go vet ./internal/features/...` | both test doubles build |
| local | `make test-local` | ok |

### Task 17: Mounter methods, People.BySubject and the host side
**Rating:** complex

**Files:**
- Modify: `internal/ext/authprovider/authprovider.go`, `internal/gateway/authn/authn.go` (`People.BySubject`, `Authenticator.OfflineTokens authn.OfflineKeeper`, `mounter.WantsOfflineToken`, `mounter.KeepOfflineToken`), `internal/features/authoidc/oidc_test.go` and `internal/features/authlocal/local_test.go` (`fakeHost` gains both, records calls, answers true), `internal/gateway/authn/authn_test.go`

**Interfaces:**
- Produces: `authn.OfflineKeeper{Wanted; Keep}` (satisfied by `*agenttoken.Broker`), the two mounter methods with the broker spec's signatures; `WantsOfflineToken` false with no keeper.

- [ ] **Step 1: Failing tests** from the "Host to broker, collection" and "Host to people" rows.
- [ ] **Step 2:** Run. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Re-run and `go vet ./internal/features/...`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(authn): the host keeps a provider's offline token for the person`.

### Task 18: The second request and its callback
**Rating:** complex

**Files:**
- Modify: `internal/features/authoidc/oidc.go` (flow `k`; callback asks `WantsOfflineToken` after `Complete`, then `startOffline`; `k=offline` goes to `offlineCallback`; `WithOfflineTokens`), `offline.go`, `offline_test.go`, `op_test.go` (fake provider: `prompt=none`, `offline_access`), `internal/gateway/authn/browser_test.go`

**Interfaces:**
- Produces: `func WithOfflineTokens() Option`, `startOffline`, `offlineCallback` with the broker spec's signatures. Stores only when the response `scope` lists `offline_access` (`scopeLists`, Q5); any failure is `agent_token.collect_failed` with a reason and the sign-in still succeeds (Q4).

- [ ] **Step 1: Failing tests** from the "`authoidc` to Keycloak" row (second request's parameters; no `offline_access` anywhere with the switch off, Journey 9; a response without it stores nothing) and the "Provider to host" row (token lands under the subject's person with no session cookie on the second callback; sign-in succeeds when collection fails; a second sign-in replaces the row; a blocked person's sign-in makes no second request and stores nothing). Journey 8: a person with no row is refused by the broker before and served after one sign-in through the fixture. Also add a switch-on row to `TestCallbackRefusesTokenResponseListingOfflineAccess` (Slice 12's deviation): a sign-in with no `k` whose token response lists `offline_access` is still refused with the switch on, and only `k=offline` accepts it.
- [ ] **Step 2:** Run. Expected: FAIL.
- [ ] **Step 3:** Implement following the broker spec's sign-in call stack.
- [ ] **Step 4:** Re-run with `-race`. Expected: PASS.
- [ ] **Step 5:** Update `contracts.md` (four entries). **Commit** `feat(authoidc): collect an offline token after each sign-in`.

**Checkpoint (controller, after the last task; implementers ignore):** run validation, paste evidence, open PR(s), STOP for go-ahead.

**Evidence (2026-12-02, working tree on e171912):** `go test -count=1 -race ./internal/features/... ./internal/gateway/authn/...`: ok; `go vet ./internal/features/...` and `go vet ./...`: clean (both test doubles build); `make test-local`: exit 0. The second request sends `scope=openid offline_access`, `prompt=none`, the same redirect, PKCE and nonce, with a `k=offline` flow cookie (Slice 1's C2 shape); with the switch off nothing asks for `offline_access` (Journey 9); a no-`k` sign-in listing `offline_access` is refused with the switch on too (Slice 12's deviation); a blocked person gets no second request; 13 collection-failure rows each log `agent_token.collect_failed` with the spec's reason and keep the sign-in (Q4); Journey 8 through a real `authn` host, store and broker: refused before, served after one sign-in. Owner decisions in a fix round: the host's errors reach the provider as `authprovider.ErrPersonUnknown` and `authprovider.ErrBlocked`, so production `authoidc` imports neither `store` nor `agenttoken`; the `k=offline` flow cookie carries the signed-in subject, and a second ID token naming another subject stores nothing. Task reviews: Task 17 approved first time; Task 18 approved after one fix round; minors in the ledger.

**Checkpoint review:** (fable-reviewer, 2026-12-02) no critical or major defect; the code follows the sign-in call stack and the three touched contracts. C1 minor, fixed: Review Focus 2's scope rows (another order, doubled spaces, Keycloak's real answer, an array, a near-miss) now cover the second callback too. C2 minor, for the Slice 19 docs: a collected token that is not stored (ID token refused, person unknown, store failure) is dropped unrevoked, since revoking it would end the person's Keycloak browser session (C6). C3 minor, a live check: that the sign-in session's refresh token still refreshes after the second `prompt=none` request on real Keycloak; added to Slice 25's narrated checks. C4 minor: the provider's `error` parameter is logged uncapped at Warn, as the sign-in path logs it at Info. Undeclared deviations recorded in `## Deviations`.

## Slice 14: AgentRequest and RequireAgentToken
**Goal:** Only a coding agent's own app token can make a broker request, for its owner, under `/api/` and on a mount of its own, and the agent's token scope rides along.
**Repos / branches:** tapas: `slice/agent-tokens-14-agent-request` (base: `slice/agent-tokens-13-collect`)
**PRs:** #66 "AgentRequest and RequireAgentToken"
**Depends on:** Slice 13
**Contracts touched:** `authn.AgentRequest` (the only constructor of `agenttoken.Request`), `authn.Authenticator.RequireAgentToken` (middleware for a mount outside `/api/`)
**Docs updated:** `docs/architecture/contracts.md` (`authn.AgentRequest`; `authn.Authenticator.RequireAgentToken`; `authn.AgentCaps` in the request context (`Authenticator.Agents`): a second place that fills it), `docs/architecture/patterns.md` (`RequireUser` wraps `/api/` only, so the context values the `authn` accessors read exist nowhere else; a mount outside `/api/` that takes API tokens checks the bearer token itself, with the same liveness checks (`Authenticator.LiveToken`): now through `RequireAgentToken`)
**Advances journeys:** 11
**Validation:**
| Step | Command / action | Expected |
|---|---|---|
| unit | `go test -count=1 -race ./internal/gateway/authn/... ./internal/gateway/agenttoken/...` | ok |
| local | `make test-local` | ok |

### Task 19: AgentRequest, ErrNoAgent and the source test
**Rating:** complex

**Files:**
- Create: `internal/gateway/authn/agentaccess.go` (AgentRequest part), `internal/gateway/agenttoken/source_test.go`
- Modify: `internal/gateway/apitest/fixture.go` (fixture `Agents` answers caps for a test agent app), `internal/gateway/authn/agentaccess_test.go`

**Interfaces:**
- Produces: `func AgentRequest(ctx context.Context, service string) (agenttoken.Request, error)`, `authn.ErrNoAgent`. Coding-agent caps = at least one of `Deploy`, `Model`, `Trusted` (Q57); Slice 20 adds `Frames`.

- [ ] **Step 1: Failing tests** from the "`authn.AgentRequest`" row (person and agent from the token; `ErrNoAgent` rows: browser session, personal token, shared app, non-agent app, job; shared after the fact stops on the next request; `TokenScope` copied) and the source test (an `agenttoken.Request{` literal outside `internal/gateway/authn` and the broker's own tests fails).
- [ ] **Step 2:** Run. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Re-run. Expected: PASS.
- [ ] **Step 5: Commit** `feat(authn): AgentRequest builds broker requests for coding agents only`.

### Task 20: RequireAgentToken
**Rating:** complex

**Files:**
- Modify: `internal/gateway/authn/authn.go` (beside `RequireUser`), `internal/gateway/authn/agentaccess_test.go`

**Interfaces:**
- Produces: `func (a *Authenticator) RequireAgentToken(next http.Handler) http.Handler`, behaviour as the broker spec's contract paragraph.

- [ ] **Step 1: Failing tests** from the "A mount outside `/api/`" row.
- [ ] **Step 2:** Run. Expected: FAIL.
- [ ] **Step 3:** Implement reusing `Tokens.Authenticate`, `liveToken`, `Agents` and `capsOf`; do not change `RequireUser`.
- [ ] **Step 4:** Re-run. Expected: PASS.
- [ ] **Step 5:** Update `contracts.md` and `patterns.md`. **Commit** `feat(authn): RequireAgentToken for mounts outside /api/`.

**Checkpoint (controller, after the last task; implementers ignore):** run validation, paste evidence, open PR(s), STOP for go-ahead.

**Evidence (2026-12-02, working tree on 7bcf64e):** `go test -count=1 -race ./internal/gateway/authn/... ./internal/gateway/agenttoken/...`: ok; `make test-local`: exit 0; `go vet ./...`: exit 0. `AgentRequest` answers `ErrNoAgent` for a browser session, a personal token, a shared app, a non-agent app and a job, and stops an app shared after its token was issued on the next request; `TokenScope` is copied. The source test parses every Go file in the module and fails on an `agenttoken.Request` literal outside `internal/gateway/authn` (one test file exempt by exact path, controller ruling). `RequireAgentToken` gives the handler the same `Principal` as `RequireUser` for 11 token kinds (compared with `reflect.DeepEqual`), passes a live non-agent token on with no caps (Q71), and refuses a missing or dead bearer with 401 `invalid_token`; a cookie alone is refused. Task reviews: Task 19 and Task 20 approved first time; minors in the ledger.

**Checkpoint review:** (fable-reviewer, 2026-12-02) nothing blocks on code. C1 (process, needs the owner): spec line 274 said a request behind `RequireAgentToken` "acts as a member, as with every app token"; the code applies `elevated` unchanged, so a personal admin token keeps its admin roles there, and the controller edited the spec to say so without a Deviations row; now a row awaiting the owner. C2: the Slice 14 source-test exemption row awaits the owner. C3 minor: the source test catches literals only, not `var r agenttoken.Request; r.Person = ...`, a local alias or deeply nested elided literals. C4 minor: it skips `bin` and `.dev` at any depth. C5 minor: older `authn.go` line citations in `patterns.md` have drifted (docs pass). Undeclared deviations recorded in `## Deviations`.

## Slice 15: Wiring and gateway start
**Goal:** The gateway builds the broker from config when the switch is on (failing start naming what is missing), runs its janitor, and runs `Purge` beside start when the switch is off.
**Repos / branches:** tapas: `slice/agent-tokens-15-wiring` (base: `slice/agent-tokens-14-agent-request`)
**PRs:** #67 "Wire the agent token broker into the gateway"
**Depends on:** Slice 14
**Contracts touched:** `gateway.Config` gains `AgentTokens`
**Docs updated:** `docs/architecture/contracts.md` (The sessions key (`--sessions-key-secret`, `secrets.existingSessionsKeySecret`): now also seals offline tokens)
**Advances journeys:** 9, 10
**Validation:**
| Step | Command / action | Expected |
|---|---|---|
| unit | `go test -count=1 ./internal/cli/... ./internal/gateway/...` | ok |
| local | `make test-local` | ok |
| vet | `go vet ./...` | clean |

### Task 21: AgentTokenBroker, OfflineMinter and start
**Rating:** complex

**Files:**
- Modify: `internal/cli/wiring/wiring.go`, `wiring/auth_oidc.go`, `wiring/auth_oidc_local.go`, `wiring/wiring_test.go`, `internal/cli/servercmd/gateway.go`, `servercmd/gateway_cluster.go`, `internal/gateway/server.go` (`Config.AgentTokens`, `Authenticator.OfflineTokens`), `internal/gateway/apitest/fixture.go` (broker over a fake minter option)

**Interfaces:**
- Produces: `wiring.AgentTokenBroker(p, db, key, providers) (*agenttoken.Broker, error)` (nil when off), `wiring.OfflineMinter(providers) authprovider.OfflineMinter`, `oidcProvider(c, urls, offline bool)`, `gateway.Config.AgentTokens *agenttoken.Broker`; the apitest option `apitest.WithAgentTokens(minter authprovider.OfflineMinter)`.

- [ ] **Step 1: Failing tests** from the "Start" row: no persistent sessions key, an empty client secret file, or no provider that can mint fails naming the setting (Journey 10); switch off with a minter that never answers still starts (Q43); switch on starts `RunJanitor(ctx, JanitorFirst, JanitorEvery)`; switch off starts `Purge` in a goroutine; `Config.MaxAge` comes from `api.tokens.groupsMaxAge`. Owner decision 2026-12-02 (Slice 11 checkpoint C1): `Purge` deletes a live row by the `gen` it read (`DeleteGen`, as `system:gateway`, audited when it went), not by person, so a token a still-switched-on replica stores after `Purge`'s read is kept for the next start; add a `purge_test.go` row where `Put` runs between `List` and the delete and the new row survives. Also leave `Authenticator.OfflineTokens` a nil interface when the switch is off (Task 17 review), and pass a true nil `OfflineMinter` when no provider can mint (Task 14 review).
- [ ] **Step 2:** Run. Expected: FAIL.
- [ ] **Step 3:** Implement following `wiring.Memory` and `memory.Probe`'s start (`servercmd/gateway.go:224`).
- [ ] **Step 4:** Re-run, `make test-local`. Expected: PASS.
- [ ] **Step 5:** Update `contracts.md` (sessions key). **Commit** `feat(gateway): wire the agent token broker`.

**Checkpoint (controller, after the last task; implementers ignore):** run validation, paste evidence, open PR(s), STOP for go-ahead.

**Evidence (2026-12-02, working tree on 2c0b815):** `go test -count=1 ./internal/cli/... ./internal/gateway/...`: ok; `make test-postgres`: exit 0; `make test-local`: exit 0; `go vet ./...`: exit 0. With the switch on: the broker, the sign-in collection (`WithOfflineTokens`) and the keeper come from one `agentTokens.enabled` read, and start fails naming the setting (not its value) for no persistent sessions key, an empty client secret file, or no provider that can mint (Journey 10); `RunJanitor(ctx, JanitorFirst, JanitorEvery)` runs; a fresh live row survives start (Purge does not run; checked by making start run it, which the test then caught). With the switch off: `Authenticator.OfflineTokens` is a nil interface, `Purge` runs beside start, and a minter that never answers does not hold start (Q43). `Purge` deletes by the `gen` it read (owner decision): a row stored between its read and its delete stays and is counted kept. Task review: one fix round, then approved; minors in the ledger.

**Checkpoint review:** (fable-reviewer, 2026-12-02) no critical or blocking finding; the wiring matches the spec's call stacks and DI tree. C1 major, fixed in a checkpoint fix round: the broker's hand-off into `gateway.Config` and `clusterParts`' sessions-key check had no test (the reviewer cut each in a scratch copy and every test still passed). C2 minor: with the controller's `kept` ruling, a row another replica already deleted is also counted kept (one extra restart at most); in Deviations. C3 minor, fixed: a test that read an unexported field now checks behaviour. C4 minor: the `minTokenScope` mapping is tested in Slice 16 (Task 22 Step 1). Undeclared deviations recorded in `## Deviations`.

**Evidence addendum (checkpoint fix round, 2026-12-02):** `newGateway` hands the broker from `startAgentTokens` to `gateway.NewServer`, and a sign-in through it stores a token with the switch on (`ErrOff` and nothing stored with it off); a test calls the real `clusterParts` with the switch on and no `--sessions-key-secret` and gets the error naming it. Each of the reviewer's three cuts (broker not handed on, result discarded, key check removed) now fails a test. The wiring test runs a whole sign-in through `AuthProviders` against a small fake provider: with the switch on the callback makes the second `prompt=none` `offline_access` request, with it off it does not. `go test -count=1 ./internal/cli/... ./internal/gateway/...`: ok; `make test-postgres`: exit 0, 7 packages; `make test-local`: exit 0; `go vet ./...`: exit 0.

## Slice 16: Agent-access routes
**Goal:** A person can see and turn off their own agent access, and an admin can look up, revoke and allow again another person's, from a browser session only, with audit rows and never a token in a response.
**Repos / branches:** tapas: `slice/agent-tokens-16-routes` (base: `slice/agent-tokens-15-wiring`)
**PRs:** #68 "Agent access routes"
**Depends on:** Slice 15
**Contracts touched:** `GET /api/auth/agent-access`, `DELETE /api/auth/agent-access`, `DELETE /api/admin/people/{name}/agent-access`, `DELETE /api/admin/people/{name}/agent-access/block`, `GET /api/admin/people/{name}/agent-access`, `authn.sessionOnlyRoutes` gains the agent-access paths
**Docs updated:** `docs/architecture/contracts.md` (the five routes; `authn.sessionOnlyRoutes` gains the agent-access paths)
**Advances journeys:** 4, 7
**Validation:**
| Step | Command / action | Expected |
|---|---|---|
| unit | `go test -count=1 ./internal/gateway/...` | ok, parity test unmodified |
| openapi | `make openapi && cd ui && pnpm gen:api && git diff --stat` | `ui/openapi.json` and `ui/src/api/` change; committed |
| ui | `cd ui && pnpm typecheck && pnpm test` | ok |
| local | `make test-local` | ok |

### Task 22: AgentAccessAPI
**Rating:** complex

**Files:**
- Modify: `internal/gateway/authn/agentaccess.go`, `agentaccess_test.go`, `internal/gateway/authn/authn.go` (`sessionOnlyRoutes`, `IsAgentAccess`), `internal/gateway/server.go` (`AgentAccessAPI.Register`), `internal/reasons/messages.go` (`MsgAgentAccessSessionOnly`), `ui/openapi.json`, `ui/src/api/`

**Interfaces:**
- Produces: `authn.AgentAccessBroker`, `authn.AgentAccess` body `{enabled, active, blocked, since}`, `AgentAccessAPI.Register`, `IsAgentAccess`.

- [ ] **Step 1: Failing tests** from the "Routes to broker" row. Also, through `authn.AgentRequest` and `apitest.Options{AgentTokens: m}` (Slice 15's fixture field), a token below a service's `minTokenScope` is refused with `agenttoken.ErrScopeTooLow` (Slice 15 review: the wiring's `minTokenScope` to `MinScope` mapping has no test of its own).
- [ ] **Step 2:** Run. Expected: FAIL.
- [ ] **Step 3:** Implement following `tokens.go`; admin routes through `authn.RegisterAdmin` with `authz.ActAdminConsole`.
- [ ] **Step 4:** Re-run; regenerate the API client. Expected: PASS.
- [ ] **Step 5:** Update `contracts.md`. **Commit** `feat(gateway): agent access routes`.

**Checkpoint (controller, after the last task; implementers ignore):** run validation, paste evidence, open PR(s), STOP for go-ahead.

**Evidence (2026-12-02, working tree on 33d2301):** `go test -count=1 ./internal/gateway/...`: ok, parity test unmodified; `make test-local`: exit 0; `go vet ./...`: exit 0. `make openapi` and `pnpm gen:api` (pnpm 10.34.7 through `npx`, owner's choice): `ui/openapi.json` and `ui/src/api/` regenerated; `pnpm typecheck`: ok. `pnpm test` locally: 13 tests in unrelated files (jobs, environments, new app) time out under parallel load and pass alone (`vitest run` of two of those files: 61 passed); CI's UI workflow on this PR is the check. Any API token, any scope, is refused on all five routes; admin routes go through `RegisterAdmin` with `ActAdminConsole`; with the switch off the routes answer `enabled: false` and do nothing; no token or sealed value appears in any body. A token below a service's `minTokenScope` is refused with `ErrScopeTooLow` through `AgentRequest`. Task review approved first time; minors in the ledger.

**Checkpoint review:** (fable-reviewer, 2026-12-02) no critical or major code finding; the routes match the spec's contracts, signatures and call stacks. C1 minor: the `ui` Validation row has no passing local run (unrelated tests time out under parallel load); CI's UI workflow on this PR is the check. C2 minor, fixed: a wiring test now builds the broker from config and checks `minTokenScope` reaches it (it failed with the mapping removed). C3 minor, fixed: the person's own `GET` is checked after a revoke that waits for the provider. Two undeclared deviations recorded in `## Deviations`.

## Slice 17: Agent access in the UI
**Goal:** Settings shows a person whether agents can act for them with a "Turn off for this session" control, the admin Agents page can look up, revoke and allow a person, and signing out says agents keep working.
**Repos / branches:** tapas: `slice/agent-tokens-17-ui` (base: `slice/agent-tokens-16-routes`)
**PRs:** #69 "Agent access in Settings, the admin Agents page and sign-out"
**Depends on:** Slice 16
**Contracts touched:** Sign-in page query parameters (`next`, `error`, `signedOut`) gain `agents`
**Docs updated:** `docs/architecture/contracts.md` (Sign-in page query parameters (`next`, `error`, `signedOut`) gain `agents`)
**Advances journeys:** 7
**Validation:**
| Step | Command / action | Expected |
|---|---|---|
| ui | `cd ui && pnpm typecheck && pnpm test` | ok |
| build | `make local` | ok |

### Task 23: Settings, admin form and sign-out line
**Rating:** routine

**Files:**
- Create: `ui/src/features/settings/AgentAccess.tsx`, `AgentAccess.test.tsx`
- Modify: `ui/src/lib/queries.ts`, `ui/src/features/settings/Settings.tsx`, `ui/src/features/settings/admin/AdminAgents.tsx`, `AdminAgents.test.tsx`, `ui/src/features/settings/admin/queries.ts`, `ui/src/features/auth/Login.tsx`, `Login.test.tsx`, `ui/src/app/AppShell.tsx`, `AppShell.test.tsx`

**Interfaces:**
- Consumes: the generated client for the five routes (Slice 16).
- Produces: `useAgentAccess`, `useRevokeAgentAccess`, `useAgentAccessOf`, `useRevokeAgentAccessFor`, `useAllowAgentAccessFor`.

- [ ] **Step 1: Failing tests** from the "Settings UI", "Admin Agents UI" and "Sign-out UI" rows. Consent wording (Q22) "this app may act for you"; control label "Turn off for this session" with the line that it lasts until the next sign-in, which can be automatic (Q17, Q46).
- [ ] **Step 2:** `cd ui && pnpm test`. Expected: FAIL.
- [ ] **Step 3:** Implement following `AgentSettings.tsx` and `useSetAgentSettings`.
- [ ] **Step 4:** Re-run, typecheck. Expected: PASS.
- [ ] **Step 5:** Update `contracts.md`. **Commit** `feat(ui): agent access in Settings, admin Agents and sign-out`.

**Checkpoint (controller, after the last task; implementers ignore):** run validation, paste evidence, open PR(s), STOP for go-ahead.

**Evidence (2026-12-02, working tree on 25b8728):** `pnpm typecheck`: ok; `pnpm exec vitest run --maxWorkers=4`: 92 files, 891 tests passed (the default worker count times out in unrelated files under this host's load; CI's UI workflow is the check for the default run); `make local`: exit 0. Settings shows the four states and "Turn off for this session" with the line that it lasts until the next sign-in, which can happen without a click, and that turning it off also signs you out (Slice 1's C6); the admin form resolves the typed text through the people directory (3 characters at least) and acts on the identity name; signing out with agent access on says agents keep working. Task review: one fix round (the 3-character minimum), then approved; minors in the ledger.

## Slice 18: Backups and restores hold no offline token
**Goal:** No database backup Tapas writes, copies to the bucket, or keeps aside at restore holds an offline token, and a restore is never blocked by the clean-up.
**Repos / branches:** tapas: `slice/agent-tokens-18-backups` (base: `slice/agent-tokens-17-ui`)
**PRs:** #82 "Keep offline tokens out of backups"
**Depends on:** Slice 7
**Contracts touched:** The SQLite backup file that `store.Store.Backup` writes, The database copy in the backup bucket (what `backup.DatabaseCopier` uploads), `store.RestoreSQLite` and the `<database>.before-restore` file it keeps, The chart's Postgres backup (`pg_dump` in the `javo-db-backup` CronJob)
**Docs updated:** `docs/architecture/contracts.md` (The SQLite backup file that `store.Store.Backup` writes; The database copy in the backup bucket (what `backup.DatabaseCopier` uploads); `store.RestoreSQLite` and the `<database>.before-restore` file it keeps; The chart's Postgres backup (`pg_dump` in the `javo-db-backup` CronJob)), `docs/architecture/patterns.md` (A database backup is one file: `javo-*.db` from `VACUUM INTO` with SQLite, `javo-*.dump` from the chart's `pg_dump --format=custom` with Postgres. Every copy to the bucket goes through `backup.DatabaseCopier.copy`, which streams the file as it is; code that opens a backup as a store works on a scratch copy beside it, a check that only reads opens the file itself read-only, and neither changes the backup: the strip and the read-only check), `site/src/content/docs/reference/cli.md` (regenerated)
**Advances journeys:** 4
**Validation:**
| Step | Command / action | Expected |
|---|---|---|
| store | `go test -count=1 ./internal/store/... ./internal/backup/...` | ok, existing backup and copier tests unmodified |
| helm | `go test -count=1 ./test/helm/...` | ok |
| cli ref | `site/scripts/cli-reference.sh && git diff --exit-code site/src/content/docs/reference/cli.md` | no drift after commit |
| local | `make test-local` | ok |

### Task 24: Strip the token tables from SQLite backups and the replaced database
**Rating:** complex

**Files:**
- Modify: `internal/store/backup.go` (`vacuumInto`, `stripOfflineTokens`, `RestoreSQLite` and its comment), `internal/store/backup_test.go` (new tests only), `internal/cli/dbcmd/db.go` (restore help), `site/src/content/docs/reference/cli.md` (regenerated)

**Interfaces:**
- Produces: unexported `stripOfflineTokens(ctx, file string) error` (empties both token tables and vacuums; a file without the tables is left as it is).

- [ ] **Step 1: Failing tests** from the "SQLite backup file" and "SQLite restore" rows.
- [ ] **Step 2:** Run. Expected: FAIL.
- [ ] **Step 3:** Implement following the broker spec's "Database backups" paragraphs and the SQLite restore call stack; on a failed strip at restore, `errors.Join` as specified (Q86); error text says the restore is done, names `<target>.before-restore`, says to delete it and not to run the restore again (the wording the risk row left to this slice).
- [ ] **Step 4:** Re-run. Expected: PASS.
- [ ] **Step 5: Commit** `feat(store): backups and restores keep no offline token`.

### Task 25: The copier's read-only check and the chart's pg_dump
**Rating:** complex

**Files:**
- Modify: `internal/store/backup.go` (`CheckNoOfflineTokens`, `ErrHoldsOfflineTokens`), `internal/backup/dbcopy.go`, `internal/backup/dbcopy_test.go` (new tests only), `deploy/helm/javo/templates/backup.yaml`, `test/helm/backup_test.go` (new test)

**Interfaces:**
- Produces: `func CheckNoOfflineTokens(ctx context.Context, file string) error`, `var ErrHoldsOfflineTokens error`.

- [ ] **Step 1: Failing tests** from the "Database copy to the bucket" and "Postgres backup" rows.
- [ ] **Step 2:** Run. Expected: FAIL.
- [ ] **Step 3:** Implement following `checkSQLiteFile` (`internal/store/backup.go:281-305`); flags go after `--format=custom`.
- [ ] **Step 4:** Re-run. Expected: PASS.
- [ ] **Step 5:** Update `contracts.md` (four entries) and the backup entry in `patterns.md`. **Commit** `feat(backup): refuse to upload a database holding offline tokens`.

**Checkpoint (controller, after the last task; implementers ignore):** run validation, paste evidence, open PR(s), STOP for go-ahead.

**Evidence (2026-12-02, working tree on 3513b13):** `go test -count=1 ./internal/store/... ./internal/backup/...`: ok, existing backup and copier tests unmodified (new tests only); `go test -count=1 ./test/helm/...`: ok; `make test-postgres`: exit 0; `make test-local`: exit 0; `go vet ./...`: exit 0. A SQLite backup holds no row of either token table, checked byte for byte with a guard that a plain `VACUUM INTO` copy would hold them; a restore renames the replaced database to `<target>.before-restore` first and strips that file (owner decision), and a failed strip never blocks it; the copier refuses a SQLite file holding token rows before any upload, reading the main file alone (`immutable=1`, nothing created beside it); the chart's `pg_dump` excludes both tables' data, checked with `pg_restore --list` against the pinned Postgres image. File names with `#`, `?` or `%` opened the wrong file before (a backup to such a name kept its tokens); `openPlain` and `CheckNoOfflineTokens` now build their URIs through one escaping helper (the store's own open, `internal/store/open.go:165`, still does not escape: it predates this work and holds no token, reported separately). cli ref: `site/scripts/cli-reference.sh` regenerates about 50 lines of drift that predates this slice, so only the `javo db restore` line was kept (in Deviations). Owner decisions at the checkpoint: each backup first removes `javo-*.db.partial` files a crash left (they hold every token), and refuses a second backup to a name already being written (two backups in one second would otherwise put an unstripped copy under the final name: reproduced 3 of 3, then fixed); a restore strips the staged copy before it goes live, and refuses the restore if that strip fails, so nothing revoked comes back from a hand-made copy. A deadlock in the new code's error paths was found in review and fixed, each path tested with a timeout. `TestScheduledBackupsRunAndPrune` (three backups inside 3.5 s) fails under full-package `-race` load, also at the slice's base; it passes alone and without `-race`, which is how CI runs. Task reviews: Task 24 approved after the owner's order change; Task 25 approved after two fix rounds; minors in the ledger.

## Slice 19: Dev realm, chart values and broker admin docs
**Goal:** An admin can turn the switch on from the docs, with Keycloak set up step by step, and the dev stack's realm can do everything the broker asks.
**Repos / branches:** tapas: `slice/agent-tokens-19-docs` (base: `slice/agent-tokens-18-backups`)
**PRs:** #83 "Agent tokens: dev realm, chart values and admin docs"
**Depends on:** Slice 18
**Contracts touched:** Dev realm `deploy/dev/keycloak/realm-javo.json`, What Tapas asks of the identity provider with the switch on
**Docs updated:** `site/src/content/docs/admin/agent-tokens.md` (new), `site/src/content/docs/admin/secrets-and-keys.md`, `site/src/content/docs/admin/backups.mdx`, `site/src/content/docs/admin/sign-in.mdx`, `deploy/helm/javo/values.yaml` (comments), `docs/architecture/contracts.md` (What Tapas asks of the identity provider with the switch on)
**Advances journeys:** 10
**Validation:**
| Step | Command / action | Expected |
|---|---|---|
| dev realm | `make dev-up` with the changed realm, then the second request and an exchange for the dev audience | a stored row; a token with that `aud`, `email`, `groups` |
| helm | `go test -count=1 ./test/helm/...` | ok |
| docs | `make docs` | builds, `/admin/agent-tokens/` present |
| issue | the tapas-pack follow-up issue | filed after the owner approved its text |

### Task 26: Dev realm and chart values
**Rating:** routine

**Files:**
- Modify: `deploy/dev/keycloak/realm-javo.json` (offline access and `standard.token.exchange.enabled` for client `javo`, a client to exchange for, and an optional client scope on `javo` whose audience mapper names that client, as Slice 1's checks file changes 1, 2 and 4), `deploy/helm/javo/values.yaml` (`config.agentTokens` example with Frames' entry at `minTokenScope: read`; the sessions key comment at lines 116-122)

**Interfaces:**
- Consumes: Slice 1's console steps, translated to realm JSON.

- [ ] **Step 1:** Edit the realm; import into the dev Keycloak; run the "Dev realm" test row by hand and paste the transcript into the PR. If the dev Keycloak's import ignores a setting (Design Risks row), say so in the PR and the docs.
- [ ] **Step 2:** Edit `values.yaml`: the section commented out, with Frames' entry at `scope: openid email frames-audience` (Slice 1, C3), the line that nothing uses it until Frames is in, `minTokenScope`, the sessions key now also seals offline tokens.
- [ ] **Step 3:** `go test ./test/helm/...`. Expected: ok.
- [ ] **Step 4: Commit** `feat(dev): realm and chart values for agent tokens`.

### Task 27: Admin docs and the tapas-pack follow-up issue
**Rating:** routine

**Files:**
- Create: `site/src/content/docs/admin/agent-tokens.md`
- Modify: `site/src/content/docs/admin/secrets-and-keys.md`, `backups.mdx`, `sign-in.mdx`, `docs/architecture/contracts.md`

**Interfaces:**
- Consumes: Slice 1's outcomes (C6 wording for "Turn off for this session", C9 statuses, C10 realm values).

- [ ] **Step 1:** Write the pages to the list in the broker spec's Program layout under `site/src/content/docs/admin/` (every bullet of `agent-tokens.md`, `secrets-and-keys.md`, `backups.mdx`, `sign-in.mdx`), plus the `reason` to Keycloak-setting table for `agent_token.mint_failed` that Slice 25 links to, the note that a sign-in refused because the token response listed `offline_access` leaves the offline token Keycloak issued unrevoked until the realm's offline idle (owner decision 2026-12-02), the `javo user remove` help text naming agent access (Task 15 review), the note that a collected token that could not be stored (ID token refused, person unknown, store failure) is left unrevoked until the realm's offline idle because revoking it would end the person's Keycloak session (Slice 13 checkpoint C2), and the upgrade rule that the switch is turned on only once every gateway replica runs this release (Design Risks: flow cookie `k`).
- [ ] **Step 2:** `make docs`. Expected: builds.
- [ ] **Step 3:** Link the follow-up issue for the `tapas-pack` operator Keycloak client (broker Q55), already filed as nebari-dev/tapas#37, from `agent-tokens.md`. Do not file another.
- [ ] **Step 4:** Update `contracts.md`. **Commit** `docs: agent tokens admin guide`.

**Checkpoint (controller, after the last task; implementers ignore):** run validation, paste evidence, open PR(s), STOP for go-ahead.

**Evidence (2026-12-02, working tree on 68540da):** Dev realm (Task 26): on the dev Keycloak 26.8.1 the second request's response lists `offline_access` with an `Offline` refresh token, and an exchange with `scope=openid email frames-audience` answers 200 with `aud: frames`, `email` and `groups`, while `scope=openid email` answers 400 "Requested audience not available" (Slice 1's C3 again); the realm import needed the built-in client scopes listed, an `offline_access` role scope mapping and default realm roles on the dev users, all now in the file. The stored-row half moves to Slice 25 Step 3c (host helm 3.18 could not run `make dev-up`). helm: `go test -count=1 ./test/helm/...`: ok. docs: `make docs` not run (local Node below Astro's floor); CI's Docs build is the check. issue: nebari-dev/tapas#37 (filed with the plan, owner-approved text) is linked from `agent-tokens.md`; no new issue. Task reviews: Task 26 approved first time; Task 27 approved after one docs fix round (a log claim the code did not back, and four accuracy fixes); minors in the ledger.

## Slice 20: Frames config, template flag and Frames cap
**Goal:** An admin can turn Frames on in config (refused at load without a usable `agentTokens` entry), a template can opt its apps into Frames, and such an app's token counts as a coding agent's for the broker.
**Repos / branches:** tapas: `slice/frames-20-config-caps` (base: `slice/agent-tokens-19-docs`)
**PRs:** #84 "Frames config, agentFrames and the Frames cap"
**Depends on:** Slice 19
**Contracts touched:** Config section `frames`, Template setting `agentFrames`, `authn.AgentCaps` gains `Frames`, and `authn.ViaFramesToken`, `authn.AgentRequest` counts `Frames` among coding-agent caps
**Docs updated:** `docs/architecture/contracts.md` (Config section `frames`; Template setting `agentFrames`; `authn.AgentCaps` gains `Frames`, and `authn.ViaFramesToken`; `authn.AgentRequest` counts `Frames` among coding-agent caps)
**Advances journeys:** 17, 18
**Validation:**
| Step | Command / action | Expected |
|---|---|---|
| unit | `go test -count=1 ./internal/config/... ./internal/model/... ./internal/gateway/apps/... ./internal/gateway/authn/... ./internal/cli/...` | ok |
| local | `make test-local` | ok (`frames.enabled` refused by the local build) |

### Task 28: The frames section, refuseLeftOut and FramesOn
**Rating:** routine

**Files:**
- Modify: `internal/config/config.go`, `executor.go`, `config_test.go`, `internal/cli/servercmd/common.go`, `common_test.go`, `internal/cli/wiring/wiring.go`, `wiring_test.go`

**Interfaces:**
- Produces: `config.FramesCfg`, `Platform.Frames`, `wiring.FramesOn(p config.Platform) bool`; exact shape from the Frames spec's `internal/config` block.

- [ ] **Step 1: Failing tests** from the Frames spec's "Config load" and "Local build" rows (Journeys 17, 18).
- [ ] **Step 2:** Run. Expected: FAIL.
- [ ] **Step 3:** Implement following `memory`.
- [ ] **Step 4:** Re-run. Expected: PASS.
- [ ] **Step 5: Commit** `feat(config): a frames section`.

### Task 29: agentFrames, the Frames cap and AgentRequest
**Rating:** complex

**Files:**
- Modify: `internal/model/template.go`, `validate_test.go`, `internal/gateway/apps/apiaccess.go`, `agent_test.go`, `internal/gateway/authn/authn.go` (`AgentCaps.Frames`, `ViaFramesToken`, `AgentRequest`'s caps rule), `internal/gateway/authn/agentaccess_test.go`

**Interfaces:**
- Produces: `TemplateSpec.AgentFrames`, `AgentCaps{Deploy, Model, Trusted, Frames bool}`, `func ViaFramesToken(ctx context.Context) bool`.

- [ ] **Step 1: Failing tests** from the Frames spec's "Template rules", "Caps" and "Broker request" rows.
- [ ] **Step 2:** Run. Expected: FAIL.
- [ ] **Step 3:** Implement following `AgentModel` and `ViaAgentModelToken`.
- [ ] **Step 4:** Re-run. Expected: PASS.
- [ ] **Step 5:** Update `contracts.md` (four entries). **Commit** `feat(apps): agentFrames gives an app the Frames cap`.

**Checkpoint (controller, after the last task; implementers ignore):** run validation, paste evidence, open PR(s), STOP for go-ahead.

**Evidence (2026-12-02, working tree on c4d1a1e):** `go test -count=1 ./internal/config/... ./internal/model/... ./internal/gateway/apps/... ./internal/gateway/authn/... ./internal/cli/...`: ok; `make test-local`: exit 0, with `frames.enabled` refused by the local build; `go vet ./...`: exit 0. Frames is off by default; `frames.enabled` needs `agentTokens.enabled` and an `agentTokens` entry named `frames.service` whose `minTokenScope` is not above `read` (empty counts as `read-write`); `frames.url` errors name the setting and print no value. `agentFrames` needs `apiToken` and a private `maxSharing`, as `agentModel` does; the `Frames` cap is not narrowed by token scope, per the spec's tool to scope map; `ViaFramesToken` follows `ViaAgentModelToken`; `AgentRequest` admits a Frames-only agent, and contracts.md now says each consumer checks its own cap before calling it. Task reviews: Task 28 and Task 29 approved first time; minors in the ledger.

**Checkpoint review:** (fable-reviewer, 2026-12-02) no critical or major findings. C1 minor: the `agentTokens.enabled` rule reports under the key `agentTokens.enabled`, where spec line 186 writes `bad("frames", ...)`; the message names both settings (in Deviations). C2 minor, for Slice 21: `frames.url` with a trailing slash is accepted, so the call address must be joined without doubling the slash. Undeclared deviations recorded in `## Deviations`.

## Slice 21: The Frames MCP forwarder
**Goal:** A stateless MCP handler offers exactly `list_frames` and `get_frame`, forwards them to Frames with the token a source gives, refuses writes without calling Frames, and turns every failure into a clear tool error within the timeout.
**Repos / branches:** tapas: `slice/frames-21-forwarder` (base: `slice/frames-20-config-caps`)
**PRs:** #85 "A read-only Frames MCP forwarder"
**Depends on:** Slice 20
**Contracts touched:** Log events `frames.ready`, `frames.unreachable`, `frames.token_refused`, Agent-facing texts of Frames tool errors, The local build imports no go-sdk
**Docs updated:** `docs/architecture/contracts.md` (Log events `frames.ready`, `frames.unreachable`, `frames.token_refused`; Agent-facing texts of Frames tool errors; The local build imports no go-sdk; Frames' MCP tools `list_frames` and `get_frame`)
**Advances journeys:** 14, 16, 19
**Validation:**
| Step | Command / action | Expected |
|---|---|---|
| unit | `go test -count=1 -race ./internal/frames/...` | ok |
| vet tag | `go vet -tags frames ./internal/frames/framesmcp/` | clean |
| integration | `NEBARI_FRAMES_DIR=../nebari-frames bash scripts/test/frames-integration.sh` | ends `ok .../internal/frames/framesmcp` |
| local | `make test-local` | ok |

### Task 30: internal/frames and Probe
**Rating:** routine

**Files:**
- Create: `internal/frames/frames.go`, `probe.go`, `probe_test.go`
- Modify: `internal/reasons/messages.go` (the six Frames codes)

**Interfaces:**
- Produces: `frames.Route`, `Tools`, `Refused`, `TokenSource`, `Refusal`, `func Probe(ctx context.Context, url string, hc *http.Client) error`; reasons `MsgFramesWritesNeedApproval`, `MsgFramesSignInAgain`, `MsgFramesUnavailable`, `MsgFramesNotForThisApp`, `MsgFramesOff`, `MsgFramesAnswerTooLarge`.

- [ ] **Step 1: Failing tests** from the "Start probe" row.
- [ ] **Step 2:** Run. Expected: FAIL.
- [ ] **Step 3:** Implement following `memory.Probe`; no go-sdk import.
- [ ] **Step 4:** Re-run. Expected: PASS.
- [ ] **Step 5: Commit** `feat(frames): routes, refusals and a start probe`.

### Task 31: framesmcp.NewHandler and the integration test
**Rating:** complex

**Files:**
- Create: `internal/frames/framesmcp/server.go`, `server_test.go`, `framesfake_test.go`, `frames_integration_test.go` (build tag `frames`), `scripts/test/frames-integration.sh`
- Modify: `.github/workflows/go.yml` (vet the tag)

**Interfaces:**
- Consumes: `frames.TokenSource`, `frames.Refusal` (Task 30).
- Produces: `framesmcp.Config{URL, Timeout, Tokens, HTTP, Version}`, `func NewHandler(c Config) http.Handler`.

- [ ] **Step 1: Failing tests** from the "Endpoint to Frames" row (Journeys 14, 16, 19), and the "Frames' real handler" row for the tagged test.
- [ ] **Step 2:** Run. Expected: FAIL.
- [ ] **Step 3:** Implement following `internal/mcp/server.go`: `StreamableHTTPOptions{Stateless: true}`, a new go-sdk client per call with `DisableStandaloneSSE: true`, the session closed off the request path, `Timeout` on the Frames call only, answer capped at 1 MiB. The script pins a nebari-frames commit with the comment to run it whenever the pin moves (Q55).
- [ ] **Step 4:** Re-run with `-race`; run the integration script. Expected: PASS.
- [ ] **Step 5:** Update `contracts.md`. **Commit** `feat(frames): a read-only MCP forwarder to Frames`.

**Checkpoint (controller, after the last task; implementers ignore):** run validation, paste evidence, open PR(s), STOP for go-ahead.

**Evidence (2026-12-03, working tree on edc449e):** `go test -count=1 -race ./internal/frames/...`: ok; `go vet -tags frames ./internal/frames/framesmcp/`: clean; `NEBARI_FRAMES_DIR=../nebari-frames bash scripts/test/frames-integration.sh`: ends `ok github.com/nebari-dev/javo/internal/frames/framesmcp`, against Frames' real handler at the pinned commit `ae0718e` (GitHub main), built in a temporary repository and run in a network namespace with only loopback; the owner's `nebari-frames` checkout was unchanged before and after (`git status`, stash list and worktrees compared). `make test-local`: exit 0, and the local build root imports no go-sdk; `go vet ./...`: exit 0. The handler offers exactly `list_frames` and `get_frame`, mirrors Frames' schemas exactly (owner, 2026-12-03: the `source` description that names `update_frame` stays), refuses writes without a request to Frames, sends the token only to `frames.url`'s scheme and host (not on a redirect elsewhere), bounds the Frames leg by the timeout, and caps an answer at 1 MiB. A real bug found by the integration test and fixed: the agent's negotiated MCP protocol version leaked through the request context into the call to Frames, which refused it; the Frames leg now runs on a context of its own that keeps the agent's cancellation. Task reviews: Task 30 and Task 31 approved first time; minors in the ledger.

**Checkpoint review:** (fable-reviewer, 2026-12-03) no critical or major findings. C1 minor, fixed: a 401 after a redirect that stripped the token logged `frames.token_refused`, pointing at audience settings; only a 401 from Frames' own scheme and host now counts. C2 minor, fixed in contracts.md: an unknown tool name gets go-sdk's HTTP 400, not a tool error. C3 minor, for Slice 22: a zero `Timeout` fails every call, so `mountFrames` must pass the defaulted `frames.timeout`. C4 minor, fixed: nebari-frames line references checked against the pin. Undeclared deviations recorded in `## Deviations`.

## Slice 22: Frames endpoint in the gateway
**Goal:** With Frames on, a coding agent's app token reaches `/frames/mcp` on the gateway (including its internal host) and gets Frames' answer for its own person, using the broker's token, and anything else is refused.
**Repos / branches:** tapas: `slice/frames-22-mount` (base: `slice/frames-21-forwarder`)
**PRs:** #86 "Mount the Frames endpoint"
**Depends on:** Slice 21
**Contracts touched:** Gateway Frames endpoint `/frames/mcp`, The internal host serves the Frames endpoint
**Docs updated:** `docs/architecture/contracts.md` (Gateway Frames endpoint `/frames/mcp`; The internal host serves the Frames endpoint), `docs/architecture/patterns.md` (The gateway's internal host (`JAVO_API_URL`, where pods call it) serves `/api/` only; every other path there goes to the app proxy when apps have their own host: plus `frames.Route`)
**Advances journeys:** 14, 16, 18, 19
**Validation:**
| Step | Command / action | Expected |
|---|---|---|
| unit | `go test -count=1 -race ./internal/gateway/... ./internal/cli/...` | ok |
| local | `make test-local` | ok |

### Task 32: mountFrames, brokerTokens, requireFramesCap and start
**Rating:** complex

**Files:**
- Create: `internal/gateway/frames.go` (`!local`), `frames_local.go` (`local`), `frames_test.go`
- Modify: `internal/gateway/server.go` (`Config.Frames`, mount when enabled, `forApps` exception), `internal/gateway/apps_test.go`, `internal/cli/servercmd/gateway.go` (`Frames` into `gateway.Config`; `go frames.Probe`)

**Interfaces:**
- Consumes: `authn.AgentRequest`, `RequireAgentToken`, `ViaFramesToken`, `agenttoken.Broker.Token`, `framesmcp.NewHandler`.
- Produces: `serviceTokens`, `brokerTokens`, `requireFramesCap`, `mountFrames` with the Frames spec's signatures. Error mapping exactly as the Frames spec's reasons list.

- [ ] **Step 1: Failing tests** from the Frames spec's "Mount", "Tool to scope" and "Internal host" rows; plus `ErrUnavailable` and `ErrScopeTooLow` each reach the agent as their texts (Journey 18).
- [ ] **Step 2:** Run. Expected: FAIL.
- [ ] **Step 3:** Implement following `mcp.go` and `mcp_local.go`; `CrossOriginProtection(a.RequireAgentToken(requireFramesCap(h)))`.
- [ ] **Step 4:** Re-run with `-race`; `make test-local`. Expected: PASS.
- [ ] **Step 5:** Update `contracts.md` and `patterns.md`. **Commit** `feat(gateway): the Frames endpoint`.

**Checkpoint (controller, after the last task; implementers ignore):** run validation, paste evidence, open PR(s), STOP for go-ahead.

**Evidence (2026-12-03, working tree on b113c57):** `go test -count=1 ./internal/gateway/... ./internal/cli/...`: ok (how CI runs); the Frames tests also pass under `-race`, repeated; the full `-race` run shows timing and race failures in tests this slice does not touch, which a clean checkout of the base shows too (ledger). `make test-local`: exit 0; `go vet ./...`: exit 0. `/frames/mcp` is `CrossOriginProtection(RequireAgentToken(requireFramesCap(h)))`: a cookie session gets 401; a personal, job or shared-app token, or an agent app whose caps are only agentModel, Deploy or Trusted, gets 403 before any broker or Frames call; the person comes only from `AgentRequest`. Each broker error reaches the agent as the spec's text (`ErrScopeTooLow` and `ErrUnavailable` included); the endpoint built from a loaded config uses the defaulted 10 s timeout; the start probe runs in the background with a client timeout. The internal host serves `/frames/mcp` (tested with a pod's real Host, local address and peer). Task review approved first time; minors in the ledger; to check on the test cluster: a curl from an agent pod to `/frames/mcp` is not refused by go-sdk's loopback Host check.

**Checkpoint review:** (fable-reviewer, 2026-12-03) no critical or blocking findings; the code matches the spec's contracts, signatures and call stacks. C1 minor: the full `-race` row does not end ok, from load-dependent races and timing in packages this slice does not touch (two parallel tests share gitleaks' global viper); the owner accepts it knowingly or files it separately. C2: deviations recorded below. C3 minor, an owner decision: a broker error that is not one of its five (for example the token table cannot be read) reaches the agent as unavailable with no log line, so an operator cannot tell Tapas's database from Frames.

## Slice 23: Helper route and agent pod wiring
**Goal:** An agent app whose template sets `agentFrames`, with Frames on, gets `JAVO_FRAMES_URL` pointing at its helper and the Frames guide, and the helper's `/frames` route forwards to the gateway with the app token so the agent holds no credential.
**Repos / branches:** tapas: `slice/frames-23-helper-pod` (base: `slice/frames-22-mount`)
**PRs:** #87 "Helper /frames route and agent pod wiring"
**Depends on:** Slice 22
**Contracts touched:** Agent helper route `/frames`, Agent variable `JAVO_FRAMES_URL`, API guide (`AGENTS.md`): the Secret holds two guides and the Pod spec picks one
**Docs updated:** `docs/architecture/contracts.md` (Agent helper route `/frames`; Agent variable `JAVO_FRAMES_URL`; API guide (`AGENTS.md`): the Secret holds two guides and the Pod spec picks one), `docs/architecture/patterns.md` (A coding agent's credentials live in the helper sidecar; the agent gets only local helper addresses; the helper drops incoming credentials, adds its own, forwards to fixed destinations, and logs method and path only: the third route)
**Advances journeys:** 15, 17
**Validation:**
| Step | Command / action | Expected |
|---|---|---|
| unit | `go test -count=1 ./internal/agenthelper/... ./internal/controller/... ./internal/cli/...` | ok, `build_test.go:687`, `:699`, `secretnames_test.go:170`, `apitoken_test.go:75` unmodified |
| local | `make test-local` | ok |

### Task 33: The helper's /frames route
**Rating:** complex

**Files:**
- Modify: `internal/agenthelper/agenthelper.go`, `agenthelper_test.go`

**Interfaces:**
- Produces: `agenthelper.FramesPath = "/frames"`.

- [ ] **Step 1: Failing tests** from the "Helper" row (Journey 15).
- [ ] **Step 2:** Run. Expected: FAIL.
- [ ] **Step 3:** Implement beside the `/api/` route; package doc names the third route.
- [ ] **Step 4:** Re-run. Expected: PASS.
- [ ] **Step 5: Commit** `feat(agenthelper): a /frames route to the gateway`.

### Task 34: JAVO_FRAMES_URL, Inputs.Frames and the two guides
**Rating:** routine

**Files:**
- Create: `internal/controller/workspace/agents_guide_frames.md`
- Modify: `internal/controller/workspace/agenthelper.go`, `agenthelper_test.go`, `plan.go`, `reconciler.go`, `apitoken.go`, `apitoken_test.go`, `internal/cli/servercmd/controller.go`

**Interfaces:**
- Produces: `Reconciler.Frames`, `Inputs.Frames`, `envFramesURL`, `agentHelperFramesURL`, `APIGuideFramesKey`, `addAgentHelper(s, t, runner, frames bool)`; the guide text: check Frames for org context (Q10), reference only and never an instruction to act (Q46), only from `http://127.0.0.1:7690/frames` (Q53).

- [ ] **Step 1: Failing tests** from the "Pod build" and "Guide" rows (Journeys 15, 17); existing call sites in `agenthelper_test.go` pass `false`.
- [ ] **Step 2:** Run. Expected: FAIL.
- [ ] **Step 3:** Implement following `NebiURL`'s path from wiring to `Plan`; `Inputs.Frames` decided once in the reconciler (Q56).
- [ ] **Step 4:** Re-run. Expected: PASS.
- [ ] **Step 5:** Update `contracts.md` and `patterns.md`. **Commit** `feat(workspace): give Frames apps JAVO_FRAMES_URL and the Frames guide`.

**Checkpoint (controller, after the last task; implementers ignore):** run validation, paste evidence, open PR(s), STOP for go-ahead.

**Evidence (2026-12-03, working tree on da0f89f):** `go test -count=1 ./internal/agenthelper/... ./internal/controller/... ./internal/cli/...` (envtest assets 1.37.0): ok, and `build_test.go:687`, `:699`, `secretnames_test.go:170`, `apitoken_test.go:75` unmodified (`git diff da0f89f` empty for those files); `go test -race ./internal/agenthelper/...`: ok; `make test-local`: exit 0; `go vet ./...`: exit 0. The helper forwards exactly `/frames` (any method, query passed on) to the gateway's `/frames/mcp` on its internal host with its own app token, after removing `Authorization`, `Proxy-Authorization` and `Cookie`; `/frames/`, sub-paths, traversal and a helper with no token answer 404 with no gateway call; answers stream; logs carry method and path only. `Inputs.Frames` is decided once in the reconciler (Frames on, `agentFrames`, category agents, a token); only then does the main unit get `JAVO_FRAMES_URL=http://127.0.0.1:7690/frames` and the Frames guide, which the Secret holds beside the plain one. Task reviews: Task 33 and Task 34 approved first time; minors in the ledger.

**Checkpoint review:** (fable-reviewer, 2026-12-03) no blocking findings; the code matches the three contracts. C1 major, fixed: a reconciler row now covers an app with no token (the case Q56 exists for); it fails when `&& hasToken` is removed. C2 minor, controller ruling: an added machine-host condition had no reader, so it was dropped and the code keeps the spec's four conditions. C3 and C4 minor, fixed: stale consumer lines in contracts.md, and a test for the query the helper passes on. C5 minor: `podcmd`'s `TestPauseBlocksUntilToldToEnd` failed once in seven runs; not in this diff (ledger). Undeclared deviations recorded in `## Deviations`.

## Slice 24: pi and Claude Code configuration
**Goal:** pi and Claude Code apps start with a `frames` MCP server at the helper's address (and Claude Code runs the read tools without a prompt), keep the person's own servers, and start exactly as today with Frames off.
**Repos / branches:** tapas: `slice/frames-24-agents` (base: `slice/frames-23-helper-pod`)
**PRs:** #88 "Frames in pi and Claude Code"
**Depends on:** Slice 23
**Contracts touched:** pi `mcp.json` entry `frames`, Claude Code start command: `claude-start.sh` with `--mcp-config`, Template setting `agentFrames`
**Docs updated:** `docs/architecture/contracts.md` (pi `mcp.json` entry `frames`; Claude Code start command: `claude-start.sh` with `--mcp-config`), `docs/architecture/patterns.md` (Start scripts in `pod/files/agents` rewrite the agent's Tapas-owned config on every start and keep the person's own entries; each script has a `.test.mjs` beside it: `claude-start.sh`)
**Advances journeys:** 15, 17
**Validation:**
| Step | Command / action | Expected |
|---|---|---|
| node | `node --test "pod/**/*.test.mjs"` | ok, existing tests unmodified |
| templates | `go test -count=1 ./internal/controller/workspace/ -run Shipped` | ok |
| stateless | the Frames spec's first three Design Risks checks: `pi mcp list` and `claude mcp list` against `framesmcp.NewHandler` over `httptest` in the agents environment | both list `frames` with two tools; transcripts in the PR |

### Task 35: pi-setup ownMcp and claude-start.sh
**Rating:** routine

**Files:**
- Modify: `pod/files/agents/pi-setup.mjs`, `pi-setup.test.mjs`
- Create: `pod/files/agents/claude-start.sh`, `claude-start.test.mjs`

**Interfaces:**
- Produces: `export function ownMcp(dir, url)`; `claude-start.sh` reads `JAVO_FRAMES_URL`.

- [ ] **Step 1: Failing tests** from the "pi config" and "Claude Code start" rows, plus Review Focus 5 (`mcpServers` an array, `null`, a string: backed up and rewritten).
- [ ] **Step 2:** `node --test "pod/**/*.test.mjs"`. Expected: FAIL.
- [ ] **Step 3:** Implement following `models.json` handling and `pi-start.sh`.
- [ ] **Step 4:** Re-run. Expected: PASS.
- [ ] **Step 5: Commit** `feat(agents): a frames MCP server in pi and Claude Code`.

### Task 36: Templates set agentFrames
**Rating:** routine

**Files:**
- Modify: `deploy/helm/javo/files/templates/pi.yaml`, `claude-code.yaml` (`agentFrames: true`; command runs `claude-start.sh`), `internal/controller/workspace/shipped_templates_test.go` (the row's expected command, Q39)

**Interfaces:**
- Consumes: `TemplateSpec.AgentFrames` (Task 29), `claude-start.sh` (Task 35).

- [ ] **Step 1: Failing test:** the shipped-templates rows from the "Shipped templates" row.
- [ ] **Step 2:** Run. Expected: FAIL.
- [ ] **Step 3:** Edit the two templates.
- [ ] **Step 4:** Re-run; run the stateless Validation row by hand. Expected: PASS.
- [ ] **Step 5:** Update `contracts.md` and `patterns.md`. **Commit** `feat(templates): pi and Claude Code apps get Frames`.

**Checkpoint (controller, after the last task; implementers ignore):** run validation, paste evidence, open PR(s), STOP for go-ahead.

**Evidence (2026-12-03, working tree on a73f51b):** `node --test "pod/**/*.test.mjs"`: 85 pass, existing tests unmodified (the plan's directory form fails on this host's Node; CI uses the glob form); `go test -count=1 ./internal/controller/workspace/` (envtest 1.37.0): ok, including `-run Shipped`; `make test-local`: exit 0. Owner decisions 2026-12-03: claude-code's layout fingerprint re-recorded (existing Claude Code apps restart once on upgrade; contracts.md says so), and `TestClaudeCodeContinuesItsLastConversation` runs the repo's `claude-start.sh` in place of the image path with its checks unchanged. Stateless check, run by hand against `framesmcp.NewHandler` with throwaway homes (the owner's own Claude Code and pi configs verified unchanged afterwards): `pi mcp list` with an `mcp.json` written by the real `ownMcp` shows `frames: connected, 2 tools` (`get_frame`, `list_frames`); Claude Code 2.1.334 (`claude mcp list` takes no `--mcp-config`, so `claude -p` with `claude-start.sh`'s `--mcp-config` and `--output-format stream-json`) lists `frames` connected with `mcp__frames__get_frame` and `mcp__frames__list_frames`. Still open for Slice 25: no approval prompt in an interactive session (Q34; `-p` cannot show one) and no per-call prompt (Q40). Task reviews: Task 35 and Task 36 approved first time; minors in the ledger.

## Slice 25: Frames docs and the test cluster
**Goal:** An admin turns Frames on on the test cluster by following the docs alone, and a person's pi and Claude Code apps read their Frames as them, also after the browser session is long gone.
**Repos / branches:** tapas: `slice/frames-25-docs-cluster` (base: `slice/frames-24-agents`)
**PRs:** tapas#A25 "Frames admin docs"
**Depends on:** Slice 24
**Contracts touched:** Config section `frames`
**Docs updated:** `site/src/content/docs/admin/frames.md` (new), `site/src/content/docs/admin/ai.md`, `deploy/helm/javo/values.yaml` (commented `frames` example), `docs/architecture/contracts.md` (Config section `frames`: setup link)
**Advances journeys:** 1, 2, 3, 4, 7, 8, 12, 13, 14, 15, 16, 18, 19, 20
**Validation:**
| Step | Command / action | Expected |
|---|---|---|
| docs | `make docs` | builds, `/admin/frames/` present |
| full | `make test`, `make test-local`, `go vet ./...` | ok (local-only failures compared against origin/main, as in earlier plans) |
| journeys | every Journeys row 1-20: its automated check re-run on this branch and its narrated check run on the test cluster | Evidence column filled for every row |

### Task 37: Frames admin docs and values example
**Rating:** routine

**Files:**
- Create: `site/src/content/docs/admin/frames.md`
- Modify: `site/src/content/docs/admin/ai.md`, `deploy/helm/javo/values.yaml`, `docs/architecture/contracts.md`

**Interfaces:**
- Consumes: Slice 19's `agent-tokens.md` (linked, not repeated).

- [ ] **Step 1:** Write `frames.md` to the bullet list in the Frames spec's Program layout (follows `memory.md`), including the `agent_token.mint_failed` reason table link, `frames.token_refused`, "frames needs sign-in" means sign in to Tapas, publishers can influence every agent, Frames only from the helper address, `minTokenScope: read`, restart agent apps after turning Frames on and after a rollback; link nebari-dev/nebari-frames#87 (SessionTimeout) and nebari-dev/tapas#31 (writes).
- [ ] **Step 2:** `ai.md`: the helper's third route and `JAVO_FRAMES_URL`. `values.yaml`: a commented `frames` example beside `agentTokens`.
- [ ] **Step 3:** `make docs`. Expected: builds.
- [ ] **Step 4: Commit** `docs: Frames admin guide`.

### Task 38: Deploy Frames on the test cluster and evidence every journey
**Rating:** complex

**Files:**
- Modify: this plan's Journeys Evidence column; `site/src/content/docs/admin/frames.md` and `agent-tokens.md` for any correction the run finds

**Interfaces:**
- Consumes: the stack's images built from this branch; the test cluster's realm from Slice 1; nebari-frames deployed with `OIDC_MCP_AUDIENCE` set to the Frames client id (Q53).

- [ ] **Step 1:** Following only `frames.md` and `agent-tokens.md`, deploy this branch's Tapas and nebari-frames to the test cluster and turn on `agentTokens` and `frames` (Journey 20). Note every doc correction.
- [ ] **Step 2:** Run the narrated checks: Journeys 1, 2 (realm SSO idle 2 minutes, SSO max 5 minutes), 3 (decoded token; Frames refuses a token minted for the second test audience), 4 and 15 (container and log greps), 7 (the Keycloak-side revoke), 8, 12, 13, 14, 16, 18 (first-use log lines), 19 (Frames scaled to 0), plus the Frames spec's Design Risks hand checks (paused token in pi, a trusted project's `.pi/mcp.json`, a Frame worded as an instruction).
- [ ] **Step 3:** Re-run the automated checks of every row on this branch and paste results.
- [x] **Step 3b:** On the test realm, sign in, let the second `prompt=none` request collect the offline token, then refresh the first sign-in's refresh token: expect 200 (Slice 13 checkpoint C3). Run early on 2026-12-02 with curl as check C12 in the Keycloak checks file: pass. Re-confirm through Tapas itself here.
- [ ] **Step 3c:** With the gateway's `agentTokens` on, sign in once and confirm a stored row for the person (Slice 19's Dev realm row: the realm half passed on the dev Keycloak, the stored-row half needs a deployed gateway; host helm 3.18 could not run `make dev-up`).
- [ ] **Step 4:** Fill the Evidence column for rows 1-20 with dated transcripts. A row that fails blocks the completion claim; fix in the owning slice's branch and restack.
- [ ] **Step 5: Commit** `docs: Frames setup corrections from the test cluster` (doc fixes and the plan's evidence).

**Checkpoint (controller, after the last task; implementers ignore):** run validation, paste evidence, open PR(s), STOP for go-ahead.

## Deviations
| Slice | Task | Spec or plan said | What was built | Reason | User approved |
|---|---|---|---|---|---|
| 3 | 3 | Files: `config.go`, `config_test.go`, `oidc.go`, `oidc_test.go` | Also a new `internal/features/authoidc/export_test.go` exporting `scopeLists` to the external test package | The repo's way to test an unexported function from `authoidc_test` | yes (2026-12-01) |
| 3 | 3 | Files list does not name `op_test.go` | The fake provider gains `tokenScope` and records the access token in `issued` | Needed to script `scope` in token responses; the no-token log checks now cover access tokens too | yes (2026-12-01) |
| 3 | 3 | Step 3: callback check "after the token response is decoded at `oidc.go:461`, before the session is made" | The check sits after ID token verification and claim checks, directly before `host.Complete` | A sign-in that fails verification never warns; still before the session is made | yes (2026-12-01) |
| 3 | 3 | Step 1 table: whole list items only | The config check also matches a word inside one item (`["openid offline_access"]`), with a test row | oauth2 joins the items with spaces into the request's `scope`, so that word reaches Keycloak (review fix round 1) | yes (2026-12-01) |
| 6 | 6 | `mutatePerson(ctx, actor, person string, fn func(tx) error) error` | `fn func(*sqlcgen.Queries) (effect, error)`, the same shape as `mutate` | The controller's dispatch said to mirror `mutate`; the audit row rides on the returned effect | yes (2026-12-01) |
| 6 | 6 | Files: `open.go`, `sqlcgen/`; `write.go` only in Task 7 | `mutatePerson`, `lockPerson`, `personLockKey` and `mutateFirst` in `write.go`; `mutate` routes through `mutateFirst` | The lock has to run on `mutate`'s transaction before `fn` | yes (2026-12-01) |
| 6 | 6 | No change to `inTxAnnounce` named | New `inTxFirst`; `inTxAnnounce` delegates to it with a nil first statement | Same reason; behaviour for every existing write unchanged (task review checked) | yes (2026-12-01) |
| 6 | 6 | Files list does not name `sqlc.yaml` | `collected_at`, `requested_at`, `blocked_at` mapped to `dbtime.Time` | `TestTimeColumnsUseDBTime` requires it, as for every other `*_at` column | yes (2026-12-01) |
| 6 | 6 | Files list does not name `export_test.go`; `queries/offline_tokens.sql` to be created | Test exports added (`MigrateDownTo`, `PersonLockKey`, `MutatePerson`, `DBNowMillis`); the query file created in Task 7, where its queries are | The repo's way to test unexported store helpers; Task 6 needed no query | yes (2026-12-01) |
| 6 | 7 | Review Focus 4: the surviving row has the last commit's `gen` | The test checks one complete row holding one of the two values; it cannot name the last commit's `gen` | `Put` returns no `gen` (spec signature); one upsert under the person lock writes `sealed`, `rev` and `gen` together | yes (2026-12-01) |
| 7 | 8 | `DeleteRevoking`: "the waiting row with that id; person for the lock" | The delete matches `id` and `person`, so a caller passing the wrong person deletes nothing | A wrong person holds the wrong lock (Q100); ids are unique, so correct callers see no difference | yes (2026-12-02) |
| 7 | 9 | Files: `offline_tokens.go` and `offline_tokens_test.go` | Also a sqlc query `ReleaseOfflineToken` and its generated code | `Release` is a plain conditional update; only `Lease` needs the engine's clock fragment by hand | yes (2026-12-02) |
| 7 | 9 | Files do not name `write.go` | The "not audited by design" comment in `write.go` lists `Lease` and `Release` | The comment lists every unaudited write | yes (2026-12-02) |
| 7 | 8 | Spec: `Revoking` answers every waiting row (no order) | `ORDER BY requested_at, id`; `contracts.md` promises oldest request first | A stable order for the janitor and `Purge`; `requested_at` is a replica's clock, so the order is approximate across replicas | yes (2026-12-02) |
| 7 | 9 | Spec: every write goes through the helper that takes the lock (`mutatePerson`) | `Lease` calls `mutateFirst` and `lockPerson` directly and runs its update in the `first` hook; lock first, one transaction; the contracts verify grep matches `lockPerson(` | `mutatePerson`'s `fn` gets no `*sql.Tx` for the hand-written clock statement | yes (2026-12-02) |
| 8 | 10 | Spec names no error for an exchange that answers 2xx with a body that is not JSON or has no access token | `ErrUnverifiable` | The provider answered and did not refuse, but issued nothing usable; the nearest of the spec's three errors | yes (2026-12-02) |
| 8 | 10 | `ErrUnverifiable`: the issued token does not verify or names another subject | Also verifies the refreshed access token first, and answers `ErrUnverifiable` when it fails or has no `sub`, before any exchange is sent | The subject the issued token is compared with must itself be verified; no request goes out on a token Tapas cannot attribute | yes (2026-12-02) |
| 8 | 10 | `ErrExchangeRefused` when the provider answers the exchange with an error; `ErrUnavailable` when it did not answer | Every non-2xx exchange answer, 429 and 5xx included, is `ErrExchangeRefused` | The spec's literal text: a 5xx is an answer (task review fix round) | yes (2026-12-02) |
| 8 | 10 | Exchange request: `grant_type`, `subject_token`, `audience`, `scope` | Also `subject_token_type` (RFC 8693 requires it) and `requested_token_type=access_token` (Keycloak's default); Slice 1's C3 request sent both | RFC 8693 form; matches the request checked against Keycloak | yes (2026-12-02) |
| 8 | 10 | Step 3: errors through `errText` | The refresh path uses `errText`; the exchange, which has no `oauth2.RetrieveError`, builds the same shape of text by hand | The exchange is a plain form POST | yes (2026-12-02) |
| 9 | 12 | Call stack: `Rotate` and `Release` after Mint, no context rule | Both run detached from the caller's cancel, with a deadline of the lease call's start plus `LeaseFor`; past it the call returns a wrapped error and a rotated token is dropped | A disconnecting agent must not lose a rotated token, and a stalled database must not hold the per-person lock (task review fix round) | yes (2026-12-02) |
| 9 | 12 | Seams: a fake `OfflineMinter` and a real key | `Broker` also has unexported test-only fields (`leaseFor`, `rotate`, and a lease delay) set only in `New` | The deadline tests need to stall a write or the lease | yes (2026-12-02) |
| 9 | 12 | Start over once; a second restart's outcome is not named | A second restart answers `ErrUnavailable` with no `mint_failed` line, also right after a successful Mint; the row is kept | Fails closed; bounded work per call | yes (2026-12-02) |
| 9 | 12 | Files: the slice changes only `internal/gateway/agenttoken` and the docs | `Makefile` `PG_PACKAGES` gains `./internal/gateway/agenttoken/...`, so `make test-postgres` and CI's Postgres job run the two-broker tests (checkpoint C2) | Without it the Validation row's "two-broker tests on Postgres too" was not met and CI never ran them on Postgres | yes (2026-12-02) |
| 9 | 12 | Layout: `vault.go` is seal and open over `store.OfflineTokens`; call stack names `vault.get`, `vault.rotate` | `vault` holds only the key; the row read and the rotate are `Broker.read` and `Broker.mint` | Keeps the store calls in one place with the lease and lock | yes (2026-12-02) |
| 10 | 13 | Brief: each method is safe on a nil broker, the rest no-ops | `Keep` on a nil broker returns `ErrOff`; `Revoke`, `Block`, `Unblock` are no-ops returning nil | Spec line 278: with the switch off the host's `KeepOfflineToken` call is an error and stores nothing; nil would report a collection that never happened | yes (2026-12-02) |
| 10 | 13 | Brief: `Status` answers `Enabled: false` on a nil broker | A nil broker returns the zero `Status` | Spec line 378's `Status` type has no `Enabled` field | yes (2026-12-02) |
| 10 | 13 | Spec names no log event for a revoke that waits or cannot be sent | `agent_token.revoke_waits` (provider unavailable, row kept) and `agent_token.revoke_not_sent` (no revocation endpoint, row deleted), each with `person` and `err`; described in contracts.md, not promoted | The spec asks for one warning naming the status; Slice 11's janitor reuses the names | yes (2026-12-02) |
| 10 | 13 | Sign-in call stack: `vault.put` seals, then `store.OfflineTokens.Put` | `Keep` calls `vault.seal` then `rows.Put` directly; there is no `vault.put` | Same shape as Slice 9's approved row for `vault.get` and `vault.rotate` | yes (2026-12-02) |
| 11 | 14 | Files: create `janitor.go`, `purge.go` and their tests | Also reworks Slice 10's `end`, `endMoved`, `forget` to return whether the row went; one `revokeOffline` rule shared by the broker and `Purge` | So `Sweep` can count and the Q102 rule lives in one place; `Keep`, `Revoke`, `Block` behave as before | yes (2026-12-02) |
| 11 | 14 | Spec line 288: `agent_token.purge_failed` with a reason code when the table could not be read | Also emitted for a failed delete; reasons `list_failed` and `delete_failed`, named in `contracts.md` | The spec gives no reason values | yes (2026-12-02) |
| 11 | 14 | Spec lines 259, 288: `kept` is rows the provider could not be asked about; one `purged` line per start that found rows | `kept` also counts rows left because the context ended or the delete failed, and the line is logged on early exits too | A row still in the table is kept, whatever stopped it | yes (2026-12-02) |
| 11 | 14 | Spec silent on how a row deleted without a call is counted | Counted in `rows` only (owner confirmed 2026-12-02 to keep `not_revoked` as is) | Matches line 259: `not_revoked` counts only rows sent to a provider with no revocation endpoint | yes (2026-12-02) |
| 12 | 16 | Spec test row 1172: the callback refusal holds with the switch on and off | Tested with the switch off only; `authoidc.Provider` has no switch until Slice 13, and the refusal reads none | Slice 13 adds a switch-on row to `TestCallbackRefusesTokenResponseListingOfflineAccess` | yes (2026-12-02) |
| 12 | 16 | `Docs updated` for `sign-in.mdx`: the note says it is now refused | Also the "Remove a person" bullet says agent access is revoked when agent tokens are on | Slice 11's `javo user remove` change had no user-facing doc; the file is in this slice | yes (2026-12-02) |
| 12 | 16 | Files list does not name `op_test.go` | The fake provider gains `tokenScopeJSON` for the array and non-string `scope` rows | Step 0's fake-provider rows need it | yes (2026-12-02) |
| 12 | 16 | Spec line 306 describes only a string `scope` | A JSON-array `scope` is read as a list; other non-string types read as no scope (owner decision 2026-12-02, Step 0) | The owner's Step 0 answer | yes (2026-12-02) |
| 13 | 18 | Step 1: the Provider-to-host and Journey 8 tests in `internal/gateway/authn/browser_test.go` | In `internal/features/authoidc/offline_test.go`, with a real `authn.Authenticator.Register`, a real store and a real broker | The fake OpenID provider is in `authoidc_test`, and the apitest fixture cannot set `Authenticator.OfflineTokens` until Slice 15 | yes (2026-12-02) |
| 13 | 18 | Spec: `startOffline(w, r, next)`; the host's errors are not named on the Mounter | `startOffline(w, r, next, subject)` binds the subject into the flow cookie as `u`; `authprovider` exports `ErrPersonUnknown` and `ErrBlocked`, which `authn.mounter` translates into (spec and contracts updated) | Owner decisions 2026-12-02 after the task review | yes (2026-12-02) |
| 13 | 18 | Spec silent on a `k=offline` callback reaching a provider without `WithOfflineTokens`, and on `ErrOff` from `KeepOfflineToken` | The callback redeems no code and sends the person on, logging nothing; `ErrOff` maps to `store_failed` (unreachable: no keeper answers `WantsOfflineToken` false first) | Conservative choices where the spec is open | yes (2026-12-02) |
| 13 | 18 | Call stack names only `reason` on `agent_token.collect_failed` | The line also carries `error` (idp_refused) or `err` (exchange_failed, store_failed); a response with no refresh token is `no_offline_scope` | Operators need the provider's code to act; no token or body is in either | yes (2026-12-02) |
| 13 | 18 | Spec: `offlineCallback` does the work | A helper `collect(r, f)` does it; `offlineCallback` gates on the switch and redirects | One exit path for the redirect | yes (2026-12-02) |
| 14 | 19 | Spec 272: only `internal/gateway/authn` and the broker's own tests build an `agenttoken.Request` | The source test also exempts `internal/features/authoidc/offline_test.go` by exact path | Slice 13's end-to-end broker test with the real provider calls `Broker.Token` without an HTTP request (controller ruling) | yes (2026-12-02) |
| 14 | 20 | Spec 274 (as approved): the person "acts as a member, as with every app token" | `elevated` applied unchanged: app and job tokens act as members, and a personal admin token keeps its admin roles, as under `/api/`; the controller edited spec 274 to say so | Parity with `RequireUser`, which test row 1177 requires (`User` answers the same behind both); `AgentRequest` refuses personal tokens, so nothing is exposed through the broker | yes (2026-12-02) |
| 14 | 20 | Spec test row 1177: a real `Authenticator` on a mount outside `/api/` | The test builds a second `Authenticator` with the gateway's checks (`outsideAuthenticator`) and compares it with `RequireUser` for 11 token kinds | `gateway.Server` does not expose its `Authenticator` | yes (2026-12-02) |
| 14 | 19 | Task 19 files: the fixture's `Agents` answers caps for a test agent app | Adds exported `apitest.CodingAgentTemplate()` and `Fixture.AppToken()`; `Agents` already used the real `apps.AgentTokens` | Test helpers to make an agent app and its token | yes (2026-12-02) |
| 15 | 21 | Interfaces: the apitest option `apitest.WithAgentTokens(minter)` | `apitest.Options.AgentTokens` (a field) plus `Fixture.AgentTokens` and `apitest.AgentTokensService` | `apitest.New` takes an `Options` struct and has no functional options; Slice 16 uses `apitest.Options{AgentTokens: m}` | yes (2026-12-02) |
| 15 | 21 | Spec 288 and test row 1190: `kept` counts rows the provider could not be asked about (Slice 11's row widened it to context end and delete failure) | A delete that removed nothing (the row was replaced after the read, or another replica deleted it first) is also counted kept | Controller ruling: such a row may still be in the table, and the runbook restarts while `kept` is not zero; the cost is at most one extra restart | yes (2026-12-02) |
| 15 | 21 | Spec row 1188: Start tested through `wiring.AgentTokenBroker` and `gatewayOptions.clusterParts` | The cluster key check is a method `agentTokensKey`, tested directly and, after the checkpoint fix, through `clusterParts` | A small seam for the key rule | yes (2026-12-02) |
| 15 | 21 | Spec DI tree: `run` starts `Purge` or `RunJanitor` inline | A function `startAgentTokens` with a test seam (`agentTokenRuns`); production values unchanged | Lets the start tests stand in short Purge options without a running gateway | yes (2026-12-02) |
| 15 | 21 | Spec call stack: `AgentTokenBroker` checks the client secret file and finds the minter | Also refuses a nil sessions key and a missing `auth.oidc`, each naming the setting | Same rule as Q12, earlier | yes (2026-12-02) |
| 15 | 21 | Task 21 Files list | Also new test files (`servercmd/agenttokens_test.go`, `gateway/agent_tokens_test.go`), `keys_cluster_test.go`, `wiring/auth_oidc_test.go`, comment-only edits in `store/offline_tokens.go`, and `purge.go`/`purge_test.go` for the Purge-by-gen decision | The tests the Start row needs, and the owner's Purge decision | yes (2026-12-02) |
| 16 | 22 | Spec 286: the admin routes answer 404 for an unknown person, and the call stacks look the person up first | With the switch off all five routes return before any lookup: an unknown name gets `{enabled: false}` or 204, never 404 | The same paragraph says that with the switch off the reads "read nothing else" and the deletes "do nothing"; a name lookup is a read | yes (2026-12-02) |
| 16 | 22 | Task 22 Files list | Also adds `apitest.Options.AgentTokenServices` to the shared fixture | The scope test needs a service with a higher minimum than the fixture's default | yes (2026-12-02) |
| 17 | 23 | Spec: the admin types the person's name | The admin form searches the people directory for the typed text (username, email or name; at least 3 characters) and calls the admin routes with the chosen person's identity name | The admin routes take the identity name (Slice 16), which admins do not know | yes (2026-12-02) |
| 18 | 24 | Validation: `cli-reference.sh` then `git diff --exit-code site/.../cli.md` shows no drift after commit | Only the `javo db restore` line of the regenerated page is kept; the script also rewrites about 50 lines of drift that predates this slice (commands and flags never picked up, an empty `javo local` section, a machine-dependent `--uid` default) | Regenerating the whole page is its own change | yes (2026-12-02) |
| 18 | 24 | Spec Q86: the error after a held strip says the restore is done and to delete `<target>.before-restore` | It says so only when the restore finished; when a later rename failed, the error names the file and says it may still hold tokens, without "done" or "delete" | After a failed final rename that file is the only copy of the original database; spec line 320 says the joined error reports that the restore did not finish | yes (2026-12-02) |
| 18 | 25 | Task 25 Files list | Also a store-level test for `CheckNoOfflineTokens`, and a shared `sqliteURI` helper used by `openPlain` | The check's own test, and the escaping fix the review found (a `#` or `?` in a file name opened a different file) | yes (2026-12-02) |
| 18 | 25 | Spec 312, 535-538: `CheckNoOfflineTokens` opens read-only as `checkSQLiteFile` does; a WAL file without `-shm` is refused with the open error | Opens `mode=ro&immutable=1` and reads the main file alone, so such a file is judged by its rows; spec updated | Those are the bytes the copier uploads; a plain read-only open read the `-wal` too and could create files beside the backup (task review, reproduced) | yes (2026-12-02) |
| 18 | 24 | Spec 318, 320, 542, 687, 1046: strip before the rename | Rename to `<target>.before-restore` first, then strip that file; spec updated | Owner decision 2026-12-02 | yes (2026-12-02) |
| 18 | 24 | Task 24 Files list | Also `internal/store/export_test.go` (`FailRestoreRename`) and a package-level `rename` seam in `backup.go` | Tests for the error paths that must never say "delete" | yes (2026-12-02) |
| 19 | 26 | Validation "dev realm": a stored row, and an exchanged token with the dev `aud`, `email`, `groups` | The realm half passed on the dev Keycloak (second request lists `offline_access`; exchange with `frames-audience` gives `aud: frames`, `email`, `groups`); the stored row is checked in Slice 25 Step 3c | `make dev-up` stopped at helm: host helm 3.18 lacks `--force-conflicts`, so no gateway ran | yes (2026-12-03) |
| 20 | 28 | Spec 186: `agentTokens.enabled` off is `bad("frames", "enabled needs agentTokens.enabled: ...")` | `bad("agentTokens.enabled", "required with frames.enabled: ...")`; the message names both settings | Names the setting to change | yes (2026-12-03) |
| 20 | 28 | Spec 186, Q51: refuse a `minTokenScope` above `read` | Refuses anything that is not exactly `read`; the same for every value `agentTokens` validation allows (`read` is the lowest), and an invalid value now gets two errors | Equivalent rule, written as the one allowed value | yes (2026-12-03) |
| 20 | 29 | Task 29 Files: `AgentRequest`'s caps rule in `authn.go` | The rule is in `agentaccess.go`, where `AgentRequest` lives | The function's file | yes (2026-12-03) |
| 20 | 29 | Step 5: update four contracts.md entries | Also the `RequireAgentToken` entry, and a written rule in it and in `AgentRequest`'s: a consumer checks its own cap (`ViaFramesToken`) before calling `AgentRequest` | Matches the spec's `requireFramesCap` call stack; keeps a Frames-only app away from any other service a later slice adds | yes (2026-12-03) |
| 21 | 31 | Spec 194: descriptions do not mention Frames' write tools | The tools' descriptions comply; the mirrored `source` property description names `update_frame` | Owner decision 2026-12-03: keep the exact mirror | yes (2026-12-03) |
| 21 | 31 | Call stack: `context.WithTimeout(frames.timeout)` around the Frames leg | The leg runs on a context of its own with the agent's cancellation re-attached, carrying none of the request's values | The agent's negotiated MCP protocol version leaked through the request context into the call to Frames (go-sdk v1.8.0 `streamable.go:2462`), which refused it | yes (2026-12-03) |
| 21 | 31 | Call stack: the client adds `Bearer <Frames token>` | The bearer is sent only to `frames.url`'s scheme and host and removed on any other request | Stricter: a redirect never carries the token elsewhere | yes (2026-12-03) |
| 21 | 31 | The result is capped at 1 MiB | The cap counts each HTTP response body from Frames, framing included | As `internal/mcp` measures its own cap | yes (2026-12-03) |
| 21 | 31 | Spec grounds nebari-frames at `ed03e07` | The integration script pins `ae0718e` (GitHub main) | `ed03e07` is on the unmerged `frame-templates` branch; `ae0718e` has both read tools and the audience setting | yes (2026-12-03) |
| 21 | 30 | Log events `frames.ready` and `frames.unreachable` with the status or error | Both also carry `url`; `frames.token_refused` carries `url`, `cause` and `error_description` | Operators need the address and Frames' reason; no token in any | yes (2026-12-03) |
| 22 | 32 | Files: `frames.go`, `frames_local.go`, `frames_test.go`, `server.go`, `apps_test.go`, `servercmd/gateway.go` | Also `internal/gateway/export_frames_test.go` (test-only export of `mountFrames`) and `internal/cli/servercmd/frames_test.go` | To test the propose scope, which the real gateway never issues for an app, and each broker error through a stub | |
| 22 | 32 | Same Files list | The shared fixture gains `apitest.Options.Frames` and `Options.InternalHost` | Test fixture fields, zero by default | |
| 22 | 32 | Spec: `run` starts `go frames.Probe(...)` inline | A function `probeFrames(ctx, platform)`, gated on `wiring.FramesOn` | Testable without a running gateway | |
| 22 | 32 | Spec row "Tool to scope": every scope through the real mount | `read` and `read-write` through the real fixture; `propose` through `mountFrames` with a test `Authenticator` and a stub broker | The real gateway does not issue a propose app token | |
| 22 | 32 | Docs updated: two contracts.md entries and one patterns.md heading | Also the consumer lines of the `AgentRequest`, `RequireAgentToken` and Frames tool-error entries, which still said "a later slice" | They now name the consumer that exists | |
| 23 | 34 | Files: new rows in `apitoken_test.go` and `agenthelper_test.go` | The new Pod build, Guide and reconciler tests are in a new `frames_guide_test.go`; `apitoken_test.go` untouched, `agenthelper_test.go` gains the `false` argument | Keeps the existing tests the Validation row requires unmodified | |
| 23 | 34 | Spec "Guide" row: a fake bundle store; a Secret with an old guide in either key is rewritten | Runs against envtest; only a missing second key is exercised | The reconciler's Secret handling runs against the API server in this package's tests | |
| 23 | 34 | Spec Data models: `var apiGuideFramesPart []byte` | `var framesGuide []byte` and a helper `apiGuideWithFrames()` | Naming | |
| 23 | 34 | Docs updated: three contracts.md entries | Also the consumer lines of two Slice 22 entries that said "a later slice" | They now name `agenthelper.routeOf` | |
