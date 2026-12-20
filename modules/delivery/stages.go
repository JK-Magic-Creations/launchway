package delivery

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/delivery/deliverydb"
)

func stageFromRow(r deliverydb.DeliveryStage) Stage {
	return Stage{ID: r.ID, Key: r.Key, Label: r.Label, ProductionLike: r.IsProductionLike, Version: r.Version, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

// errProductionAlways is the refusal of making production a tier that is not production-like: it is, in every Organization.
func errProductionAlways() error {
	return refuse(ErrInvalid, "the tier production is always production-like: name another tier for environments that are not")
}

// notifyStage sends the signal for each environment in a tier, which a change of the tier's meaning may change. At most the most
// environments an Organization may hold are read.
func (r *Records) notifyStage(ctx context.Context, u *work.Unit, q *deliverydb.Queries, key, change string) error {
	rows, err := q.EnvironmentsOfStage(ctx, deliverydb.EnvironmentsOfStageParams{OrgID: u.Organization(), Stage: key, Most: int32(maxAffected)})
	if err != nil {
		return err
	}
	for _, row := range rows {
		if err = r.notify(ctx, u, fromRow(row), change); err != nil {
			return err
		}
	}
	return nil
}

// maxAffected bounds how many environments of one tier are read to tell them of a change: the most an Organization may be given to hold.
const maxAffected = 5000

// CreateStage defines a tier of the unit's Organization. A key of a built-in tier replaces its meaning for the Organization, except
// production, which is production-like whatever is defined: a tier of that key that is not production-like is refused. The
// environments that name the key are signalled.
func (r *Records) CreateStage(ctx context.Context, u *work.Unit, key, label string, productionLike bool) (Stage, error) {
	if err := firstError(validStageKey(key), validLabel(label)); err != nil {
		return Stage{}, err
	}
	if key == StageProduction && !productionLike {
		return Stage{}, errProductionAlways()
	}
	q, org := deliverydb.New(u.Tx()), u.Organization()
	most, err := r.lockQuota(ctx, u, q, "stages", SettingMaxStages)
	if err != nil {
		return Stage{}, err
	}
	held, err := q.CountStages(ctx, org)
	if err != nil {
		return Stage{}, err
	}
	if held >= most {
		return Stage{}, refuse(ErrLimit, fmt.Sprintf("this Organization defines its limit of %d tiers", most))
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Stage{}, err
	}
	row, err := q.CreateStage(ctx, deliverydb.CreateStageParams{OrgID: org, ID: id, Key: key, Label: label, IsProductionLike: productionLike})
	if err != nil {
		if tenancy.IsDuplicate(err) {
			return Stage{}, refuse(ErrTaken, fmt.Sprintf("the Organization already defines a tier %q", key))
		}
		return Stage{}, err
	}
	if err = u.Record(ctx, entry.Entry{Kind: KindStageCreated, Target: targetOf(TargetStage, id), Facts: map[string]any{"key": key, "production_like": productionLike}}); err != nil {
		return Stage{}, err
	}
	return stageFromRow(row), r.notifyStage(ctx, u, q, key, "tier_defined")
}

// FindStage finds a tier the unit's Organization defined.
func (*Records) FindStage(ctx context.Context, u *work.Unit, key string) (Stage, error) {
	row, err := deliverydb.New(u.Tx()).StageByKey(ctx, deliverydb.StageByKeyParams{OrgID: u.Organization(), Key: key})
	if tenancy.IsNoRows(err) {
		return Stage{}, ErrNotFound
	}
	return stageFromRow(row), err
}

// ListStages reads a page of the tiers the Organization defined, in key order, after the key given (empty for the first page).
func (*Records) ListStages(ctx context.Context, u *work.Unit, after string, size int32) ([]Stage, error) {
	rows, err := deliverydb.New(u.Tx()).ListStages(ctx, deliverydb.ListStagesParams{OrgID: u.Organization(), After: after, PageSize: size})
	out := make([]Stage, 0, len(rows))
	for _, row := range rows {
		out = append(out, stageFromRow(row))
	}
	return out, err
}

// StageChange is a change of a tier: each field that is not nil is the new value.
type StageChange struct {
	Label          *string
	ProductionLike *bool
}

// UpdateStage changes a tier, made against version. A change from production-like to not makes every environment in it less
// protected: it is refused for production, made for another tier only by one who holds delivery.protect when an environment is in it,
// and recorded as weaker with how many environments it touches and the first of their names. The environments in the tier are signalled.
func (r *Records) UpdateStage(ctx context.Context, u *work.Unit, key string, version int64, c StageChange) (Stage, error) {
	q, org := deliverydb.New(u.Tx()), u.Organization()
	cur, err := lockedStage(ctx, q, org, key, version)
	if err != nil {
		return Stage{}, err
	}
	affected, names, err := r.affectedBy(ctx, q, org, key)
	if err != nil {
		return Stage{}, err
	}
	label, pl, entries, err := r.stageChanges(ctx, u, cur, c, affected, names)
	if err != nil {
		return Stage{}, err
	}
	if len(entries) == 0 {
		return stageFromRow(cur), nil
	}
	row, err := q.UpdateStage(ctx, deliverydb.UpdateStageParams{OrgID: org, ID: cur.ID, Version: version, Label: label, IsProductionLike: pl})
	if tenancy.IsNoRows(err) {
		return Stage{}, ErrVersion
	}
	if err != nil {
		return Stage{}, err
	}
	for _, e := range entries {
		e.Target = targetOf(TargetStage, cur.ID)
		if err = u.Record(ctx, e); err != nil {
			return Stage{}, err
		}
	}
	if c.ProductionLike != nil && affected > 0 {
		err = r.notifyStage(ctx, u, q, key, "tier_changed")
	}
	return stageFromRow(row), err
}

// stageChanges applies a change to a tier as it was read: the new label and meaning, and an entry for each field changed.
func (r *Records) stageChanges(ctx context.Context, u *work.Unit, cur deliverydb.DeliveryStage, c StageChange, affected int64, names string) (label string, pl bool, entries []entry.Entry, err error) {
	label, pl = cur.Label, cur.IsProductionLike
	if c.Label != nil && *c.Label != label {
		if err = validLabel(*c.Label); err != nil {
			return "", false, nil, err
		}
		label = *c.Label
		entries = append(entries, entry.Entry{Kind: KindStageChanged, Facts: map[string]any{"key": cur.Key, "field": "label", "weaker": false}})
	}
	if c.ProductionLike != nil && *c.ProductionLike != pl {
		weaker := pl && !*c.ProductionLike
		if err = r.allowStageLoosening(ctx, u, cur.Key, weaker, affected); err != nil {
			return "", false, nil, err
		}
		entries = append(entries, entry.Entry{Kind: KindStageChanged, Facts: map[string]any{
			"key": cur.Key, "field": "production_like", "weaker": weaker, "affected": affected, "names": names,
		}})
		pl = *c.ProductionLike
	}
	return label, pl, entries, nil
}

// allowStageLoosening refuses a change of a tier that makes the environments in it less protected: for production, whoever asks, and for
// another tier with environments in it, unless the one who asks holds delivery.protect.
func (r *Records) allowStageLoosening(ctx context.Context, u *work.Unit, key string, weaker bool, affected int64) error {
	switch {
	case !weaker:
		return nil
	case key == StageProduction:
		return errProductionAlways()
	case affected > 0:
		return r.needProtect(ctx, u, fmt.Sprintf("making the tier %q not production-like, which touches %d environments,", key, affected))
	}
	return nil
}

// lockedStage locks the tier of a key for a change and checks the version it was read at.
func lockedStage(ctx context.Context, q *deliverydb.Queries, org uuid.UUID, key string, version int64) (deliverydb.DeliveryStage, error) {
	cur, err := q.LockStage(ctx, deliverydb.LockStageParams{OrgID: org, Key: key})
	switch {
	case tenancy.IsNoRows(err):
		return cur, ErrNotFound
	case err != nil:
		return cur, err
	case cur.Version != version:
		return cur, ErrVersion
	}
	return cur, nil
}

// affectedBy counts the environments in a tier and names the first of them, in the bound an entry's fact has.
func (*Records) affectedBy(ctx context.Context, q *deliverydb.Queries, org uuid.UUID, key string) (int64, string, error) {
	n, err := q.CountEnvironmentsOfStage(ctx, deliverydb.CountEnvironmentsOfStageParams{OrgID: org, Stage: key})
	if err != nil || n == 0 {
		return n, "", err
	}
	rows, err := q.EnvironmentsOfStage(ctx, deliverydb.EnvironmentsOfStageParams{OrgID: org, Stage: key, Most: 20})
	if err != nil {
		return 0, "", err
	}
	return n, clipTo(namesOf(rows), 256), nil
}

// DeleteStage removes a tier no environment names; the environments that name its key would fall back to the built-in meaning, if
// there is one, so the tier of a built-in key may be removed only when none names it either.
func (*Records) DeleteStage(ctx context.Context, u *work.Unit, key string, version int64) error {
	q, org := deliverydb.New(u.Tx()), u.Organization()
	cur, err := lockedStage(ctx, q, org, key, version)
	if err != nil {
		return err
	}
	used, err := q.CountEnvironmentsOfStage(ctx, deliverydb.CountEnvironmentsOfStageParams{OrgID: org, Stage: key})
	if err != nil {
		return err
	}
	if used > 0 {
		return refuse(ErrInUse, fmt.Sprintf("%d environments are in the tier %q: move them to another tier first", used, key))
	}
	if _, err = q.DeleteStage(ctx, deliverydb.DeleteStageParams{OrgID: org, ID: cur.ID}); err != nil {
		return err
	}
	return u.Record(ctx, entry.Entry{Kind: KindStageDeleted, Target: targetOf(TargetStage, cur.ID), Facts: map[string]any{"key": key}})
}
