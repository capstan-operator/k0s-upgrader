package feature_test

import (
	"testing"

	"github.com/capstan-operator/k0s-upgrader/api/v1alpha1"
	"github.com/capstan-operator/k0s-upgrader/tests"
	"github.com/capstan-operator/k0s-upgrader/tests/factory"
)

func TestAVersionThatIsNotAK0sVersionIsRejectedByTheAPIServer(t *testing.T) {
	cluster := tests.New(t)

	for _, version := range []string{"1.34.3+k0s.0", "v1.34.3", "v1.34.3+k0s", "v1.34.3-rc1+k0s.0", ""} {
		cluster.AssertCreateRejected(factory.K0sUpgrade(func(u *v1alpha1.K0sUpgrade) { u.Spec.Version = version }), "version")
	}
}

func TestAK0sVersionWithABuildNumberIsAccepted(t *testing.T) {
	cluster := tests.New(t)

	cluster.Create(factory.K0sUpgrade())

	cluster.AssertExists[v1alpha1.K0sUpgrade]("cluster")
}
