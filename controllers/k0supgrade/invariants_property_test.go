package k0supgrade_test

import (
	"testing"

	"pgregory.net/rapid"

	"github.com/capstan-operator/capstan/operatortest"

	"github.com/capstan-operator/k0s-upgrader/controllers/k0supgrade"
)

type rapidTB struct {
	testing.TB
	r *rapid.T
}

func (b rapidTB) Helper()                           { b.r.Helper() }
func (b rapidTB) Fatalf(format string, args ...any) { b.r.Fatalf(format, args...) }
func (b rapidTB) Fatal(args ...any)                 { b.r.Fatal(args...) }
func (b rapidTB) Errorf(format string, args ...any) { b.r.Errorf(format, args...) }
func (b rapidTB) Error(args ...any)                 { b.r.Error(args...) }
func (b rapidTB) Logf(format string, args ...any)   { b.r.Logf(format, args...) }

func TestTheInvariantsHoldForAnyClusterStateAndPlan(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		w := drawWorld(rt)
		upgrade := w.upgrade()
		outcome := operatortest.Reconcile(rapidTB{t, rt}, k0supgrade.Reconcile, upgrade, operatortest.WithObjects(w.objects()...), operatortest.WithNow(w.now))

		for _, v := range violations(w, upgrade, outcome) {
			rt.Error(v)
		}
	})
}
