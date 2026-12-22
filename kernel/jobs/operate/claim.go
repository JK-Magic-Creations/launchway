package operate

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/internal/claimdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/internal/jobsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// batchSize is how many Organizations one read of the round returns; defaultWeight is the weight of an Organization with the
// default limit of running jobs, which earns one turn in each pass.
const (
	batchSize     = 8
	defaultWeight = 20
)

// The sizes of one visit to an Organization.
const (
	expiredBatch = 100
	promoteBatch = 1000
	// dueBatch is how many Organizations whose time has come join the round in one visit.
	dueBatch = 100
)

// takeTurns is the next batch of Organizations to visit: the ones after the place this server stopped at, in the order of their
// ids, wrapping round at the end; an Organization with a larger weight is in the batch more than once. It writes nothing unless an
// Organization's wait is over, in which case it joins the round first.
func (q *Queue) takeTurns(ctx context.Context) (orgs []uuid.UUID, err error) {
	q.obs.Round("peek")
	orgs, due, err := q.nextBatch(ctx)
	if err != nil {
		return nil, err
	}
	if due {
		q.obs.Round("take_turns")
		err = admin.Housekeep(ctx, q.cell, func(ctx context.Context, tx tenancy.Tx) error {
			_, perr := claimdb.New(tx).PromoteDueOrganizations(ctx, claimdb.PromoteDueOrganizationsParams{Now: q.now(), BatchSize: dueBatch})
			return perr
		})
		if err != nil {
			return nil, err
		}
		if len(orgs) == 0 {
			orgs, _, err = q.nextBatch(ctx)
		}
	}
	return orgs, err
}

// nextBatch reads, in one read-only transaction, the Organizations of this server's share of the round after the cursor (all of the
// round when its share has none), and whether any Organization is due.
func (q *Queue) nextBatch(ctx context.Context) (orgs []uuid.UUID, due bool, err error) {
	q.cursorMu.Lock()
	defer q.cursorMu.Unlock()
	stole := false
	var needing []uuid.UUID
	err = admin.ReadGlobal(ctx, q.cell, func(ctx context.Context, tx tenancy.Tx) error {
		cq := claimdb.New(tx)
		var derr error
		if due, derr = cq.HasDue(ctx, q.now()); derr != nil {
			return derr
		}
		// One batch in stealEvery is from the whole round, wherever the Organizations are: the server whose part they are in may have
		// every worker in a long job, or be gone and not yet known to be.
		q.batches++
		if needing, derr = q.nextNeeding(ctx, cq); derr != nil {
			return derr
		}
		if stole = q.share.parts > 1 && q.batches%stealEvery == 0; stole {
			orgs, derr = q.share.read(ctx, cq, q.stealCursor, 1, 0)
			return derr
		}
		if orgs, derr = q.share.read(ctx, cq, q.cursor, q.share.parts, q.share.part); derr != nil || len(orgs) > 0 || q.share.parts <= 1 {
			return derr
		}
		// This server's share has nobody ready: it helps with the rest of the round rather than wait.
		orgs, derr = q.share.read(ctx, cq, q.cursor, 1, 0)
		return derr
	})
	cursor := &q.cursor
	if stole {
		cursor = &q.stealCursor
	}
	if len(orgs) > 0 {
		*cursor = orgs[len(orgs)-1]
	}
	if len(needing) > 0 {
		q.needCursor = needing[len(needing)-1]
	}
	return joinTurns(orgs, needing), due, err
}

// stealEvery is how often a server reads a batch of the whole round instead of its own part: one in this many. An Organization that is
// ready in any part of the round is therefore visited by every server that lives within a bounded number of its batches, whether or
// not the server whose part it is can visit it.
const stealEvery = 4

// wakeBatch is how many Organizations with wakes one sweep applies; wakeRows is how many rows of wakes one read returns (the
// statement's own limit).
const (
	wakeBatch = 64
	wakeRows  = 256
)

// share is the part of the round a server takes: its place among the servers that are alive and how many there are.
type share struct{ part, parts int32 }

// bucketCount is how many buckets Organizations are divided into for the work shared between servers: the last hex digit of the id.
const bucketCount = 16

// buckets are the buckets of this share: those whose number modulo the number of servers is its place.
func (s share) buckets() []int32 {
	var out []int32
	for b := range int32(bucketCount) {
		if b%max(s.parts, 1) == s.part {
			out = append(out, b)
		}
	}
	return out
}

