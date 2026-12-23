package toggles_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/modulecalls/toggles/togglesdbcalls"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/modules/toggles"
	"github.com/jk-magic-creations/launchway-kernel/modules/toggles/togglesdb"
)

// The module's part in the deletion of an Organization erases its toggles and their states, and leaves another Organization's alone.
func TestTheModuleErasesTheTogglesOfADeletedOrganization(t *testing.T) {
	s := newServer(t)
	made := s.make(t, "checkout-redesign", "", "boolean", "")
	read := s.status(t, 200, "read", "GET", "/toggles/checkout-redesign/environments/dev", "")
	s.status(t, 200, "set", "PUT", "/toggles/checkout-redesign/environments/dev", rolloutState, "If-Match", read.etag)
	gone := s.make(t, "removed-before", "", "boolean", "")
	gone = s.status(t, 200, "archive one", "POST", "/toggles/removed-before/archive", "{}", "If-Match", gone.etag)
	s.status(t, 204, "remove it, which keeps its key", "DELETE", "/toggles/removed-before", "", "If-Match", gone.etag)
	if got := s.callAs(t, "owner", "globex", "POST", "/toggles", `{"key":"keep-me","type":"boolean"}`); got.status != 201 {
		t.Fatalf("globex: %v", got.body)
	}
	op := actortest.Operator(t.Context(), uuid.New(), uuid.New())
	id := s.acme.Organization().ID()
	if _, err := s.cell.BeginDeletion(op, id); err != nil {
		t.Fatal(err)
	}
	for range 10 {
		done, err := wall.SweepBatches(op, s.cell, id, 0)
		if err != nil {
			t.Fatal(err)
		}
		if done {
			if made.status != 201 {
				t.Errorf("the toggle was made: %d", made.status)
			}
			if got := s.callAs(t, "owner", "globex", "GET", "/toggles/keep-me", ""); got.status != 200 {
				t.Errorf("another Organization's toggle after the deletion: %d %v", got.status, got.body)
			}
			return
		}
	}
	t.Error("the deletion did not end")
}

// The module's tables are behind the wall: the suite runs every query of the module and finds no row of one Organization through another.
func TestTheWallSuitePassesTheTogglesModule(t *testing.T) {
	m := toggles.Module{}.Manifest().Migrations
	wall.Run(t, wall.Module[togglesdb.Queries]{
		Name:       toggles.Name,
		Migrations: wall.Migrations{FS: m.FS, Dir: m.Dir},
		New:        func(tx tenancy.Tx) *togglesdb.Queries { return togglesdb.New(tx) },
		Calls:      togglesdbcalls.Calls(),
		Tune: func(_ string, params any) {
			// The values the tables' checks hold a row to; the suite's own values are not ones a toggle can have.
			switch p := params.(type) {
			case *togglesdb.InsertToggleParams:
				p.Key, p.ValueType, p.Kind, p.Salt, p.CreatedByKind = "tuned", "boolean", "release", "salt", "person"
			case *togglesdb.GetToggleByKeyParams:
				p.Key = "tuned"
			case *togglesdb.LockToggleByKeyParams:
				p.Key = "tuned"
			case *togglesdb.InsertStateParams:
				p.Environment, p.ChangedByKind, p.PrerequisiteKeys, p.Body = "dev", "person", []string{}, []byte(`{}`)
			case *togglesdb.UpdateStateParams:
				p.Environment, p.ChangedByKind, p.PrerequisiteKeys, p.Body = "dev", "person", []string{}, []byte(`{}`)
			case *togglesdb.EnsureQuotaLockParams:
				p.Kind = "toggles"
			case *togglesdb.LockQuotaParams:
				p.Kind = "toggles"
			case *togglesdb.KeepRemovedKeyParams:
				p.Key = "tuned"
			}
		},
		Seed: seedToggles,
	})
}

// seedToggles gives an Organization a row of every table of the module.
func seedToggles(ctx context.Context, q *togglesdb.Queries, org uuid.UUID, _ string) error {
	if _, err := q.EnsureQuotaLock(ctx, togglesdb.EnsureQuotaLockParams{OrgID: org, ID: uuid.New(), Kind: "toggles"}); err != nil {
		return err
	}
	for _, key := range []string{"first", "second"} {
		id, err := uuid.NewV7()
		if err == nil {
			_, err = q.KeepRemovedKey(ctx, togglesdb.KeepRemovedKeyParams{OrgID: org, ID: uuid.New(), ProjectID: uuid.New(), Key: key})
		}
		if err == nil {
			_, err = q.InsertToggle(ctx, togglesdb.InsertToggleParams{OrgID: org, ID: id, ProjectID: uuid.New(), Key: key, ValueType: "boolean", Kind: "release", Salt: "salt",
				CreatedByKind: "person", CreatedBy: uuid.New(), Now: time.Now()})
		}
		stateID := uuid.Nil
		if err == nil {
			stateID, err = uuid.NewV7()
		}
		if err == nil {
			seed := togglesdb.InsertStateParams{OrgID: org, ID: stateID, ToggleID: id, EnvironmentID: uuid.New(), Environment: "dev", IsEnabled: false, PrerequisiteKeys: []string{},
				ChangedByKind: "person", ChangedBy: uuid.New(), Now: time.Now()}
			seed.Body = []byte(`{}`)
			_, err = q.InsertState(ctx, seed)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// envelope is bytes in the shape of a sealed value (a version byte and enough bytes for the envelope), which the table's check holds a row
// of the suite to; the suite does not open it.
