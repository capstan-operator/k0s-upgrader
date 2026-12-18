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

	ready := outcome.Result.Readiness()
	if ready == nil || !ready.Ready || ready.Reason != "UpToDate" {
		t.Errorf("Readiness() = %+v, want ready with reason UpToDate", ready)
	}
	if progressingOf(t, upgrade).Status != metav1.ConditionFalse {
		t.Errorf("Progressing = %s, want False", progressingOf(t, upgrade).Status)
	}
	if len(outcome.Result.Applied()) != 0 || len(outcome.Result.Deleted()) != 0 {
		t.Errorf("applied %d and deleted %d objects, want none", len(outcome.Result.Applied()), len(outcome.Result.Deleted()))
	}
}

func TestAWantedVersionBelowTheRunningOneIsRefusedAsADowngrade(t *testing.T) {
	upgrade, outcome := reconcile(t, "v1.34.2+k0s.0", controlNode("a", "v1.34.3+k0s.0"))

	ready := outcome.Result.Readiness()
	if ready == nil || ready.Ready || ready.Reason != "Refused" || !strings.Contains(ready.Message, "downgrade") {
		t.Errorf("Readiness() = %+v, want not ready, Refused, mentioning a downgrade", ready)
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

	ready := outcome.Result.Readiness()
	if ready == nil || ready.Ready || ready.Reason != "Refused" || !strings.Contains(ready.Message, "minor") {
		t.Errorf("Readiness() = %+v, want not ready, Refused, mentioning the minor skip", ready)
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

	ready := outcome.Result.Readiness()
	if ready == nil || ready.Ready || ready.Reason != "Upgrading" {
		t.Errorf("Readiness() = %+v, want not ready with reason Upgrading", ready)
	}
	if progressingOf(t, upgrade).Status != metav1.ConditionTrue || progressingOf(t, upgrade).Reason != "Upgrading" {
		t.Errorf("Progressing = %+v, want True with reason Upgrading", progressingOf(t, upgrade))
	}
	if outcome.RequeueAfter() == 0 || len(outcome.Result.Applied()) != 0 || len(outcome.Result.Deleted()) != 0 {
		t.Errorf("requeue %s, applied %d, deleted %d, want a requeue and no writes", outcome.RequeueAfter(), len(outcome.Result.Applied()), len(outcome.Result.Deleted()))
	}
}

func TestAFailedPlanForTheWantedVersionIsReportedWithItsStateAndNotRetried(t *testing.T) {
	for _, state := range []string{"ApplyFailed", "IncompleteTargets", "Restricted", "Warning"} {
		upgrade, outcome := reconcile(t, "v1.34.3+k0s.0", controlNode("a", "v1.34.2+k0s.0"), plan("upgrade-v1.34.3+k0s.0", state))

		ready := outcome.Result.Readiness()
		if ready == nil || ready.Ready || ready.Reason != "PlanFailed" || !strings.Contains(ready.Message, state) {
			t.Errorf("state %s: Readiness() = %+v, want not ready, PlanFailed, naming the state", state, ready)
		}
		if len(outcome.Result.Applied()) != 0 || len(outcome.Result.Deleted()) != 0 {
			t.Errorf("state %s: applied %d, deleted %d, want no retry", state, len(outcome.Result.Applied()), len(outcome.Result.Deleted()))
		}
		if progressingOf(t, upgrade).Status != metav1.ConditionFalse {
			t.Errorf("state %s: Progressing = %s, want False", state, progressingOf(t, upgrade).Status)
		}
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

	ready := outcome.Result.Readiness()
	if ready == nil || ready.Ready || ready.Reason != "NoControlNodes" || outcome.RequeueAfter() == 0 {
		t.Errorf("Readiness() = %+v, requeue %s, want not ready NoControlNodes and a requeue", ready, outcome.RequeueAfter())
	}
}
