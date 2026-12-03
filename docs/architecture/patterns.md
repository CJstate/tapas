# Patterns

Patterns the code follows, confirmed by the maintainers. A change that breaks one says why.

### Executor-specific config sections are refused under other executors
`internal/config/executor.go` `misplaced()` rejects a section that belongs to one executor when another is configured, naming the key. A new Kubernetes-only setting is added there, with a test in `executor_test.go`.
**Confirmed:** 2026-12-02 (nebari-dev/tapas#25)

### `values.yaml` comments are the user-facing reference
The comments in `deploy/helm/javo/values.yaml` are rendered raw into the docs site (`site/src/content/docs/reference/helm-values.mdx`). A new value gets a comment written for the person who sets it.
**Confirmed:** 2026-12-02 (nebari-dev/tapas#25)

### Unit tests are table-driven with behaviour-named test functions
A function with several cases is tested with a table of named cases, and the test function's name says the behaviour it checks.
**Confirmed:** 2026-12-02 (nebari-dev/tapas#25)

### pixienv tests run the real install script against a stand-in machine
The tests in `internal/pixienv` run the script the install step runs, with stand-ins for pixi and the pod's folders, instead of checking its text.
**Confirmed:** 2026-12-02 (nebari-dev/tapas#25)

### Data a pod needs from the controller travels in its spec
Files and settings an init step needs go in the pod spec as environment variables, sized below `pixienv.MaxEncoded`, so no extra object or permission is needed in an app's namespace.
**Confirmed:** 2026-12-02 (nebari-dev/tapas#25)

### `internal/config` depends only on `model`, `podspec` and `backup/restic`
Wiring to other packages happens in `servercmd`, as `environmentOptions` does. Check with `go list -f '{{join .Imports "\n"}}' ./internal/config`.
**Confirmed:** 2026-12-02 (nebari-dev/tapas#25)

### Env vars the platform sets in pods use the reserved `JAVO_` prefix
Variables the platform sets use `model.ProductEnvPrefix`, and each one is reserved so a person's own variable cannot replace it (`model/secret.go`). New platform names use `TAPAS_` and are reserved one by one in `reservedEnv`, not as a prefix.
**Confirmed:** 2026-12-02 (nebari-dev/tapas#25)

### Label and annotation keys are `model.Group + "/x"` constants with a comment naming who reads them
Keys live in `internal/model/labels.go`, and the comment on each says which component reads it.
**Confirmed:** 2026-12-02 (nebari-dev/tapas#25)

### Errors wrap with `fmt.Errorf("what: %w", err)`
Errors a person sees come from the reasons catalog (`internal/reasons/catalog.go`), not from a wrapped Go error.
**Confirmed:** 2026-12-02 (nebari-dev/tapas#25)
