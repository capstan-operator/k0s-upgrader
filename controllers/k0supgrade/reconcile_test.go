package k0supgrade_test

import (
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/capstan-operator/capstan/operatortest"

	"github.com/capstan-operator/k0s-upgrader/api/autopilot"
	"github.com/capstan-operator/k0s-upgrader/api/v1alpha1"
	"github.com/capstan-operator/k0s-upgrader/controllers/k0supgrade"
	"github.com/capstan-operator/k0s-upgrader/tests/factory"
)

func controlNode(name, version string) *unstructured.Unstructured {
	node := &unstructured.Unstructured{Object: map[string]any{"status": map[string]any{"k0sVersion": version}}}
	node.SetGroupVersionKind(autopilot.ControlNodeKind)
	node.SetName(name)

	return node
}

func worker(name, kubelet string) *corev1.Node {
	return &corev1.Node{
		Name:   name,
		Status: corev1.NodeStatus{NodeInfo: corev1.NodeSystemInfo{KubeletVersion: kubelet}},
	}
}

func plan(id, state string) *unstructured.Unstructured {
	p := &unstructured.Unstructured{Object: map[string]any{
		"spec":   map[string]any{"id": id},
		"status": map[string]any{"state": state},
	}}
	p.SetGroupVersionKind(autopilot.PlanKind)
	p.SetName("autopilot")

	return p
}

func wanting(version string) func(*v1alpha1.K0sUpgrade) {
	return func(u *v1alpha1.K0sUpgrade) { u.Spec.Version = version }
}

func reconcile(t *testing.T, version string, objects ...client.Object) (*v1alpha1.K0sUpgrade, *operatortest.Outcome) {
	t.Helper()
	subject := factory.K0sUpgrade(wanting(version))

	return subject, operatortest.Reconcile(t, k0supgrade.Reconcile, subject, operatortest.WithObjects(objects...))
}

func progressingOf(t *testing.T, upgrade *v1alpha1.K0sUpgrade) *metav1.Condition {
	t.Helper()
	condition := meta.FindStatusCondition(upgrade.Status.Conditions, "Progressing")
	if condition == nil {
		t.Fatal("the Progressing condition is missing")
	}

	return condition
}

func TestTheStatusVersionIsTheLowestControlNodeVersion(t *testing.T) {
	upgrade, _ := reconcile(t, "v1.34.3+k0s.0",
		controlNode("a", "v1.34.3+k0s.0"), controlNode("b", "v1.33.9+k0s.1"), controlNode("c", "v1.34.0+k0s.0"), worker("w", "v1.33.9+k0s"))

	if upgrade.Status.Version != "v1.33.9+k0s.1" {
		t.Errorf("Status.Version = %q, want v1.33.9+k0s.1", upgrade.Status.Version)
	}
}

func TestAClusterAtTheWantedVersionIsReadyAndNotProgressingAndGetsNoPlan(t *testing.T) {
	upgrade, outcome := reconcile(t, "v1.34.3+k0s.0", controlNode("a", "v1.34.3+k0s.0"), worker("w", "v1.34.3+k0s"))

	outcome.AssertReady("Done")
	if progressingOf(t, upgrade).Status != metav1.ConditionFalse {
		t.Errorf("Progressing = %s, want False", progressingOf(t, upgrade).Status)
	}
	if len(outcome.Result.Applied()) != 0 || len(outcome.Result.Deleted()) != 0 {
		t.Errorf("applied %d and deleted %d objects, want none", len(outcome.Result.Applied()), len(outcome.Result.Deleted()))
	}
}

func TestAWantedVersionBelowTheRunningOneIsRefusedAsADowngrade(t *testing.T) {
	upgrade, outcome := reconcile(t, "v1.34.2+k0s.0", controlNode("a", "v1.34.3+k0s.0"))

	outcome.AssertNotReady("Blocked")
	if message := outcome.Result.Readiness().Message; !strings.Contains(message, "downgrade") {
		t.Errorf("message = %q, want it to mention a downgrade", message)
	}
	if len(outcome.Result.Applied()) != 0 {
		t.Errorf("applied %d objects, want none", len(outcome.Result.Applied()))
	}
	if progressingOf(t, upgrade).Status != metav1.ConditionFalse {
		t.Errorf("Progressing = %s, want False", progressingOf(t, upgrade).Status)
	}
}

