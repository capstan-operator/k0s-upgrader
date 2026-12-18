package k0supgrade_test

import (
	"reflect"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/capstan-operator/capstan/operatortest"

	"github.com/capstan-operator/k0s-upgrader/api/autopilot"
	"github.com/capstan-operator/k0s-upgrader/api/v1alpha1"
	"github.com/capstan-operator/k0s-upgrader/controllers/k0supgrade"
	"github.com/capstan-operator/k0s-upgrader/tests/factory"
)

const wanted = "v1.34.3+k0s.0"

func reconcileSpec(t *testing.T, at time.Time, modify func(*v1alpha1.K0sUpgradeSpec), objects ...client.Object) (*v1alpha1.K0sUpgrade, *operatortest.Outcome) {
	t.Helper()
	subject := factory.K0sUpgrade(func(u *v1alpha1.K0sUpgrade) { modify(&u.Spec) })
	objects = append([]client.Object{controlNode("a", "v1.34.2+k0s.0"), worker("w", "v1.34.2+k0s")}, objects...)

	return subject, operatortest.Reconcile(t, k0supgrade.Reconcile, subject, operatortest.WithObjects(objects...), operatortest.WithNow(at))
}

func windowed(start, duration, zone string) func(*v1alpha1.K0sUpgradeSpec) {
	return func(s *v1alpha1.K0sUpgradeSpec) {
		s.Window = &v1alpha1.Window{Start: start, Duration: duration, TimeZone: zone}
	}
}

func utc(hour, minute int) time.Time { return time.Date(2026, 12, 18, hour, minute, 0, 0, time.UTC) }

func assertNoWrites(t *testing.T, outcome *operatortest.Outcome) {
	t.Helper()
	if len(outcome.Result.Applied()) != 0 || len(outcome.Result.Deleted()) != 0 {
		t.Errorf("applied %d and deleted %d objects, want none", len(outcome.Result.Applied()), len(outcome.Result.Deleted()))
	}
}

func assertHeld(t *testing.T, upgrade *v1alpha1.K0sUpgrade, outcome *operatortest.Outcome, reason string) {
	t.Helper()
	assertNoWrites(t, outcome)
	outcome.AssertNotReady(reason)
	if c := progressingOf(t, upgrade); c.Status != metav1.ConditionFalse || c.Reason != reason {
		t.Errorf("Progressing = %+v, want False with reason %s", c, reason)
	}
}

func TestInsideTheWindowTheOperatorCreatesThePlan(t *testing.T) {
	_, outcome := reconcileSpec(t, utc(3, 30), windowed("03:00", "2h", "UTC"))

	outcome.Applied[autopilot.Plan]("autopilot")
}

func TestOutsideTheWindowNoPlanIsCreatedAndTheOperatorWaitsForTheNextStart(t *testing.T) {
	upgrade, outcome := reconcileSpec(t, utc(10, 0), windowed("03:00", "2h", "UTC"))

	assertHeld(t, upgrade, outcome, "Scheduled")
	if want := 17 * time.Hour; outcome.RequeueAfter() != want {
		t.Errorf("RequeueAfter = %s, want %s", outcome.RequeueAfter(), want)
	}
}

func TestBeforeTheWindowOpensTodayTheOperatorWaitsUntilTodaysStart(t *testing.T) {
	upgrade, outcome := reconcileSpec(t, utc(1, 0), windowed("03:00", "2h", "UTC"))

	assertHeld(t, upgrade, outcome, "Scheduled")
	if want := 2 * time.Hour; outcome.RequeueAfter() != want {
		t.Errorf("RequeueAfter = %s, want %s", outcome.RequeueAfter(), want)
	}
}

func TestTheWindowIsClosedAtItsEndInstant(t *testing.T) {
	upgrade, outcome := reconcileSpec(t, utc(5, 0), windowed("03:00", "2h", "UTC"))

	assertHeld(t, upgrade, outcome, "Scheduled")
}

func TestAWindowCrossingMidnightIsOpenBeforeAndAfterMidnight(t *testing.T) {
	for _, at := range []time.Time{utc(23, 30), utc(0, 30)} {
		_, outcome := reconcileSpec(t, at, windowed("23:00", "2h", "UTC"))

		outcome.Applied[autopilot.Plan]("autopilot")
	}
}

