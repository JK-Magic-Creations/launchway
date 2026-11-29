package engine

import (
	"errors"
	"fmt"
	"time"

	"github.com/jk-magic-creations/launchway/internal/pipeline"
	"github.com/jk-magic-creations/launchway/internal/store"
)

// ---- ending entries ----

// lockCacheUsage takes a project's usage row, which every change of the
// project's entries must do before it touches an entry: the usage row first,
// then entries, in every transaction (CommitCache and BeginCache through
// reserveCacheBytes, the pruner, deletion), so that servers working on the
// same project at once wait for each other in one order and cannot deadlock.
func lockCacheUsage(ct *store.CacheTx, project string) error { return ct.LockUsage(project) }

// endKeptCache ends a kept entry and gives its bytes back to its project's
// usage. It is conditional on the entry being kept, so of several servers
// ending one entry exactly one does, and the bytes are given back once. It
// returns how many entries it ended (0 or 1) and their size. It takes the
// project's usage row before the entry's (see lockCacheUsage), which is
// harmless for a caller that holds it already.
func endKeptCache(ct *store.CacheTx, id, by, note string, now int64) (int, int64, error) {
	project, err := ct.ProjectOf(id)
	if errors.Is(err, store.ErrNotFound) {
		return 0, 0, nil
	}
	if err != nil {
		return 0, 0, err
	}
	if err := lockCacheUsage(ct, project); err != nil {
		return 0, 0, err
	}
	bytes, ok, err := ct.End(id, cacheKept, cacheEnded, clipNote(by, note), now)
	if err != nil || !ok {
		return 0, 0, err
	}
	return 1, bytes, ct.Refund(project, bytes)
}

func clipNote(by, note string) string {
	switch {
	case by == "":
		return cleanText(note, 200)
	case note == "":
		return by
	}
	return cleanText(by+": "+note, 200)
}

// endCacheByID ends an entry, kept or uploading.
func (e *Engine) endCacheByID(id, by, note string) error {
	sc := e.scope0()
	r, err := e.cacheRowOf(sc, id)
	if err != nil {
		return err
	}
	return e.artifactTxFor(sc, func(tx *txx, now int64) error {
		ct, err := e.cachesIn(tx, sc)
		if err != nil {
			return err
		}
		_, err = endCacheTx(ct, r, by, note, now)
		return err
	})
}

// errCacheFull says a reservation of bytes did not fit in the project's
// quota even after every kept entry was ended. A transaction that gets it
// returns it, so that the entries it ended are not lost for nothing.
var errCacheFull = errors.New("the project's caches are full")

// reserveCacheBytes charges bytes to a project's usage, which counts the
// entries kept and the uploads in progress, ending entries (the least
// recently used one of the scopes that are not the default branch's, and
// the default branch's only when nothing else is left: many pull requests
// and branches, each writing its own scope, then cannot push the default
// branch's cache out, which every other run restores) until they fit within
// limit. It says how many it ended and how many bytes they held, and
// whether the bytes now fit.
func reserveCacheBytes(ct *store.CacheTx, project string, bytes, limit, now int64) (evicted int, freed int64, fits bool, err error) {
	if err := lockCacheUsage(ct, project); err != nil {
		return 0, 0, false, err
	}
	for {
		ok, err := ct.Charge(project, bytes, limit)
		if err != nil {
			return evicted, freed, false, err
		}
		if ok {
			return evicted, freed, true, nil
		}
		victim, found, err := ct.Victim(project, cacheKept, cacheScopeDefault)
		if err != nil {
			return evicted, freed, false, err
		}
		if !found {
			return evicted, freed, false, nil
		}
		n, size, err := endKeptCache(ct, victim, "", "evicted: the project's caches were over their quota", now)
		if err != nil {
			return evicted, freed, false, err
		}
		evicted += n
		freed += size
	}
}

// endCacheTx ends an entry in whichever of uploading or kept it is, and
// gives its bytes back to the project's usage either way.
func endCacheTx(ct *store.CacheTx, r *cacheRowT, by, note string, now int64) (bool, error) {
	if err := lockCacheUsage(ct, r.Project); err != nil {
		return false, err
	}
	n, _, err := endKeptCache(ct, r.ID, by, note, now)
	if err != nil || n == 1 {
		return n == 1, err
	}
	bytes, ok, err := ct.End(r.ID, cacheUploading, cacheEnded, clipNote(by, note), now)
	if err != nil || !ok {
		return false, err
	}
	// An upload was charged when it began (see BeginCache).
	return true, ct.Refund(r.Project, bytes)
}

// ---- listing and deleting ----

// CacheEntryView is an entry as listed.
type CacheEntryView struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Key        string `json:"key"`
	Scope      string `json:"scope"`
	Platform   string `json:"platform"`
	Bytes      int64  `json:"bytes"`
	Files      int    `json:"files"`
	Status     string `json:"status"` // uploading or kept
	CreatedAt  int64  `json:"created_at"`
	LastUsedAt int64  `json:"last_used_at"`
	Hits       int64  `json:"hits"`
	// Pipeline is whose entry it is: pipeline:<name>, or shared:<name> for a
	// group of caches that pipelines share; Generation which of the entries
	// of its key it is (the newest is restored); Sensitive whether it is
	// never read outside its scope.
	Pipeline   string `json:"pipeline"`
	Generation int    `json:"generation"`
	Sensitive  bool   `json:"sensitive,omitempty"`
	// RunID and RunNumber are the run that wrote it.
	RunID     string `json:"run_id"`
	RunNumber int    `json:"run_number"`
}

