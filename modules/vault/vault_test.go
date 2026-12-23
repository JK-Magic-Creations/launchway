package vault

import (
	"context"
	"errors"
	"io/fs"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/modulecalls/vault/vaultdbcalls"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/moduletest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/vault/rules"
	"github.com/jk-magic-creations/launchway-kernel/modules/vault/vaultdb"
)

func tables() wall.Migrations {
	m := Module{}.Manifest().Migrations
	return wall.Migrations{FS: m.FS, Dir: m.Dir}
}

type world struct {
	cell    *wall.Cell
	scope   tenancy.Scope
	rec     *recordtest.MemoryRecorder
	units   worktest.Units
	records *Records
}

func newWorld(t *testing.T) *world {
	t.Helper()
	clk := clock.NewFake(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	rec := recordtest.Memory()
	set, err := module.Load(Module{})
	if err != nil {
		t.Fatal(err)
	}
	svc, err := projects.New(projects.Config{Recorder: rec, Clock: clk, Kinds: set.ResourceKinds()})
	if err != nil {
		t.Fatal(err)
	}
	deps := moduletest.Deps()
	deps.Projects = svc.Units()
	if deps.Graph, err = moduletest.GraphFor(set); err != nil {
		t.Fatal(err)
	}
	if _, err = set.Start(t.Context(), deps); err != nil {
		t.Fatal(err)
	}
	keys := crypttest.New(t)
	participants := append([]tenancy.Participant{keys.Participant()}, set.Participants(clk)...)
	cell, _ := wall.NewCellWith(t, wall.Pool{Participants: participants, Settings: set}, wall.SourceOf(Name, tables()))
	scope := wall.NewOrganization(t, cell, "acme")
	crypttest.Provision(t, keys, scope)
	if err = set.DeclareKinds(rec.Registry()); err != nil {
		t.Fatal(err)
	}
	if err = projects.DeclareKinds(rec.Registry()); err != nil {
		t.Fatal(err)
	}
	return &world{cell: cell, scope: scope, rec: rec, units: worktest.Units{Module: Name, Recorder: rec, Checker: wall.Checker(t, cell)},
		records: NewRecords(set.Settings(Name))}
}

func (w *world) do(t *testing.T, write bool, fn func(ctx context.Context, u *work.Unit) error) error {
	t.Helper()
	return w.units.Do(actortest.User(t.Context(), uuid.New(), uuid.New()), w.scope, !write, fn)
}

func good() NewEntry {
	return NewEntry{Name: "deploy-token", Use: rules.UseEnv, StoreKind: rules.StoreVault, StoreName: "corp-vault", Key: "apps/payments/deploy", Field: "token", Description: "Deploy token"}
}

// An entry is made, read, listed, changed and removed; each change is recorded with the places and never a value.
func TestAnEntryIsMadeReadChangedAndRemovedAndEachIsRecorded(t *testing.T) {
	w := newWorld(t)
	var made Entry
	if err := w.do(t, true, func(ctx context.Context, u *work.Unit) (err error) {
		made, err = w.records.Create(ctx, u, good())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	w.expectReadable(t, made)
	var err error
	key, same := "apps/payments/deploy-v2", "Deploy token"
	if err = w.do(t, true, func(ctx context.Context, u *work.Unit) error {
		got, cerr := w.records.Change(ctx, u, "deploy-token", Change{Key: &key, Description: &same})
		if cerr != nil || got.Key != key {
			t.Errorf("change: %+v %v", got, cerr)
		}
		// A change that changes nothing writes nothing.
		_, cerr = w.records.Change(ctx, u, "deploy-token", Change{Key: &key})
		return cerr
	}); err != nil {
		t.Fatal(err)
	}
	if err = w.do(t, true, func(ctx context.Context, u *work.Unit) error { return w.records.Remove(ctx, u, "deploy-token") }); err != nil {
		t.Fatal(err)
	}
	w.expectKinds(t)
	err = w.do(t, false, func(ctx context.Context, u *work.Unit) error {
		_, gerr := w.records.Get(ctx, u, "deploy-token")
		if !errors.Is(gerr, ErrNotFound) {
			t.Errorf("a removed entry: %v", gerr)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// expectReadable holds the entry to be read by its name and to be the only one of the list.
func (w *world) expectReadable(t *testing.T, made Entry) {
	t.Helper()
	err := w.do(t, true, func(ctx context.Context, u *work.Unit) error {
		got, err := w.records.Get(ctx, u, "deploy-token")
		if err != nil || got.ID != made.ID || got.Key != "apps/payments/deploy" || got.Use != rules.UseEnv {
			t.Errorf("get: %+v %v", got, err)
		}
		list, err := w.records.List(ctx, u, uuid.Nil, 10)
		if err != nil || len(list) != 1 {
			t.Errorf("list: %v %v", list, err)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// expectKinds holds the ledger to one entry of each kind of the life of an entry, none with text it should not have.
func (w *world) expectKinds(t *testing.T) {
	t.Helper()
	kinds := map[string]int{}
	for _, e := range w.rec.Entries() {
		kinds[string(e.Kind)]++
		if strings.Contains(string(e.Facts), "planted") {
			t.Errorf("a fact holds text it should not: %s", e.Facts)
		}
	}
	if kinds[string(KindEntryCreated)] != 1 || kinds[string(KindEntryChanged)] != 1 || kinds[string(KindEntryRemoved)] != 1 {
		t.Errorf("the entries of the ledger: %v", kinds)
	}
}

// The module refuses what the rules refuse, the platform's own store until it exists, a second entry of a name, and an entry over the
// Organization's limit.
func TestAnEntryTheRulesRefuseIsNotMade(t *testing.T) {
	w := newWorld(t)
	for name, edit := range map[string]func(*NewEntry){
		"a name in upper case": func(e *NewEntry) { e.Name = "Deploy" },
		"a key that climbs":    func(e *NewEntry) { e.Key = "a/../b" },
		"a use that is none":   func(e *NewEntry) { e.Use = "other" },
	} {
		in := good()
		edit(&in)
		err := w.do(t, true, func(ctx context.Context, u *work.Unit) error { _, cerr := w.records.Create(ctx, u, in); return cerr })
		if !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	own := good()
	own.StoreKind = rules.StoreOwn
	if err := w.do(t, true, func(ctx context.Context, u *work.Unit) error { _, cerr := w.records.Create(ctx, u, own); return cerr }); !errors.Is(err, ErrOwnStore) {
		t.Errorf("the platform's own store: %v", err)
	}
	if err := w.do(t, true, func(ctx context.Context, u *work.Unit) error {
		_, cerr := w.records.Create(ctx, u, good())
		return cerr
	}); err != nil {
		t.Fatal(err)
	}
	if err := w.do(t, true, func(ctx context.Context, u *work.Unit) error {
		_, cerr := w.records.Create(ctx, u, good())
		return cerr
	}); !errors.Is(err, ErrTaken) {
		t.Errorf("a second entry of the name: %v", err)
	}
	if err := w.cell.SetModuleSetting(t.Context(), w.scope.Organization(), Name, SettingMaxEntries, "1"); err != nil {
		t.Fatal(err)
	}
	second := good()
	second.Name = "other"
	if err := w.do(t, true, func(ctx context.Context, u *work.Unit) error {
		_, cerr := w.records.Create(ctx, u, second)
		return cerr
	}); !errors.Is(err, ErrLimit) {
		t.Errorf("an entry over the limit: %v", err)
	}
}

// The module's part in the deletion of an Organization erases its entries.
func TestTheModuleErasesTheEntriesOfADeletedOrganization(t *testing.T) {
	w := newWorld(t)
	if err := w.do(t, true, func(ctx context.Context, u *work.Unit) error { _, err := w.records.Create(ctx, u, good()); return err }); err != nil {
		t.Fatal(err)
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

// The module's table is behind the wall: the suite runs every query of the module and finds no row of one Organization through another.
func TestTheWallSuitePassesTheVaultModule(t *testing.T) {
	wall.Run(t, wall.Module[vaultdb.Queries]{
		Name:       Name,
		Migrations: tables(),
		New:        func(tx tenancy.Tx) *vaultdb.Queries { return vaultdb.New(tx) },
		Calls:      vaultdbcalls.Calls(),
		Tune: func(_ string, params any) {
			// The values the table's checks hold a row to; the suite's own values are not ones an entry can have.
			switch p := params.(type) {
			case *vaultdb.InsertEntryParams:
				p.Name, p.Use, p.StoreKind, p.StoreName, p.CreatedByKind = "tuned", "env", "vault", "tuned", "person"
			case *vaultdb.UpdateEntryParams:
				p.Use, p.StoreKind, p.StoreName = "env", "vault", "tuned"
			case *vaultdb.GetEntryByNameParams:
				p.Name = "tuned"
			}
		},
		Seed: func(ctx context.Context, q *vaultdb.Queries, org uuid.UUID, _ string) error {
			for _, name := range []string{"first", "second"} {
				id, err := uuid.NewV7()
				if err == nil {
					_, err = q.InsertEntry(ctx, vaultdb.InsertEntryParams{OrgID: org, ID: id, Name: name, Use: "env", StoreKind: "vault", StoreName: "corp-vault", Key: "k/" + name,
						CreatedByKind: "person", CreatedBy: uuid.New(), Now: time.Now()})
				}
				if err != nil {
					return err
				}
			}
			return nil
		},
	})
}

// Nothing the table keeps can be a value: no column of the migration is named like one.
func TestNoColumnOfTheTableCanHoldAValue(t *testing.T) {
	m := Module{}.Manifest().Migrations
	dir := m.Dir
	if dir == "" {
		dir = "migrations"
	}
	files, err := fs.ReadDir(m.FS, dir)
	if err != nil || len(files) == 0 {
		t.Fatalf("the migrations: %v %v", files, err)
	}
	banned := []string{"value", "secret", "password", "token", "ciphertext", "plaintext", "credential", "content", "data", "payload"}
	for _, f := range files {
		text, rerr := fs.ReadFile(m.FS, dir+"/"+f.Name())
		if rerr != nil {
			t.Fatal(rerr)
		}
		for _, line := range strings.Split(string(text), "\n") {
			word, _, _ := strings.Cut(strings.TrimSpace(line), " ")
			if strings.HasPrefix(line, "    ") && !strings.HasPrefix(strings.TrimSpace(line), "CONSTRAINT") {
				for _, b := range banned {
					if strings.Contains(word, b) {
						t.Errorf("%s: a column named %s", f.Name(), word)
					}
				}
			}
		}
	}
}
