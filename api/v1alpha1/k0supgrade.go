package v1alpha1

import (
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/capstan-operator/capstan"
	"github.com/capstan-operator/capstan/schema"
)

// K0sUpgrade is the k0s version that the cluster must run.
type K0sUpgrade struct {
	operator.Resource

	Spec   K0sUpgradeSpec   `json:"spec,omitzero"`
	Status K0sUpgradeStatus `json:"status,omitzero"`
}

func (k *K0sUpgrade) DeepCopyObject() runtime.Object { return operator.Copy(k) }

func (*K0sUpgrade) ShortNames() []string { return []string{"k0su"} }

func (*K0sUpgrade) Scope() operator.Scope { return operator.ClusterScoped }

func (*K0sUpgrade) Columns() []operator.Column {
	return []operator.Column{
		operator.ReadyReason("Status"),
		{Name: "Progress", JSONPath: ".status.progress"},
		{Name: "Version", JSONPath: ".spec.version"},
		{Name: "Current", JSONPath: ".status.version"},
		operator.AgeColumn(),
	}
}

// K0sUpgradeSpec is the desired state of a K0sUpgrade.
type K0sUpgradeSpec struct {
	// Version is the k0s version to run, such as v1.34.3+k0s.0.
	Version string `json:"version"`

	// Window limits when the operator may start an upgrade. A Plan that already runs is never stopped. Without a window the operator may start at any time.
	Window *Window `json:"window,omitempty"`

	// Paused stops the operator from creating or deleting an autopilot Plan. A Plan that already runs is left alone.
	Paused bool `json:"paused,omitempty"`

	// Targets chooses the nodes that the autopilot Plan upgrades.
	Targets Targets `json:"targets,omitzero"`
}

// Window is a daily time span in which an upgrade may start.
type Window struct {
	// Start is the time of day when the window opens, from 00:00 to 23:59.
	Start string `json:"start"`

	// Duration is how long the window stays open, such as 2h or 90m. It is above 0 and at most 24h.
	Duration string `json:"duration"`

	// TimeZone is an IANA time zone name, such as Europe/Paris.
	TimeZone string `json:"timeZone,omitempty"`
}

// Targets holds the controller and the worker nodes of the autopilot Plan.
type Targets struct {
	// Controllers chooses the control plane nodes. They upgrade one at a time.
	Controllers ControllerTarget `json:"controllers,omitzero"`

	// Workers chooses the worker nodes.
	Workers WorkerTarget `json:"workers,omitzero"`
}

// ControllerTarget chooses the control plane nodes to upgrade.
type ControllerTarget struct {
	// Discovery finds the nodes. Without it, the operator selects every controller.
	Discovery Discovery `json:"discovery,omitzero"`
}

// WorkerTarget chooses the worker nodes to upgrade.
type WorkerTarget struct {
	// Discovery finds the nodes. Without it, the operator selects the nodes with the label selector !node-role.kubernetes.io/control-plane.
	Discovery Discovery `json:"discovery,omitzero"`

	// Limits bounds how many workers upgrade at the same time.
	Limits Limits `json:"limits,omitzero"`
}

// Discovery finds nodes with a fixed list or with a selector, never both.
type Discovery struct {
	// Static names the nodes.
	Static *StaticDiscovery `json:"static,omitempty"`

	// Selector matches the nodes by label or field.
	Selector *SelectorDiscovery `json:"selector,omitempty"`
}

// StaticDiscovery names the nodes to upgrade.
type StaticDiscovery struct {
	// Nodes are the node names.
	Nodes []string `json:"nodes"`
}

// SelectorDiscovery matches nodes with Kubernetes selectors.
type SelectorDiscovery struct {
	// Labels is a label selector, such as key=value,key2=value2.
	Labels string `json:"labels,omitempty"`

	// Fields is a field selector, such as key=value,key2=value2.
	Fields string `json:"fields,omitempty"`
}

// Limits bounds the work of a target.
type Limits struct {
	// Concurrent is how many nodes upgrade at the same time.
	Concurrent int `json:"concurrent,omitempty"`
}

// K0sUpgradeStatus is the observed state of a K0sUpgrade.
type K0sUpgradeStatus struct {
	operator.Status

	// Version is the lowest k0s version that a control plane node runs.
	Version string `json:"version,omitempty"`

	// Progress is the number of nodes the running autopilot Plan has updated, out of all its nodes, such as 2/4.
	Progress string `json:"progress,omitempty"`
}

func (s *K0sUpgradeSpec) Rules() schema.Rules {
	return schema.For(s,
		schema.Field(&s.Version, schema.Required(), schema.Semver().RequireVPrefix().NoPrerelease().Build(`k0s\.[0-9]+`)),
		schema.Field(&s.Paused, schema.Default(false)),
	)
}

func (w *Window) Rules() schema.Rules {
	return schema.For(w,
		schema.Field(&w.Start, schema.Required(), schema.Pattern(StartPattern)),
		schema.Field(&w.Duration, schema.Required()),
		schema.Field(&w.TimeZone, schema.Default("UTC")),
		schema.CEL("duration(self.duration) > duration('0s') && duration(self.duration) <= duration('24h')", "duration must be above 0 and at most 24h"),
	)
}

func (d *Discovery) Rules() schema.Rules {
	return schema.For(d,
		schema.CEL("!(has(self.static) && has(self.selector))", "set static or selector, not both"),
	)
}

func (s *StaticDiscovery) Rules() schema.Rules {
	return schema.For(s, schema.Field(&s.Nodes, schema.Required(), schema.Min(1)))
}

func (l *Limits) Rules() schema.Rules {
	return schema.For(l, schema.Field(&l.Concurrent, schema.Default(1), schema.Min(1)))
}

func (k *K0sUpgrade) Rules() schema.Rules {
	return schema.For(k,
		schema.CEL("has(self.spec) && has(self.spec.version)", "spec.version is required"),
	)
}
