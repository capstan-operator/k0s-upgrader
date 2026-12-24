---
name: writing-operators
description: Builds and refactors Kubernetes operator code with the installed operator framework: resources, Rules(), reconcile handlers, Result, controllers, services and settings. Use when adding or changing a resource, a reconcile, a controller registration, services, settings or commands.
---

# Writing Operators

## 1. Read the Installed Framework Docs

The `github.com/capstan-operator/capstan` module ships the documentation for the exact version this project builds against. Always read the guide before you use or change a framework API. Never guess from kubebuilder or controller-runtime.

```sh
.agents/skills/writing-operators/scripts/framework-path.sh
```

Start with `<framework>/docs/documentation.md` for the table of contents, or open a guide directly:

| Topic | Guide |
| --- | --- |
| Layout, configuration, services, the request | `structure.md`, `configuration.md`, `services.md`, `request.md`, `lifecycle.md` |
| Resources and rules | `resources.md`, `rules.md`, `settings.md` |
| Controllers, reconcile, results, reads | `controllers.md`, `reconciling.md`, `results.md`, `reading.md` |
| Errors, logs, events, metrics | `errors.md`, `logging.md`, `events.md`, `metrics.md` |
| Webhooks and versions | `webhooks.md`, `versions.md` |
| Console, polling, exec, time, helpers | `console.md`, `polling.md`, `exec.md`, `time.md`, `helpers.md` |
| Why an object is not ready | `debugging.md` |
| Testing | `testing.md` |
| Try an object by hand | `trying.md` |
| Format, lint and vet | `formatting.md`, `vet.md` |
| Run, deploy, upgrade | `development.md`, `deployment.md`, `upgrading.md` |
| Generated files | `scaffold/` |

For an exact signature, read the source and tests next to the guide in `<framework>`.

## 2. Generate Before You Write

```sh
capstan make:resource Postgres --group=db.acme.io --short=pg
capstan make:settings PostgresSettings
```

`make:resource` writes `api/v1/postgres.go`, `controllers/postgres/`, `tests/factory/postgres.go` and a test, and adds one line to `controllers/controllers.go`. You edit the spec and the reconcile. The generated files need no second run when the spec changes.

## 3. Resources

```go
type Postgres struct {
    operator.Resource
    Spec   PostgresSpec   `json:"spec"`
    Status PostgresStatus `json:"status"`
}

func (p *Postgres) DeepCopyObject() runtime.Object { return operator.Copy(p) }

type PostgresStatus struct {
    operator.Status
    Endpoint string `json:"endpoint,omitzero"`
}
```

`make:resource` adds one line to `Resources` in `bootstrap/app.go`:

```go
Resources: []operator.Kind{
    operator.KindOf(v1.GroupVersion, &v1.Postgres{}),
},
```

For a kind whose CRD another project ships, list `operator.KindOf(gv, &Kind{})` in `Requires`, not in `Resources`. It joins the scheme, so `Owns` and the RBAC work, and no CRD is written. `run` and `dev` fail at start when the cluster does not serve it.

A kind that a controller names and that is missing from `Resources` fails at boot, and so does `operatortest.New`. The message shows the line to add. Nothing registers itself in `init()`.

- No generated deepcopy and no `+kubebuilder:` markers. A new field needs nothing else.
- Field names come from `json` tags only. The doc comment of a field becomes its CRD description.
- Rules go in `Rules()`. The API server enforces them and the compiler checks the field names.

```go
type PostgresSpec struct {
    Version         string `json:"version,omitempty"`
    Replicas        int32  `json:"replicas,omitempty"`
    Host            string `json:"host"`
    ExporterVersion string `json:"exporterVersion,omitempty"`
}

func (s *PostgresSpec) Rules() schema.Rules {
    return schema.For(s,
        schema.Field(&s.Version, schema.In("16", "17"), schema.Default("17"), schema.Immutable()),
        schema.Field(&s.Replicas, schema.Min(1), schema.Max(3), schema.Default(1)),
        schema.Field(&s.Host, schema.Required(), schema.Pattern(`^[a-z0-9.-]+$`)),
        schema.Field(&s.ExporterVersion, schema.Semver().RequireVPrefix().NoPrerelease()),
        schema.CEL("self.replicas <= 1 || self.version == '17'", "replicas need version 17"),
    )
}
```

