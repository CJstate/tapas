# Keycloak checks for the agent token broker

**Date:** 2026-12-01
**Plan:** `docs/superpowers/plans/2026-12-01-agent-tokens-and-frames.md`, Slice 1
**Spec:** `docs/superpowers/specs/2026-11-30-agent-token-broker-design.md` ("What Tapas asks of the identity provider", Design Risks)
**Cluster:** `int-hub-test` (EKS, us-east-1), Keycloak 26.8.1 (`quay.io/keycloak/keycloak:26.8.1`), realm `nebari`, issuer `https://keycloak.int-hub-dev.openteams.dev/realms/nebari`
**Tapas's client:** `javo-javo` (confidential, standard flow only, redirect `https://javo.int-hub-dev.openteams.dev/auth/oidc/callback`); Tapas's `auth.oidc.scopes` on this cluster is `[profile, email]`

Every command ran with `curl` and `jq`. The client secret was read into `$KC_SECRET` from the `javo/javo-oidc-client` Secret, and admin calls used a master-realm admin token in a shell variable. No secret or token appears below. Test users `agent-check-1` to `agent-check-3` (group `agent-check-group`) signed in through Keycloak's login form with PKCE (S256) and a cookie jar, so a second request with `prompt=none` reused the same Keycloak browser session, as a browser would.

## Realm state before the checks

| Setting | Value |
|---|---|
| `offline_access` on `javo-javo` | optional client scope (not default) |
| Default client scopes of `javo-javo` | `web-origins`, `acr`, `profile`, `roles`, `groups`, `basic`, `email` |
| Groups claim | `oidc-group-membership-mapper` on the client, claim `groups`, full path on (`/agent-check-group`) |
| Offline Session Idle | 2592000 s (30 days) |
| Offline Session Max | not enabled (`offlineSessionMaxLifespanEnabled: false`) |
| SSO Session Idle / Max | 1800 s / 36000 s |
| Access token lifespan | 300 s |
| Revoke Refresh Token | off (`revokeRefreshToken: false`, `refreshTokenMaxReuse: 0`) |
| Discovery | lists `urn:ietf:params:oauth:grant-type:token-exchange` and a `revocation_endpoint` |

## Realm changes made for the checks

Approved by the owner on 2026-12-01 before they were made.

1. `javo-javo`: attribute `standard.token.exchange.enabled` set to `true` (Keycloak 26 standard token exchange).
2. Client `frames`: confidential, every flow off. Used only as an audience id; Frames' `OIDC_MCP_AUDIENCE` becomes `frames` (Q53).
3. Client `frames-other-test`: the same, as the second audience for Journey 3's refusal check. It has no audience scope yet (Slice 25 adds one when it runs that check).
4. Client scope `frames-audience`: an `oidc-audience-mapper` with `included.client.audience: frames` (access token and introspection only), added to `javo-javo` as an **optional** client scope. Needed because of C3, below.
5. Group `agent-check-group` and users `agent-check-1`, `agent-check-2`, `agent-check-3` (emails `@example.invalid`), all in the group. Left in place for Slice 25.

## Results

