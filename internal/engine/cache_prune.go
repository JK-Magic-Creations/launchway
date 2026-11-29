package engine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/jk-magic-creations/launchway/internal/blobstore"
	"github.com/jk-magic-creations/launchway/internal/store"
)

// ---- the pruner ----

// pruneCaches ends entries idle for longer than their project's policy
// says, uploads that stalled or whose step attempt is gone, and entries
// over a quota that was lowered, and removes the bytes of ended entries.
// Every server does this, possibly at the same moment, which is safe: every
// change of an entry is conditional on its status, so an entry is ended
// once and its bytes given back once, and the bytes of an ended entry are
// removed by the one server whose conditional update claims them (a claim
// whose server stopped is taken over after a while).
func (e *Engine) pruneCaches(ctx context.Context) {
	if !e.knows(schemaCache) {
		return
	}
	// Every Organization's caches, each under its own scope: an entry, its bytes and its project's charge are never
	// looked at or ended on behalf of another Organization.
	err := e.eachBase(ctx, func(sc store.Scope) error {
		e.pruneCachesOf(ctx, sc)
		return nil
	})
	if err != nil {
		e.log.Warn("listing the Organizations to prune the caches of; trying again later", "err", err)
	}
}

// cacheKeyPrefix is where an Organization's cache bytes are in the blob store: "caches/" for the default Organization
// (where they always were) and "bases/<id>/caches/" for any other, so that what an Organization keeps can be listed,
// measured and removed by prefix.
func (e *Engine) cacheKeyPrefix(sc store.Scope) string {
	if sc == e.scope0() {
		return "caches/"
	}
	return "bases/" + string(sc.ID()) + "/caches/"
}

func (e *Engine) pruneCachesOf(ctx context.Context, sc store.Scope) {
	// It has a budget of its own, whatever is left of the caller's.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Minute)
	defer cancel()
	now := e.now().UnixMilli()
	if err := e.expireCaches(sc, now); err != nil {
		e.log.Warn("ending idle caches; trying again later", "err", err)
	}
	if err := e.failStaleCacheUploads(sc, now); err != nil {
		e.log.Warn("ending abandoned cache uploads; trying again later", "err", err)
	}
	if err := e.trimCaches(sc); err != nil {
		e.log.Warn("trimming caches to their quota; trying again later", "err", err)
	}
	if e.arts.Store == nil {
		return
	}
	if err := e.removeCacheBytes(ctx, sc, e.arts.Store, now); err != nil {
		e.log.Warn("removing the bytes of ended caches; trying again later", "err", err)
	}
	e.collectCacheStrays(ctx, sc)
}

// expireCaches ends kept entries not restored for their project's idle
// days.
func (e *Engine) expireCaches(sc store.Scope, now int64) error {
	var projects []string
	if err := e.cacheDo(sc, false, func(ct *store.CacheTx) (err error) {
		projects, err = ct.KeptProjects(cacheKept)
		return err
	}); err != nil {
		return err
	}
	n := 0
	for _, project := range projects {
		lim, err := e.cacheLimitsOf(sc, project)
		if err != nil {
			return err
		}
		cutoff := now - lim.idle.Milliseconds()
		var list, old []string
		if err := e.cacheDo(sc, false, func(ct *store.CacheTx) (err error) {
			list, err = ct.Idle(project, cacheKept, cutoff, pruneBatchCaches)
			if err != nil {
				return err
			}
			// An entry whose contents were started from scratch longer ago than
			// the maximum age is never restored (the step rebuilds it); it only
			// takes room. A cache's own max_age may be shorter than the policy's,
			// never longer, so the policy's is when none can be restored.
			old, err = ct.Aged(project, cacheKept, now-lim.maxAge.Milliseconds(), pruneBatchCaches)
			return err
		}); err != nil {
			return err
		}
		for _, x := range []struct {
			ids []string
			why string
		}{
			{list, fmt.Sprintf("not used for %d days", int(lim.idle/(24*time.Hour)))},
			{old, fmt.Sprintf("older than the maximum age of %d days", int(lim.maxAge/(24*time.Hour)))},
		} {
			for _, id := range x.ids {
				err := e.artifactTxFor(sc, func(tx *txx, now int64) error {
					ct, err := e.cachesIn(tx, sc)
					if err != nil {
						return err
					}
					if err := lockCacheUsage(ct, project); err != nil {
						return err
					}
					k, _, err := endKeptCache(ct, id, "", x.why, now)
					n += k
					return err
				})
				if err != nil {
					return err
				}
			}
		}
	}
	if n > 0 {
		e.log.Info("idle caches ended", "count", n)
	}
	return nil
}

// failStaleCacheUploads ends uploads that made no progress for 48 hours,
// and uploads whose step attempt no runner holds any more.
func (e *Engine) failStaleCacheUploads(sc store.Scope, now int64) error {
	var list []string
	if err := e.cacheDo(sc, false, func(ct *store.CacheTx) (err error) {
		list, err = ct.StaleUploads(cacheUploading, now-cacheStaleUpload.Milliseconds(), now-cacheOrphanedUpload.Milliseconds(), pruneBatchCaches)
		return err
	}); err != nil {
		return err
	}
	for _, id := range list {
		r, err := e.cacheRowOf(sc, id)
		if err != nil {
			continue
		}
		if err := e.artifactTxFor(sc, func(tx *txx, now int64) error {
			ct, err := e.cachesIn(tx, sc)
			if err != nil {
				return err
			}
			_, err = endCacheTx(ct, r, "", "the upload did not complete", now)
			return err
		}); err != nil {
			return err
		}
	}
	return nil
}

