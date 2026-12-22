package blob

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"hash"
	"io"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/internal/blobdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// OpenGrowing reads the content of an object that grows, or grew: length bytes from offset (a negative length reads to what is
// durable). While the object grows, or is committed and not yet made an ordinary object, the bytes come from its parts, up to what
// was durable when the read began; once the ordinary object is committed they come from it (Open). The answer says what the object
// was when the read began. A sealed part is opened chunk by chunk: a read touches the chunks of the parts it covers, each
// authenticated under the key of its part, bound to its object and its place.
//
// It is read through the same door and wall as any object of the Organization. An object that was abandoned is ErrNotFound; one
// that was quarantined is ErrQuarantined, as an ordinary object is.
func (s *Service) OpenGrowing(ctx context.Context, scope tenancy.Scope, id uuid.UUID, offset, length int64) (io.ReadCloser, Growing, error) {
	if offset < 0 {
		return nil, Growing{}, fmt.Errorf("%w: a negative offset", ErrInvalid)
	}
	var g blobdb.KernelBlobGrowing
	var facts growFacts
	growing := false
	err := s.tx(ctx, scope, true, func(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx) error {
		r, err := q.GetGrowing(ctx, blobdb.GetGrowingParams{OrgID: scope.Organization().ID(), ID: id})
		if tenancy.IsNoRows(err) {
			return nil
		}
		if err != nil {
			return err
		}
		g = r
		switch r.State {
		case GrowingAbandoned:
			return ErrNotFound
		case GrowingQuarantined:
			return quarantinedSince(r)
		case GrowingComposed:
			return nil
		}
		growing = true
		facts = growFacts{kind: r.KindName, store: r.Store, seal: r.SealMode}
		if r.SealMode == sealHosted {
			facts.family, err = s.familyOf(ctx, tx, scope, r)
		}
		return err
	})
	if err != nil {
		return nil, Growing{}, err
	}
	if !growing {
		return s.openComposed(ctx, scope, id, offset, length)
	}
	end := g.PlainSize
	if length >= 0 {
		end = min(end, offset+length)
	}
	return &segmentReader{ctx: ctx, s: s, scope: scope, id: id, f: facts, pos: offset, end: end}, growingOf(g), nil
}

// openComposed reads an object that is an ordinary object: one that was made from its parts, or one that never grew.
func (s *Service) openComposed(ctx context.Context, scope tenancy.Scope, id uuid.UUID, offset, length int64) (io.ReadCloser, Growing, error) {
	o, err := s.Get(ctx, scope, id)
	if err != nil {
		return nil, Growing{}, err
	}
	r, err := s.Open(ctx, scope, id, offset, length)
	if err != nil {
		return nil, Growing{}, err
	}
	return r, Growing{ID: id, Kind: o.Kind, State: GrowingComposed, Size: o.PlainSize, Final: true}, nil
}

// GrowingState says how far a growing object has come: what OpenGrowing would read from, without reading.
func (s *Service) GrowingState(ctx context.Context, scope tenancy.Scope, id uuid.UUID) (Growing, error) {
	var out Growing
	err := s.tx(ctx, scope, true, func(ctx context.Context, q *blobdb.Queries, _ tenancy.Tx) (err error) {
		out, err = s.stateIn(ctx, q, scope.Organization().ID(), id)
		return err
	})
	return out, err
}

// stateIn says how far an object has come in the transaction of q: a growing object by its row, and one that grew or never did, and is an
// ordinary object now, by its own. An object that was abandoned, or is not the Organization's, is ErrNotFound; one that was quarantined
// is ErrQuarantined.
func (s *Service) stateIn(ctx context.Context, q *blobdb.Queries, org, id uuid.UUID) (Growing, error) {
	r, err := q.GetGrowing(ctx, blobdb.GetGrowingParams{OrgID: org, ID: id})
	switch {
	case err != nil && !tenancy.IsNoRows(err):
		return Growing{}, err
	case err == nil && r.State == GrowingAbandoned:
		return Growing{}, ErrNotFound
	case err == nil && r.State == GrowingQuarantined:
		return Growing{}, quarantinedSince(r)
	case err == nil && r.State != GrowingComposed:
		return growingOf(r), nil
	}
	o, err := s.readable(ctx, q, org, id)
	if err != nil {
		return Growing{}, err
	}
	return Growing{ID: id, Kind: o.KindName, State: GrowingComposed, Size: o.PlainSize, Final: true, ExpiresAt: o.ExpiresAt}, nil
}

