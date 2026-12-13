package tenancy_test

import (
	"context"
	"encoding/xml"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture/fixturedb"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/walldb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/profile"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

const farewell entry.Kind = "tenancy.test.farewell"

// ownerRows is every row of the Organization in a table, read as the owner login bound to it (row-level security holds the
// owner too, so the read sees that Organization's rows only), as one JSON array.
func ownerRows(t *testing.T, owner *testlib.OwnerAccess, org uuid.UUID, schema, table string) string {
	t.Helper()
	var doc string
	err := owner.Try(t.Context(), func(ctx context.Context, tx data.DBTX) (err error) {
		if err = walldb.New(tx).BindOrganization(ctx, org.String()); err != nil {
			return err
		}
		doc, err = walldb.New(tx).DumpTable(ctx, walldb.DumpTableParams{SchemaName: schema, TableName: table})
		return err
	})
	if err != nil {
		t.Fatalf("read %s.%s as the owner: %v", schema, table, err)
	}
	var row struct {
		Dump string `xml:"dump"`
	}
	if err = xml.Unmarshal([]byte(doc), &row); err != nil {
		t.Fatal(err)
	}
	return row.Dump
}

// deletion is what a test of deletion works with: the cell, its recorder, the keys of the Organizations (the cell's first
// participant), their profiles, and the owner's access to the same database.
type deletion struct {
	cell     *admin.Cell
	rec      *records.Recorder
	keys     *crypt.Service
	profiles *profile.Profiles
	owner    *testlib.OwnerAccess
}

// leave makes an Organization with its keys, a sealed name, a widget and an entry in its ledger, recorded in the transaction
// that made the widget.
func (d *deletion) leave(t *testing.T, slug string) tenancy.Scope {
	t.Helper()
	org, err := d.cell.Create(t.Context(), admin.CreateParams{Slug: slug})
	if err != nil {
		t.Fatal(err)
	}
	scope := admin.OrgScope(org)
	crypttest.Provision(t, d.keys, scope)
	who := entry.WithActor(t.Context(), entry.Actor{Kind: entry.ActorSystem, Via: entry.ViaJob})
	err = tenancy.InOrg(who, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		if perr := d.profiles.SetName(ctx, tx, scope, "Leaving soon"); perr != nil {
			return perr
		}
		id := uuid.Must(uuid.NewV7())
		if _, werr := fixturedb.New(tx).CreateWidget(ctx, fixturedb.CreateWidgetParams{OrgID: org.ID(), ID: id, Name: "w"}); werr != nil {
			return werr
		}
		return d.rec.Record(ctx, tx, scope, entry.Entry{Kind: farewell, Target: entry.Ref{Kind: "fixture.widget", ID: id}})
	})
	if err != nil {
		t.Fatal(err)
	}
	return scope
}

