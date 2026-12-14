package core

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/internal/tenancydb"
)

// Nothing but bookkeeping passes through the door that records nothing: a real change attempted through Housekeep (moving an
// Organization to another state, reserving a word, setting a limit, giving it a value of a setting of a module) is refused by the database, while the bookkeeping it is for (clearing
// expired keys) still runs. The same changes through their own recorded doors are allowed.
func TestHousekeepRefusesEveryChangeThatMustBeRecorded(t *testing.T) {
	c := newCell(t)
	o := mustCreate(t, c, "housekept")
	for name, change := range map[string]func(ctx context.Context, q *tenancydb.Queries) error{
		"a step of state": func(ctx context.Context, q *tenancydb.Queries) error {
			_, err := q.TransitionOrganization(ctx, tenancydb.TransitionOrganizationParams{ID: o.ID(), HomeCell: c.name, ToState: "suspended", FromStates: []string{"active"}})
			return err
		},
		"a reserved word": func(ctx context.Context, q *tenancydb.Queries) error {
			return q.ReserveSlug(ctx, tenancydb.ReserveSlugParams{ID: uuid.Must(uuid.NewV7()), Word: "quietword", Reason: "x"})
		},
		"a limit": func(ctx context.Context, q *tenancydb.Queries) error {
			if _, err := q.BindOrganization(ctx, tenancydb.BindOrganizationParams{ID: o.ID()}); err != nil {
				return err
			}
			_, err := q.SetLimit(ctx, tenancydb.SetLimitParams{OrgID: o.ID(), ID: uuid.Must(uuid.NewV7()), LimitKey: string(LimitRunningJobs), Amount: 7})
			return err
		},
		"a setting of a module": func(ctx context.Context, q *tenancydb.Queries) error {
			if _, err := q.BindOrganization(ctx, tenancydb.BindOrganizationParams{ID: o.ID()}); err != nil {
				return err
			}
			_, err := q.SetModuleSetting(ctx, tenancydb.SetModuleSettingParams{OrgID: o.ID(), ID: uuid.Must(uuid.NewV7()), Module: "notes", Name: "max", Value: "7"})
			return err
		},
	} {
		err := Housekeep(t.Context(), c, func(ctx context.Context, tx data.DBTX) error { return change(ctx, tenancydb.New(tx)) })
		if kind, _, ok := data.Violation(err); !ok || kind != data.PermissionDenied {
			t.Errorf("%s through Housekeep: %v", name, err)
		}
	}
	got, err := c.GetByID(t.Context(), o.ID())
	if err != nil || got.State() != Active {
		t.Errorf("the Organization changed through Housekeep: %+v, %v", got, err)
	}
	if _, err = c.ClearExpiredCreateKeys(t.Context(), 100); err != nil {
		t.Errorf("bookkeeping through Housekeep: %v", err)
	}
	if _, err = c.Suspend(t.Context(), o.ID()); err != nil {
		t.Errorf("a step of state through its own door: %v", err)
	}
}
