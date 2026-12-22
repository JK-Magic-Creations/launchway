package operate

import (
	"context"
	"fmt"
	"hash/fnv"
	"maps"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/internal/claimdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/internal/jobsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

// What a kind of job needs of the server that runs it, and what a server has. The servers of a cell share one queue and are not all the
// same: the repositories of the platform's Git server are on the disk of one role. A kind names what it needs (KindOptions.Needs) and a
// server says what it has (Config.Has), and each claims what it can run and leaves the rest, unread, to the others.
//
// The round of an Organization is in two parts. is_ready puts it before every server: a job any server can run is ready, or nobody has
// looked yet. needs puts it before the servers that have what its other ready jobs need, and them alone, so an Organization whose only
// ready jobs are not for a server costs that server nothing. Whoever visits an Organization brings both up to date (settle).

const (
	// needPoll is how often a server that has something looks for wakes of jobs that need it, when that is more often than a poll: only a few
	// servers can take such a job, so it does not wait for the poll of whichever server the wake falls to.
	needPoll = 200 * time.Millisecond
	// lookAgainAlone is how long an Organization whose ready jobs all need something is left alone by the servers that do not have it, and
	// lookAgainSilent the same while a server is alive that does not say what it has: one of an older build, which may have it and finds
	// the Organization only when it is due.
	lookAgainAlone  = time.Minute
	lookAgainSilent = time.Second
)

// needCode is the number a need is written as in the tables: made of its name, never zero.
func needCode(name string) int32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(name))
	return int32(h.Sum32()>>1) | 1
}

// addNeed notes the name of what a kind needs, and refuses one whose number another name has.
func (r *Registry) addNeed(name string) error {
	if err := checkName("need", name); err != nil {
		return err
	}
	code := needCode(name)
	if other, ok := r.needs[code]; ok && other != name {
		return fmt.Errorf("%w: the needs %q and %q have one number: rename one", ErrInvalid, other, name)
	}
	r.needs[code] = name
	return nil
}

// saysWhatItHas refuses a configuration that says what the server has and leaves out something a kind needs, which no server would then
// be seen to lack.
func (c Config) saysWhatItHas() error {
	if c.Has == nil {
		return nil
	}
	for _, name := range c.Registry.needs {
		if c.Has[name] == nil {
			return fmt.Errorf("%w: a kind of job needs %q and Has does not say whether this server has it", ErrInvalid, name)
		}
	}
	return nil
}

// has is what this server has now of what the kinds need, as numbers in order. It is never nil: a server that has nothing says so.
func (q *Queue) has() []int32 {
	out := []int32{}
	for _, code := range slices.Sorted(maps.Keys(q.reg.needs)) {
		if q.cfg.Has == nil || q.cfg.Has[q.reg.needs[code]]() {
			out = append(out, code)
		}
	}
	return out
}

// needOf is the number of what the kind needs, zero when any server can run it or this server does not know the kind.
func (q *Queue) needOf(kind string) int32 {
	if name := q.reg.kinds[kind].opts.Needs; name != "" {
		return needCode(name)
	}
	return 0
}

// setElsewhere notes what the live servers other than this one have.
func (q *Queue) setElsewhere(live []claimdb.LiveServersRow) {
	var out []int32
	for _, s := range live {
		if s.Name != q.name {
			out = append(out, s.Has...)
		}
	}
	q.cursorMu.Lock()
	defer q.cursorMu.Unlock()
	q.elsewhere = out
}

// leftToOthers is the schedules of the cell this server leaves to a live server that has what they prefer and this one does not. It is never
// nil: the statements compare names with it.
func (q *Queue) leftToOthers() []string {
	out := []string{}
	has := q.has()
	q.cursorMu.Lock()
	defer q.cursorMu.Unlock()
	for _, s := range q.reg.schedules {
		if s.prefers != 0 && !slices.Contains(has, s.prefers) && slices.Contains(q.elsewhere, s.prefers) {
			out = append(out, s.name)
		}
	}
	return out
}

