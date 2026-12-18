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
		{Name: "Version", JSONPath: ".spec.version"},
		{Name: "Current", JSONPath: ".status.version"},
	}
}

// K0sUpgradeSpec is the desired state of a K0sUpgrade.
type K0sUpgradeSpec struct {
	// Version is the k0s version to run, such as v1.34.3+k0s.0.
	Version string `json:"version"`
}

// K0sUpgradeStatus is the observed state of a K0sUpgrade.
type K0sUpgradeStatus struct {
	operator.Status

	// Version is the lowest k0s version that a control plane node runs.
	Version string `json:"version,omitempty"`
}

func (s *K0sUpgradeSpec) Rules() schema.Rules {
	return schema.For(s,
		schema.Field(&s.Version, schema.Required(), schema.Pattern(VersionPattern)),
	)
}

func init() {
	operator.Register(GroupVersion, &K0sUpgrade{})
}

func (k *K0sUpgrade) Rules() schema.Rules {
	return schema.For(k,
		schema.CEL("has(self.spec) && has(self.spec.version)", "spec.version is required"),
	)
}
