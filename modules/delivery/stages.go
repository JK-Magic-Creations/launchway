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

// CreateStage defines a tier of the unit's Organization. A key of a built-in tier replaces its meaning for the Organization.
func (r *Records) CreateStage(ctx context.Context, u *work.Unit, key, label string, productionLike bool) (Stage, error) {
	if err := firstError(validStageKey(key), validLabel(label)); err != nil {
		return Stage{}, err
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
	err = u.Record(ctx, entry.Entry{Kind: KindStageCreated, Target: targetOf(TargetStage, id), Facts: map[string]any{"key": key, "production_like": productionLike}})
	return stageFromRow(row), err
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

// UpdateStage changes a tier, made against version. A change from production-like to not is recorded as weaker.
func (*Records) UpdateStage(ctx context.Context, u *work.Unit, key string, version int64, c StageChange) (Stage, error) {
	q, org := deliverydb.New(u.Tx()), u.Organization()
	cur, err := q.LockStage(ctx, deliverydb.LockStageParams{OrgID: org, Key: key})
	if tenancy.IsNoRows(err) {
		return Stage{}, ErrNotFound
	}
	if err != nil {
		return Stage{}, err
	}
	if cur.Version != version {
		return Stage{}, ErrVersion
	}
	label, pl := cur.Label, cur.IsProductionLike
	var entries []entry.Entry
	if c.Label != nil && *c.Label != label {
		if err = validLabel(*c.Label); err != nil {
			return Stage{}, err
		}
		label = *c.Label
		entries = append(entries, entry.Entry{Kind: KindStageChanged, Facts: map[string]any{"key": key, "field": "label", "weaker": false}})
	}
	if c.ProductionLike != nil && *c.ProductionLike != pl {
		entries = append(entries, entry.Entry{Kind: KindStageChanged, Facts: map[string]any{"key": key, "field": "production_like", "weaker": pl && !*c.ProductionLike}})
		pl = *c.ProductionLike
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
	return stageFromRow(row), nil
}

// DeleteStage removes a tier no environment names; the environments that name its key would fall back to the built-in meaning, if
// there is one, so the tier of a built-in key may be removed only when none names it either.
func (*Records) DeleteStage(ctx context.Context, u *work.Unit, key string, version int64) error {
	q, org := deliverydb.New(u.Tx()), u.Organization()
	cur, err := q.LockStage(ctx, deliverydb.LockStageParams{OrgID: org, Key: key})
	if tenancy.IsNoRows(err) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if cur.Version != version {
		return ErrVersion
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
