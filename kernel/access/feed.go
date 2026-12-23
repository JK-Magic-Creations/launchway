package access

import (
	"context"
	"errors"
	"math"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/accessdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/directory"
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
	// operator is the holder of the session: the operator's id, or the person's when person is set; a person's session is bound to
	// the Organization org, as the member member.
	operator uuid.UUID
	person   bool
	org      uuid.UUID
	member   uuid.UUID
	// provider is the connection whose word the person's last proof was, the zero id for a passkey.
	provider   uuid.UUID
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
	// tokens are the API tokens this server has read, and endedTokens the tokens the feed said ended: a token read in a snapshot
	// that may not have seen the row is not kept.
	tokens      map[uuid.UUID]*tokenEntry
	endedTokens map[uuid.UUID]mark
	// localEnded are the tokens this server is revoking in a transaction that has not ended: refused at once here, until the time
	// given. If the transaction rolls back the mark runs out and the token is read again; if it commits the feed has said so by then.
	localEnded map[uuid.UUID]time.Time
	// ended are sessions the feed said ended, and endedOps the operators whose every session ended; a session read in a snapshot
	// that may not have seen the row is not kept.
	ended    map[uuid.UUID]mark
	endedOps map[uuid.UUID]mark
	// endedOrgs are the Organizations the people's feed said changed: their sessions and rights read before are not kept.
	endedOrgs map[uuid.UUID]mark
	// rights are the members' rights this server has read, within a budget of bytes.
	rights *rights
	// applied are the rows read since the cursor, which a read at or above the cursor finds again.
	applied map[uuid.UUID]int64
	// cursor is the xmin of the last good read's snapshot (read is false before the first); goodAt the server's time just
	// before that read.
	cursor int64
	read   bool
	goodAt time.Time
	// off says the memory never answers (Config.MemoryOff).
	off bool
	// epoch counts the times the memory was emptied: a read of the database that started before one is not kept.
	epoch uint64
}

func newCache(clk clock.Clock) *cache {
	return &cache{
		clock: clk, sessions: map[uuid.UUID]*cached{}, tokens: map[uuid.UUID]*tokenEntry{}, endedTokens: map[uuid.UUID]mark{}, localEnded: map[uuid.UUID]time.Time{}, ended: map[uuid.UUID]mark{}, endedOps: map[uuid.UUID]mark{}, endedOrgs: map[uuid.UUID]mark{},
		applied: map[uuid.UUID]int64{}, rights: newRights(RightsBudget),
	}
}

