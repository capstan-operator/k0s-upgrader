# k0s-upgrader

Upgrade k0s clusters through autopilot from a single custom resource. Built with [Capstan](https://capstan-operator.github.io/).

You write the k0s version you want. The operator reads the cluster, checks the move is safe, and creates the autopilot `Plan` that does the work.

## Custom resource

```yaml
apiVersion: k0s.capstan-operator.github.io/v1alpha1
kind: K0sUpgrade
metadata:
  name: cluster
spec:
  version: v1.34.3+k0s.0
  window: {start: "03:00", duration: 2h, timeZone: Europe/Paris}
  paused: false
  targets:
    workers:
      discovery: {selector: {labels: '!node-role.kubernetes.io/control-plane'}}
      limits: {concurrent: 1}
```

Only `spec.version` is required. The other fields are optional. The file is `samples/k0supgrade.yaml`, and CI checks it against the CRD.

| Field | Default | Meaning |
|---|---|---|
| `spec.version` | none | The k0s version to run. |
| `spec.window.start` | none | Time of day when the window opens, `HH:MM`, 24 hours. |
| `spec.window.duration` | none | How long the window stays open, such as `2h`. Above 0 and at most `24h`. A window may cross midnight. |
| `spec.window.timeZone` | `UTC` | IANA time zone name. |
| `spec.paused` | `false` | When `true`, the operator creates and deletes no Plan. |
| `spec.targets.controllers.discovery` | every controller | Which controllers to upgrade. Controllers always upgrade one at a time. |
| `spec.targets.workers.discovery` | selector `!node-role.kubernetes.io/control-plane` | Which workers to upgrade. |
| `spec.targets.workers.limits.concurrent` | `1` | How many workers upgrade at the same time. At least 1. |

A discovery has the same shape as in the autopilot Plan. Set `static.nodes` (a list of node names) or `selector` (`labels` and `fields`), not both.

Outside the window, or when paused, the operator creates and deletes no Plan. A Plan that already runs is not stopped. `Progressing` is False with reason `Scheduled` or `Paused`, and `Ready` is False with the same reason. The `Scheduled` message gives the next start, such as `starts at 03:00 Indian/Mauritius`, and the operator wakes up then. An unknown time zone gives `Ready` False with reason `Misconfigured`.

`K0sUpgrade` is cluster-scoped. `kubectl get k0supgrade` shows `Status` (the reason of `Ready`), `Progress`, the wanted version, the lowest version that runs, and the age.

## What it does

1. It finds the lowest `status.k0sVersion` of all `ControlNode` objects. This is `status.version`.
2. It finds the lowest kubelet minor version of all `Node` objects.
3. It decides:

| Case | Ready | Reason |
|---|---|---|
| Wanted version equals the running one | True | `Done` |
| Window closed | False | `Scheduled` |
| `spec.paused` is true | False | `Paused` |
| Wanted version is lower than the running one | False | `Blocked` (downgrade) |
| Wanted minor is more than one above the lowest kubelet minor | False | `Blocked` (minor skip) |
| The wanted version does not parse, or the window is invalid | False | `Misconfigured` |
| No `ControlNode` reports a version | False | `Unknown` |
| Otherwise, a Plan named `autopilot` is created and runs | False, `Progressing` True | `Upgrading` |

The autopilot Plan state for the wanted version gives the reason:

| Plan state | Reason |
|---|---|
| `SchedulableWait`, `Schedulable` | `Upgrading` |
| `Completed` | `Done` when the versions match |
| `Warning` (pre-update check failed) | `Blocked` |
| `IncompleteTargets`, `Restricted` | `Misconfigured` |
| `ApplyFailed`, `MissingSignalNode`, `InconsistentTargets` | `Failed` |

The message of `Failed` and `Misconfigured` names the Plan state and the first node in state `SignalMissingNode`, `SignalMissingPlatform` or `SignalApplyFailed`. `status.progress` is the number of completed nodes out of all targets, such as `2/4`, while a Plan for the wanted version exists.

By default the Plan upgrades one controller at a time, then one worker at a time. It uses the k0s release binaries for `linux-amd64` and `linux-arm64`.

A Plan in an error state is not retried. Delete the `autopilot` Plan to try again. A completed Plan, or a Plan for another version, is deleted before the new one is created.

The operator watches `ControlNode`, `Node` and `Plan` objects, so it reacts to changes. It also polls every minute while an upgrade runs.

## Install

With Helm:

```bash
helm install k0s-upgrader oci://ghcr.io/capstan-operator/charts/k0s-upgrader --namespace k0s-upgrader --create-namespace
```

The chart in `chart/` installs the CRD, the RBAC and the Deployment. The image is `ghcr.io/capstan-operator/k0s-upgrader`.

Without Helm, build the manifests and apply them:

```bash
capstan build --out=deploy --image=ghcr.io/capstan-operator/k0s-upgrader:latest
kubectl create namespace k0s-upgrader
kubectl apply --server-side -f deploy/crds
kubectl apply --server-side -f deploy/rbac
kubectl apply --server-side -f deploy/operator
```

## Renovate

Renovate can bump `spec.version` when k0s releases:

```json
{
  "customManagers": [
    {
      "customType": "regex",
      "managerFilePatterns": ["/k0supgrade.*\\.ya?ml$/"],
      "matchStrings": ["version: (?<currentValue>v\\d+\\.\\d+\\.\\d+\\+k0s\\.\\d+)"],
      "depNameTemplate": "k0sproject/k0s",
      "datasourceTemplate": "github-releases",
      "versioningTemplate": "regex:^v(?<major>\\d+)\\.(?<minor>\\d+)\\.(?<patch>\\d+)\\+k0s\\.(?<build>\\d+)$"
    }
  ]
}
```

## Develop

Install [mise](https://mise.jdx.dev/), then run:

```sh
mise install
```

This installs Go, golangci-lint, pre-commit, helm, kubeconform, yq and jq, and sets up the git hooks. Commits run the format, vet, tidy and lint checks. Pushes run the tests, then the chart checks.

```bash
capstan test
capstan build --out=deploy
```

After you change the API types, copy `deploy/crds` into `chart/crds`.

`scripts/check-chart.sh` runs the chart checks of CI: the CRDs in `chart/crds` equal the built ones, `helm lint --strict`, `kubeconform` on the rendered chart, and `kubeconform` on `samples/` against the CRD. It needs `helm`, `kubeconform`, `yq` and `jq`.

MIT license.