- For a version field use `schema.Semver()`. Use `schema.Pattern` only for a shape `Semver` cannot express. `Semver()` takes `RequireVPrefix()`, `NoPrerelease()`, `NoBuild()`, `Prerelease(re)` and `Build(re)`. `Build(re)` requires a build part after `+` that matches re: `schema.Semver().RequireVPrefix().NoPrerelease().Build(`k0s\.[0-9]+`)` accepts only `v1.30.2+k0s.0`. `NoBuild()` and `Build(re)` together fail the build. `Semver()` works on a string field only.
- A field has one pattern rule. `Pattern` and `Semver` on one field, in any mix, fail `capstan build` and the tests.
- `schema.Each(&s.Blocks, func(b *Block) schema.Rules {...})` gives rules to list items.
- A nested struct gets its own `Rules()`. `build` calls it wherever the type is used.
- `schema.Deprecated("use spec.volume.size")` marks a field you are replacing. Add the new field, read both, remove the old one in the next version.
- Optional methods on the resource: `ShortNames() []string`, `Columns() []operator.Column`, `Scope() operator.Scope` (return `operator.ClusterScoped`), `Deprecated() string`.
- `Columns()` is the full list of printer columns after NAME. Without it, a kind with conditions shows `Ready` and `Age`. Build the usual columns with `operator.ReadyColumn()`, `operator.AgeColumn()`, `operator.ReadyReason(name)` and `operator.ReadyMessage(name)`. A `Status` column from `ReadyReason("Status")` shows the reason the reconcile wrote, so pick reasons that read well there.
- `Spec.Replicas` and `Status.Replicas` turn on the scale subresource.

## 4. Controllers

`controllers/controllers.go` lists everything the operator does.

```go
func All(c *operator.Router, cfg *operator.Config) {
    c.Reconcile(postgres.Reconcile).
        Owns[appsv1.StatefulSet]().
        Owns[corev1.Service]().
        Patches[corev1.PersistentVolumeClaim]().
        Reads[corev1.Secret]().
        Watches[v1.ProviderConfig]()
}
```

| Call | Meaning |
| --- | --- |
| `Owns` | The reconcile applies it. A change runs the reconcile again |
| `Patches` | The reconcile patches objects of this kind it does not own |
| `Reads` | The reconcile reads it from the cache. A change does not run it again |
| `Watches` | The reconcile reads it. A change runs the readers of that object again |
| `Execs()` | The reconcile runs commands in pods. `build` adds `pods/exec` |
| `ReadsKind(gvk...)`, `WatchesKind(gvk...)`, `ReadsAllKinds()` | Read kinds with no Go type through `r.GetKind(gvk, name)` and `r.ListKind(gvk, labels)`. `ReadsAllKinds` reads uncached and grants cluster-wide read |
| `ReadsLogs()` | The reconcile reads pod logs with `r.Logs(pod, operator.LogTail(50))`. `build` adds `pods/log` |
| `Every(d)` | Poll when the truth lives outside the cluster |
| `Concurrency(n)` | Limit one controller. `c.Concurrency(n).Group(fn)` limits a group |
| `Finalize(fn)` | Clean up on delete. Return `operator.Release()` when done |

## 5. Reconcile

```go
func Reconcile(r *operator.Request, pg *v1.Postgres) *operator.Result {
    return operator.Apply(secret(pg), service(pg), statefulSet(r, pg))
}
```

- `Apply` sets the owner reference, fills the name, the namespace and the standard labels, prunes the owned objects it does not list, and writes `Ready` from the rollout.
- Build objects in small functions, one file each. Leave out a field that someone else manages, such as `replicas` under an HPA: `Apply` uses server-side apply.
- Write the status by setting fields on the subject. There is no `UpdateStatus()`. The framework writes the status, and `build` grants `<resource>/status`, only for kinds in `Options.Resources`. A built-in subject such as `*appsv1.Deployment` or a kind in `Requires` keeps the status its own controller writes: put `Ready` on a resource of your own.
- `operator.Labels(pg)` gives the selector labels.
- An optional part is a plain `if` on the result before it returns.

| Need | Call |
| --- | --- |
| Read an owned object | `r.Owned[appsv1.StatefulSet]()` |
| Read other objects | `r.Get[T](name)`, `r.List[T](labels)`, `r.Exists[T](name)` |
| Require an object the spec points to | `r.Require[T](name)`, missing sets `Ready` false and runs again when it appears |
| Read across namespaces | `r.Get[T](name, operator.In(ns))` |
| Read every namespace | `r.List[T](labels, operator.InAllNamespaces())`: `List`, `ListBy` and `ListKind` read every watched namespace, `Get` refuses it |
| Not ready on purpose | `operator.NotReady("Reason", err)` retries with backoff. `operator.NotReady("Reason", "format %s", arg)` waits for a change |
| Unexpected failure | `operator.Fail(err)` |
| Override `Ready` | `result.Ready("Reason", "format")` |
| Patch objects you do not own | `result.Patch(objs...)` or `operator.Patch(objs...)`. Each subject patches with its own field manager, so two subjects keep each other's keys |
| Keep unlisted objects | `result.Keep()` |
| Come back later, change nothing | `operator.RequeueAfter(d)` |
| Object that outlives the subject | `operator.ApplyDetached(obj)` |
| Delete an object you do not own | `operator.Delete(obj).Release()` |
| Record an event | `result.Event(operator.Normal, "Resized", "storage grew to %s", size)` |
| Run a command in a pod | `r.Exec(pod, container, "pg_isready")` |
| Spec changed since the last run | `r.HasSpecChanged()`, `r.IsReady()` |
| Why an object is not ready | Run `capstan explain <kind>/<name>` first. It shows the reads, the applied and pruned objects, how `Ready` was computed, the errors and the next requeue |