// trustedLocked says whether the memory may answer: the last good read of the feed started less than trustedFor ago.
func (c *cache) trustedLocked(now time.Time) bool {
	return !c.off && !c.goodAt.IsZero() && !now.Before(c.goodAt) && now.Sub(c.goodAt) < trustedFor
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
	if m, gone := c.endedOrgs[e.org]; e.person && gone && m.txid >= e.readXmin {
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
	c.tokens = map[uuid.UUID]*tokenEntry{}
	c.rights.empty()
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
func (c *cache) apply(rows []feedRow, xmin int64, dbNow, startedAt time.Time, overflow bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.read || overflow {
		c.emptyLocked()
	}
	for _, r := range rows {
		if _, done := c.applied[r.id]; !done {
			c.applied[r.id] = r.txid
			c.applyRowLocked(r, mark{txid: r.txid, at: dbNow})
		}
	}
	c.forgetLocked(xmin, dbNow)
	c.cursor, c.read, c.goodAt = xmin, true, startedAt
}

// feedRow is a row of either feed: the operators' (kernel.access_feed), the people's (kernel.person_feed) or the tokens' (kernel.token_feed).
type feedRow struct {
	id                                  uuid.UUID
	txid                                int64
	kind                                string
	session, holder, org, member, token *uuid.UUID
}

// applyRowLocked drops what one feed row ends or changes, and remembers it.
func (c *cache) applyRowLocked(r feedRow, at mark) {
	switch {
	case r.kind == feedSession && r.session != nil:
		delete(c.sessions, *r.session)
		c.ended[*r.session] = at
	case (r.kind == feedOperator || r.kind == feedPerson) && r.holder != nil:
		c.dropOperatorLocked(*r.holder, at)
	case r.kind == feedOrganization && r.org != nil:
		c.dropOrgLocked(*r.org, at)
	case r.kind == feedMember && r.org != nil && r.member != nil:
		c.rights.dropMember(memberKey{org: *r.org, member: *r.member})
	case r.kind == feedTokenEnded || r.kind == feedHolderChanged:
		c.applyTokenRowLocked(r, at)
	}
}

// dropOperatorLocked drops the sessions of an operator or a person the feed said changed, and remembers it.
func (c *cache) dropOperatorLocked(holder uuid.UUID, at mark) {
	for id, e := range c.sessions {
		if e.operator == holder {
			delete(c.sessions, id)
		}
	}
	if prev, ok := c.endedOps[holder]; !ok || at.txid > prev.txid {
		c.endedOps[holder] = at
	}
}

// dropOrgLocked drops what the memory holds of an Organization the people's feed said changed: its members' sessions and rights.
func (c *cache) dropOrgLocked(org uuid.UUID, at mark) {
	for id, e := range c.tokens {
		if e.org == org {
			delete(c.tokens, id)
		}
	}
	for id, e := range c.sessions {
		if e.person && e.org == org {
			delete(c.sessions, id)
		}
	}
	if prev, ok := c.endedOrgs[org]; !ok || at.txid > prev.txid {
		c.endedOrgs[org] = at
	}
	c.rights.dropOrg(org)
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
	for id, m := range c.endedOrgs {
		if dbNow.Sub(m.at) > SessionLife {
			delete(c.endedOrgs, id)
		}
	}
	// A token's mark is kept for tokenMarkFor, not SessionLife: a read that began before the feed row was applied can only land
	// within the longest a request lives, and a token read after that sees the row.
	for id, m := range c.endedTokens {
		if dbNow.Sub(m.at) > tokenMarkFor {
			delete(c.endedTokens, id)
		}
	}
	now := c.clock.Now()
	for id, until := range c.localEnded {
		if !now.Before(until) {
			delete(c.localEnded, id)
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
		rows     []feedRow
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
		ops, full, err := readOperatorFeed(ctx, q, afterTxid)
		if err != nil {
			return err
		}
		people, fullPeople, err := readPersonFeed(ctx, q, afterTxid)
		if err != nil {
			return err
		}
		tokens, fullTokens, err := readTokenFeed(ctx, q, afterTxid)
		if err != nil {
			return err
		}
		rows, overflow = append(append(ops, people...), tokens...), full || fullPeople || fullTokens
		return nil
	})
	if err != nil {
		s.cache.failed()
		return err
	}
	s.cache.apply(rows, horizon.Xmin, horizon.Now, startedAt, overflow)
	return nil
}

// readOperatorFeed reads the operators' feed from the key on, at most feedPages pages; full says rows were left.
func readOperatorFeed(ctx context.Context, q *accessdb.Queries, afterTxid int64) ([]feedRow, bool, error) {
	var out []feedRow
	after := accessdb.ReadFeedParams{AfterTxid: afterTxid, AfterID: lastID(), RowLimit: feedPage}
	for range feedPages {
		page, err := q.ReadFeed(ctx, after)
		if err != nil {
			return nil, false, err
		}
		for _, r := range page {
			out = append(out, feedRow{id: r.ID, txid: r.Txid, kind: r.Kind, session: r.SessionID, holder: r.OperatorID})
		}
		if len(page) < feedPage {
			return out, false, nil
		}
		last := page[len(page)-1]
		after.AfterTxid, after.AfterID = last.Txid, last.ID
	}
	return out, true, nil
}

// readPersonFeed reads the people's feed from the key on, at most feedPages pages; full says rows were left.
func readPersonFeed(ctx context.Context, q *accessdb.Queries, afterTxid int64) ([]feedRow, bool, error) {
	var out []feedRow
	after := accessdb.ReadPersonFeedParams{AfterTxid: afterTxid, AfterID: lastID(), RowLimit: feedPage}
	for range feedPages {
		page, err := q.ReadPersonFeed(ctx, after)
		if err != nil {
			return nil, false, err
		}
		for _, r := range page {
			out = append(out, feedRow{id: r.ID, txid: r.Txid, kind: r.Kind, session: r.SessionID, holder: r.PersonID, org: r.OrganizationID, member: r.MemberID})
		}
		if len(page) < feedPage {
			return out, false, nil
		}
		last := page[len(page)-1]
		after.AfterTxid, after.AfterID = last.Txid, last.ID
	}
	return out, true, nil
}

// lastID is the greatest id: a read after (txid, lastID) starts with the next transaction.
func lastID() uuid.UUID { return uuid.Max }

// Run reads the feed every second and, in a loop of its own, keeps house (keepHouse), until ctx ends. The two are apart because what
// a server remembers is trusted only while the feed is read: the housekeeping grows with the installation and must never hold up
// the next read. Run returns when both have ended, and either one ending ends the other. Every server runs it.
func (s *Service) Run(ctx context.Context) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	house := spawn.Go(ctx, "access-housekeeping", func(ctx context.Context) error {
		defer stop() // also when it panics: a server that does not keep house does not go on as if it did
		return s.keepHouse(ctx)
	})
	err := wait.EveryOn(ctx, s.pacer, pollEvery, func(ctx context.Context) {
		err := s.Poll(ctx)
		if err != nil {
			s.log.WarnContext(ctx, "access: the feed of ended sessions could not be read", "error", err)
		}
		if s.polled != nil {
			s.polled(err)
		}
	})
	stop()
	last, done := tenancy.Cleanup(ctx)
	defer done()
	if herr := house.Wait(last); !errors.Is(herr, context.Canceled) {
		return herr
	}
	return err
}

// keepHouse delivers the notices queued for the ledgers of Organizations every second, and once a minute writes the use of tokens
// and the count of refused ceremonies and sweeps what has expired, until ctx ends.
func (s *Service) keepHouse(ctx context.Context) error {
	beats := 0
	return wait.EveryOn(ctx, s.pacer, pollEvery, func(ctx context.Context) {
		if err := s.DeliverNotices(ctx); err != nil {
			s.log.WarnContext(ctx, "access: notices for the ledgers of Organizations could not be delivered", "error", err)
		}
		if beats++; beats%tokenUseEvery == 0 || s.uses.isFull() {
			if err := s.FlushTokenUse(ctx); err != nil {
				s.log.WarnContext(ctx, "access: the use of API tokens could not be written", "error", err)
			}
		}
		if beats%sweepEvery == 0 {
			s.flushRefusals(ctx)
			s.watchNotices(ctx)
			if err := s.Sweep(ctx); err != nil {
				s.log.WarnContext(ctx, "access: the sweep failed", "error", err)
			}
		}
		if s.kept != nil {
			s.kept()
		}
	})
}

// watchNotices reads the state of the notices not yet delivered, tells the Backlog hook, and warns when one is parked or late.
func (s *Service) watchNotices(ctx context.Context) {
	b, err := s.Notices(ctx)
	if err != nil {
		s.log.WarnContext(ctx, "access: the notices not yet delivered could not be counted", "error", err)
		return
	}
	if s.backlog != nil {
		s.backlog(b)
	}
	if b.Late || b.Parked > 0 {
		s.log.WarnContext(ctx, "access: notices for the ledgers of Organizations are late or parked",
			"waiting", b.Waiting, "oldest", b.Oldest, "parked", b.Parked)
	}
}

// UnattachedFor is how long a person who is a member of no Organization is kept: their passkeys, sessions and recovery codes,
// and the person, are removed this long after their last membership went, unless a membership arrives first. A day lets a
// membership be made again, by a new invitation, without the person registering anew; erasing a person at once, as its own
// operation, is not built yet.
const UnattachedFor = 24 * time.Hour

// peopleBatch is how many people one sweep removes at most.
const peopleBatch = 100

// errNobody ends a removal of people that found nobody: nothing changed, so nothing is recorded.
var errNobody = errors.New("access: nobody to remove")

// Sweep removes the rows of the feed older than an hour, the ceremonies that expired, the codes a day after they
// were made, the join codes of role servers a day after they expired, the sessions a day after they ended, and the people a member of no Organization for UnattachedFor.
func (s *Service) Sweep(ctx context.Context) error {
	return errors.Join(s.sweepRows(ctx), s.SweepRoleCodes(ctx), s.RemoveUnattached(ctx))
}

// RemoveUnattached removes, with their passkeys, sessions and codes, at most peopleBatch people who have been a member of no
// Organization for UnattachedFor, recorded in the installation's trail in the transaction that removes them.
func (s *Service) RemoveUnattached(ctx context.Context) error {
	err := s.door.Write(ctx, func(ctx context.Context, tx tenancy.Tx) ([]directory.Entry, error) {
		q := accessdb.New(tx)
		ids, err := q.ListUnattachedPeople(ctx, accessdb.ListUnattachedPeopleParams{Before: s.clock.Now().Add(-UnattachedFor), RowLimit: peopleBatch})
		if err != nil {
			return nil, err
		}
		if len(ids) == 0 {
			return nil, errNobody
		}
		for _, id := range ids {
			if err = removePerson(ctx, q, id); err != nil {
				return nil, err
			}
		}
		return []directory.Entry{{Kind: KindPeopleRemoved, Facts: map[string]any{"people": int64(len(ids)), "after": UnattachedFor.String()}}}, nil
	})
	if errors.Is(err, errNobody) {
		return nil
	}
	return err
}

func removePerson(ctx context.Context, q *accessdb.Queries, id uuid.UUID) error {
	if _, err := q.DeletePersonKeys(ctx, id); err != nil {
		return err
	}
	if _, err := q.DeletePersonSessions(ctx, id); err != nil {
		return err
	}
	if _, err := q.DeletePersonCodes(ctx, id); err != nil {
		return err
	}
	_, err := q.DeletePerson(ctx, id)
	return err
}

func (s *Service) sweepRows(ctx context.Context) error {
	return s.door.Touch(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		q := accessdb.New(tx)
		for _, f := range []func(context.Context) (int64, error){
			q.SweepFeed, q.SweepCeremonies, q.SweepCodes, q.SweepSessions, q.SweepPersonFeed, q.SweepAuthFeed, q.SweepPersonCeremonies, q.SweepPersonCodes, q.SweepPersonSessions,
		} {
			if _, err := f(ctx); err != nil {
				return err
			}
		}
		return nil
	})
}

