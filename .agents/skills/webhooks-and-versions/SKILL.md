---
name: webhooks-and-versions
description: Adds admission webhooks (Validate, Mutate), webhooks on built-in kinds, new API versions with conversion, and storage migration to an operator. Use when adding or changing c.Validate, c.Mutate, make:version, conversion functions, deprecations or capstan migrate.
---

# Webhooks and API Versions

Read the exact API in the installed framework: `webhook.go`, `conversion.go`, `migrate.go` and `scaffold/` in the path printed by `.agents/skills/writing-operators/scripts/framework-path.sh`.

## 1. Webhooks

Register them in `controllers/controllers.go`. The kind comes from the handler.

```go
c.Mutate(postgres.PinImage)
c.Validate(postgres.RequirePasswordSecret)
```

For each create or update the order is: `schema.Default`, `c.Mutate`, `Rules()` and CEL, `c.Validate`, store, then the reconcile from the watch. A webhook runs on create and update unless you choose the operations. Clean up after a delete in `.Finalize` on the controller.

- Mutate handlers run in the order of their lines, and each one sees the changes of the one before. They have the signature `func(r *operator.Request, obj *v1.Postgres)`.
- Validate handlers all run, and the user gets every error in one message. They have the signature `func(r *operator.Request, obj, old *v1.Postgres) error`. `old` is nil on create.
- Refuse a field with `operator.Invalid("spec.passwordSecret", "Secret %s does not exist", name)`.
- Put in `Rules()` everything that does not read the cluster. Use `Validate` only when it must read the cluster with `r.Exists`, `r.Get` or `r.Require`.
- Use `Mutate` for a value that must follow a setting an admin changes, such as the image from a settings kind. `schema.Default` is fixed in the CRD by `build`.
- A webhook that reads other kinds declares them with `.Reads[corev1.Secret]()` on the webhook.

### Operations, requester and deletes

```go
c.Validate(postgres.RejectTakenName).OnCreate()
c.Validate(postgres.RecordDeleteRequest).OnDelete()
```

- Choose the operations with `.OnCreate()`, `.OnUpdate()` and `.OnDelete()`. Combine them: `.OnCreate().OnDelete()`. With none, the handler runs on create and update, and never sees a delete.
- `c.Mutate` takes `.OnCreate()` and `.OnUpdate()` only. `.OnDelete()` on a Mutate fails `capstan build` and the startup.
- On delete, `obj` is nil and `old` is the object the API server will remove. Return an error to refuse the delete. A delete webhook decides whether the delete may start. Cleanup stays in `.Finalize`.
- A handler on several operations reads `r.Operation()`: `admissionv1.Create`, `admissionv1.Update` or `admissionv1.Delete`.
- `r.User()` is who sent the request: `Username`, `Groups`, `UID`, `Extra`. It is empty outside a webhook.
- Record the requester with `r.Event(operator.Normal, "DeleteRequested", "%s asked to delete %s", r.User().Username, old.Name)`. The framework also writes one log line for each event. Events expire and go with the object. The cluster audit log is the long-term record.
- `r.DryRun()` is true for `--dry-run=server`. The framework drops events and their log lines on a dry run. Guard any other record you keep with `if !r.DryRun()`.
- The deployed webhook fails closed on the operator's own kinds: when the operator is down, deletes of those kinds are refused. A stopped `capstan dev` removes its webhook configurations, so deletes pass.
- A namespace delete and the garbage collector call the webhook as a controller service account, such as `system:serviceaccount:kube-system:namespace-controller`. The person is only in the cluster audit log. The event then goes to the operator namespace, because a namespace that is being deleted accepts no events.
- Test a delete with `cluster.Delete[v1.Postgres]("orders", operatortest.By("ada@acme.io", "admins"))`, then `cluster.AssertEventMessage("orders", operator.Normal, "DeleteRequested", "ada@acme.io asked")`. `cluster.AssertDeleteRejected[v1.Postgres]("orders", "still has", operatortest.By(...))` checks a refusal. `operatortest.DryRun()` sends a dry run.

## 2. Webhooks on Built-in Kinds

```go
c.Mutate(sidecar.Inject).WhereLabel("sidecar.acme.io/inject", "true")
```

