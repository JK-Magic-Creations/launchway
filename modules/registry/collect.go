package registry

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/registry/registrydb"
)

// collectBatch is how many rows of each kind one run of the collection takes: the size of a transaction.
const collectBatch = 200

// collectKey makes one waiting job of the collection an Organization has, and collectNowKey one that does not wait, which one
// that waits for a later time does not keep from being queued.
const (
	collectKey    = "registry.collect"
	collectNowKey = "registry.collect.now"
)

// collectLater queues the collection of the unit's Organization for when what the unit may have left unreferred to is past its
// time. One that waits already is kept.
func (h *registry) collectLater(ctx context.Context, u *work.Unit) error {
	return h.collectAt(ctx, u, u.Now().Add(keepUnreferenced+collectSlack), collectKey)
}

func (h *registry) collectAt(ctx context.Context, u *work.Unit, at time.Time, key string) error {
	if h.jobs == nil {
		return nil
	}
	_, err := h.jobs.EnqueueFor(ctx, u, JobCollect, struct{}{}, jobs.RunAt(at), jobs.DedupKey(key))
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
	purged, err := db.PurgeLinks(ctx, registrydb.PurgeLinksParams{OrgID: org, Before: before, Batch: collectBatch})
	if err != nil {
		return err
	}
	marked, err := db.MarkLinks(ctx, registrydb.MarkLinksParams{OrgID: org, Before: before, Now: now, Batch: collectBatch})
	if err != nil {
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
	// A full batch says there is more that is due now: it is not left for another day.
	if purged == collectBatch || marked == collectBatch || len(rows) == collectBatch {
		return h.collectAt(ctx, u, now, collectNowKey)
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

// purgeKey makes one waiting job of the purge an Organization has.
const purgeKey = "registry.purge"

// purgeLater queues the removal of what the Organization's deleted repositories held.
func (h *registry) purgeLater(ctx context.Context, u *work.Unit) error {
	if h.jobs == nil {
		return nil
	}
	_, err := h.jobs.EnqueueFor(ctx, u, JobPurge, struct{}{}, jobs.DedupKey(purgeKey))
	return err
}

// purge removes a batch of what one deleted repository held, what names another first, and then the repository itself. Each batch
// is recorded. It queues itself while a deleted repository is left, and the collection once one is gone: what only that repository
// referred to is let go.
func (h *registry) purge(ctx context.Context, u *work.Unit, _ []byte) error {
	db, org := registrydb.New(u.Tx()), u.Organization()
	left, err := db.ListDeletedRepositories(ctx, registrydb.ListDeletedRepositoriesParams{OrgID: org, Batch: 1})
	if err != nil || len(left) == 0 {
		return err
	}
	repo := left[0]
	removed, err := purgeRows(ctx, db, org, repo.ID)
	if err != nil {
		return err
	}
	if removed == 0 {
		if _, err = db.PurgeRepository(ctx, registrydb.PurgeRepositoryParams{OrgID: org, ID: repo.ID}); err != nil {
			return err
		}
		if err = h.collectLater(ctx, u); err != nil {
			return err
		}
	}
	if err = h.purgeLater(ctx, u); err != nil {
		return err
	}
	return u.Record(ctx, entry.Entry{Kind: KindRepositoryPurged, Target: entry.Ref{Kind: targetRepository, ID: repo.ID},
		Facts: map[string]any{"repository": repo.Name, "rows": removed}})
}

// purgeRows removes a batch of the rows of one table of a deleted repository, what names another first, and says how many; none
// means nothing of it is left.
func purgeRows(ctx context.Context, db *registrydb.Queries, org, repo uuid.UUID) (int64, error) {
	for _, step := range []func() (int64, error){
		func() (int64, error) {
			return db.PurgeRepositoryTags(ctx, registrydb.PurgeRepositoryTagsParams{OrgID: org, RepositoryID: repo, Batch: collectBatch})
		},
		func() (int64, error) {
			return db.PurgeRepositoryNeeds(ctx, registrydb.PurgeRepositoryNeedsParams{OrgID: org, RepositoryID: repo, Batch: collectBatch})
		},
		func() (int64, error) {
			return db.PurgeRepositoryManifests(ctx, registrydb.PurgeRepositoryManifestsParams{OrgID: org, RepositoryID: repo, Batch: collectBatch})
		},
		func() (int64, error) {
			return db.PurgeRepositoryLinks(ctx, registrydb.PurgeRepositoryLinksParams{OrgID: org, RepositoryID: repo, Batch: collectBatch})
		},
	} {
		if n, err := step(); err != nil || n > 0 {
			return n, err
		}
	}
	return 0, nil
}