// read is the next batch of the round for the given share, after the place the server stopped at, wrapping round at the end.
func (share) read(ctx context.Context, cq *claimdb.Queries, after uuid.UUID, parts, part int32) (orgs []uuid.UUID, err error) {
	next, err := cq.NextOrganizations(ctx, claimdb.NextOrganizationsParams{After: after, Parts: max(parts, 1), Part: part})
	if err != nil {
		return nil, err
	}
	for _, r := range next {
		orgs = turnsOf(orgs, r.OrganizationID, r.Weight)
	}
	if len(next) == batchSize {
		return orgs, nil
	}
	first, err := cq.FirstOrganizations(ctx, claimdb.FirstOrganizationsParams{Parts: max(parts, 1), Part: part})
	if err != nil {
		return nil, err
	}
	for _, r := range first {
		if !slices.Contains(orgs, r.OrganizationID) {
			orgs = turnsOf(orgs, r.OrganizationID, r.Weight)
		}
	}
	return orgs, nil
}

// useShare sets the place of this server among the servers that are alive.
func (q *Queue) useShare(part, parts int) {
	q.cursorMu.Lock()
	defer q.cursorMu.Unlock()
	q.share = share{part: clamp32(part), parts: clamp32(max(parts, 1))}
}

// applyWakes writes what the wakes of the Organizations say into their rows of the round, each in a transaction of its own
// Organization. A wake whose row is held by a visit is kept for the next pass; an Organization that is suspended is parked (its
// wakes removed, a look after the wait); one that is gone has its wakes removed.
func (q *Queue) applyWakes(ctx context.Context, orgs []uuid.UUID) error {
	var failed error
	for _, org := range orgs {
		if !q.applying.begin(org) {
			continue
		}
		failed = errors.Join(failed, q.applyWakesOf(ctx, org))
		q.applying.end(org)
	}
	return failed
}

// applyWakesOf applies the wakes of one Organization.
func (q *Queue) applyWakesOf(ctx context.Context, org uuid.UUID) error {
	q.obs.Round("wake")
	scope, err := q.scopeOf(ctx, org)
	if err != nil {
		if errors.Is(err, tenancy.ErrNotFound) || errors.Is(err, tenancy.ErrNotHere) {
			return q.forget(ctx, org)
		}
		return err
	}
	err = tenancy.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		return q.applyOrgWakes(ctx, jobsdb.New(tx), org)
	})
	switch {
	case errors.Is(err, tenancy.ErrSuspended):
		return q.parkOrganization(ctx, org)
	case errors.Is(err, tenancy.ErrGone):
		return nil
	}
	return err
}

// parkOrganization takes a suspended Organization out of the round for a while and drops its wakes (the look after the wait finds what they said),
// so the cost of the wakes of suspended Organizations is paid once for each wait, not at every pass.
func (q *Queue) parkOrganization(ctx context.Context, org uuid.UUID) error {
	q.obs.Round("hold")
	return admin.Housekeep(ctx, q.cell, func(ctx context.Context, tx tenancy.Tx) error {
		return claimdb.New(tx).ParkOrganization(ctx, claimdb.ParkOrganizationParams{OrganizationID: org, Now: q.now(), DelayMs: q.cfg.Hold.Milliseconds()})
	})
}

// wakeTake is how many wakes of one Organization one application takes.
const wakeTake = 256

// wakeSum is what several wakes of one Organization say together: due is nil when all of them are for ready jobs that need something.
type wakeSum struct {
	ready, clears bool
	due           *time.Time
	needs         []int32
}

func sumWakes(wakes []jobsdb.TakeWakesRow) (said wakeSum, ids []uuid.UUID) {
	for _, w := range wakes {
		ids = append(ids, w.ID)
		if w.Needs != 0 && w.IsReady && !w.IsFullClear {
			if !slices.Contains(said.needs, w.Needs) {
				said.needs = append(said.needs, w.Needs)
			}
			continue
		}
		said.ready = said.ready || w.IsReady
		said.clears = said.clears || (w.IsReady && w.IsFullClear)
		if said.due == nil || w.DueAt.Before(*said.due) {
			said.due = &w.DueAt
		}
	}
	return said, ids
}

