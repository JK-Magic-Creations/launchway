package tenancy_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture/fixturedb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

// The door of the reports reads one Organization and nothing of another, also when the other is asked for by its id, and PostgreSQL refuses
// what would be written through it. The write is a good one: InOrg makes it.
func TestReadOrgReadsOneOrganizationAndWritesNothing(t *testing.T) {
	cell, org := world(t)
	other, err := cell.Create(t.Context(), admin.CreateParams{Slug: "other"})
	if err != nil {
		t.Fatal(err)
	}
	mine, theirs := admin.OrgScope(org), admin.OrgScope(other)
	for scope, name := range map[tenancy.Scope]string{mine: "mine", theirs: "theirs"} {
		if err = tenancy.InOrg(t.Context(), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			return widget(ctx, fixturedb.New(tx), scope, name)
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err = tenancy.ReadOrg(t.Context(), mine, func(ctx context.Context, tx tenancy.Tx) error {
		q := fixturedb.New(tx)
		if n := widgets(ctx, t, q); n != 1 {
			t.Errorf("%d widgets are seen, want the one of the Organization", n)
		}
		for id, want := range map[uuid.UUID]int{org.ID(): 1, other.ID(): 0} {
			if got, lerr := q.ListWidgets(ctx, id); lerr != nil || len(got) != want {
				t.Errorf("asked for %s: %d widgets, want %d: %v", id, len(got), want, lerr)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	err = tenancy.ReadOrg(t.Context(), mine, func(ctx context.Context, tx tenancy.Tx) error {
		return widget(ctx, fixturedb.New(tx), mine, "written")
	})
	if !errors.Is(err, data.ErrReadOnly) {
		t.Errorf("a write: %v, want PostgreSQL's refusal", err)
	}
	if err = tenancy.ReadOrg(t.Context(), tenancy.Scope{}, func(context.Context, tenancy.Tx) error { return nil }); !errors.Is(err, tenancy.ErrNoScope) {
		t.Errorf("no scope: %v", err)
	}
	within := func(ctx context.Context, _ tenancy.Tx) error {
		return tenancy.ReadOrg(ctx, theirs, func(context.Context, tenancy.Tx) error { return nil })
	}
	if err = tenancy.ReadOrg(t.Context(), mine, within); !errors.Is(err, tenancy.ErrNested) {
		t.Errorf("another Organization inside: %v", err)
	}
}
