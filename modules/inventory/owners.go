package inventory

import (
	"context"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/inventory/inventorydb"
)

// The ways out of an owner who left. Only the owner of a record changes its owner, and nobody else is named an owner until the members
// of the Organization can be looked up, so when the owner is gone nobody could ever change it. These four doors, each held by the
// permission inventory.configure, let a holder of it clear the owner, or take the ownership for themself, with the reason written in
// the ledger beside who did it and who the owner was.

// ownerReasonBound is the most characters of the reason an owner is cleared or taken for.
const ownerReasonBound = 200

// checkReason holds the reason to its bound: it is required, for the ledger keeps it.
func checkReason(reason string) error {
	if err := checkName("reason", reason); err != nil {
		return err
	}
	return checkLength("reason", reason, ownerReasonBound)
}

// ClearProjectOwner empties the owner of a Project, at the version of its facts that was read, and records who did it and why. A
// Project with no owner is left as it is.
func (r *Records) ClearProjectOwner(ctx context.Context, u *work.Unit, id uuid.UUID, version int64, reason string) (ProjectView, error) {
	return r.moveProjectOwner(ctx, u, id, version, reason, false)
}

// TakeProjectOwnership makes the person who acts the owner of a Project, whoever its owner was, at the version of its facts that was
// read, and records who did it and why. A person who owns the Project already changes nothing.
func (r *Records) TakeProjectOwnership(ctx context.Context, u *work.Unit, id uuid.UUID, version int64, reason string) (ProjectView, error) {
	return r.moveProjectOwner(ctx, u, id, version, reason, true)
}

func (r *Records) moveProjectOwner(ctx context.Context, u *work.Unit, id uuid.UUID, version int64, reason string, take bool) (ProjectView, error) {
	next, err := newOwner(u, reason, take)
	if err != nil {
		return ProjectView{}, err
	}
	p, err := r.places.ProjectIn(ctx, u, id)
	if err != nil {
		return ProjectView{}, projectErr(err)
	}
	if p.Frozen {
		return ProjectView{}, refuse(ErrArchived, "the Project is archived, so its facts are not changed")
	}
	q, org := inventorydb.New(u.Tx()), u.Organization()
	cur, exists, err := lockFacts(ctx, q, org, id)
	if err != nil {
		return ProjectView{}, err
	}
	if cur.Version != version {
		return ProjectView{}, ErrVersion
	}
	if cur.Owner == next {
		return r.ProjectOf(ctx, u, id)
	}
	was := cur.Owner
	cur.Owner = next
	if err = saveFacts(ctx, q, org, id, version, exists, p.Path, cur); err != nil {
		return ProjectView{}, err
	}
	if !exists {
		// The first facts of a Project make it findable by the words of its path, as every first write of facts does.
		if err = reindex(ctx, q, org, id, p.Path, cur, "", false); err != nil {
			return ProjectView{}, err
		}
	}
	if err = recordOwner(ctx, u, projectTarget(id), LevelProject, was, reason, take); err != nil {
		return ProjectView{}, err
	}
	return r.ProjectOf(ctx, u, id)
}

// ClearProductOwner empties the owner of a Product, at the version that was read, and records who did it and why.
func (r *Records) ClearProductOwner(ctx context.Context, u *work.Unit, id uuid.UUID, version int64, reason string) (Product, error) {
	return r.moveProductOwner(ctx, u, id, version, reason, false)
}

// TakeProductOwnership makes the person who acts the owner of a Product, at the version that was read, and records who did it and why.
func (r *Records) TakeProductOwnership(ctx context.Context, u *work.Unit, id uuid.UUID, version int64, reason string) (Product, error) {
	return r.moveProductOwner(ctx, u, id, version, reason, true)
}

func (r *Records) moveProductOwner(ctx context.Context, u *work.Unit, id uuid.UUID, version int64, reason string, take bool) (Product, error) {
	next, err := newOwner(u, reason, take)
	if err != nil {
		return Product{}, err
	}
	q, org := inventorydb.New(u.Tx()), u.Organization()
	cur, err := q.LockProduct(ctx, inventorydb.LockProductParams{OrgID: org, ID: id})
	if err != nil {
		return Product{}, notFound(err)
	}
	if cur.Version != version {
		return Product{}, ErrVersion
	}
	if idOf(cur.OwnerID) == next {
		return r.one(ctx, u, productOf(cur))
	}
	row, err := q.UpdateProduct(ctx, inventorydb.UpdateProductParams{OrgID: org, ID: id, Version: version, Name: cur.Name, Description: cur.Description,
		OwnerID: ref(next), Importance: cur.Importance, Source: SourceManual, IsArchived: cur.IsArchived})
	if err != nil {
		return Product{}, notFoundAsVersion(err)
	}
	if err = recordOwner(ctx, u, productTarget(id), LevelProduct, idOf(cur.OwnerID), reason, take); err != nil {
		return Product{}, err
	}
	return r.one(ctx, u, productOf(row))
}

// newOwner checks the reason and says who the owner becomes: the person who acts when ownership is taken (an actor that is not a
// person cannot take it), nobody when the owner is cleared.
func newOwner(u *work.Unit, reason string, take bool) (uuid.UUID, error) {
	if err := checkReason(reason); err != nil {
		return uuid.Nil, err
	}
	if !take {
		return uuid.Nil, nil
	}
	return person(u)
}

// recordOwner writes the entry of a change of owner: who did it is the actor of the entry, and it names the level, the reason and the
// owner there was.
func recordOwner(ctx context.Context, u *work.Unit, target entry.Ref, level string, was uuid.UUID, reason string, take bool) error {
	kind := KindOwnerCleared
	if take {
		kind = KindOwnerTaken
	}
	return u.Record(ctx, entry.Entry{Kind: kind, Target: target, Facts: map[string]any{"level": level, "reason": reason, "previous": idText(was)}})
}
