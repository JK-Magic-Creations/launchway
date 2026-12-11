package admin_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

func TestACellNeedsAPoolARecorderAndAName(t *testing.T) {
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
	rec := &admin.MemoryRecorder{}
	cell, err := admin.New(admin.Config{Name: "c1", Pool: pool, Recorder: rec})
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
	if got := rec.Events(); got[len(got)-1].Phase != admin.Ended || got[len(got)-2].Phase != admin.Began {
		t.Errorf("the events of global work: %+v", got)
	}
	if admin.OrgScope(org).Organization().ID() != org.ID() {
		t.Error("the scope is not the Organization's")
	}
	page, err := cell.List(t.Context(), admin.ListParams{PageSize: admin.DefaultPageSize})
	if err != nil || len(page.Items) != 1 || admin.MaxPageSize < admin.DefaultPageSize {
		t.Errorf("the list: %+v, %v", page, err)
	}
}
