package access

// The use of API tokens, kept as bookkeeping: each server notes in memory when a token was used, how many times in the hour and from
// which networks, and writes it down once a minute. A request that only proves a token is alive records nothing in the ledger, and
// no entry is written for each one (that would be an entry for every request): the row of the token's use is the kernel's own
// bookkeeping, the one write of the identity part into an Organization that records no entry besides the count of a wrong try of an
// invitation. When a token's hour has closed, one entry says how many requests it made and from how many networks, counts only.

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/actor"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/tokendb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

const (
	// maxUseBatch is the most tokens whose use one transaction writes.
	maxUseBatch = 1000
	// maxUsedTokens is the most tokens a server notes the use of between two writes. A server that is full writes at its next beat
	// instead of at the minute's end, and a token it does not yet note is noted once the write has made room.
	maxUsedTokens = 100000
	// maxUseNetworks is the most distinct networks a server counts for one token in one hour: past it the count stays and the
	// networks are not told apart.
	maxUseNetworks = 64
	// tokenUseEvery is how many beats of the loop (one a second) pass between two writes of the use of tokens.
	tokenUseEvery = 60
)

// hourUse is what was counted of a token's use in one hour.
type hourUse struct {
	start    time.Time
	requests int64
	networks map[string]struct{}
}

// tokenUse is what a server notes of a token: the open hour, an hour that closed and was not yet written, and what the database
// has not been told.
type tokenUse struct {
	org     uuid.UUID
	holder  uuid.UUID
	kind    entry.ActorKind
	open    hourUse
	closed  *hourUse
	pending int64
	lastAt  time.Time
	last    string
}

// tokenUses are the tokens' use a server has noted, guarded by its lock.
type tokenUses struct {
	mu   sync.Mutex
	byID map[uuid.UUID]*tokenUse
	full bool
	// batch is how many tokens one transaction writes.
	batch int
}

func newTokenUses() *tokenUses {
	return &tokenUses{byID: map[uuid.UUID]*tokenUse{}, batch: maxUseBatch}
}

// note counts one request made with the token from the network (empty when the request is not a new use: the check of a stream
// already open).
func (u *tokenUses) note(e tokenEntry, kind entry.ActorKind, network string, now time.Time) {
	if network == "" {
		return
	}
	hour := now.UTC().Truncate(time.Hour)
	u.mu.Lock()
	defer u.mu.Unlock()
	t, known := u.byID[e.id]
	if !known {
		if len(u.byID) >= maxUsedTokens {
			u.full = true
			return
		}
		t = &tokenUse{org: e.org, holder: e.holder.ID, kind: kind, open: hourUse{start: hour, networks: map[string]struct{}{}}}
		u.byID[e.id] = t
	}
	t.rollTo(hour)
	t.open.requests++
	if _, seen := t.open.networks[network]; !seen && len(t.open.networks) < maxUseNetworks {
		t.open.networks[network] = struct{}{}
	}
	t.pending++
	t.lastAt, t.last = now, network
}

// rollTo closes the open hour when the hour given is a later one, keeping it to be written if any request was counted in it.
func (t *tokenUse) rollTo(hour time.Time) {
	if !hour.After(t.open.start) {
		return
	}
	if t.open.requests > 0 {
		t.closed = t.closed.merged(t.open)
	}
	t.open = hourUse{start: hour, networks: map[string]struct{}{}}
}

// merged is the hour h counted with the hour closed before it that was not written (a write that failed): both are in the same
// entry, which carries the earlier start.
func (c *hourUse) merged(h hourUse) *hourUse {
	if c == nil {
		return &h
	}
	c.requests += h.requests
	for n := range h.networks {
		if len(c.networks) < maxUseNetworks {
			c.networks[n] = struct{}{}
		}
	}
	return c
}

// isFull says whether a token was not noted because the server holds as many as it may.
func (u *tokenUses) isFull() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.full
}

// usedToken is what one write of a token's use carries.
type usedToken struct {
	id      uuid.UUID
	kind    entry.ActorKind
	holder  uuid.UUID
	pending int64
	lastAt  time.Time
	last    string
	hour    time.Time
	closed  *hourUse
}

