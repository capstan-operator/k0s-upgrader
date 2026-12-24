package k0supgrade_test

import (
	"slices"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/capstan-operator/capstan/operatortest"

	"github.com/capstan-operator/k0s-upgrader/api/autopilot"
	"github.com/capstan-operator/k0s-upgrader/controllers/k0supgrade"
	"github.com/capstan-operator/k0s-upgrader/tests/factory"
)

type fakeAutopilot struct {
	controllers map[string]string
	workers     map[string]string
	order       []string
	plan        *autopilot.Plan
	nodes       []autopilot.NodeStatus
	now         time.Time
	stuck       string
	failing     string
}

func newFakeAutopilot(controllers, workers []string, from release, kubelet release) *fakeAutopilot {
	f := &fakeAutopilot{controllers: map[string]string{}, workers: map[string]string{}, now: epoch}
	for _, name := range controllers {
		f.controllers[name] = from.name
		f.order = append(f.order, name)
	}
	for _, name := range workers {
		f.workers[name] = kubelet.name
		f.order = append(f.order, name)
	}

	return f
}

func (f *fakeAutopilot) objects() []client.Object {
	var objects []client.Object
	for _, name := range f.order {
		if version, ok := f.controllers[name]; ok {
			objects = append(objects, controlNode(name, version))
		} else {
			objects = append(objects, worker(name, f.workers[name]))
		}
	}
	if f.plan != nil {
		f.plan.Status.Commands = []autopilot.PlanCommandStatus{{
			State: f.plan.Status.State,
			K0sUpdate: &autopilot.K0sUpdateStatus{
				Controllers: f.signals(func(name string) bool { _, ok := f.controllers[name]; return ok }),
				Workers:     f.signals(func(name string) bool { _, ok := f.workers[name]; return ok }),
			},
		}}
		objects = append(objects, f.plan)
	}

	return objects
}

func (f *fakeAutopilot) signals(keep func(string) bool) []autopilot.NodeStatus {
	var kept []autopilot.NodeStatus
	for _, node := range f.nodes {
		if keep(node.Name) {
			kept = append(kept, node)
		}
	}

	return kept
}

func (f *fakeAutopilot) accept(outcome *operatortest.Outcome) {
	if len(outcome.Result.Deleted()) != 0 {
		f.plan, f.nodes = nil, nil
	}
	if len(outcome.Result.Applied()) == 0 {
		return
	}
	created := outcome.Applied[autopilot.Plan]("autopilot")
	f.plan = &autopilot.Plan{Name: "autopilot", Spec: autopilot.PlanSpec{ID: created.Spec.ID}, Status: autopilot.PlanStatus{State: "Schedulable"}}
	f.nodes = nil
	for _, name := range f.order {
		f.nodes = append(f.nodes, signalAt(name, "SignalPending", f.now))
	}
}

func (f *fakeAutopilot) tick(elapsed time.Duration, target release) {
	f.now = f.now.Add(elapsed)
	if f.plan == nil || f.plan.Status.State == "Completed" || faultyPlanStates[f.plan.Status.State] {
		return
	}
	for i, node := range f.nodes {
		if node.State == "SignalCompleted" {
			continue
		}
		switch {
		case node.Name == f.failing:
			f.nodes[i] = signalAt(node.Name, "SignalApplyFailed", f.now)
			f.plan.Status.State = "ApplyFailed"
		case node.Name == f.stuck && node.State == "SignalSent":
			f.plan.Status.State = "SchedulableWait"
		case node.State == "SignalPending":
			f.nodes[i] = signalAt(node.Name, "SignalSent", f.now)
		default:
			f.nodes[i] = signalAt(node.Name, "SignalCompleted", f.now)
			f.upgrade(node.Name, target)
		}

		return
	}
	f.plan.Status.State = "Completed"
}

func (f *fakeAutopilot) upgrade(name string, target release) {
	if _, ok := f.controllers[name]; ok {
		f.controllers[name] = target.name
		return
	}
	f.workers[name] = "v" + target.name[1:len(target.name)-len("+k0s.0")] + "+k0s"
}

