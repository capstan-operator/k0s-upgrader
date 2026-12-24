package k0supgrade_test

import (
	"fmt"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/capstan-operator/capstan/operatortest"

	"github.com/capstan-operator/k0s-upgrader/api/autopilot"
	"github.com/capstan-operator/k0s-upgrader/api/v1alpha1"
)

type observed struct {
	w                world
	upgrade          *v1alpha1.K0sUpgrade
	outcome          *operatortest.Outcome
	readiness        *metav1.Condition
	ready            bool
	applied, deleted int
	blocked          bool
	found            []string
}

func (o *observed) report(format string, args ...any) {
	o.found = append(o.found, fmt.Sprintf(format, args...))
}

func (o *observed) reason() string {
	if o.readiness == nil {
		return ""
	}

	return o.readiness.Reason
}

func (o *observed) ourActivePlan() bool {
	return o.w.planOurs && o.w.planUnfinished() && !o.w.planFaulty()
}

var invariants = []func(*observed){
	doneOnlyWhenEverythingIsUpgraded,
	ourFaultyPlanIsNeverReady,
	ourUnfinishedPlanIsNeverReady,
	downgradesAndSkipsAreBlockedAndTouchNothing,
	noPlanIsCreatedOverAnActivePlan,
	stalledTouchesNothingAndSaysHowLong,
	ourActivePlanIsLeftAlone,
	ourUnfinishedPlanShowsProgress,
	ourActivePlanIsRequeuedAndStalledOnlyWhenOld,
}

func violations(w world, upgrade *v1alpha1.K0sUpgrade, outcome *operatortest.Outcome) []string {
	o := &observed{w: w, upgrade: upgrade, outcome: outcome, readiness: outcome.Result.Readiness()}
	o.ready = o.readiness != nil && o.readiness.Status == metav1.ConditionTrue
	o.applied, o.deleted = len(outcome.Result.Applied()), len(outcome.Result.Deleted())
	o.blocked = isDowngradeOrSkip(w)
	for _, check := range invariants {
		check(o)
	}

	return o.found
}

func isDowngradeOrSkip(w world) bool {
	low := w.lowestController()
	if w.want.rank < low.rank {
		return true
	}
	kubeletMinor, hasKubelet := w.lowestKubeletMinor()

	return w.want.rank > low.rank && hasKubelet && w.want.minor > kubeletMinor+1
}

func doneOnlyWhenEverythingIsUpgraded(o *observed) {
	if !o.ready || o.reason() != "Done" {
		return
	}
	for _, c := range o.w.controllers {
		if c.rank < o.w.want.rank {
			o.report("Ready Done while a control node runs %s and %s is wanted", c.name, o.w.want.name)
		}
	}
	if o.w.ourPlanUnfinishedOrFaulty() {
		o.report("Ready Done while our Plan is %q", o.w.plan.Status.State)
	}
}

func ourFaultyPlanIsNeverReady(o *observed) {
	if o.w.planOurs && o.w.planFaulty() && o.ready {
		o.report("Ready with reason %s while our Plan is %s", o.reason(), o.w.plan.Status.State)
	}
}

func ourUnfinishedPlanIsNeverReady(o *observed) {
	if o.ourActivePlan() && o.ready {
		o.report("Ready with reason %s while our Plan is %s", o.reason(), o.w.plan.Status.State)
	}
}

func downgradesAndSkipsAreBlockedAndTouchNothing(o *observed) {
	if !o.blocked {
		return
	}
	if o.applied != 0 || o.deleted != 0 {
		o.report("a downgrade or minor skip applied %d and deleted %d objects", o.applied, o.deleted)
	}
	if o.reason() != "Blocked" {
		o.report("a downgrade or minor skip is not reported as Blocked")
	}
}

func noPlanIsCreatedOverAnActivePlan(o *observed) {
	if o.applied != 0 && o.w.planUnfinished() && !o.w.planFaulty() {
		o.report("created a Plan while the Plan %s is %s", o.w.plan.Spec.ID, o.w.plan.Status.State)
	}
}

func stalledTouchesNothingAndSaysHowLong(o *observed) {
	if o.reason() != "Stalled" {
		return
	}
	if o.applied != 0 || o.deleted != 0 {
		o.report("Stalled touched the Plan")
	}
	if !o.w.ourPlanUnfinishedOrFaulty() || o.w.planFaulty() {
		o.report("Stalled without an unfinished Plan of ours")
	}
	if !strings.HasPrefix(o.readiness.Message, "no progress for ") {
		o.report("Stalled message %q does not say how long", o.readiness.Message)
	}
}

func ourActivePlanIsLeftAlone(o *observed) {
	if o.ourActivePlan() && !o.ready && (o.applied != 0 || o.deleted != 0) {
		o.report("touched our own unfinished Plan")
	}
}

func ourUnfinishedPlanShowsProgress(o *observed) {
	if o.w.planOurs && o.w.planUnfinished() && !o.blocked && o.upgrade.Status.Progress != progressWanted(o.w) {
		o.report("Progress = %q, want %q", o.upgrade.Status.Progress, progressWanted(o.w))
	}
}

func ourActivePlanIsRequeuedAndStalledOnlyWhenOld(o *observed) {
	if !o.ourActivePlan() || o.blocked {
		return
	}
	if o.outcome.RequeueAfter() == 0 {
		o.report("our unfinished Plan is not requeued")
	}
	if want := stallExpected(o.w); o.reason() != want {
		o.report("our unfinished Plan should be %s, got %+v", want, o.readiness)
	}
}

func stallExpected(w world) string {
	var newest time.Time
	pending := false
	for _, command := range w.plan.Status.Commands {
		if command.K0sUpdate == nil {
			continue
		}
		for _, node := range append(append([]autopilot.NodeStatus{}, command.K0sUpdate.Controllers...), command.K0sUpdate.Workers...) {
			if node.LastUpdatedTimestamp.After(newest) {
				newest = node.LastUpdatedTimestamp.Time
			}
			pending = pending || node.State != "SignalCompleted"
		}
	}
	if newest.IsZero() || !pending {
		return "Upgrading"
	}
	if w.now.Sub(newest) > 30*time.Minute {
		return "Stalled"
	}

	return "Upgrading"
}

func progressWanted(w world) string {
	status := w.plan.Status.Commands
	total, done := 0, 0
	for _, command := range status {
		if command.K0sUpdate == nil {
			continue
		}
		for _, node := range append(append([]autopilot.NodeStatus{}, command.K0sUpdate.Controllers...), command.K0sUpdate.Workers...) {
			total++
			if node.State == "SignalCompleted" {
				done++
			}
		}
	}
	if total == 0 {
		return ""
	}

	return fmt.Sprintf("%d/%d", done, total)
}