// take removes from the memory what is to be written for each Organization at the time given: every token with an unwritten count, and
// every hour that has closed. A token with nothing left to say is forgotten.
func (u *tokenUses) take(now time.Time) map[uuid.UUID][]usedToken {
	u.mu.Lock()
	defer u.mu.Unlock()
	out := map[uuid.UUID][]usedToken{}
	hour := now.UTC().Truncate(time.Hour)
	for id, t := range u.byID {
		t.rollTo(hour)
		if t.pending == 0 && t.closed == nil {
			if t.open.requests == 0 {
				delete(u.byID, id)
			}
			continue
		}
		out[t.org] = append(out[t.org], usedToken{id: id, kind: t.kind, holder: t.holder, pending: t.pending, lastAt: t.lastAt, last: t.last, hour: t.open.start, closed: t.closed})
		t.pending, t.closed = 0, nil
		if t.open.requests == 0 {
			delete(u.byID, id)
		}
	}
	u.full = false
	return out
}

// give takes back what a write that failed did not write, so the next one carries it.
func (u *tokenUses) give(org uuid.UUID, back []usedToken) {
	u.mu.Lock()
	defer u.mu.Unlock()
	for _, b := range back {
		t, known := u.byID[b.id]
		if !known {
			if len(u.byID) >= maxUsedTokens {
				continue
			}
			t = &tokenUse{org: org, holder: b.holder, kind: b.kind, open: hourUse{start: b.hour, networks: map[string]struct{}{}}}
			u.byID[b.id] = t
		}
		t.pending += b.pending
		if b.lastAt.After(t.lastAt) {
			t.lastAt, t.last = b.lastAt, b.last
		}
		if b.closed != nil {
			t.closed = t.closed.merged(*b.closed)
		}
	}
}

// FlushTokenUse writes what this server noted of the use of tokens: for each, when it was last used, from where (sealed under the
// Organization's key) and how many requests the hour has had, and one entry in the Organization's ledger for each hour that has
// closed. It writes through the Organization's own transaction; one that cannot be written (the Organization is suspended, the key
// is out of reach) is told to the next flush, and the others are written. Run calls it once a minute; the servers' ends call it.
func (s *Service) FlushTokenUse(ctx context.Context) error {
	var errs []error
	for org, batch := range s.uses.take(s.clock.Now()) {
		if err := s.writeTokenUseBatches(ctx, org, batch); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// writeTokenUseBatches writes the use of the tokens of one Organization, maxUseBatch of them to a transaction. A batch that fails is
// given back, with those not tried, to be written by the next flush; except when the Organization is gone (or, as the door may one day say, suspended for
// writes), where what is left is dropped with one line in the log, since a flush that kept it would try again every minute, for
// ever.
func (s *Service) writeTokenUseBatches(ctx context.Context, org uuid.UUID, batch []usedToken) error {
	for len(batch) > 0 {
		n := min(len(batch), s.uses.batch)
		err := s.writeTokenUse(ctx, org, batch[:n])
		switch {
		case err == nil:
			batch = batch[n:]
		case errors.Is(err, tenancy.ErrNotFound) || errors.Is(err, tenancy.ErrGone) || errors.Is(err, tenancy.ErrSuspended):
			s.log.WarnContext(ctx, "access: the use of API tokens of an Organization that is gone was dropped", "organization", org, "tokens", len(batch))
			return nil
		default:
			s.uses.give(org, batch)
			return err
		}
	}
	return nil
}

// writeTokenUse writes the use of tokens of one Organization in one transaction.
func (s *Service) writeTokenUse(ctx context.Context, org uuid.UUID, batch []usedToken) error {
	if s.rec == nil {
		return ErrConfig
	}
	return s.door.Org(ctx, org, false, func(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) error {
		q := tokendb.New(tx)
		for _, b := range batch {
			if b.pending > 0 {
				sealed, err := s.keys.Seal(ctx, tx, scope, s.cols.tokenUse, b.id, []byte(b.last))
				if err != nil {
					return err
				}
				err = q.UpsertAuthUse(ctx, tokendb.UpsertAuthUseParams{
					OrgID: org, ID: b.id, UsedAt: b.lastAt, Uses: b.pending, HourAt: b.hour, LastAddrSealed: sealed,
				})
				if err != nil {
					return err
				}
				err = q.SetAuthUseAddress(ctx, tokendb.SetAuthUseAddressParams{OrgID: org, ID: b.id, UsedAt: b.lastAt, LastAddrSealed: sealed})
				if err != nil {
					return err
				}
			}
			if b.closed == nil {
				continue
			}
			used := entry.Entry{Kind: KindTokenUsed, Target: entry.Ref{Kind: "api_token", ID: b.id}, Facts: map[string]any{
				"token": b.id, "hour": b.closed.start, "requests": b.closed.requests, "networks": int64(len(b.closed.networks)),
			}}
			if err := s.rec.Record(actor.Token(ctx, b.kind, b.holder, b.id), tx, scope, used); err != nil {
				return err
			}
		}
		return nil
	})
}
