package feature_test

import (
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/capstan-operator/k0s-upgrader/api/v1alpha1"
	"github.com/capstan-operator/k0s-upgrader/tests"
	"github.com/capstan-operator/k0s-upgrader/tests/factory"
)

func TestAVersionThatIsNotAK0sVersionIsRejectedByTheAPIServer(t *testing.T) {
	cluster := tests.New(t)

	for _, version := range []string{"1.34.3+k0s.0", "v1.34.3", "v1.34.3+k0s", "v1.34.3-rc1+k0s.0", "v1.30.2", "v1.30.2+foo", "v1.30.2-rc.1+k0s.0", "v01.30.2+k0s.0", ""} {
		cluster.AssertCreateRejected(factory.K0sUpgrade(func(u *v1alpha1.K0sUpgrade) { u.Spec.Version = version }), "version")
	}
}

func TestAK0sVersionWithABuildNumberIsAccepted(t *testing.T) {
	cluster := tests.New(t)

	cluster.Create(factory.K0sUpgrade(func(u *v1alpha1.K0sUpgrade) { u.Spec.Version = "v1.34.3+k0s.12" }))

	cluster.AssertExists[v1alpha1.K0sUpgrade]("cluster")
}

func TestAWindowWithABadStartOrDurationIsRejectedByTheAPIServer(t *testing.T) {
	cluster := tests.New(t)

	for _, start := range []string{"3:00", "24:00", "03:60", "0300", ""} {
		cluster.AssertCreateRejected(factory.K0sUpgrade(func(u *v1alpha1.K0sUpgrade) {
			u.Spec.Window = &v1alpha1.Window{Start: start, Duration: "2h"}
		}), "start")
	}
	for _, duration := range []string{"25h", "24h1s", "0s", "-1h", "soon"} {
		cluster.AssertCreateRejected(factory.K0sUpgrade(func(u *v1alpha1.K0sUpgrade) {
			u.Spec.Window = &v1alpha1.Window{Start: "03:00", Duration: duration}
		}), "duration")
	}
}

func TestAWindowOfExactlyOneDayIsAccepted(t *testing.T) {
	cluster := tests.New(t)

	cluster.Create(factory.K0sUpgrade(func(u *v1alpha1.K0sUpgrade) {
		u.Spec.Window = &v1alpha1.Window{Start: "03:00", Duration: "24h"}
	}))

	if got := cluster.Get[v1alpha1.K0sUpgrade]("cluster").Spec.Window.TimeZone; got != "UTC" {
		t.Errorf("timeZone = %q, want the UTC default", got)
	}
}

func TestADiscoveryWithBothStaticAndSelectorIsRejectedByTheAPIServer(t *testing.T) {
	cluster := tests.New(t)

	cluster.AssertCreateRejected(factory.K0sUpgrade(func(u *v1alpha1.K0sUpgrade) {
		u.Spec.Targets.Workers.Discovery = v1alpha1.Discovery{
			Static:   &v1alpha1.StaticDiscovery{Nodes: []string{"w1"}},
			Selector: &v1alpha1.SelectorDiscovery{Labels: "a=b"},
		}
	}), "static or selector")
	cluster.AssertCreateRejected(factory.K0sUpgrade(func(u *v1alpha1.K0sUpgrade) {
		u.Spec.Targets.Controllers.Discovery = v1alpha1.Discovery{
			Static:   &v1alpha1.StaticDiscovery{Nodes: []string{"c1"}},
			Selector: &v1alpha1.SelectorDiscovery{},
		}
	}), "static or selector")
}

func TestWorkerConcurrencyBelowOneIsRejectedAndOmittedDefaultsToOne(t *testing.T) {
	cluster := tests.New(t)

	cluster.AssertCreateRejected(factory.K0sUpgrade(func(u *v1alpha1.K0sUpgrade) { u.Spec.Targets.Workers.Limits.Concurrent = -1 }), "concurrent")
	cluster.Create(factory.K0sUpgrade())

	if got := cluster.Get[v1alpha1.K0sUpgrade]("cluster").Spec.Targets.Workers.Limits.Concurrent; got != 1 {
		t.Errorf("concurrent = %d, want 1", got)
	}
}

func TestAnExplicitWorkerConcurrencyOfZeroIsRejectedByTheAPIServer(t *testing.T) {
	cluster := tests.New(t)
	raw := &unstructured.Unstructured{Object: map[string]any{
		"spec": map[string]any{
			"version": "v1.34.3+k0s.0",
			"targets": map[string]any{"workers": map[string]any{"limits": map[string]any{"concurrent": int64(0)}}},
		},
	}}
	raw.SetGroupVersionKind(v1alpha1.GroupVersion.WithKind("K0sUpgrade"))
	raw.SetName("zero")

	cluster.AssertCreateRejected(raw, "concurrent")
}
