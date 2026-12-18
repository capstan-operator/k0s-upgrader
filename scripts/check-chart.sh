#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
k8s=1.34.0

go run . build --out="$work/deploy" --image=ghcr.io/capstan-operator/k0s-upgrader:latest >/dev/null
diff -r "$work/deploy/crds" chart/crds

helm lint chart --strict
helm template k0s-upgrader chart --namespace k0s-upgrader | kubeconform -strict -summary -kubernetes-version "$k8s"

mkdir "$work/schemas"
for crd in chart/crds/*.yaml; do
  kind="$(yq '.spec.names.kind | downcase' "$crd")"
  group="$(yq '.spec.group' "$crd")"
  version="$(yq '.spec.versions[0].name' "$crd")"
  yq -o=json '.spec.versions[0].schema.openAPIV3Schema' "$crd" |
    jq 'walk(if type == "object" and has("properties") and (has("additionalProperties") | not) then . + {additionalProperties: false} else . end) | .properties.metadata = {type: "object"}' \
      >"$work/schemas/${kind}_${group}_${version}.json"
done

kubeconform -strict -summary -kubernetes-version "$k8s" \
  -schema-location "$work/schemas/{{ .ResourceKind }}_{{ .Group }}_{{ .ResourceAPIVersion }}.json" \
  samples/*.yaml
