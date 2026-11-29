package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jk-magic-creations/launchway/internal/blobstore"
	"github.com/jk-magic-creations/launchway/internal/pipeline"
	"github.com/jk-magic-creations/launchway/internal/store"
)

// Build caches (schema 25). A step's cache: key (see pipeline.Cache) keeps
// directories between runs. An entry is one archive, kept in the artifact
// blob store under caches/, whose bytes are uploaded in chunks exactly as
// artifacts' are, and never changed once committed.
//
// Who may read and write which entry is the security heart of the feature (schema 35 added the pipeline
// and sensitive rules below):
// a run of untrusted code (a pull request from anyone who can open one, a
// draft that is not in Git) must never be able to plant bytes that a trusted
// run restores and then runs. So an entry's scope is worked out here, on the
// server, from the run the lease belongs to; a runner's requests carry no
// scope, and a runner cannot name an entry that its run's scopes do not
// reach.
//
//	default       runs of the project's default branch: push, schedule,
//	              webhook, manual on that branch
//	ref:<ref>     any other branch or tag, by its full ref name
//	pull:<n>      a run for pull request n
//
// A run reads its own scope first and then default; it writes only its own
// scope; a pull-request or draft run never writes default or ref:*, and a
// draft run writes nothing. Nothing is read or written across projects.
//
// The store keeps the bytes and the table caches the account:
//
//   - A commit that would take a project past its quota evicts the project's
//     least recently used entries in the same transaction, or is refused.
//     Every counter and every status change is conditional, so several
//     servers committing and evicting at once end each entry once and count
//     its bytes once.
//   - Every server's pruner ends entries idle for longer than the policy
//     says and uploads that stalled, and removes the bytes of ended entries
//     a little later (so that a download in flight finishes).

// schemaCache is the schema that brought build caches.
const schemaCache = pipeline.SchemaCache

// FeatureCache is what a runner that restores and saves caches says it can
// do (RunnerInfo.Features). A step with a cache is only leased to such a
// runner: an older one would run it without restoring anything and without
// saying so.
const FeatureCache = "cache"

// Statuses of an entry, in caches.status. removing is internal: an ended
// entry whose bytes some server is deleting.
const (
	cacheUploading = "uploading"
	cacheKept      = "kept"
	cacheEnded     = "ended"
	cacheRemoving  = "removing"
)

// Scopes.
const (
	cacheScopeDefault = "default"
	cacheScopeRef     = "ref:"
	cacheScopePull    = "pull:"
)

// Limits and timings of caches.
const (
	// MaxCacheFiles bounds how many files one entry may hold.
	MaxCacheFiles = 1000000
	// cacheEndedGrace is how long the bytes of an ended entry stay, so that
	// a restore that began before it ended can finish.
	cacheEndedGrace = 10 * time.Minute
	// cacheStaleUpload is how long an upload may make no progress.
	cacheStaleUpload = 48 * time.Hour
	// cacheOrphanedUpload is how long an upload whose step attempt no runner
	// holds any more is waited for.
	cacheOrphanedUpload = 10 * time.Minute
	pruneBatchCaches    = 200
)

var cachePlatformRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{0,31}/[a-z0-9][a-z0-9_.-]{0,31}$`)

// ---- rows ----

type cacheRowT struct {
	ID, Project, Scope, Name, Key, Platform string
	BlobKey, Store, SHA256                  string
	Bytes                                   int64
	Files                                   int
	CreatedRun, CreatedStep                 string
	CreatedAttempt                          int
	CreatedAt, LastUsedAt, Hits             int64
	Status                                  string
	EndedAt                                 int64
	UploadID                                string
	Received                                int64
	HashState                               string
	Parts                                   []blobstore.Part
	// Pipeline is the namespace the entry belongs to (see cacheNamespace),
	// Sensitive whether it is never read outside its own scope, Generation
	// which of the entries of one key it is (the newest is restored), and
	// Content a digest of what it holds.
	Pipeline   string
	Sensitive  bool
	Generation int
	Content    string
	BornAt     int64
}

// cacheFrom is an entry as the engine uses it, read from the store's row.
func cacheFrom(r store.CacheRow) (*cacheRowT, error) {
	c := &cacheRowT{ID: r.ID, Project: r.Project, Scope: r.Scope, Name: r.Name, Key: r.Key, Platform: r.Platform, BlobKey: r.BlobKey, Store: r.Store,
		SHA256: r.SHA256, Bytes: r.Bytes, Files: r.Files, CreatedRun: r.CreatedRun, CreatedStep: r.CreatedStep, CreatedAttempt: r.CreatedAttempt,
		CreatedAt: r.CreatedAt, LastUsedAt: r.LastUsedAt, Hits: r.Hits, Status: r.Status, EndedAt: r.EndedAt, UploadID: r.UploadID, Received: r.Received,
		HashState: r.HashState, Pipeline: r.Pipeline, Sensitive: r.Sensitive, Generation: r.Generation, Content: r.Content, BornAt: r.BornAt}
	if err := json.Unmarshal([]byte(r.Parts), &c.Parts); err != nil {
		return nil, fmt.Errorf("cache entry %s: reading its parts: %w", c.ID, err)
	}
	return c, nil
}

// cacheRow reads an entry of the Organization the transaction is for, or ErrNotFound.
func cacheRow(ct *store.CacheTx, id string) (*cacheRowT, error) {
	r, err := ct.Row(id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, fmt.Errorf("%w: cache entry %s", ErrNotFound, clipText(id, 60))
	}
	if err != nil {
		return nil, err
	}
	return cacheFrom(r)
}

// cachesIn is the caches of an Organization on a transaction of the engine's (the same transaction as the lease that is
// checked beside it, until the Flight engine moves).
func (e *Engine) cachesIn(tx *txx, sc store.Scope) (*store.CacheTx, error) {
	b, err := e.bindTx(tx, sc)
	if err != nil {
		return nil, err
	}
	return e.wall.env.CachesIn(b), nil
}

// bindTx binds an engine transaction to an Organization the first time the store is used on it. One transaction acts for one
// Organization: asking for another is store.ErrScopeConflict.
func (e *Engine) bindTx(tx *txx, sc store.Scope) (*store.ScopedTx, error) {
	b, err := e.wall.env.Bind(txConn{tx}, sc, tx.bound)
	if err == nil {
		tx.bound = b
	}
	return b, err
}

// rosterIn is the roster of an Organization on an engine transaction.
func (e *Engine) rosterIn(tx *txx, sc store.Scope) (*store.RosterTx, error) {
	b, err := e.bindTx(tx, sc)
	if err != nil {
		return nil, err
	}
	return e.wall.roster.In(b), nil
}

// cacheDo runs fn on the Organization's caches in a transaction of the store's own.
func (e *Engine) cacheDo(sc store.Scope, write bool, fn func(ct *store.CacheTx) error) error {
	return e.wall.env.Caches(sc, write, fn)
}

// cacheRowOf reads an entry of the Organization.
func (e *Engine) cacheRowOf(sc store.Scope, id string) (r *cacheRowT, err error) {
	err = e.cacheDo(sc, false, func(ct *store.CacheTx) error {
		r, err = cacheRow(ct, id)
		return err
	})
	return r, err
}

// cacheState is what the engine keeps for build caches between calls. It is
// one field of Engine so that engine.go does not grow with the feature.
type cacheState struct {
	// strayAfter is where removeCacheStrays carries on, for each prefix (one for each Organization).
	strayAfter map[string]string
	// defaultBranch is how to find a project's default branch (see
	// SetDefaultBranch).
	defaultBranch atomic.Pointer[func(string) string]
	// readers counts the downloads of each entry in progress on this server
	// (see OpenCache), so that the pruner does not remove the bytes of an
	// ended entry under one.
	mu      sync.Mutex
	readers map[string]int
}

func (s *cacheState) startReading(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.readers == nil {
		s.readers = map[string]int{}
	}
	s.readers[id]++
}

func (s *cacheState) stopReading(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.readers[id] <= 1 {
		delete(s.readers, id)
		return
	}
	s.readers[id]--
}

func (s *cacheState) reading(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.readers[id] > 0
}
