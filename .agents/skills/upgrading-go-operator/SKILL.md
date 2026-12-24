---
name: upgrading-go-operator
description: Upgrades an operator application to a newer release of the operator framework, refreshes the skills from the starter, finds the breaking changes the compiler and the tests report, and refreshes the generated manifests. Use when asked to upgrade, update or bump the operator framework module.
---

# Upgrading the Operator Framework

Follow these steps in order.

## 1. Record the Current Version

```sh
go list -m -f '{{.Version}}{{if .Replace}} (replaced by {{.Replace.Path}}){{end}}' github.com/capstan-operator/capstan
```

Without a `require`, the module comes from `go.work` or a `replace` to a framework checkout. Note which one before you change anything.

## 2. Upgrade the Module

If `go.mod` has a `require github.com/capstan-operator/capstan` with no `replace`, bump it and tidy:

```sh
go get github.com/capstan-operator/capstan@latest
go mod tidy
```

If `go.mod` or `go.work` points at a local framework checkout, do not overwrite it. Update the checkout instead, for example with `git pull` in that folder, then continue.

Confirm the version:

```sh
go list -m -f '{{.Version}} {{.Dir}}' github.com/capstan-operator/capstan
```

## 3. Refresh the Skills

The skills under `.agents/skills/` come from the starter, which follows the latest framework. Replace them with the current ones after every upgrade:

```sh
tmp=$(mktemp -d)
curl -fsSL https://github.com/capstan-operator/starter/archive/HEAD.tar.gz | tar -xz -C "$tmp" --strip-components=1
rm -rf .agents/skills
cp -R "$tmp/.agents/skills" .agents/skills
rm -rf "$tmp"
git diff --stat .agents/skills
```

Read `git diff .agents/skills`. A rule this project added on purpose is not in the starter: put it back, and keep it in a separate section so the next refresh shows it. Follow the new skills for the rest of the upgrade, because they describe the new APIs.

## 4. Read What Changed

Open the installed framework folder from `.agents/skills/writing-operators/scripts/framework-path.sh`. Read `docs/upgrade.md` there when it exists, and the git history or release notes of the checkout. Work through the sections newer than the starting version, oldest first.

When no upgrade notes exist, rely on the compiler, `capstan fmt` and the tests: they show each changed API. Read the framework source and its tests for the new signature before you change a call.

## 5. Apply the Changes

1. Run `go build ./...` and fix each error in `bootstrap/`, `api/`, `controllers/`, `services/`, `commands/` and `tests/`.
2. Skip anything that does not apply to this application.
3. Review changed defaults against `bootstrap/app.go`, `.env.example` and the Deployment: environment keys, ports, replicas, leader election.

## 6. Refresh the Manifests

```sh
capstan build --out=deploy
git diff deploy
```

`build` prints each file it created, updated or removed, and `deploy is up to date` when nothing changed.

Read the diff. A new CRD field, a new rule or a new permission is expected. A removed field is a breaking change: the guard in `build` fails on it, so fix the cause and do not change `schema.json`.

Apply new CRDs before you roll out the new image: `kubectl apply --server-side -f deploy/crds`.

## 7. Verify

```sh
capstan fmt
capstan vet
capstan test ./... -- -count=1
capstan build --out=deploy
go run . about
```

`capstan fmt` runs `go fix` and `golangci-lint` with `.golangci.yml`. Without `golangci-lint` on `PATH`, also run `go vet ./...`. Fix every failure until all of them pass.

## 8. Summarize

Report:
- The version upgraded from and to.
- Each change that applied and the files you updated.
- What changed in `.agents/skills/`, and any project rule you put back.
- Changes in `deploy/` that need a rollout step, such as CRDs to apply first.
- The results of `capstan fmt`, `capstan vet`, `capstan test` and `capstan build --out=deploy`.