// deletionWorld is a cell with an erase pool (or none) and the key service as its first participant, a recorder, the profiles
// and the owner's access to the same database.
func deletionWorld(t *testing.T, withErase bool) *deletion {
	t.Helper()
	appURL := testlib.DatabaseURL(t, fixture.Source())
	pool, err := data.Open(t.Context(), data.Config{URL: appURL, LockTimeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	keys := crypttest.New(t)
	profiles, err := profile.New(keys)
	if err != nil {
		t.Fatal(err)
	}
	cfg := admin.Config{Name: "c1", Pool: pool, Clock: clock.NewFake(time.Date(2026, 12, 12, 1, 2, 3, 0, time.UTC)), Participants: []tenancy.Participant{keys.Participant()}}
	if withErase {
		erase, eerr := data.OpenErase(t.Context(), data.Config{URL: testlib.EraseURL(t, appURL), LockTimeout: time.Second}, testlib.EraseLogin)
		if eerr != nil {
			t.Fatal(eerr)
		}
		t.Cleanup(erase.Close)
		cfg.ErasePool = erase
	}
	cell, err := admin.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	reg := entry.NewRegistry()
	if err = reg.Declare("tenancy", entry.Spec{Kind: farewell, Explain: "An Organization said goodbye."}); err != nil {
		t.Fatal(err)
	}
	rec, err := records.New(t.Context(), reg, func(ctx context.Context, fn func(context.Context, tenancy.Tx) error) error {
		return admin.Housekeep(ctx, cell, fn)
	}, entry.WithClock(cfg.Clock))
	if err != nil {
		t.Fatal(err)
	}
	return &deletion{cell: cell, rec: rec, keys: keys, profiles: profiles, owner: testlib.OwnerAccessTo(t.Context(), t, appURL)}
}

// sweepAll sweeps the Organization until its deletion is finished.
func sweepAll(t *testing.T, cell *admin.Cell, id uuid.UUID) error {
	t.Helper()
	for {
		res, err := cell.Sweep(t.Context(), id, admin.SweepOptions{})
		if err != nil || res.Done {
			return err
		}
	}
}

// A deleted Organization holds no row in any table, its ledger included: the sweep destroys its keys first, then erases the
// rest, and deletes the ledger on the erase login, last, which needs no key. Another Organization's ledger and keys are
// untouched, and the installation's trail keeps the record that the deletion ended.
func TestADeletedOrganizationHoldsNoRow(t *testing.T) {
	d := deletionWorld(t, true)
	cell, owner := d.cell, d.owner
	gone := d.leave(t, "leaving")
	stays := d.leave(t, "staying")
	id := gone.Organization().ID()
	if _, err := cell.BeginDeletion(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	if err := sweepAll(t, cell, id); err != nil {
		t.Fatal(err)
	}
	tables, err := cell.Tables(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	scoped := 0
	for _, tb := range tables {
		if !tb.HasScope {
			continue
		}
		scoped++
		if got := ownerRows(t, owner, id, tb.Schema, tb.Name); got != "[]" {
			t.Errorf("the deleted Organization still holds rows in %s.%s: %s", tb.Schema, tb.Name, got)
		}
	}
	if scoped < 3 {
		t.Fatalf("only %d tables of Organizations were looked at", scoped)
	}
	if got := ownerRows(t, owner, stays.Organization().ID(), "kernel", "record_entries"); got == "[]" {
		t.Error("the sweep of one Organization took another's ledger")
	}
	if got := ownerRows(t, owner, stays.Organization().ID(), "kernel", "org_keys"); got == "[]" {
		t.Error("the sweep of one Organization took another's keys")
	}
	err = tenancy.InOrg(t.Context(), stays, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		_, nerr := d.profiles.Name(ctx, tx, stays)
		return nerr
	})
	if err != nil {
		t.Errorf("the name of the Organization that stays: %v", err)
	}
	trail, err := cell.Trail(t.Context(), uuid.Nil, 500)
	if err != nil {
		t.Fatal(err)
	}
	if last := trail[len(trail)-1]; last.Kind != "organization.end_deletion" || last.SubjectOrg != id {
		t.Errorf("the trail does not end with the deletion of the Organization: %+v", last)
	}
}

// A cell with no erase pool cannot delete the ledger, so it never calls the deletion of an Organization with a ledger
// finished: the sweep stops with an error of its own and the Organization stays being deleted.
func TestASweepWithNoEraseLoginLeavesTheDeletionUnfinished(t *testing.T) {
	d := deletionWorld(t, false)
	cell, owner := d.cell, d.owner
	gone := d.leave(t, "leaving")
	id := gone.Organization().ID()
	if _, err := cell.BeginDeletion(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	if err := sweepAll(t, cell, id); !errors.Is(err, admin.ErrNoErasePool) {
		t.Fatalf("the sweep with no erase pool: %v", err)
	}
	o, err := cell.GetByID(t.Context(), id)
	if err != nil || o.State() != tenancy.Deleting {
		t.Errorf("the Organization is %v (%v), want still being deleted", o.State(), err)
	}
	if got := ownerRows(t, owner, id, "kernel", "record_entries"); got == "[]" {
		t.Error("the ledger went without the erase login")
	}
}