// queryAll runs a query and reads every row with scan, closing the rows
// before it returns, so that nothing is held open while the caller goes on to
// use the database again.
func queryAll[T any](db interface {
	Query(string, ...any) (*sql.Rows, error)
}, scan func(*sql.Rows) (T, error), q string, args ...any) ([]T, error) {
	rows, err := db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []T
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// trimCaches ends the least recently used entries of projects that keep
// more than their quota allows, which happens when the quota is lowered.
func (e *Engine) trimCaches(sc store.Scope) error {
	var all []store.UsageOf
	if err := e.cacheDo(sc, false, func(ct *store.CacheTx) (err error) {
		all, err = ct.Charged()
		return err
	}); err != nil {
		return err
	}
	for _, u := range all {
		lim, err := e.cacheLimitsOf(sc, u.Project)
		if err != nil {
			return err
		}
		if u.Bytes <= lim.maxProject {
			continue
		}
		err = e.artifactTxFor(sc, func(tx *txx, now int64) error {
			ct, err := e.cachesIn(tx, sc)
			if err != nil {
				return err
			}
			if err := lockCacheUsage(ct, u.Project); err != nil {
				return err
			}
			used, err := ct.Usage(u.Project)
			if err != nil {
				return err
			}
			for used > lim.maxProject {
				victim, found, err := ct.Victim(u.Project, cacheKept, cacheScopeDefault)
				if err != nil {
					return err
				}
				if !found {
					return nil
				}
				_, freed, err := endKeptCache(ct, victim, "", "evicted: the project's caches were over their quota", now)
				if err != nil {
					return err
				}
				used -= freed
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// removeCacheBytes deletes the bytes of ended entries, and then their rows.
func (e *Engine) removeCacheBytes(ctx context.Context, sc store.Scope, blobs blobstore.Store, now int64) error {
	var cands []store.RemovalCandidate
	if err := e.cacheDo(sc, false, func(ct *store.CacheTx) (err error) {
		cands, err = ct.Removable(cacheEnded, cacheRemoving, now-cacheEndedGrace.Milliseconds(), now-cacheOrphanedUpload.Milliseconds(), pruneBatchCaches)
		return err
	}); err != nil {
		return err
	}
	removed := 0
	for _, c := range cands {
		if e.caches.reading(c.ID) {
			continue // a download of its bytes is in progress; they go once it is over and the grace has passed
		}
		var claimed bool
		err := e.artifactTxFor(sc, func(tx *txx, now int64) error {
			ct, err := e.cachesIn(tx, sc)
			if err != nil {
				return err
			}
			claimed, err = ct.Claim(c.ID, c.Status, cacheRemoving, c.EndedAt, now)
			return err
		})
		if err != nil {
			return err
		}
		if !claimed {
			continue
		}
		if c.Upload != "" {
			if err := blobs.AbortUpload(ctx, c.Key, c.Upload); err != nil && !errors.Is(err, blobstore.ErrNotFound) {
				return fmt.Errorf("abandoning the upload of cache entry %s: %w", c.ID, err)
			}
		}
		if err := blobs.Delete(ctx, c.Key); err != nil && !errors.Is(err, blobstore.ErrNotFound) {
			return fmt.Errorf("deleting the bytes of cache entry %s: %w", c.ID, err)
		}
		err = e.artifactTxFor(sc, func(tx *txx, now int64) error {
			ct, err := e.cachesIn(tx, sc)
			if err != nil {
				return err
			}
			return ct.Forget(c.ID, cacheRemoving)
		})
		if err != nil {
			return err
		}
		removed++
	}
	if removed > 0 {
		e.log.Info("removed the bytes of ended caches", "count", removed)
	}
	return nil
}

// collectCacheStrays deletes objects under caches/ that no entry refers to
// (left by a server that stopped between writing the bytes and recording
// the entry), in the database store, which can list its keys. Like
// removeStrays, it reads keys in pages from where the last pass stopped.
func (e *Engine) collectCacheStrays(ctx context.Context, sc store.Scope) {
	d, ok := e.arts.Store.(*blobstore.Database)
	if !ok {
		return
	}
	if err := e.removeCacheStrays(ctx, sc, d); err != nil {
		e.log.Warn("removing objects of the database store that no cache entry refers to; trying again later", "err", err)
	}
}

func (e *Engine) removeCacheStrays(ctx context.Context, sc store.Scope, d *blobstore.Database) error {
	prefix := e.cacheKeyPrefix(sc)
	e.caches.mu.Lock()
	after := e.caches.strayAfter[prefix]
	e.caches.mu.Unlock()
	keys, err := d.Keys(ctx, prefix, after, pruneBatchCaches)
	if err != nil {
		return err
	}
	e.caches.mu.Lock()
	if e.caches.strayAfter == nil {
		e.caches.strayAfter = map[string]string{}
	}
	if len(keys) < pruneBatchCaches {
		e.caches.strayAfter[prefix] = "" // start over next time
	} else {
		e.caches.strayAfter[prefix] = keys[len(keys)-1]
	}
	e.caches.mu.Unlock()
	cutoff := e.now().Add(-strayGrace).UnixMilli()
	removed := 0
	for _, k := range keys {
		var used bool
		if err := e.cacheDo(sc, false, func(ct *store.CacheTx) (err error) {
			used, err = ct.KeyInUse(k)
			return err
		}); err != nil {
			return err
		}
		if used {
			continue
		}
		var created int64
		if err := e.db.QueryRow(`SELECT created_at FROM blob_objects WHERE key = ?`, k).Scan(&created); err != nil || created > cutoff {
			continue
		}
		if err := d.Delete(ctx, k); err != nil {
			return err
		}
		removed++
	}
	if removed > 0 {
		e.log.Info("removed objects of the database store that no cache entry refers to", "count", removed)
	}
	return nil
}
