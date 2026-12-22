// Package stations is the queue of station items: work that code of the kernel or of a module queues for a pool of an
// Organization's Stations, in the transaction of its own change, and that a Station of the pool whose labels cover the item's
// claims, renews, finishes once or hands back.
//
// A claim is one statement over one index: the claimable items of the pool, oldest due first, taken FOR UPDATE SKIP LOCKED, so
// Stations claiming at once never wait for each other and a claim costs the same whatever the length of the queue. A claim
// raises the item's fence; every later write of the holder names that fence, and a write under any other is refused. A lease that
// ends is not swept: the item is claimable again from the lease's end, and the next claim raises the fence, so the old holder's
// writes are refused from that moment. Every function runs in a transaction bound to the item's Organization and names it in
// every statement, so a Station can neither see nor change another Organization's items.
package stations

import (
	"context"
	"errors"
	"maps"
	"math"
	"regexp"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations/internal/itemdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// Limits are the settings of the queue. A zero field takes its default.
type Limits struct {
	// Lease is how long a claim holds without a renewal (default 90 seconds).
	Lease time.Duration
	// RenewEvery is how often a Station is told to renew the lease of an item it works on (default 10 seconds, at most a third of Lease). A
	// Station hears that its work was stopped in the answer, so this is also the longest a stop takes to reach it. Each step that runs
	// costs one renewal in every such time: 10,000 of them are 1,000 requests a second, each with one update of one row.
	RenewEvery time.Duration
	// MaxClaim is the most items one claim takes (default 32).
	MaxClaim int
	// MaxAttempts is how many claims an item may have before a lease that ends fails it as lost (default 3), unless the code that
	// queues it says otherwise.
	MaxAttempts int
	// Retention is how long a finished item is kept for the code that queued it to read its result (default 7 days).
	Retention time.Duration
	// SweepBatch is the most finished items one sweep removes for an Organization (default 500).
	SweepBatch int
	// SeenEvery is how stale the time a Station was last seen may be (default 1 minute): a request writes it at most once a period.
	SeenEvery time.Duration
	// MaxLabels is the most labels an item or a Station has (default 32, the database's bound).
	MaxLabels int
}

// Defaults are the settings a zero Limits takes.
func Defaults() Limits {
	return Limits{Lease: 90 * time.Second, RenewEvery: 10 * time.Second, MaxClaim: 32, MaxAttempts: 3, Retention: 7 * 24 * time.Hour, SweepBatch: 500, SeenEvery: time.Minute, MaxLabels: 32}
}

func (l Limits) withDefaults() Limits {
	d := Defaults()
	if l.Lease <= 0 {
		l.Lease = d.Lease
	}
	if l.RenewEvery <= 0 {
		l.RenewEvery = d.RenewEvery
	}
	l.RenewEvery = min(l.RenewEvery, l.Lease/3) // two renewals may fail before the lease ends
	if l.MaxClaim <= 0 {
		l.MaxClaim = d.MaxClaim
	}
	if l.MaxAttempts <= 0 {
		l.MaxAttempts = d.MaxAttempts
	}
	if l.Retention <= 0 {
		l.Retention = d.Retention
	}
	if l.SweepBatch <= 0 {
		l.SweepBatch = d.SweepBatch
	}
	if l.SeenEvery <= 0 {
		l.SeenEvery = d.SeenEvery
	}
	if l.MaxLabels <= 0 || l.MaxLabels > d.MaxLabels {
		l.MaxLabels = d.MaxLabels
	}
	return l
}

// Recorder writes an entry in an Organization's ledger, in its transaction.
type Recorder interface {
	Record(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, e entry.Entry) error
}

// Config is what a Queue is made from.
type Config struct {
	Clock    clock.Clock
	Recorder Recorder
	Limits   Limits
	// Wake, when set, is told of every item queued once the transaction that queued it has committed (After), never before and
	// never when it rolls back: the waiters of this server, and the notifier that tells the other servers.
	Wake func(org, pool uuid.UUID, labels []string)
	// ModuleKinds maps each kind of item a module declares to that module's name. A kind not in it is the kernel's.
	ModuleKinds map[string]string
	// Keys is the key service, for the read credentials of items (Units.MintReadIn, Queue.VerifyRead). Without it a read credential is
	// neither made nor accepted.
	Keys Keys
}

// Queue is the queue of station items of one server.
type Queue struct {
	clock  clock.Clock
	rec    Recorder
	limits Limits
	wake   func(org, pool uuid.UUID, labels []string)
	kinds  map[string]string
	keys   Keys
	// started is when this server's queue was made: no lease is found ended until one full length after it.
	started time.Time
}

// Errors of the queue.
var (
	// ErrConfig: a queue cannot be made from the configuration.
	ErrConfig = errors.New("stations: the queue cannot be made")
	// ErrItem: an item to queue has no pool or subject, a kind or a label outside its pattern, or too many labels.
	ErrItem = errors.New("stations: the item is not valid")
	// ErrFence: the Station does not hold the item under the fence it named: its lease was taken, the item finished under another
	// claim, or it never held it. Nothing changed.
	ErrFence = errors.New("stations: the Station does not hold the item under that fence")
	// ErrConflict: a finish repeated under the same fence with another outcome or code. The first stands.
	ErrConflict = errors.New("stations: the item was finished with another result")
	// ErrBegun: the item was begun by its module, so its work may have had effects: it is not handed back, and a begun item is begun once.
	ErrBegun = errors.New("stations: the item was begun and is not handed back")
	// ErrNotFound: there is no such item in the Organization.
	ErrNotFound = errors.New("stations: no such item")
	// ErrOutcome: a finish names an outcome other than succeeded or failed, or a code outside its pattern.
	ErrOutcome = errors.New("stations: the outcome is not valid")
	// ErrNotYourKind: the kind of an item is not one the unit's module declares.
	ErrNotYourKind = errors.New("stations: the kind of work is not the module's")
)

// CodeCanceled is the result code of an item a module canceled: its outcome is failed, as for any item that did not succeed.
const CodeCanceled = "canceled"

// The kinds of the entries the queue records. Every change to an item is recorded except a claim (with the expiry and the loss
// it finds), a renewal and the time a Station was seen: those are the kernel's bookkeeping (work.KernelBookkeeping).
const (
	// KindItemQueued: an item was queued.
	KindItemQueued entry.Kind = "access.station_item.queued"
	// KindItemFinished: a Station finished an item it held.
	KindItemFinished entry.Kind = "access.station_item.finished"
	// KindItemReleased: a Station handed back an item it held.
	KindItemReleased entry.Kind = "access.station_item.released"
	// KindItemsReleased: the items a Station held were made claimable, as its revocation does and its word that it no longer works on them.
	KindItemsReleased entry.Kind = "access.station_items.released"
	// KindItemsSwept: finished items past their retention were removed.
	KindItemsSwept entry.Kind = "access.station_items.swept"
)

// LedgerKinds are the kinds the queue records.
func LedgerKinds() []entry.Spec {
	return []entry.Spec{{
		Kind: KindItemFinished, Explain: "A Station finished an item it held, once: the outcome and the result code it reported, under the fence of its claim.",
		Fields: []entry.Field{
			{Name: "item", Type: entry.FieldUUID}, {Name: "item_kind", Type: entry.FieldString, Max: 64}, {Name: "item_subject", Type: entry.FieldUUID},
			{Name: "result", Type: entry.FieldString, Max: 16}, {Name: "result_code", Type: entry.FieldString, Max: 64}, {Name: "fence", Type: entry.FieldInt},
		},
	}, {
		Kind: KindItemQueued, Explain: "An item was queued for a pool, for the Stations whose labels cover its own.",
		Fields: []entry.Field{
			{Name: "item", Type: entry.FieldUUID}, {Name: "pool", Type: entry.FieldUUID}, {Name: "item_kind", Type: entry.FieldString, Max: 64},
			{Name: "item_subject", Type: entry.FieldUUID}, {Name: "labels", Type: entry.FieldInt},
		},
	}, {
		Kind: KindItemReleased, Explain: "A Station handed back an item it held: it is queued again at once, its claim not counted.",
		Fields: []entry.Field{{Name: "item", Type: entry.FieldUUID}, {Name: "fence", Type: entry.FieldInt}},
	}, {
		Kind: KindItemsReleased, Explain: "The items a Station held were made claimable at once, because it was revoked or said that it no longer works on them; the next claim of each raises its fence. Those its module had begun were failed as lost instead.",
		Fields: []entry.Field{{Name: "station", Type: entry.FieldUUID}, {Name: "items", Type: entry.FieldInt}, {Name: "failed", Type: entry.FieldInt}},
	}, {
		Kind: KindItemsSwept, Explain: "Finished items past their retention were removed.",
		Fields: []entry.Field{{Name: "items", Type: entry.FieldInt}},
	}}
}

// New makes a queue.
func New(cfg Config) (*Queue, error) {
	if cfg.Clock == nil || cfg.Recorder == nil {
		return nil, ErrConfig
	}
	return &Queue{clock: cfg.Clock, rec: cfg.Recorder, limits: cfg.Limits.withDefaults(), wake: cfg.Wake, kinds: maps.Clone(cfg.ModuleKinds), keys: cfg.Keys, started: cfg.Clock.Now()}, nil
}

// Limits are the settings the queue runs with.
func (q *Queue) Limits() Limits { return q.limits }

// ModuleOf names the module that declared a kind of item; false for a kind no module declared, which is the kernel's.
func (q *Queue) ModuleOf(kind string) (string, bool) {
	m, ok := q.kinds[kind]
	return m, ok
}

var (
	codePattern  = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,63}$`)
	labelPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9.=-]{0,62}$`)
)

