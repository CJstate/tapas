# Review: Agent token broker: design (focus: waiting revocations and the refresh lease, Q87, Q89, Q94-Q99)

## Verdict
I would build the waiting-revocation table and the lease once three store and provider contracts are tightened. They are small changes, but as written they would ship real holes. The single biggest reason: `Put`'s block check, `Block` and `MarkRevoking` are specified as read-then-write steps "in one transaction". Tapas's Postgres transactions run at the default READ COMMITTED (`internal/store/open.go:169` calls `BeginTx(ctx, nil)`, and `internal/store/open_postgres.go:12-21` sets no isolation level), so a transaction does not make those steps safe against each other. A block can be overtaken by a sign-in and leave a live token for a blocked person. A mark can file the wrong token for revocation and delete the live one without recording it. SQLite serialises every write transaction (`_txlock=immediate`, `open.go:144`), so every test in the spec's table would pass there and none would catch either problem. One finding blocks: F1.

## Findings

### F1: The `Put` block check does not stop a sign-in that overlaps an admin's revoke on Postgres
**Severity:** major
**Block:** yes
**Where:** Data models and types, Invariants, "Block (Q46)"; `store.OfflineTokens.Put` and `Block` signatures; the sign-in call stack (`vault.put`)
**How it fails:** This is Postgres at READ COMMITTED, with one gateway replica or several. Person P's second callback runs `Put`. `Put` reads `person_agent_blocks` and finds no row, because the admin's `Block` transaction has not committed yet. `Block` then inserts the block, moves P's old token row and commits. `Put` upserts the new row: the old one is gone, so nothing conflicts. Then `Put` commits. P is now blocked and has a live, usable token. `Token` serves it, because the broker never reads the block on the mint path, and P's agents keep minting until the token passes `MaxAge`. This breaks the anti-goal "A revoked person's agents still getting tokens" and the invariant's own words, "a sign-in that overlaps the admin's revoke cannot leave a token behind". The window is short, but it is exactly the window the invariant exists to close: the gap between `Wanted` and `Put`, which spans the `prompt=none` round trip.
**Smallest fix:** Make the two transactions conflict on something they both touch. Either (a) `Put` writes first and checks after: upsert, then `SELECT` the block, then roll back with `ErrBlocked` if a block is there. Under READ COMMITTED, the later statement sees a block that committed before it, and `Block`'s `DELETE` waits on `Put`'s row lock. Or (b) both transactions take `pg_advisory_xact_lock(hashtext(person))` first, which is a no-op on SQLite. Add a Postgres-only store test that runs `Put` and `Block` concurrently in many rounds and asserts that no round ends with both a block and a live row.
**Basis:** observed (I read `open.go:144`, `:169` and `open_postgres.go:12-21`: no isolation is set, so Postgres uses its default READ COMMITTED; `grep 'FOR UPDATE\|pg_advisory_xact_lock\|LevelSerializable' internal/store` finds nothing, so no existing idiom covers this) | inferred for the interleaving (falsify with the concurrent Postgres test above)

