package core

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/internal/tenancydb"
)

// Nothing but bookkeeping passes through the door that records nothing: a real change attempted through Housekeep (renaming or
// moving an Organization, reserving a word, setting a limit) is refused by the database, while the bookkeeping it is for (clearing
// expired keys) still runs. The same changes through their own recorded doors are allowed.
func TestHousekeepRefusesEveryChangeThatMustBeRecorded(t *testing.T) {
	c := newCell(t)
	o := mustCreate(t, c, "housekept")
	for name, change := range map[string]func(ctx context.Context, q *tenancydb.Queries) error{
		"a rename": func(ctx context.Context, q *tenancydb.Queries) error {
			_, err := q.RenameOrganization(ctx, tenancydb.RenameOrganizationParams{ID: o.ID(), HomeCell: c.name, Name: "Quietly"})
			return err
		},
		"a step of state": func(ctx context.Context, q *tenancydb.Queries) error {
			_, err := q.TransitionOrganization(ctx, tenancydb.TransitionOrganizationParams{ID: o.ID(), HomeCell: c.name, ToState: "suspended", FromStates: []string{"active"}})
			return err
		},
		"a reserved word": func(ctx context.Context, q *tenancydb.Queries) error {
			return q.ReserveSlug(ctx, tenancydb.ReserveSlugParams{ID: uuid.Must(uuid.NewV7()), Word: "quietword", Reason: "x"})
		},
		"a limit": func(ctx context.Context, q *tenancydb.Queries) error {
			if _, err := q.BindOrganization(ctx, tenancydb.BindOrganizationParams{Setting: data.OrgSetting, ID: o.ID()}); err != nil {
				return err
			}
			_, err := q.SetLimit(ctx, tenancydb.SetLimitParams{OrgID: o.ID(), ID: uuid.Must(uuid.NewV7()), LimitKey: string(LimitRunningJobs), Amount: 7})
			return err
		},
	} {
		err := Housekeep(t.Context(), c, func(ctx context.Context, tx data.DBTX) error { return change(ctx, tenancydb.New(tx)) })
		if kind, _, ok := data.Violation(err); !ok || kind != data.PermissionDenied {
			t.Errorf("%s through Housekeep: %v", name, err)
		}
	}
	got, err := c.GetByID(t.Context(), o.ID())
	if err != nil || got.Name() != o.Name() || got.State() != Active {
		t.Errorf("the Organization changed through Housekeep: %+v, %v", got, err)
	}
	if _, err = c.ClearExpiredCreateKeys(t.Context(), 100); err != nil {
		t.Errorf("bookkeeping through Housekeep: %v", err)
	}
	if _, err = c.Rename(t.Context(), o.ID(), "Openly"); err != nil {
		t.Errorf("a rename through its own door: %v", err)
	}
}
