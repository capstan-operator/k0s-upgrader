package factory

import "github.com/capstan-operator/k0s-upgrader/api/v1alpha1"

// K0sUpgrade returns a valid K0sUpgrade after applying the modifiers.
func K0sUpgrade(modify ...func(*v1alpha1.K0sUpgrade)) *v1alpha1.K0sUpgrade {
	upgrade := &v1alpha1.K0sUpgrade{
		Name: "cluster",
		Spec: v1alpha1.K0sUpgradeSpec{Version: "v1.34.3+k0s.0"},
	}

	for _, m := range modify {
		m(upgrade)
	}

	return upgrade
}
