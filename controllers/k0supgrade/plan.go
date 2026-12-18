package k0supgrade

import (
	"fmt"
	"strings"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/capstan-operator/k0s-upgrader/api/autopilot"
	"github.com/capstan-operator/k0s-upgrader/api/v1alpha1"
)

const (
	planName     = "autopilot"
	workerLabels = "!node-role.kubernetes.io/control-plane"
)

var platforms = map[string]string{"linux-amd64": "amd64", "linux-arm64": "arm64"}

const (
	planCompleted = "Completed"
	planWarning   = "Warning"

	signalCompleted = "SignalCompleted"
)

var faultyPlanReasons = map[string]string{
	planWarning:           reasonBlocked,
	"IncompleteTargets":   reasonMisconfigured,
	"Restricted":          reasonMisconfigured,
	"ApplyFailed":         reasonFailed,
	"MissingSignalNode":   reasonFailed,
	"InconsistentTargets": reasonFailed,
}

var faultyNodeStates = map[string]bool{
	"SignalMissingNode":     true,
	"SignalMissingPlatform": true,
	"SignalApplyFailed":     true,
}

func planID(version string) string { return "upgrade-" + version }

func buildPlan(spec v1alpha1.K0sUpgradeSpec) *autopilot.Plan {
	version := spec.Version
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
						"controllers": target(spec.Targets.Controllers.Discovery, map[string]any{}, 1),
						"workers":     target(spec.Targets.Workers.Discovery, map[string]any{"labels": workerLabels}, workerConcurrency(spec)),
					},
				},
			}},
		},
	}}
	plan.SetName(planName)

	return plan
}

func workerConcurrency(spec v1alpha1.K0sUpgradeSpec) int64 {
	return int64(max(spec.Targets.Workers.Limits.Concurrent, 1))
}

func target(discovery v1alpha1.Discovery, defaultSelector map[string]any, concurrent int64) map[string]any {
	return map[string]any{
		"discovery": discoveryOf(discovery, defaultSelector),
		"limits":    map[string]any{"concurrent": concurrent},
	}
}

func discoveryOf(discovery v1alpha1.Discovery, defaultSelector map[string]any) map[string]any {
	switch {
	case discovery.Static != nil:
		nodes := make([]any, len(discovery.Static.Nodes))
		for i, node := range discovery.Static.Nodes {
			nodes[i] = node
		}

		return map[string]any{"static": map[string]any{"nodes": nodes}}
	case discovery.Selector != nil:
		selector := map[string]any{}
		if discovery.Selector.Labels != "" {
			selector["labels"] = discovery.Selector.Labels
		}
		if discovery.Selector.Fields != "" {
			selector["fields"] = discovery.Selector.Fields
		}

		return map[string]any{"selector": selector}
	}

	return map[string]any{"selector": defaultSelector}
}

func planState(plan *unstructured.Unstructured) string {
	state, _, _ := unstructured.NestedString(plan.Object, "status", "state")

	return state
}

func planVersion(plan *unstructured.Unstructured) string {
	id, _, _ := unstructured.NestedString(plan.Object, "spec", "id")

	return id
}

func isFaulty(plan *unstructured.Unstructured) bool {
	_, faulty := faultyPlanReasons[planState(plan)]

	return faulty
}

func faultOf(plan *unstructured.Unstructured) (reason, message string) {
	state := planState(plan)
	message = "autopilot Plan is " + state
	detail := firstFaultyNode(plan)
	if state == planWarning {
		detail = commandDescription(plan)
	}
	if detail != "" {
		message += ": " + detail
	}

	return faultyPlanReasons[state], message
}

func firstFaultyNode(plan *unstructured.Unstructured) string {
	for _, node := range planNodes(plan) {
		name, _, _ := unstructured.NestedString(node, "name")
		state, _, _ := unstructured.NestedString(node, "state")
		if faultyNodeStates[state] {
			return fmt.Sprintf("%s %s", name, state)
		}
	}

	return ""
}

func commandDescription(plan *unstructured.Unstructured) string {
	for _, command := range planCommands(plan) {
		if description, _, _ := unstructured.NestedString(command, "description"); description != "" {
			return description
		}
	}

	return ""
}

func progressOf(plan *unstructured.Unstructured) string {
	nodes := planNodes(plan)
	if len(nodes) == 0 {
		return ""
	}

	done := 0
	for _, node := range nodes {
		if state, _, _ := unstructured.NestedString(node, "state"); state == signalCompleted {
			done++
		}
	}

	return fmt.Sprintf("%d/%d", done, len(nodes))
}

func planCommands(plan *unstructured.Unstructured) []map[string]any {
	commands, _, _ := unstructured.NestedSlice(plan.Object, "status", "commands")
	result := make([]map[string]any, 0, len(commands))
	for _, command := range commands {
		if m, ok := command.(map[string]any); ok {
			result = append(result, m)
		}
	}

	return result
}

func planNodes(plan *unstructured.Unstructured) []map[string]any {
	var nodes []map[string]any
	for _, command := range planCommands(plan) {
		for _, group := range []string{"controllers", "workers"} {
			targets, _, _ := unstructured.NestedSlice(command, "k0supdate", group)
			for _, target := range targets {
				if m, ok := target.(map[string]any); ok {
					nodes = append(nodes, m)
				}
			}
		}
	}

	return nodes
}