func TestANewerBuildOfTheSamePatchCreatesAPlanBecauseBuildNumbersCompareNumerically(t *testing.T) {
	_, outcome := reconcile(t, "v1.34.3+k0s.10", controlNode("a", "v1.34.3+k0s.2"), worker("w", "v1.34.3+k0s"))

	outcome.Applied[autopilot.Plan]("autopilot")
}

func TestAWantedMinorMoreThanOneAboveTheLowestKubeletIsRefusedAsAMinorSkip(t *testing.T) {
	_, outcome := reconcile(t, "v1.35.0+k0s.0", controlNode("a", "v1.34.3+k0s.0"), worker("w", "v1.33.9+k0s"))

	outcome.AssertNotReady("Blocked")
	if message := outcome.Result.Readiness().Message; !strings.Contains(message, "minor") {
		t.Errorf("message = %q, want it to mention the minor skip", message)
	}
	if len(outcome.Result.Applied()) != 0 {
		t.Errorf("applied %d objects, want none", len(outcome.Result.Applied()))
	}
}

func TestAWantedMinorOneAboveTheLowestKubeletIsAllowed(t *testing.T) {
	_, outcome := reconcile(t, "v1.35.0+k0s.0", controlNode("a", "v1.34.3+k0s.0"), worker("w", "v1.34.3+k0s"))

	outcome.Applied[autopilot.Plan]("autopilot")
}

func TestARunningPlanKeepsTheUpgradeProgressingAndIsRequeued(t *testing.T) {
	upgrade, outcome := reconcile(t, "v1.34.3+k0s.0", controlNode("a", "v1.34.2+k0s.0"), plan("upgrade-v1.34.3+k0s.0", "SchedulableWait"))

	outcome.AssertNotReady("Upgrading")
	if progressingOf(t, upgrade).Status != metav1.ConditionTrue || progressingOf(t, upgrade).Reason != "Upgrading" {
		t.Errorf("Progressing = %+v, want True with reason Upgrading", progressingOf(t, upgrade))
	}
	if outcome.RequeueAfter() == 0 || len(outcome.Result.Applied()) != 0 || len(outcome.Result.Deleted()) != 0 {
		t.Errorf("requeue %s, applied %d, deleted %d, want a requeue and no writes", outcome.RequeueAfter(), len(outcome.Result.Applied()), len(outcome.Result.Deleted()))
	}
}

func planWithNodes(id, state string, controllers, workers []any, description string) *unstructured.Unstructured {
	p := plan(id, state)
	command := map[string]any{"id": int64(0), "state": state, "k0supdate": map[string]any{"controllers": controllers, "workers": workers}}
	if description != "" {
		command["description"] = description
	}
	_ = unstructured.SetNestedSlice(p.Object, []any{command}, "status", "commands")

	return p
}

func signal(name, state string) any { return map[string]any{"name": name, "state": state} }

func TestEachAutopilotPlanStateMapsToItsReason(t *testing.T) {
	cases := map[string]string{
		"SchedulableWait":     "Upgrading",
		"Schedulable":         "Upgrading",
		"Warning":             "Blocked",
		"IncompleteTargets":   "Misconfigured",
		"Restricted":          "Misconfigured",
		"ApplyFailed":         "Failed",
		"MissingSignalNode":   "Failed",
		"InconsistentTargets": "Failed",
	}
	for state, reason := range cases {
		t.Run(state, func(t *testing.T) {
			_, outcome := reconcile(t, "v1.34.3+k0s.0", controlNode("a", "v1.34.2+k0s.0"), plan("upgrade-v1.34.3+k0s.0", state))

			outcome.AssertNotReady(reason)
		})
	}
}

func TestACompletedPlanWithMatchingVersionsIsDone(t *testing.T) {
	_, outcome := reconcile(t, "v1.34.3+k0s.0", controlNode("a", "v1.34.3+k0s.0"), plan("upgrade-v1.34.3+k0s.0", "Completed"))

	outcome.AssertReady("Done")
}

