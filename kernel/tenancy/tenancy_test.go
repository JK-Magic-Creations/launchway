package tenancy_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture/fixturedb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

func world(t *testing.T) (*admin.Cell, tenancy.Organization) {
	t.Helper()
	pool, err := data.Open(t.Context(), data.Config{URL: testlib.DatabaseURL(t, fixture.Source()), LockTimeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	cell, err := admin.New(admin.Config{Name: "c1", Pool: pool, Clock: clock.NewFake(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))})
	if err != nil {
		t.Fatal(err)
	}
	org, err := cell.Create(t.Context(), admin.CreateParams{Slug: "facade"})
	if err != nil {
		t.Fatal(err)
	}
	return cell, org
}

// What a module sees: the door, the context mark and the answers about errors, all of them working through the package a
// module imports.
func TestTheDoorAndTheAnswersAboutErrorsWorkThroughThePackageAModuleImports(t *testing.T) {
	_, org := world(t)
	scope := admin.OrgScope(org)
	id := org.ID()
	add := func(name string) error {
		return tenancy.InOrg(tenancy.WithScope(t.Context(), scope), scope, tenancy.Options{Isolation: tenancy.Serializable}, func(ctx context.Context, tx tenancy.Tx) error {
			if got, ok := tenancy.OrganizationIDFromContext(ctx); !ok || got != id {
				t.Errorf("the context names %v, %v", got, ok)
			}
			_, err := fixturedb.New(tx).CreateWidget(ctx, fixturedb.CreateWidgetParams{OrgID: id, ID: id, Name: name})
			return err
		})
	}
	if err := add("w"); err != nil {
		t.Fatal(err)
	}
	err := add("x")
	if !tenancy.IsDuplicate(err) || tenancy.IsRefusedValue(err) || tenancy.IsWallViolation(err) || tenancy.IsNoRows(err) {
		t.Errorf("a repeated id: %v", err)
	}
}

func TestTheLimitsAndTheStatesAreReadThroughThePackageAModuleImports(t *testing.T) {
	cell, org := world(t)
	scope := admin.OrgScope(org)
	for _, key := range tenancy.LimitKeys() {
		var got int64
		err := tenancy.InOrg(t.Context(), scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) (err error) {
			got, err = tenancy.Limit(ctx, tx, scope, key)
			return err
		})
		if err != nil || got != key.Default() {
			t.Errorf("%s: %d, %v", key, got, err)
		}
	}
	if _, err := cell.Suspend(t.Context(), org.ID()); err != nil {
		t.Fatal(err)
	}
	err := tenancy.InOrg(t.Context(), scope, tenancy.Options{}, func(context.Context, tenancy.Tx) error { return nil })
	if !errors.Is(err, tenancy.ErrSuspended) {
		t.Errorf("a write for a suspended Organization: %v", err)
	}
}

func TestTheDoorRefusesWhatIsNotAScope(t *testing.T) {
	err := tenancy.InOrg(t.Context(), tenancy.Scope{}, tenancy.Options{}, func(context.Context, tenancy.Tx) error { return nil })
	if !errors.Is(err, tenancy.ErrNoScope) {
		t.Errorf("a zero scope: %v", err)
	}
}

func TestTheAnswersAboutTheWorkNameTheDataLayersFailures(t *testing.T) {
	cases := []struct {
		name string
		err  error
		is   func(error) bool
	}{
		{"no connection", data.ErrPoolExhausted, tenancy.IsBusy},
		{"a lock that did not come", data.ErrLockTimeout, tenancy.IsBusy},
		{"a caller that left", data.ErrCanceled, tenancy.IsBusy},
		{"a statement that ran too long", data.ErrStatementTimeout, tenancy.IsTimeout},
		{"a deadline", data.ErrDeadline, tenancy.IsTimeout},
		{"retries used up", data.ErrConflict, tenancy.IsConflicting},
		{"a commit that did not answer", data.ErrOutcomeUnknown, tenancy.IsOutcomeUnknown},
	}
	for _, c := range cases {
		if !c.is(c.err) {
			t.Errorf("%s: not recognised", c.name)
		}
		if c.is(errors.New("something else")) {
			t.Errorf("%s: another error was recognised", c.name)
		}
	}
	if tenancy.IsBusy(data.ErrConflict) || tenancy.IsTimeout(data.ErrLockTimeout) {
		t.Error("one kind of failure was taken for another")
	}
}
