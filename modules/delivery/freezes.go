package delivery

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/delivery/deliverydb"
)

// MaxFreezeSpan is the longest a freeze may last.
const MaxFreezeSpan = 366 * 24 * time.Hour

// maxInForce is the most freezes read for one admission: more than that cannot be open at once, as the setting bounds them.
const maxInForce = 5000

func freezeFromRow(r deliverydb.DeliveryFreeze) Freeze {
	f := Freeze{ID: r.ID, Environment: r.EnvironmentName, Reason: r.Reason, StartsAt: r.StartsAt, EndsAt: r.EndsAt, LiftedAt: r.LiftedAt,
		EnvironmentDeletedAt: r.EnvironmentDeletedAt, CreatedAt: r.CreatedAt}
	if r.EnvironmentID != nil {
		f.EnvironmentID = *r.EnvironmentID
	}
	return f
}

// NewFreeze is what a freeze is made with. An empty Environment freezes every environment of the Organization.
type NewFreeze struct {
	Environment string
	Reason      string
	StartsAt    time.Time
	EndsAt      time.Time
}

// CreateFreeze sets a freeze and records it. It must end in the future, last at most MaxFreezeSpan, and give a reason.
func (r *Records) CreateFreeze(ctx context.Context, u *work.Unit, in NewFreeze) (Freeze, string, error) {
	now := u.Now()
	switch {
	case strings.TrimSpace(in.Reason) == "" || len(in.Reason) > reasonBound:
		return Freeze{}, "", refuse(ErrInvalid, fmt.Sprintf("a freeze has a reason of 1 to %d characters", reasonBound))
	case !in.EndsAt.After(in.StartsAt):
		return Freeze{}, "", refuse(ErrInvalid, "a freeze ends after it starts")
	case !in.EndsAt.After(now):
		return Freeze{}, "", refuse(ErrInvalid, "a freeze ends in the future")
	case in.EndsAt.Sub(in.StartsAt) > MaxFreezeSpan:
		return Freeze{}, "", refuse(ErrInvalid, "a freeze lasts at most a year: set another when it ends")
	}
	q, org := deliverydb.New(u.Tx()), u.Organization()
	var env *uuid.UUID
	envName := ""
	if in.Environment != "" {
		e, err := r.Find(ctx, u, in.Environment)
		if err != nil {
			return Freeze{}, "", err
		}
		env, envName = &e.ID, e.Name
	}
	most, err := r.lockQuota(ctx, u, q, "freezes", SettingMaxFreezes)
	if err != nil {
		return Freeze{}, "", err
	}
	held, err := q.CountOpenFreezes(ctx, deliverydb.CountOpenFreezesParams{OrgID: org, At: now})
	if err != nil {
		return Freeze{}, "", err
	}
	if held >= most {
		return Freeze{}, "", refuse(ErrLimit, fmt.Sprintf("this Organization holds its limit of %d freezes that have not ended", most))
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Freeze{}, "", err
	}
	row, err := q.CreateFreeze(ctx, deliverydb.CreateFreezeParams{OrgID: org, ID: id, EnvironmentID: env, EnvironmentName: envName, Reason: in.Reason, StartsAt: in.StartsAt, EndsAt: in.EndsAt})
	if err != nil {
		return Freeze{}, "", err
	}
	err = u.Record(ctx, entry.Entry{Kind: KindFreezeCreated, Target: targetOf(TargetFreeze, id), Facts: map[string]any{
		"environment": in.Environment, "starts_at": in.StartsAt.UTC(), "ends_at": in.EndsAt.UTC(),
	}})
	return freezeFromRow(row), in.Environment, err
}

// LiftFreeze ends a freeze that has not ended, now. A freeze that is over or already lifted is refused.
func (*Records) LiftFreeze(ctx context.Context, u *work.Unit, id uuid.UUID) (Freeze, error) {
	q, org := deliverydb.New(u.Tx()), u.Organization()
	cur, err := q.LockFreeze(ctx, deliverydb.LockFreezeParams{OrgID: org, ID: id})
	if tenancy.IsNoRows(err) {
		return Freeze{}, ErrNotFound
	}
	if err != nil {
		return Freeze{}, err
	}
	now := u.Now()
	if cur.LiftedAt != nil || cur.EnvironmentDeletedAt != nil || !cur.EndsAt.After(now) {
		return Freeze{}, refuse(ErrOver, "the freeze has ended or was lifted already")
	}
	row, err := q.LiftFreeze(ctx, deliverydb.LiftFreezeParams{At: now, OrgID: org, ID: id})
	if err != nil {
		return Freeze{}, err
	}
	err = u.Record(ctx, entry.Entry{Kind: KindFreezeLifted, Target: targetOf(TargetFreeze, id), Facts: map[string]any{"environment": cur.EnvironmentName}})
	return freezeFromRow(row), err
}

// FreezeCursor is where a page of freezes ends: the end and id of the last one seen.
type FreezeCursor struct {
	End time.Time
	ID  uuid.UUID
}

// FirstFreezePage is the cursor of the first page: after the latest end there can be.
func FirstFreezePage() FreezeCursor {
	return FreezeCursor{End: time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC), ID: uuid.Max}
}

// ListFreezes reads a page of the freezes, newest end first. An environment name lists its own and the Organization-wide ones; empty
// lists all. When current is true only the freezes that have not ended or been lifted are listed.
func (r *Records) ListFreezes(ctx context.Context, u *work.Unit, environment string, current bool, after FreezeCursor, size int32) ([]Freeze, error) {
	var env *uuid.UUID
	if environment != "" {
		e, err := r.Find(ctx, u, environment)
		if err != nil {
			return nil, err
		}
		env = &e.ID
	}
	var at *time.Time
	if current {
		now := u.Now()
		at = &now
	}
	rows, err := deliverydb.New(u.Tx()).ListFreezes(ctx, deliverydb.ListFreezesParams{
		OrgID: u.Organization(), EnvironmentID: env, CurrentAt: at, AfterEnd: after.End, AfterID: after.ID, PageSize: size,
	})
	out := make([]Freeze, 0, len(rows))
	for _, row := range rows {
		out = append(out, freezeFromRow(row))
	}
	return out, err
}

// Check says whether a launch to the environment of a name may go at a time (the unit's time when at is the zero time), for a purpose
// (launch or rollback), reading the freezes in force. It writes nothing.
func (r *Records) Check(ctx context.Context, u *work.Unit, name string, at time.Time, purpose string) (Environment, Effective, Admission, error) {
	e, err := r.Find(ctx, u, name)
	if err != nil {
		return Environment{}, Effective{}, Admission{}, err
	}
	pl, err := r.Meaning(ctx, u, e)
	if err != nil {
		return Environment{}, Effective{}, Admission{}, err
	}
	if at.IsZero() {
		at = u.Now()
	}
	rows, err := deliverydb.New(u.Tx()).FreezesInForce(ctx, deliverydb.FreezesInForceParams{OrgID: u.Organization(), EnvironmentID: &e.ID, At: at, Most: maxInForce})
	if err != nil {
		return Environment{}, Effective{}, Admission{}, err
	}
	freezes := make([]Freeze, 0, len(rows))
	for _, row := range rows {
		freezes = append(freezes, freezeFromRow(row))
	}
	orgChange, err := r.changeDefault(ctx, deliverydb.New(u.Tx()), u.Organization())
	if err != nil {
		return Environment{}, Effective{}, Admission{}, err
	}
	return e, EffectiveOf(e, pl, orgChange), Admit(e, freezes, at, purpose), nil
}

func isNotFound(err error) bool { return errors.Is(err, ErrNotFound) }
