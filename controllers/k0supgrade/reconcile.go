// Package k0supgrade reconciles k0s upgrade resources.
package k0supgrade

import (
	"fmt"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/capstan-operator/capstan"
	"github.com/capstan-operator/capstan/date"

	"github.com/capstan-operator/k0s-upgrader/api/autopilot"
	"github.com/capstan-operator/k0s-upgrader/api/v1alpha1"
)

const (
	progressing = "Progressing"
	poll        = time.Minute

	noControlNodes = "no ControlNode reports a k0s version"
)

const (
	reasonDone          = "Done"
	reasonScheduled     = "Scheduled"
	reasonPaused        = "Paused"
	reasonUpgrading     = "Upgrading"
	reasonStalled       = "Stalled"
	reasonFailed        = "Failed"
	reasonBlocked       = "Blocked"
	reasonMisconfigured = "Misconfigured"
	reasonUnknown       = "Unknown"
)

// Reconcile drives the autopilot Plan that moves the cluster to the version of a K0sUpgrade.
func Reconcile(r *operator.Request, upgrade *v1alpha1.K0sUpgrade) *operator.Result {
	want, err := parseVersion(upgrade.Spec.Version)
	if err != nil {
		setProgressing(upgrade, metav1.ConditionFalse, reasonMisconfigured, err.Error())

		return operator.NotReady(reasonMisconfigured, err)
	}
	upgrade.Status.Progress = ""

	controllers, err := controlPlaneVersions(r)
	if err != nil {
		return operator.Fail(err)
	}
	current, found := lowest(controllers)
	if !found {
		setProgressing(upgrade, metav1.ConditionFalse, reasonUnknown, noControlNodes)

		return operator.NotReadyf(reasonUnknown, noControlNodes).RequeueAfter(poll)
	}
	upgrade.Status.Version = current.String()

	kubelet, err := lowestKubeletMinor(r)
	if err != nil {
		return operator.Fail(err)
	}

	switch {
	case want.compare(current) == 0:
		if unfinished, err := unfinishedPlan(r, upgrade); err != nil {
			return operator.Fail(err)
		} else if unfinished != nil {
			return unfinished
		}
		setProgressing(upgrade, metav1.ConditionFalse, reasonDone, "the cluster runs "+current.String())

		return operator.Apply().Keep().Ready(reasonDone, "the cluster runs %s", current)
	case want.compare(current) < 0:
		return block(upgrade, "%s is a downgrade from %s", want, current)
	case kubelet != nil && want.minor > kubelet[1]+1:
		return block(upgrade, "%s skips a minor version: the lowest kubelet is v%d.%d", want, kubelet[0], kubelet[1])
	}

	return plan(r, upgrade)
}

func unfinishedPlan(r *operator.Request, upgrade *v1alpha1.K0sUpgrade) (*operator.Result, error) {
	existing, err := r.Get[autopilot.Plan](planName)
	if err != nil {
		return nil, err
	}
	if existing == nil || planVersion(existing) != planID(upgrade.Spec.Version) {
		return nil, nil
	}

	return planInFlight(r, upgrade, existing), nil
}

func planInFlight(r *operator.Request, upgrade *v1alpha1.K0sUpgrade, existing *autopilot.Plan) *operator.Result {
	switch {
	case isFaulty(existing):
		upgrade.Status.Progress = progressOf(existing)
		reason, message := faultOf(existing)
		setProgressing(upgrade, metav1.ConditionFalse, reason, message)

		return operator.NotReadyf(reason, "%s", message)
	case planState(existing) != planCompleted:
		upgrade.Status.Progress = progressOf(existing)
		if message := stallOf(existing, date.Now(r)); message != "" {
			setProgressing(upgrade, metav1.ConditionTrue, reasonStalled, message)

			return operator.NotReadyf(reasonStalled, "%s", message).RequeueAfter(poll)
		}

		return upgrading(upgrade, operator.NotReadyf(reasonUpgrading, "the autopilot Plan is in state %q", planState(existing)).RequeueAfter(poll))
	}

	return nil
}

func plan(r *operator.Request, upgrade *v1alpha1.K0sUpgrade) *operator.Result {
	existing, err := r.Get[autopilot.Plan](planName)
	if err != nil {
		return operator.Fail(err)
	}

	desired := planID(upgrade.Spec.Version)
	switch {
	case existing != nil && planVersion(existing) == desired:
		if inFlight := planInFlight(r, upgrade, existing); inFlight != nil {
			return inFlight
		}
	case existing != nil && !isFaulty(existing) && planState(existing) != planCompleted:
		return upgrading(upgrade, operator.NotReadyf(reasonUpgrading, "the autopilot Plan is in state %q", planState(existing)).RequeueAfter(poll))
	}

	upgrade.Status.Progress = ""

	if held := hold(r, upgrade); held != nil {
		return held
	}

	if existing != nil {
		return upgrading(upgrade, operator.Delete(existing).RequeueAfter(poll))
	}

	return upgrading(upgrade, operator.Apply(buildPlan(upgrade.Spec)).NotReadyf("Upgrading", "the autopilot Plan %s was created", desired))
}

func upgrading(upgrade *v1alpha1.K0sUpgrade, result *operator.Result) *operator.Result {
	setProgressing(upgrade, metav1.ConditionTrue, reasonUpgrading, "the autopilot Plan is moving the cluster to "+upgrade.Spec.Version)

	return result
}

func block(upgrade *v1alpha1.K0sUpgrade, format string, args ...any) *operator.Result {
	setProgressing(upgrade, metav1.ConditionFalse, reasonBlocked, fmt.Sprintf(format, args...))

	return operator.NotReadyf(reasonBlocked, format, args...)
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
	nodes, err := r.List[autopilot.ControlNode](nil)
	if err != nil {
		return nil, err
	}

	var versions []version
	for _, node := range nodes {
		reported := node.Status.K0sVersion
		if reported == "" {
			continue
		}
		v, err := parseVersion(reported)
		if err != nil {
			return nil, fmt.Errorf("ControlNode %s: %w", node.Name, err)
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
