package devices

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/devices/devicesdb"
)

// Target is a name for the devices a rule over facts picks. The rule is kept as it was written: this part of the module does
// not check or evaluate it, and a target holds no list of members.
type Target struct {
	ID          uuid.UUID
	Name        string
	Description string
	Expression  string
	Live        bool
	// Version counts the changes of the target; a change names the version it was made against.
	Version   int64
	RetiredAt *time.Time
	CreatedAt time.Time
	UpdatedAt time.Time
}

func targetOf(r devicesdb.DevicesTarget) Target {
	return Target{
		ID: r.ID, Name: r.Name, Description: r.Description, Expression: r.Expression, Live: r.State == "live", Version: r.Version,
		RetiredAt: r.RetiredAt, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

// NewTarget is what a target is made with.
type NewTarget struct {
	Name        string
	Description string
	Expression  string
}

func checkExpression(s string) error {
	if strings.TrimSpace(s) == "" {
		return refuse(ErrInvalid, "the rule is not empty")
	}
	return checkLength("rule", s, expressionBound)
}

// CreateTarget makes a live target of the unit's Organization, and records it.
func (*Records) CreateTarget(ctx context.Context, u *work.Unit, in NewTarget) (Target, error) {
	if err := checkName("name", in.Name); err != nil {
		return Target{}, err
	}
	if err := checkLength("description", in.Description, descriptionBound); err != nil {
		return Target{}, err
	}
	if err := checkExpression(in.Expression); err != nil {
		return Target{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Target{}, err
	}
	row, err := devicesdb.New(u.Tx()).CreateTarget(ctx, devicesdb.CreateTargetParams{
		OrgID: u.Organization(), ID: id, Name: in.Name, NameKey: nameKey(in.Name), Description: in.Description, Expression: in.Expression,
	})
	if err != nil {
		return Target{}, taken(err, "another live target has the name "+in.Name)
	}
	err = u.Record(ctx, entry.Entry{Kind: KindTargetCreated, Target: target(TargetTarget, id), Facts: map[string]any{"name": in.Name, "expression_checksum": checksum(in.Expression)}})
	return targetOf(row), err
}

// GetTarget reads a target of the unit's Organization, live or retired.
func (*Records) GetTarget(ctx context.Context, u *work.Unit, id uuid.UUID) (Target, error) {
	row, err := devicesdb.New(u.Tx()).GetTarget(ctx, devicesdb.GetTargetParams{OrgID: u.Organization(), ID: id})
	return targetOf(row), notFound(err)
}

// ListTargets reads a page of the targets of the unit's Organization in the order of their ids, after the id after.
func (*Records) ListTargets(ctx context.Context, u *work.Unit, after uuid.UUID, size int32) ([]Target, error) {
	rows, err := devicesdb.New(u.Tx()).ListTargets(ctx, devicesdb.ListTargetsParams{OrgID: u.Organization(), After: after, PageSize: size})
	out := make([]Target, 0, len(rows))
	for _, r := range rows {
		out = append(out, targetOf(r))
	}
	return out, err
}

// TargetChange is a change of a target: each field that is not nil is the new value.
type TargetChange struct {
	Name        *string
	Description *string
	Expression  *string
}

func lockTarget(ctx context.Context, q *devicesdb.Queries, org, id uuid.UUID) (devicesdb.DevicesTarget, error) {
	row, err := q.LockTarget(ctx, devicesdb.LockTargetParams{OrgID: org, ID: id})
	return row, notFound(err)
}

// lockLiveTarget locks a target that is live, at the version a change was made against.
func lockLiveTarget(ctx context.Context, q *devicesdb.Queries, org, id uuid.UUID, version int64) (devicesdb.DevicesTarget, error) {
	row, err := lockTarget(ctx, q, org, id)
	if err != nil {
		return row, err
	}
	return row, liveAt(row.State, row.Version, version, "target")
}

// diffTarget checks a change against a target and returns the new values of the row and the entry of each change.
func diffTarget(row devicesdb.DevicesTarget, c TargetChange) (devicesdb.UpdateTargetParams, []entry.Entry, error) {
	next := devicesdb.UpdateTargetParams{
		OrgID: row.OrgID, ID: row.ID, Version: row.Version, Name: row.Name, NameKey: row.NameKey, Description: row.Description, Expression: row.Expression,
	}
	fields := namedFields(row.Name, row.Description, ProfileChange{Name: c.Name, Description: c.Description},
		func(s string, key []byte) { next.Name, next.NameKey = s, key }, func(s string) { next.Description = s })
	entries, err := applyFields(KindTargetChanged, append(fields, field{"expression", row.Expression, c.Expression, checkExpression, func(s string) { next.Expression = s }}))
	return next, entries, err
}

// planTarget plans a change of a target: what writes it, and the entry of each change.
func planTarget(ctx context.Context, q *devicesdb.Queries, c TargetChange) func(devicesdb.DevicesTarget) (func() (devicesdb.DevicesTarget, error), []entry.Entry, error) {
	return func(row devicesdb.DevicesTarget) (func() (devicesdb.DevicesTarget, error), []entry.Entry, error) {
		diff, entries, err := diffTarget(row, c)
		return bind(ctx, q.UpdateTarget, diff), entries, err
	}
}

// UpdateTarget changes a live target of the unit's Organization, made against version, and records each change as an entry of
// its own. A change to the values the target has changes nothing and records nothing.
func (*Records) UpdateTarget(ctx context.Context, u *work.Unit, id uuid.UUID, version int64, c TargetChange) (Target, error) {
	db, org := devicesdb.New(u.Tx()), u.Organization()
	lock, plan := locked(ctx, db, org, id, version, lockLiveTarget), planTarget(ctx, db, c)
	return update(ctx, u, TargetTarget, id, lock, targetOf, plan)
}

// RetireTarget retires a live target of the unit's Organization, made against version, and records it. A target with a live
// assignment is not retired (ErrInUse): end its assignments first.
func (*Records) RetireTarget(ctx context.Context, u *work.Unit, id uuid.UUID, version int64) (Target, error) {
	db, org := devicesdb.New(u.Tx()), u.Organization()
	r := retirement[devicesdb.DevicesTarget]{
		kind:  KindTargetRetired,
		inUse: "the target still has a profile assigned: end its assignments first",
		lock:  locked(ctx, db, org, id, version, lockLiveTarget),
		write: bind(ctx, db.RetireTarget, devicesdb.RetireTargetParams{OrgID: org, ID: id, Version: version}),
		used:  bind(ctx, db.LiveAssignmentOfTarget, devicesdb.LiveAssignmentOfTargetParams{OrgID: org, TargetID: id}),
	}
	return retire(ctx, u, TargetTarget, id, r, func(row devicesdb.DevicesTarget) string { return row.Name }, targetOf)
}
