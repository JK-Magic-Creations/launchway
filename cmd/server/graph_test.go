package main

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// The door of the graph's own records opens a transaction bound to the Organization it is asked for, with the scope of that
// Organization, and refuses one that does not exist.
func TestTheGraphsDoorOpensATransactionOnTheOrganizationAskedFor(t *testing.T) {
	cell, _ := wall.NewCellAt(t)
	scope := wall.NewOrganization(t, cell, "acme")
	door := cellDoor{cell: cell}
	var got uuid.UUID
	err := door.Org(t.Context(), scope.Organization().ID(), true, func(ctx context.Context, tx tenancy.Tx, s tenancy.Scope) error {
		got = s.Organization().ID()
		var one int
		return tx.QueryRow(ctx, "SELECT 1").Scan(&one)
	})
	if err != nil || got != scope.Organization().ID() {
		t.Fatalf("the Organization asked for: %v, scope of %v", err, got)
	}
	if err = door.Org(t.Context(), uuid.New(), true, func(context.Context, tenancy.Tx, tenancy.Scope) error { return nil }); err == nil {
		t.Fatal("an Organization that does not exist was opened")
	}
	boom := errors.New("the function failed")
	if err = door.Org(t.Context(), scope.Organization().ID(), false, func(context.Context, tenancy.Tx, tenancy.Scope) error { return boom }); !errors.Is(err, boom) {
		t.Fatalf("the error of the function: %v", err)
	}
}
