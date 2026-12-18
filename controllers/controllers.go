// Package controllers registers the controllers of the operator.
package controllers

import (
	corev1 "k8s.io/api/core/v1"

	"github.com/capstan-operator/capstan"

	"github.com/capstan-operator/k0s-upgrader/api/autopilot"
	"github.com/capstan-operator/k0s-upgrader/controllers/k0supgrade"
)

// Controllers lists the controllers.
func Controllers(c *operator.Router, cfg *operator.Config) {
	c.Reconcile(k0supgrade.Reconcile).
		Owns[autopilot.Plan]().
		Watches[corev1.Node]().
		WatchesKind(autopilot.ControlNodeKind, autopilot.PlanKind)
}
