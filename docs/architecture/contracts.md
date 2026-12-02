# Contracts

Interfaces that more than one part of Tapas, or the people who run it, depend on. Each entry names its owner, who consumes it, what it promises and how it fails. Changing a contract updates its entry in the same PR.

### Chart value `config.environments.location` and `config.environments.node.sizeLimit`
**Owner:** tapas chart (`config.EnvironmentsCfg`) · **Consumers:** operators' values files; `servercmd` (`environmentOptions`) (verified: `rg -n 'EnvironmentsNode|environments.node|environments.location' internal deploy`)
**Promises:** `location: home` (the default) installs environments in the owner's home under `~/.javo/envs`, with pixi's cache in `~/.javo/pixi-cache`, and every start with the same files reuses them. `location: node` puts the environments and the cache on a node-local emptyDir named `envs` limited to `node.sizeLimit` (default `8Gi`, filled in only for `node`); every start installs again, because the volume lives as long as the pod.
**Errors:** the controller refuses to start when the location is not `home` or `node`, when `node.sizeLimit` is not positive, when `storage.scratch.diskLimit` cannot hold the `envs` volume (see the next entry), and with executor `docker` or `process` (the keys are Kubernetes only, refused by `misplaced()` naming the key).
**Since:** 2026-12-02 (nebari-dev/tapas#25)

### Reason `EnvsFull`
**Owner:** `internal/reasons` (`EnvsFull`), `internal/executor/kube` (`ClassifyPod`, `isEnvsEviction`) · **Consumers:** the app and job status shown in the UI and API; admins reading the reason (verified: `rg -n 'EnvsFull' internal`)
**Promises:** when the kubelet evicts a pod with `Usage of EmptyDir volume "envs" exceeds the limit ...`, the Started condition is False with reason `EnvsFull`, the kubelet's line as evidence, blamed on the platform. The title is "The environment is bigger than the space for environments"; the copy says restarting will not help and names `config.environments.node.sizeLimit`. The volume name is matched exactly (`pixienv.EnvsVolume`, quoted), so other emptyDir volumes still give `ScratchFull`.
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
**Owner:** `internal/pixienv` · **Consumers:** the install `script` in `internal/pixienv/pixienv.go` (verified: `rg -n 'JAVO_ENV_ROOT|PIXI_CACHE_DIR' internal pod`)
**Promises:** the step reads `JAVO_ENV_ROOT` (where environments are installed), `PIXI_CACHE_DIR` (pixi's cache) and `JAVO_ENV_DIR` (where the activation file is written). In the home they are `~/.javo/envs`, `~/.javo/pixi-cache` and `/opt/javo-env`; with `location: node` they are `/opt/envs/envs`, `/opt/envs/pixi-cache` and `/opt/javo-env`. The names are read only inside the step.
**Errors:** none; a step that cannot write `JAVO_ENV_ROOT` fails the install.
**Since:** 2026-12-02 (nebari-dev/tapas#25)

### `env-tools` step: `runner install` flags (implicit)
**Owner:** `internal/cli/podcmd` · **Consumers:** `pixienv.AddAt` (`internal/pixienv/pixienv.go`) and the runner install in `internal/controller/jobs/build.go` (verified: `rg -n '"runner", "install"' internal`)
**Promises:** `javo runner install --to <path>` copies the platform's binary to `<path>`, where the install step finds it as `JAVO_TOOL`.
**Errors:** a non-zero exit fails the `env-tools` step, and the pod does not start.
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
**Promises:** a volume is one of three kinds: a named source (a home or a group folder, optionally read-only), an empty folder (`Limit` bounds it; nil is no limit), or files holding the values of a secret bundle (`Secret`). The `envs` volume is the second kind with a limit.
**Errors:** an executor that cannot make a kind returns an error naming the volume.
**Since:** 2026-12-02 (nebari-dev/tapas#25)

### Per-pod activation `$JAVO_ENV_DIR/activate.sh` (implicit)
**Owner:** `internal/pixienv` · **Consumers:** `pod/files/pod-user.sh`, `pod/files/javo.bashrc`, `pod/files/agents/chat-start.sh` (verified: `rg -ln 'JAVO_ENV_DIR|javo-env/activate' pod/files`)
**Promises:** a one-line file that sources the installed environment's `activate.sh`; sourcing it puts the environment's `bin` first on `PATH`, sets `CONDA_PREFIX` and runs its activation scripts. A picked environment installed beside the template's adds `JUPYTER_PATH` to it.
**Errors:** a missing or unreadable file leaves the shell without the environment; the scripts above skip it silently.
**Since:** 2026-12-02 (nebari-dev/tapas#25)

### Reserved env names (implicit)
**Owner:** `internal/model` (`reservedEnv`, `ProductEnvPrefix`) · **Consumers:** secret and env validation for apps and jobs (verified: `rg -n 'func Test.*VariablesAreReserved' internal`)
**Promises:** a person's secret or variable may not use a name the platform sets in a container: the names in `reservedEnv` (which include `PIXI_CACHE_DIR`) and anything starting with `JAVO_` or `KUBERNETES_`. `TestPlatformVariablesAreReserved` and `TestRunVariablesAreReserved` keep the list complete by reading every variable of a built pod, init containers included.
**Errors:** `EnvNameReserved`, shown on the form and by the API.
**Since:** 2026-12-02 (nebari-dev/tapas#25)

### Documented promise "first start installs; later starts reuse"
**Owner:** docs (`site/src/content/docs/architecture/index.md`, `admin/nebi.md`, `using/environments.md`, `using/index.md`, `getting-started/first-app.mdx`) · **Consumers:** users and admins (verified: `rg -n 'reuse|survive restarts' site/src/content/docs`)
**Promises:** true with `location: home`: the first start installs and later starts of any app or job with the same files reuse the install. With `location: node` every start installs again, and the docs say so.
**Errors:** none.
**Since:** 2026-12-02 (nebari-dev/tapas#25)