// ValidKind says whether a kind of item is well formed: a lower-case code of at most 64 characters.
func ValidKind(kind string) bool { return codePattern.MatchString(kind) }

// Labels checks and orders a set of labels: each of lower-case letters, digits, dots, dashes and equals signs, at most max of
// them; duplicates are dropped. The order is the canonical one, so two equal sets are equal slices.
func Labels(in []string, limit int) ([]string, bool) {
	out := slices.Clone(in)
	slices.Sort(out)
	out = slices.Compact(out)
	if len(out) > limit {
		return nil, false
	}
	for _, l := range out {
		if !labelPattern.MatchString(l) {
			return nil, false
		}
	}
	if out == nil {
		out = []string{}
	}
	return out, true
}

// Item is work to queue.
type Item struct {
	// Pool is the pool whose Stations may claim it.
	Pool uuid.UUID
	// Kind says what the work is, as the code that queues it declares (a lower-case code); Subject is the id of the row of that
	// code the work is for. The item holds nothing else of the work.
	Kind    string
	Subject uuid.UUID
	// Labels a Station must have, every one, to claim it.
	Labels []string
	// MaxAttempts overrides the queue's setting when above zero.
	MaxAttempts int
}

// After registers a function to run once the caller's transaction has committed, and never otherwise: the after-commit function
// of the caller's unit of work (InUnit).
type After func(fn func()) error

