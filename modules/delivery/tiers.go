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

func tierFromRow(r deliverydb.DeliveryTier) Tier {
	return Tier{ID: r.ID, Key: r.Key, Label: r.Label, ProductionLike: r.ProductionLike, Version: r.Version, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

// CreateTier defines a tier of the unit's Organization. A key of a built-in tier replaces its meaning for the Organization.
func (r *Records) CreateTier(ctx context.Context, u *work.Unit, key, label string, productionLike bool) (Tier, error) {
	if err := firstError(validTierKey(key), validLabel(label)); err != nil {
		return Tier{}, err
	}
	q, org := deliverydb.New(u.Tx()), u.Organization()
	most, err := r.lockQuota(ctx, u, q, "tiers", SettingMaxTiers)
	if err != nil {
		return Tier{}, err
	}
	held, err := q.CountTiers(ctx, org)
	if err != nil {
		return Tier{}, err
	}
	if held >= most {
		return Tier{}, refuse(ErrLimit, fmt.Sprintf("this Organization defines its limit of %d tiers", most))
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Tier{}, err
	}
	row, err := q.CreateTier(ctx, deliverydb.CreateTierParams{OrgID: org, ID: id, Key: key, Label: label, ProductionLike: productionLike})
	if err != nil {
		if tenancy.IsDuplicate(err) {
			return Tier{}, refuse(ErrTaken, fmt.Sprintf("the Organization already defines a tier %q", key))
		}
		return Tier{}, err
	}
	err = u.Record(ctx, entry.Entry{Kind: KindTierCreated, Target: targetOf(TargetTier, id), Facts: map[string]any{"key": key, "production_like": productionLike}})
	return tierFromRow(row), err
}

// FindTier finds a tier the unit's Organization defined.
func (*Records) FindTier(ctx context.Context, u *work.Unit, key string) (Tier, error) {
	row, err := deliverydb.New(u.Tx()).TierByKey(ctx, deliverydb.TierByKeyParams{OrgID: u.Organization(), Key: key})
	if tenancy.IsNoRows(err) {
		return Tier{}, ErrNotFound
	}
	return tierFromRow(row), err
}

// ListTiers reads a page of the tiers the Organization defined, in key order, after the key given (empty for the first page).
func (*Records) ListTiers(ctx context.Context, u *work.Unit, after string, size int32) ([]Tier, error) {
	rows, err := deliverydb.New(u.Tx()).ListTiers(ctx, deliverydb.ListTiersParams{OrgID: u.Organization(), After: after, PageSize: size})
	out := make([]Tier, 0, len(rows))
	for _, row := range rows {
		out = append(out, tierFromRow(row))
	}
	return out, err
}

// TierChange is a change of a tier: each field that is not nil is the new value.
type TierChange struct {
	Label          *string
	ProductionLike *bool
}

// UpdateTier changes a tier, made against version. A change from production-like to not is recorded as weaker.
func (*Records) UpdateTier(ctx context.Context, u *work.Unit, key string, version int64, c TierChange) (Tier, error) {
	q, org := deliverydb.New(u.Tx()), u.Organization()
	cur, err := q.LockTier(ctx, deliverydb.LockTierParams{OrgID: org, Key: key})
	if tenancy.IsNoRows(err) {
		return Tier{}, ErrNotFound
	}
	if err != nil {
		return Tier{}, err
	}
	if cur.Version != version {
		return Tier{}, ErrVersion
	}
	label, pl := cur.Label, cur.ProductionLike
	var entries []entry.Entry
	if c.Label != nil && *c.Label != label {
		if err = validLabel(*c.Label); err != nil {
			return Tier{}, err
		}
		label = *c.Label
		entries = append(entries, entry.Entry{Kind: KindTierChanged, Facts: map[string]any{"key": key, "field": "label", "weaker": false}})
	}
	if c.ProductionLike != nil && *c.ProductionLike != pl {
		entries = append(entries, entry.Entry{Kind: KindTierChanged, Facts: map[string]any{"key": key, "field": "production_like", "weaker": pl && !*c.ProductionLike}})
		pl = *c.ProductionLike
	}
	if len(entries) == 0 {
		return tierFromRow(cur), nil
	}
	row, err := q.UpdateTier(ctx, deliverydb.UpdateTierParams{OrgID: org, ID: cur.ID, Version: version, Label: label, ProductionLike: pl})
	if tenancy.IsNoRows(err) {
		return Tier{}, ErrVersion
	}
	if err != nil {
		return Tier{}, err
	}
	for _, e := range entries {
		e.Target = targetOf(TargetTier, cur.ID)
		if err = u.Record(ctx, e); err != nil {
			return Tier{}, err
		}
	}
	return tierFromRow(row), nil
}

// DeleteTier removes a tier no environment names; the environments that name its key would fall back to the built-in meaning, if
// there is one, so the tier of a built-in key may be removed only when none names it either.
func (*Records) DeleteTier(ctx context.Context, u *work.Unit, key string, version int64) error {
	q, org := deliverydb.New(u.Tx()), u.Organization()
	cur, err := q.LockTier(ctx, deliverydb.LockTierParams{OrgID: org, Key: key})
	if tenancy.IsNoRows(err) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if cur.Version != version {
		return ErrVersion
	}
	used, err := q.CountEnvironmentsOfTier(ctx, deliverydb.CountEnvironmentsOfTierParams{OrgID: org, Tier: key})
	if err != nil {
		return err
	}
	if used > 0 {
		return refuse(ErrInUse, fmt.Sprintf("%d environments are in the tier %q: move them to another tier first", used, key))
	}
	if _, err = q.DeleteTier(ctx, deliverydb.DeleteTierParams{OrgID: org, ID: cur.ID}); err != nil {
		return err
	}
	return u.Record(ctx, entry.Entry{Kind: KindTierDeleted, Target: targetOf(TargetTier, cur.ID), Facts: map[string]any{"key": key}})
}