Only `Apply` prunes. `operator.Apply()` with no objects deletes every owned object. A result without `Apply` writes the status and nothing else. A `NotReady` override stops pruning. A kind you `Reads` or `Patches` must be declared on the controller first.

A cluster-scoped subject has no namespace to give: set `Namespace` on every namespaced object it applies.

Secret values read or written in a run are replaced by `[redacted]` in conditions, events and logs. Use `operator.Redact(ctx, value)` for a value from an SDK that does not use the framework HTTP client.

Use `slog.InfoContext(r, ...)` to log. Read the clock with `date.Now(r)`. Count with `operator.Counter`, `operator.Gauge` and `operator.Histogram`.

## 6. Services and Settings

`services/services.go` builds `Services` once from the environment.

```go
func New(env *operator.Env, app *operator.App) Services {
    return Services{
        Buckets: httpclient.BaseURL(env.String("BUCKETS_URL", "")),
        Timeout: time.Duration(env.Int("BUCKETS_TIMEOUT", 10)) * time.Second,
    }
}

resp, err := services.From(r).Buckets.Get(r, "/buckets/"+b.Status.ID)
```

- `Env` has `String`, `Int`, `Bool`, `Duration` and `File`. A bad value stops the operator at start. Keep `.env.example` in step with the keys `New` reads.
- Use the `httpclient` package for outside calls so tests can fake them.
- `Options.Configure` edits framework settings such as `cfg.Controllers.Concurrency`. Prefer env for the rest.
- Settings an admin changes live use `capstan make:settings`. The kind ends in `Settings`, has one object named `cluster`, and is read with `r.Require[v1.PostgresSettings]("cluster")`. Env is for endpoints and credentials, the settings kind is for images, intervals and flags.

## 7. Console Commands and Schedule

A command has `Name()`, `Description()` and `Run(ctx, c *console.Console) error`. Add it to `commands.All`. Schedule tasks in `commands/schedule.go`:

```go
s.Call("scan-usage", usage.Scan).Cron("*/5 * * * *").WithoutOverlapping()
```

## 8. Expressive Go

A call site reads as a sentence that states the intent. The code under it stays plain Go: no reflection of your own, no `init()`, no globals.

Design from the call site. Say the behavior in one sentence, write the call you wish existed, then write the smallest code that makes it true. Read it aloud and cut every word that adds nothing.

### The grammar of a handler

| Part | Here | Example |
| --- | --- | --- |
| Subject | The result constructor | `operator.Apply(...)`, `operator.NotReady(reason, errOrFormat, args...)`, `operator.Fail(err)` |
| Refiners | Methods on `*operator.Result`, no side effects | `.Ready(...)`, `.Patch(...)`, `.Keep()`, `.RequeueAfter(d)` |
| Terminal | The framework, after the handler returns | Writes, prunes, status, events |
| Predicate | A named function or method returning `bool` | `isRunning(machine)`, `pg.Spec.HasPasswordSecret()` |

A handler returns `*operator.Result`, not `error`. An error travels in the result: `operator.NotReady("Reason", err)` or `operator.Fail(err)`. A webhook returns `error`.

`r` is the context. Pass `r` wherever a function needs `ctx`: `services.From(r)`, `date.Now(r)`, `client.Get(r, id)`.

The context carries the app, and the app carries what `services.New` built once: the clock, the metrics registry, `Services`. That is why `services.From(r)` reads app-wide values from a context, where plain Go keeps context values for request data. Never add your own values to the context. Put a new dependency in `Services`, build it in `services.New`, and read it with `services.From(r)`.

### Words

Use each word with one meaning in the whole project.

| Word | Meaning |
| --- | --- |
| `Owns`, `Reads`, `Watches`, `Patches` | What a controller declares |
| `Apply`, `Patch`, `Keep` | What a result writes |
| `Require` | Read an object, or stop as not ready |
| `NotReady`, `Fail` | The outcome |
| `Is`, `Has`, `Can` | Predicates |
| `Of` | Build a value from parts: `operator.KindOf(...)` |
| `With`, `Without` | Optional extras, test options |
| `For` | Scope to a subject: `limits.For(plan)` |