// InUnit is the After of a unit of work: work.AfterCommit.
func InUnit(u *work.Unit) After {
	return func(fn func()) error { return work.AfterCommit(u, fn) }
}

// Enqueue queues an item in the caller's transaction, bound to the item's Organization: the item exists if and only if that
// transaction commits. after is where the wake of the item's waiters is registered, to run once that transaction has committed.
// It returns the item's id.
func (q *Queue) Enqueue(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, it Item, after After) (uuid.UUID, error) {
	return q.enqueue(ctx, tx, scope, it, after, true)
}

// enqueue is Enqueue; record says whether the queue writes the entry of the item. A module's item is recorded by the module's own
// entry, so the module's form does not.
func (q *Queue) enqueue(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, it Item, after After, record bool) (uuid.UUID, error) {
	labels, ok := Labels(it.Labels, q.limits.MaxLabels)
	if !ok || after == nil || it.Pool == uuid.Nil || it.Subject == uuid.Nil || !codePattern.MatchString(it.Kind) {
		return uuid.Nil, ErrItem
	}
	attempts := q.limits.MaxAttempts
	if it.MaxAttempts > 0 {
		attempts = it.MaxAttempts
	}
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.Nil, err
	}
	org := scope.Organization().ID()
	if err = itemdb.New(tx).EnqueueItem(ctx, itemdb.EnqueueItemParams{
		OrgID: org, ID: id, PoolID: it.Pool, Topic: it.Kind, Subject: it.Subject, Labels: labels, Now: q.clock.Now(), MaxAttempts: clamp32(attempts),
	}); err != nil {
		return uuid.Nil, err
	}
	if record {
		if err = q.rec.Record(ctx, tx, scope, entry.Entry{Kind: KindItemQueued, Target: entry.Ref{Kind: "station_item", ID: id}, Facts: map[string]any{
			"item": id, "pool": it.Pool, "item_kind": it.Kind, "item_subject": it.Subject, "labels": int64(len(labels)),
		}}); err != nil {
			return uuid.Nil, err
		}
	}
	if q.wake != nil {
		wake, pool := q.wake, it.Pool
		if err = after(func() { wake(org, pool, labels) }); err != nil {
			return uuid.Nil, err
		}
	}
	return id, nil
}

