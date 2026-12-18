// Package tests boots the operator against a test cluster.
package tests

import (
	"path/filepath"
	"runtime"
	"sync"
	"testing"

	"github.com/capstan-operator/capstan"
	"github.com/capstan-operator/capstan/operatortest"
	"sigs.k8s.io/controller-runtime/pkg/envtest"

	"github.com/capstan-operator/k0s-upgrader/bootstrap"
)

var autopilotCRDs sync.Once

// New boots the operator from bootstrap.Options() against a test cluster that has the autopilot CRDs.
func New(t testing.TB, with ...operatortest.Option) *operatortest.Cluster {
	t.Helper()
	autopilotCRDs.Do(func() { installAutopilotCRDs(t) })

	return operatortest.New(t, bootstrap.Options(), with...)
}

func installAutopilotCRDs(t testing.TB) {
	t.Helper()
	bare := operatortest.New(t, operator.Options{Name: "k0s-upgrader", Group: bootstrap.Options().Group})
	_, file, _, _ := runtime.Caller(0)
	_, err := envtest.InstallCRDs(bare.RESTConfig(), envtest.CRDInstallOptions{
		Paths: []string{filepath.Join(filepath.Dir(file), "testdata", "autopilot")},
	})
	if err != nil {
		t.Fatalf("install the autopilot CRDs: %v", err)
	}
}