// applyOrgWakes applies the wakes of one Organization, in its transaction. A wake for a ready job that needs what not every server has puts the
// Organization before the servers that have it, any other before every server.
func (q *Queue) applyOrgWakes(ctx context.Context, jq *jobsdb.Queries, org uuid.UUID) error {
	wakes, err := jq.TakeWakes(ctx, jobsdb.TakeWakesParams{OrgID: org, Batch: wakeTake})
	if err != nil || len(wakes) == 0 {
		return err
	}
	said, ids := sumWakes(wakes)
	if said.due != nil {
		applied, aerr := jq.ApplyWake(ctx, jobsdb.ApplyWakeParams{OrgID: org, Ready: said.ready, Clears: said.clears, DueAt: said.due})
		if aerr != nil || !applied {
			return aerr
		}
	}
	if len(said.needs) > 0 {
		applied, aerr := jq.ApplyNeeds(ctx, jobsdb.ApplyNeedsParams{OrgID: org, Needs: said.needs, Now: q.now(), LookMs: q.lookAgain().Milliseconds()})
		if aerr != nil || !applied {
			return aerr
		}
	}
	return jq.DeleteWakes(ctx, jobsdb.DeleteWakesParams{OrgID: org, Ids: ids})
}

// turnsOf adds an Organization to a batch as many times as its weight earns.
func turnsOf(orgs []uuid.UUID, org uuid.UUID, weight int32) []uuid.UUID {
	for range min(max(int(weight)/defaultWeight, 1), batchSize) {
		orgs = append(orgs, org)
	}
	return orgs
}

// claimed is a job a server has taken and holds the lease of.
type claimed struct {
	scope   tenancy.Scope
	id      JobID
	kind    string
	version int
	payload []byte
	fence   int64
	attempt int
	// releases is how many servers have already handed the job back for not knowing its kind or version.
	releases int
	max      int
	timeout  time.Duration
	// record is what a handler of the long form returned, for the short transaction that ends the job.
	record func(ctx context.Context, tx tenancy.Tx, u *work.Unit) error
	waited time.Duration
	// limit is the Organization's limit of running jobs when the job was claimed: when the job ends, and the Organization is at that
	// limit, a wake tells the round that it has room again.
	limit int64
	// atLimit says the Organization was at that limit once the visit that claimed the job had claimed it.
	atLimit bool
}

// visit is visitMany for one job.
func (q *Queue) visit(ctx context.Context, org uuid.UUID) (*claimed, error) {
	cs, err := q.visitMany(ctx, org, 1)
	if len(cs) == 0 {
		return nil, err
	}
	return cs[0], err
}

// visitMany is the turn of one Organization: it brings the Organization's jobs up to date and claims its next jobs, up to want,
// as far as its limit of running jobs leaves room. It returns none when there was nothing to claim, or when another transaction
// holds the Organization's row of the round (an enqueue that has not ended, another visit): that Organization is left for the next
// pass and nothing waits for it. An Organization that is suspended is left for a while, one that is being deleted is dropped from
// the round.
func (q *Queue) visitMany(ctx context.Context, org uuid.UUID, want int) ([]*claimed, error) {
	got, _, err := q.visitOrg(ctx, org, want)
	return got, err
}

// visitOrg is visitMany that also says whether the visit found the Organization's row held by another transaction (a visit of another server).
func (q *Queue) visitOrg(ctx context.Context, org uuid.UUID, want int) (got []*claimed, locked bool, err error) {
	scope, err := q.scopeOf(ctx, org)
	if err != nil {
		if errors.Is(err, tenancy.ErrNotFound) || errors.Is(err, tenancy.ErrNotHere) {
			return nil, false, q.forget(ctx, org)
		}
		return nil, false, err
	}
	return q.visitScope(ctx, scope, want, false)
}

// maxScopes is how many scopes the server remembers.
const maxScopes = 50000

// scopeOf is the scope of an Organization, from memory when the server has served it before.
func (q *Queue) scopeOf(ctx context.Context, org uuid.UUID) (tenancy.Scope, error) {
	q.scopeMu.Lock()
	s, ok := q.scopes[org]
	q.scopeMu.Unlock()
	if ok {
		return s, nil
	}
	o, err := q.cell.GetByID(ctx, org)
	if err != nil {
		return tenancy.Scope{}, err
	}
	s = admin.OrgScope(o)
	q.scopeMu.Lock()
	if len(q.scopes) >= maxScopes {
		clear(q.scopes)
	}
	q.scopes[org] = s
	q.scopeMu.Unlock()
	return s, nil
}

