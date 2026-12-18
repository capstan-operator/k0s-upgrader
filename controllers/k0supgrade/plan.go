package k0supgrade

import (
	"fmt"
	"slices"
	"strings"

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
	platformURLs := map[string]autopilot.Platform{}
	for platform, arch := range platforms {
		platformURLs[platform] = autopilot.Platform{
			URL: "https://github.com/k0sproject/k0s/releases/download/" + escaped + "/k0s-" + escaped + "-" + arch,
		}
	}

	return &autopilot.Plan{
		Name: planName,
		Spec: autopilot.PlanSpec{
			ID:        planID(version),
			Timestamp: "now",
			Commands: []autopilot.PlanCommand{{K0sUpdate: &autopilot.K0sUpdate{
				Version:   version,
				Platforms: platformURLs,
				Targets: autopilot.Targets{
					Controllers: target(spec.Targets.Controllers.Discovery, autopilot.SelectorDiscovery{}, 1),
					Workers:     target(spec.Targets.Workers.Discovery, autopilot.SelectorDiscovery{Labels: workerLabels}, workerConcurrency(spec)),
				},
			}}},
		},
	}
}

func workerConcurrency(spec v1alpha1.K0sUpgradeSpec) int64 {
	return int64(max(spec.Targets.Workers.Limits.Concurrent, 1))
}

func target(discovery v1alpha1.Discovery, defaultSelector autopilot.SelectorDiscovery, concurrent int64) autopilot.Target {
	return autopilot.Target{
		Discovery: discoveryOf(discovery, defaultSelector),
		Limits:    autopilot.Limits{Concurrent: concurrent},
	}
}

func discoveryOf(discovery v1alpha1.Discovery, defaultSelector autopilot.SelectorDiscovery) autopilot.Discovery {
	switch {
	case discovery.Static != nil:
		return autopilot.Discovery{Static: &autopilot.StaticDiscovery{Nodes: slices.Clone(discovery.Static.Nodes)}}
	case discovery.Selector != nil:
		return autopilot.Discovery{Selector: &autopilot.SelectorDiscovery{Labels: discovery.Selector.Labels, Fields: discovery.Selector.Fields}}
	}

	return autopilot.Discovery{Selector: &defaultSelector}
}

func planState(plan *autopilot.Plan) string { return plan.Status.State }

func planVersion(plan *autopilot.Plan) string { return plan.Spec.ID }

func isFaulty(plan *autopilot.Plan) bool {
	_, faulty := faultyPlanReasons[planState(plan)]

	return faulty
}

func faultOf(plan *autopilot.Plan) (reason, message string) {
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

func firstFaultyNode(plan *autopilot.Plan) string {
	for _, node := range planNodes(plan) {
		if faultyNodeStates[node.State] {
			return fmt.Sprintf("%s %s", node.Name, node.State)
		}
	}

	return ""
}

func commandDescription(plan *autopilot.Plan) string {
	for _, command := range plan.Status.Commands {
		if command.Description != "" {
			return command.Description
		}
	}

	return ""
}

func progressOf(plan *autopilot.Plan) string {
	nodes := planNodes(plan)
	if len(nodes) == 0 {
		return ""
	}

	done := 0
	for _, node := range nodes {
		if node.State == signalCompleted {
			done++
		}
	}

	return fmt.Sprintf("%d/%d", done, len(nodes))
}

func planNodes(plan *autopilot.Plan) []autopilot.NodeStatus {
	var nodes []autopilot.NodeStatus
	for _, command := range plan.Status.Commands {
		if command.K0sUpdate == nil {
			continue
		}
		nodes = append(nodes, command.K0sUpdate.Controllers...)
		nodes = append(nodes, command.K0sUpdate.Workers...)
	}

	return nodes
}
