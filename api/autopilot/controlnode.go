package autopilot

import (
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/capstan-operator/capstan"
)

// ControlNode is a controller node that autopilot knows.
type ControlNode struct {
	operator.Resource

	Status ControlNodeStatus `json:"status,omitzero"`
}

func (c *ControlNode) DeepCopyObject() runtime.Object { return operator.Copy(c) }

func (*ControlNode) Scope() operator.Scope { return operator.ClusterScoped }

// ControlNodeStatus is what autopilot reports about a controller node.
type ControlNodeStatus struct {
	K0sVersion string `json:"k0sVersion,omitempty"`
}
