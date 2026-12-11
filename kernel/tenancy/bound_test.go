package tenancy_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

// A part that takes a scope with the transaction can ask whether they are the same Organization: its own is accepted, another
// Organization's is ErrWrongOrganization and no scope is ErrNoScope.
func TestBoundToAcceptsTheTransactionsOwnOrganizationAndRefusesAnyOtherScope(t *testing.T) {
	cell, org := world(t)
	other, err := cell.Create(t.Context(), admin.CreateParams{Slug: "other", Name: "Other"})
	if err != nil {
		t.Fatal(err)
	}
	scope := admin.OrgScope(org)
	err = tenancy.InOrg(t.Context(), scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		if got := tenancy.BoundTo(ctx, tx, scope); got != nil {
			t.Errorf("its own scope: %v", got)
		}
		if got := tenancy.BoundTo(ctx, tx, admin.OrgScope(other)); !errors.Is(got, tenancy.ErrWrongOrganization) {
			t.Errorf("another Organization's scope: %v", got)
		}
		if got := tenancy.BoundTo(ctx, tx, tenancy.Scope{}); !errors.Is(got, tenancy.ErrNoScope) {
			t.Errorf("no scope: %v", got)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
