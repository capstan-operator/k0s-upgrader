---
name: testing-operators
description: Writes focused tests for operators with operatortest: reconcile tests without a cluster, feature tests against a test API server, factories, fakes and fluent assertions. Use when adding or updating tests under tests/ or next to a controller.
---

# Testing Operators

Read the exact helpers in the installed framework: `operatortest/` in the path printed by `.agents/skills/writing-operators/scripts/framework-path.sh`. Its `_test.go` files show each assertion in use.

## Philosophy

- Test your operator, never the framework. Assume the reconcile loop, pruning, owner references and `Ready` computation work.
- Lead with reconcile tests that need no cluster. Add a cluster test for each journey that needs real watches, webhooks or the API server.
- Name each test as a sentence that states the behavior: `TestANewSecretHoldsA32CharacterPasswordThatDiffersEachTime`.
- Do not write tautological tests, such as a test that repeats the code it checks.
- Verify changes with real tests, not throwaway scripts.
- Create objects to try by hand with `capstan apply <Kind> <name> --set field=value`, not hand-written YAML. Saved objects land in `bin/apis`. Add `--save samples` for the ones to commit. See `trying.md` in the framework docs.

## 1. Factories

`tests/factory/<kind>.go` returns a valid object after applying modifiers. `make:resource` writes it. Add every field the rules require.

```go
func Postgres(modify ...func(*v1.Postgres)) *v1.Postgres {
    pg := &v1.Postgres{Name: "orders", Spec: v1.PostgresSpec{Version: "17", Replicas: 1}}
    for _, m := range modify {
        m(pg)
    }

    return pg
}
```

Put modifiers next to the factory as named functions, so a test reads as a sentence. Never write the same inline closure in two tests.

```go
func WithStorage(size string) func(*v1.Postgres) {
    return func(pg *v1.Postgres) { pg.Spec.Storage = resource.MustParse(size) }
}

pg := factory.Postgres(factory.WithStorage("20Gi"), factory.Paused())
```

Setup that repeats across tests becomes a helper that calls `t.Helper()`: `createExpandableClaim(cluster, "data-orders-0", "10Gi")`. Compare lists with `slices.Equal`, not index by index.

## 2. Reconcile Tests Without a Cluster

Put them next to the controller in `controllers/<kind>/reconcile_test.go`.

```go
outcome := operatortest.Reconcile(t, postgres.Reconcile, factory.Postgres(),
    operatortest.WithServices(&services.Services{}))

sts := outcome.Applied[appsv1.StatefulSet]("orders")
if got := len(outcome.Result.Applied()); got != 3 {
    t.Fatalf("applied %d objects, want 3", got)
}
```

| Option | Use |
| --- | --- |
| `WithOwned(objs...)` | Objects that already exist for the subject. `Reconcile` only |
| `WithObjects(objs...)` | Other objects the reconcile reads. `Reconcile` only |
| `WithServices(&services.Services{...})` | The services the handler reads with `services.From(r)` |
| `WithHTTP(client)` | An HTTP client for the run |
| `WithNow(t)` | A fixed clock |
| `WithExec(command, output)` | A canned answer for `r.Exec` |

`Outcome` has `Applied[T](name)`, `Patched[T](name)`, `Pruned[T]()`, `RequeueAfter()`, `Released()`, `Events()`, `AssertReady(reason)` and `AssertNotReady(reason)`. `Result.Readiness()` returns a `*metav1.Condition`. Use the two asserts instead of reading `Result.Readiness()` field by field: `outcome.AssertNotReady(postgres.ReasonPaused)`. `operatortest.Reconcile` takes `operatortest.ReconcileOption` and `operatortest.New` takes `operatortest.Option`, so the compiler refuses an option the function would ignore. `Env`, `WithServices`, `WithContext`, `WithHTTP`, `WithNow`, `WithExec` and `WithLogs` fit both. `Timeout`, `WithMember` and `WithExtraNamespace` fit `New` only. A helper that forwards options to `Reconcile` takes `...operatortest.ReconcileOption`. Call a webhook handler directly with `operator.NewRequest(obj).Reading(objs...)`.

