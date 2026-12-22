package registry

import (
	"context"
	"errors"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/registry/registrydb"
)

// collectBatch is how many rows of each kind one run of the collection takes: the size of a transaction.
const collectBatch = 200

// collectKey makes one waiting job of the collection an Organization has.
const collectKey = "registry.collect"

// collectLater queues the collection of the unit's Organization for when what the unit may have left unreferred to is past its
// time. One that waits already is kept.
func (h *registry) collectLater(ctx context.Context, u *work.Unit) error {
	if h.jobs == nil {
		return nil
	}
	_, err := h.jobs.EnqueueFor(ctx, u, JobCollect, struct{}{}, jobs.RunAt(u.Now().Add(keepUnreferenced+collectSlack)), jobs.DedupKey(collectKey))
	return err
}

// collect lets go of what nothing in the job's Organization refers to and has been left alone, in three steps: a blob no manifest
// names stops being shown; one that stopped being shown a whole keepUnreferenced ago is removed; and a content nothing refers to
// gives its object back to blob storage. A client that was told a blob is there therefore has at least keepUnreferenced to send
// the manifest that names it. It queues itself again while anything is left to do.
func (h *registry) collect(ctx context.Context, u *work.Unit, _ []byte) error {
	db := registrydb.New(u.Tx())
	org, now := u.Organization(), u.Now()
	before := now.Add(-keepUnreferenced)
	if _, err := db.PurgeLinks(ctx, registrydb.PurgeLinksParams{OrgID: org, Before: before, Batch: collectBatch}); err != nil {
		return err
	}
	if _, err := db.MarkLinks(ctx, registrydb.MarkLinksParams{OrgID: org, Before: before, Now: now, Batch: collectBatch}); err != nil {
		return err
	}
	rows, err := db.ListUnreferencedContents(ctx, registrydb.ListUnreferencedContentsParams{OrgID: org, IdleBefore: before, GraceBefore: before, Batch: collectBatch})
	if err != nil {
		return err
	}
	for _, row := range rows {
		if err = h.settle(ctx, u, row); err != nil {
			return err
		}
	}
	left, err := db.AnyLeft(ctx, org)
	if err != nil || !left {
		return err
	}
	return h.collectLater(ctx, u)
}

// settle lets go of one content nothing refers to: its record goes once its object is given back, and is looked at again after
// the others while blob storage is still making the object.
func (h *registry) settle(ctx context.Context, u *work.Unit, row registrydb.ListUnreferencedContentsRow) error {
	gone, err := h.letGo(ctx, u, row)
	if err != nil {
		return err
	}
	db := registrydb.New(u.Tx())
	if gone {
		_, err = db.DeleteContent(ctx, registrydb.DeleteContentParams{OrgID: u.Organization(), ID: row.ID})
		return err
	}
	_, err = db.TouchContent(ctx, registrydb.TouchContentParams{OrgID: u.Organization(), ID: row.ID, Now: u.Now()})
	return err
}

// letGo releases the content's object and says whether the content's record can go. An object that is not made from its parts yet
// has no holder to release: it is left for another run.
func (h *registry) letGo(ctx context.Context, u *work.Unit, row registrydb.ListUnreferencedContentsRow) (bool, error) {
	if row.ObjectID == nil {
		return true, nil
	}
	read, err := h.blobs.Read(ctx, u, *row.ObjectID)
	switch {
	case errors.Is(err, blob.ErrNotFound):
		return true, nil
	case module.IsQuarantined(err):
	case err != nil:
		return false, err
	case read.State.State == blob.GrowingOpen:
		// An upload nobody writes is abandoned by blob storage's own sweep, after the same idle time.
		return row.Size == nil, nil
	case read.State.State != blob.GrowingComposed:
		return false, nil
	}
	return true, h.blobs.Release(ctx, u, *row.ObjectID, row.ID)
}
