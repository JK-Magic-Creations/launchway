package stations

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/stationdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations/internal/itemdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// Hold is the check every transaction that changes an item for a Station makes first: it holds the Station's row and refuses the call
// when the Station is revoked or is on another key version than tokenRef names (access.HoldStation is the server's).
type Hold func(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, station uuid.UUID, tokenRef string) error

// Units is the queue of station items as a module uses it: its forms take the module's unit of work, and each works only on the kinds of
// item the module declared. A module is handed Units, never the Queue, whose other forms take a Scope and are the kernel's (rule
// module-surface).
type Units struct {
	q     *Queue
	hold  Hold
	pools PoolCheck
}

// PoolCheck says whether a pool of Stations exists in the Organization of a unit (PoolExists is the default).
type PoolCheck func(ctx context.Context, u *work.Unit, pool uuid.UUID) (bool, error)

// WithPools is the Units with another check of pools than PoolExists, for a test that needs a pool to go away.
func (x *Units) WithPools(check PoolCheck) *Units {
	if x == nil {
		return nil
	}
	return &Units{q: x.q, hold: x.hold, pools: check}
}

// PoolExistsIn says whether a pool of Stations of the unit's Organization exists, as the unit's transaction sees it. A pool of another
// Organization does not exist for the unit. A module checks a pool it was given before it queues work for it: an item queued for a pool
// that is not there would wait for ever.
func (x *Units) PoolExistsIn(ctx context.Context, u *work.Unit, pool uuid.UUID) (bool, error) {
	if x == nil || x.pools == nil {
		return false, ErrConfig
	}
	return x.pools(ctx, u, pool)
}

// Units is the queue as a module uses it. hold is the Station check of the server.
func (q *Queue) Units(hold Hold) *Units { return &Units{q: q, hold: hold, pools: PoolExists} }

// PoolExists says whether a pool of Stations exists in the Organization of the unit: the check PoolExistsIn runs unless WithPools gives
// another.
func PoolExists(ctx context.Context, u *work.Unit, pool uuid.UUID) (bool, error) {
	ctx, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return false, err
	}
	_, err = stationdb.New(k.Tx).GetPool(ctx, stationdb.GetPoolParams{OrgID: k.Scope.Organization().ID(), ID: pool})
	if tenancy.IsNoRows(err) {
		return false, nil
	}
	return err == nil, err
}

// OnlyPoolIn is the pool of Stations of the unit's Organization when it has exactly one. ok is false when it has none or several.
func (*Units) OnlyPoolIn(ctx context.Context, u *work.Unit) (pool uuid.UUID, ok bool, err error) {
	ctx, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return uuid.Nil, false, err
	}
	rows, err := stationdb.New(k.Tx).ListPools(ctx, stationdb.ListPoolsParams{OrgID: k.Scope.Organization().ID(), After: uuid.Nil, RowLimit: 2})
	if err != nil || len(rows) != 1 {
		return uuid.Nil, false, err
	}
	return rows[0].ID, true, nil
}

// Held is an item a Station holds under a fence, as a module reads it.
type Held struct {
	Kind         string
	Subject      uuid.UUID
	Attempt      int
	LeaseExpires time.Time
}

// ready refuses a Units that was not made with a queue and a Station check.
func (x *Units) ready() error {
	if x == nil || x.q == nil || x.hold == nil {
		return ErrConfig
	}
	return nil
}

// owned says whether an item's kind is one the unit's module declared.
func (x *Units) owned(u *work.Unit) func(kind string) bool {
	return func(kind string) bool {
		m, ok := x.q.ModuleOf(kind)
		return ok && m == u.Module()
	}
}

// station is the start of every form that names a Station: the unit's actor must be that Station (else ErrFence), and the Station is
// held in the unit's transaction (Hold), which refuses a revoked Station or another key version. It returns the unit's kernel handle.
func (x *Units) station(ctx context.Context, u *work.Unit, station uuid.UUID) (context.Context, work.Kernel, error) {
	if err := x.ready(); err != nil {
		return ctx, work.Kernel{}, err
	}
	a := u.Actor()
	if a.Kind != entry.ActorStation || a.Ref != station {
		return ctx, work.Kernel{}, ErrFence
	}
	ctx, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return ctx, work.Kernel{}, err
	}
	return ctx, k, x.hold(ctx, k.Tx, k.Scope, station, a.TokenRef.String())
}

