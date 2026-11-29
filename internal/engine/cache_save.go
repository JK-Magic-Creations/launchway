package engine

import (
	"context"
	"crypto/sha256"
	"encoding"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/blobstore"
	"github.com/jk-magic-creations/launchway/internal/ids"
	istore "github.com/jk-magic-creations/launchway/internal/store"
)

// ---- saving ----

// BeginCache declares an entry to save.
type BeginCache struct {
	Name     string `json:"name"`
	Key      string `json:"key"`
	Platform string `json:"platform"`
	Bytes    int64  `json:"bytes"`  // of the archive
	Files    int    `json:"files"`  // in it
	SHA256   string `json:"sha256"` // of the archive
	// Base is the entry this one was started from: the one restored,
	// exactly or as a fallback, or the one found too old. A key that already
	// has an entry is saved again as a newer generation only by a step that
	// started from that entry; the contents' age (born_at) carries over from
	// the base while it is within the maximum age, so that a chain of
	// refreshes ends and the cache is rebuilt from scratch.
	Base string `json:"base,omitempty"`
	// Content is a digest of what the archive holds (see executor.ContentDigest).
	Content string `json:"content,omitempty"`
}

// BegunCache says what to send. Exists says the entry is already kept (or
// being saved by another run): nothing is sent, and that is not an error.
type BegunCache struct {
	ID     string `json:"id,omitempty"`
	Exists bool   `json:"exists,omitempty"`
	Reason string `json:"reason,omitempty"`
	Scope  string `json:"scope,omitempty"`
	// Generation is the entry's generation: 1, or more for a key saved again.
	Generation int `json:"generation,omitempty"`
	// Evicted is how many of the project's other entries were ended to make
	// room for the bytes this entry reserves.
	Evicted    int   `json:"evicted,omitempty"`
	Received   int64 `json:"received"`
	ChunkBytes int64 `json:"chunk_bytes"`
}

func cacheBytesText(n int64) string {
	switch {
	case n >= 1<<30:
		return trimZero(fmt.Sprintf("%.1f", float64(n)/(1<<30))) + " GiB"
	default:
		return sizeText(n)
	}
}

// BeginCache declares an entry of the step attempt a lease holds, in the
// scope the server decides, or finds that it exists. A declaration the
// policy refuses (caching is off, the entry is over the limits, this run
// may not save) fails with ErrForbidden or ErrQuota, saying why in plain
// words; the runner logs it and the step's outcome does not change.
func (e *Engine) BeginCache(ctx context.Context, leaseID string, in BeginCache) (*BegunCache, error) {
	return e.beginCache(ctx, e.scope0(), leaseID, in)
}

