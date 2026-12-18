// Package autopilot holds the k0s autopilot kinds that the operator reads and writes without importing k0s.
package autopilot

import (
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/capstan-operator/capstan"
)

var (
	PlanKind        = schema.GroupVersionKind{Group: "autopilot.k0sproject.io", Version: "v1beta2", Kind: "Plan"}
	ControlNodeKind = schema.GroupVersionKind{Group: "autopilot.k0sproject.io", Version: "v1beta2", Kind: "ControlNode"}
)

// Plan is an autopilot Plan held as unstructured data.
type Plan struct {
	unstructured.Unstructured
}

func (p *Plan) GetObjectKind() schema.ObjectKind {
	if p.GroupVersionKind() != PlanKind {
		p.SetGroupVersionKind(PlanKind)
	}

	return &p.Unstructured
}

func (p *Plan) DeepCopyObject() runtime.Object {
	return &Plan{Unstructured: *p.Unstructured.DeepCopy()}
}

func (*Plan) Scope() operator.Scope { return operator.ClusterScoped }
