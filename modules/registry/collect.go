package registry

import (
	"context"
	"encoding/json"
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
	return h.collectFrom(ctx, u, pass{}, at, key)
}

func (h *registry) collectFrom(ctx context.Context, u *work.Unit, from pass, at time.Time, key string) error {
	if h.jobs == nil {
		return nil
	}
	_, err := h.jobs.EnqueueFor(ctx, u, JobCollect, from, jobs.RunAt(at), jobs.DedupKey(key))
	return err
}

// pass is how far one pass of the collection over an Organization has come. A run looks at one page of the links and one of the
// contents after these, so what a run reads does not grow with what the Organization keeps.
type pass struct {
	Links    place `json:"links"`
	Contents place `json:"contents"`
}

// place is the last row a pass has looked at, in the order of when rows were last touched, or that it has seen them all.
type place struct {
	At   time.Time `json:"at"`
	ID   uuid.UUID `json:"id"`
	Done bool      `json:"done"`
}

// collect lets go of what nothing in the job's Organization refers to and has been left alone, in three steps: a blob no manifest
// names stops being shown; one that stopped being shown a whole keepUnreferenced ago is removed; and a content nothing refers to
// gives its object back to blob storage. A client that was told a blob is there therefore has at least keepUnreferenced to send
// the manifest that names it. It queues itself again while anything is left to do.
func (h *registry) collect(ctx context.Context, u *work.Unit, payload []byte) error {
	var from pass
	if err := json.Unmarshal(payload, &from); err != nil {
		return err
	}
	db := registrydb.New(u.Tx())
	org, now := u.Organization(), u.Now()
	before := now.Add(-keepUnreferenced)
	purged, err := db.PurgeLinks(ctx, registrydb.PurgeLinksParams{OrgID: org, Before: before, Batch: collectBatch})
	if err != nil {
		return err
	}
	if err = h.markPage(ctx, u, &from.Links, before); err != nil {
		return err
	}
	if err = h.settlePage(ctx, u, &from.Contents, before); err != nil {
		return err
	}
	// More to look at, or a full batch removed, is due now: it is not left for another day.
	if purged == collectBatch || !from.Links.Done || !from.Contents.Done {
		return h.collectFrom(ctx, u, from, now, collectNowKey)
	}
	left, err := db.AnyContent(ctx, org)
	if err != nil || !left {
		return err
	}
	return h.collectLater(ctx, u)
}

// markPage stops showing the blobs of the next page of links that no manifest names.
func (h *registry) markPage(ctx context.Context, u *work.Unit, at *place, before time.Time) error {
	if at.Done {
		return nil
	}
	db, org := registrydb.New(u.Tx()), u.Organization()
	rows, err := db.ListIdleLinks(ctx, registrydb.ListIdleLinksParams{OrgID: org, Before: before, AfterAt: at.At, AfterID: at.ID, Batch: collectBatch})
	if err != nil {
		return err
	}
	at.Done = len(rows) < collectBatch
	var loose []uuid.UUID
	for _, row := range rows {
		at.At, at.ID = row.TouchedAt, row.ID
		if !row.Needed {
			loose = append(loose, row.ID)
		}
	}
	if len(loose) == 0 {
		return nil
	}
	_, err = db.MarkLinks(ctx, registrydb.MarkLinksParams{OrgID: org, Ids: loose, Now: u.Now()})
	return err
}

// settlePage lets go of the contents of the next page that nothing refers to.
func (h *registry) settlePage(ctx context.Context, u *work.Unit, at *place, before time.Time) error {
	if at.Done {
		return nil
	}
	rows, err := registrydb.New(u.Tx()).ListIdleContents(ctx, registrydb.ListIdleContentsParams{OrgID: u.Organization(), AfterAt: at.At, AfterID: at.ID,
		IdleBefore: before, GraceBefore: before, Batch: collectBatch})
	if err != nil {
		return err
	}
	at.Done = len(rows) < collectBatch
	for _, row := range rows {
		at.At, at.ID = row.TouchedAt, row.ID
		if row.Referred {
			continue
		}
		if err = h.settle(ctx, u, row); err != nil {
			return err
		}
	}
	return nil
}

// settle lets go of one content nothing refers to: its record goes once its object is given back, and is looked at again after
// the others while blob storage is still making the object.
func (h *registry) settle(ctx context.Context, u *work.Unit, row registrydb.ListIdleContentsRow) error {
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
func (h *registry) letGo(ctx context.Context, u *work.Unit, row registrydb.ListIdleContentsRow) (bool, error) {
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
