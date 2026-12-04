# Contracts

Interfaces that more than one part of Tapas, or the people who run it, depend on. Each entry names its owner, who consumes it, what it promises and how it fails. Changing a contract updates its entry in the same PR.

### Chart value `config.environments.location` and `config.environments.node.sizeLimit`
**Owner:** tapas chart (`config.EnvironmentsCfg`) · **Consumers:** operators' values files; `servercmd` (`environmentOptions`) (verified: `rg -n 'EnvironmentsNode|environments.node|environments.location' internal deploy`)
**Promises:** `location: home` (the default) installs environments in the owner's home under `~/.javo/envs`, with pixi's cache in `~/.javo/pixi-cache`, and every start with the same files reuses them. `location: node` puts the environments and the cache on a node-local emptyDir named `envs` limited to `node.sizeLimit` (default `8Gi`, filled in only for `node`); every start installs again, because the volume lives as long as the pod.
**Errors:** the controller refuses to start when the location is not `home` or `node`, when `node.sizeLimit` is not positive, when `node` is set and the location as written is not `node`, when `storage.scratch.diskLimit` cannot hold the `envs` volume (see the next entry), and with executor `docker` or `process` (the keys are Kubernetes only, refused by `misplaced()` naming the key).
**Since:** 2026-12-02 (nebari-dev/tapas#25)

### Chart value `config.environments.mirror`
**Owner:** tapas chart (`config.EnvironmentMirror`, `config.TrustBundle`) · **Consumers:** operators' values files; `servercmd` (`environmentOptions`, which fills `pixienv.Options.Mirror`) (verified: `rg -n 'EnvironmentMirror|environments.mirror' internal deploy`)
**Promises:** with `url` set (`oci://` or `https://`, with a host), pods install their pixi environments through the mirror, which the rendered pixi config lists before `https://conda.anaconda.org/conda-forge`. `trustBundle.configMap` and `trustBundle.key` default to `nebari-trust-bundle` and `ca-certificates.crt`, filled in only when `url` is set. With no `url` nothing changes. The trust bundle replaces the pod's default CA list (`SSL_CERT_FILE` is the whole root set), so it must also hold the public CAs. Known limit: a package missing upstream answers 500 and falls back to conda-forge, but a build the mirror has not copied yet answers 404, which pixi treats as final; an unreachable mirror falls back too.
**Errors:** the controller refuses to start when `url` is not an `oci` or `https` url with a host, has a user name or password, or has whitespace, a quote (`"`, `'` or a backtick) or a control character; when `trustBundle` is set without `url`; when `trustBundle.configMap` is not a DNS-1123 subdomain; when `trustBundle.key` is empty or outside `[-._a-zA-Z0-9]`; and with executor `docker` or `process` (`misplaced()`). Each error names the key.
**Since:** 2026-12-02 (nebari-dev/tapas#25)

### Chart value `config.chat.startOnHome` and `GET /api/chat/status` `startOnHome`
**Owner:** tapas chart (`config.ChatCfg.StartOnHome`), `internal/gateway/chat` (`ChatStatus.StartOnHome`) · **Consumers:** operators' values files; `ui/src/features/chat/queries.ts` (`useStartChatInBackground`) (verified: `rg -n 'startOnHome|StartOnHome' internal deploy ui/src`)
**Promises:** on by default. While on, the status answers `startOnHome: true` to a person who may chat, and opening Home starts their chat app in the background when it is `Stopped`. Home never creates one. Off (`false`), the status leaves the field out and Home starts nothing. With chat off or no chat template to use, the field is absent. Either way, focusing or typing in the composer starts or creates the app.
**Errors:** none. A start that fails on Home shows nowhere; the first message starts the app again and shows why.
**Since:** 2026-12-03 (nebari-dev/tapas#106)

### Reason `EnvsFull`
**Owner:** `internal/reasons` (`EnvsFull`), `internal/executor/kube` (`ClassifyPod`, `isEnvsEviction`) · **Consumers:** the app and job status shown in the UI and API; admins reading the reason (verified: `rg -n 'EnvsFull' internal`)
**Promises:** when the kubelet evicts a pod with `Usage of EmptyDir volume "envs" exceeds the limit ...`, the Started condition is False with reason `EnvsFull`, the kubelet's line as evidence, blamed on the platform. The title is "The environment is bigger than the space for environments"; the copy says restarting will not help and names `config.environments.node.sizeLimit`. The volume name is matched exactly (`pixienv.EnvsVolume`, quoted), so other emptyDir volumes still give `ScratchFull`. The line is the pod's status message, or the newest `Evicted` event's when the pod ended without one (an app that exits 0 on the eviction leaves the pod Succeeded with no reason, as on EKS 1.37); `ScratchFull` reads its line the same way.
**Errors:** none. A kubelet that words the eviction differently falls back to the generic eviction handling.
**Since:** 2026-12-02 (nebari-dev/tapas#25)

### `storage.scratch.diskLimit` validation rule
**Owner:** `internal/config` (`Platform.Validate`), `internal/model` (`StorageSpec.Validate`) · **Consumers:** operators' values files (verified: `rg -n 'diskLimit' internal/model internal/config deploy/helm/javo/values.yaml`)
**Promises:** `diskLimit` must hold `scratch.sizeLimit` plus `scratch.tmpSizeLimit`. With `environments.location: node` it must also hold `environments.node.sizeLimit`. Values files written before `node` existed still validate.
**Errors:** the controller refuses to start with a message naming `storage.scratch.diskLimit` and the sum it has to hold.
**Since:** 2026-12-02 (nebari-dev/tapas#25)

### `pixienv.AddWith`
**Owner:** `internal/pixienv` · **Consumers:** `internal/controller/workspace/environment.go` and `internal/controller/jobs/build.go` (both pass the controller's `Options`); `internal/controller/workspace/sshagent_test.go` keeps calling `Add` (verified: `rg -n 'pixienv\.(Add|AddWith)\(' internal`)
**Promises:** `AddWith` is `Add` plus `Options`. `AddWith(..., Options{})` builds exactly what `Add` builds: the install in the home. With `Options.EnvsLimit` set, the install step mounts the `envs` volume at `/opt/envs` and installs the environments to `/opt/envs/envs` and the cache to `/opt/envs/pixi-cache`; the app container mounts only `/opt/envs/envs`, read-only. `Add` and `AddAt` keep their signatures.
**Errors:** as `Add`: files too large to carry, no pixi image, no tools image, or no home folder to install into.
**Since:** 2026-12-02 (nebari-dev/tapas#25)

### Install step environment variables (implicit)
**Owner:** `internal/pixienv` · **Consumers:** the install `script` in `internal/pixienv/pixienv.go`, `runner install` in `internal/cli/podcmd/runner.go`, telemetry reading `TAPAS_PIXI_MIRROR` (verified: `rg -n 'JAVO_ENV_ROOT|PIXI_CACHE_DIR|TAPAS_' internal pod`)
**Promises:** the step reads `JAVO_ENV_ROOT` (where environments are installed), `PIXI_CACHE_DIR` (pixi's cache) and `JAVO_ENV_DIR` (where the activation file is written). In the home they are `~/.javo/envs`, `~/.javo/pixi-cache` and `/opt/javo-env`; with `location: node` they are `/opt/envs/envs`, `/opt/envs/pixi-cache` and `/opt/javo-env`. The names are read only inside the step. With a package mirror configured, the install step and the app container also carry `TAPAS_PIXI_MIRROR` (the configured mirror URL without a trailing `/`, the same URL the rendered config names, so telemetry can tell "no mirror" from "configured but unused"); the install step carries `TAPAS_TRUST_FILE` (`/etc/nebari/trust/<key>`) when a trust bundle ConfigMap is configured; and only the `env-tools` step carries `TAPAS_PIXI_CONFIG`, pixi's `config.toml` in standard base64 (mirror first, `https://conda.anaconda.org/conda-forge` second). With no mirror none of the three is set.
**Errors:** none; a step that cannot write `JAVO_ENV_ROOT` fails the install.
**Since:** 2026-12-02 (nebari-dev/tapas#25)

### `env-tools` step: `runner install` flags (implicit)
**Owner:** `internal/cli/podcmd` · **Consumers:** `pixienv.AddAt` (`internal/pixienv/pixienv.go`) and the runner install in `internal/controller/jobs/build.go` (verified: `rg -n '"runner", "install"' internal`)
**Promises:** `javo runner install --to <path>` copies the platform's binary to `<path>`, where the install step finds it as `JAVO_TOOL`. With `--pixi-config DIR` it also writes `$TAPAS_PIXI_CONFIG`, decoded from base64, to `DIR/config.toml` with mode 0644, and writes nothing when the variable is unset or empty. pixienv passes `--pixi-config /opt/javo-env/pixi` only with a mirror configured; the install step and the app mount that folder read-only at `/etc/pixi` (pixi's system config layer); only `env-tools` writes it.
**Errors:** a non-zero exit fails the `env-tools` step, and the pod does not start. A `TAPAS_PIXI_CONFIG` that is not base64 is such an exit, with an error naming the variable.
**Since:** 2026-12-02 (nebari-dev/tapas#25)

### `activate.sh` holds the environment's absolute path (implicit)
**Owner:** `internal/pixienv` · **Consumers:** the app container, `pod/files/pod-user.sh`, `pod/files/javo.bashrc`, `pod/files/agents/chat-start.sh`, the `ssh-agent` step (verified: `rg -ln 'activate.sh|JAVO_ENV_DIR' pod/files internal`)
**Promises:** the install step writes pixi's shell hook with the absolute path of the environment baked in, so the path must be the same in the install step and in the app. With `location: node` that path is `/opt/envs/envs/<hash>` in both. The `ssh-agent` step mounts `/opt/envs/envs` read-only for the same reason.
**Errors:** a path that differs between the step and the app leaves the activation pointing at nothing, so programs are not found.
**Since:** 2026-12-02 (nebari-dev/tapas#25)

### Landlock grants in `agent-lock.sh` (implicit)
**Owner:** `pod/files/agents` · **Consumers:** coding agents (verified: `rg -n '\.javo/envs|--ro' pod/files/agents/agent-lock.sh`)
**Promises:** agents may read and run `~/.javo/envs`, and `/opt/envs` when it exists, and never write either. Landlock grants only add up, so the `envs` volume is never placed under a read-write grant such as `/scratch`.
**Errors:** a grant for a path that does not exist is skipped.
**Since:** 2026-12-02 (nebari-dev/tapas#25)

### Safe-to-evict annotation value (implicit)
**Owner:** `internal/executor/kube` · **Consumers:** the cluster autoscaler (verified: `rg -n 'SafeToEvictAnnotation' internal`)
**Promises:** `cluster-autoscaler.kubernetes.io/safe-to-evict-local-volumes` lists `scratch,tmp`, plus `envs` when the pod has the `envs` emptyDir.
**Errors:** none. A volume missing from the list can keep the autoscaler from removing the node.
**Since:** 2026-12-02 (nebari-dev/tapas#25)

### `workload.Volume` kinds
**Owner:** `internal/workload` · **Consumers:** kube `volume()` in `internal/executor/kube/layout.go`, kube `place.go`, docker `dockerVolume` in `internal/executor/docker/body.go` and `files.go`, process `volume()` in `internal/executor/process/spec.go` (verified: `rg -n 'workload\.Volume\b|v\.Secret != nil|\.Secret != nil' internal/executor`)
**Promises:** a volume is one of four kinds: a named source (a home or a group folder, optionally read-only), an empty folder (`Limit` bounds it; nil is no limit), files holding the values of a secret bundle (`Secret`), or files holding keys of a ConfigMap (`ConfigMap`; kube only, `Optional` starts the pod without it). The `envs` volume is the second kind with a limit.
**Errors:** an executor that cannot make a kind returns an error naming the volume: docker and process refuse a ConfigMap volume.
**Since:** 2026-12-02 (nebari-dev/tapas#25)

### Per-pod activation `$JAVO_ENV_DIR/activate.sh` (implicit)
**Owner:** `internal/pixienv` · **Consumers:** `pod/files/pod-user.sh`, `pod/files/javo.bashrc`, `pod/files/agents/chat-start.sh` (verified: `rg -ln 'JAVO_ENV_DIR|javo-env/activate' pod/files`)
**Promises:** a POSIX sh file that sources the installed environment's `activate.sh`; sourcing it puts the environment's `bin` first on `PATH`, sets `CONDA_PREFIX` and runs its activation scripts. Without a trust bundle it is one line. A picked environment installed beside the template's adds `JUPYTER_PATH` to it. With a trust bundle (`TAPAS_TRUST_FILE` set in the install step) it notes whether `SSL_CERT_FILE` was set and not empty before sourcing, sources the environment, and then exports `SSL_CERT_FILE` as the bundle's path only when it was not set before and the bundle file exists. Deciding after sourcing keeps an environment's own activation (conda-forge's openssl) from replacing the bundle, while a person's own `SSL_CERT_FILE` is kept. The install step applies the same rule before `pixi install`.
**Errors:** a missing or unreadable file leaves the shell without the environment; the scripts above skip it silently.
**Since:** 2026-12-02 (nebari-dev/tapas#25)

### Reserved env names (implicit)
**Owner:** `internal/model` (`reservedEnv`, `ProductEnvPrefix`) · **Consumers:** secret and env validation for apps and jobs (verified: `rg -n 'func Test.*VariablesAreReserved' internal`)
**Promises:** a person's secret or variable may not use a name the platform sets in a container: the names in `reservedEnv` (which include `PIXI_CACHE_DIR`, and `TAPAS_PIXI_MIRROR`, `TAPAS_PIXI_CONFIG` and `TAPAS_TRUST_FILE` for the package mirror) and anything starting with `JAVO_` or `KUBERNETES_`. `TestPlatformVariablesAreReserved` and `TestRunVariablesAreReserved` keep the list complete by reading every variable of a built pod, init containers included.
**Errors:** `EnvNameReserved`, shown on the form and by the API.
**Since:** 2026-12-02 (nebari-dev/tapas#25)

### Documented promise "first start installs; later starts reuse"
**Owner:** docs (`site/src/content/docs/architecture/index.md`, `admin/nebi.md`, `using/environments.md`, `using/index.md`, `getting-started/first-app.mdx`) · **Consumers:** users and admins (verified: `rg -n 'reuse|survive restarts' site/src/content/docs`)
**Promises:** true with `location: home`: the first start installs and later starts of any app or job with the same files reuse the install. With `location: node` every start installs again, and the docs say so.
**Errors:** none.
**Since:** 2026-12-02 (nebari-dev/tapas#25)

### Connector policy rules as admins read them: `GET /api/admin/connector-policies` and METADATA `custom.when`
**Owner:** `internal/connectors/policy/opa` (`describe`, `Engine.Rules`), `internal/gateway/connectors` (`registerPolicies`) · **Consumers:** `ui/src/features/settings/admin/AdminPolicies.tsx`; rule authors (verified: `rg -n 'connector-policies|custom.when|RuleIDs' internal ui/src site`)
**Promises:** the list names each `deny` and `require_approval` rule by `id` (`file:line`, unique in a rule set), with its METADATA title and description, package, effect, the `connectors` and `tools` its un-negated checks name (empty: any), its `conditions` and its Rego. `conditions` are the rule's METADATA `custom.when`, a list of strings, when it has one; else one per body line, each with `rego` and, for the usual shapes, `text` in words. A rule's checks never change a decision. `failed` names a newer version of the files that did not load; `revision` empty means none loaded and every call is denied. `POST .../evaluate` builds the input as the broker would for the same call and phase (approved: `apply` with an approval; else `read` for a read tool, `propose` for a write), answers through `policy.Evaluate` so it fails closed the same way, and names the deciding rules with their ids. With `rule` (an id) it also answers `trace`: whether that rule fired (`held`) and, unless its conditions are its `custom.when`, each check's state in order (`held`, `failed`, `skipped` after a failed one, `unknown` when it cannot be asked on its own), found by asking the first check, then the first two, and so on. It sends nothing to the connector and records nothing.
**Errors:** 409 while connectors are off; 403 for anyone but a platform admin; 422 when `arguments` is not a JSON object or `rule` is not in the loaded rules. A `custom.when` that is not a list of non-empty strings is ignored, and the steps are read off the body.
**Since:** 2026-12-03 (nebari-dev/tapas#94)

### Connector broker: structured content of a policy denial
**Owner:** `internal/connectors/broker` (`deniedByPolicy`, `DeniedOutcome`) · **Consumers:** MCP clients of `/mcp`; `pod/files/agents/chat-results.mjs`; `internal/chatbridge` (`toolMetadata`) (verified: `rg -n 'denied_policy|DeniedOutcome' internal pod/files`)
**Promises:** a connector tool call the policy denies, in any phase and including a policy that could not be asked (fail closed), is a tool error whose text is unchanged ("Not allowed by the platform's policy: ...") and whose `structuredContent` is `{"outcome": "denied_policy", "message": <that text>}`. A plan held for approval keeps its existing shape, `{"planId", "state": "awaiting_approval", "approveUrl"}`, not an error. No other result carries `outcome`.
**Errors:** none. A client that reads only the text sees what it saw before.
**Since:** 2026-12-03 (nebari-dev/tapas#79)

### `GET /api/ai/agent` `models` and `POST /api/chat/conversations/{id}/messages` `model`
**Owner:** `internal/gateway/apps` (`AgentStatus.Models`, `AgentConfig.Models`), `internal/gateway/chat` (`sendInput`, `API.Models`) · **Consumers:** `ui/src/features/chat/model.ts` (`useChatModel`), `ui/src/features/chat/ComposerTools.tsx` (`ModelChip`), `ui/src/features/chat/ChatSession.tsx`; API clients (verified: `rg -n 'AgentConfig|Models:' internal/gateway internal/cli/servercmd`, `rg -n 'useChatModel|pickChatModel' ui/src`)
**Promises:** with `mode: platform` the agent status lists every model the admin allows in `models`: the agent model in force first, then `ai.agent.models`, each once. With `own` or `login` the field is absent. A chat message may name one of them in `model`: that model answers, and the conversation stays on it until a message names another. A message without `model` leaves the conversation's model as it is. The UI offers the pick only when `models` has more than one, and then sends it with every message.
**Errors:** a `model` that is not in `models` now, or any `model` while there is no admin model, is refused with 422 on `body.model` (`ChatModelNotAllowed`) before the chat app is called. A model the chat app's pi does not have (the app started before the admin allowed it) is refused with 409, reason `ChatModelUnavailable`, until the app restarts. A chat app started before this change ignores `model` and answers with the model it has.
**Since:** 2026-12-03 (nebari-dev/tapas#114)

### Chat bridge `SendBody.model`, error code `no-model`, and reply metadata `model`
**Owner:** `internal/chatbridge` (`SendBody`, `useModel`, `CodeNoModel`, `Metadata.Model`) · **Consumers:** `internal/gateway/chat` (`send`, `call`, `ChatMessageMetadata.Model`); `ui/src/features/chat/model.ts` (`modelOf`, `modelChanges`) (verified: `rg -n 'CodeNoModel|SendBody\{|Metadata.Model' internal`, `rg -n 'modelOf|modelChanges' ui/src`)
**Promises:** a message's `model` names a model of pi's provider `javo`. Before the prompt the bridge sends pi `set_model` (pi 1.4.0, `docs/rpc-commands.md`) when pi is not on that model already, which it learns from `get_state`. Pi saves the switch in the session and does not write its settings, so a conversation opened again is still on its model and new conversations start on the default. Each reply names the model that wrote it, as pi does: in a `message-metadata` chunk `{"model"}` when the reply starts, in the `finish` chunk's `messageMetadata.model`, and in the saved message's `metadata.model`. The UI shows "Answered by <model>" on a reply whose model differs from the reply before it.
**Errors:** `409 {"code": "no-model"}` when pi has no such model; the conversation is free for the next message. `502 pi-failed` when pi does not answer. A reply pi saved without a model has no `metadata.model`.
**Since:** 2026-12-03 (nebari-dev/tapas#114)

### `JAVO_AGENT_MODELS` and pi provider `javo` (implicit)
**Owner:** `internal/controller/workspace` (`addAgent`, `Reconciler.AgentModels`), `pod/files/agents/pi-setup.mjs` (`modelIds`) · **Consumers:** `pod/files/agents/pi-setup.mjs`; `internal/chatbridge` (`PiProvider`) (verified: `rg -n 'JAVO_AGENT_MODELS|PiProvider' internal pod/files`)
**Promises:** an agent app on the admin's model (`JAVO_AGENT_MODE=platform`) gets `JAVO_AGENT_MODELS`, a JSON array of the other models the admin allows (`ai.agent.models` without the app's own model), only when there are any. `pi-setup.mjs` lists `JAVO_AGENT_MODEL` first, then those, as the models of the provider `javo` in pi's `models.json`; `settings.json` keeps `JAVO_AGENT_MODEL` as the default. The bridge switches models only within the provider `javo`. On a person's own key the variable is not set and is ignored.
**Errors:** a value that is not a JSON array adds no models. An app reads the list when it starts: a change to `ai.agent.models` reaches a running app at its next start.
**Since:** 2026-12-03 (nebari-dev/tapas#114)

### `javo chat-bridge --pi-extension` and `chat-start.sh` (implicit)
**Owner:** `internal/cli/podcmd` (`NewChatBridge`), `internal/chatbridge` (`Command.Extensions`), `pod/files/agents/chat-start.sh` · **Consumers:** the chat template's command (verified: `rg -n 'pi-extension|chat-results' internal pod/files`)
**Promises:** each `--pi-extension` (repeatable) is passed to every pi the bridge starts as `--extension <path>`, after its own arguments. `chat-start.sh` passes `$JAVO_FILES_DIR/agents/chat-results.mjs` (default `/opt/javo`) before the template's arguments, so the template is unchanged. A chat app started before an update keeps its old bridge, without the extension, until it restarts.
**Errors:** pi refuses to start a conversation when the file is missing; the bridge reports that as it does any pi that failed to start.
**Since:** 2026-12-03 (nebari-dev/tapas#79)

### pi tool result `details.structuredContent` and held-plan note for Tapas marks (implicit)
**Owner:** `pod/files/agents/chat-results.mjs` · **Consumers:** `internal/chatbridge` (`Messages`, `toolMetadata`) (verified: `rg -n 'structuredContent' pod/files/agents internal/chatbridge`)
**Promises:** for a tool of the MCP server named `tapas` (pi's `details.server`), when the server's structured content is a plan waiting for approval (`state` `awaiting_approval` with a `planId`) or a policy denial (`outcome` `denied_policy` with a `message`), the saved tool result's `details` gain `structuredContent` with that object. A held plan's `content`, what the model reads, also gains one text block after the server's (`HELD_NOTE`): the chat shows the change as a card and tells pi the decision, so the model is told not to send the approve link. A denial's content is unchanged. Other results, and other servers', are left as pi made them. Pi 1.4.0 saves `content` and `details` only, so this is the one place a reloaded conversation can read the mark.
**Errors:** none. A conversation saved without the extension shows those calls as plain results.
**Since:** 2026-12-03 (nebari-dev/tapas#79)

### Chat stream `toolMetadata.tapas` on tool outputs
**Owner:** `internal/chatbridge` (`toolMetadata`, `MarkApproval`, `MarkDenied`) · **Consumers:** `ui/src/features/chat/ToolCall.tsx` (`markOf`) (verified: `rg -n 'toolMetadata' internal/chatbridge ui/src/features/chat`)
**Promises:** on a `tool-output-available` chunk, and on the saved `dynamic-tool` part, of a `tapas` server tool whose result holds a plan waiting for approval, `toolMetadata` is `{"tapas": {"kind": "approval", "planId", "approveUrl"?}}`. On a `tool-output-error` chunk or saved part of a policy denial it is `{"tapas": {"kind": "denied", "message"}}`. Every other tool output has no `toolMetadata`. The output and `errorText` are unchanged. Only the `tapas` server's results are read, so another MCP server cannot claim a Tapas plan; the UI acts on `planId` through the plans API, never on `approveUrl`.
**Errors:** a mark with a missing field is not sent.
**Since:** 2026-12-03 (nebari-dev/tapas#79)