// lookAgain is how long an Organization whose ready jobs all need something waits for a look by any server.
func (q *Queue) lookAgain() time.Duration {
	if q.silent.Load() {
		return lookAgainSilent
	}
	return lookAgainAlone
}

// havingTheSame is the live servers that have something this one has: they share the Organizations whose jobs need it.
func (q *Queue) havingTheSame(live []claimdb.LiveServersRow) []claimdb.LiveServersRow {
	has := q.has()
	return slices.DeleteFunc(slices.Clone(live), func(s claimdb.LiveServersRow) bool {
		return !slices.ContainsFunc(s.Has, func(code int32) bool { return slices.Contains(has, code) })
	})
}

// useNeedShare sets the place of this server among the live servers that have something it has.
func (q *Queue) useNeedShare(part, parts int) {
	q.cursorMu.Lock()
	defer q.cursorMu.Unlock()
	q.needShare = share{part: clamp32(part), parts: clamp32(max(parts, 1))}
}

// nextNeeding is the next Organizations whose ready jobs need something this server has: of its share, and one batch in stealEvery, or when
// its share has none, of all. The caller holds cursorMu.
func (q *Queue) nextNeeding(ctx context.Context, cq *claimdb.Queries) ([]uuid.UUID, error) {
	has := q.has()
	if len(has) == 0 {
		return nil, nil
	}
	if s := q.needShare; s.parts > 1 && q.batches%stealEvery != 0 {
		if orgs, err := readNeeding(ctx, cq, has, q.needCursor, s); err != nil || len(orgs) > 0 {
			return orgs, err
		}
	}
	return readNeeding(ctx, cq, has, q.needCursor, share{parts: 1})
}

// readNeeding is a batch of the Organizations of a share whose ready jobs need something the server has, after the place it stopped at,
// wrapping round at the end.
func readNeeding(ctx context.Context, cq *claimdb.Queries, has []int32, after uuid.UUID, s share) (orgs []uuid.UUID, err error) {
	for _, from := range []uuid.UUID{after, uuid.Nil} {
		rows, err := cq.NextNeeding(ctx, claimdb.NextNeedingParams{Has: has, After: from, Parts: s.parts, Part: s.part})
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			if !slices.Contains(orgs, r.OrganizationID) {
				orgs = turnsOf(orgs, r.OrganizationID, r.Weight)
			}
		}
		if len(rows) == batchSize || from == uuid.Nil {
			break
		}
	}
	return orgs, nil
}

// joinTurns is one pass over the Organizations before every server and those with jobs that need what this one has: a turn of the one,
// then a turn of the other, so neither waits for all of the other. An Organization that is in both has its turns once.
func joinTurns(orgs, needing []uuid.UUID) []uuid.UUID {
	needing = slices.DeleteFunc(needing, func(o uuid.UUID) bool { return slices.Contains(orgs, o) })
	if len(needing) == 0 {
		return orgs
	}
	out := make([]uuid.UUID, 0, len(orgs)+len(needing))
	for i := range max(len(orgs), len(needing)) {
		if i < len(needing) {
			out = append(out, needing[i])
		}
		if i < len(orgs) {
			out = append(out, orgs[i])
		}
	}
	return out
}

// needs looks, for as long as the server lives, for ready jobs that need something it has, and wakes its workers when there are any.
func (r *Running) needs(ctx context.Context) error {
	q := r.q
	for ctx.Err() == nil {
		found, err := q.sweepNeeds(ctx)
		if err != nil && ctx.Err() == nil {
			q.obs.Error("needs", err)
		}
		if found {
			r.kick()
		}
		if !q.pause(ctx, "the next look at the jobs only some servers can run", min(q.cfg.Poll, needPoll)) {
			break
		}
	}
	return nil
}