| # | Check | Spec refs | Outcome |
|---|---|---|---|
| C1 | Offline token, then `grant_type=refresh_token` with it | Q32 | **Pass.** Code exchange 200 with `scope` listing `offline_access`; the refresh token's `typ` is `Offline`. Refresh 200. Keycloak hands back a different refresh token string on every refresh, also with "Revoke Refresh Token" off |
| C2 | `prompt=none` with `scope=openid offline_access` right after a sign-in | Q34 | **Pass.** The authorization endpoint redirected straight to the callback with a code, no screen and no `error`. Token response `scope`: `openid profile groups email offline_access`. The offline token carries the browser session's `sid` |
| C3 | Token exchange for audience `frames` | Q32, Q35, Q53, Q54, Q62 | **Pass, with a correction.** With only change 1 and 2, every exchange answered 400 `invalid_request` "Requested audience not available: frames", for `scope=openid email`, for no `scope`, and for a groups scope. After change 4, `scope=openid email frames-audience` answered 200 with `issued_token_type` access token and no refresh token; decoded: `aud` is the string `"frames"` and nothing else, `azp` `javo-javo`, `sub` the user, `email` present, `groups: ["/agent-check-group"]`, lifetime 300 s. `scope=openid email` and no `scope` still answered 400 after change 4: the exchange must name the optional scope that carries the audience mapper. Groups come from the client mapper with no groups scope requested |
| C4 | Two concurrent refreshes with one offline token, then each result and the old token refreshed again | Q36, Q69, Q89 | **Pass (nothing to protect against here).** Both concurrent refreshes 200; both new tokens and the old one refresh again (200). With "Revoke Refresh Token" off, this realm never refuses a reused offline token, so the lease (Q89) guards against a realm that turns it on, not against this one |
| C5 | Remove the user from a group after collection, refresh and exchange | Q78 | **Pass.** The token minted after the removal carries no `groups` claim at all; groups are read at refresh time, not frozen at collection |
| C6 | One browser session and two offline tokens; revoke one; refresh the other and the browser session's refresh token | Q90 | **One revocation ends more than the token sent.** Both offline tokens from one browser session carry that session's `sid`, and the admin API shows one offline session for the user and client. Revoking token A (200) made token A, token B and the browser session's own refresh token all answer 400 on refresh, left 0 offline sessions, and ended the user's Keycloak SSO session (a `prompt=none` request then answered `error=login_required`) |
| C7 | Disable a user holding an offline token and refresh; for another user, end their offline sessions for Tapas's client and refresh | Q91 | **Pass.** Disabled user: 400 `invalid_grant` "User disabled". After re-enabling, the same token refreshes again (200), so the broker's delete on `invalid_grant` is what makes disabling final for Tapas. Offline sessions ended (`DELETE /admin/realms/nebari/users/{id}/consents/javo-javo`, the console's revoke): 400 `invalid_grant` "Offline user session not found" |
| C8 | A normal sign-in's token response | Q92 | **Pass.** `scope` is `openid profile groups email`; no `offline_access`; refresh token `typ` `Refresh` |
| C9 | Revocation answers: a token already revoked, a token whose session was ended in the console, a wrong client secret, a live token revoked twice | Q102 | **Pass.** Already revoked: 200. Ended in the console: 200. Live, then again: 200, 200 (RFC 7009 behaviour). Wrong secret: 401, which Q102 treats as `ErrUnavailable` and retries. No answer here would keep a row for a token that is already dead |
| C10 | Realm offline settings; offline sessions per browser session | Q70, Q75 | Offline Session Idle 30 days, Offline Session Max **off**. Two offline tokens from one browser session make **one** offline session (same `sid`); a token from a second browser session makes a second offline session with its own `sid` |
| C11 | The exchanged access token is a JWT that verifies against the realm's keys | Design Risks (JWT) | **Pass.** RS256; its `kid` is in `jwks_uri`; the signature verifies (checked in Python with the JWK's modulus and exponent) |
| C12 | A sign-in, then the second `prompt=none` request with `scope=openid offline_access` in the same browser session (Slice 13's collection); then refresh the sign-in's refresh token | Slice 13 checkpoint C3 | **Pass (2026-12-02).** The sign-in's token response `scope` is `openid profile groups email` with a `Refresh` token; the second request redirected with a code and no screen, its response lists `offline_access` and its refresh token is `Offline`, both with the same `sid`. The sign-in's refresh token then refreshed (200) and its rotated successor refreshed again 35 s later (200); the offline token refreshed (200); a `prompt=none` sign-in afterwards still got a code. The second request does not restart the client session, so Tapas's session survives the collection. The test offline token was revoked afterwards |

Not checked here: Frames accepting the `frames` audience (Q33, Q53). Frames is not deployed on this cluster yet; Slice 25 calls Frames' `/mcp` with an exchanged token once it is.

## What the results change

1. **C6 decides Q90's branch: one revocation ends more than the token sent.** The race paths (Q48, Q103: `Rotate` answers `ErrNotFound`, or a re-read finds no row) send nothing to `RevokeOffline` and add no waiting row; the agent still gets `ErrSignInAgain` (Slice 9). The revocations a person, an admin, a removal, the janitor and `Purge` ask for are kept (Q90), and `Keep`'s revocation for a person blocked mid-sign-in is kept (Q98).
2. **"Turn off for this session" also signs the person out.** Revoking the person's stored offline token ends the Keycloak browser session it was collected in, including the refresh token of Tapas's UI session from that same Keycloak session. The person's Tapas browser session then fails its next refresh and they sign in again, which (with automatic sign-in) collects a new offline token unless an admin has blocked them. The admin docs and the Settings text say so (Slice 19, Slice 17).
3. **The exchange must request the service's audience scope.** On Keycloak 26 a token exchange names the audience and also the optional client scope whose audience mapper makes that audience available. `agentTokens.services[].scope` stays the place for it (Q54) and its default stays `openid email`, but each service entry has to add its audience scope: Frames' entry is `scope: openid email frames-audience`. The admin docs give the client scope and mapper as a setup step, and the `values.yaml` example shows Frames' entry with it. The scope is optional on `javo-javo`, so Tapas's own sign-in tokens never carry `aud: frames`.
4. **Groups arrive as full paths** (`/agent-check-group`). Frames compares group strings as they arrive (`nebari-frames/backend/internal/auth/validator.go:62-70`), so Frames' grants on a cluster with this mapper name full paths. The Frames admin docs say so (Slice 25).
5. **Realm values for the admin docs:** this realm runs with Offline Session Idle 30 days and no Offline Session Max. The admin docs require an Offline Session Max (Q75) and recommend an Offline Session Idle of 7 days (Q70); turning the switch on in this realm needs both set.
6. **A replaced token adds no session (Q70).** Re-collecting from the same browser session reuses that offline session; only a new browser session makes another, which ends at the realm's offline idle.
