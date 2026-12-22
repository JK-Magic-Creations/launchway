package blob

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/internal/blobdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// The erasure of an Organization's bytes. Deleting an Organization (the tenancy part's BeginDeletion and then its sweep) removes
// the rows of every table and knows nothing of the stores, so this part takes part in the deletion (Participant):
//
//   - Before the deletion begins, tenancy asks Refuse, under the Organization's lock: an active hold of any kind refuses it.
//   - Then the Organization is no longer served by the ordinary door (tenancy.ErrGone), so no hold can be placed and no upload can
//     start or commit; every change that was running has committed.
//   - Every call of the sweep asks Erase before it deletes a row. Erase notes that the erasure began and when it is due, and works
//     in bounded batches: it ends every upload session at its store and deletes every object from its store, and then the rows.
//     When no session and no object is left it removes, a page at a time, what the stores still hold under the Organization's
//     prefix that no row names. It finds what to remove by its rows and by listing, never by opening sealed bytes, so it needs no
//     key.
//   - A store write that began before the deletion (a part sent through a signed URL, a part the part moves, the completion of an
//     upload) runs outside any transaction and can land after a listing found the prefix empty. So Erase says it is done only
//     when a pass over every store that began at least the erasure fence (Service.ErasureFence) after the erasure began finds
//     nothing left: no write that began before the deletion can land later than that. An Organization that never had its quota
//     made never had a session, and so never a write in flight: it has no fence to wait for.
//
// The keys of the Organization are destroyed first by the key service's participant (crypt.Service.Participant, which the cell
// holds to the first place), so the content is unreadable before any byte is removed.
//
// What the quota and the jobs of the Organization held is not given back: the Organization is going away, and the sweep deletes
// those rows. A retention period does not stop an erasure; a hold refuses the deletion before it begins.

// eraseBatch is how many sessions or objects one transaction of the erasure works on, and eraseRounds how many batches one call of
// Erase does.
const (
	eraseBatch  = 50
	eraseRounds = 20
)

// erase is one call of the participant's Erase.
func (s *Service) erase(ctx context.Context, e *tenancy.Erasure) (bool, error) {
	if err := s.noteErasureBegun(ctx, e); err != nil {
		return false, err
	}
	fenced, err := s.reportOverdueErasure(ctx, e)
	if err != nil {
		return false, err
	}
	for range eraseRounds {
		n, err := s.eraseBatchOnce(ctx, e)
		if err != nil {
			return false, err
		}
		if n == 0 {
			// The pass that found nothing began after fenced was read: it is the pass after the fence only if the fence had
			// passed then.
			return fenced, nil
		}
	}
	return false, nil
}

// erasureNow is the time the erasure is judged by: nil, so the database's own clock decides, unless a test set ErasureClock. The
// start of the erasure is written and the fence and the deadline are compared with it by that one clock, in a statement, so two
// servers whose clocks disagree still agree on when the fence has passed.
func (s *Service) erasureNow() *time.Time {
	if s.cfg.ErasureClock == nil {
		return nil
	}
	t := s.cfg.ErasureClock.Now()
	return &t
}

// noteErasureBegun records, the first time, that the erasure began and the deadline by which the bytes must be gone.
func (s *Service) noteErasureBegun(ctx context.Context, e *tenancy.Erasure) error {
	return e.InOrg(ctx, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := blobdb.New(tx).MarkErasing(ctx, blobdb.MarkErasingParams{OrgID: e.Organization(), Now: s.erasureNow(), DeadlineMs: s.cfg.ErasureDeadline.Milliseconds()})
		return err
	})
}

// erasedIn says whether no upload session and no object is left.
func (s *Service) erasedIn(ctx context.Context, q *blobdb.Queries, org uuid.UUID) (bool, error) {
	ss, err := q.NextSessions(ctx, blobdb.NextSessionsParams{OrgID: org, Until: s.now().AddDate(100, 0, 0), Batch: 1})
	if err != nil || len(ss) > 0 {
		return false, err
	}
	os, err := q.NextObjects(ctx, blobdb.NextObjectsParams{OrgID: org, Batch: 1})
	return err == nil && len(os) == 0, err
}