// forgetScope drops the remembered scope of an Organization that is gone.
func (q *Queue) forgetScope(org uuid.UUID) {
	q.scopeMu.Lock()
	delete(q.scopes, org)
	q.scopeMu.Unlock()
}

// visitScope is visitOrg for an Organization whose scope the caller has (a visit that follows another at once): the door checks the
// Organization's state again, so a suspended or deleted one is refused all the same. again, when it is not zero, is the Organization's
// limit as the visit before saw it, and says this visit follows a job's end at the limit: it does not read the limit again or look for
// leases that ended and jobs whose time came (the Organization is due for those at the time they happen, and a visit of the round
// does them).
func (q *Queue) visitScope(ctx context.Context, scope tenancy.Scope, want int, again bool) (got []*claimed, locked bool, err error) {
	org := scope.Organization().ID()
	q.obs.Round("claim")
	// The key service is called, when it must be, before the transaction that holds the Organization's locks; when it fails, the
	// claim holds back what it claims without asking it again.
	keysDown := q.warm(ctx, scope)
	err = tenancy.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) (err error) {
		got, locked, err = q.claimIn(ctx, tx, scope, want, again, keysDown)
		return err
	})
	switch {
	case err == nil:
		if len(got) == 0 {
			q.obs.Round("claim_empty")
		}
		return got, locked, nil
	case errors.Is(err, tenancy.ErrSuspended):
		return nil, false, q.hold(ctx, org)
	case errors.Is(err, tenancy.ErrGone):
		return nil, false, q.forget(ctx, org)
	}
	return nil, false, err
}

// claimIn is the visit inside the Organization's transaction. The Organization's row of the round is locked first, so one visit
// at a time works on an Organization, and a job being enqueued (whose transaction holds the row shared) is either seen or makes
// the visit leave the Organization alone; the lock is never waited for. Every lock this visit takes after it is on a row it has
// already locked or skips (docs/jobs.md lists them).
func (q *Queue) claimIn(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, want int, again bool, keysDown error) (got []*claimed, locked bool, err error) {
	org := scope.Organization().ID()
	jq := jobsdb.New(tx)
	if _, err = jq.LockOrganization(ctx, org); err != nil {
		if !tenancy.IsNoRows(err) {
			return nil, false, err
		}
		exists, eerr := jq.OrganizationRowExists(ctx, org)
		if exists {
			q.obs.Round("claim_locked")
		}
		return nil, exists, eerr
	}
	// The limit is read every visit, since it may have been changed; what a visit that follows at once skips is the expiry of leases and
	// the promotion of jobs, which the visit before it has just done.
	limit, err := tenancy.Limit(ctx, tx, scope, tenancy.LimitRunningJobs)
	if err != nil {
		return nil, false, err
	}
	if !again {
		if err = q.expireLeases(ctx, tx, scope); err != nil {
			return nil, false, err
		}
		if err = q.promote(ctx, jq, org); err != nil {
			return nil, false, err
		}
	}
	running, err := jq.CountRunning(ctx, jobsdb.CountRunningParams{OrgID: org, Cap: clamp32(int(min(max(limit, 0), 1<<30)))})
	if err != nil {
		return nil, false, err
	}
	if room := limit - int64(running); room > 0 {
		if got, err = q.claimOpened(ctx, jq, tx, scope, int(min(int64(max(want, 1)), room, maxClaimBatch)), keysDown); err != nil {
			return nil, false, err
		}
		running = clamp32(int(running) + len(got))
		for _, c := range got {
			c.limit, c.atLimit = limit, int64(running) >= limit
		}
	}
	return got, false, q.settle(ctx, jq, org, int(running), limit)
}

// claimRounds bounds how many times one visit claims again after it parked jobs whose payload did not open: the rest are left
// for the next visit, so that a queue of such jobs does not hold the Organization's row for long.
const claimRounds = 4

