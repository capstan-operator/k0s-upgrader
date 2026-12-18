// Package tests boots the operator against a test cluster.
package tests

import (
	"testing"

	"github.com/capstan-operator/capstan/operatortest"

	"github.com/capstan-operator/k0s-upgrader/bootstrap"
)

// New boots the operator from bootstrap.Options() against a test cluster.
func New(t testing.TB, with ...operatortest.Option) *operatortest.Cluster {
	t.Helper()

	return operatortest.New(t, bootstrap.Options(), with...)
}
