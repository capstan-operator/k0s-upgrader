// The app command runs the operator and its console commands.
package main

import (
	"github.com/capstan-operator/capstan"

	"github.com/capstan-operator/k0s-upgrader/bootstrap"
)

func main() {
	operator.Run(bootstrap.Options())
}
