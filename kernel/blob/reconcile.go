package blob

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/internal/blobdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// The reconciliation compares what a store holds under the prefix of an Organization with the rows. Bytes that no object and no
// session names (an upload whose rows were never written, a part that arrived after an abort, a crash between a store write and
// the rows) are removed; they were never visible and never counted, so removing them changes nothing the Organization can see.
//
// It works a page of listing at a time (reconcilePage keys), for one store at a time, and enqueues itself for the next page, the
// next store, or the next interval; each page costs the page, not the size of the store. Nothing younger than ReconcileMinAge is
// touched, so an upload that is being written is not mistaken for an orphan. A store that cannot list (one behind an agent) is not
// reconciled. A key under the prefix that is not one this part makes is left alone and counted in the audit record of the page.

// reconcilePage is how many keys one run of the job looks at.
const reconcilePage = 200

// reconcilePayload says where the reconciliation is: the store and the last key it looked at.
type reconcilePayload struct {
	Store string `json:"store"`
	After string `json:"after"`
}

// listers are the stores that carry bytes and can list, in the order of their ids.
func (s *Service) listers() []string {
	var out []string
	for _, id := range s.cfg.Stores.IDs() {
		sp, _ := s.cfg.Stores.get(id)
		if _, ok := sp.Store.(store.Lister); ok && sp.carries() {
			out = append(out, id)
		}
	}
	return out
}

// reconcile is the job: one page of one store.
func (s *Service) reconcile(ctx context.Context, scope tenancy.Scope, payload []byte) error {
	var p reconcilePayload
	if len(payload) > 0 && string(payload) != "null" {
		if err := json.Unmarshal(payload, &p); err != nil {
			return fmt.Errorf("%w: reading the payload: %w", ErrInvalid, err)
		}
	}
	ids := s.listers()
	if len(ids) == 0 {
		return s.nextReconcile(ctx, scope, reconcilePayload{}, true)
	}
	if p.Store == "" {
		p.Store = ids[0]
	}
	spec, ok := s.cfg.Stores.get(p.Store)
	lister, isLister := spec.Store.(store.Lister)
	if !ok || !isLister {
		return s.nextReconcile(ctx, scope, reconcilePayload{}, true)
	}
	org := scope.Organization().ID()
	page, err := storeCall(ctx, s.cfg.StoreTimeout, func(ctx context.Context) ([]store.Entry, error) {
		return lister.List(ctx, org.String()+"/", p.After, reconcilePage)
	})
	if err != nil {
		return fmt.Errorf("listing the store %q: %w", p.Store, err)
	}
	if err = s.removeOrphans(ctx, scope, spec, page); err != nil {
		return err
	}
	next := reconcilePayload{Store: p.Store}
	switch {
	case len(page) == reconcilePage:
		next.After = page[len(page)-1].Key
		return s.nextReconcile(ctx, scope, next, false)
	default:
		if err = s.abortOrphanUploads(ctx, scope, spec); err != nil {
			return err
		}
		for i, id := range ids {
			if id == p.Store && i+1 < len(ids) {
				next.Store = ids[i+1]
				return s.nextReconcile(ctx, scope, next, false)
			}
		}
		return s.nextReconcile(ctx, scope, reconcilePayload{}, true)
	}
}

// nextReconcile enqueues the next page at once, or the first page of the next round after the interval.
func (s *Service) nextReconcile(ctx context.Context, scope tenancy.Scope, next reconcilePayload, later bool) error {
	return tenancy.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		opts := []jobOption{dedup("blob.reconcile")}
		if later {
			opts = append(opts, jobRunAt(s.now().Add(s.cfg.ReconcileInterval)))
		}
		return s.enqueue(ctx, tx, scope, jobReconcile, next, opts...)
	})
}