// reportOverdueErasure logs a warning when the erasure began, its deadline has passed and bytes are still there. It
// is raised at every call, so it is not forgotten. It also says whether the erasure fence has passed: whether no store write
// that began before the deletion can still land.
func (s *Service) reportOverdueErasure(ctx context.Context, e *tenancy.Erasure) (bool, error) {
	fenced := false
	err := e.InOrg(ctx, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		q := blobdb.New(tx)
		row, err := q.ErasureDue(ctx, blobdb.ErasureDueParams{OrgID: e.Organization(), Now: s.erasureNow(), FenceMs: s.cfg.erasureFence().Milliseconds()})
		if tenancy.IsNoRows(err) {
			fenced = true // no quota, so no session and no write was ever in flight
			return nil
		}
		if err != nil {
			return err
		}
		fenced = row.Fenced
		due := row.EraseDueAt
		if due == nil || !row.Overdue {
			return nil
		}
		done, err := s.erasedIn(ctx, q, e.Organization())
		if err != nil || done {
			return err
		}
		s.cfg.Logger.LogAttrs(ctx, slog.LevelWarn, "blob: the erasure of a deleted Organization's bytes is past its deadline",
			slog.String("org", e.Organization().String()), slog.Time("due", due.UTC()))
		return nil
	})
	return fenced, err
}

// eraseBatchOnce ends a batch of sessions, then, when there is none, deletes a batch of objects, and then a batch of growing objects
// with their parts. It returns how many it did.
func (s *Service) eraseBatchOnce(ctx context.Context, e *tenancy.Erasure) (int, error) {
	org := e.Organization()
	var sessions []blobdb.NextSessionsRow
	var objects []blobdb.NextObjectsRow
	var growing []uuid.UUID
	err := e.InOrg(ctx, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		q := blobdb.New(tx)
		var err error
		sessions, err = q.NextSessions(ctx, blobdb.NextSessionsParams{OrgID: org, Until: s.now().AddDate(100, 0, 0), Batch: eraseBatch})
		if err != nil || len(sessions) > 0 {
			return err
		}
		objects, err = q.NextObjects(ctx, blobdb.NextObjectsParams{OrgID: org, Batch: eraseBatch})
		if err != nil || len(objects) > 0 {
			return err
		}
		growing, err = q.NextGrowing(ctx, blobdb.NextGrowingParams{OrgID: org, Batch: eraseBatch})
		return err
	})
	if err != nil {
		return 0, err
	}
	// One that cannot be erased does not stop the others of the batch; the pass fails with the errors of those that could not.
	var failed []error
	for _, row := range sessions {
		failed = append(failed, s.eraseSession(ctx, e, row.ID))
	}
	for _, o := range objects {
		failed = append(failed, s.eraseObject(ctx, e, o))
	}
	for _, id := range growing {
		failed = append(failed, s.eraseGrowing(ctx, e, id))
	}
	if err = errors.Join(failed...); err != nil {
		return 0, err
	}
	if len(sessions)+len(objects)+len(growing) == 0 {
		return s.erasePrefixes(ctx, org)
	}
	return len(sessions) + len(objects) + len(growing), nil
}

