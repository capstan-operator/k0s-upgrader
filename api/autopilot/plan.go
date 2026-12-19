// Package autopilot holds the k0s autopilot kinds that the operator reads and writes without importing k0s.
package autopilot

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/capstan-operator/capstan"
)

var GroupVersion = schema.GroupVersion{Group: "autopilot.k0sproject.io", Version: "v1beta2"}

// Plan is an autopilot Plan.
type Plan struct {
	operator.Resource

	Spec   PlanSpec   `json:"spec,omitzero"`
	Status PlanStatus `json:"status,omitzero"`
}

func (p *Plan) DeepCopyObject() runtime.Object { return operator.Copy(p) }

func (*Plan) Scope() operator.Scope { return operator.ClusterScoped }

// PlanSpec is what autopilot is asked to do.
type PlanSpec struct {
	ID        string        `json:"id,omitempty"`
	Timestamp string        `json:"timestamp,omitempty"`
	Commands  []PlanCommand `json:"commands,omitempty"`
}

// PlanCommand is one step of a Plan.
type PlanCommand struct {
	K0sUpdate *K0sUpdate `json:"k0supdate,omitempty"`
}

// K0sUpdate moves the nodes to a k0s version.
type K0sUpdate struct {
	Version   string              `json:"version,omitempty"`
	Platforms map[string]Platform `json:"platforms,omitempty"`
	Targets   Targets             `json:"targets,omitzero"`
}

// Platform is the download of k0s for one platform.
type Platform struct {
	URL string `json:"url,omitempty"`
}

// Targets holds the controller and the worker nodes to update.
type Targets struct {
	Controllers Target `json:"controllers,omitzero"`
	Workers     Target `json:"workers,omitzero"`
}

// Target chooses nodes and how many update at once.
type Target struct {
	Discovery Discovery `json:"discovery,omitzero"`
	Limits    Limits    `json:"limits,omitzero"`
}

// Discovery names the nodes, or selects them.
type Discovery struct {
	Static   *StaticDiscovery   `json:"static,omitempty"`
	Selector *SelectorDiscovery `json:"selector,omitempty"`
}

// StaticDiscovery lists node names.
type StaticDiscovery struct {
	Nodes []string `json:"nodes,omitempty"`
}

// SelectorDiscovery selects nodes by label and field.
type SelectorDiscovery struct {
	Labels string `json:"labels,omitempty"`
	Fields string `json:"fields,omitempty"`
}

// Limits bounds a target.
type Limits struct {
	Concurrent int64 `json:"concurrent,omitempty"`
}

// PlanStatus is what autopilot reports.
type PlanStatus struct {
	State    string              `json:"state,omitempty"`
	Commands []PlanCommandStatus `json:"commands,omitempty"`
}

// PlanCommandStatus is the state of one step of a Plan.
type PlanCommandStatus struct {
	ID          int64            `json:"id,omitempty"`
	State       string           `json:"state,omitempty"`
	Description string           `json:"description,omitempty"`
	K0sUpdate   *K0sUpdateStatus `json:"k0supdate,omitempty"`
}

// K0sUpdateStatus is the state of the nodes of a step.
type K0sUpdateStatus struct {
	Controllers []NodeStatus `json:"controllers,omitempty"`
	Workers     []NodeStatus `json:"workers,omitempty"`
}

// NodeStatus is the state of one node of a step.
type NodeStatus struct {
	Name                 string      `json:"name,omitempty"`
	State                string      `json:"state,omitempty"`
	LastUpdatedTimestamp metav1.Time `json:"lastUpdatedTimestamp,omitzero"`
}