```go
func Inject(r *operator.Request, pod *corev1.Pod) {
    if kube.HasContainer(pod, "proxy") {
        return
    }
    pod.Spec.Containers = append(pod.Spec.Containers, corev1.Container{Name: "proxy", Image: services.From(r).ProxyImage})
}
```

- A webhook on a built-in kind needs a selector: `WhereLabel(key, value)` or `WhereNamespaceLabel(key, value)`. Several `Where...` calls must all match. `capstan build` fails without one.
- Put it in its own package, such as `controllers/sidecar/`, plus one line in `controllers.go`.
- Built-in kinds let objects through when the operator is down (they fail open). Your own kinds are refused. The operator's own namespace is always left out, so it can start its own Pods.
- Use the `kube` helpers: `HasContainer`, `Container`, `HasLabel`, `HasAnnotation`, `IsDeleting`, `PodReady`, `Env`, `SetEnv`.
- Webhooks need 2 or more replicas and port `9443`. The framework makes and renews its own certificate. No cert-manager.

## 3. Evolve Without a New Version

- Add a field with a default: `schema.Field(&s.Backups, schema.Default(true))`. Existing objects get the default.
- Rename a field: add the new one, mark the old one with `schema.Deprecated("use spec.volume.size")`, read both in the reconcile, remove the old one in the next version.
- Run `capstan build --out=deploy`. It prints each file it changed. It compares the schema with `api/<version>/schema.json` and fails when a field is removed, renamed or changes type in the same version.

## 4. Add a Version

```sh
capstan make:version v2 Postgres
```

| File | What the command does |
| --- | --- |
| `api/v2/postgres.go`, `api/v2/groupversion.go` | Writes a copy of the newest version |
| `api/v1/conversion.go` | Writes empty `ToV2` and `FromV2` |
| `bootstrap/app.go` | Adds the v2 kind to `Resources`, and `operator.Converts(v1.ToV2, v1.FromV2)` to `Conversions` |
| `api/v1/conversion_test.go` | Writes a round-trip test |

The bootstrap lists both versions and the conversion. Nothing registers itself in `init()`:

```go
Resources: []operator.Kind{
    operator.KindOf(v1.GroupVersion, &v1.Postgres{}),
    operator.KindOf(v2.GroupVersion, &v2.Postgres{}),
},

Conversions: []operator.Conversion{
    operator.Converts(v1.ToV2, v1.FromV2),
},
```

A conversion that names a kind outside `Resources` stops the operator at start, and so does a kind with two versions and no conversion.

`v2` becomes the stored version and the hub. Older versions convert only to the hub. Fill in only what you changed:

```go
func ToV2(in *Postgres, out *v2.Postgres)   { out.Spec.Storage.Size = in.Spec.Storage }
func FromV2(in *v2.Postgres, out *Postgres) { out.Spec.Storage = in.Spec.Storage.Size }
```

- Fields with the same JSON name are copied for you. A `v2` field that `v1` cannot hold is kept in an annotation.
- A conversion cannot fail and reads nothing from the cluster.
- The controller keeps working on `v1`: the API server converts to the version the operator watches. Move `controllers/<kind>` to `v2` when it needs the new fields.
- Mark an old version with `func (p *Postgres) Deprecated() string { return "db.acme.io/v1 is deprecated, use v2" }`. `kubectl` prints it.
- With two versions `capstan build` sets the conversion webhook in the CRDs. Run 2 or more replicas, as `capstan about` says.

## 5. Test and Migrate

```go
func TestPostgresSurvivesARoundTripThroughV2(t *testing.T) {
    operatortest.AssertRoundTrip[v2.Postgres](t, factory.Postgres())
}
```

A field moved in `v2` and forgotten in `ToV2` fails this test.

After the new version is deployed, rewrite the stored objects, then stop serving the old version:

```sh
capstan migrate
```

`migrate` needs the CRDs installed and a cluster in the current kubeconfig.

## 6. Settings Kinds

`capstan make:settings PostgresSettings` writes a cluster-scoped kind with one object named `cluster`. Add fields and `Rules()` to its spec. `capstan build` writes `deploy/settings/cluster.yaml`. Read it in a reconcile or a webhook with `r.Require[v1.PostgresSettings]("cluster")`.