// erasePrefixes removes what the stores that can list hold under the Organization's prefix, whatever the rows say: bytes written
// before their row committed, or whose row never did, are not named by any row and would otherwise outlive the Organization. It
// does one page of objects, one of uploads in progress and one of temporary files at each store, and returns how many it removed.
func (s *Service) erasePrefixes(ctx context.Context, org uuid.UUID) (int, error) {
	prefix := org.String() + "/"
	removed := 0
	for _, id := range s.cfg.Stores.IDs() {
		spec, _ := s.cfg.Stores.get(id)
		if !spec.carries() {
			continue
		}
		if lister, ok := spec.Store.(store.Lister); ok {
			page, err := storeCall(ctx, s.cfg.StoreTimeout, func(ctx context.Context) ([]store.Entry, error) {
				return lister.List(ctx, prefix, "", eraseBatch)
			})
			if err != nil {
				return removed, fmt.Errorf("listing the store %q under the prefix of the Organization: %w", id, err)
			}
			for _, entry := range page {
				if err = storeDo(ctx, s.cfg.StoreTimeout, func(ctx context.Context) error { return spec.Store.Delete(ctx, entry.Key) }); err != nil {
					return removed, fmt.Errorf("deleting %s: %w", entry.Key, err)
				}
				removed++
			}
		}
		n, err := s.abortUploadsUnder(ctx, spec, prefix)
		removed += n
		if err != nil {
			return removed, err
		}
		if tr, ok := spec.Store.(store.TemporaryRemover); ok {
			n, err = storeCall(ctx, s.cfg.StoreTimeout, func(ctx context.Context) (int, error) { return tr.RemoveTemporaries(ctx, prefix, eraseBatch) })
			removed += n
			if err != nil {
				return removed, fmt.Errorf("removing the temporary files at the store %q: %w", id, err)
			}
		}
	}
	return removed, nil
}

// abortUploadsUnder aborts one page of the multipart uploads in progress under the prefix at a store that can list them.
func (s *Service) abortUploadsUnder(ctx context.Context, spec StoreSpec, prefix string) (int, error) {
	lister, ok := spec.Store.(store.UploadLister)
	if !ok {
		return 0, nil
	}
	page, err := storeCall(ctx, s.cfg.StoreTimeout, func(ctx context.Context) ([]store.Upload, error) {
		return lister.ListUploads(ctx, prefix, "", "", eraseBatch)
	})
	if err != nil {
		return 0, fmt.Errorf("listing the uploads in progress at the store %q: %w", spec.ID, err)
	}
	for _, u := range page {
		if err = storeDo(ctx, s.cfg.StoreTimeout, func(ctx context.Context) error { return spec.Store.AbortUpload(ctx, u.Key, u.ID) }); err != nil {
			return 0, fmt.Errorf("aborting the upload of %s: %w", u.Key, err)
		}
	}
	return len(page), nil
}

// eraseSession ends an upload at its store whatever the state of the session and removes the rows of the session.
func (s *Service) eraseSession(ctx context.Context, e *tenancy.Erasure, id uuid.UUID) error {
	return e.InOrg(ctx, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		q := blobdb.New(tx)
		row, err := q.GetSession(ctx, blobdb.GetSessionParams{OrgID: e.Organization(), ID: id})
		if tenancy.IsNoRows(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if err = s.cleanStore(ctx, row); err != nil {
			return err
		}
		if _, err = q.DeleteSessionParts(ctx, blobdb.DeleteSessionPartsParams{OrgID: e.Organization(), SessionID: id, StoreKey: row.StoreKey}); err != nil {
			return err
		}
		_, err = q.EraseSession(ctx, blobdb.EraseSessionParams{OrgID: e.Organization(), ID: id})
		return err
	})
}

// eraseObject removes the bytes of an object from its store, and then its rows, in one transaction.
func (s *Service) eraseObject(ctx context.Context, e *tenancy.Erasure, o blobdb.NextObjectsRow) error {
	spec, ok := s.cfg.Stores.get(o.Store)
	if !ok {
		return fmt.Errorf("%w: the store %q is not registered", ErrForbiddenStore, o.Store)
	}
	return e.InOrg(ctx, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		q := blobdb.New(tx)
		org := e.Organization()
		if err := storeDo(ctx, s.cfg.StoreTimeout, func(ctx context.Context) error { return spec.Store.Delete(ctx, o.StoreKey) }); err != nil {
			return fmt.Errorf("deleting the bytes of the object: %w", err)
		}
		if _, err := q.DeleteRefsOfObject(ctx, blobdb.DeleteRefsOfObjectParams{OrgID: org, ObjectID: o.ID}); err != nil {
			return err
		}
		if _, err := q.DeleteHoldsOfObject(ctx, blobdb.DeleteHoldsOfObjectParams{OrgID: org, ObjectID: o.ID}); err != nil {
			return err
		}
		_, err := q.EraseObject(ctx, blobdb.EraseObjectParams{OrgID: org, ID: o.ID})
		return err
	})
}