func TestAFailedPlanForTheWantedVersionNamesItsStateAndIsNotRetried(t *testing.T) {
	for _, state := range []string{"ApplyFailed", "MissingSignalNode", "InconsistentTargets", "IncompleteTargets", "Restricted", "Warning"} {
		upgrade, outcome := reconcile(t, "v1.34.3+k0s.0", controlNode("a", "v1.34.2+k0s.0"), plan("upgrade-v1.34.3+k0s.0", state))

		if message := outcome.Result.Readiness().Message; !strings.Contains(message, state) {
			t.Errorf("state %s: message = %q, want it to name the state", state, message)
		}
		if len(outcome.Result.Applied()) != 0 || len(outcome.Result.Deleted()) != 0 {
			t.Errorf("state %s: applied %d, deleted %d, want no retry", state, len(outcome.Result.Applied()), len(outcome.Result.Deleted()))
		}
		if progressingOf(t, upgrade).Status != metav1.ConditionFalse {
			t.Errorf("state %s: Progressing = %s, want False", state, progressingOf(t, upgrade).Status)
		}
	}
}

func TestAFailedPlanNamesTheFirstNodeThatFailed(t *testing.T) {
	failed := planWithNodes("upgrade-v1.34.3+k0s.0", "ApplyFailed",
		[]any{signal("c1", "SignalCompleted")}, []any{signal("sol", "SignalPending"), signal("luna", "SignalApplyFailed"), signal("lune", "SignalMissingNode")}, "")
	_, outcome := reconcile(t, "v1.34.3+k0s.0", controlNode("a", "v1.34.2+k0s.0"), failed)

	if message := outcome.Result.Readiness().Message; message != "autopilot Plan is ApplyFailed: luna SignalApplyFailed" {
		t.Errorf("message = %q", message)
	}
}

func TestABlockedPlanShowsTheCommandDescription(t *testing.T) {
	warned := planWithNodes("upgrade-v1.34.3+k0s.0", "Warning", nil, nil, "pre-update check failed")
	_, outcome := reconcile(t, "v1.34.3+k0s.0", controlNode("a", "v1.34.2+k0s.0"), warned)

	if message := outcome.Result.Readiness().Message; message != "autopilot Plan is Warning: pre-update check failed" {
		t.Errorf("message = %q", message)
	}
}

func TestProgressCountsTheCompletedNodesOutOfAllTargets(t *testing.T) {
	running := planWithNodes("upgrade-v1.34.3+k0s.0", "Schedulable",
		[]any{signal("c1", "SignalCompleted")},
		[]any{signal("w1", "SignalCompleted"), signal("w2", "SignalPending"), signal("w3", "SignalPending")}, "")
	upgrade, _ := reconcile(t, "v1.34.3+k0s.0", controlNode("a", "v1.34.2+k0s.0"), running)

	if upgrade.Status.Progress != "2/4" {
		t.Errorf("Progress = %q, want 2/4", upgrade.Status.Progress)
	}
}

func TestProgressIsEmptyWithoutAPlanForTheWantedVersion(t *testing.T) {
	other := planWithNodes("upgrade-v1.34.1+k0s.0", "Schedulable", []any{signal("c1", "SignalCompleted")}, nil, "")
	upgrade, _ := reconcile(t, "v1.34.3+k0s.0", controlNode("a", "v1.34.2+k0s.0"), other)
	if upgrade.Status.Progress != "" {
		t.Errorf("Progress = %q, want empty for another version's Plan", upgrade.Status.Progress)
	}

	done, _ := reconcile(t, "v1.34.3+k0s.0", controlNode("a", "v1.34.3+k0s.0"))
	if done.Status.Progress != "" {
		t.Errorf("Progress = %q, want empty when done", done.Status.Progress)
	}
}

func TestAVersionThatDoesNotParseIsMisconfigured(t *testing.T) {
	upgrade, outcome := reconcile(t, "latest", controlNode("a", "v1.34.3+k0s.0"))

	outcome.AssertNotReady("Misconfigured")
	if progressingOf(t, upgrade).Reason != "Misconfigured" {
		t.Errorf("Progressing reason = %q, want Misconfigured", progressingOf(t, upgrade).Reason)
	}
}

func TestAFailedPlanForAnotherVersionIsDeletedSoTheNewVersionGetsAPlan(t *testing.T) {
	_, outcome := reconcile(t, "v1.34.3+k0s.0", controlNode("a", "v1.34.0+k0s.0"), plan("upgrade-v1.34.1+k0s.0", "ApplyFailed"))

	if len(outcome.Result.Deleted()) != 1 || outcome.Result.Deleted()[0].GetName() != "autopilot" {
		t.Errorf("Deleted() = %v, want the old autopilot Plan", outcome.Result.Deleted())
	}
}

