package feature_test

import (
	"testing"

	"github.com/capstan-operator/k0s-upgrader/api/v1alpha1"
	"github.com/capstan-operator/k0s-upgrader/tests"
	"github.com/capstan-operator/k0s-upgrader/tests/factory"
)

func TestTheOperatorStartsAndItsCachesSyncWhenTheAutopilotCRDsArePresent(t *testing.T) {
	cluster := tests.New(t)

	cluster.Create(factory.K0sUpgrade())

	cluster.AssertCondition[v1alpha1.K0sUpgrade]("cluster", "Ready", "False")
}
