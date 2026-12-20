package delivery

import (
	"context"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/delivery/deliverydb"
)

// Defaults is what an Organization sets for all its production-like environments at once, for what an environment leaves to follow.
// ChangeMode is record, or required to make each change wait for the Clearance its risk asks for. SelfApproval is deny, or allow: may
// the person who made a change approve it. EmergencyRollback is allow, or require_approval: may a rollback go with no one's approval.
// An Organization that set nothing has record, deny and allow, and version 0. Below a production-like tier nothing is guarded: a
// self-approval and an emergency rollback are allowed there.
type Defaults struct {
	ChangeMode        string
	SelfApproval      string
	EmergencyRollback string
	Version           int64
}

// builtInDefaults are the defaults of an Organization that set none.
func builtInDefaults() Defaults {
	return Defaults{ChangeMode: ModeRecord, SelfApproval: Deny, EmergencyRollback: Allow}
}

// filled is the defaults with the built-in value in each place that is empty.
func (d Defaults) filled() Defaults {
	b := builtInDefaults()
	if d.ChangeMode == "" {
		d.ChangeMode = b.ChangeMode
	}
	if d.SelfApproval == "" {
		d.SelfApproval = b.SelfApproval
	}
	if d.EmergencyRollback == "" {
		d.EmergencyRollback = b.EmergencyRollback
	}
	return d
}

// orgDefaults reads the Organization's defaults: the built-in ones until it sets its own.
func (*Records) orgDefaults(ctx context.Context, q *deliverydb.Queries, org uuid.UUID) (Defaults, error) {
	row, err := q.GetDefaults(ctx, org)
	if tenancy.IsNoRows(err) {
		return builtInDefaults(), nil
	}
	return Defaults{ChangeMode: row.ChangeMode, SelfApproval: row.SelfApproval, EmergencyRollback: row.EmergencyRollback, Version: row.Version}, err
}

// Defaults reads what the Organization set for all its environments.
func (r *Records) Defaults(ctx context.Context, u *work.Unit) (Defaults, error) {
	return r.orgDefaults(ctx, deliverydb.New(u.Tx()), u.Organization())
}

// validDefaults refuses a value a default may not have; an empty one is left as it is.
func validDefaults(d Defaults) error {
	switch {
	case d.ChangeMode != "" && d.ChangeMode != ModeRecord && d.ChangeMode != ModeRequired:
		return refuse(ErrInvalid, "the Organization's default change setting is record or required")
	case d.SelfApproval != "" && d.SelfApproval != Allow && d.SelfApproval != Deny:
		return refuse(ErrInvalid, "the Organization's default for self-approval is allow or deny")
	case d.EmergencyRollback != "" && d.EmergencyRollback != Allow && d.EmergencyRollback != RequireApproval:
		return refuse(ErrInvalid, "the Organization's default for an emergency rollback is allow or require_approval")
	}
	return nil
}

// defaultChange is one field of the defaults that a request changes.
type defaultChange struct {
	field, from, to string
	weaker          bool
}

// changesOf lists the fields in which want, where it names a value, differs from cur. Lowering a field is weaker.
func changesOf(cur, want Defaults) []defaultChange {
	var out []defaultChange
	if want.ChangeMode != "" && want.ChangeMode != cur.ChangeMode {
		out = append(out, defaultChange{"change", cur.ChangeMode, want.ChangeMode, modeRank(want.ChangeMode) < modeRank(cur.ChangeMode)})
	}
	if want.SelfApproval != "" && want.SelfApproval != cur.SelfApproval {
		out = append(out, defaultChange{"self_approval", cur.SelfApproval, want.SelfApproval, ladder(want.SelfApproval) < ladder(cur.SelfApproval)})
	}
	if want.EmergencyRollback != "" && want.EmergencyRollback != cur.EmergencyRollback {
		out = append(out, defaultChange{"emergency_rollback", cur.EmergencyRollback, want.EmergencyRollback, ladder(want.EmergencyRollback) < ladder(cur.EmergencyRollback)})
	}
	return out
}

// SetDefaults sets the defaults that production-like environments follow; a field left empty is kept. Raising a default is a plain
// change; lowering one (to record, to allow self-approval, to allow an emergency rollback) loosens every environment that follows it,
// and is recorded as weaker. The caller holds delivery.protect (the operation asks for it): the module does not ask again. A signal
// goes out for the Organization, so that whatever keeps state per environment reads them again.
func (r *Records) SetDefaults(ctx context.Context, u *work.Unit, want Defaults) (Defaults, error) {
	if err := validDefaults(want); err != nil {
		return Defaults{}, err
	}
	cur, err := r.Defaults(ctx, u)
	if err != nil || len(changesOf(cur, want)) == 0 {
		return cur, err
	}
	// The Organization's writers of its defaults run one at a time; the values are read again once the lock is held.
	q, org := deliverydb.New(u.Tx()), u.Organization()
	id, err := uuid.NewV7()
	if err != nil {
		return Defaults{}, err
	}
	if err = lockKind(ctx, q, org, id, "defaults"); err != nil {
		return Defaults{}, err
	}
	if cur, err = r.Defaults(ctx, u); err != nil {
		return cur, err
	}
	changes := changesOf(cur, want)
	if len(changes) == 0 {
		return cur, nil
	}
	next := want.filled()
	if want.ChangeMode == "" {
		next.ChangeMode = cur.ChangeMode
	}
	if want.SelfApproval == "" {
		next.SelfApproval = cur.SelfApproval
	}
	if want.EmergencyRollback == "" {
		next.EmergencyRollback = cur.EmergencyRollback
	}
	row, err := q.SetDefaults(ctx, deliverydb.SetDefaultsParams{OrgID: org, ID: id, ChangeMode: next.ChangeMode, SelfApproval: next.SelfApproval, EmergencyRollback: next.EmergencyRollback})
	if err != nil {
		return Defaults{}, err
	}
	for _, c := range changes {
		err = u.Record(ctx, entry.Entry{Kind: KindDefaultsChanged, Target: targetOf(TargetDefaults, org), Facts: map[string]any{
			"field": c.field, "from": c.from, "to": c.to, "weaker": c.weaker,
		}})
		if err != nil {
			return Defaults{}, err
		}
	}
	return Defaults{ChangeMode: row.ChangeMode, SelfApproval: row.SelfApproval, EmergencyRollback: row.EmergencyRollback, Version: row.Version}, r.notifyOrganization(ctx, u, "defaults")
}
