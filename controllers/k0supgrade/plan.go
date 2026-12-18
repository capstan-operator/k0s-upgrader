package k0supgrade

import (
	"strings"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/capstan-operator/k0s-upgrader/api/autopilot"
)

const planName = "autopilot"

var platforms = map[string]string{"linux-amd64": "amd64", "linux-arm64": "arm64"}

var failedPlanStates = map[string]bool{
	"IncompleteTargets": true,
	"Restricted":        true,
	"ApplyFailed":       true,
	"Warning":           true,
}

func planID(version string) string { return "upgrade-" + version }

func buildPlan(version string) *autopilot.Plan {
	escaped := strings.ReplaceAll(version, "+", "%2B")
	urls := map[string]any{}
	for platform, arch := range platforms {
		urls[platform] = map[string]any{
			"url": "https://github.com/k0sproject/k0s/releases/download/" + escaped + "/k0s-" + escaped + "-" + arch,
		}
	}

	plan := &autopilot.Plan{Object: map[string]any{
		"spec": map[string]any{
			"id":        planID(version),
			"timestamp": "now",
			"commands": []any{map[string]any{
				"k0supdate": map[string]any{
					"version":   version,
					"platforms": urls,
					"targets": map[string]any{
						"controllers": target(map[string]any{}),
						"workers":     target(map[string]any{"labels": "!node-role.kubernetes.io/control-plane"}),
					},
				},
			}},
		},
	}}
	plan.SetName(planName)

	return plan
}

func target(selector map[string]any) map[string]any {
	return map[string]any{
		"discovery": map[string]any{"selector": selector},
		"limits":    map[string]any{"concurrent": int64(1)},
	}
}

func planState(plan *unstructured.Unstructured) string {
	state, _, _ := unstructured.NestedString(plan.Object, "status", "state")

	return state
}

func planVersion(plan *unstructured.Unstructured) string {
	id, _, _ := unstructured.NestedString(plan.Object, "spec", "id")

	return id
}
