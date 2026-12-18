package feature_test

import (
	"context"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/capstan-operator/capstan/operatortest"

	"github.com/capstan-operator/k0s-upgrader/api/autopilot"
	"github.com/capstan-operator/k0s-upgrader/api/v1alpha1"
	"github.com/capstan-operator/k0s-upgrader/tests"
	"github.com/capstan-operator/k0s-upgrader/tests/factory"
)

func reportControlNode(t *testing.T, cluster *operatortest.Cluster, name, version string) {
	t.Helper()
	node := &unstructured.Unstructured{}
	node.SetGroupVersionKind(autopilot.ControlNodeKind)
	node.SetName(name)
	cluster.Create(node)

	node.Object["status"] = map[string]any{"k0sVersion": version}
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

func getPlan(ctx context.Context, cluster *operatortest.Cluster) *unstructured.Unstructured {
	plan := &unstructured.Unstructured{}
	plan.SetGroupVersionKind(autopilot.PlanKind)
	if err := cluster.Client().Get(ctx, client.ObjectKey{Name: "autopilot"}, plan); err != nil {
		return nil
	}

	return plan
}

func planID(plan *unstructured.Unstructured) string {
	id, _, _ := unstructured.NestedString(plan.Object, "spec", "id")

	return id
}

func waitForPlan(t *testing.T, cluster *operatortest.Cluster, id string) *unstructured.Unstructured {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if plan := getPlan(t.Context(), cluster); plan != nil && planID(plan) == id {
			t.Cleanup(func() { _ = cluster.Client().Delete(context.WithoutCancel(t.Context()), plan) })

			return plan
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("no autopilot Plan with id %s appeared", id)

	return nil
}

func TestAClusterBehindTheWantedVersionGetsAnAutopilotPlanAndIsMarkedProgressing(t *testing.T) {
	cluster := tests.New(t)
	reportControlNode(t, cluster, "controller-0", "v1.34.2+k0s.0")
	reportWorker(t, cluster, "worker-0", "v1.34.2+k0s")

	cluster.Create(factory.K0sUpgrade())

	plan := waitForPlan(t, cluster, "upgrade-v1.34.3+k0s.0")
	commands, _, _ := unstructured.NestedSlice(plan.Object, "spec", "commands")
	update, _, _ := unstructured.NestedMap(commands[0].(map[string]any), "k0supdate")
	if update["version"] != "v1.34.3+k0s.0" {
		t.Errorf("version = %v, want v1.34.3+k0s.0", update["version"])
	}
	for platform, arch := range map[string]string{"linux-amd64": "amd64", "linux-arm64": "arm64"} {
		url, _, _ := unstructured.NestedString(update, "platforms", platform, "url")
		want := "https://github.com/k0sproject/k0s/releases/download/v1.34.3%2Bk0s.0/k0s-v1.34.3%2Bk0s.0-" + arch
		if url != want {
			t.Errorf("%s url = %q, want %q", platform, url, want)
		}
	}
	workers, _, _ := unstructured.NestedMap(update, "targets", "workers")
	if got, _, _ := unstructured.NestedString(workers, "discovery", "selector", "labels"); got != "!node-role.kubernetes.io/control-plane" {
		t.Errorf("worker selector = %q, want the non control-plane selector", got)
	}
	if _, found, _ := unstructured.NestedMap(update, "targets", "controllers", "discovery", "selector"); !found {
		t.Error("controllers have no selector discovery")
	}
	cluster.AssertThat("cluster", "status.version of the lowest control node", func(u *v1alpha1.K0sUpgrade) bool { return u.Status.Version == "v1.34.2+k0s.0" })
	cluster.AssertCondition[v1alpha1.K0sUpgrade]("cluster", "Progressing", metav1.ConditionTrue, "Upgrading")
}

func TestACompletedPlanForAnOldVersionIsDeletedAndRecreatedForTheNewVersion(t *testing.T) {
	cluster := tests.New(t)
	reportControlNode(t, cluster, "controller-0", "v1.34.2+k0s.0")
	old := &unstructured.Unstructured{Object: map[string]any{"spec": map[string]any{
		"id":        "upgrade-v1.34.2+k0s.0",
		"timestamp": "now",
		"commands": []any{map[string]any{"k0supdate": map[string]any{
			"version":   "v1.34.2+k0s.0",
			"platforms": map[string]any{"linux-amd64": map[string]any{"url": "https://example.test/k0s"}},
			"targets": map[string]any{
				"controllers": map[string]any{"discovery": map[string]any{"selector": map[string]any{}}},
			},
		}}},
	}}}
	old.SetGroupVersionKind(autopilot.PlanKind)
	old.SetName("autopilot")
	cluster.Create(old)
	old.Object["status"] = map[string]any{
		"state":    "Completed",
		"commands": []any{map[string]any{"id": int64(0), "state": "Completed"}},
	}
	if err := cluster.Client().Status().Update(t.Context(), old); err != nil {
		t.Fatalf("complete the old Plan: %v", err)
	}

	cluster.Create(factory.K0sUpgrade())

	waitForPlan(t, cluster, "upgrade-v1.34.3+k0s.0")
}

func TestAClusterAlreadyOnTheWantedVersionIsUpToDateAndGetsNoPlan(t *testing.T) {
	cluster := tests.New(t)
	reportControlNode(t, cluster, "controller-0", "v1.34.3+k0s.0")

	cluster.Create(factory.K0sUpgrade())

	cluster.AssertCondition[v1alpha1.K0sUpgrade]("cluster", "Ready", metav1.ConditionTrue, "UpToDate")
	if plan := getPlan(t.Context(), cluster); plan != nil {
		t.Errorf("an autopilot Plan %s exists, want none", planID(plan))
	}
}
