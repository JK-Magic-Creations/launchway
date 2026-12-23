package pipelines_test

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/work"

	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
)

// gitStub stands for the Git module in the tests of this module, which only needs the signal the Git module sends for a moved ref: a
// module never imports another, and the two are tested together where the server composes them (cmd/server).
type gitStub struct{}

func (gitStub) Manifest() module.Manifest {
	return module.Manifest{
		Name: "git", Explain: "Stands for the Git module in the tests of the pipelines module.",
		Contract: []byte(`tags:
  - name: gitstub
    description: Stands for the Git module in the tests of the pipelines module.
x-launchway-permissions:
  git.read:
    description: Lets a member see the Organization's repositories.
    held: organization
    roles: [viewer, developer, maintainer, owner]
`),
		Signals: []module.SignalKind{{Kind: pipelines.SignalRefUpdated, Explain: "A push moved a ref."}, {Kind: pipelines.SignalPullMerged, Explain: "A pull request was merged with its target to be tested."}, {Kind: pipelines.SignalRemoved, Explain: "A repository was removed."}},
		Lookups: []module.LookupKind{
			{Kind: pipelines.LookupRepository, Explain: "Whether an id names a repository."},
			{Kind: pipelines.LookupCommitOnRef, Explain: "Whether a ref holds a commit."},
		},
	}
}

func (gitStub) Start(_ context.Context, kit *module.Kit) error {
	none := func(context.Context, *work.Unit, uuid.UUID) (module.Found, bool, error) {
		return module.Found{}, false, nil
	}
	noKey := func(context.Context, *work.Unit, string) (module.Found, bool, error) {
		return module.Found{}, false, nil
	}
	return errors.Join(kit.Lookup(pipelines.LookupRepository, none), kit.LookupByKey(pipelines.LookupRepository, noKey),
		kit.Lookup(pipelines.LookupCommitOnRef, none), kit.LookupByKey(pipelines.LookupCommitOnRef, noKey))
}