// claimOpened claims up to want of the Organization's next jobs and opens their payloads.
//
// A job whose payload will never open (no payload, a value that was changed or is not for this row, a key version the
// Organization never had, keys that were destroyed) is parked at once, in this transaction, with the class of the failure and
// nothing else, and the claim goes on with the next jobs: one such job does not hold up the others.
//
// A payload this server cannot open now for a cause that is not the job's (the key service is down, does not know the reference,
// refuses or was revoked, or a key was rotated a moment ago on another server) holds the job back: it is scheduled again after a
// wait that doubles with each hold, without using an attempt or a hand-back, and it is never parked for it. Such a fault is the
// Organization's, not the job's, so the first one ends the claim: the jobs of the batch not yet opened are held back with it and no
// more are claimed. When warming the keys failed so (keysDown), the claim takes one batch of the largest size and holds it back
// without asking the key service at all. The opening of payloads in one visit waits on the key service for at most KeyWait in all.
//
// Any other failure (the database) is returned, and the visit is tried again.
func (q *Queue) claimOpened(ctx context.Context, jq *jobsdb.Queries, tx tenancy.Tx, scope tenancy.Scope, want int, keysDown error) ([]*claimed, error) {
	org := scope.Organization().ID()
	openCtx, cancel := context.WithTimeout(ctx, q.cfg.KeyWait)
	defer cancel()
	var got []*claimed
	if keysDown != nil {
		want = maxClaimBatch // nothing will run: hold back as many as one claim takes
	}
	has := q.has()
	for range claimRounds {
		rows, err := jq.ClaimJobs(ctx, jobsdb.ClaimJobsParams{OrgID: org, Now: q.now(), LeaseMs: q.cfg.Lease.Milliseconds(), LeasedBy: q.name,
			Batch: clamp32(want - len(got)), Has: has})
		if err != nil {
			return nil, err
		}
		parked := 0
		for _, row := range rows {
			if keysDown != nil {
				if err = q.holdBack(ctx, jq, org, row, keysDown); err != nil {
					return nil, err
				}
				continue
			}
			c, fault, err := q.openOne(ctx, openCtx, jq, tx, scope, row)
			switch {
			case err != nil:
				return nil, err
			case c != nil:
				got = append(got, c)
			case fault != nil:
				keysDown = fault
			default:
				parked++
			}
		}
		if keysDown != nil {
			return got, q.wake(ctx, jq, org, false, false, nil, q.cfg.Hold)
		}
		if parked == 0 || len(got) >= want {
			break
		}
	}
	return got, nil
}

// openOne opens the payload of one claimed job: it returns the job to run, or parks it (nothing returned), or holds it back and
// returns the fault of the key service that held it.
func (q *Queue) openOne(ctx, openCtx context.Context, jq *jobsdb.Queries, tx tenancy.Tx, scope tenancy.Scope, row jobsdb.ClaimJobsRow) (*claimed, error, error) {
	org := scope.Organization().ID()
	body, oerr := q.openPayload(openCtx, tx, scope, row.ID, row.PayloadSealed)
	if oerr != nil && openCtx.Err() != nil && ctx.Err() == nil {
		oerr = errKeyWait
	}
	if oerr == nil {
		if row.Holds > 0 {
			if _, err := jq.ClearHold(ctx, jobsdb.ClearHoldParams{OrgID: org, ID: row.ID, Fence: row.Fence}); err != nil {
				return nil, nil, err
			}
		}
		return &claimed{scope: scope, id: row.ID, kind: row.Topic, version: int(row.PayloadVersion), payload: body, fence: row.Fence,
			attempt: int(row.Attempts), releases: int(row.Releases), max: int(row.MaxAttempts), timeout: time.Duration(row.TimeoutMs) * time.Millisecond,
			waited: time.Duration(row.WaitedMs) * time.Millisecond}, nil, nil
	}
	class, permanent := openFailure(oerr)
	switch {
	case class == "":
		return nil, nil, oerr
	case permanent:
		if _, err := jq.ParkJob(ctx, jobsdb.ParkJobParams{OrgID: org, ID: row.ID, Fence: row.Fence, Now: q.now(), ParkReason: "the payload cannot be opened: " + class}); err != nil {
			return nil, nil, err
		}
		q.obs.Finished(row.Topic, Parked, 0)
		return nil, nil, nil
	}
	q.obs.Error("open the payload of a job; the Organization's jobs are held back", oerr)
	return nil, oerr, q.holdBack(ctx, jq, org, row, oerr)
}

// errKeyWait is a claim that has waited on the key service for KeyWait in this visit.
const errKeyWait Err = "jobs: the key service did not answer within the time a claim waits for it"

// MaxHoldFactor is how far the wait of a held job grows: from Hold, doubling with each hold, to this many times Hold.
const MaxHoldFactor = 16

