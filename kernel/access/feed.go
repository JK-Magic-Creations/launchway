package access

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/accessdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/directory"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// How the servers learn that a session ended. Each server keeps the sessions it has checked in memory and reads the feed once a
// second. A session that ends writes a row of the feed in the same transaction, and every server drops the session (or every
// session of the operator) when it reads the row.
//
// The bounds:
//   - Trusted: the memory is used only while the last good read of the feed started less than two seconds ago. A read that starts
//     after a session ended sees its row, so no server answers from memory for a session ended more than two seconds before.
//   - Read through: when the memory is not trusted, every request reads its session from the database, through at most
//     fallbackPlaces reads at once; a request that waits longer than the wait for a place is answered 503 with Retry-After: 1.
//   - Stale: when the last good read is older than five seconds, the memory is emptied as well.
//   - Gap: a read reads from six seconds before the start of the last read (a writing transaction lasts at most five, and
//     txn_at is when it started), so no row is missed; a read that finds feedPage rows or more empties the memory.
const (
	pollEvery      = time.Second
	trustedFor     = 2 * time.Second
	staleAfter     = 5 * time.Second
	feedOverlap    = directory.MaxDuration + time.Second
	feedPage       = 1000
	fallbackPlaces = 16
	sweepEvery     = 60
)

// cached is a session as a server keeps it.
type cached struct {
	operator   uuid.UUID
	verifier   []byte
	authAt     time.Time
	expiresAt  time.Time
	lastSeen   time.Time
	lastStored time.Time
	readAt     time.Time
}

// cache holds the sessions one server has checked, and what the feed has told it.
type cache struct {
	mu       sync.Mutex
	clock    clock.Clock
	sessions map[uuid.UUID]*cached
	// ended are sessions the feed said ended, and endedOps the operators whose every session ended, with when the feed's row
	// was written; a session read from the database before then is not kept.
	ended    map[uuid.UUID]time.Time
	endedOps map[uuid.UUID]time.Time
	// cursor is the database's time at the start of the last good read of the feed; goodAt the server's time just before it.
	cursor time.Time
	goodAt time.Time
	// epoch counts the times the memory was emptied: a read of the database that started before one is not kept.
	epoch uint64
}

func newCache(clk clock.Clock) *cache {
	return &cache{clock: clk, sessions: map[uuid.UUID]*cached{}, ended: map[uuid.UUID]time.Time{}, endedOps: map[uuid.UUID]time.Time{}}
}

// trustedLocked says whether the memory may answer: the last good read of the feed started less than trustedFor ago.
func (c *cache) trustedLocked(now time.Time) bool {
	return !c.goodAt.IsZero() && !now.Before(c.goodAt) && now.Sub(c.goodAt) < trustedFor
}

// get returns a session the memory holds, while it is trusted.
func (c *cache) get(id uuid.UUID) (cached, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.sessions[id]
	if !ok || !c.trustedLocked(c.clock.Now()) {
		return cached{}, false
	}
	return *e, true
}

// begin returns the epoch a read of the database starts in.
func (c *cache) begin() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.epoch
}

// put keeps a session read from the database at readAt (the database's time at the start of its read), unless the memory was
// emptied since the read began or the feed has a row that may be about it written after the read could have missed it.
func (c *cache) put(id uuid.UUID, e cached, epoch uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if epoch != c.epoch {
		return
	}
	if _, gone := c.ended[id]; gone {
		return
	}
	if at, gone := c.endedOps[e.operator]; gone && !at.Before(e.readAt.Add(-feedOverlap)) {
		return
	}
	c.sessions[id] = &e
}

// seen notes a request of the session now, and says whether the database should be told (at most once every seenEvery).
func (c *cache) seen(id uuid.UUID, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.sessions[id]
	if !ok {
		return false
	}
	if now.After(e.lastSeen) {
		e.lastSeen = now
	}
	if now.Sub(e.lastStored) < seenEvery {
		return false
	}
	e.lastStored = now
	return true
}

func (c *cache) dropSession(id uuid.UUID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.sessions, id)
	c.ended[id] = c.clock.Now()
}

// dropSessionQuiet forgets a session without saying it ended: it is read again.
func (c *cache) dropSessionQuiet(id uuid.UUID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.sessions, id)
}

func (c *cache) dropOperator(operator uuid.UUID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.dropOperatorLocked(operator, c.clock.Now())
}

func (c *cache) dropOperatorLocked(operator uuid.UUID, at time.Time) {
	for id, e := range c.sessions {
		if e.operator == operator {
			delete(c.sessions, id)
		}
	}
	if prev, ok := c.endedOps[operator]; !ok || at.After(prev) {
		c.endedOps[operator] = at
	}
}