### F2: `MarkRevoking` and `Block` move the token they read but delete whatever is there when they delete
**Severity:** major
**Block:** no
**Where:** Revocation that waits for Keycloak ("inserts a row ... with the token row's `gen`, ... `sealed` value unchanged ..., deletes the person's row"); `MarkRevoking` and `Block` signatures; the test row "made to fail part-way"
**How it fails:** Here are three interleavings on Postgres at READ COMMITTED.
(1) `MarkRevoking` reads row {gen G, T1}. A broker's `Rotate` commits T2 under the same G. `MarkRevoking` inserts (G, T1) into `person_offline_revocations`, and its `DELETE ... WHERE person` deletes the T2 row. Then the request sends T1 to `RevokeOffline`. T2 is deleted from Tapas without being revoked or recorded. Meanwhile the broker's `Rotate` has already succeeded, so it hands out and caches a token for a person who was just revoked.
(2) The same thing happens with a `Put` in place of the `Rotate`. The newly collected token T_new, possibly in a different offline session, is the one deleted. The person's explicit revoke ends the replaced token and leaves the live one at Keycloak, with an audit row that says "revoked".
(3) A person's own revoke and an admin's `Block` run at the same moment. Both read G and both insert G into `person_offline_revocations`. The second insert fails on the primary key, so its transaction rolls back and the route answers 500. When the loser is `Block`, the block is not set either.
How much (1) and (2) cost depends on Q90's still-open check. In the branch the spec calls "the design stands" (one revocation ends only the token sent), the deleted token stays live at Keycloak with no copy anywhere.
**Smallest fix:** Move what is deleted, in one statement. `DELETE FROM person_offline_tokens WHERE person=$1 RETURNING gen, person, sealed`, then insert those returned values. The repo already uses `DELETE ... RETURNING` (`internal/store/queries/sessions.sql:19`). A concurrent `Rotate`, `Put` or second mark then either commits before the delete, and its value is what gets moved, or finds no row. Specify this in the `MarkRevoking` comment, and add a Postgres concurrency row to the test table next to F1's.
**Basis:** observed (I read the spec's description of the move order, and `open.go:169`: BeginTx with default options) | inferred for Keycloak's side (falsify with Q90's check: revoke T1 after a refresh rotated it to T2, then refresh with T2)

### F3: "Refused" versus "unavailable" for `RevokeOffline` is not defined, and the reading the spec invites deletes waiting rows during the outages Q87 exists for
**Severity:** major
**Block:** no
**Where:** `authprovider.OfflineMinter` contract ("`ErrUnavailable` when discovery has not succeeded or the provider did not answer"; `RevokeOffline` "returns an error when ... it refuses"); Revocation that waits for Keycloak; `RunJanitor` ("Any other error ... the row is deleted all the same, because asking again would get the same answer")
**How it fails:**
(a) Keycloak is restarting behind its ingress and answers 502 or 503. The provider did answer, so by the contract's wording this is not `ErrUnavailable`. The person's revoke deletes its waiting row, the janitor deletes every waiting row and every expired row, and each offline session stays live until the realm's offline limits end it. That is the exact loss Q87 was written to stop.
(b) Tapas's client secret rotates in Keycloak before the gateway's secret file does. Every `RevokeOffline` call gets `401 invalid_client`, counts as a refusal, and the row is deleted. The spec's reason for deleting ("asking again would get the same answer") holds only until the operator fixes the secret. Under RFC 7009, a token that is already invalid gets a 200, so the only error answers Keycloak can give are about the client or the server, never about one particular token. None of them is final for that row.
Note that the existing `Revalidate` treats every failure except `invalid_grant` as an outage (`internal/features/authoidc/oidc.go:506-511`). The new contract leans the other way.
**Smallest fix:** In the `RevokeOffline` contract, specify that only a 2xx answer, or a discovery document with no `revocation_endpoint`, is final. Transport errors, 5xx, 429 and every 4xx return `ErrUnavailable`. Make the janitor's `slog.Warn` carry the HTTP status, so a stuck `invalid_client` is visible to the operator. Add a test row for a 503 and for a 401, each of which keeps the waiting row.
**Basis:** observed (I read the spec's contract text and `oidc.go:500-511`) | inferred for which statuses Keycloak returns (falsify: in the check-only slice, run `curl` against the revocation endpoint with a wrong client secret, and with Keycloak stopped behind the ingress)

### F4: The Q48 path sends the rotated token to Keycloak once and stores it nowhere, which is the hole Q87 closed for revokes
**Severity:** major
**Block:** no
**Where:** Call stacks, "an agent asks for a service token", `Rotate` → `ErrNotFound` → `Minter.RevokeOffline(Minted.Offline)` "best effort"; One revocation, several tokens
**How it fails:** A revoke lands while a mint is in progress. Keycloak has rotated T1 to T2. The revoke moved T1 to `person_offline_revocations`, so it is retried until it succeeds. The broker's `Rotate` answers `ErrNotFound`, and it sends T2 to `RevokeOffline`. Keycloak is unreachable at that moment (likely, since the same outage is often why the revoke's own call failed), so the answer is `ErrUnavailable`. Nothing keeps T2. In the branch where one revocation ends only the token sent, T2 stays a live offline session with no copy in Tapas and no retry. Security review 2's F1 rejected exactly this for revokes.
**Smallest fix:** On `ErrNotFound` from `Rotate`, insert T2 sealed under the person's `ad` into `person_offline_revocations`, keyed by a fresh id, and let the janitor and `Purge` end it, instead of making the one-shot call. In the branch where Q90 finds that one revocation ends more than one token, insert nothing, as the spec already says.
**Basis:** observed (I read the call stack; nothing on this path writes the waiting table) | inferred that T1's revocation does not end T2 (Q90's check falsifies it)

### F5: The lease does not deliver "a realm that ends a refresh token used twice never sees one spent twice"
**Severity:** minor
**Block:** no
**Where:** Refresh lease (Q89), first sentence; What Tapas asks of the identity provider, item (7); Design Risks, the rotation-scheme row
**How it fails:** Keycloak processes the refresh and rotates T1 to T2, but the broker never stores T2. This happens in three ways: the response is lost, the 25-second `MintDeadline` fires after Keycloak committed the refresh, or `Rotate`'s database write fails. The broker calls `Release`, or the lease simply passes, and the next mint spends T1 again. If "Revoke Refresh Token" is on, Keycloak answers `invalid_grant`, the broker's `DeleteRev` deletes the row, and the person's agents answer "sign in again". Q89 removed the admin-docs requirement to turn that setting off on the strength of this sentence, so a realm with reuse revocation on now gets no warning at all.
**Smallest fix:** Weaken the claim to "two replicas never refresh one token at the same moment". In the admin docs, say that with reuse revocation on, a lost refresh response costs the person a sign-in. The design itself can stay.
**Basis:** inferred (falsify: in the check-only slice, with reuse revocation on, refresh T1, discard the answer, refresh T1 again, then refresh the returned T2)

### F6: The lease is judged by each replica's own clock when the database's clock is available
**Severity:** minor
**Block:** no
**Where:** Refresh lease ("The times are each replica's own clock"); the `Lease(ctx, person, rev, now, until)` signature; Design Risks, the rotation-scheme row
**How it fails:** Replica B's clock runs 6 seconds behind and B takes the lease (`until = B_now + 30s`). Replica A sees the lease pass 24 seconds later in real time, while B's `Mint` may still be within its 25-second deadline. A takes the lease and spends the same token. The spec puts this down to a clock margin and a manual `date` check. The lease only matters with several replicas, and several replicas only run on Postgres (`deploy/helm/javo/values.yaml:26-30`), where the database can be the single clock.
**Smallest fix:** Compute both `now` and `until` in the conditional `UPDATE` with the database's clock: `statement_timestamp()` on Postgres, `unixepoch('subsec')` on SQLite. Drop the `now` and `until` parameters, and drop the risk row's manual clock check.
**Basis:** observed (I read the spec text; `values.yaml:26-30` says SQLite runs one replica) | inferred for the skew window (falsify with the two-broker test using two `Now` functions 6 s apart)

### F7: Waiting revocations get no sweep for the first hour after each gateway start
**Severity:** minor
**Block:** no
**Where:** `agenttoken.Broker.RunJanitor` ("as the janitors of sessions and API tokens do"); Design Risks, the "A revoke that waits for Keycloak still reaches Keycloak" row ("up to an hour after Keycloak is back")
**How it fails:** The pattern the spec copies uses `time.NewTicker(every)` and sweeps first only when the first tick fires (`internal/auth/session/store.go:418-430`). Suppose an install rolls its gateway pods more often than once an hour, for example during a day of deploys, or because a crash-looping pod restarts. Then no replica's janitor ever reaches its first sweep, and waiting revocations and expired rows stay live at Keycloak until the deploys stop. The spec's bound of "up to an hour" assumes a replica that has been up for an hour.
**Smallest fix:** Sweep once soon after start (after a short delay so discovery can finish), then every `JanitorEvery`. Add a `RunJanitor` test that asserts a sweep happens before the first full interval.
**Basis:** observed (I read `internal/auth/session/store.go:418-430`)

### F8: A restore drops admin blocks set after the backup, so a blocked person's agents come back at their next automatic sign-in
**Severity:** minor
**Block:** no
**Where:** Database backups ("a revoked person's token does not come back (Q28)"); Tables ("The block outlasts `javo user remove` and the switch-off clean-up"); admin docs in Program layout
**How it fails:** A nightly backup is taken. The next morning an admin blocks P during an incident. Later the database is restored from that backup. `person_agent_blocks` comes back without P's block, and the audit rows that recorded it are gone too. P's browser signs in again with no click (`ui/src/features/auth/Login.tsx:49-57`), `Wanted` answers true, a token is collected, and P's agents act again. The spec's statement covers tokens only. The block, which Q46 made the lasting form of an admin's revoke, does not survive a restore, and nothing tells the admin.
**Smallest fix:** In `backups.mdx` and `agent-tokens.md`, say that a restore undoes admin blocks made after the backup and that each one is to be set again. No code change is needed.
**Basis:** observed (I read the spec: `person_agent_blocks` is kept in backups and restores, and it is restored like any other table)

## What holds up
- **Waiting revocations in their own table, keyed by `gen`.** The live table only ever holds a usable token, so `Get`, `Rotate`, `Lease`, `Expired` and `Status` need no state filter, and a `Put` cannot cancel a revocation someone asked for. `gen` is a UUID v7 from `newID` (`internal/store/write.go:15`) that changes on every collection, so it is a sound primary key once F2's single-statement move is in place.
- **Binding the sealed value to the person, not the table.** `javo user remove` has no key and no provider: it opens only the store (`internal/cli/usercmd/remove.go:151-220`). Moving the value unchanged is what lets the CLI hand the revocation to a gateway without becoming a key holder.
- **A lease that is a column and leaves `rev` and `gen` alone.** Taking and clearing it leaves the cache and other replicas' compare-and-swap undisturbed. Because `Put` overwrites the row and its lease, a fresh collection is never blocked by a stale lease.
- **The backup rule extended to both tables by name.** `stripOfflineTokens`, `CheckNoOfflineTokens` and both `--exclude-table-data` flags list the two tables explicitly rather than by pattern, and I confirmed that `person_offline_revocations` is a free name (the spec's `Verified by` grep prints nothing).
