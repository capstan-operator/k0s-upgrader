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
```

`K0sUpgrade` is cluster-scoped. `kubectl get k0supgrade` shows the wanted version, the lowest version that runs, and `Ready`.

## What it does

1. It finds the lowest `status.k0sVersion` of all `ControlNode` objects. This is `status.version`.
2. It finds the lowest kubelet minor version of all `Node` objects.
3. It decides:

| Case | Ready | Reason |
|---|---|---|
| Wanted version equals the running one | True | `UpToDate` |
| Wanted version is lower than the running one | False | `Refused` (downgrade) |
| Wanted minor is more than one above the lowest kubelet minor | False | `Refused` (minor skip) |
| An autopilot Plan is running | False, `Progressing` True | `Upgrading` |
| The Plan for the wanted version is in an error state | False | `PlanFailed` |
| Otherwise | False, `Progressing` True | `Upgrading` (a Plan named `autopilot` is created) |

The Plan upgrades one controller at a time, then one worker at a time. It uses the k0s release binaries for `linux-amd64` and `linux-arm64`.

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

```bash
capstan test
capstan build --out=deploy
```

After you change the API types, copy `deploy/crds` into `chart/crds`. CI fails when they differ.

MIT license.
