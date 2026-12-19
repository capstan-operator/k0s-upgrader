package k0supgrade_test

import (
	"fmt"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"sigs.k8s.io/controller-runtime/pkg/client"

	"pgregory.net/rapid"

	"github.com/capstan-operator/k0s-upgrader/api/autopilot"
	"github.com/capstan-operator/k0s-upgrader/api/v1alpha1"
)

type release struct {
	name  string
	rank  int
	minor int
}

var releases = []release{
	{"v1.33.9+k0s.1", 0, 33},
	{"v1.34.2+k0s.0", 1, 34},
	{"v1.34.3+k0s.0", 2, 34},
	{"v1.34.3+k0s.10", 3, 34},
	{"v1.35.0+k0s.0", 4, 35},
}

var kubeletReleases = []release{
	{"v1.33.9+k0s", 0, 33},
	{"v1.34.2+k0s", 1, 34},
	{"v1.34.3+k0s", 2, 34},
	{"v1.35.0+k0s", 3, 35},
}

var planStates = []string{
	"", "Completed", "SchedulableWait", "Schedulable", "Warning", "ApplyFailed",
	"IncompleteTargets", "Restricted", "MissingSignalNode", "InconsistentTargets",
}

var signalStates = []string{
	"SignalPending", "SignalSent", "SignalCompleted",
	"SignalApplyFailed", "SignalMissingNode", "SignalMissingPlatform",
}

var faultyPlanStates = map[string]bool{
	"Warning": true, "ApplyFailed": true, "IncompleteTargets": true,
	"Restricted": true, "MissingSignalNode": true, "InconsistentTargets": true,
}

var epoch = time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

type world struct {
	want        release
	controllers []release
	kubelets    []release
	plan        *autopilot.Plan
	planOurs    bool
	now         time.Time
	paused      bool
	window      *v1alpha1.Window
}

func (w world) upgrade() *v1alpha1.K0sUpgrade {
	upgrade := &v1alpha1.K0sUpgrade{Name: "cluster", Spec: v1alpha1.K0sUpgradeSpec{Version: w.want.name, Paused: w.paused, Window: w.window}}

	return upgrade
}

func (w world) objects() []client.Object {
	var objects []client.Object
	for i, c := range w.controllers {
		objects = append(objects, controlNode(fmt.Sprintf("c%d", i), c.name))
	}
	for i, k := range w.kubelets {
		objects = append(objects, worker(fmt.Sprintf("w%d", i), k.name))
	}
	if w.plan != nil {
		objects = append(objects, w.plan)
	}

	return objects
}

func (w world) lowestController() release {
	low := w.controllers[0]
	for _, c := range w.controllers {
		if c.rank < low.rank {
			low = c
		}
	}

	return low
}

func (w world) lowestKubeletMinor() (int, bool) {
	if len(w.kubelets) == 0 {
		return 0, false
	}
	low := w.kubelets[0].minor
	for _, k := range w.kubelets {
		low = min(low, k.minor)
	}

	return low, true
}

func (w world) planUnfinished() bool {
	return w.plan != nil && w.plan.Status.State != "Completed"
}

func (w world) planFaulty() bool {
	return w.plan != nil && faultyPlanStates[w.plan.Status.State]
}

func (w world) ourPlanUnfinishedOrFaulty() bool {
	return w.plan != nil && w.planOurs && (w.planUnfinished() || w.planFaulty())
}

func drawRelease(t *rapid.T, label string, from []release) release {
	return rapid.SampledFrom(from).Draw(t, label)
}

func drawWorld(t *rapid.T) world {
	w := world{
		want: drawRelease(t, "want", releases),
		now:  epoch,
	}
	w.controllers = rapid.SliceOfN(rapid.SampledFrom(releases), 1, 3).Draw(t, "controllers")
	w.kubelets = rapid.SliceOfN(rapid.SampledFrom(kubeletReleases), 0, 3).Draw(t, "kubelets")
	w.paused = rapid.Bool().Draw(t, "paused")
	if rapid.Bool().Draw(t, "windowed") {
		w.window = &v1alpha1.Window{
			Start:    fmt.Sprintf("%02d:00", rapid.IntRange(0, 23).Draw(t, "windowStart")),
			Duration: fmt.Sprintf("%dh", rapid.IntRange(1, 24).Draw(t, "windowLength")),
			TimeZone: "UTC",
		}
	}
	if rapid.Bool().Draw(t, "hasPlan") {
		w.planOurs = rapid.Bool().Draw(t, "planOurs")
		id := "upgrade-" + w.want.name
		if !w.planOurs {
			id = "upgrade-" + drawRelease(t, "planRelease", releases).name
			w.planOurs = id == "upgrade-"+w.want.name
		}
		w.plan = drawPlan(t, id, w.now)
	}

	return w
}

func drawPlan(t *rapid.T, id string, now time.Time) *autopilot.Plan {
	state := rapid.SampledFrom(planStates).Draw(t, "planState")
	signals := func(label string, prefix string) []autopilot.NodeStatus {
		count := rapid.IntRange(0, 3).Draw(t, label+"Count")
		nodes := make([]autopilot.NodeStatus, count)
		for i := range nodes {
			ago := rapid.SampledFrom([]time.Duration{-1, 0, 5 * time.Minute, 29 * time.Minute, 31 * time.Minute, 3 * time.Hour, 20 * time.Hour}).Draw(t, label+"Age")
			nodes[i] = autopilot.NodeStatus{Name: fmt.Sprintf("%s%d", prefix, i), State: rapid.SampledFrom(signalStates).Draw(t, label+"Signal")}
			if ago >= 0 {
				nodes[i].LastUpdatedTimestamp = metav1.NewTime(now.Add(-ago))
			}
		}

		return nodes
	}

	return planWithNodes(id, state, signals("controller", "c"), signals("worker", "w"), "")
}