func TestAWindowCrossingMidnightIsClosedOutsideItsSpan(t *testing.T) {
	upgrade, outcome := reconcileSpec(t, utc(1, 30), windowed("23:00", "2h", "UTC"))

	assertHeld(t, upgrade, outcome, "Scheduled")
	if want := 21*time.Hour + 30*time.Minute; outcome.RequeueAfter() != want {
		t.Errorf("RequeueAfter = %s, want %s", outcome.RequeueAfter(), want)
	}
}

func TestTheWindowIsReadInItsTimeZone(t *testing.T) {
	at := utc(2, 30)

	_, open := reconcileSpec(t, at, windowed("03:00", "2h", "Europe/Paris"))
	open.Applied[autopilot.Plan]("autopilot")

	upgrade, closed := reconcileSpec(t, at, windowed("03:00", "2h", "UTC"))
	assertHeld(t, upgrade, closed, "Scheduled")
}

func TestAWindowWithNoTimeZoneIsReadInUTC(t *testing.T) {
	_, outcome := reconcileSpec(t, utc(3, 30), windowed("03:00", "2h", ""))

	outcome.Applied[autopilot.Plan]("autopilot")
}

func TestAnUnknownTimeZoneIsReportedAsAnInvalidWindowAndWritesNothing(t *testing.T) {
	upgrade, outcome := reconcileSpec(t, utc(3, 30), windowed("03:00", "2h", "Mars/Olympus"))

	assertHeld(t, upgrade, outcome, "Misconfigured")
}

func TestTheScheduledMessageGivesTheStartClockTimeInTheWindowTimeZone(t *testing.T) {
	_, outcome := reconcileSpec(t, utc(10, 0), windowed("03:00", "2h", "Indian/Mauritius"))

	if message := outcome.Result.Readiness().Message; message != "starts at 03:00 Indian/Mauritius" {
		t.Errorf("message = %q, want starts at 03:00 Indian/Mauritius", message)
	}
}

func TestARunningPlanIsKeptAndReportedOutsideTheWindow(t *testing.T) {
	upgrade, outcome := reconcileSpec(t, utc(10, 0), windowed("03:00", "2h", "UTC"), plan("upgrade-"+wanted, "SchedulableWait"))

	assertNoWrites(t, outcome)
	if c := progressingOf(t, upgrade); c.Status != metav1.ConditionTrue || c.Reason != "Upgrading" {
		t.Errorf("Progressing = %+v, want True with reason Upgrading", c)
	}
}

func TestACompletedPlanIsNotDeletedOutsideTheWindow(t *testing.T) {
	subject := factory.K0sUpgrade(func(u *v1alpha1.K0sUpgrade) {
		u.Spec.Version = "v1.35.0+k0s.0"
		windowed("03:00", "2h", "UTC")(&u.Spec)
	})
	outcome := operatortest.Reconcile(t, k0supgrade.Reconcile, subject, operatortest.WithNow(utc(10, 0)),
		operatortest.WithObjects(controlNode("a", "v1.34.3+k0s.0"), worker("w", "v1.34.3+k0s"), plan("upgrade-"+wanted, "Completed")))

	assertHeld(t, subject, outcome, "Scheduled")
}

func paused(s *v1alpha1.K0sUpgradeSpec) { s.Paused = true }

func TestAPausedUpgradeCreatesNoPlanAndSaysPaused(t *testing.T) {
	upgrade, outcome := reconcileSpec(t, utc(3, 30), paused)

	assertHeld(t, upgrade, outcome, "Paused")
}

func TestAPausedUpgradeInsideTheWindowStaysPaused(t *testing.T) {
	upgrade, outcome := reconcileSpec(t, utc(3, 30), func(s *v1alpha1.K0sUpgradeSpec) {
		paused(s)
		windowed("03:00", "2h", "UTC")(s)
	})

	assertHeld(t, upgrade, outcome, "Paused")
}

func TestAPausedUpgradeLeavesARunningPlanAlone(t *testing.T) {
	upgrade, outcome := reconcileSpec(t, utc(3, 30), paused, plan("upgrade-"+wanted, "SchedulableWait"))

	assertNoWrites(t, outcome)
	if c := progressingOf(t, upgrade); c.Status != metav1.ConditionTrue || c.Reason != "Upgrading" {
		t.Errorf("Progressing = %+v, want True with reason Upgrading", c)
	}
}

func TestAPausedUpgradeDoesNotDeleteACompletedPlan(t *testing.T) {
	subject := factory.K0sUpgrade(func(u *v1alpha1.K0sUpgrade) {
		u.Spec.Version = "v1.35.0+k0s.0"
		u.Spec.Paused = true
	})
	outcome := operatortest.Reconcile(t, k0supgrade.Reconcile, subject,
		operatortest.WithObjects(controlNode("a", "v1.34.3+k0s.0"), worker("w", "v1.34.3+k0s"), plan("upgrade-"+wanted, "Completed")))

	assertHeld(t, subject, outcome, "Paused")
}