// removeOrphans deletes the entries of a page that are old enough, are keys this part makes, and are the key of no object and no
// session.
func (s *Service) removeOrphans(ctx context.Context, scope tenancy.Scope, spec StoreSpec, page []store.Entry) error {
	org := scope.Organization().ID()
	byKey := map[string]store.Entry{}
	ids := map[string]uuid.UUID{}
	for _, e := range page {
		if s.now().Sub(e.ModTime) < s.cfg.ReconcileMinAge {
			continue
		}
		id, ok := idOfKey(org, e.Key)
		if !ok {
			continue
		}
		byKey[e.Key], ids[e.Key] = e, id
	}
	if len(ids) == 0 {
		return nil
	}
	orphans, err := s.unnamed(ctx, scope, ids)
	if err != nil {
		return err
	}
	for _, key := range orphans {
		e, id := byKey[key], ids[key]
		if err = storeDo(ctx, s.cfg.StoreTimeout, func(ctx context.Context) error { return spec.Store.Delete(ctx, key) }); err != nil {
			return fmt.Errorf("deleting the orphan %s: %w", key, err)
		}
		err = s.tx(ctx, scope, false, func(ctx context.Context, _ *blobdb.Queries, tx tenancy.Tx) error {
			return s.record(ctx, tx, scope, event{kind: KindOrphanRemoved, object: id, store: spec.ID, size: e.Size, reason: "unnamed-bytes"})
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// unnamed are the keys, each with the id it was made of, that no object, session or segment names. Every row is written before the
// bytes under its key are complete, and no key is used by two sessions, so a key found unnamed here is not named later. A segment
// is the exception, its row written after its bytes: ReconcileMinAge covers it.
func (s *Service) unnamed(ctx context.Context, scope tenancy.Scope, keys map[string]uuid.UUID) ([]string, error) {
	if len(keys) == 0 {
		return nil, nil
	}
	org := scope.Organization().ID()
	var ids []uuid.UUID
	for _, id := range keys {
		ids = append(ids, id)
	}
	var rows []blobdb.NamedKeysRow
	err := s.tx(ctx, scope, true, func(ctx context.Context, q *blobdb.Queries, _ tenancy.Tx) error {
		var qerr error
		rows, qerr = q.NamedKeys(ctx, blobdb.NamedKeysParams{OrgID: org, Ids: ids})
		return qerr
	})
	if err != nil {
		return nil, err
	}
	named, segments := map[string]bool{}, map[uuid.UUID]bool{}
	for _, r := range rows {
		if r.StoreKey == "" {
			segments[r.ID] = true
		}
		named[r.StoreKey] = true
	}
	var out []string
	for key, id := range keys {
		// A segment's key is the plain one: the one that ends with its id.
		plain := strings.HasSuffix(key, fmt.Sprintf("/%x", id[:]))
		if !named[key] && (!segments[id] || !plain) {
			out = append(out, key)
		}
	}
	slices.Sort(out)
	return out, nil
}

// idOfKey reads the id out of a key this part made for the Organization: <org>/<kind>/<last two hex digits>/<id>, and for the
// making of a growing object into an ordinary one the same with "-<id of the making>" after it (attemptKey).
func idOfKey(org uuid.UUID, key string) (uuid.UUID, bool) {
	parts := strings.Split(key, "/")
	if len(parts) != 4 || parts[0] != org.String() {
		return uuid.Nil, false
	}
	name, attempt, made := strings.Cut(parts[3], "-")
	if len(name) != 32 || (made && (len(attempt) != 32 || !store.IsLowerHex(attempt))) {
		return uuid.Nil, false
	}
	id, err := uuid.Parse(name)
	if err != nil || storeKey(org, parts[1], id) != strings.TrimSuffix(key, "-"+attempt) {
		return uuid.Nil, false
	}
	return id, true
}

// orphanUploadPages bounds the pages of uploads one run of the reconciliation looks through.
const orphanUploadPages = 20

// abortOrphanUploads aborts the multipart uploads of the Organization at a store that no session names: their parts are bytes the
// store keeps and charges for and no object lists. An upload younger than ReconcileMinAge may be one whose session row is about to
// be written, and is left alone.
func (s *Service) abortOrphanUploads(ctx context.Context, scope tenancy.Scope, spec StoreSpec) error {
	lister, ok := spec.Store.(store.UploadLister)
	if !ok {
		return nil
	}
	org := scope.Organization().ID()
	var afterKey, afterID string
	for range orphanUploadPages {
		page, err := storeCall(ctx, s.cfg.StoreTimeout, func(ctx context.Context) ([]store.Upload, error) {
			return lister.ListUploads(ctx, org.String()+"/", afterKey, afterID, reconcilePage)
		})
		if err != nil {
			return fmt.Errorf("listing the uploads in progress at the store %q: %w", spec.ID, err)
		}
		if err = s.abortUnnamed(ctx, scope, spec, page); err != nil {
			return err
		}
		if len(page) < reconcilePage {
			return nil
		}
		last := page[len(page)-1]
		afterKey, afterID = last.Key, last.ID
	}
	return nil
}

func (s *Service) abortUnnamed(ctx context.Context, scope tenancy.Scope, spec StoreSpec, page []store.Upload) error {
	org := scope.Organization().ID()
	byKey := map[string][]store.Upload{}
	ids := map[string]uuid.UUID{}
	for _, u := range page {
		id, ok := idOfKey(org, u.Key)
		if !ok || s.now().Sub(u.Initiated) < s.cfg.ReconcileMinAge {
			continue
		}
		byKey[u.Key], ids[u.Key] = append(byKey[u.Key], u), id
	}
	orphans, err := s.unnamed(ctx, scope, ids)
	if err != nil {
		return err
	}
	for _, key := range orphans {
		list, id := byKey[key], ids[key]
		for _, u := range list {
			if err = storeDo(ctx, s.cfg.StoreTimeout, func(ctx context.Context) error { return spec.Store.AbortUpload(ctx, u.Key, u.ID) }); err != nil {
				return fmt.Errorf("aborting the orphan upload of %s: %w", u.Key, err)
			}
		}
		err = s.tx(ctx, scope, false, func(ctx context.Context, _ *blobdb.Queries, tx tenancy.Tx) error {
			return s.record(ctx, tx, scope, event{kind: KindOrphanRemoved, object: id, store: spec.ID, reason: "unnamed-upload"})
		})
		if err != nil {
			return err
		}
	}
	return nil
}
