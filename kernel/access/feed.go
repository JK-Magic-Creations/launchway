package access

import (
	"context"
	"math"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/accessdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// How the servers learn that a session ended. Each server keeps the sessions it has checked in memory and reads the feed once a
// second. A session that ends writes a row of the feed in the same transaction, with that transaction's id, and every server
// drops the session (or every session of the operator) when it reads the row.
//
// The bounds:
//   - Complete: each read of the feed is one REPEATABLE READ snapshot. It reads every row whose transaction id is at or above the
//     xmin of the previous read's snapshot, and keeps its own snapshot's xmin for the next. A transaction the previous snapshot did
//     not see has an id at or above that xmin, however long it ran or late its commit became visible, so every row is read by the
//     first read whose snapshot sees it. No clock and no duration is assumed.
//   - Trusted: the memory is used only while the last good read of the feed started less than two seconds ago. A read that starts
//     after a session's end committed sees its row, so no server answers from memory for a session whose end committed more than
//     two seconds before.
//   - Read again: a session the memory holds is read again from the database once it was read maxAge ago, whatever the feed says.
//   - Read through: when the memory is not trusted, every request reads its session from the database, through at most
//     fallbackPlaces reads at once; a request that waits longer than the wait for a place is answered 503 with Retry-After: 1.
//   - Stale: when the last good read is older than five seconds, the memory is emptied as well.
//   - Full: a read that finds more than feedPages pages of rows empties the memory.
const (
	pollEvery      = time.Second
	trustedFor     = 2 * time.Second
	staleAfter     = 5 * time.Second
	maxAge         = 30 * time.Second
	feedPage       = 1000
	feedPages      = 10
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
	// readAt is the server's time when the session was read; readXmin the xmin of the snapshot it was read in.
	readAt   time.Time
	readXmin int64
}

// mark is what the feed said about a session or an operator: the id of the transaction that wrote the row, and the database's
// time when the server read it (to forget it once no session it could be about is alive).
type mark struct {
	txid int64
	at   time.Time
}

// cache holds the sessions one server has checked, and what the feed has told it.
type cache struct {
	mu       sync.Mutex
	clock    clock.Clock
	sessions map[uuid.UUID]*cached
	// ended are sessions the feed said ended, and endedOps the operators whose every session ended; a session read in a snapshot
	// that may not have seen the row is not kept.
	ended    map[uuid.UUID]mark
	endedOps map[uuid.UUID]mark
	// applied are the rows read since the cursor, which a read at or above the cursor finds again.
	applied map[uuid.UUID]int64
	// cursor is the xmin of the last good read's snapshot (read is false before the first); goodAt the server's time just
	// before that read.
	cursor int64
	read   bool
	goodAt time.Time
	// epoch counts the times the memory was emptied: a read of the database that started before one is not kept.
	epoch uint64
}

func newCache(clk clock.Clock) *cache {
	return &cache{clock: clk, sessions: map[uuid.UUID]*cached{}, ended: map[uuid.UUID]mark{}, endedOps: map[uuid.UUID]mark{}, applied: map[uuid.UUID]int64{}}
}

// trustedLocked says whether the memory may answer: the last good read of the feed started less than trustedFor ago.
func (c *cache) trustedLocked(now time.Time) bool {
	return !c.goodAt.IsZero() && !now.Before(c.goodAt) && now.Sub(c.goodAt) < trustedFor
}

// get returns a session the memory holds, while it is trusted and was read less than maxAge ago.
func (c *cache) get(id uuid.UUID) (cached, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.sessions[id]
	now := c.clock.Now()
	if !ok || !c.trustedLocked(now) || now.Before(e.readAt) || now.Sub(e.readAt) >= maxAge {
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

// put keeps a session read from the database, unless the memory was emptied since the read began, or the feed has a row about it
// (or about its operator) that the read's snapshot may not have seen.
func (c *cache) put(id uuid.UUID, e cached, epoch uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if epoch != c.epoch {
		return
	}
	if _, gone := c.ended[id]; gone {
		return
	}
	if m, gone := c.endedOps[e.operator]; gone && m.txid >= e.readXmin {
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

// dropSession forgets a session this server ended; it is never kept again.
func (c *cache) dropSession(id uuid.UUID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.sessions, id)
	c.ended[id] = mark{txid: math.MaxInt64, at: c.clock.Now()}
}

// dropOperator forgets every session of an operator whose sessions this server ended, and every read under way.
func (c *cache) dropOperator(operator uuid.UUID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for id, e := range c.sessions {
		if e.operator == operator {
			delete(c.sessions, id)
		}
	}
	c.epoch++
}

// dropSessionQuiet forgets a session without saying it ended: it is read again.
func (c *cache) dropSessionQuiet(id uuid.UUID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.sessions, id)
}

// emptyLocked forgets every session.
func (c *cache) emptyLocked() {
	c.sessions = map[uuid.UUID]*cached{}
	c.epoch++
}

// after is the key the next read of the feed starts after: just below the cursor, so the read finds every row at or above it.
func (c *cache) after() (int64, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cursor - 1, c.read
}

// apply takes in a good read of the feed: the rows, its snapshot's xmin and the database's time, the server's time just before
// it, and whether more rows were left than it read. The first read only sets the cursor and empties the memory: what was read
// from the database before it may predate a row below its xmin, which no read finds.
func (c *cache) apply(rows []accessdb.ReadFeedRow, xmin int64, dbNow, startedAt time.Time, overflow bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.read || overflow {
		c.emptyLocked()
	}
	for _, r := range rows {
		if _, done := c.applied[r.ID]; !done {
			c.applied[r.ID] = r.Txid
			c.applyRowLocked(r, mark{txid: r.Txid, at: dbNow})
		}
	}
	c.forgetLocked(xmin, dbNow)
	c.cursor, c.read, c.goodAt = xmin, true, startedAt
}

// applyRowLocked drops what one feed row ends and remembers it.
func (c *cache) applyRowLocked(r accessdb.ReadFeedRow, at mark) {
	switch {
	case r.Kind == feedSession && r.SessionID != nil:
		delete(c.sessions, *r.SessionID)
		c.ended[*r.SessionID] = at
	case r.Kind == feedOperator && r.OperatorID != nil:
		for id, e := range c.sessions {
			if e.operator == *r.OperatorID {
				delete(c.sessions, id)
			}
		}
		if prev, ok := c.endedOps[*r.OperatorID]; !ok || at.txid > prev.txid {
			c.endedOps[*r.OperatorID] = at
		}
	}
}

// forgetLocked forgets the rows no later read can return again, and what the feed said once no session it ended can still
// live: until then it is kept, so a read of the database cannot bring an ended session back.
func (c *cache) forgetLocked(xmin int64, dbNow time.Time) {
	for id, txid := range c.applied {
		if txid < xmin {
			delete(c.applied, id)
		}
	}
	for id, m := range c.ended {
		if dbNow.Sub(m.at) > SessionLife {
			delete(c.ended, id)
		}
	}
	for id, m := range c.endedOps {
		if dbNow.Sub(m.at) > SessionLife {
			delete(c.endedOps, id)
		}
	}
}

// failed notes a read of the feed that failed; past staleAfter the memory is emptied.
func (c *cache) failed() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.goodAt.IsZero() || c.clock.Now().Sub(c.goodAt) > staleAfter {
		c.emptyLocked()
	}
}

// Poll reads the feed once, in one snapshot. Run calls it every second; tests call it with fake clocks.
func (s *Service) Poll(ctx context.Context) error {
	startedAt := s.clock.Now()
	afterTxid, read := s.cache.after()
	var (
		rows     []accessdb.ReadFeedRow
		horizon  accessdb.FeedHorizonRow
		overflow bool
	)
	err := s.door.Read(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		q := accessdb.New(tx)
		var err error
		if horizon, err = q.FeedHorizon(ctx); err != nil {
			return err
		}
		if !read {
			return nil
		}
		after := accessdb.ReadFeedParams{AfterTxid: afterTxid, AfterID: lastID(), RowLimit: feedPage}
		for range feedPages {
			page, err := q.ReadFeed(ctx, after)
			if err != nil {
				return err
			}
			rows = append(rows, page...)
			if len(page) < feedPage {
				return nil
			}
			last := page[len(page)-1]
			after.AfterTxid, after.AfterID = last.Txid, last.ID
		}
		overflow = true
		return nil
	})
	if err != nil {
		s.cache.failed()
		return err
	}
	s.cache.apply(rows, horizon.Xmin, horizon.Now, startedAt, overflow)
	return nil
}

// lastID is the greatest id: a read after (txid, lastID) starts with the next transaction.
func lastID() uuid.UUID { return uuid.Max }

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
