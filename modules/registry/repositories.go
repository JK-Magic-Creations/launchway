package registry

import (
	"context"
	"fmt"
	"net/http"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/registry/oci"
	"github.com/jk-magic-creations/launchway-kernel/modules/registry/registrydb"
)

// targetRepository is the kind of the target of an entry about a repository.
const targetRepository = "registry.repository"

// newID is a new id of a row.
func newID() (uuid.UUID, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.Nil, fmt.Errorf("registry: an id: %w", err)
	}
	return id, nil
}

// find is the repository of the name, in the unit's Organization; errNameUnknown when there is none.
func find(ctx context.Context, u *work.Unit, name string) (uuid.UUID, error) {
	id, err := registrydb.New(u.Tx()).GetRepository(ctx, registrydb.GetRepositoryParams{OrgID: u.Organization(), Name: name})
	if tenancy.IsNoRows(err) {
		return uuid.Nil, errNameUnknown()
	}
	return id, err
}

// ensure is the repository of the name, made in the default Project by the push that first names it.
func (h *registry) ensure(ctx context.Context, u *work.Unit, name string) (uuid.UUID, error) {
	if !oci.ValidName(name) {
		return uuid.Nil, refused(http.StatusBadRequest, codeNameInvalid, "a repository's name is lower-case letters and digits with . _ __ or - between, in segments, at most 255 characters")
	}
	q := registrydb.New(u.Tx())
	id, err := q.GetRepository(ctx, registrydb.GetRepositoryParams{OrgID: u.Organization(), Name: name})
	if !tenancy.IsNoRows(err) {
		return id, err
	}
	most, err := h.settings.Int(ctx, u, SettingMaxRepositories)
	if err != nil {
		return uuid.Nil, err
	}
	count, err := q.CountRepositories(ctx, u.Organization())
	if err != nil {
		return uuid.Nil, err
	}
	if count >= most {
		return uuid.Nil, refused(http.StatusForbidden, codeDenied, "the Organization has as many repositories as it may have")
	}
	if id, err = newID(); err != nil {
		return uuid.Nil, err
	}
	made, err := q.InsertRepository(ctx, registrydb.InsertRepositoryParams{OrgID: u.Organization(), ID: id, Name: name,
		CreatedByKind: string(u.Actor().Kind), CreatedBy: u.Actor().Ref, Now: u.Now()})
	switch {
	case err != nil:
		return uuid.Nil, err
	case made == 0:
		return find(ctx, u, name)
	}
	// The node is written before the repository is placed: the Project that holds it is an edge to the node.
	if _, err = h.graph.WriteIn(ctx, u, module.GraphBatch{Nodes: []module.GraphNode{{Ref: repositoryNode(id), How: module.GraphObserved}}}); err != nil {
		return uuid.Nil, err
	}
	if _, err = h.places.PlaceIn(ctx, u, ResourceRepository, id, projects.DefaultID(u.Organization()), projects.VisibilityOrganization); err != nil {
		return uuid.Nil, err
	}
	return id, u.Record(ctx, entry.Entry{Kind: KindRepositoryCreated, Target: entry.Ref{Kind: targetRepository, ID: id}, Facts: map[string]any{"repository": name}})
}

// The columns that hold digests, sealed, and their blind indexes.
const (
	linksTable     = "registry.links"
	manifestsTable = "registry.manifests"
	sealedColumn   = "digest_sealed"
	blindColumn    = "digest_bidx"
)

// index is the blind index of a digest, to store in a row of the table; candidates are those to find a row by.
func (h *registry) index(ctx context.Context, u *work.Unit, table, digest string) ([]byte, error) {
	return h.sealer.BlindIn(ctx, u, table, blindColumn, []byte(digest))
}

func (h *registry) candidates(ctx context.Context, u *work.Unit, table, digest string) ([][]byte, error) {
	return h.sealer.BlindCandidatesIn(ctx, u, table, blindColumn, []byte(digest))
}

// seal seals a digest for the row of the table.
func (h *registry) seal(ctx context.Context, u *work.Unit, table string, row uuid.UUID, digest string) (module.Sealed, error) {
	sealed, err := h.sealer.SealIn(ctx, u, table, sealedColumn, row, []byte(digest))
	if err != nil {
		return module.Sealed{}, err
	}
	return module.ParseSealed(sealed)
}

// unseal is the digest a row of the table holds.
func (h *registry) unseal(ctx context.Context, u *work.Unit, table string, row uuid.UUID, sealed module.Sealed) (string, error) {
	digest, err := h.sealer.OpenIn(ctx, u, table, sealedColumn, row, sealed.Bytes())
	return string(digest), err
}

// lock holds the repository's row until the unit ends, so the changes of its tags and manifests run one after the other.
// errNameUnknown means it has been deleted meanwhile.
func lock(ctx context.Context, u *work.Unit, repo uuid.UUID) error {
	_, err := registrydb.New(u.Tx()).LockRepository(ctx, registrydb.LockRepositoryParams{OrgID: u.Organization(), ID: repo})
	if tenancy.IsNoRows(err) {
		return errNameUnknown()
	}
	return err
}

// repositoryNode names the node of a repository in the software graph.
func repositoryNode(id uuid.UUID) module.GraphRef {
	return module.GraphRef{Kind: projects.FullKind(Name, ResourceRepository), Key: id.String()}
}
