package admin_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

func TestACellNeedsAPool(t *testing.T) {
	if _, err := admin.New(admin.Config{}); !errors.Is(err, admin.ErrNoPool) {
		t.Errorf("no pool: %v", err)
	}
}

func TestTheRulesOfSlugsAndStatesAreOfferedByTheAdminPackage(t *testing.T) {
	if !admin.CanStep(tenancy.Active, tenancy.Suspended) || len(admin.States()) != 4 {
		t.Error("the line of states")
	}
	if admin.ValidateSlug("Bad Slug") == nil {
		t.Error("an invalid slug was accepted")
	}
}

func TestTheOperatorsWorkRunsThroughTheAdminPackage(t *testing.T) {
	pool, err := data.Open(t.Context(), data.Config{URL: testlib.DatabaseURL(t, fixture.Source())})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	cell, err := admin.New(admin.Config{Name: "c1", Pool: pool, Clock: clock.NewFake(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))})
	if err != nil {
		t.Fatal(err)
	}
	org, err := cell.Create(t.Context(), admin.CreateParams{Slug: "operator-one"})
	if err != nil {
		t.Fatal(err)
	}
	var seen int
	err = admin.Global(t.Context(), cell, "test.admin", func(context.Context, data.DBTX) error { seen++; return nil })
	if err != nil || seen != 1 {
		t.Errorf("global work: %d, %v", seen, err)
	}
	seen = 0
	if err = admin.ReadGlobal(t.Context(), cell, func(context.Context, data.DBTX) error { seen++; return nil }); err != nil || seen != 1 {
		t.Errorf("read-only global work: %d, %v", seen, err)
	}
	got, err := cell.Trail(t.Context(), uuid.Nil, 100)
	if err != nil || len(got) < 2 || got[len(got)-1].Kind != "test.admin" {
		t.Errorf("the events of global work: %+v, %v", got, err)
	}
	if admin.OrgScope(org).Organization().ID() != org.ID() {
		t.Error("the scope is not the Organization's")
	}
	page, err := cell.List(t.Context(), admin.ListParams{PageSize: admin.DefaultPageSize})
	if err != nil || len(page.Items) != 1 || admin.MaxPageSize < admin.DefaultPageSize {
		t.Errorf("the list: %+v, %v", page, err)
	}
}

// The kernel's own door writes to an Organization that is active or suspended, where a caller's work may only read, and refuses
// one being deleted.
func TestTheKernelsOwnDoorWritesToASuspendedOrganizationAndNotToADeletedOne(t *testing.T) {
	pool, err := data.Open(t.Context(), data.Config{URL: testlib.DatabaseURL(t, fixture.Source())})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	cell, err := admin.New(admin.Config{Name: "c1", Pool: pool, Clock: clock.NewFake(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))})
	if err != nil {
		t.Fatal(err)
	}
	org, err := cell.Create(t.Context(), admin.CreateParams{Slug: "operated"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = cell.Suspend(t.Context(), org.ID()); err != nil {
		t.Fatal(err)
	}
	scope := admin.OrgScope(org)
	write := func(context.Context, tenancy.Tx) error { return nil }
	if err = tenancy.InOrg(t.Context(), scope, tenancy.Options{}, write); !errors.Is(err, tenancy.ErrSuspended) {
		t.Errorf("a caller's write to a suspended Organization: %v", err)
	}
	if err = admin.Operate(t.Context(), scope, tenancy.Options{}, write); err != nil {
		t.Errorf("the kernel's own write to a suspended Organization: %v", err)
	}
	if _, err = cell.BeginDeletion(t.Context(), org.ID()); err != nil {
		t.Fatal(err)
	}
	if err = admin.Operate(t.Context(), scope, tenancy.Options{}, write); !errors.Is(err, tenancy.ErrGone) {
		t.Errorf("the kernel's own write to an Organization being deleted: %v", err)
	}
	if err = admin.Operate(t.Context(), tenancy.Scope{}, tenancy.Options{}, write); !errors.Is(err, tenancy.ErrNoScope) {
		t.Errorf("no scope: %v", err)
	}
}