## 3. Feature Tests Against a Test API Server

Put them in `tests/feature/` (`package feature_test`). `tests.New(t)` boots `bootstrap.Options()` against a real API server. Each test gets its own namespace.

```go
cluster := tests.New(t)

cluster.Create(factory.Postgres())

cluster.AssertExists[appsv1.StatefulSet]("orders")
cluster.Update[v1.Postgres]("orders", func(pg *v1.Postgres) { pg.Spec.Replicas = 2 })
cluster.AssertThat[appsv1.StatefulSet]("orders", "2 replicas", func(s *appsv1.StatefulSet) bool {
    return *s.Spec.Replicas == 2
})
```

| Need | Call |
| --- | --- |
| Create, read, change, delete | `Create`, `Get[T]`, `Update[T]`, `UpdateStatus[T]`, `Delete[T]` |
| Wait for a state | `AssertExists[T]`, `AssertMissing[T]`, `AssertThat[T](name, what, fn)` |
| Ready | `AssertReady[T](name, reason)`, `AssertNotReady[T](name, reason)` |
| The operator handled the last change | `AssertReconciled[T](name)` |
| Other conditions and events | `AssertCondition[T](name, "Type", metav1.ConditionTrue, "Reason")`, `AssertEvent(name, operator.Normal, "Reason")` |
| What a reconcile read, applied and pruned | `cluster.Operator().Explain[T](name)`, `cluster.Operator().AssertTrace[T](name, what, check)` |
| Rules and webhooks refuse | `AssertCreateRejected(obj, text)`, `AssertUpdateRejected[T](name, text, change)` |
| Metrics | `Operator().AssertMetric("postgres_backups_total", 1)`, `Operator().AssertNoMetric("bucket_used_bytes")` after `Delete` |
| Commands | `Operator().Command("about").AssertSuccess().AssertRow("Name", "app")` |
| Clock | `FreezeTime()`, `Travel(d)`, `TravelTo(time)` |
| Pod logs | `Pod("postgres-0").Logs("ready")` |
| Pod commands | `Pod("postgres-0").Answers("pg_isready", "accepting connections")` |
| Outside systems | `http, fake := operatortest.HTTP(t)`, then `fake.Respond(...)` and `fake.AssertSentCount(1)` |

Assertions poll until the state holds or the timeout ends. Never sleep. To wait until the operator saw a spec change before you change something else, use `AssertReconciled[T](name)`. Raise the timeout with `operatortest.Timeout(d)`, an option of `operatortest.New`. Create the objects a feature test reads with `cluster.Create`, not an option. A member cluster has the same calls: `cluster.Member(name).Create(obj)`.

## 4. Services in a Test

Each test builds its own `Services`. Replace a field before the first request:

```go
services.From(cluster.Operator().Context()).Buckets = httpclient.BaseURL(server.URL)
```

Set environment with `tests.New(t, operatortest.Env(map[string]string{"KEY": "value"}))`.

## 5. Rules and Webhooks

- A refused object belongs in `AssertCreateRejected`. The same assertion covers `Rules()`, CEL and webhooks, because all of them run in the test API server.
- Test a conversion with `operatortest.AssertRoundTrip[v2.Postgres](t, factory.Postgres())` in `api/v1/conversion_test.go`.
- `operatortest` copies every registered resource on boot and fails when the copy is not equal and independent. Do not write that test again.

## 6. Running

```sh
capstan test
capstan test ./tests/feature --filter TestAPostgresCreatesItsSecret
capstan test --coverage --parallel 2
capstan test ./... -- -race -count=1
```

`capstan test` runs `go test` and prints one line for each package, a table of passed, failed and skipped tests, and the five slowest tests. A failure prints the output of the failing tests only. `--filter` is `go test -run`, `--parallel` is `go test -p`, and everything after `--` goes to `go test`. Package paths come first and default to `./...`.

`capstan test` downloads the API server binaries before the first cluster test. Set `KUBEBUILDER_ASSETS` to use a folder you already have. `go test ./...` also works. Run it with `-count=1` to skip the test cache.
