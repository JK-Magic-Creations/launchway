package stations

import (
	"context"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations/internal/itemdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// ObjectUnits are the objects Stations write for items as a module uses them: its forms take the module's unit of work and work only on
// the items of the kinds the module declared. A module is handed ObjectUnits, never Objects, whose other forms are the routes' (rule
// module-surface).
type ObjectUnits struct{ o *Objects }

// Units is the objects of Stations as a module uses them.
func (o *Objects) Units() *ObjectUnits { return &ObjectUnits{o: o} }

// WrittenObject is an object a Station wrote for an item, as the module sees it: the name the module declared, the id of the stored
// object and what has come of it.
type WrittenObject struct {
	Name string
	ID   uuid.UUID
	// Growing says the object grows by parts (a log).
	Growing bool
	// Fence is the fence of the claim the Station wrote it under.
	Fence int64
}

// owns finds the item in the unit's transaction and says it belongs to the unit's module: its kind is one the module declared and
// declared writes for. An item of another module, of another Organization or none is ErrNotAnObject, so nothing tells them apart.
func (x *ObjectUnits) owns(ctx context.Context, u *work.Unit, item uuid.UUID) (work.Kernel, itemdb.GetItemRow, uuid.UUID, error) {
	ctx, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return k, itemdb.GetItemRow{}, uuid.Nil, err
	}
	row, err := itemdb.New(k.Tx).GetItem(ctx, itemdb.GetItemParams{OrgID: k.Scope.Organization().ID(), ID: item})
	if tenancy.IsNoRows(err) {
		return k, row, uuid.Nil, ErrNotAnObject
	}
	if err != nil {
		return k, row, uuid.Nil, err
	}
	for _, w := range x.o.cfg.Writes[row.Topic] {
		if w.Module != u.Module() {
			return k, row, uuid.Nil, ErrNotAnObject
		}
		return k, row, row.Subject, nil
	}
	return k, row, uuid.Nil, ErrNotAnObject
}

// WrittenIn lists the objects Stations wrote for an item of the unit's module under one fence, by name; a fence of zero is the fence the
// item is held under now, or was finished under. The fence of an item that was lost or canceled has moved on from its holder's, so that nothing is
// written any more; zero is then the last fence a Station wrote under. An object of any other fence is not in it: what a Station wrote after it lost
// its hold is never read here. The list is bounded (ObjectsConfig.ListLimit).
func (x *ObjectUnits) WrittenIn(ctx context.Context, u *work.Unit, item uuid.UUID, fence int64) ([]WrittenObject, error) {
	k, row, _, err := x.owns(ctx, u, item)
	if err != nil {
		return nil, err
	}
	if fence == 0 {
		if fence, err = lastFence(ctx, k, row); err != nil {
			return nil, err
		}
	}
	rows, err := itemdb.New(k.Tx).ListObjectsOfFence(ctx, itemdb.ListObjectsOfFenceParams{OrgID: k.Scope.Organization().ID(), ItemID: item, Fence: fence, RowLimit: clamp32(x.o.cfg.ListLimit)})
	if err != nil {
		return nil, err
	}
	out := make([]WrittenObject, 0, len(rows))
	for _, r := range rows {
		out = append(out, WrittenObject{Name: r.Name, ID: r.ID, Growing: r.IsGrowing, Fence: fence})
	}
	return out, nil
}

// lastFence is the fence whose writes count for an item: the one it has, or for one that ended without its holder the last one that wrote.
func lastFence(ctx context.Context, k work.Kernel, row itemdb.GetItemRow) (int64, error) {
	if row.State != "failed" || row.StationID != nil {
		return row.Fence, nil
	}
	return itemdb.New(k.Tx).LastFenceWritten(ctx, itemdb.LastFenceWrittenParams{OrgID: k.Scope.Organization().ID(), ItemID: row.ID})
}

// DiscardOthersIn lets go of every object of an item of the unit's module that was written under a fence other than keep, in the unit's
// transaction, so the blob part collects them: the module calls it when it accepts the result of one fence. An object that was never
// committed is held by no record, which letting go of changes nothing of, and is swept when it expires; one that was committed was linked
// to the item's record and is unlinked here. It answers how many objects it asked the blob part to let go of.
func (x *ObjectUnits) DiscardOthersIn(ctx context.Context, u *work.Unit, item uuid.UUID, keep int64) (int, error) {
	k, _, subject, err := x.owns(ctx, u, item)
	if err != nil {
		return 0, err
	}
	rows, err := itemdb.New(k.Tx).ListObjectsOfItem(ctx, itemdb.ListObjectsOfItemParams{OrgID: k.Scope.Organization().ID(), ItemID: item, RowLimit: clamp32(x.o.cfg.ListLimit * 8)})
	if err != nil {
		return 0, err
	}
	n := 0
	for _, r := range rows {
		if r.Fence == keep {
			continue
		}
		if err = x.o.cfg.Blob.Unlink(ctx, k.Tx, k.Scope, r.ID, blob.Holder{Name: u.Module(), ID: subject}); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}
