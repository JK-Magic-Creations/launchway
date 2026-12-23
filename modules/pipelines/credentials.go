package pipelines

import (
	"context"
	"errors"
	"slices"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/keys"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// PermissionCredentials is the permission to decide what secrets a pipeline comes to: which credential it names, and whether it takes what
// grants give. Its use is a decision whichever operation comes to it (Manifest.Decisions), so an agent makes and changes pipelines and
// never gives one a secret.
const PermissionCredentials = "pipelines.credentials"

// ErrNeedsCredentials means the pipeline would come to a secret it did not have, which takes PermissionCredentials.
var ErrNeedsCredentials = errors.New("pipelines: this needs a member who holds pipelines.credentials")

// ErrNeedsProof means the pipeline would come to a secret it did not have, and nobody asked the one who acts for a passkey.
var ErrNeedsProof = errors.New("pipelines: this needs a passkey of the one who decides")

// Proof asks whether the one who acts used a passkey a moment ago, and answers with the refusal when they did not. It is called only when a
// pipeline would come to a secret.
type Proof func() error

// checkSecrets is the one rule of who may bring a pipeline to a secret, asked of every pipeline that is made and every change of one: the
// one who acts holds PermissionCredentials and proves that they are there, or the pipeline comes to nothing it did not have. was is the zero
// Pipeline for a new one.
func (r *Records) checkSecrets(ctx context.Context, u *work.Unit, was, is Pipeline, proof Proof) error {
	comes, err := comesToSecrets(ctx, u, was, is)
	if err != nil || !comes {
		return err
	}
	held, err := r.authorized(ctx, u, PermissionCredentials)
	switch {
	case err != nil:
		return err
	case !held:
		return ErrNeedsCredentials
	case proof == nil:
		return ErrNeedsProof
	}
	return proof()
}

// comesToSecrets says whether a pipeline would come to a secret it did not have: it names a credential, or another, or names one for another address or
// another file, which the credential would then read for everybody who may see the pipeline; its secrets may be used on other refs; or it is linked to a repository, or reads another file of it, while there are grants the link or the file would bring in
// (any grant to the repository, whichever files it names, and those to the pipeline itself, which give nothing while it is linked to none).
func comesToSecrets(ctx context.Context, u *work.Unit, was, is Pipeline) (bool, error) {
	switch {
	case is.Credential != (keys.SecretRef{}) && (is.Credential != was.Credential || is.RepositoryURL != was.RepositoryURL || is.DefinitionPath != was.DefinitionPath),
		!slices.Equal(is.SecretRefs, was.SecretRefs):
		return true, nil
	case is.RepositoryID == uuid.Nil, is.RepositoryID == was.RepositoryID && is.DefinitionPath == was.DefinitionPath:
		return false, nil
	}
	grants, err := pipelinesdb.New(u.Tx()).GrantsFor(ctx, pipelinesdb.GrantsForParams{OrgID: u.Organization(), PipelineID: was.ID, RepositoryID: is.RepositoryID})
	return len(grants) > 0, err
}
