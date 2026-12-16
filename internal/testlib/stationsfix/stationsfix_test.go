package stationsfix_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/stationsfix"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// A Station joined through the identity part is the Station the identity part's check accepts, on the key version the token reference
// names, and its claim gives the item it was queued with.
func TestAJoinedStationIsAcceptedAndClaimsItsItem(t *testing.T) {
	cell, _ := wall.NewCellWith(t, wall.Pool{})
	keys := crypttest.New(t)
	scope := wall.NewOrganization(t, cell, "acme")
	crypttest.Provision(t, keys, scope)
	fx := stationsfix.New(t, cell, keys, scope, nil)
	pool, st := fx.Provision(t)
	if st.Pool != pool {
		t.Fatalf("the Station's pool %v, want %v", st.Pool, pool)
	}
	if err := wall.InOrg(t.Context(), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		return access.HoldStation(ctx, tx, scope, st.ID, st.TokenRef)
	}); err != nil {
		t.Fatalf("the identity part refuses the Station on its first key version: %v", err)
	}
	subject := uuid.New()
	item, fence := fx.Claim(t, st, "test.step", subject, nil)
	if item == uuid.Nil || fence != 1 {
		t.Fatalf("claimed item %v with fence %d", item, fence)
	}
}