// beginCache is BeginCache for the Organization sc: the entry, its charge and its object key are that Organization's (the
// leases are the default Organization's until the Flight engine moves, so only the default is called with a request's lease).
func (e *Engine) beginCache(ctx context.Context, sc istore.Scope, leaseID string, in BeginCache) (*BegunCache, error) {
	if err := checkBeginCache(in); err != nil {
		return nil, err
	}
	cc, err := e.cacheFor(leaseID, in.Name)
	if err != nil {
		return nil, err
	}
	if err := cc.refuseBegin(in); err != nil {
		return nil, err
	}
	store, err := e.storeOrErr()
	if err != nil {
		return nil, err
	}
	project, scope, ns := cc.st.Project, cc.scopes.write, cc.namespace(in.Name)
	sensitive := boolInt(cc.sensitive(in.Name))
	same := func(r *cacheRowT) bool {
		return r.CreatedRun == cc.l.runID && r.CreatedStep == cc.l.stepID && r.CreatedAttempt == cc.l.attempt && r.SHA256 == in.SHA256 && r.Bytes == in.Bytes
	}
	// Entries are immutable: one that exists is not replaced.
	existing := func(ct *istore.CacheTx) (*cacheRowT, error) {
		x, err := ct.Existing(project, scope, ns, in.Name, in.Key, in.Platform, cacheUploading, cacheKept)
		if errors.Is(err, istore.ErrNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		return cacheFrom(x)
	}
	existingNow := func() (r *cacheRowT, err error) {
		err = e.cacheDo(sc, false, func(ct *istore.CacheTx) error { r, err = existing(ct); return err })
		return r, err
	}
	decide := func(r *cacheRowT) (int, *BegunCache) { return decideGeneration(r, r != nil && same(r), in.Base, scope) }
	if r, err := existingNow(); err != nil {
		return nil, err
	} else if _, answer := decide(r); answer != nil && answer.ID == "" {
		return answer, nil
	}
	id := ids.New("cch")
	blobKey := e.cacheKeyPrefix(sc) + strings.ReplaceAll(id, "_", "-")
	uploadID, err := store.CreateUpload(ctx, blobKey)
	if err != nil {
		return nil, fmt.Errorf("starting the upload of the cache: %w", err)
	}
	var out *BegunCache
	won := false
	err = e.artifactTxFor(sc, func(tx *txx, now int64) error {
		out, won = nil, false
		if err := leaseHeld(tx, leaseID); err != nil {
			return err
		}
		ct, err := e.cachesIn(tx, sc)
		if err != nil {
			return err
		}
		r, err := existing(ct)
		if err != nil {
			return err
		}
		gen, answer := decide(r)
		if answer != nil {
			out = answer // exists, or this attempt asked before and carries on
			return nil
		}
		born := now
		if base := e.cacheBase(ct, cc, in.Base); base != nil && base.BornAt >= now-cc.maxAge(in.Name).Milliseconds() {
			born = base.BornAt
		}
		// The bytes are charged to the project's quota from here, until the
		// entry ends: what is being uploaded takes room as much as what is
		// kept, so that a loop of declarations cannot park more than the
		// quota allows.
		evicted, _, fits, err := reserveCacheBytes(ct, project, in.Bytes, cc.limits.maxProject, now)
		if err != nil {
			return err
		}
		if !fits {
			return errCacheFull
		}
		if err := ct.Insert(istore.CacheRow{ID: id, Project: project, Scope: scope, Name: in.Name, Key: in.Key, Platform: in.Platform, BlobKey: blobKey,
			Store: store.Name(), SHA256: in.SHA256, Bytes: in.Bytes, Files: in.Files, CreatedRun: cc.l.runID, CreatedStep: cc.l.stepID,
			CreatedAttempt: cc.l.attempt, CreatedAt: now, LastUsedAt: now, Status: cacheUploading, UploadID: uploadID, Pipeline: ns,
			Sensitive: sensitive != 0, Generation: gen, Content: in.Content, BornAt: born}); err != nil {
			return err
		}
		won = true
		out = &BegunCache{ID: id, Scope: scope, Evicted: evicted, ChunkBytes: ArtifactChunkBytes, Generation: gen}
		return nil
	})
	if isConflict(err) {
		// Another run saved the same generation of the key at the same moment.
		_ = store.AbortUpload(context.WithoutCancel(ctx), blobKey, uploadID)
		if r, qerr := existingNow(); qerr == nil && r != nil {
			return existsAnswer(r, scope), nil
		}
		return nil, err
	}
	if err != nil || !won {
		_ = store.AbortUpload(context.WithoutCancel(ctx), blobKey, uploadID) // even if the caller has gone
	}
	if errors.Is(err, errCacheFull) {
		return nil, fmt.Errorf("%w: this cache is %s, which does not fit in the project's %s of caches, with the entries kept and the uploads in progress (cache policy max_project_gib)",
			ErrQuota, cacheBytesText(in.Bytes), cacheBytesText(cc.limits.maxProject))
	}
	return out, err
}

// checkBeginCache refuses a declaration that no policy could accept.
func checkBeginCache(in BeginCache) error {
	if err := checkCacheKey(in.Key, in.Platform); err != nil {
		return err
	}
	switch {
	case in.Bytes <= 0:
		return fmt.Errorf("%w: an entry holds at least one byte", ErrInvalid)
	case in.Files < 0 || in.Files > MaxCacheFiles:
		return fmt.Errorf("%w: an entry holds at most %d files", ErrInvalid, MaxCacheFiles)
	case !validSHA256(in.SHA256):
		return fmt.Errorf("%w: the SHA-256 must be 64 lower-case hex digits", ErrInvalid)
	case in.Content != "" && !validSHA256(in.Content):
		return fmt.Errorf("%w: the content digest must be 64 lower-case hex digits", ErrInvalid)
	}
	return nil
}

func existsAnswer(r *cacheRowT, scope string) *BegunCache {
	why := "an entry with this key was saved already, and entries are never changed"
	if r.Status == cacheUploading {
		why = "another run is saving an entry with this key"
	}
	return &BegunCache{Exists: true, Reason: why, Scope: scope, ChunkBytes: ArtifactChunkBytes}
}

// PutCacheChunk stores one chunk of an entry being saved: the bytes from
// offset, whose SHA-256 is sum. It returns how many bytes of the entry the
// server has. A chunk the server has already is accepted again without
// effect; one that does not start where the upload is gives a
// *ChunkOffsetError.
func (e *Engine) PutCacheChunk(ctx context.Context, leaseID, id string, offset int64, sum string, data []byte) (int64, error) {
	got := sha256.Sum256(data)
	if hex.EncodeToString(got[:]) != sum {
		return 0, fmt.Errorf("%w: the chunk does not match its SHA-256; it was damaged on the way", ErrInvalid)
	}
	if len(data) == 0 || len(data) > ArtifactChunkBytes || offset < 0 || offset%ArtifactChunkBytes != 0 {
		return 0, fmt.Errorf("%w: a chunk starts at a multiple of %d bytes and holds 1 to %d bytes", ErrInvalid, ArtifactChunkBytes, ArtifactChunkBytes)
	}
	store, err := e.storeOrErr()
	if err != nil {
		return 0, err
	}
	r, cc, err := e.uploadingCache(leaseID, id)
	if err != nil {
		return 0, err
	}
	end := offset + int64(len(data))
	if end > r.Bytes || (end < r.Bytes && len(data) != ArtifactChunkBytes) {
		return 0, fmt.Errorf("%w: every chunk but the last holds %d bytes, and none goes past the entry's %d bytes", ErrInvalid, ArtifactChunkBytes, r.Bytes)
	}
	if r.Received >= end {
		return r.Received, nil // taken before
	}
	if offset != r.Received {
		return 0, &ChunkOffsetError{Received: r.Received}
	}
	h := sha256.New()
	if r.HashState != "" {
		raw, err := base64.StdEncoding.DecodeString(r.HashState)
		if err == nil {
			err = h.(encoding.BinaryUnmarshaler).UnmarshalBinary(raw)
		}
		if err != nil {
			return 0, fmt.Errorf("cache entry %s: reading the state of its SHA-256: %w", r.ID, err)
		}
	}
	h.Write(data)
	state, err := h.(encoding.BinaryMarshaler).MarshalBinary()
	if err != nil {
		return 0, err
	}
	n := int(offset/ArtifactChunkBytes) + 1
	etag, err := store.UploadPart(ctx, r.BlobKey, r.UploadID, n, data)
	if errors.Is(err, blobstore.ErrFull) || errors.Is(err, blobstore.ErrTooLarge) {
		return 0, fmt.Errorf("%w: storing the cache: %v", ErrQuota, err)
	}
	if err != nil {
		return 0, fmt.Errorf("storing part %d of the cache: %w", n, err)
	}
	parts := append(slices.Clone(r.Parts), blobstore.Part{Number: n, ETag: etag})
	partsJSON, _ := json.Marshal(parts)
	moved := false
	err = e.artifactTx(func(tx *txx, now int64) error {
		moved = false
		ct, err := e.cachesIn(tx, e.scope0())
		if err != nil {
			return err
		}
		moved, err = ct.Progress(r.ID, cacheUploading, r.Received, end, base64.StdEncoding.EncodeToString(state), string(partsJSON), now)
		return err
	})
	if err != nil {
		return 0, err
	}
	if !moved {
		// Another server took the same chunk at the same moment, or the
		// entry ended.
		nr, err := e.cacheRowOf(e.scope0(), r.ID)
		if err != nil {
			return 0, err
		}
		if nr.Status == cacheUploading && nr.Received >= end {
			return nr.Received, nil
		}
		if nr.Status != cacheUploading {
			return 0, fmt.Errorf("%w: the cache entry is %s", ErrConflict, nr.Status)
		}
		return 0, &ChunkOffsetError{Received: nr.Received}
	}
	if end < r.Bytes {
		return end, nil
	}
	if hex.EncodeToString(h.Sum(nil)) != r.SHA256 {
		// What arrived is not what was declared: give the entry up.
		_ = e.endCacheByID(r.ID, "", "the bytes received did not have the SHA-256 declared")
		_ = store.AbortUpload(ctx, r.BlobKey, r.UploadID)
		return 0, fmt.Errorf("%w: checksum mismatch: the archive does not have the SHA-256 it was declared with; save it again", ErrInvalid)
	}
	r.Received, r.Parts = end, parts
	_ = cc
	return end, e.completeCache(ctx, store, r)
}

// completeCache makes a fully received entry's object. Completing twice is
// harmless, so a server that finds an entry received but not completed
// (its server stopped in between) finishes the job.
func (e *Engine) completeCache(ctx context.Context, store blobstore.Store, r *cacheRowT) error {
	if err := store.CompleteUpload(ctx, r.BlobKey, r.UploadID, r.Parts); err != nil {
		if size, serr := store.Stat(ctx, r.BlobKey); serr != nil || size != r.Bytes {
			return fmt.Errorf("completing the upload: %w", err)
		}
	}
	return nil
}

// uploadingCache finds an entry being saved by the step attempt a lease
// holds.
func (e *Engine) uploadingCache(leaseID, id string) (*cacheRowT, *cacheContext, error) {
	r, err := e.cacheRowOf(e.scope0(), id)
	if err != nil {
		return nil, nil, err
	}
	cc, err := e.cacheFor(leaseID, "")
	if err != nil {
		return nil, nil, err
	}
	if r.CreatedRun != cc.l.runID || r.CreatedStep != cc.l.stepID || r.CreatedAttempt != cc.l.attempt || r.Project != cc.st.Project {
		return nil, nil, fmt.Errorf("%w: cache entry %s is not of this step attempt", ErrNotFound, id)
	}
	if r.Status != cacheUploading {
		return nil, nil, fmt.Errorf("%w: cache entry %s is %s", ErrConflict, id, r.Status)
	}
	return r, cc, nil
}

// errCacheMoved says an entry changed under a commit's transaction.
var errCacheMoved = errors.New("the cache entry changed under the commit")

// CommittedCache says what committing did.
type CommittedCache struct {
	ID    string `json:"id"`
	Bytes int64  `json:"bytes"`
	// Exists says the entry was already committed: nothing changed.
	Exists bool `json:"exists,omitempty"`
}

// CommitCache makes an entry whose bytes have all arrived a kept one. Its
// bytes have counted against the project's quota since BeginCache reserved
// them, so committing cannot go over it. Two servers committing one entry
// at once: one wins, the other is told it exists.
func (e *Engine) CommitCache(ctx context.Context, leaseID, id string) (*CommittedCache, error) {
	store, err := e.storeOrErr()
	if err != nil {
		return nil, err
	}
	r, err := e.cacheRowOf(e.scope0(), id)
	if err != nil {
		return nil, err
	}
	cc, err := e.cacheFor(leaseID, r.Name)
	if err != nil {
		return nil, err
	}
	if r.CreatedRun != cc.l.runID || r.CreatedStep != cc.l.stepID || r.CreatedAttempt != cc.l.attempt || r.Project != cc.st.Project {
		return nil, fmt.Errorf("%w: cache entry %s is not of this step attempt", ErrNotFound, id)
	}
	switch r.Status {
	case cacheKept:
		return &CommittedCache{ID: r.ID, Bytes: r.Bytes, Exists: true}, nil
	case cacheUploading:
	default:
		return nil, fmt.Errorf("%w: cache entry %s is %s", ErrConflict, id, r.Status)
	}
	if !cc.limits.enabled {
		_ = e.endCacheByID(r.ID, "", "caching was turned off while it was saved")
		return nil, fmt.Errorf("%w: caching is turned off for this project (cache policy)", ErrForbidden)
	}
	if r.Received != r.Bytes {
		return nil, fmt.Errorf("%w: not every byte has been sent yet: the server has %d of %d", ErrConflict, r.Received, r.Bytes)
	}
	if err := e.completeCache(ctx, store, r); err != nil {
		return nil, err
	}
	var out *CommittedCache
	err = e.artifactTx(func(tx *txx, now int64) error {
		out = nil
		if err := leaseHeld(tx, leaseID); err != nil {
			return err
		}
		ct, err := e.cachesIn(tx, e.scope0())
		if err != nil {
			return err
		}
		if err := lockCacheUsage(ct, r.Project); err != nil {
			return err
		}
		// The entry's bytes were charged to the project when it began (see
		// BeginCache), so committing only makes it kept.
		won, err := ct.Commit(r.ID, cacheUploading, cacheKept, now)
		if err != nil {
			return err
		}
		if !won {
			// Another server committed it first (or it ended).
			return errCacheMoved
		}
		out = &CommittedCache{ID: r.ID, Bytes: r.Bytes}
		return endOlderGenerations(ct, r, now)
	})
	if err != nil {
		if errors.Is(err, errCacheMoved) || isConflict(err) {
			// Two committers of the same entry: whoever lost sees it kept.
			if cur, gerr := e.cacheRowOf(e.scope0(), id); gerr == nil && cur.Status == cacheKept {
				return &CommittedCache{ID: r.ID, Bytes: r.Bytes, Exists: true}, nil
			} else if gerr == nil {
				return nil, fmt.Errorf("%w: cache entry %s is %s", ErrConflict, id, cur.Status)
			}
		}
		return nil, err
	}
	return out, nil
}

// refuseBegin is why this run may not save the declared entry (caching is off,
// the run has no scope to write, the entry is over the limits), or nil.
func (cc *cacheContext) refuseBegin(in BeginCache) error {
	switch {
	case !cc.limits.enabled:
		return fmt.Errorf("%w: caching is turned off for this project (cache policy)", ErrForbidden)
	case cc.scopes.write == "":
		return fmt.Errorf("%w: %s", ErrForbidden, cc.scopes.whyNone)
	case in.Bytes > cc.limits.maxEntry:
		return fmt.Errorf("%w: this cache is %s; an entry may hold at most %s (cache policy max_entry_gib)",
			ErrQuota, cacheBytesText(in.Bytes), cacheBytesText(cc.limits.maxEntry))
	case in.Bytes > cc.limits.maxProject:
		return fmt.Errorf("%w: this cache is %s; a project may keep at most %s of caches (cache policy max_project_gib)",
			ErrQuota, cacheBytesText(in.Bytes), cacheBytesText(cc.limits.maxProject))
	}
	return nil
}

// decideGeneration says what an entry of the key already there (r, or nil)
// means for a save that started from base: carry on with this attempt's own
// upload (same), save the next generation (the step started from the newest
// entry), or find that it exists.
func decideGeneration(r *cacheRowT, same bool, base, scope string) (gen int, answer *BegunCache) {
	switch {
	case r == nil:
		return 1, nil
	case r.Status == cacheUploading && same:
		return 0, &BegunCache{ID: r.ID, Scope: scope, Received: r.Received, ChunkBytes: ArtifactChunkBytes, Generation: r.Generation}
	case r.Status == cacheKept && base == r.ID:
		return r.Generation + 1, nil
	}
	return 0, existsAnswer(r, scope)
}