// emptyLocked forgets every session.
func (c *cache) emptyLocked() {
	c.sessions = map[uuid.UUID]*cached{}
	c.epoch++
}

// apply takes in a good read of the feed: the rows, the database's time at the start of the read, and the server's time just
// before it. A full page empties the memory: the rows that did not fit are not known.
func (c *cache) apply(rows []accessdb.KernelAccessFeed, dbNow, startedAt time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, r := range rows {
		switch {
		case r.Kind == feedSession && r.SessionID != nil:
			delete(c.sessions, *r.SessionID)
			c.ended[*r.SessionID] = r.TxnAt
		case r.Kind == feedOperator && r.OperatorID != nil:
			c.dropOperatorLocked(*r.OperatorID, r.TxnAt)
		}
	}
	if len(rows) >= feedPage {
		c.emptyLocked()
	}
	// What the feed said is kept as long as a session lives, so a read of the database cannot bring an ended session back.
	for id, at := range c.ended {
		if dbNow.Sub(at) > SessionLife+feedOverlap {
			delete(c.ended, id)
		}
	}
	for id, at := range c.endedOps {
		if dbNow.Sub(at) > SessionLife+feedOverlap {
			delete(c.endedOps, id)
		}
	}
	c.cursor, c.goodAt = dbNow, startedAt
}

// failed notes a read of the feed that failed; past staleAfter the memory is emptied.
func (c *cache) failed() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.goodAt.IsZero() || c.clock.Now().Sub(c.goodAt) > staleAfter {
		c.emptyLocked()
	}
}

// since is where the next read of the feed starts; a server that has never read starts an hour back, the rows the feed keeps.
func (c *cache) since() (time.Time, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cursor.Add(-feedOverlap), !c.cursor.IsZero()
}

// Poll reads the feed once. Run calls it every second; tests call it with fake clocks.
func (s *Service) Poll(ctx context.Context) error {
	startedAt := s.clock.Now()
	since, ok := s.cache.since()
	var rows []accessdb.KernelAccessFeed
	var dbNow time.Time
	err := s.door.Read(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		q := accessdb.New(tx)
		var err error
		if dbNow, err = q.FeedNow(ctx); err != nil {
			return err
		}
		if !ok {
			since = dbNow.Add(-time.Hour)
		}
		rows, err = q.ReadFeed(ctx, accessdb.ReadFeedParams{Since: since, RowLimit: feedPage})
		return err
	})
	if err != nil {
		s.cache.failed()
		return err
	}
	s.cache.apply(rows, dbNow, startedAt)
	return nil
}

// Run reads the feed every second, and once a minute writes the count of refused ceremonies and sweeps what has expired, until
// ctx ends. Every server runs it.
func (s *Service) Run(ctx context.Context) error {
	beats := 0
	return wait.EveryOn(ctx, s.pacer, pollEvery, func(ctx context.Context) {
		err := s.Poll(ctx)
		if err != nil {
			s.log.WarnContext(ctx, "access: the feed of ended sessions could not be read", "error", err)
		}
		if s.polled != nil {
			s.polled(err)
		}
		if beats++; beats%sweepEvery == 0 {
			s.flushRefusals(ctx)
			if err := s.Sweep(ctx); err != nil {
				s.log.WarnContext(ctx, "access: the sweep failed", "error", err)
			}
		}
	})
}

// Sweep removes the rows of the feed older than an hour, the ceremonies an hour after they expired, the codes a day after they
// were made, and the sessions a day after they ended.
func (s *Service) Sweep(ctx context.Context) error {
	return s.door.Touch(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		q := accessdb.New(tx)
		for _, f := range []func(context.Context) (int64, error){q.SweepFeed, q.SweepCeremonies, q.SweepCodes, q.SweepSessions} {
			if _, err := f(ctx); err != nil {
				return err
			}
		}
		return nil
	})
}

// fallback caps the reads of sessions from the database.
type fallback struct {
	places chan struct{}
	wait   time.Duration
}

func newFallback(n int, patience time.Duration) *fallback {
	return &fallback{places: make(chan struct{}, n), wait: patience}
}

// take waits for a place up to the wait, and returns the release; false when there was none.
func (f *fallback) take(ctx context.Context) (func(), bool) {
	select {
	case f.places <- struct{}{}:
		return func() { <-f.places }, true
	default:
	}
	ctx, cancel := context.WithTimeout(ctx, f.wait)
	defer cancel()
	select {
	case f.places <- struct{}{}:
		return func() { <-f.places }, true
	case <-ctx.Done():
		return nil, false
	}
}