// CacheTotals compares what a project keeps with its quota.
type CacheTotals struct {
	Entries int   `json:"entries"`
	Bytes   int64 `json:"bytes"`
	// QuotaBytes is the most the project may keep, MaxEntryBytes the most
	// one entry may hold, and IdleDays how long an entry nobody restored is
	// kept.
	QuotaBytes    int64 `json:"quota_bytes"`
	MaxEntryBytes int64 `json:"max_entry_bytes"`
	IdleDays      int   `json:"idle_days"`
}

// CacheList is a project's caches.
type CacheList struct {
	Project string           `json:"project"`
	Entries []CacheEntryView `json:"entries"`
	Totals  CacheTotals      `json:"totals"`
	Policy  CachePolicyView  `json:"policy"`
}

// Caches lists a project's entries, newest use first, with what it keeps
// against its quota.
func (e *Engine) Caches(project string) (*CacheList, error) { return e.CachesOf(e.scope0(), project) }

// CachesOf is Caches for one Organization.
func (e *Engine) CachesOf(sc store.Scope, project string) (*CacheList, error) {
	if !e.knows(schemaCache) {
		return nil, fmt.Errorf("%w: this server does not know build caches (schema %d)", ErrConflict, schemaCache)
	}
	var lim cacheLimits
	var rows []store.CacheListRow
	err := e.cacheDo(sc, false, func(ct *store.CacheTx) (err error) {
		if lim, err = e.readCacheLimits(ct, project); err != nil {
			return err
		}
		rows, err = ct.List(project, cacheKept, cacheUploading)
		return err
	})
	if err != nil {
		return nil, err
	}
	out := &CacheList{Project: project, Entries: []CacheEntryView{}, Policy: lim.view()}
	for _, x := range rows {
		v := CacheEntryView{ID: x.ID, Name: x.Name, Key: x.Key, Scope: x.Scope, Platform: x.Platform, Bytes: x.Bytes, Files: x.Files, Status: x.Status,
			CreatedAt: x.CreatedAt, LastUsedAt: x.LastUsedAt, Hits: x.Hits, Pipeline: x.Pipeline, Generation: x.Generation, Sensitive: x.Sensitive,
			RunID: x.RunID, RunNumber: x.RunNumber}
		out.Entries = append(out.Entries, v)
		// What counts against the quota is what is kept and what is being
		// uploaded.
		out.Totals.Bytes += v.Bytes
		if v.Status == cacheKept {
			out.Totals.Entries++
		}
	}
	out.Totals.QuotaBytes, out.Totals.MaxEntryBytes, out.Totals.IdleDays = lim.maxProject, lim.maxEntry, int(lim.idle/(24*time.Hour))
	return out, nil
}

// CachesDeleted says what a delete ended.
type CachesDeleted struct {
	Ended int   `json:"ended"`
	Bytes int64 `json:"bytes"`
}

// DeleteCaches ends one entry of a project (by id), or every entry of a
// name (all scopes, keys and platforms). The next run that wanted one
// starts without it. Exactly one of id and name is given.
func (e *Engine) DeleteCaches(project, id, name, actor string) (*CachesDeleted, error) {
	return e.DeleteCachesOf(e.scope0(), project, id, name, actor)
}

// DeleteCachesOf is DeleteCaches for one Organization.
func (e *Engine) DeleteCachesOf(sc store.Scope, project, id, name, actor string) (*CachesDeleted, error) {
	if !e.knows(schemaCache) {
		return nil, fmt.Errorf("%w: this server does not know build caches (schema %d)", ErrConflict, schemaCache)
	}
	if (id == "") == (name == "") {
		return nil, fmt.Errorf("%w: say which entry (id) or which cache (name), not both and not neither", ErrInvalid)
	}
	var victims []*cacheRowT
	if id != "" {
		r, err := e.cacheRowOf(sc, id)
		if err != nil || r.Project != project || (r.Status != cacheKept && r.Status != cacheUploading) {
			return nil, fmt.Errorf("%w: no cache entry %s in %s", ErrNotFound, clipText(id, 60), project)
		}
		victims = append(victims, r)
	} else {
		if !pipeline.ValidArtifactName(name) {
			return nil, fmt.Errorf("%w: %q is not a cache name", ErrInvalid, clipText(name, 60))
		}
		var found []store.CacheRow
		if err := e.cacheDo(sc, false, func(ct *store.CacheTx) (err error) {
			found, err = ct.Named(project, name, cacheKept, cacheUploading)
			return err
		}); err != nil {
			return nil, err
		}
		for _, f := range found {
			r, err := cacheFrom(f)
			if err != nil {
				return nil, err
			}
			victims = append(victims, r)
		}
		if len(victims) == 0 {
			return nil, fmt.Errorf("%w: %s has no cache called %s", ErrNotFound, project, name)
		}
	}
	out := &CachesDeleted{}
	for _, r := range victims {
		err := e.artifactTxFor(sc, func(tx *txx, now int64) error {
			ct, err := e.cachesIn(tx, sc)
			if err != nil {
				return err
			}
			ended, err := endCacheTx(ct, r, actor, "deleted", now)
			if ended {
				out.Ended++
				if r.Status == cacheKept {
					out.Bytes += r.Bytes
				}
			}
			return err
		})
		if err != nil {
			return out, err
		}
	}
	return out, nil
}