func (f *fakeAutopilot) world(want release) world {
	w := world{want: want, now: f.now, plan: f.plan}
	for _, name := range f.order {
		if version, ok := f.controllers[name]; ok {
			w.controllers = append(w.controllers, find(releases, version))
		} else {
			w.kubelets = append(w.kubelets, find(kubeletReleases, f.workers[name]))
		}
	}
	w.planOurs = f.plan != nil && f.plan.Spec.ID == "upgrade-"+want.name

	return w
}

func find(from []release, name string) release {
	for _, r := range from {
		if r.name == name {
			return r
		}
	}
	panic("unknown release " + name)
}

type journey struct {
	reasons []string
	last    *operatortest.Outcome
	message string
}

func (j journey) never(reason string) bool {
	return !slices.Contains(j.reasons, reason)
}

func run(t *testing.T, f *fakeAutopilot, want release, steps int, every time.Duration) journey {
	t.Helper()
	var j journey
	for range steps {
		w := f.world(want)
		upgrade := factory.K0sUpgrade(wanting(want.name))
		outcome := operatortest.Reconcile(t, k0supgrade.Reconcile, upgrade, operatortest.WithObjects(f.objects()...), operatortest.WithNow(f.now))
		for _, v := range violations(w, upgrade, outcome) {
			t.Errorf("at %s: %s", f.now.Format(time.TimeOnly), v)
		}
		readiness := outcome.Result.Readiness()
		j.reasons = append(j.reasons, readiness.Reason)
		j.last, j.message = outcome, readiness.Message
		if readiness.Status == metav1.ConditionTrue || readiness.Reason == "Failed" || readiness.Reason == "Stalled" {
			return j
		}
		f.accept(outcome)
		f.tick(every, want)
	}

	return j
}

func TestAClusterWhoseAutopilotCompletesEveryNodeEndsDoneWithEveryNodeUpgraded(t *testing.T) {
	want := find(releases, "v1.34.3+k0s.0")
	f := newFakeAutopilot([]string{"sol", "luna"}, []string{"bilbo", "frodo"}, find(releases, "v1.34.2+k0s.0"), find(kubeletReleases, "v1.34.2+k0s"))

	j := run(t, f, want, 60, time.Minute)

	j.last.AssertReady("Done")
	for name, version := range f.controllers {
		if version != want.name {
			t.Errorf("controller %s runs %s", name, version)
		}
	}
	if !j.never("Stalled") || !j.never("Failed") {
		t.Errorf("reasons = %v, want no Stalled and no Failed", j.reasons)
	}
}

func TestAnAutopilotThatStaysOnOneNodeEndsStalledNamingTheNodeAndNeverDone(t *testing.T) {
	want := find(releases, "v1.34.3+k0s.0")
	f := newFakeAutopilot([]string{"sol"}, []string{"luna", "bilbo"}, find(releases, "v1.34.2+k0s.0"), find(kubeletReleases, "v1.34.2+k0s"))
	f.stuck = "luna"

	j := run(t, f, want, 200, time.Minute)

	j.last.AssertNotReady("Stalled")
	if j.message != "no progress for 31m: luna SignalSent, bilbo SignalPending" {
		t.Errorf("message = %q", j.message)
	}
	if !j.never("Done") || f.plan == nil {
		t.Errorf("reasons %v, plan kept %t, want never Done and the Plan kept", j.reasons, f.plan != nil)
	}
}

func TestAnAutopilotThatFailsANodeEndsFailedAndKeepsThePlan(t *testing.T) {
	want := find(releases, "v1.34.3+k0s.0")
	f := newFakeAutopilot([]string{"sol"}, []string{"luna"}, find(releases, "v1.34.2+k0s.0"), find(kubeletReleases, "v1.34.2+k0s"))
	f.failing = "luna"

	j := run(t, f, want, 60, time.Minute)

	j.last.AssertNotReady("Failed")
	if !j.never("Done") || f.plan == nil {
		t.Errorf("reasons %v, plan kept %t, want never Done and the Plan kept", j.reasons, f.plan != nil)
	}
}
