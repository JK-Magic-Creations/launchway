package ping

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/modulecalls/ping/pingdbcalls"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/moduletest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/stationsfix"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/ping/pingdb"
)

// tables are the module's migrations in the form of the wall suite.
func tables() wall.Migrations {
	m := Module{}.Manifest().Migrations
	return wall.Migrations{FS: m.FS, Dir: m.Dir}
}

// world is the module loaded and started as the server does it, in a cell with its tables and one Organization.
type world struct {
	cell  *wall.Cell
	scope tenancy.Scope
	rec   *recordtest.MemoryRecorder
	units worktest.Units
	echo  echoer
	// stations makes the Stations of the Organization: a pool and joined Stations, through the identity part.
	stations *stationsfix.Fixture
}

func newWorld(t *testing.T) *world {
	t.Helper()
	started := moduletest.Start(t, Module{})
	keys := crypttest.New(t)
	participants := append([]tenancy.Participant{keys.Participant()}, started.Set.Participants(clock.NewFake(time.Now()))...)
	cell, _ := wall.NewCellWith(t, wall.Pool{Participants: participants, Settings: started.Set}, wall.SourceOf(Name, tables()))
	scope := wall.NewOrganization(t, cell, "acme")
	crypttest.Provision(t, keys, scope)
	rec := recordtest.Memory()
	if err := started.Set.DeclareKinds(rec.Registry()); err != nil {
		t.Fatal(err)
	}
	return &world{cell: cell, scope: scope, rec: rec, units: worktest.Units{Module: Name, Recorder: rec, Checker: wall.Checker(t, cell)},
		echo: echoer{settings: started.Set.Settings(Name)}, stations: stationsfix.New(t, cell, keys, scope, map[string]string{KindStationEcho: Name})}
}

// An echo keeps its length and its time, never its message, and records the change in the same unit: the row and the entry
// commit together.
func TestAnEchoKeepsItsLengthAndRecordsIt(t *testing.T) {
	w := newWorld(t)
	var id uuid.UUID
	err := w.units.Do(t.Context(), w.scope, false, func(ctx context.Context, u *work.Unit) error {
		out, echoErr := w.echo.echo(ctx, &api.OrgCall{Call: &api.Call{Principal: api.Principal{ID: user7}}, Unit: u}, EchoRequest{Message: "héllo"})
		if echoErr != nil || out.Message != "héllo" {
			t.Errorf("echo: %+v, %v", out, echoErr)
		}
		id, echoErr = uuid.Parse(out.ID)
		return echoErr
	})
	if err != nil {
		t.Fatal(err)
	}
	err = w.units.Do(t.Context(), w.scope, true, func(ctx context.Context, u *work.Unit) error {
		row, getErr := pingdb.New(u.Tx()).GetEcho(ctx, pingdb.GetEchoParams{OrgID: u.Organization(), ID: id})
		if getErr != nil || row.MessageLength != 5 || row.EchoedAt.IsZero() {
			t.Errorf("the row of the echo: %+v, %v", row, getErr)
		}
		return getErr
	})
	if err != nil {
		t.Fatal(err)
	}
	rows := w.rec.Entries()
	if len(rows) != 1 || rows[0].Kind != KindEchoed || rows[0].Target.ID != id {
		t.Fatalf("the entries: %+v", rows)
	}
	var facts map[string]any
	if err = json.Unmarshal(rows[0].Facts, &facts); err != nil || facts["length"] != float64(5) {
		t.Errorf("the facts of the entry: %s, %v", rows[0].Facts, err)
	}
}

// The module's part in the deletion of an Organization erases its echoes, in batches, and never refuses; the Organization's own
// values of the module's settings go with its other rows.
func TestTheModuleErasesTheEchoesOfADeletedOrganization(t *testing.T) {
	w := newWorld(t)
	if err := w.cell.SetModuleSetting(t.Context(), w.scope.Organization(), Name, SettingMaxMessage, "9"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if err := w.units.Do(t.Context(), w.scope, false, func(ctx context.Context, u *work.Unit) error {
			_, err := w.echo.echo(ctx, &api.OrgCall{Call: &api.Call{Principal: api.Principal{ID: user7}}, Unit: u}, EchoRequest{Message: "goes"})
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	op := actortest.Operator(t.Context(), uuid.New(), uuid.New())
	id := w.scope.Organization().ID()
	if _, err := w.cell.BeginDeletion(op, id); err != nil {
		t.Fatal(err)
	}
	for range 10 {
		done, err := wall.SweepBatches(op, w.cell, id, 0)
		if err != nil {
			t.Fatal(err)
		}
		if done {
			return
		}
	}
	t.Error("the deletion did not end")
}

// The module's table is behind the wall: the suite runs every query of the module and finds no row of one Organization through
// another.
func TestTheWallSuitePassesThePingModule(t *testing.T) {
	wall.Run(t, wall.Module[pingdb.Queries]{
		Name:       Name,
		Migrations: tables(),
		New:        func(tx tenancy.Tx) *pingdb.Queries { return pingdb.New(tx) },
		Calls:      pingdbcalls.Calls(),
		Seed: func(ctx context.Context, q *pingdb.Queries, org uuid.UUID, _ string) error {
			for n := range 2 {
				id, err := uuid.NewV7()
				if err == nil {
					err = q.AddEcho(ctx, pingdb.AddEchoParams{OrgID: org, ID: id, MessageLength: int32(n)})
				}
				if err != nil {
					return err
				}
			}
			id, err := uuid.NewV7()
			if err == nil {
				err = q.AddStationEcho(ctx, pingdb.AddStationEchoParams{OrgID: org, ID: id, PoolID: uuid.New()})
			}
			return err
		},
	})
}