// The words that say why a job is held back (Stuck.HeldBy).
const (
	HeldStale       = "stale"
	HeldUnavailable = "unavailable"
	HeldTimedOut    = "timed-out"
	HeldUnknownRef  = "unknown-reference"
	HeldRefused     = "refused"
	HeldRevoked     = "revoked"
)

// holdBack holds one claimed job back for a fault of the key service.
func (q *Queue) holdBack(ctx context.Context, jq *jobsdb.Queries, org uuid.UUID, row jobsdb.ClaimJobsRow, fault error) error {
	word, _ := holdOf(fault)
	if _, err := jq.HoldJob(ctx, jobsdb.HoldJobParams{OrgID: org, ID: row.ID, Fence: row.Fence, Now: q.now(), DelayMs: q.holdWait(int(row.Holds)).Milliseconds(),
		HoldReason: word}); err != nil {
		return err
	}
	q.obs.Finished(row.Topic, Released, 0)
	return nil
}

// holdWait is the wait of a job held for the time after holds earlier ones: Hold, doubled each time, at most MaxHoldFactor times Hold.
func (q *Queue) holdWait(holds int) time.Duration {
	factor := 1
	for range min(max(holds, 0), 4) {
		factor *= 2
	}
	return min(time.Duration(factor)*q.cfg.Hold, MaxHoldFactor*q.cfg.Hold)
}

// holdOf names a fault of the key service, or of this server's view of the keys, by its Held word, and says whether it is one.
func holdOf(err error) (string, bool) {
	for _, c := range []struct {
		err  error
		word string
	}{
		{crypt.ErrStale, HeldStale},
		{errKeyWait, HeldTimedOut},
		{crypt.ErrKeyUnavailable, HeldUnavailable},
		{crypt.ErrUnknownRef, HeldUnknownRef},
		{crypt.ErrKeyRefused, HeldRefused},
		{crypt.ErrKeyRevoked, HeldRevoked},
	} {
		if errors.Is(err, c.err) {
			return c.word, true
		}
	}
	return "", false
}

// openFailure names the class of a failure to open a payload, and says whether it is permanent: a cause in the value or in the
// Organization's keys that no later attempt can mend. A fault of the key service, or of this server's view of the keys, is a class
// that is not permanent. Anything else (the database) has no class. The name is a fixed phrase: it holds nothing of the payload or
// of a key.
func openFailure(err error) (class string, permanent bool) {
	if word, held := holdOf(err); held {
		return "the key service: " + word, false
	}
	for _, c := range []struct {
		err   error
		class string
	}{
		{ErrNoPayload, "no sealed payload"},
		{crypt.ErrCannotOpen, "changed or misplaced"},
		{crypt.ErrMalformed, "not a sealed value"},
		{crypt.ErrInvalid, "not a sealed value"},
		{crypt.ErrDestroyed, "the keys were destroyed"},
		{crypt.ErrNoKey, "a key version the Organization never had"},
	} {
		if errors.Is(err, c.err) {
			return c.class, true
		}
	}
	return "", false
}

// expireLeases turns the running jobs whose lease has ended into failed attempts. A job a handler holds is skipped.
func (q *Queue) expireLeases(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) error {
	jq, org := jobsdb.New(tx), scope.Organization().ID()
	var expired []jobsdb.ListExpiredLeasesRow
	var err error
	if now := q.now(); now == nil {
		expired, err = jq.ListExpiredLeases(ctx, jobsdb.ListExpiredLeasesParams{OrgID: org, BatchSize: expiredBatch})
	} else {
		var rows []jobsdb.ListExpiredLeasesAtRow
		if rows, err = jq.ListExpiredLeasesAt(ctx, jobsdb.ListExpiredLeasesAtParams{OrgID: org, Now: *now, BatchSize: expiredBatch}); err == nil {
			for _, r := range rows {
				expired = append(expired, jobsdb.ListExpiredLeasesRow(r))
			}
		}
	}
	if err != nil {
		return err
	}
	for _, e := range expired {
		row, eerr := jq.ExpireJob(ctx, jobsdb.ExpireJobParams{OrgID: org, ID: e.ID, Fence: e.Fence, Now: q.now(), DelayMs: q.retryDelay(int(e.Attempts)).Milliseconds(),
			LastErrorSealed: q.sealError(ctx, tx, scope, e.ID, "the lease ended before the job finished")})
		if eerr != nil {
			return eerr
		}
		if row.State != "failed" {
			q.obs.Finished(row.Topic, LeaseLost, 0)
			continue
		}
		// The last attempt ended with its lease: the job is failed for good, and a schedule of the Organization goes on with its
		// next run as it does when a handler fails.
		q.obs.Finished(row.Topic, Failed, 0)
		if entry, ok := q.reg.kinds[row.Topic]; ok && entry.recurring() {
			if err = q.enqueueNext(ctx, tx, &claimed{scope: scope, kind: row.Topic}, entry); err != nil {
				return err
			}
		}
	}
	return nil
}