// Wait waits until a growing object holds more than after bytes, or grows no more (it was committed, made an ordinary object or
// abandoned), or ctx ends, and says where it is. It does not poll the database in a loop: it waits for the signal an append sends
// through GrowConfig.Waker, and reads the row again only when that comes, or every GrowConfig.FollowRecheck when it does not (the
// bound for a follower on a server the signal does not reach).
func (s *Service) Wait(ctx context.Context, scope tenancy.Scope, id uuid.UUID, after int64) (Growing, error) {
	org := scope.Organization().ID()
	for {
		signal, stop := s.cfg.Grow.Waker.Subscribe(org, id)
		g, err := s.GrowingState(ctx, scope, id)
		if err != nil || g.Size > after || g.Final {
			stop()
			return g, err
		}
		beat := s.cfg.Grow.Pacer.Beat(s.cfg.Grow.FollowRecheck)
		select {
		case <-signal:
		case <-beat.Ticks():
		case <-ctx.Done():
			beat.Stop()
			stop()
			return g, ctx.Err()
		}
		beat.Stop()
		stop()
	}
}

// Waker carries the news of an append to whoever waits for it. Wake is called after the append's transaction committed; a channel
// Subscribe gave is closed by the next Wake of its object, or never. The stop function lets go of the subscription.
type Waker interface {
	Wake(org, id uuid.UUID)
	Subscribe(org, id uuid.UUID) (signal <-chan struct{}, stop func())
}

// LocalWaker is a Waker of one process: the followers on this server learn of the appends made on it.
type LocalWaker struct {
	mu   sync.Mutex
	subs map[growKey]map[*chan struct{}]struct{}
}

// NewLocalWaker makes a waker of this process.
func NewLocalWaker() *LocalWaker { return &LocalWaker{subs: map[growKey]map[*chan struct{}]struct{}{}} }

// Wake closes the channels of the followers of the object.
func (w *LocalWaker) Wake(org, id uuid.UUID) {
	w.mu.Lock()
	defer w.mu.Unlock()
	k := growKey{org, id}
	for ch := range w.subs[k] {
		close(*ch)
	}
	delete(w.subs, k)
}

// Subscribe gives a channel the next Wake of the object closes.
func (w *LocalWaker) Subscribe(org, id uuid.UUID) (<-chan struct{}, func()) {
	ch := make(chan struct{})
	w.mu.Lock()
	defer w.mu.Unlock()
	k := growKey{org, id}
	if w.subs[k] == nil {
		w.subs[k] = map[*chan struct{}]struct{}{}
	}
	w.subs[k][&ch] = struct{}{}
	return ch, func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		delete(w.subs[k], &ch)
		if len(w.subs[k]) == 0 {
			delete(w.subs, k)
		}
	}
}

// segmentReader gives the content of a growing object from pos to end, a part at a time: it reads the index a page of parts at a
// time, opens at each part only the range it needs, and fails with ErrIntegrity where a part is missing or does not authenticate.
// whole says each part is read whole and its stored digest checked too (what the making of the ordinary object reads).
type segmentReader struct {
	ctx      context.Context
	s        *Service
	scope    tenancy.Scope
	id       uuid.UUID
	f        growFacts
	pos, end int64
	whole    bool
	page     []blobdb.SegmentsFromRow
	cur      io.ReadCloser
	err      error
}

func (r *segmentReader) Read(p []byte) (int, error) {
	for r.err == nil {
		if r.cur == nil {
			if r.pos >= r.end {
				return 0, io.EOF
			}
			r.err = r.next()
			continue
		}
		n, err := r.cur.Read(p)
		r.pos += int64(n)
		if errors.Is(err, io.EOF) {
			err = r.cur.Close()
			r.cur, r.page = nil, r.page[1:]
		}
		if err != nil {
			r.err = err
		}
		if n > 0 {
			return n, nil
		}
	}
	return 0, r.err
}

// next opens the part that holds pos.
func (r *segmentReader) next() error {
	if len(r.page) == 0 {
		err := r.s.tx(r.ctx, r.scope, true, func(ctx context.Context, q *blobdb.Queries, _ tenancy.Tx) error {
			var qerr error
			r.page, qerr = q.SegmentsFrom(ctx, blobdb.SegmentsFromParams{OrgID: r.scope.Organization().ID(), ObjectID: r.id, FromOffset: r.pos,
				UntilOffset: r.end, Batch: r.s.cfg.Grow.ReadPage})
			return qerr
		})
		if err != nil {
			return err
		}
	}
	if len(r.page) == 0 || r.page[0].PlainOffset > r.pos || r.page[0].PlainOffset+r.page[0].PlainSize <= r.pos {
		return fmt.Errorf("%w: no part of the object holds byte %d", ErrIntegrity, r.pos)
	}
	seg := r.page[0]
	from, until := r.pos-seg.PlainOffset, min(seg.PlainSize, r.end-seg.PlainOffset)
	var err error
	r.cur, err = r.s.openSegment(r.ctx, r.scope, r.f, r.id, seg, from, until, r.whole)
	return err
}

