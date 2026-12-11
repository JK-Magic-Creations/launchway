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

func TestTheRulesOfNamesAndStatesAreOfferedByTheAdminPackage(t *testing.T) {
	if !admin.CanStep(tenancy.Active, tenancy.Suspended) || len(admin.States()) != 4 {
		t.Error("the line of states")
	}
	if admin.ValidateSlug("Bad Slug") == nil || admin.ValidateName(" ") == nil {
		t.Error("an invalid slug or name was accepted")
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
	org, err := cell.Create(t.Context(), admin.CreateParams{Slug: "operator-one", Name: "One"})
	if err != nil {
		t.Fatal(err)
	}
	var seen int
	err = admin.Global(t.Context(), cell, "test.admin", func(context.Context, data.DBTX) error { seen++; return nil })
	if err != nil || seen != 1 {
		t.Errorf("global work: %d, %v", seen, err)
	}
	var out admin.Outbox = cell
	seen = 0
	if err = admin.ReadGlobal(t.Context(), cell, func(context.Context, data.DBTX) error { seen++; return nil }); err != nil || seen != 1 {
		t.Errorf("read-only global work: %d, %v", seen, err)
	}
	got, err := out.Pending(t.Context(), uuid.Nil, 100)
	if err != nil || len(got) < 2 || got[len(got)-1].Reason != "test.admin" {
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