// sweepNeeds applies the next wakes of jobs that need something this server has, and says whether any Organization has such jobs ready. A
// server that has nothing makes no trip to the database.
func (q *Queue) sweepNeeds(ctx context.Context) (found bool, err error) {
	has := q.has()
	if len(has) == 0 {
		return false, nil
	}
	q.obs.Round("needs")
	q.cursorMu.Lock()
	after := q.needWakeAfter
	q.cursorMu.Unlock()
	var woken []uuid.UUID
	err = admin.ReadGlobal(ctx, q.cell, func(ctx context.Context, tx tenancy.Tx) (err error) {
		cq := claimdb.New(tx)
		if woken, err = cq.ListNeedWakes(ctx, claimdb.ListNeedWakesParams{Has: has, After: after}); err != nil {
			return err
		}
		found, err = cq.AnyNeeding(ctx, has)
		return err
	})
	if err != nil {
		return false, err
	}
	next := uuid.Nil
	if len(woken) >= wakeRows {
		next = woken[len(woken)-1]
	}
	q.cursorMu.Lock()
	q.needWakeAfter = next
	q.cursorMu.Unlock()
	return found || len(woken) > 0, q.applyWakes(ctx, slices.Compact(woken))
}

// kick wakes the workers that wait for a poll.
func (r *Running) kick() {
	for range cap(r.kicked) {
		select {
		case r.kicked <- struct{}{}:
		default:
			return
		}
	}
}

// idle waits for a poll, or until there is something to look for, and says whether to go on.
func (r *Running) idle(ctx context.Context, d time.Duration) bool {
	waitCtx, stop := context.WithTimeout(ctx, d)
	defer stop()
	select {
	case <-r.kicked:
	case <-waitCtx.Done():
	}
	return ctx.Err() == nil
}

// sayNeed hands back a job this server cannot run because it needs what the server does not have, and that did not say so: a server of an
// older build made it, or it was made before the kind needed anything. It says so from now on, is ready for a server that has it, and the
// attempt does not count.
func (q *Queue) sayNeed(base context.Context, c *claimed, need int32) Outcome {
	err := tenancy.InOrg(base, c.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		org, jq := c.scope.Organization().ID(), jobsdb.New(tx)
		n, err := jq.NeedJob(ctx, jobsdb.NeedJobParams{OrgID: org, ID: c.id, Fence: c.fence, Needs: need, Now: q.now()})
		if err != nil || n == 0 {
			return err
		}
		if err = q.wakeFor(ctx, jq, org, need); err != nil {
			return err
		}
		return q.ended(ctx, tx, c)
	})
	if err != nil {
		q.obs.Error("hand on job", err)
		return LeaseLost
	}
	return Released
}

// Unserved is something ready jobs need that no server that is alive has.
type Unserved struct {
	// Need is its name, or its number when this server's build does not know it.
	Need string
	// Organizations is how many Organizations have ready jobs that need it, counted among the first 10,000 with jobs that need anything.
	Organizations int64
	// For is how long this server has seen it so.
	For time.Duration
}

// unservedNow reads what ready jobs need that no live server has. While a server is alive that does not say what it has, nothing is known
// to be missing.
func (q *Queue) unservedNow(ctx context.Context) ([]Unserved, error) {
	var waiting []claimdb.WaitingNeedsRow
	var live []claimdb.LiveServersRow
	err := admin.ReadGlobal(ctx, q.cell, func(ctx context.Context, tx tenancy.Tx) (err error) {
		cq := claimdb.New(tx)
		if waiting, err = cq.WaitingNeeds(ctx); err != nil || len(waiting) == 0 {
			return err
		}
		live, err = cq.LiveServers(ctx, claimdb.LiveServersParams{Now: q.now(), WithinMs: (3 * q.cfg.PeerEvery).Milliseconds()})
		return err
	})
	if err != nil {
		return nil, err
	}
	since, now := map[int32]time.Time{}, q.cfg.Clock.Now()
	var out []Unserved
	for _, w := range waiting {
		if slices.ContainsFunc(live, func(s claimdb.LiveServersRow) bool { return s.IsSilent || slices.Contains(s.Has, w.Need) }) {
			continue
		}
		began, seen := q.unserved[w.Need]
		if !seen {
			began = now
		}
		since[w.Need] = began
		name, known := q.reg.needs[w.Need]
		if !known {
			name = fmt.Sprintf("number %d", w.Need)
		}
		out = append(out, Unserved{Need: name, Organizations: w.Organizations, For: now.Sub(began)})
	}
	q.unserved = since
	return out, nil
}