// EnqueueIn queues an item of a kind the unit's module declared, in the unit's transaction: it exists when the unit commits, and its
// waiters are woken then. It records no entry; the module records its own.
func (x *Units) EnqueueIn(ctx context.Context, u *work.Unit, it Item) (uuid.UUID, error) {
	if err := x.ready(); err != nil {
		return uuid.Nil, err
	}
	if !x.owned(u)(it.Kind) {
		return uuid.Nil, ErrNotYourKind
	}
	ctx, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return uuid.Nil, err
	}
	return x.q.enqueue(ctx, k.Tx, k.Scope, it, InUnit(u), false)
}

// HeldIn reads an item the Station holds under fence, for the module's kind: the item must be leased to that Station under that fence
// and its lease must not have ended. Every other case (no such item, another Organization's, another module's, another holder, another
// fence, a lease that ended) is ErrFence.
func (x *Units) HeldIn(ctx context.Context, u *work.Unit, station, item uuid.UUID, fence int64) (Held, error) {
	ctx, k, err := x.station(ctx, u, station)
	if err != nil {
		return Held{}, err
	}
	return x.heldRow(ctx, u, k, station, item, fence)
}

// HoldsIn is HeldIn for a unit that only reads, which cannot hold the Station's row. It decides reads only, never a write and never whether a
// secret is given: nothing keeps the item with the Station after the answer, so the answer can be old by the time the bytes leave. A revoked
// Station is refused before, where it is authenticated.
//
// It is on the kernel's surface for modules because a Station fetches the files of an earlier step in many parts, and none of them changes data.
func (x *Units) HoldsIn(ctx context.Context, u *work.Unit, station, item uuid.UUID, fence int64) (Held, error) {
	if err := x.ready(); err != nil {
		return Held{}, err
	}
	if a := u.Actor(); a.Kind != entry.ActorStation || a.Ref != station {
		return Held{}, ErrFence
	}
	ctx, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return Held{}, err
	}
	return x.heldRow(ctx, u, k, station, item, fence)
}

// heldRow reads the item and says whether the Station holds it now under the fence.
func (x *Units) heldRow(ctx context.Context, u *work.Unit, k work.Kernel, station, item uuid.UUID, fence int64) (Held, error) {
	row, err := itemdb.New(k.Tx).GetItem(ctx, itemdb.GetItemParams{OrgID: k.Scope.Organization().ID(), ID: item})
	if tenancy.IsNoRows(err) {
		return Held{}, ErrFence
	}
	if err != nil {
		return Held{}, err
	}
	if !x.owned(u)(row.Topic) || row.State != "leased" || row.Fence != fence || row.StationID == nil || *row.StationID != station {
		return Held{}, ErrFence
	}
	if row.LeaseExpiresAt == nil || !row.LeaseExpiresAt.After(x.q.clock.Now()) {
		return Held{}, ErrFence
	}
	return Held{Kind: row.Topic, Subject: row.Subject, Attempt: int(row.Attempts), LeaseExpires: *row.LeaseExpiresAt}, nil
}

// BeginIn marks an item of the module's kind that the Station holds under fence as begun, once: the Station read what to do, so the work
// may have effects. From then on the item is not handed back (Queue.Release answers ErrBegun), a second BeginIn is ErrBegun, and the
// Station's revocation fails it as lost with the code station_revoked. Every other case is ErrFence, as HeldIn's.
//
// hold is how long the Station keeps the item when it cannot renew the lease, from its next renewal on; zero is the length every item has. A
// module gives a long one to work that nothing repeats by itself when it is lost: the Station then works on through an outage and reports when
// the server answers again. The renewal tells the Station the length, so both sides count on the same one.
func (x *Units) BeginIn(ctx context.Context, u *work.Unit, station, item uuid.UUID, fence int64, hold time.Duration) error {
	ctx, k, err := x.station(ctx, u, station)
	if err != nil {
		return err
	}
	if _, err = x.HeldIn(ctx, u, station, item, fence); err != nil {
		return err
	}
	in := itemdb.BeginItemParams{OrgID: k.Scope.Organization().ID(), ID: item, Fence: fence, StationID: &station, Now: x.q.clock.Now()}
	if hold > x.q.limits.Lease {
		in.HoldMs.Int64, in.HoldMs.Valid = hold.Milliseconds(), true
	}
	n, err := itemdb.New(k.Tx).BeginItem(ctx, in)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrBegun
	}
	return nil
}