func (r *segmentReader) Close() error {
	if r.cur != nil {
		return r.cur.Close()
	}
	return nil
}

// openSegment opens the content of one part from from to until (counted inside the part). Read whole, the stored bytes are also
// checked against the part's stored digest and, when sealed, its header against its key.
func (s *Service) openSegment(ctx context.Context, scope tenancy.Scope, f growFacts, id uuid.UUID, seg blobdb.SegmentsFromRow, from, until int64, whole bool) (io.ReadCloser, error) {
	spec, ok := s.cfg.Stores.get(f.store)
	if !ok {
		return nil, fmt.Errorf("%w: the store %q is not registered", ErrForbiddenStore, f.store)
	}
	key := storeKey(scope.Organization().ID(), f.kind, seg.ID)
	whole = whole && from == 0 && until == seg.PlainSize
	if f.seal != sealHosted {
		if whole {
			raw, err := s.openAtStore(ctx, spec, key, 0, -1)
			if err != nil {
				return nil, err
			}
			return &checkedReader{src: raw, want: seg.Checksum, size: seg.Size, sum: sha256.New()}, nil
		}
		return s.openAtStore(ctx, spec, key, from, until-from)
	}
	sl, err := newSegmentSealer(f.family, Binding{Org: scope.Organization().ID(), Object: id, Kind: f.kind}, seg.ID, seg.PlainOffset, seg.PlainSize)
	if err != nil {
		return nil, err
	}
	if whole {
		return s.openSegmentWhole(ctx, spec, key, seg, sl)
	}
	first, last := from/ChunkSize, (until-1)/ChunkSize
	src, err := s.openAtStore(ctx, spec, key, HeaderSize+first*(ChunkSize+TagSize), (last-first+1)*(ChunkSize+TagSize))
	if err != nil {
		return nil, err
	}
	return &openReader{src: src, s: sl, next: first, skip: from - first*ChunkSize, remain: until - from}, nil
}

// openSegmentWhole reads a sealed part whole: its stored digest, its header and every chunk are checked.
func (s *Service) openSegmentWhole(ctx context.Context, spec StoreSpec, key string, seg blobdb.SegmentsFromRow, sl *sealer) (io.ReadCloser, error) {
	raw, err := s.openAtStore(ctx, spec, key, 0, -1)
	if err != nil {
		return nil, err
	}
	checked := &checkedReader{src: raw, want: seg.Checksum, size: seg.Size, sum: sha256.New()}
	var hdr [HeaderSize]byte
	if _, err = io.ReadFull(checked, hdr[:]); err != nil {
		return nil, errCloseWith(checked, fmt.Errorf("%w: reading the header of a part: %w", ErrIntegrity, err))
	}
	if err = sl.checkHeader(hdr[:]); err != nil {
		return nil, errCloseWith(checked, err)
	}
	return &openReader{src: checked, s: sl, remain: -1, whole: true, wantPlain: seg.PlainSize}, nil
}

// checkedReader hashes the stored bytes of a part as they pass and compares the digest and the size with the part's row at the end.
type checkedReader struct {
	src  io.ReadCloser
	want []byte
	size int64
	sum  hash.Hash
	read int64
}

func (c *checkedReader) Read(p []byte) (int, error) {
	n, err := c.src.Read(p)
	c.sum.Write(p[:n])
	c.read += int64(n)
	if errors.Is(err, io.EOF) && (c.read != c.size || !bytes.Equal(c.sum.Sum(nil), c.want)) {
		return n, fmt.Errorf("%w: a part does not hold the bytes it was stored with", ErrIntegrity)
	}
	return n, err
}

func (c *checkedReader) Close() error { return c.src.Close() }

// quarantinedSince is the error of a read of a quarantined growing object.
func quarantinedSince(g blobdb.KernelBlobGrowing) error {
	return fmt.Errorf("%w: since %s", ErrQuarantined, g.QuarantinedAt.UTC().Format(time.RFC3339))
}
