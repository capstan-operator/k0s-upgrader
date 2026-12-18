// Package bootstrap builds the options that the binary and the tests share.
package bootstrap

import (
	rbacv1 "k8s.io/api/rbac/v1"

	"github.com/capstan-operator/capstan"

	"github.com/capstan-operator/k0s-upgrader/commands"
	"github.com/capstan-operator/k0s-upgrader/controllers"
	"github.com/capstan-operator/k0s-upgrader/services"
)

// Options describes the operator. Tests build the same value.
func Options() operator.Options {
	return operator.Options{
		Name:  "k0s-upgrader",
		Group: "k0s.capstan-operator.github.io",

		Permissions: []rbacv1.PolicyRule{{
			APIGroups: []string{"autopilot.k0sproject.io"},
			Resources: []string{"plans"},
			Verbs:     []string{"create", "update", "patch", "delete"},
		}},

		Services: operator.BuildServices(services.New),

		Controllers: controllers.Controllers,
		Commands:    commands.All,
		Schedule:    commands.Schedule,
	}
}