// FinishIn finishes an item of the module's kind that the Station holds under fence, exactly once, as Queue.Finish does. It records no
// entry: the module records its own, in the same unit.
func (x *Units) FinishIn(ctx context.Context, u *work.Unit, station, item uuid.UUID, fence int64, outcome, code string) (Finished, error) {
	ctx, k, err := x.station(ctx, u, station)
	if err != nil {
		return Finished{}, err
	}
	if err = x.q.Seen(ctx, k.Tx, k.Scope, station); err != nil {
		return Finished{}, err
	}
	return x.q.finish(ctx, k.Tx, k.Scope, station, item, fence, outcome, code, x.owned(u))
}

// CancelIn makes an item of the module's kind final as failed with CodeCanceled, if it is queued or leased; the Station that holds it
// is refused from then on (its fence has grown). It reports false, and changes nothing, when the item was already final. An item of
// another kind or another Organization is ErrNotFound. It records no entry.
func (x *Units) CancelIn(ctx context.Context, u *work.Unit, item uuid.UUID) (bool, error) {
	if err := x.ready(); err != nil {
		return false, err
	}
	ctx, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return false, err
	}
	return x.q.cancel(ctx, k.Tx, k.Scope, item, x.owned(u))
}

// StopIn asks the Station that works on an item of the module's kind to stop it: the item is leased and was begun (BeginIn). The Station
// keeps the item, so it can clean up, send what it has and report the end with FinishIn; it hears of the stop when it next renews its lease
// (Limits.RenewEvery). From now on the item's read credentials are refused. It reports false, and changes nothing, when no Station works on
// the item: one that waits, or that was claimed and not begun, is ended with CancelIn, which is also how a module ends an item whose
// Station does not answer the stop. A second StopIn reports true and changes nothing. An item of another kind or another Organization is
// ErrNotFound. It records no entry.
func (x *Units) StopIn(ctx context.Context, u *work.Unit, item uuid.UUID) (bool, error) {
	if err := x.ready(); err != nil {
		return false, err
	}
	ctx, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return false, err
	}
	return x.q.stop(ctx, k.Tx, k.Scope, item, x.owned(u))
}

// StateIn reads an item of the module's kind. An item of another kind or another Organization is ErrNotFound.
func (x *Units) StateIn(ctx context.Context, u *work.Unit, item uuid.UUID) (State, error) {
	if err := x.ready(); err != nil {
		return State{}, err
	}
	ctx, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return State{}, err
	}
	row, err := itemdb.New(k.Tx).GetItem(ctx, itemdb.GetItemParams{OrgID: k.Scope.Organization().ID(), ID: item})
	if tenancy.IsNoRows(err) || err == nil && !x.owned(u)(row.Topic) {
		return State{}, ErrNotFound
	}
	if err != nil {
		return State{}, err
	}
	return stateOf(row), nil
}

// Kept is how the Station that has an item keeps it: when it was last heard of about the item, when its lease ends, and whether it missed so
// many renewals that it is not heard of any more.
type Kept struct {
	Renewed, Until time.Time
	Silent         bool
}

// silentRenewals is how many renewals in a row a Station misses before it is called silent.
const silentRenewals = 3

// KeptIn says how each of the items of the module's kinds is kept by its Station. An item that is not there, or that no Station holds, is not in
// the answer.
//
// It is on the kernel's surface for modules because a module must say of its work since when its Station is silent and until when that Station may
// still run it: a new attempt before that would run beside the old one. It reads, and only items of the module's own kinds.
func (x *Units) KeptIn(ctx context.Context, u *work.Unit, items []uuid.UUID) (map[uuid.UUID]Kept, error) {
	if err := x.ready(); err != nil || len(items) == 0 {
		return nil, err
	}
	ctx, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return nil, err
	}
	kinds := []string{}
	for kind, module := range x.q.kinds {
		if module == u.Module() {
			kinds = append(kinds, kind)
		}
	}
	rows, err := itemdb.New(k.Tx).GetHolds(ctx, itemdb.GetHoldsParams{OrgID: k.Scope.Organization().ID(), Ids: items, Topics: kinds})
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]Kept, len(rows))
	for _, r := range rows {
		if r.LeaseExpiresAt == nil {
			continue
		}
		h := Kept{Until: *r.LeaseExpiresAt, Renewed: r.LeaseExpiresAt.Add(-x.q.limits.Lease)} // what an earlier build claimed says only the end
		if r.RenewedAt != nil {
			h.Renewed = *r.RenewedAt
		}
		h.Silent = x.q.clock.Now().Sub(h.Renewed) > silentRenewals*x.q.limits.RenewEvery
		out[r.ID] = h
	}
	return out, nil
}
