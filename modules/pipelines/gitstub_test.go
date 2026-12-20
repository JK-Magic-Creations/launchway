package pipelines_test

import (
	"context"

	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
)

// gitStub stands for the Git module in the tests of this module, which only needs the signal the Git module sends for a moved ref: a
// module never imports another, and the two are tested together where the server composes them (cmd/server).
type gitStub struct{}

func (gitStub) Manifest() module.Manifest {
	return module.Manifest{
		Name: "git", Explain: "Stands for the Git module in the tests of the pipelines module.",
		Contract: []byte("tags:\n  - name: gitstub\n    description: Stands for the Git module in the tests of the pipelines module.\n"),
		Signals:  []module.SignalKind{{Kind: pipelines.SignalRefUpdated, Explain: "A push moved a ref."}},
	}
}

func (gitStub) Start(context.Context, *module.Kit) error { return nil }
