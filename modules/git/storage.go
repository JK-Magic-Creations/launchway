package git

import (
	"context"
	"errors"
	"io/fs"
	"syscall"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
)

// Where the making of a repository on the platform's disk stands, as the API says it. The disk job is the one way a repository is
// made, and it runs after the request that asked for it has been answered; a row (git.repository_storage) says the repository is not
// there yet, and the job removes it. A repository with no row is there, or is kept by a server the customer runs.

// The values of a repository's storage.
const (
	StorageReady     = "ready"
	StoragePreparing = "preparing"
	StorageFailed    = "failed"
)

// storageWait is how long a repository may be preparing before it is said to have failed: longer than the job takes when it works,
// and the answer for one that was lost, or that no server with the disk is there to run. A job that ends later still makes it.
const storageWait = 30 * time.Minute

// The sentences of a repository that is not there.
const (
	detailPreparing = "The Git server is making it. Read the repository again in a moment."
	detailLost      = "The Git server has not made it: it may be down, or the request was lost."
	reasonFull      = "The Git server's disk is full."
	reasonDenied    = "The Git server may not write to its storage."
	reasonOther     = "The Git server could not make it; its log has the details."
)

// storageReason is why a making failed, in words that name nothing of the server.
func storageReason(err error) string {
	switch {
	case errors.Is(err, syscall.ENOSPC):
		return reasonFull
	case errors.Is(err, fs.ErrPermission):
		return reasonDenied
	}
	return reasonOther
}

// storageOf gives each body its repository's storage, with one read for them all.
func (*Hosting) storageOf(ctx context.Context, u *work.Unit, bodies []RepositoryBody) error {
	ids := make([]uuid.UUID, len(bodies))
	for i := range bodies {
		ids[i] = uuid.MustParse(bodies[i].ID)
		bodies[i].Storage = StorageReady
	}
	rows, err := gitdb.New(u.Tx()).StorageOf(ctx, gitdb.StorageOfParams{OrgID: u.Organization(), Ids: ids})
	if err != nil {
		return err
	}
	for _, row := range rows {
		for i := range bodies {
			if ids[i] != row.RepositoryID {
				continue
			}
			bodies[i].Storage, bodies[i].StorageDetail = row.State, row.Reason
			switch {
			case row.State == StorageFailed:
			case u.Now().Sub(row.ChangedAt) > storageWait:
				bodies[i].Storage, bodies[i].StorageDetail = StorageFailed, detailLost
			default:
				bodies[i].StorageDetail = detailPreparing
			}
		}
	}
	return nil
}

// live is the body of one live repository, with its addresses and where its storage stands.
func (h *Hosting) live(ctx context.Context, u *work.Unit, r Repository) (RepositoryBody, error) {
	bodies := []RepositoryBody{h.liveBody(u.Slug(), r)}
	err := h.storageOf(ctx, u, bodies)
	return bodies[0], err
}

// prepareRepository asks the Git server again for a repository that it has not made. One that is there is left as it is.
func (h *Hosting) prepareRepository(ctx context.Context, call *api.OrgCall, _ api.None) (RepositoryBody, error) {
	r, _, err := h.Find(ctx, call.Unit, call.Path("repository"))
	if err != nil {
		return RepositoryBody{}, problem(err)
	}
	body, err := h.live(ctx, call.Unit, r)
	if err != nil || body.Storage == StorageReady {
		return body, err
	}
	server, err := gitdb.New(call.Unit.Tx()).ServerByID(ctx, gitdb.ServerByIDParams{OrgID: call.Unit.Organization(), ID: r.GitServer})
	if err != nil {
		return RepositoryBody{}, err
	}
	if err = h.wantDisk(ctx, call.Unit, serverOf(server), r.ID, wantPresent, r.DefaultBranch); err != nil {
		return RepositoryBody{}, problem(err)
	}
	if err = call.Unit.Record(ctx, entry.Entry{Kind: KindStorageAsked, Target: target(r.ID)}); err != nil {
		return RepositoryBody{}, err
	}
	return h.live(ctx, call.Unit, r)
}
