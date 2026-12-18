package feature_test

import (
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/capstan-operator/capstan/operatortest"

	"github.com/capstan-operator/k0s-upgrader/api/autopilot"
	"github.com/capstan-operator/k0s-upgrader/api/v1alpha1"
	"github.com/capstan-operator/k0s-upgrader/tests"
	"github.com/capstan-operator/k0s-upgrader/tests/factory"
)

func reportControlNode(t *testing.T, cluster *operatortest.Cluster, name, version string) {
	t.Helper()
	node := &autopilot.ControlNode{Name: name}
	cluster.Create(node)

	node.Status.K0sVersion = version
	if err := cluster.Client().Status().Update(t.Context(), node); err != nil {
		t.Fatalf("report the k0s version of ControlNode %s: %v", name, err)
	}
}

func reportWorker(t *testing.T, cluster *operatortest.Cluster, name, kubelet string) {
	t.Helper()
	node := &corev1.Node{Name: name}
	cluster.Create(node)

	node.Status.NodeInfo.KubeletVersion = kubelet
	if err := cluster.Client().Status().Update(t.Context(), node); err != nil {
		t.Fatalf("report the kubelet version of Node %s: %v", name, err)
	}
}

func getPlan(ctx context.Context, cluster *operatortest.Cluster) *autopilot.Plan {
	plan := &autopilot.Plan{}
	if err := cluster.Client().Get(ctx, client.ObjectKey{Name: "autopilot"}, plan); err != nil {
		return nil
	}

	return plan
}

func waitForPlan(t *testing.T, cluster *operatortest.Cluster, id string) *autopilot.Plan {
	t.Helper()
	cluster.AssertThat[autopilot.Plan]("autopilot", "id "+id, func(p *autopilot.Plan) bool { return p.Spec.ID == id })
	plan := getPlan(t.Context(), cluster)
	t.Cleanup(func() { _ = cluster.Client().Delete(context.WithoutCancel(t.Context()), plan) })

	return plan
}

func TestAClusterBehindTheWantedVersionGetsAnAutopilotPlanAndIsMarkedProgressing(t *testing.T) {
	cluster := tests.New(t)
	reportControlNode(t, cluster, "controller-0", "v1.34.2+k0s.0")
	reportWorker(t, cluster, "worker-0", "v1.34.2+k0s")

	cluster.Create(factory.K0sUpgrade())

	plan := waitForPlan(t, cluster, "upgrade-v1.34.3+k0s.0")
	update := plan.Spec.Commands[0].K0sUpdate
	if update.Version != "v1.34.3+k0s.0" {
		t.Errorf("version = %v, want v1.34.3+k0s.0", update.Version)
	}
	for platform, arch := range map[string]string{"linux-amd64": "amd64", "linux-arm64": "arm64"} {
		want := "https://github.com/k0sproject/k0s/releases/download/v1.34.3%2Bk0s.0/k0s-v1.34.3%2Bk0s.0-" + arch
		if url := update.Platforms[platform].URL; url != want {
			t.Errorf("%s url = %q, want %q", platform, url, want)
		}
	}
	if selector := update.Targets.Workers.Discovery.Selector; selector == nil || selector.Labels != "!node-role.kubernetes.io/control-plane" {
		t.Errorf("worker selector = %v, want the non control-plane selector", selector)
	}
	if update.Targets.Controllers.Discovery.Selector == nil {
		t.Error("controllers have no selector discovery")
	}
	cluster.AssertThat("cluster", "status.version of the lowest control node", func(u *v1alpha1.K0sUpgrade) bool { return u.Status.Version == "v1.34.2+k0s.0" })
	cluster.AssertCondition[v1alpha1.K0sUpgrade]("cluster", "Progressing", metav1.ConditionTrue, "Upgrading")
}

func TestACompletedPlanForAnOldVersionIsDeletedAndRecreatedForTheNewVersion(t *testing.T) {
	cluster := tests.New(t)
	reportControlNode(t, cluster, "controller-0", "v1.34.2+k0s.0")
	cluster.Create(factory.K0sUpgrade())
	old := waitForPlan(t, cluster, "upgrade-v1.34.3+k0s.0")

	err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		upgrade := cluster.Get[v1alpha1.K0sUpgrade]("cluster")
		upgrade.Spec.Version = "v1.35.0+k0s.0"

		return cluster.Client().Update(t.Context(), upgrade)
	})
	if err != nil {
		t.Fatalf("ask for the next version: %v", err)
	}

	old.Status = autopilot.PlanStatus{
		State:    "Completed",
		Commands: []autopilot.PlanCommandStatus{{State: "Completed"}},
	}
	if err := cluster.Client().Status().Update(t.Context(), old); err != nil {
		t.Fatalf("complete the old Plan: %v", err)
	}

	waitForPlan(t, cluster, "upgrade-v1.35.0+k0s.0")
}

func TestAClusterAlreadyOnTheWantedVersionIsDoneAndGetsNoPlan(t *testing.T) {
	cluster := tests.New(t)
	reportControlNode(t, cluster, "controller-0", "v1.34.3+k0s.0")

	cluster.Create(factory.K0sUpgrade())

	cluster.AssertReady[v1alpha1.K0sUpgrade]("cluster", "Done")
	if plan := getPlan(t.Context(), cluster); plan != nil {
		t.Errorf("an autopilot Plan %s exists, want none", plan.Spec.ID)
	}
}
