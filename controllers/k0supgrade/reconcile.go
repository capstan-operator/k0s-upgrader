// Package k0supgrade reconciles k0s upgrade resources.
package k0supgrade

import (
	"fmt"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/capstan-operator/capstan"

	"github.com/capstan-operator/k0s-upgrader/api/autopilot"
	"github.com/capstan-operator/k0s-upgrader/api/v1alpha1"
)

const (
	progressing = "Progressing"
	poll        = time.Minute
)

// Reconcile drives the autopilot Plan that moves the cluster to the version of a K0sUpgrade.
func Reconcile(r *operator.Request, upgrade *v1alpha1.K0sUpgrade) *operator.Result {
	want, err := parseVersion(upgrade.Spec.Version)
	if err != nil {
		return operator.NotReady("Refused", err)
	}

	controllers, err := controlPlaneVersions(r)
	if err != nil {
		return operator.Fail(err)
	}
	current, found := lowest(controllers)
	if !found {
		setProgressing(upgrade, metav1.ConditionFalse, "NoControlNodes", "no ControlNode reports a k0s version")

		return operator.NotReadyf("NoControlNodes", "no ControlNode reports a k0s version").RequeueAfter(poll)
	}
	upgrade.Status.Version = current.String()

	kubelet, err := lowestKubeletMinor(r)
	if err != nil {
		return operator.Fail(err)
	}

	switch {
	case want.compare(current) == 0:
		setProgressing(upgrade, metav1.ConditionFalse, "UpToDate", "the cluster runs "+current.String())

		return operator.Apply().Keep().Ready("UpToDate", "the cluster runs %s", current)
	case want.compare(current) < 0:
		return refuse(upgrade, "%s is a downgrade from %s", want, current)
	case kubelet != nil && want.minor > kubelet[1]+1:
		return refuse(upgrade, "%s skips a minor version: the lowest kubelet is v%d.%d", want, kubelet[0], kubelet[1])
	}

	return plan(r, upgrade)
}

func plan(r *operator.Request, upgrade *v1alpha1.K0sUpgrade) *operator.Result {
	existing, err := r.GetKind(autopilot.PlanKind, planName)
	if err != nil {
		return operator.Fail(err)
	}

	desired := planID(upgrade.Spec.Version)
	switch {
	case existing != nil && planVersion(existing) == desired && failedPlanStates[planState(existing)]:
		state := planState(existing)
		setProgressing(upgrade, metav1.ConditionFalse, "PlanFailed", "the autopilot Plan is in state "+state)

		return operator.NotReadyf("PlanFailed", "the autopilot Plan is in state %s", state)
	case existing != nil && planState(existing) != "Completed" && !failedPlanStates[planState(existing)]:
		return upgrading(upgrade, operator.NotReadyf("Upgrading", "the autopilot Plan is in state %q", planState(existing)).RequeueAfter(poll))
	}

	if held := hold(r, upgrade); held != nil {
		return held
	}

	if existing != nil {
		return upgrading(upgrade, operator.Delete(&autopilot.Plan{Unstructured: *existing}).RequeueAfter(poll))
	}

	return upgrading(upgrade, operator.Apply(buildPlan(upgrade.Spec)).NotReadyf("Upgrading", "the autopilot Plan %s was created", desired))
}

func upgrading(upgrade *v1alpha1.K0sUpgrade, result *operator.Result) *operator.Result {
	setProgressing(upgrade, metav1.ConditionTrue, "Upgrading", "the autopilot Plan is moving the cluster to "+upgrade.Spec.Version)

	return result
}

func refuse(upgrade *v1alpha1.K0sUpgrade, format string, args ...any) *operator.Result {
	setProgressing(upgrade, metav1.ConditionFalse, "Refused", fmt.Sprintf(format, args...))

	return operator.NotReadyf("Refused", format, args...)
}

func setProgressing(upgrade *v1alpha1.K0sUpgrade, status metav1.ConditionStatus, reason, message string) {
	meta.SetStatusCondition(&upgrade.Status.Conditions, metav1.Condition{
		Type:               progressing,
		Status:             status,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: upgrade.Generation,
	})
}

func controlPlaneVersions(r *operator.Request) ([]version, error) {
	nodes, err := r.ListKind(autopilot.ControlNodeKind, nil)
	if err != nil {
		return nil, err
	}

	var versions []version
	for _, node := range nodes {
		reported, _, _ := unstructured.NestedString(node.Object, "status", "k0sVersion")
		if reported == "" {
			continue
		}
		v, err := parseVersion(reported)
		if err != nil {
			return nil, fmt.Errorf("ControlNode %s: %w", node.GetName(), err)
		}
		versions = append(versions, v)
	}

	return versions, nil
}

func lowestKubeletMinor(r *operator.Request) (*[2]int, error) {
	nodes, err := r.List[corev1.Node](nil)
	if err != nil {
		return nil, err
	}

	var versions []version
	for _, node := range nodes {
		reported := node.Status.NodeInfo.KubeletVersion
		if reported == "" {
			continue
		}
		v, err := parseVersion(reported)
		if err != nil {
			return nil, fmt.Errorf("node %s: %w", node.Name, err)
		}
		versions = append(versions, v)
	}

	low, found := lowest(versions)
	if !found {
		return nil, nil
	}
	line := low.minorLine()

	return &line, nil
}