// knownKept is how many ids of a fallback's generation are remembered before the older ones are let go.
const knownKept = 1 << 14

// fallback caps the reads of one kind of credential from the database. A junk credential costs a read before it is known to be
// junk, so half the places are kept for the ids that were lately read and found good: a flood of junk fills the other half and
// no more.
type fallback struct {
	open, kept chan struct{}
	wait       time.Duration

	mu          sync.Mutex
	known, last map[uuid.UUID]struct{}
}

func newFallback(n int, patience time.Duration) *fallback {
	kept := n / 2
	return &fallback{open: make(chan struct{}, n-kept), kept: make(chan struct{}, kept), wait: patience, known: map[uuid.UUID]struct{}{}, last: map[uuid.UUID]struct{}{}}
}

// good remembers that the id named something real.
func (f *fallback) good(id uuid.UUID) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.known) >= knownKept {
		f.last, f.known = f.known, map[uuid.UUID]struct{}{}
	}
	f.known[id] = struct{}{}
}

func (f *fallback) isKnown(id uuid.UUID) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, now := f.known[id]
	_, before := f.last[id]
	return now || before
}

// take waits for a place to read what id names, up to the wait, and returns the release; false when there was none.
func (f *fallback) take(ctx context.Context, id uuid.UUID) (func(), bool) {
	return f.place(ctx, f.isKnown(id))
}

// takeKnown is take for a read on behalf of a caller whose credential was accepted already.
func (f *fallback) takeKnown(ctx context.Context) (func(), bool) { return f.place(ctx, true) }

func (f *fallback) place(ctx context.Context, known bool) (func(), bool) {
	kept := f.kept
	if !known {
		kept = nil // a nil channel is never ready
	}
	select {
	case f.open <- struct{}{}:
		return func() { <-f.open }, true
	case kept <- struct{}{}:
		return func() { <-f.kept }, true
	default:
	}
	ctx, cancel := context.WithTimeout(ctx, f.wait)
	defer cancel()
	select {
	case f.open <- struct{}{}:
		return func() { <-f.open }, true
	case kept <- struct{}{}:
		return func() { <-f.kept }, true
	case <-ctx.Done():
		return nil, false
	}
}
