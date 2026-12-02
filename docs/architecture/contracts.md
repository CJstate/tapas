# Architecture contracts

What each promoted component contract promises today, in the code as it is now. Each entry names its owner, its consumers and the command that finds them, and what it promises. A change to a contract updates its entry in the same PR. Where a spec plans a change, the entry says so in a `Planned change` line until the slice that makes it lands.

### `token.Scope` gains `AtLeast`
**Owner:** `internal/auth/token` · **Consumers:** none yet; the agent token broker will compare a token's scope with a service's `minTokenScope` (verified: `grep -rn '\.AtLeast(' --include='*.go' internal`)
**Promises:** `Scope` is `read`, `propose`, `read-write` or `admin`; `Valid()`, `Allows(method, path)` and `Elevated()` exist. `AtLeast(min)` reports whether the scope is `min` or above in the order read, propose, read-write, admin, and is false when either side is not one of the four.
**Since:** 2026-12-01 (spec: docs/superpowers/specs/2026-11-30-agent-token-broker-design.md)

### `authprovider.Mounter` gains `WantsOfflineToken` and `KeepOfflineToken`
**Owner:** `internal/ext/authprovider` · **Consumers:** `authlocal.Provider`, `authoidc.Provider`, `apitest.RedirectProvider` call it; implemented by `authn.mounter` and by two test doubles, `fakeHost` in `internal/features/authoidc/oidc_test.go` and in `internal/features/authlocal/local_test.go` (verified: `grep -rn 'func (.*) LimitLogin(' --include='*.go' internal` for implementers, `grep -rn 'authprovider\.Mounter' --include='*.go' internal` for callers)
**Promises:** The host's side of a provider's `Mount`: `API()` (huma API for JSON routes), `Handle(pattern, h)` (browser routes), `LimitLogin(ctx, username)` (counts a sign-in attempt, returns a 429 error or a `done(right bool)` func), `Reject(status, code)`, `Complete(ctx, claims, session)` (finds or creates the Identity, ends the browser's old session, returns the cookie) and `Now()`. It has no method about offline tokens.
**Planned change:** The interface gains `WantsOfflineToken` and `KeepOfflineToken`, and all three implementers gain both, lands in a later slice.
**Since:** 2026-11-30 (spec: docs/superpowers/specs/2026-11-30-agent-token-broker-design.md)

### `authprovider.Provider`
**Owner:** `internal/ext/authprovider` · **Consumers:** 2 features (`authlocal`, `authoidc`) and 8 test doubles implement it (verified: `grep -rn 'Mount(.*authprovider\.Mounter)' --include='*.go' internal`)
**Promises:** One way of signing in: `ID()`, `Option()` (what the login page shows), `Mount(m Mounter)` and `Revalidate(ctx, session)`, which returns the current claims and the session to store, or `ErrRevoked` (the session ends) or `ErrUnavailable` (the session stays through the outage grace period). Optional abilities are separate interfaces found by type assertion (today `LogoutRedirector`).
**Errors:** `authprovider.ErrRevoked`, `authprovider.ErrUnavailable`.
**Since:** 2026-11-30 (spec: docs/superpowers/specs/2026-11-30-agent-token-broker-design.md)

### `authn.People` gains `BySubject`
**Owner:** `internal/gateway/authn` · **Consumers:** `gateway.Config`, `admin.API`, `apps` (2 uses), `servercmd`, `wiring.Host.People`, `apitest` (verified: `grep -rn 'authn\.People' --include='*.go' internal`)
**Promises:** The people the gateway looks up: `Ensure(ctx, claims)`, `ByName(ctx, name)`, `Search(ctx, prefix, limit)` and the embedded `Reconfirmer`. Every implementer is `*store.People` or embeds it. `store.People.BySubject(ctx, issuer, subject)` exists (`internal/store/people.go:417`) but is not part of the interface.
**Planned change:** The interface gains `BySubject`, which every implementer already has, lands in a later slice.
**Since:** 2026-11-30 (spec: docs/superpowers/specs/2026-11-30-agent-token-broker-design.md)

### `authn.AgentCaps` in the request context (`Authenticator.Agents`)
**Owner:** `internal/gateway/authn`, filled by `apps.AgentTokens` · **Consumers:** `authn.Trusted`, `authn.ViaAgentToken`, `authn.ViaAgentModelToken` (verified: `grep -rn 'agentKey{}' --include='*.go' internal`)
**Promises:** `AgentCaps` is `struct{ Deploy, Model, Trusted bool }`: what a coding agent's app token may do besides what every workload token may. `RequireUser` (`authn.go:231`) is the one place that puts it in the context, when the token has an app and `Authenticator.Agents` is set, narrowed by `capsOf` (only a read-write token stays `Trusted`). It is read on every request; `apps.AgentTokens` fills it from the template's `agentDeploy` and `agentModel` while the app is private. Code outside `authn` asks through the accessors, never the struct.
**Planned change:** `authn.AgentRequest` becomes a reader of it, and `RequireAgentToken` a second place that puts it in the context, lands in a later slice.
**Since:** 2026-11-30 (spec: docs/superpowers/specs/2026-11-30-agent-token-broker-design.md)

### Platform config `auth.oidc.scopes`, and the sign-in callback's answer to a token response listing `offline_access`
**Owner:** `internal/config`, `internal/features/authoidc` · **Consumers:** installs whose config sets `auth.oidc.scopes`; none sets it in this repo, its chart or its dev stack; the docs mention it only in the upgrade note (`site/src/content/docs/admin/sign-in.mdx`) (verified: `grep -rn -i 'offline_access' --exclude-dir=node_modules --exclude-dir=.git --exclude-dir=superpowers deploy site/src internal --include='*.yaml' --include='*.json' --include='*.md' --include='*.mdx'`, whose only hits are that note)
**Promises:** `auth.oidc.scopes` is an optional list (`config.OIDC.Scopes`). With none, sign-in asks for `profile` and `email`; `openid` is added when missing (`authoidc.Provider.oauth`). Any listed scope, `offline_access` included, is passed on, and the old form still loads and signs in, but warns: at load, `config.deprecated_scope` with `key=auth.oidc.scopes` when any list item, or any space-separated word within an item, equals `offline_access`; in the callback, `auth.offline_access_in_sign_in` when the token response's `scope` lists it (`authoidc.scopeLists`). Neither warning carries a token or a response body.
**Planned change:** `offline_access` in `auth.oidc.scopes` is refused at config load, and the callback without `k` (a normal sign-in) refuses a token response that lists it, lands in a later slice (breaking; the compatibility warning is in place now). Migration step: the upgrade note in `site/src/content/docs/admin/sign-in.mdx` ("Upgrading: take `offline_access` out of sign-in").
**Since:** 2026-11-30 (spec: docs/superpowers/specs/2026-11-30-agent-token-broker-design.md)

### `authn.sessionOnlyRoutes` gains the agent-access paths
**Owner:** `internal/gateway/authn` · **Consumers:** `Authenticator.tokenPrincipal`, `internal/gateway/parity_test.go` (verified: `grep -rn -e 'SessionOnlyRefusal' -e 'sessionOnlyRoutes' --include='*.go' internal`)
**Promises:** `sessionOnlyRoutes` is the list of routes only a signed-in browser session may use, each with the refusal an API token gets there: token routes, plan decisions, trust changes, folder changes and device decisions. `SessionOnlyRefusal(path)` answers from it, and the parity test fails when an operation needs a session but is not on the list.
**Planned change:** The list gains the agent-access paths (the parity test reads the list, so it passes unmodified), lands in a later slice.
**Since:** 2026-11-30 (spec: docs/superpowers/specs/2026-11-30-agent-token-broker-design.md)

### OpenID Connect redirect address `/auth/oidc/callback`
**Owner:** `internal/features/authoidc` · **Consumers:** every install's identity-provider client (the dev realm `deploy/dev/keycloak/realm-javo.json`, the admin docs `site/src/content/docs/admin/sign-in.mdx`, the Nebari operator's client) (verified: `grep -rn 'auth/oidc/callback' --include='*.go' --include='*.json' --include='*.yaml' --include='*.tpl' --include='*.md' --include='*.mdx' --exclude='*_test.go' internal deploy site/src`)
**Promises:** The sign-in callback is served at `/auth/oidc/callback` (`callbackPath`, `oidc.go:43`) on the UI host; the identity provider's client must list `<ui host>/auth/oidc/callback` as a valid redirect URI.
**Since:** 2026-11-30 (spec: docs/superpowers/specs/2026-11-30-agent-token-broker-design.md)

