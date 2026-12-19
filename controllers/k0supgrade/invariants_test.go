package k0supgrade_test

import (
	"fmt"
	"strings"
	"time"

	"github.com/capstan-operator/capstan/operatortest"

	"github.com/capstan-operator/k0s-upgrader/api/autopilot"
	"github.com/capstan-operator/k0s-upgrader/api/v1alpha1"
)

func violations(w world, upgrade *v1alpha1.K0sUpgrade, outcome *operatortest.Outcome) []string {
	var found []string
	report := func(format string, args ...any) { found = append(found, fmt.Sprintf(format, args...)) }

	readiness := outcome.Result.Readiness()
	ready := readiness != nil && readiness.Ready
	applied, deleted := len(outcome.Result.Applied()), len(outcome.Result.Deleted())

	if ready && readiness.Reason == "Done" {
		for _, c := range w.controllers {
			if c.rank < w.want.rank {
				report("Ready Done while a control node runs %s and %s is wanted", c.name, w.want.name)
			}
		}
		if w.ourPlanUnfinishedOrFaulty() {
			report("Ready Done while our Plan is %q", w.plan.Status.State)
		}
	}

	if w.planOurs && w.planFaulty() && ready {
		report("Ready with reason %s while our Plan is %s", readiness.Reason, w.plan.Status.State)
	}

	if w.planOurs && w.planUnfinished() && !w.planFaulty() && ready {
		report("Ready with reason %s while our Plan is %s", readiness.Reason, w.plan.Status.State)
	}

	low := w.lowestController()
	downgrade := w.want.rank < low.rank
	kubeletMinor, hasKubelet := w.lowestKubeletMinor()
	skip := !downgrade && w.want.rank > low.rank && hasKubelet && w.want.minor > kubeletMinor+1
	if (downgrade || skip) && (applied != 0 || deleted != 0) {
		report("a downgrade or minor skip applied %d and deleted %d objects", applied, deleted)
	}
	if (downgrade || skip) && (readiness == nil || readiness.Reason != "Blocked") {
		report("a downgrade or minor skip is not reported as Blocked")
	}

	if applied != 0 && w.planUnfinished() && !w.planFaulty() {
		report("created a Plan while the Plan %s is %s", w.plan.Spec.ID, w.plan.Status.State)
	}

	if readiness != nil && readiness.Reason == "Stalled" {
		if applied != 0 || deleted != 0 {
			report("Stalled touched the Plan")
		}
		if !w.ourPlanUnfinishedOrFaulty() || w.planFaulty() {
			report("Stalled without an unfinished Plan of ours")
		}
		if !strings.HasPrefix(readiness.Message, "no progress for ") {
			report("Stalled message %q does not say how long", readiness.Message)
		}
	}

	if w.planOurs && w.planUnfinished() && !w.planFaulty() && !ready && (applied != 0 || deleted != 0) {
		report("touched our own unfinished Plan")
	}

	if w.planOurs && w.planUnfinished() && !downgrade && !skip && upgrade.Status.Progress != progressWanted(w) {
		report("Progress = %q, want %q", upgrade.Status.Progress, progressWanted(w))
	}

	if w.planOurs && w.planUnfinished() && !w.planFaulty() && !downgrade && !skip {
		if outcome.RequeueAfter() == 0 {
			report("our unfinished Plan is not requeued")
		}
		want, decided := stallExpected(w)
		if decided && (readiness == nil || readiness.Reason != want) {
			report("our unfinished Plan should be %s, got %+v", want, readiness)
		}
	}

	return found
}

func stallExpected(w world) (string, bool) {
	var newest time.Time
	pending := false
	for _, command := range w.plan.Status.Commands {
		if command.K0sUpdate == nil {
			continue
		}
		for _, node := range append(append([]autopilot.NodeStatus{}, command.K0sUpdate.Controllers...), command.K0sUpdate.Workers...) {
			if node.LastUpdatedTimestamp.Time.After(newest) {
				newest = node.LastUpdatedTimestamp.Time
			}
			pending = pending || node.State != "SignalCompleted"
		}
	}
	if newest.IsZero() || !pending {
		return "Upgrading", true
	}
	if w.now.Sub(newest) > 30*time.Minute {
		return "Stalled", true
	}

	return "Upgrading", true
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
