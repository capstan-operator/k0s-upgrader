// Package services holds the clients that controllers share, built once at startup.
package services

import (
	"context"

	"github.com/capstan-operator/capstan"
)

// Services holds the clients that controllers share.
type Services struct{}

// New builds the services from the environment.
func New(env *operator.Env, app *operator.App) Services {
	return Services{}
}

// From returns the services of the operator that runs ctx.
func From(ctx context.Context) *Services {
	return operator.ServicesOf[*Services](ctx)
}