// Claim is an item a Station claimed: what it is for, the fence every later write names, which claim of the item it is and when
// its lease ends.
type Claim struct {
	Item         uuid.UUID
	Kind         string
	Subject      uuid.UUID
	Fence        int64
	Attempt      int
	LeaseExpires time.Time
}

// Claimer is who claims: the Station, and the run of its program, uuid.Nil from one that does not say. The id of a run is larger than those of the
// runs before.
type Claimer struct{ Station, Start uuid.UUID }

func orNil(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

// Claim takes at most want items for the Station, in one statement. A Station of another pool, whose labels do not cover an item's,
// or that is revoked, gets none of it. An item whose lease ended with no claim left is failed as lost by the same statement and is
// not returned. Until this server has run for the length of a lease no lease is found ended: the Stations could not renew while it was away.
func (q *Queue) Claim(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, by Claimer, want int) ([]Claim, error) {
	if want <= 0 {
		return []Claim{}, nil
	}
	want = min(want, q.limits.MaxClaim)
	now := q.clock.Now()
	rows, err := itemdb.New(tx).ClaimItems(ctx, itemdb.ClaimItemsParams{
		OrgID: scope.Organization().ID(), StationID: by.Station, Start: orNil(by.Start), Now: now, LeaseUntil: now.Add(q.limits.Lease), Want: clamp32(want),
		Expire: !now.Before(q.started.Add(q.limits.Lease)),
	})
	if err != nil {
		return nil, err
	}
	out := make([]Claim, 0, len(rows))
	for _, r := range rows {
		if r.State != "leased" || r.LeaseExpiresAt == nil {
			continue
		}
		out = append(out, Claim{Item: r.ID, Kind: r.Topic, Subject: r.Subject, Fence: r.Fence, Attempt: int(r.Attempts), LeaseExpires: *r.LeaseExpiresAt})
	}
	return out, nil
}

// Renewal is the answer to a renewal of a lease: when it ends now, how long that is, and whether the Station must stop the work (Units.StopIn).
type Renewal struct {
	LeaseExpires time.Time
	Lease        time.Duration
	Stop         bool
}

// Renew extends the lease of an item the Station holds under fence, to a full lease from now: of the length every item has,
// or of the one its module gave it when it was begun (Units.BeginIn). The item may have been stopped: the Station
// then ends the work, and still holds the item to report it.
func (q *Queue) Renew(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, station, item uuid.UUID, fence int64) (Renewal, error) {
	now := q.clock.Now()
	row, err := itemdb.New(tx).RenewLease(ctx, itemdb.RenewLeaseParams{
		OrgID: scope.Organization().ID(), ID: item, Fence: fence, StationID: &station, Now: now, LeaseUntil: now.Add(q.limits.Lease),
	})
	if tenancy.IsNoRows(err) {
		return Renewal{}, ErrFence
	}
	if err != nil || row.LeaseExpiresAt == nil {
		return Renewal{}, errors.Join(err, ErrFence)
	}
	length := q.limits.Lease
	if row.HoldSeconds.Valid {
		length = time.Duration(row.HoldSeconds.Int32) * time.Second
	}
	return Renewal{LeaseExpires: *row.LeaseExpiresAt, Lease: length, Stop: row.Stopped}, nil
}

// The outcomes a Station reports.
const (
	OutcomeSucceeded = "succeeded"
	OutcomeFailed    = "failed"
)

// Finished is the answer of a finish: Replayed says the same finish was made before under the same fence, and nothing changed now.
type Finished struct {
	Replayed bool
}

// Finish ends an item the Station holds under fence, with its outcome and result code, and records it in the Organization's ledger
// in the same transaction. Its effect is exactly once: the same finish repeated under the same fence changes nothing and answers
// Replayed; another outcome or code under that fence is ErrConflict; any other fence is ErrFence.
func (q *Queue) Finish(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, station, item uuid.UUID, fence int64, outcome, code string) (Finished, error) {
	return q.finish(ctx, tx, scope, station, item, fence, outcome, code, nil)
}

// finish is Finish. When owned is set, the item must be of a kind it accepts (else ErrFence, the same answer as a missing item), and
// the finish is not recorded: the module that owns the kind records it. Owned is nil for the kernel's own finish, which records.
func (q *Queue) finish(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, station, item uuid.UUID, fence int64, outcome, code string, owned func(kind string) bool) (Finished, error) {
	if outcome != OutcomeSucceeded && outcome != OutcomeFailed || !codePattern.MatchString(code) {
		return Finished{}, ErrOutcome
	}
	org := scope.Organization().ID()
	db := itemdb.New(tx)
	if owned != nil {
		before, err := db.GetItem(ctx, itemdb.GetItemParams{OrgID: org, ID: item})
		if tenancy.IsNoRows(err) || err == nil && !owned(before.Topic) {
			return Finished{}, ErrFence
		}
		if err != nil {
			return Finished{}, err
		}
	}
	n, err := db.FinishItem(ctx, itemdb.FinishItemParams{
		OrgID: org, ID: item, Fence: fence, StationID: &station, Outcome: outcome, ResultCode: &code, Now: q.clock.Now(),
	})
	if err != nil {
		return Finished{}, err
	}
	row, err := db.GetItem(ctx, itemdb.GetItemParams{OrgID: org, ID: item})
	if tenancy.IsNoRows(err) {
		return Finished{}, ErrFence
	}
	if err != nil {
		return Finished{}, err
	}
	if n == 0 {
		return finishedBefore(row, station, fence, outcome, code)
	}
	if owned != nil {
		return Finished{}, nil
	}
	return Finished{}, q.rec.Record(ctx, tx, scope, entry.Entry{Kind: KindItemFinished, Target: entry.Ref{Kind: "station_item", ID: item}, Facts: map[string]any{
		"item": item, "item_kind": row.Topic, "item_subject": row.Subject, "result": outcome, "result_code": code, "fence": fence,
	}})
}

// finishedBefore judges a finish that changed nothing: a repeat of the finish that stands is Replayed, another result under its
// fence is ErrConflict, and anything else is ErrFence.
func finishedBefore(row itemdb.GetItemRow, station uuid.UUID, fence int64, outcome, code string) (Finished, error) {
	switch {
	case row.Fence != fence || row.StationID == nil || *row.StationID != station || row.FinishedAt == nil:
		return Finished{}, ErrFence
	case row.Outcome == nil || *row.Outcome != outcome || row.ResultCode == nil || *row.ResultCode != code:
		return Finished{}, ErrConflict
	}
	return Finished{Replayed: true}, nil
}

// Release hands back an item the Station holds under fence: queued again from now, its claim not counted. An item its module began
// (Units.BeginIn) is not handed back: ErrBegun.
func (q *Queue) Release(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, station, item uuid.UUID, fence int64) error {
	n, err := itemdb.New(tx).ReleaseItem(ctx, itemdb.ReleaseItemParams{OrgID: scope.Organization().ID(), ID: item, Fence: fence, StationID: &station, Now: q.clock.Now()})
	if err != nil {
		return err
	}
	if n == 0 {
		return notReleased(ctx, tx, scope, station, item, fence)
	}
	return q.rec.Record(ctx, tx, scope, entry.Entry{Kind: KindItemReleased, Target: entry.Ref{Kind: "station_item", ID: item}, Facts: map[string]any{"item": item, "fence": fence}})
}

// notReleased says why a release changed nothing: ErrBegun for an item the Station holds under that fence that its module began, and
// ErrFence for every other cause.
func notReleased(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, station, item uuid.UUID, fence int64) error {
	row, err := itemdb.New(tx).GetItem(ctx, itemdb.GetItemParams{OrgID: scope.Organization().ID(), ID: item})
	if err != nil && !tenancy.IsNoRows(err) {
		return err
	}
	if err == nil && row.State == "leased" && row.Fence == fence && row.StationID != nil && *row.StationID == station && row.BegunAt != nil {
		return ErrBegun
	}
	return ErrFence
}

// CodeRevoked is the result code of an item that was lost because its Station was revoked.
const CodeRevoked = "station_revoked"

// ReleaseStation makes every item the Station holds claimable now, as its revocation does. Each claim counts; the next claim raises
// the fence, so the Station's later writes are refused. An item its module began is failed as lost with the code CodeRevoked.
func (q *Queue) ReleaseStation(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, station uuid.UUID) (int64, error) {
	code := CodeRevoked
	return q.letGo(ctx, tx, scope, itemdb.ReleaseStationItemsParams{StationID: &station, ResultCode: &code})
}

// Dropped is what a Station says it no longer works on: one item it holds under a fence, or, with no item, everything that runs of its program
// before Start claimed, and what Start claimed when that run is over. With neither it is everything the Station held.
type Dropped struct {
	Item        uuid.UUID
	Fence       int64
	Start       uuid.UUID
	IsStartOver bool
}

// Drop is a Station's word that it no longer works on what it held, because it started again or had to end the work: what its module had begun
// is failed as lost now and not when the lease ends, and the rest is claimable. An item the Station does not hold (or not under that fence) is
// left as it is. It says how many items changed, and a second call changes none.
func (q *Queue) Drop(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, station uuid.UUID, what Dropped) (int64, error) {
	in := itemdb.ReleaseStationItemsParams{StationID: &station, IsOver: true}
	if what.Item != uuid.Nil {
		in.Item, in.Fence = &what.Item, what.Fence
	}
	in.Start, in.IsStartOver = orNil(what.Start), what.IsStartOver
	return q.letGo(ctx, tx, scope, in)
}

// letGo takes items from the Station that holds them, in one statement: an item its module began is failed as lost and the module hears of
// it, and every other is made claimable; none escapes between the two.
func (q *Queue) letGo(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, in itemdb.ReleaseStationItemsParams) (int64, error) {
	in.OrgID, in.Now = scope.Organization().ID(), q.clock.Now()
	states, err := itemdb.New(tx).ReleaseStationItems(ctx, in)
	if err != nil || len(states) == 0 {
		return 0, err
	}
	var failed int64
	for _, s := range states {
		if s == "failed" {
			failed++
		}
	}
	n := int64(len(states)) - failed
	return int64(len(states)), q.rec.Record(ctx, tx, scope, entry.Entry{Kind: KindItemsReleased, Target: entry.Ref{Kind: "station", ID: *in.StationID}, Facts: map[string]any{"station": *in.StationID, "items": n, "failed": failed}})
}

// State is an item as the code that queued it reads it.
type State struct {
	Item       uuid.UUID
	Kind       string
	Subject    uuid.UUID
	State      string
	Fence      int64
	Attempts   int
	Outcome    string
	ResultCode string
	FinishedAt *time.Time
}

// Get reads an item of the Organization.
func (*Queue) Get(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, item uuid.UUID) (State, error) {
	r, err := itemdb.New(tx).GetItem(ctx, itemdb.GetItemParams{OrgID: scope.Organization().ID(), ID: item})
	if tenancy.IsNoRows(err) {
		return State{}, ErrNotFound
	}
	if err != nil {
		return State{}, err
	}
	return stateOf(r), nil
}

func stateOf(r itemdb.GetItemRow) State {
	s := State{Item: r.ID, Kind: r.Topic, Subject: r.Subject, State: r.State, Fence: r.Fence, Attempts: int(r.Attempts), FinishedAt: r.FinishedAt}
	if r.Outcome != nil {
		s.Outcome = *r.Outcome
	}
	if r.ResultCode != nil {
		s.ResultCode = *r.ResultCode
	}
	return s
}

// cancel makes an item final as failed with CodeCanceled, if it is queued or leased, and bumps its fence so the holder's renewal and
// finish are refused from here on. It reports whether it changed the item: an item that is already final is not changed. An item of
// a kind owned does not accept is ErrNotFound. It records nothing: the module that owns the kind records the cancel.
func (q *Queue) cancel(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, item uuid.UUID, owned func(kind string) bool) (bool, error) {
	org := scope.Organization().ID()
	db := itemdb.New(tx)
	row, err := db.GetItem(ctx, itemdb.GetItemParams{OrgID: org, ID: item})
	if tenancy.IsNoRows(err) || err == nil && !owned(row.Topic) {
		return false, ErrNotFound
	}
	if err != nil {
		return false, err
	}
	code := CodeCanceled
	n, err := db.CancelItem(ctx, itemdb.CancelItemParams{OrgID: org, ID: item, ResultCode: &code, Now: q.clock.Now()})
	return n == 1, err
}

// stop marks an item that a Station works on as stopped, and says whether it is one. An item of a kind owned does not accept is ErrNotFound.
func (q *Queue) stop(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, item uuid.UUID, owned func(kind string) bool) (bool, error) {
	org := scope.Organization().ID()
	db := itemdb.New(tx)
	row, err := db.GetItem(ctx, itemdb.GetItemParams{OrgID: org, ID: item})
	if tenancy.IsNoRows(err) || err == nil && !owned(row.Topic) {
		return false, ErrNotFound
	}
	if err != nil {
		return false, err
	}
	n, err := db.StopItem(ctx, itemdb.StopItemParams{OrgID: org, ID: item, Now: q.clock.Now()})
	return n == 1, err
}

// Sweep removes a batch of the Organization's items that finished longer than Retention ago and says how many it removed.
func (q *Queue) Sweep(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) (int64, error) {
	ids, err := itemdb.New(tx).SweepFinished(ctx, itemdb.SweepFinishedParams{
		OrgID: scope.Organization().ID(), Before: ptr(q.clock.Now().Add(-q.limits.Retention)), Batch: clamp32(q.limits.SweepBatch),
	})
	n := int64(len(ids))
	if err != nil || n == 0 {
		return n, err
	}
	// The notes of the objects Stations wrote for the items just removed go with them (the objects themselves are the blob part's).
	if _, err = itemdb.New(tx).DeleteObjectsOfItems(ctx, itemdb.DeleteObjectsOfItemsParams{OrgID: scope.Organization().ID(), ItemIds: ids}); err != nil {
		return n, err
	}
	return n, q.rec.Record(ctx, tx, scope, entry.Entry{Kind: KindItemsSwept, Target: entry.Ref{Kind: "organization", ID: scope.Organization().ID()}, Facts: map[string]any{"items": n}})
}

// Seen notes that the Station was seen now, writing at most once each SeenEvery.
func (q *Queue) Seen(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, station uuid.UUID) error {
	now := q.clock.Now()
	return itemdb.New(tx).TouchSeen(ctx, itemdb.TouchSeenParams{OrgID: scope.Organization().ID(), ID: station, Now: now, StaleBefore: now.Add(-q.limits.SeenEvery)})
}

func ptr[T any](v T) *T { return &v }

// clamp32 is n as an int32, held to its range.
func clamp32(n int) int32 {
	if n > math.MaxInt32 {
		return math.MaxInt32
	}
	if n < 0 {
		return 0
	}
	return int32(n)
}