### Sign-in flow cookie value (`s`, `v`, `n`, `x`) gains `k`
**Owner:** `internal/features/authoidc` · **Consumers:** `authoidc` only; `internal/gateway/proxy` strips the cookie by its name prefix and does not read it (verified: `grep -rn -e 'decodeFlow' -e 'OIDCFlowCookiePrefix' --include='*.go' --exclude='*_test.go' internal`)
**Promises:** One sign-in attempt keeps its state in a cookie named from `model.OIDCFlowCookiePrefix`, valued as a query string with `s` (state), `v` (PKCE verifier), `n` (nonce) and `x` (where to go next). `decodeFlow` accepts a cookie that has `s`, `v` and `n`. The flow is single use: the callback clears the cookie whatever happens.
**Planned change:** The value gains `k` (`offline` for the second request after sign-in), and a cookie without `k` stays a normal sign-in, lands in a later slice.
**Since:** 2026-11-30 (spec: docs/superpowers/specs/2026-11-30-agent-token-broker-design.md)

### The sessions key (`--sessions-key-secret`, `secrets.existingSessionsKeySecret`)
**Owner:** `internal/cli/servercmd` · **Consumers:** sessions (`wiring.Sessions`), webhook secrets (`db.SetHookKey`), the admin's AI key (`wiring.AISettings`), files-pod logins (`files.PodsConfig.Seal`), the proxy's route cookie (`proxy.Config.Seal`) (verified: `grep -rn -e 'sessionsKey' -e 'SessionsKey' --include='*.go' --exclude='*_test.go' internal/cli`)
**Promises:** A 32-byte key shared by every gateway replica, read from the Secret named by `--sessions-key-secret` (key `key`; the chart's `secrets.existingSessionsKeySecret`). With `--sessions-key-create` the gateway makes the Secret, immutable, and never changes it afterwards. With no Secret the key is made at start, so a restart signs everyone out. Losing it signs everyone out and makes webhook secrets and the sealed values above unreadable.
**Planned change:** Offline tokens are sealed with it too, so losing it also destroys every offline token, lands in a later slice.
**Since:** 2026-11-30 (spec: docs/superpowers/specs/2026-11-30-agent-token-broker-design.md)

### Sign-in page query parameters (`next`, `error`, `signedOut`) gain `agents`
**Owner:** `ui/src/features/auth/Login.tsx` · **Consumers:** `ui/src/app/AppShell.tsx`, the only place that sets `signedOut` (verified: `grep -rn 'signedOut' --include='*.ts' --include='*.tsx' --exclude='*.test.tsx' ui/src`)
**Promises:** The sign-in page reads `next` (where to go after, checked by `safeNext`), `error` (`SignInLinkExpired` shows a message) and `signedOut` (`1` shows "You signed out." and stops the automatic redirect to a single provider). `AppShell` navigates to `/login?signedOut=1` after sign-out.
**Planned change:** The page also reads `agents`, set by `AppShell` from the org-wide switch, lands in a later slice.
**Since:** 2026-11-30 (spec: docs/superpowers/specs/2026-11-30-agent-token-broker-design.md)

### The database copy in the backup bucket (what `backup.DatabaseCopier` uploads)
**Owner:** `internal/backup` · **Consumers:** callers of the copier: `servercmd` (scheduled SQLite backup), `admin` ("Back up now", a full backup run), `backupcmd` (`javo backup db copy`, which the Postgres CronJob runs); readers of a copy: `DatabaseCopier.Fetch` for the admin's restore from the bucket (verified: `grep -rn -e 'DatabaseCopier' -e 'CopyDatabase' --include='*.go' --exclude='*_test.go' internal` for callers, `grep -rn -e 'FetchDatabase' -e 'RestoreSQLite(' -e 'ReadBackup(' --include='*.go' --exclude='*_test.go' internal` for readers)
**Promises:** `DatabaseCopier.copy` opens the backup file and streams it as it is to the restic repository (`BackupStdin`), tagged with `DatabaseTag` (and the run's tag for a full backup run), then forgets copies beyond `Keep`. The bucket holds exactly the file that was written (`javo-*.db` from SQLite, `javo-*.dump` from Postgres). `Copy` and `CopyRun` record the outcome as a fact.
**Planned change:** The copier checks, reading only, that a SQLite file has no offline-token rows and refuses to upload it otherwise, lands in a later slice.
**Since:** 2026-11-30 (spec: docs/superpowers/specs/2026-11-30-agent-token-broker-design.md)

### The SQLite backup file that `store.Store.Backup` writes
**Owner:** `internal/store` · **Consumers:** writers: the scheduled backup (`store.RunBackups`), "Back up now" (`admin/backups.go:127`), a full backup run (`admin/bucket.go:634`), `javo db backup` (`dbcmd/db.go:58`), the `apitest` backups fixture; readers of the file: `store.RestoreSQLite`, `store.ReadBackup`, `backup.DatabaseCopier` (verified: `grep -rn -e '\.Backup(ctx' -e '\.Backup(cmd' -e '\.Backup(context' -e 's.Backup(' --include='*.go' --exclude='*_test.go' internal` for writers, `grep -rn -e 'RestoreSQLite(' -e 'ReadBackup(' -e 'DatabaseCopier' --include='*.go' --exclude='*_test.go' internal` for readers; the writers command also prints `backupcmd/backup.go:115`, which is `backup.HomeJob.Backup` for home folders and not this method)
**Promises:** `Store.Backup(ctx, file)` writes a consistent copy of the live database; `file` must not exist. With SQLite it is one `VACUUM INTO` under `<file>.partial`, renamed on success, so a crash never leaves a half-written file under the final name, and writers keep going. The copy is the whole database. With Postgres it returns an error: those backups are `pg_dump` from the chart's CronJob.
**Errors:** `store: backup: <file> already exists`.
**Planned change:** The two offline-token tables are emptied in the file under the `.partial` name before the rename, lands in a later slice.
**Since:** 2026-11-30 (spec: docs/superpowers/specs/2026-11-30-agent-token-broker-design.md)

### `store.RestoreSQLite` and the `<database>.before-restore` file it keeps
**Owner:** `internal/store` · **Consumers:** caller: `javo db restore` (`internal/cli/dbcmd/db.go:78`), the only one; a copy fetched from the bucket is restored through it too. Readers of the file: nothing in Tapas; admins delete it or put it back by hand (`site/src/content/docs/admin/backups.mdx:206`) (verified: `grep -rn 'RestoreSQLite(' --include='*.go' --exclude='*_test.go' internal cmd` for callers, `grep -rn 'before-restore' --exclude-dir=node_modules --exclude-dir=.git --exclude-dir=superpowers .` for readers and text)
**Promises:** `RestoreSQLite(ctx, target, backup)` replaces the SQLite database at `target` with the backup file. It refuses a file that fails `integrity_check` or has no applied migration, and refuses with `ErrDatabaseInUse` while anything has `target` open. It stages a copy at `<target>.restoring`, migrates it and holds every live app in it, moves the database it replaces to `<target>.before-restore` (the old database as it was), removes a leftover `-wal` and `-shm`, and renames the staged file into place. An error means nothing was restored.
**Errors:** `ErrDatabaseInUse`; `store: restore: ...` for an unusable backup or a failed step.
**Planned change:** The kept file has the offline-token tables emptied, and a failure to empty them returns an error that says the restore is done and names the file, lands in a later slice.
**Since:** 2026-11-30 (spec: docs/superpowers/specs/2026-11-30-agent-token-broker-design.md)

### The chart's Postgres backup (`pg_dump` in the `javo-db-backup` CronJob)
**Owner:** `deploy/helm/javo` · **Consumers:** the dump on the `javo-backups` claim or in the CronJob's `emptyDir`; `javo backup db copy --newest-in /backups` (bucket); admins' `pg_restore` (`site/src/content/docs/admin/backups.mdx`); `test/helm/backup_test.go:150` (verified: `grep -rn 'pg_dump' --include='*.yaml' --include='*.go' --include='*.mdx' --include='*.md' deploy test/helm site/src/content/docs`)
**Promises:** The CronJob (`deploy/helm/javo/templates/backup.yaml`) runs `pg_dump --format=custom --file="$file.partial" "$JAVO_DSN"`, renames it to `/backups/javo-<UTC time>.dump`, and keeps the newest `keep` dumps. With a bucket, a second container copies the newest dump with `javo backup db copy`. The helm test checks the script contains `pg_dump --format=custom`.
**Planned change:** `pg_dump` gains `--exclude-table-data` for the two offline-token tables, lands in a later slice.
**Since:** 2026-11-30 (spec: docs/superpowers/specs/2026-11-30-agent-token-broker-design.md)

### Agent helper route `/frames`
**Owner:** `internal/agenthelper` · **Consumers:** existing callers of the helper: `pod/javo-api` (socket, `/api/`), pi's model provider (`/model`), `internal/cli/podcmd/agent_helper.go`, `internal/controller/workspace/agenthelper.go` (verified: `grep -rln 'agenthelper\.\|7690\|api.sock' --include='*.go' --include='*.mjs' --include='*.sh' --include='*.md' --exclude-dir=node_modules --exclude-dir=superpowers internal cmd pod site/src`)
**Promises:** The helper is a reverse proxy in the agent pod's sidecar, on a unix socket and on `127.0.0.1:7690`. It serves two routes and refuses everything else with 404: a path under `/api/` (when it has a token) goes to the gateway's origin with the app's token, and `/model` or `/model/x` goes to the model's base URL with the model key. It drops incoming `Authorization`, `Proxy-Authorization` and `Cookie` and adds its own bearer, rejects `.` and `..` path segments, and logs method and path only. There is no `/frames` route today.
**Planned change:** A `/frames` route (exactly that path) forwards to the gateway's Frames endpoint with the app token, always on in every agent helper, lands in a later slice.
**Since:** 2026-11-30 (spec: docs/superpowers/specs/2026-11-30-frames-integration-design.md)

### The internal host serves the Frames endpoint
**Owner:** `internal/gateway` (`Server.forApps`) · **Consumers:** what pods send to `JAVO_API_URL`: the helper's `/api/` route (for `pod/javo-api`) (verified: `grep -rn 'internalHost' --include='*.go' internal/gateway`)
**Promises:** `Config.InternalHost` is the gateway's Service host inside the cluster, where pods call the API. When apps have their own host, `forApps` treats a request as an app's unless it is for the UI host, or is for the internal host and its path starts with `/api/` (`internal/gateway/server.go:494-499`). Every other path on the internal host goes to the app proxy.
**Planned change:** The exception widens to `/api/` plus the Frames route, lands in a later slice.
**Since:** 2026-11-30 (spec: docs/superpowers/specs/2026-11-30-frames-integration-design.md)

### Claude Code start command: `claude-start.sh` with `--mcp-config`
**Owner:** `pod/files/agents`, `deploy/helm/javo/files/templates/claude-code.yaml` · **Consumers:** Claude Code; `internal/controller/workspace/shipped_templates_test.go:228` (verified: `grep -rn 'claude --continue' --exclude-dir=node_modules --exclude-dir=.git --exclude-dir=superpowers .`)
**Promises:** The `claude-code` template's command is `claude --continue || claude; exec bash` (`claude-code.yaml:41`): resume the last conversation, else start a new one, then a shell. There is no `claude-start.sh` in `pod/files/agents` and no MCP flag today. `shipped_templates_test.go:228` expects exactly that command.
**Planned change:** The command becomes `claude-start.sh`, which runs `claude` with `--mcp-config` and `--allowedTools` for the Frames tools, lands in a later slice.
**Since:** 2026-11-30 (spec: docs/superpowers/specs/2026-11-30-frames-integration-design.md)

### API guide (`AGENTS.md`): the Secret holds two guides and the Pod spec picks one
**Owner:** `internal/controller/workspace/apitoken.go` · **Consumers:** pi (`/home/AGENTS.md`), Claude Code (`/etc/claude-code/CLAUDE.md`), every app with API access (`/opt/javo/AGENTS.md`); tests that read the guide's key or mount: `secretnames_test.go:170`, `apitoken_test.go:75`, `build_test.go:687`, `:699` (verified: `grep -rn '\bapiGuide\b' --include='*.go' internal`, `grep -rn 'APIGuideKey' --include='*.go' internal`)
**Promises:** An app with API access gets a Secret holding its token (`APITokenKey`) and one guide, `APIGuideKey` (`AGENTS.md`), the embedded `agents_guide.md`. `addAPIToken` mounts it read-only at `APIGuidePath` (`/opt/javo/AGENTS.md`) and at each of the template's `apiGuidePaths`, and lists only that key in the volume. `ensureAPIToken` replaces a live Secret's guide with the one this controller ships and keeps the token.
**Planned change:** The Secret holds a second key, `APIGuideFramesKey`, with the Frames part added, and the Pod spec mounts one of the two, lands in a later slice.
**Since:** 2026-11-30 (spec: docs/superpowers/specs/2026-11-30-frames-integration-design.md)

### Frames' MCP tools `list_frames` and `get_frame`
**Owner:** `nebari-dev/nebari-frames` (external) · **Consumers:** none in this repo yet; `internal/frames/framesmcp` will be the first (verified: `grep -n 'Name: *"' ../nebari-frames/backend/internal/mcp/resources.go`, run in a sibling checkout at `ed03e07`)
**Promises:** Frames' MCP server (`backend/internal/mcp/resources.go:89-107`) registers four tools: `list_frames` (the Frames the user can read: name, version, description), `get_frame` (the Markdown of a Frame by name, optionally a version; `source=true` returns only the Frame's own content), and the writes `create_frame` and `update_frame`. Access is enforced by Frames per request from the caller's claims.
**Planned change:** Tapas mirrors the schemas of the two read tools in `internal/frames/framesmcp` and checks them against Frames' handler with a permanent test; it never offers the write tools, lands in a later slice.
**Since:** 2026-11-30 (spec: docs/superpowers/specs/2026-11-30-frames-integration-design.md)

### The local build imports no go-sdk
**Owner:** `test/localbuild` · **Consumers:** `make test-local`, CI (`.github/workflows/go.yml:141`) (verified: `grep -n 'modelcontextprotocol/go-sdk' test/localbuild/localbuild_test.go`)
**Promises:** `TestALocalBuildImportsNoneOfWhatItsFilesLeaveOut` lists `github.com/modelcontextprotocol/go-sdk` and `internal/mcp` among what a `local` build must not import, and fails the default build too if a listed name has moved. Today go-sdk is imported by `internal/mcp` and by `internal/gateway/mcp.go`, which is `//go:build !local`.
**Since:** 2026-11-30 (spec: docs/superpowers/specs/2026-11-30-frames-integration-design.md)

### Tables `person_offline_tokens`, `person_offline_revocations` and `person_agent_blocks`, and `store.OfflineTokens`
**Owner:** `internal/store` (migration `internal/store/migrations/00028_person_offline_tokens.sql`, `internal/store/offline_tokens.go`) · **Consumers:** none outside `internal/store` yet; the agent token broker and the agent-access routes will be the first (verified: `grep -rn -e 'OfflineTokens()' -e 'person_offline_' -e 'person_agent_blocks' --include='*.go' --exclude='*_test.go' internal cmd`)
**Promises:** `person_offline_tokens` holds at most one live row per person: `sealed` (never clear text, never empty), `rev` (new on every write), `gen` (new on every collection, also after a delete, so neither repeats for a person), `collected_at`, `updated_at` and `refreshing_until` (the refresh lease, 0 for none). `person_offline_revocations` holds tokens waiting for Keycloak to end them, several per person, each with its own `id` (`newID`), the `gen` of the row it came from and that row's `sealed` value unchanged. `person_agent_blocks` holds one row per person an admin blocked. `store.OfflineTokens` (`(*Store).OfflineTokens()`): `Put(ctx, person, sealed)` writes a new rev and gen; for a blocked person it writes no live row, adds `sealed` as a waiting row with a new gen and id in the same transaction and answers that row with `ErrBlocked`. `Get` (`ErrNotFound`). `Rotate(ctx, person, rev, sealed)` is a compare-and-swap on `rev` that keeps `gen` and clears the lease (`ErrConflict`, or `ErrNotFound` when there is no row). `Delete` (audited when a row went), `DeleteRev` (not audited), `DeleteGen` (audited when the row still had that gen). `List` and `Expired(before)` answer live rows only, never a waiting row. `Block` sets the block and, in that transaction, moves the live row with `DELETE ... RETURNING` into `person_offline_revocations` and writes `agent_access.revoke` whether or not a row was there; it answers the moved row and whether there was one. A second `Block` keeps the first block's admin and time. `MarkRevoking(ctx, actor, person)` deletes the live row with `DELETE ... RETURNING` and inserts exactly that row into `person_offline_revocations` (`sealed` and `gen` unchanged, a new `id`) and writes `agent_access.revoke`, in one transaction; it needs no key; `ErrNotFound`, with no audit row, when there is no live row. `AddRevoking(ctx, person, gen, sealed)` adds a waiting row with a new `id` beside any with the same `gen` (not audited). `DeleteRevoking(ctx, person, id)` deletes only the waiting row with that `id` for that person (not audited). `Revoking` answers every waiting row, oldest request first, never a live row. `Lease(ctx, person, rev, leaseFor)` is one conditional update that sets `refreshing_until` to the database's now plus `leaseFor` where the row has `rev` and its lease is before the database's now, both read by the database inside the update; it changes neither `rev` nor `gen`; false when another holds the lease, the row has another `rev` or there is no live row (also after a move). `Release(ctx, person, rev)` clears the lease where the row has `rev` and does nothing otherwise. Neither is audited. `Unblock` (audited when a block went) and `Blocked`. Every write takes the person's write lock first. Types `OfflineToken`, `OfflineRevocation`; error `ErrBlocked`.
**Errors:** `store.ErrNotFound`, `store.ErrConflict`, `store.ErrBlocked`.
**Since:** 2026-12-01 (spec: docs/superpowers/specs/2026-11-30-agent-token-broker-design.md)

### Per-person write lock and the lease's database clock in `internal/store`
**Owner:** `internal/store` (`write.go` `mutatePerson`, `lockPerson`, `personLockKey`; `open.go` `personLockSQL`, `nowMillisSQL`) · **Consumers:** every write method of `store.OfflineTokens` (verified: `grep -rn -e 'mutatePerson(' -e 'lockPerson(' --include='*.go' --exclude='*_test.go' internal/store`)
**Promises:** A write that names a person runs through `mutatePerson`, which takes that person's write lock before any statement of its own, in the write's transaction. On Postgres the lock is `pg_advisory_xact_lock` on `personLockKey(person)`, FNV-1a over the prefix `javo person offline tokens` and the name, so the key is the same on every replica and is released at commit or rollback; on SQLite it is no statement, because the IMMEDIATE write transaction already holds the database's write lock. Two names whose keys collide only wait for each other. `nowMillisSQL` is the database's clock in Unix milliseconds (`clock_timestamp()` on Postgres, `julianday('now')` on SQLite), chosen once in `Open`; neither statement is exported. `OfflineTokens.Lease` sets and compares the refresh lease with it, in a by-hand update run after the person's lock in the same transaction; the caller passes only the lease's length.
**Since:** 2026-12-01 (spec: docs/superpowers/specs/2026-11-30-agent-token-broker-design.md)

### Audit action `agent_access.revoke`
**Owner:** `internal/store` (`offline_tokens.go`) · **Consumers:** readers of the audit log (`store.Audit.List`, the admin audit route `internal/gateway/admin/audit.go`); nothing matches on the action name in code (verified: `grep -rn 'agent_access\.revoke' --include='*.go' --include='*.ts' --include='*.tsx' --include='*.mdx' internal ui site/src`)
**Promises:** Written in the transaction that removes a person's live offline token, by `OfflineTokens.Delete` and `OfflineTokens.DeleteGen` only when a row went, by `OfflineTokens.Block` with the block whether or not a row was there, and by `OfflineTokens.MarkRevoking` in the transaction that moves the row. Object kind `person`, object name the person; the actor is the acting person or system.
**Since:** 2026-12-01 (spec: docs/superpowers/specs/2026-11-30-agent-token-broker-design.md)

### Audit action `agent_access.unblock`
**Owner:** `internal/store` (`offline_tokens.go`) · **Consumers:** readers of the audit log (`store.Audit.List`, the admin audit route `internal/gateway/admin/audit.go`); nothing matches on the action name in code (verified: `grep -rn 'agent_access\.unblock' --include='*.go' --include='*.ts' --include='*.tsx' --include='*.mdx' internal ui site/src`)
**Promises:** Written by `OfflineTokens.Unblock` in the transaction that clears a person's block, only when a block was there. Object kind `person`, object name the person; the actor is the admin.
**Since:** 2026-12-01 (spec: docs/superpowers/specs/2026-11-30-agent-token-broker-design.md)