func TestACompletedPlanIsDeletedBeforeTheNextPlanIsCreated(t *testing.T) {
	_, outcome := reconcile(t, "v1.35.0+k0s.0", controlNode("a", "v1.34.3+k0s.0"), worker("w", "v1.34.3+k0s"), plan("upgrade-v1.34.3+k0s.0", "Completed"))

	if len(outcome.Result.Deleted()) != 1 || len(outcome.Result.Applied()) != 0 {
		t.Errorf("deleted %d and applied %d, want the old Plan deleted and no new one yet", len(outcome.Result.Deleted()), len(outcome.Result.Applied()))
	}
}

func TestWithNoPlanTheOperatorCreatesTheAutopilotPlanForTheWantedVersion(t *testing.T) {
	upgrade, outcome := reconcile(t, "v1.34.3+k0s.0", controlNode("a", "v1.34.2+k0s.0"), worker("w", "v1.34.2+k0s"))

	created := outcome.Applied[autopilot.Plan]("autopilot")
	if id, _, _ := unstructured.NestedString(created.Object, "spec", "id"); id != "upgrade-v1.34.3+k0s.0" {
		t.Errorf("spec.id = %q, want upgrade-v1.34.3+k0s.0", id)
	}
	if timestamp, _, _ := unstructured.NestedString(created.Object, "spec", "timestamp"); timestamp != "now" {
		t.Errorf("spec.timestamp = %q, want now", timestamp)
	}
	if progressingOf(t, upgrade).Status != metav1.ConditionTrue {
		t.Errorf("Progressing = %s, want True", progressingOf(t, upgrade).Status)
	}
}

func TestThePlanDownloadsBothPlatformsWithThePlusSignEscaped(t *testing.T) {
	_, outcome := reconcile(t, "v1.34.3+k0s.0", controlNode("a", "v1.34.2+k0s.0"))
	created := outcome.Applied[autopilot.Plan]("autopilot")

	commands, _, _ := unstructured.NestedSlice(created.Object, "spec", "commands")
	update := commands[0].(map[string]any)["k0supdate"].(map[string]any)
	amd, _, _ := unstructured.NestedString(update, "platforms", "linux-amd64", "url")
	arm, _, _ := unstructured.NestedString(update, "platforms", "linux-arm64", "url")

	const base = "https://github.com/k0sproject/k0s/releases/download/v1.34.3%2Bk0s.0/k0s-v1.34.3%2Bk0s.0-"
	if amd != base+"amd64" || arm != base+"arm64" {
		t.Errorf("urls = %q and %q, want %q and %q", amd, arm, base+"amd64", base+"arm64")
	}
}

func TestThePlanUpgradesOneControllerAtATimeThenOneWorkerAtATimeSkippingTheControlPlane(t *testing.T) {
	_, outcome := reconcile(t, "v1.34.3+k0s.0", controlNode("a", "v1.34.2+k0s.0"))
	created := outcome.Applied[autopilot.Plan]("autopilot")

	commands, _, _ := unstructured.NestedSlice(created.Object, "spec", "commands")
	targets := commands[0].(map[string]any)["k0supdate"].(map[string]any)["targets"].(map[string]any)
	workers, _, _ := unstructured.NestedString(targets, "workers", "discovery", "selector", "labels")
	workerLimit, _, _ := unstructured.NestedInt64(targets, "workers", "limits", "concurrent")
	controllerLimit, _, _ := unstructured.NestedInt64(targets, "controllers", "limits", "concurrent")
	controllerSelector, _, _ := unstructured.NestedMap(targets, "controllers", "discovery", "selector")

	if workers != "!node-role.kubernetes.io/control-plane" || workerLimit != 1 || controllerLimit != 1 || len(controllerSelector) != 0 {
		t.Errorf("workers label %q limits %d and %d selector %v, want the control-plane exclusion, 1, 1 and an empty selector", workers, workerLimit, controllerLimit, controllerSelector)
	}
}

func TestAClusterWithNoControlNodeVersionIsNotReadyAndIsPolled(t *testing.T) {
	_, outcome := reconcile(t, "v1.34.3+k0s.0")

	outcome.AssertNotReady("Unknown")
	if outcome.RequeueAfter() == 0 {
		t.Error("requeue = 0, want a requeue")
	}
}
