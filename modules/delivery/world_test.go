package delivery_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/moduletest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/delivery"
)

var person = uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a60")

// world is the module loaded in a cell with two Organizations, each with its own environments, tiers and freezes.
type world struct {
	r     *delivery.Records
	cell  *wall.Cell
	a, b  tenancy.Scope
	rec   *recordtest.MemoryRecorder
	units worktest.Units
	// protect says whether the one who acts holds delivery.protect, which the records ask for each change that makes a protection weaker.
	holds *holder
	// sent is every signal the records sent, in order.
	sent *sink
	// finder is the lookups of a module that needs delivery, as the toggles will ask them.
	finder *module.Lookups
}

// asker is a module that needs delivery and does nothing else.
type asker struct{}

func (asker) Manifest() module.Manifest {
	return module.Manifest{Name: "asker", Explain: "A module of a test that asks delivery for its environments.", Needs: []string{delivery.Name}}
}

func (asker) Start(context.Context, *module.Kit) error { return nil }

// sink collects the signals the records send.
type sink struct {
	mu  sync.Mutex
	got []map[string]string
}

func (k *sink) Send(_ context.Context, _ *work.Unit, signal string, id uuid.UUID, payload any) error {
	if signal != delivery.SignalEnvironmentChanged || id == uuid.Nil {
		return errors.New("a signal that is not the module's, or has no id")
	}
	p, ok := payload.(map[string]string)
	if !ok {
		return errors.New("the payload is not a map of text")
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	k.got = append(k.got, p)
	return nil
}

func (k *sink) all() []map[string]string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.Clone(k.got)
}

// holder is the stand-in for the server's answer to "does the actor hold this permission": a test says what it holds.
type holder struct {
	mu   sync.Mutex
	held map[string]bool
	err  error
}

func (h *holder) Authorize(_ context.Context, _ *work.Unit, permission string) (bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.held[permission], h.err
}

func (h *holder) get(permission string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.held[permission]
}

func (h *holder) set(permission string, held bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.held[permission] = held
}

func newWorld(t *testing.T) *world {
	t.Helper()
	started := moduletest.Start(t, delivery.Module{}, asker{})
	man := delivery.Module{}.Manifest()
	cell, _ := wall.NewCellWith(t, wall.Pool{Settings: started.Set},
		wall.SourceOf(man.Name, wall.Migrations{FS: man.Migrations.FS, Dir: man.Migrations.Dir}))
	rec := recordtest.Memory()
	if err := started.Set.DeclareKinds(rec.Registry()); err != nil {
		t.Fatal(err)
	}
	holds, sent := &holder{held: map[string]bool{}}, &sink{}
	return &world{
		r: delivery.New(started.Set.Settings(delivery.Name), nil).WithAuthorizer(holds).WithSignals(sent), cell: cell, holds: holds, sent: sent,
		a: wall.NewOrganization(t, cell, "delivery-a"), b: wall.NewOrganization(t, cell, "delivery-b"), rec: rec,
		finder: started.Lookups("asker"),
		units:  worktest.Units{Module: man.Name, Recorder: rec, Checker: wall.Checker(t, cell)},
	}
}

// do runs fn in a unit of the module for the Organization of scope, as a person.
func (w *world) do(t *testing.T, scope tenancy.Scope, readOnly bool, fn func(ctx context.Context, u *work.Unit) error) error {
	t.Helper()
	return w.units.Do(actortest.User(t.Context(), person, uuid.New()), scope, readOnly, fn)
}

func (w *world) create(t *testing.T, scope tenancy.Scope, in delivery.NewEnvironment) (delivery.Environment, error) {
	t.Helper()
	var e delivery.Environment
	err := w.do(t, scope, false, func(ctx context.Context, u *work.Unit) (err error) {
		e, err = w.r.Create(ctx, u, in)
		return err
	})
	return e, err
}

func (w *world) mustCreate(t *testing.T, scope tenancy.Scope, name string) delivery.Environment {
	t.Helper()
	e, err := w.create(t, scope, delivery.NewEnvironment{Name: name})
	if err != nil {
		t.Fatalf("create %s: %v", name, err)
	}
	return e
}

// find reads an environment by name.
func (w *world) find(t *testing.T, scope tenancy.Scope, name string) (delivery.Environment, error) {
	t.Helper()
	var e delivery.Environment
	err := w.do(t, scope, true, func(ctx context.Context, u *work.Unit) (err error) {
		e, err = w.r.Find(ctx, u, name)
		return err
	})
	return e, err
}

// names lists every environment of the Organization in promotion order.
func (w *world) names(t *testing.T, scope tenancy.Scope) []string {
	t.Helper()
	var out []string
	err := w.do(t, scope, true, func(ctx context.Context, u *work.Unit) error {
		all, err := w.r.List(ctx, u, -1, nil, 1000)
		for _, e := range all {
			out = append(out, e.Name)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func (w *world) kinds() []string {
	var out []string
	for _, r := range w.rec.Entries() {
		out = append(out, string(r.Kind))
	}
	return out
}

func ptr[T any](v T) *T { return &v }
