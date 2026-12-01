# Review: Agent token broker: design

## Verdict
I would not build this as written. The biggest reason is that `authn.AgentRequest` gives the person's Keycloak identity to every app and job token, including apps shared with other people. The codebase already has a rule that a workload token must not reach its owner's secrets "because anyone the app is shared with can make it act" (`internal/gateway/authn/authn.go:822-831`). The spec never mentions that rule, and a minted Frames token is worth more than any secret the rule protects today. Two more problems should be fixed before building. An admin's revocation is undone without anyone acting, because the login page redirects to Keycloak and signs the person in automatically. And the per-service cache is keyed by a revision that changes every time a token is minted, so it rarely hits. The storage, sealing, provider seam and sign-in binding are sound and need no change.

## Findings

### F1: `AgentRequest` gives the owner's identity to shared apps, non-agent apps and plain jobs
**Severity:** critical
**Block:** yes
**Where:** Program Design, `authn.AgentRequest` (spec lines 184, 370); `internal/gateway/authn/authn.go:822-831` (`NoAppTokens`); `internal/gateway/apps/apiaccess.go:130-141` (`AgentTokens`); `internal/auth/token/token.go:150-153`
**How it fails:** Alice sets the Sharing tab of her pi app to "signed in". `apps.AgentTokens` then returns zero `AgentCaps`, because caps apply only while `app.Sharing.Access == model.AccessPrivate`. `AgentRequest` as specified does not check caps or sharing. It accepts any token with `App != nil || Job != ""`. Bob opens Alice's shared app and asks the agent to list Frames. The app calls the consumer route with its own token, and `AgentRequest` builds `{Person: "alice", Agent: {app, ...}}`. The broker then mints a Frames token in Alice's name, and Bob reads Alice's Frames. The same path is open to a public Streamlit or static-site app whose code calls the helper. It is also open to any scheduled job: the Non-goals say agentic jobs "do not exist yet", but every job token is accepted today. This is the case the existing rule describes ("That token lives in the app, where anyone the app is shared with can make it act... so it must not reach its owner's secrets"). It is also the anti-goal "a caller getting a token for a person other than the one its agent works for", with a different human doing the asking.
**Smallest fix:** Gate `AgentRequest` on the same policy as `NoAppTokens`, using the caps already in the request context. Accept an app token only when `authn.Agents` gave it coding-agent caps (that already implies a private app and a template the owner may use). Then either require `Trusted`, or add a template capability such as `agentIdentity` that the owner turns on, with the `AgentCaps` check re-read on every request as it is today. Refuse job tokens with `ErrNoAgent` until agentic jobs exist. Add rows to the Journey 11 test: a shared app, a non-agent app and a job token each get `ErrNoAgent`.
**Basis:** observed (read `authn.go:451-477`, `:815-843`, `apiaccess.go:124-141`, `token.go:144-153`; the spec's `AgentRequest` reads only `User(ctx).ID` and `APIToken(ctx)`).

### F2: An admin's revocation is undone automatically at the person's next page load
**Severity:** major
**Block:** yes
**Where:** Approved design, Revocation; Q17, Q40; `ui/src/features/auth/Login.tsx:49-57`
**How it fails:** Tapas usually has one OIDC provider and no password form. In that setup the login page calls `window.location.assign(startHref(...))` as soon as it loads, and Keycloak's SSO session signs the person in without a click. Suppose an admin suspects Carol's agent is misbehaving and uses "Revoke agent access" on her. Later Carol's Tapas session ends, she opens any Tapas tab, and the page signs her in again on its own. `startOffline` collects a new offline token, and `Keep` stores it under a new `rev`. Her agents get tokens again, and neither Carol nor the admin chose that. Self-revoke ("Turn off for this session") has the same problem, but the owner accepted it in Q17. The admin case was not decided separately. As written it breaks the anti-goal "A revoked person's agents still getting tokens": the only lasting admin controls left are removing the person or turning the switch off, which purges everyone (Q41).
**Smallest fix:** An admin revoke should leave a lasting block, for example a `blocked_by`/`blocked_at` row or column in `person_offline_tokens`. `Keep` refuses while the block is set, and an admin clears it from the same Agents card. Self-revoke can stay "until next sign-in" as the owner chose. The admin docs should say that "next sign-in" can be automatic.
**Basis:** observed (read `Login.tsx:49-57`; the spec's revoke paths delete the row only, and `Keep` upserts on every sign-in per Q3).

### F3: The cache is keyed by a revision that changes on every mint, so it rarely hits
**Severity:** major
**Block:** no
**Where:** Invariants, Revision and Cache (spec lines 285, 288); call stack "an agent asks for a service token" (`Minted.Offline differs → vault.rotate`)
**How it fails:** Keycloak returns a new refresh token string on every `refresh_token` grant, including for offline tokens. So every `Mint` ends in `Rotate`, which writes a new `rev`. A cache entry is valid only while the row's `rev` matches. Scenario 1: two gateway replicas behind round-robin. Replica A mints for (alice, frames) and rotates to r2. Replica B's entry, cached under r1, is now stale, so B mints and rotates to r3, which makes A's entry stale. Almost every call costs a refresh, an exchange and a database write. Scenario 2: one replica and two listed services. Minting for service 2 rotates the row and invalidates service 1's entry. "Cached until shortly before expiry" holds only for one replica and one service. Each extra refresh also widens the window for the cross-replica refresh race in Design Risks (Q36).
**Smallest fix:** Split the two meanings of `rev`. Keep `rev` for compare-and-swap on rotation. Add a `gen` that changes only on `Put` and delete/re-collect, and key the cache on `gen`. Revocation and re-collection still invalidate the cache, while rotation does not.
**Basis:** inferred (the check that would falsify it: with `curl`, refresh one offline token twice against the test realm and compare the `refresh_token` values. If Keycloak returns the same string, `Rotate` is skipped and this finding does not hold).

### F4: A mint that overlaps a revoke can still hand out a token, and can leave a live rotated offline token
**Severity:** minor
**Block:** no
**Where:** call stack "an agent asks for a service token" (Rotate handling); "the person turns it off in Settings"
**How it fails:** The broker reads the row (rev r1) and calls `Mint`. Meanwhile `Revoke` reads offline token T1, deletes the row, audits the delete and revokes T1 at Keycloak. `Mint` returns with a rotated T2. `Rotate(person, r1, T2)` answers `ErrNotFound`, but the spec covers only `ErrConflict`, so `Token` goes on to return the minted service token. An agent gets a token after the person was told access is off. If Keycloak revokes per refresh token rather than per user and client, T2 is also still live at Keycloak with no row in Tapas.
**Smallest fix:** State that `ErrNotFound` from `Rotate` means revoked: return `ErrSignInAgain`, cache nothing, and call `RevokeOffline(T2)` as best effort.
**Basis:** inferred (the check that would falsify it: a broker test with a fake minter that blocks until `Revoke` has committed, then asserts that `Token` returns `ErrSignInAgain`).

### F5: Each sign-in leaves the previous offline session live at Keycloak, and its sealed copy sits in backups
**Severity:** minor
**Block:** no
**Where:** Q3 (replace on every sign-in); `Keep` / `store.OfflineTokens.Put`
**How it fails:** Because of the auto sign-in in F2, a person may get a new Keycloak SSO session, and so a new offline session, every day. `Put` overwrites the row and does not end the old token at Keycloak. Each replaced token stays usable until the offline idle limit (30 days by default). Its sealed value is in every database backup taken while it was current. Q28 accepts that a restore undoes a delete-only revoke. This goes further: when the person revokes, only the current token is ended, so a restore after a revoke can bring back older rows that are still live.
**Smallest fix:** In `Keep`, call `RevokeOffline` on the replaced token as best effort, but only after checking whether Keycloak's revocation of an offline token ends every offline session for that user and client. If it does, revoking the old token would also kill the new one, and the fix becomes a statement in the admin docs plus a recommended offline idle value.
**Basis:** inferred (the check that would falsify it: sign in twice from two browsers on the test realm with the switch on, then count the person's offline sessions for Tapas's client in the admin console. One session means this finding does not hold).

### F6: "Implemented once, by `authn.mounter`" is false: two test doubles stop compiling
**Severity:** minor
**Block:** no
**Where:** Component contracts, `authprovider.Mounter` gains `KeepOfflineToken`; `internal/features/authoidc/oidc_test.go:28-49`, `internal/features/authlocal/local_test.go:55`
**How it fails:** Both `fakeHost` types implement `authprovider.Mounter` method by method, without embedding the interface. Adding a method to the interface breaks the build of both test packages. The Verified-by grep misses them because it matches only receivers named `m`. The authoidc double must also record `KeepOfflineToken` calls for the `offline_test.go` cases, so this is planned work rather than a free compatible change.
**Smallest fix:** List both doubles as implementers in the contract row, and add the method to both in the slice that changes the interface.
**Basis:** observed (`grep -rn ') Complete(' --include='*.go' internal` returns three implementers).

### F7: A Keycloak setup that always refuses the exchange produces no operator signal and a refresh on every call
**Severity:** minor
**Block:** no
**Where:** `Broker.Token` errors; call stack line "ErrUnavailable or any other error → ErrUnavailable"; Q23
**How it fails:** Q23 accepts that Keycloak-side faults "show on first use", but only `agent_token.audience_mismatch` has a log line. Suppose the realm does not allow token exchange for Tapas's client. Every agent call then refreshes the offline token (a database write, per F3), gets refused at the exchange, and returns `ErrUnavailable`. The agent reports an outage, the operator has no event to search for, and there is no backoff.
**Smallest fix:** Add `slog.Error agent_token.mint_failed` with a reason code (`exchange_refused`, `unverifiable`, `unavailable`) and no body. This is the "show on first use" signal Q23 relies on.
**Basis:** observed (spec call stack and `Broker.Token` paragraph name no log for these paths).

### F8: The change ships a switch with no consumer, so its own Journeys 1 and 2 cannot be evidenced
**Severity:** minor
**Block:** no
**Where:** Consumers header; Design Risks row "`Broker.Token` and `authn.AgentRequest` fit their first consumer"
**How it fails:** An admin turns the switch on after this change merges, which Q39 allows once Frames is listed. Every sign-in now creates a Keycloak offline session that nothing in Tapas can use, because no route calls `Broker.Token`. Under the Journeys gate, the plan also cannot claim completion, because Journeys 1 and 2 need the Frames route.
**Smallest fix:** Either plan the two specs as one stacked set of slices, with the switch documented as unusable until the Frames slice merges, or move Journeys 1 and 2 to the Frames spec and say so here.
**Basis:** observed (spec lines 7, 160, 631).

## What holds up
- **Binding the token to the ID token's subject rather than the browser session.** The session cookie really is `SameSite=Strict` (`authn.go:550`) and the flow cookie is `Lax` (`oidc.go:346`), so the analysis is right. `People.BySubject` exists with the signature the spec assumes (`internal/store/people.go:415-426`). The process-executor `onePerson` wrapper embeds `*store.People`, so it gets `BySubject` too.
- **Sealing reuses the sessions-table scheme with a distinct context string,** so a sealed session token cannot be opened as an offline token. Binding to person and column stops a copy to another row from opening. The start-time refusal without a persistent key closes the "new key every start" case.
- **`OfflineMinter` as a separate optional interface found by type assertion** leaves all eight `Provider` doubles unchanged, keeps `agenttoken` free of feature imports, and lets `Purge` revoke while the switch is off.
- **The broker's `aud` check fails closed, and the service list is checked before anything is read.** Together they give the "only listed services, only one audience" anti-goals a check inside Tapas that does not depend on how the realm is configured.
