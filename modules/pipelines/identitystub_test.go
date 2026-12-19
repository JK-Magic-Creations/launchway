package pipelines_test

import (
	"context"

	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
)

// identityStub is the identity part's fragment as far as the contract needs it: the permission the Stations' routes name. The server's
// contract lints a route against the catalogue of every fragment it serves, and a module's test may not import the contract's package,
// so the fragment is the one a module that declares the permission makes.
type identityStub struct{}

func (identityStub) Manifest() module.Manifest {
	return module.Manifest{Name: "identitystub", Explain: "Stands for the identity part, which declares the Stations' permission.",
		Contract: []byte("x-launchway-permissions:\n  stations.work:\n    description: \"Lets a Station claim, renew, finish and hand back its items.\"\n    held: station\n")}
}

func (identityStub) Start(context.Context, *module.Kit) error { return nil }
