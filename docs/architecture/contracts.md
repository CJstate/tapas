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

### Agent helper route `/mcp`
**Owner:** `internal/agenthelper` (`MCPRoute`) · **Consumers:** pi's MCP client in coding-agent apps, through `JAVO_MCP_URL` (verified: `rg -n 'MCPRoute|JAVO_MCP_URL' internal pod/files/agents`)
**Promises:** the helper forwards a request for exactly `/mcp`, any method, to the gateway's `/mcp` with the app's API token in place of whatever credentials the request carried, and passes a streamed response (server-sent events) on as it arrives. `/mcp/` and any other path under it are refused like every other path. Without a token the route is closed.
**Errors:** 404 for a path the helper does not serve or with no token; 502 when the gateway cannot be reached. The gateway answers 404 when MCP is off.
**Since:** 2026-12-03 (nebari-dev/tapas#101)

### `JAVO_MCP_URL` in coding-agent apps (implicit)
**Owner:** `internal/controller/workspace` (`addAgentHelper`) · **Consumers:** `pod/files/agents/pi-setup.mjs` (verified: `rg -n 'JAVO_MCP_URL' internal pod/files/agents`)
**Promises:** the main container of a coding-agent app whose helper holds its API token gets `JAVO_MCP_URL=http://127.0.0.1:7690/mcp` when the platform serves MCP (`mcp.enabled`). Without MCP, without a token, or for an app run as plain processes (no helper) it is not set.
**Errors:** none.
**Since:** 2026-12-03 (nebari-dev/tapas#101)

### pi's `mcp.json` server `tapas` (implicit)
**Owner:** `pod/files/agents/pi-setup.mjs` (`ownMcp`) · **Consumers:** pi 1.4.0 in the chat and pi templates; the chat UI, which sees connector calls as tools named `mcp__tapas__<connector>__<tool>` (verified: `rg -n 'MCP_SERVER|mcp__tapas' pod/files/agents ui/src`)
**Promises:** on every start with `JAVO_MCP_URL` set to the helper's address, `~/.pi/agent/mcp.json` has a server `tapas` at that address with a placeholder `Authorization` header (the helper replaces it, and it keeps pi from trying OAuth) and `deferred` exposure, so each call is its own tool call in the conversation. The person's other servers and top-level keys are kept; a `tapas` entry they changed is taken back. Without `JAVO_MCP_URL` the entry is removed only when it points at the helper. An address that is not the helper's is ignored.
**Errors:** an `mcp.json` that is not plain JSON is left as it is, with a line on stderr, and pi gets no Tapas tools.
**Since:** 2026-12-03 (nebari-dev/tapas#101)

### Gateway internal host serves `/mcp`
**Owner:** `internal/gateway` (`Server.forApps`, `Config.InternalHost`) · **Consumers:** the agent helper's `/mcp` route, which reaches the gateway at `JAVO_API_URL` (verified: `rg -n 'mcpRoute|internalHost' internal/gateway/server.go`)
**Promises:** on the gateway's Service host inside the cluster, exactly `/mcp` is the gateway's own MCP endpoint, as `/api/` already was, never an app's. Any other path there, `/mcp/x` included, is routed as before. Browsers cannot reach the internal host.
**Errors:** with MCP off, `/mcp` on the internal host answers the gateway's own 404, not an app's.
**Since:** 2026-12-03 (nebari-dev/tapas#101)