### Rules

- Plain handler functions, early returns, domain names, no speculative layers.
- Group a kind's files under `controllers/<kind>/`: `reconcile.go` first, then one lowercase builder per object, named after it: `statefulSet(pg)`.
- A plain `if` before `.When`. Use `.When` and `.Scope` only to keep a chain or share a piece.
- Read a chain to its end. `NotReady` wins over `.Ready` on the same result, so `.Ready` after `NotReady` is a bug: the framework fails the test and logs a warning in production. `NotReady(reason, nil)` fails the same way. Return early instead.
- A check used twice becomes a named predicate: `if makesOwnPassword(pg)`, not `pg.Spec.PasswordSecret == ""` in two files.
- No magic strings. A string field with a fixed set of values gets a type, constants, predicates, and a rule built from the same constants:

  ```go
  type Direction string

  const (
      Ingress Direction = "ingress"
      Egress  Direction = "egress"
      Both    Direction = "both"
  )

  func (d Direction) BlocksEgress() bool { return d == Egress || d == Both }

  schema.Field(&s.Direction, schema.In(Ingress, Egress, Both))
  ```

- Condition and event reasons are constants in the controller package, shared by the tests: `ReasonPaused`. One reason, one cause. Never reuse a reason the framework writes, such as `Provisioning`.
- Declare each wire value once: Secret keys, patterns, defaults.
- A function named like a builder (`lostError`, `waitPending`) only builds. A change to the subject gets its own name: `markLost(bucket)`.
- No bare `bool` or `nil` arguments. Use a named function or an option: `tests.WithAPI(fake)`, not `tests.WithAPI(fake, nil)`.
- Time comes from `date.Now(r)`, never `time.Now()`, in code that decides something. A test that sets a duration to zero to avoid the clock means the clock is not injected. Latency metrics may use the wall clock.
- Comments only as doc comments on API types and fields. Never narrate code.

### Lists and steps

- Use the standard `slices`, `maps`, `cmp` and `iter` packages first. Join lists with `slices.Concat(a, b)`, compare with `slices.Equal`.
- Pass a named function, not an inline closure, when the name says the intent: `slices.DeleteFunc(claims, isBound)`.
- A step that can fail: a plain loop. Return `operator.Fail(err)` at the first error, or gather the errors and, when there are any, return `operator.Fail(errors.Join(errs...))`. See `reconciling.md`, "Steps that can fail".
- A remote or paged source: an `iter.Seq2[T, error]`, read with `range`.

### Clients, fakes and metrics

- An API client is built once in `services.New` from `app.HTTP()`, with its base URL and token. Each method is one verb that takes `r` or `ctx`: `api.FindOrCreate(r, key, spec)`. Wire types stay private and are checked where they enter.
- Errors from a client are typed and read with `errors.Is` and `errors.AsType`: `ErrNotFound`, `APIError.Transient()`.
- A fake implements the small interface its consumer defines and lives next to it. A test builds it with literal data. Set failures with typed operations, not public `bool` fields or method-name strings: `fake.FailOn(api.OpGet, err)`.
- Declare a metric at package level: `var syncs = operator.Counter(name, help, labels...)`. The declaration only describes it. Record with the context: `syncs.With(r, es.Namespace, "ok").Inc()`. Each app, and each test cluster, then keeps its own values. Never register metrics in `init()` or keep your own map of label values.
- A series stays until you remove it. When the object behind a series is gone, remove it in the finalizer with `Delete(r, labels...)`, the same values as `With`. A series shared by other objects, such as one labelled by issuer, goes only with the last of them. See `metrics.md`, "Removing a series".

### Generic methods (Go 1.27)

Methods can declare type parameters, so typed getters read well: `r.Owned[appsv1.StatefulSet]()`, `r.Get[corev1.Secret](name)`. Let inference fill type arguments when an argument carries the type. Interfaces cannot have generic methods: keep interfaces small and non-generic.

### Before you finish

- Never write a manifest by hand to try a kind. Run `capstan apply <Kind> <name> --set field=value`: it checks the rules, applies the object and waits for `Ready`. Use `--save samples` for objects to commit. See `trying.md`.
- After a change run `capstan fmt`, `capstan vet`, `capstan test` and `capstan build --out=deploy`. `capstan vet` reports a client write, `time.Now`, a `go` statement or a printed Secret value inside a handler. `capstan fmt` runs `go fix` and `golangci-lint` with the `.golangci.yml` of the project. CI runs the same checks, so fix every finding.
- Read the call sites you wrote aloud. Each should name its subject, its refiners and its outcome, with no filler words.
