package delivery

import (
	"context"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/delivery/deliverydb"
)

// Defaults is what an Organization sets for all its environments at once. ChangeMode is the change setting every production-like
// environment follows when it names none of its own: record, or required to make each change wait for the Clearance its risk asks for.
// An Organization that set nothing has record and version 0.
type Defaults struct {
	ChangeMode string
	Version    int64
}

// changeDefault is the Organization's default change setting of production-like environments: record until it says otherwise.
func (*Records) changeDefault(ctx context.Context, q *deliverydb.Queries, org uuid.UUID) (string, error) {
	row, err := q.GetDefaults(ctx, org)
	if tenancy.IsNoRows(err) {
		return ModeRecord, nil
	}
	return row.ChangeMode, err
}

// Defaults reads what the Organization set for all its environments.
func (*Records) Defaults(ctx context.Context, u *work.Unit) (Defaults, error) {
	row, err := deliverydb.New(u.Tx()).GetDefaults(ctx, u.Organization())
	if tenancy.IsNoRows(err) {
		return Defaults{ChangeMode: ModeRecord}, nil
	}
	return Defaults{ChangeMode: row.ChangeMode, Version: row.Version}, err
}

// SetDefaults sets the change setting that production-like environments follow. Raising it to required is a plain change; lowering it
// to record loosens every environment that follows it, and is recorded as weaker. The caller holds delivery.protect (the operation
// asks for it): the module does not ask again. A signal goes out for the Organization, so that whatever keeps state per environment
// reads them again.
func (r *Records) SetDefaults(ctx context.Context, u *work.Unit, changeMode string) (Defaults, error) {
	if changeMode != ModeRecord && changeMode != ModeRequired {
		return Defaults{}, refuse(ErrInvalid, "the Organization's default change setting is record or required")
	}
	cur, err := r.Defaults(ctx, u)
	if err != nil || cur.ChangeMode == changeMode {
		return cur, err
	}
	// The Organization's writers of its defaults run one at a time; the value is read again once the lock is held.
	q, org := deliverydb.New(u.Tx()), u.Organization()
	id, err := uuid.NewV7()
	if err != nil {
		return Defaults{}, err
	}
	if err = lockKind(ctx, q, org, id, "defaults"); err != nil {
		return Defaults{}, err
	}
	if cur, err = r.Defaults(ctx, u); err != nil || cur.ChangeMode == changeMode {
		return cur, err
	}
	row, err := q.SetDefaults(ctx, deliverydb.SetDefaultsParams{OrgID: org, ID: id, ChangeMode: changeMode})
	if err != nil {
		return Defaults{}, err
	}
	err = u.Record(ctx, entry.Entry{Kind: KindDefaultsChanged, Target: targetOf(TargetDefaults, org), Facts: map[string]any{
		"field": "change", "from": cur.ChangeMode, "to": changeMode, "weaker": modeRank(changeMode) < modeRank(cur.ChangeMode),
	}})
	if err != nil {
		return Defaults{}, err
	}
	return Defaults{ChangeMode: row.ChangeMode, Version: row.Version}, r.notifyOrganization(ctx, u, "defaults")
}