// promote makes the jobs of the Organization whose time has come pending. The time is the database's own unless the queue was
// given a clock: the two are two statements because a comparison with a coalesce cannot use the index under the wall.
func (q *Queue) promote(ctx context.Context, jq *jobsdb.Queries, org uuid.UUID) error {
	var err error
	if now := q.now(); now == nil {
		_, err = jq.PromoteScheduled(ctx, jobsdb.PromoteScheduledParams{OrgID: org, BatchSize: promoteBatch})
	} else {
		_, err = jq.PromoteScheduledAt(ctx, jobsdb.PromoteScheduledAtParams{OrgID: org, Now: *now, BatchSize: promoteBatch})
	}
	return err
}

// settle writes down what the Organization needs next, or removes its row when it has no work.
func (q *Queue) settle(ctx context.Context, jq *jobsdb.Queries, org uuid.UUID, running int, limit int64) error {
	needs, err := jq.OrganizationNeeds(ctx, org)
	if err != nil {
		return err
	}
	pending := needs.HasPending || len(needs.Needs) > 0
	if !pending && needs.NextRunMs == 0 && needs.NextLeaseMs == 0 {
		return jq.DropIdleOrganization(ctx, org)
	}
	room := int64(running) < limit
	row := jobsdb.SettleOrganizationParams{
		OrgID: org, IsReady: needs.HasPending && room, IsFull: pending && !room, Now: q.now(),
		NextRun: fromMillis(needs.NextRunMs), NextLease: fromMillis(needs.NextLeaseMs), RecheckMs: q.cfg.FullRecheck.Milliseconds(),
		LookMs: q.lookAgain().Milliseconds(), Weight: clamp32(int(min(max(limit, 1), 1000000))),
	}
	if room && len(needs.Needs) > 0 {
		row.Needs = needs.Needs
	}
	_, err = jq.SettleOrganization(ctx, row)
	return err
}

func fromMillis(ms int64) *time.Time {
	if ms == 0 {
		return nil
	}
	t := time.UnixMilli(ms).UTC()
	return &t
}

// hold takes a suspended Organization out of the round for a while: its jobs wait.
func (q *Queue) hold(ctx context.Context, org uuid.UUID) error {
	q.obs.Round("hold")
	return admin.Housekeep(ctx, q.cell, func(ctx context.Context, tx tenancy.Tx) error {
		return claimdb.New(tx).HoldOrganization(ctx, claimdb.HoldOrganizationParams{OrganizationID: org, Now: q.now(), DelayMs: q.cfg.Hold.Milliseconds()})
	})
}

// forget drops an Organization that is being deleted (or is gone) from the round. Its jobs are swept with the rest of its rows.
func (q *Queue) forget(ctx context.Context, org uuid.UUID) error {
	q.obs.Round("forget")
	q.forgetScope(org)
	return admin.Housekeep(ctx, q.cell, func(ctx context.Context, tx tenancy.Tx) error {
		return forgetRows(ctx, claimdb.New(tx), org)
	})
}

// retryDelay is the wait before the next attempt, after the given number of attempts: doubled each time, spread by the jitter.
func (q *Queue) retryDelay(attempts int) time.Duration {
	return wait.Jitter(wait.Backoff(attempts, q.cfg.Retry.Base, q.cfg.Retry.Limit))
}

// forgetRows removes what the cell keeps of an Organization outside its own rows: its place in the round, its counts and the
// changes not yet folded into them.
func forgetRows(ctx context.Context, cq *claimdb.Queries, org uuid.UUID) error {
	if err := cq.ForgetOrganization(ctx, org); err != nil {
		return err
	}
	if err := cq.ForgetWakes(ctx, org); err != nil {
		return err
	}
	if err := cq.ForgetCounts(ctx, org); err != nil {
		return err
	}
	return cq.ForgetChanges(ctx, org)
}