func TestAPausedUpgradeAtTheWantedVersionIsStillUpToDate(t *testing.T) {
	subject := factory.K0sUpgrade(paused2)
	outcome := operatortest.Reconcile(t, k0supgrade.Reconcile, subject, operatortest.WithObjects(controlNode("a", wanted), worker("w", "v1.34.3+k0s")))

	outcome.AssertReady("Done")
}

func paused2(u *v1alpha1.K0sUpgrade) { u.Spec.Paused = true }

func createdTargets(t *testing.T, modify func(*v1alpha1.K0sUpgradeSpec)) autopilot.Targets {
	t.Helper()
	_, outcome := reconcileSpec(t, utc(3, 30), modify)
	created := outcome.Applied[autopilot.Plan]("autopilot")

	return created.Spec.Commands[0].K0sUpdate.Targets
}

func TestWithNoTargetsThePlanTargetsEveryControllerAndTheWorkersOneAtATime(t *testing.T) {
	want := autopilot.Targets{
		Controllers: autopilot.Target{
			Discovery: autopilot.Discovery{Selector: &autopilot.SelectorDiscovery{}},
			Limits:    autopilot.Limits{Concurrent: 1},
		},
		Workers: autopilot.Target{
			Discovery: autopilot.Discovery{Selector: &autopilot.SelectorDiscovery{Labels: "!node-role.kubernetes.io/control-plane"}},
			Limits:    autopilot.Limits{Concurrent: 1},
		},
	}

	if got := createdTargets(t, func(*v1alpha1.K0sUpgradeSpec) {}); !reflect.DeepEqual(got, want) {
		t.Errorf("targets = %v, want %v", got, want)
	}
}

func TestStaticWorkerNodesReplaceTheDefaultSelector(t *testing.T) {
	got := createdTargets(t, func(s *v1alpha1.K0sUpgradeSpec) {
		s.Targets.Workers.Discovery.Static = &v1alpha1.StaticDiscovery{Nodes: []string{"w1", "w2"}}
	})

	want := autopilot.Discovery{Static: &autopilot.StaticDiscovery{Nodes: []string{"w1", "w2"}}}
	if workers := got.Workers.Discovery; !reflect.DeepEqual(workers, want) {
		t.Errorf("workers discovery = %v, want %v", workers, want)
	}
}

func TestACustomWorkerSelectorKeepsItsLabelsAndFields(t *testing.T) {
	got := createdTargets(t, func(s *v1alpha1.K0sUpgradeSpec) {
		s.Targets.Workers.Discovery.Selector = &v1alpha1.SelectorDiscovery{Labels: "pool=batch", Fields: "metadata.name=w1"}
	})

	want := autopilot.Discovery{Selector: &autopilot.SelectorDiscovery{Labels: "pool=batch", Fields: "metadata.name=w1"}}
	if workers := got.Workers.Discovery; !reflect.DeepEqual(workers, want) {
		t.Errorf("workers discovery = %v, want %v", workers, want)
	}
}

func TestACustomControllerDiscoveryIsUsedAndControllersStayAtOneAtATime(t *testing.T) {
	got := createdTargets(t, func(s *v1alpha1.K0sUpgradeSpec) {
		s.Targets.Controllers.Discovery.Static = &v1alpha1.StaticDiscovery{Nodes: []string{"c1"}}
		s.Targets.Workers.Limits.Concurrent = 5
	})

	controllers := got.Controllers
	if want := (autopilot.Discovery{Static: &autopilot.StaticDiscovery{Nodes: []string{"c1"}}}); !reflect.DeepEqual(controllers.Discovery, want) {
		t.Errorf("controllers discovery = %v, want %v", controllers.Discovery, want)
	}
	if want := (autopilot.Limits{Concurrent: 1}); controllers.Limits != want {
		t.Errorf("controllers limits = %v, want %v", controllers.Limits, want)
	}
}

func TestTheWorkerConcurrencyIsCopiedToThePlan(t *testing.T) {
	got := createdTargets(t, func(s *v1alpha1.K0sUpgradeSpec) { s.Targets.Workers.Limits.Concurrent = 3 })

	if want := (autopilot.Limits{Concurrent: 3}); got.Workers.Limits != want {
		t.Errorf("workers limits = %v, want %v", got.Workers.Limits, want)
	}
}
