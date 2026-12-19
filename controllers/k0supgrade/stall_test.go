package k0supgrade_test

import (
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/capstan-operator/capstan/operatortest"

	"github.com/capstan-operator/k0s-upgrader/api/autopilot"
	"github.com/capstan-operator/k0s-upgrader/controllers/k0supgrade"
	"github.com/capstan-operator/k0s-upgrader/tests/factory"
)

func signalAt(name, state string, at time.Time) autopilot.NodeStatus {
	return autopilot.NodeStatus{Name: name, State: state, LastUpdatedTimestamp: metav1.NewTime(at)}
}

func reconcileAt(t *testing.T, now time.Time, running *autopilot.Plan) (string, *operatortest.Outcome) {
	t.Helper()
	upgrade := factory.K0sUpgrade(wanting("v1.34.3+k0s.0"))
	outcome := operatortest.Reconcile(t, k0supgrade.Reconcile, upgrade, operatortest.WithObjects(controlNode("a", "v1.34.2+k0s.0"), running), operatortest.WithNow(now))

	return upgrade.Status.Progress, outcome
}

func TestAPlanWithNoNodeChangeForMoreThanHalfAnHourIsStalledAndNamesTheNodesNotCompleted(t *testing.T) {
	running := planWithNodes("upgrade-v1.34.3+k0s.0", "SchedulableWait",
		[]autopilot.NodeStatus{signalAt("sol", "SignalCompleted", epoch.Add(-3*time.Hour))},
		[]autopilot.NodeStatus{signalAt("luna", "SignalSent", epoch.Add(-2*time.Hour)), signalAt("bilbo", "SignalPending", epoch.Add(-5*time.Hour))}, "")

	progress, outcome := reconcileAt(t, epoch, running)

	outcome.AssertNotReady("Stalled")
	if message := outcome.Result.Readiness().Message; message != "no progress for 2h: luna SignalSent, bilbo SignalPending" {
		t.Errorf("message = %q", message)
	}
	if progress != "1/3" {
		t.Errorf("Progress = %q, want 1/3", progress)
	}
	if outcome.RequeueAfter() != time.Minute || len(outcome.Result.Applied()) != 0 || len(outcome.Result.Deleted()) != 0 {
		t.Errorf("requeue %s, applied %d, deleted %d, want 1m and no writes", outcome.RequeueAfter(), len(outcome.Result.Applied()), len(outcome.Result.Deleted()))
	}
}

func TestAPlanWhoseNewestNodeChangedWithinHalfAnHourIsStillUpgrading(t *testing.T) {
	running := planWithNodes("upgrade-v1.34.3+k0s.0", "SchedulableWait", nil,
		[]autopilot.NodeStatus{signalAt("luna", "SignalSent", epoch.Add(-30*time.Minute)), signalAt("bilbo", "SignalPending", epoch.Add(-5*time.Hour))}, "")

	_, outcome := reconcileAt(t, epoch, running)

	outcome.AssertNotReady("Upgrading")
}

func TestAPlanThatReportsNoTimestampIsNeverStalled(t *testing.T) {
	running := planWithNodes("upgrade-v1.34.3+k0s.0", "SchedulableWait", nil, []autopilot.NodeStatus{signal("luna", "SignalSent")}, "")

	_, outcome := reconcileAt(t, epoch, running)

	outcome.AssertNotReady("Upgrading")
}

func TestAFaultyPlanThatIsOldReportsItsFaultAndNotAStall(t *testing.T) {
	failed := planWithNodes("upgrade-v1.34.3+k0s.0", "ApplyFailed", nil, []autopilot.NodeStatus{signalAt("luna", "SignalApplyFailed", epoch.Add(-5*time.Hour))}, "")

	_, outcome := reconcileAt(t, epoch, failed)

	outcome.AssertNotReady("Failed")
}

func TestAStalledPlanOfAControlPlaneAlreadyAtTheWantedVersionIsStalledAndNotDone(t *testing.T) {
	running := planWithNodes("upgrade-v1.34.3+k0s.0", "SchedulableWait", nil, []autopilot.NodeStatus{signalAt("luna", "SignalSent", epoch.Add(-20*time.Hour))}, "")
	upgrade := factory.K0sUpgrade(wanting("v1.34.3+k0s.0"))

	outcome := operatortest.Reconcile(t, k0supgrade.Reconcile, upgrade, operatortest.WithObjects(controlNode("a", "v1.34.3+k0s.0"), running), operatortest.WithNow(epoch))

	outcome.AssertNotReady("Stalled")
}
