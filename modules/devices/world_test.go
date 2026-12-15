package devices_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/moduletest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/devices"
)

// person is the caller of the tests that do not say otherwise.
var person = uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a60")

// world is a cell with the module's tables and settings, two Organizations, and units of work of the module.
type world struct {
	r     *devices.Records
	url   string
	cell  *wall.Cell
	a, b  tenancy.Scope
	rec   *recordtest.MemoryRecorder
	units worktest.Units
}

func newWorld(t *testing.T) *world {
	t.Helper()
	started := moduletest.Start(t, devices.Module{})
	man := devices.Module{}.Manifest()
	cell, url := wall.NewCellWith(t, wall.Pool{Settings: started.Set},
		wall.SourceOf(man.Name, wall.Migrations{FS: man.Migrations.FS, Dir: man.Migrations.Dir}))
	rec := recordtest.Memory()
	if err := started.Set.DeclareKinds(rec.Registry()); err != nil {
		t.Fatal(err)
	}
	return &world{
		r: devices.New(started.Set.Settings(devices.Name)), url: url, cell: cell,
		a: wall.NewOrganization(t, cell, "devices-a"), b: wall.NewOrganization(t, cell, "devices-b"), rec: rec,
		units: worktest.Units{Module: man.Name, Recorder: rec, Checker: wall.Checker(t, cell, man.Bookkeeping...)},
	}
}

// as runs fn in a unit of the module for the Organization of scope, acting as ctx says.
func (w *world) as(ctx context.Context, t *testing.T, scope tenancy.Scope, readOnly bool, fn func(ctx context.Context, u *work.Unit) error) error {
	t.Helper()
	return w.units.Do(ctx, scope, readOnly, fn)
}

// do runs fn in a unit as a person.
func (w *world) do(t *testing.T, scope tenancy.Scope, readOnly bool, fn func(ctx context.Context, u *work.Unit) error) error {
	t.Helper()
	return w.as(actortest.User(t.Context(), person, uuid.New()), t, scope, readOnly, fn)
}

// device runs fn in a unit as a service: the actor of a device server, which may report as the agent.
func (w *world) service(t *testing.T, scope tenancy.Scope, fn func(ctx context.Context, u *work.Unit) error) error {
	t.Helper()
	return w.as(actortest.Token(t.Context(), uuid.New(), uuid.New(), uuid.New()), t, scope, false, fn)
}

func (w *world) create(t *testing.T, scope tenancy.Scope, in devices.NewDevice) (devices.Device, error) {
	t.Helper()
	var d devices.Device
	err := w.do(t, scope, false, func(ctx context.Context, u *work.Unit) (err error) {
		d, err = w.r.CreateDevice(ctx, u, in)
		return err
	})
	return d, err
}

// laptop is a device an organization owns, managed by the agent.
func laptop(name string, ids ...devices.Identifier) devices.NewDevice {
	return devices.NewDevice{
		Name: name, Platform: "desktop-os", Form: "laptop", Ownership: devices.OrganizationOwned, ControlLevel: devices.Agent, Identifiers: ids,
	}
}

func serial(v string) devices.Identifier { return devices.Identifier{Scheme: "serial", Value: v} }

func (w *world) mustCreate(t *testing.T, scope tenancy.Scope, in devices.NewDevice) devices.Device {
	t.Helper()
	d, err := w.create(t, scope, in)
	if err != nil {
		t.Fatalf("create %s: %v", in.Name, err)
	}
	return d
}

func (w *world) get(t *testing.T, scope tenancy.Scope, id uuid.UUID) (devices.Device, error) {
	t.Helper()
	var d devices.Device
	err := w.do(t, scope, true, func(ctx context.Context, u *work.Unit) (err error) {
		d, err = w.r.GetDevice(ctx, u, id)
		return err
	})
	return d, err
}

func (w *world) mustGet(t *testing.T, scope tenancy.Scope, id uuid.UUID) devices.Device {
	t.Helper()
	d, err := w.get(t, scope, id)
	if err != nil {
		t.Fatalf("get %s: %v", id, err)
	}
	return d
}

// moveTo changes the state of a device, as the device server may (a service), and returns the device.
func (w *world) moveTo(t *testing.T, scope tenancy.Scope, d devices.Device, to devices.State, reason string) (devices.Device, error) {
	t.Helper()
	var out devices.Device
	err := w.service(t, scope, func(ctx context.Context, u *work.Unit) (err error) {
		out, err = w.r.ChangeState(ctx, u, d.ID, d.Version, devices.StateChange{To: to, Channel: "agent", Reason: reason})
		return err
	})
	return out, err
}

func (w *world) mustMoveTo(t *testing.T, scope tenancy.Scope, d devices.Device, to devices.State) devices.Device {
	t.Helper()
	out, err := w.moveTo(t, scope, d, to, "because")
	if err != nil {
		t.Fatalf("move %s to %s: %v", d.State, to, err)
	}
	return out
}

func (w *world) kinds() []entry.Kind {
	var out []entry.Kind
	for _, e := range w.rec.Entries() {
		out = append(out, e.Kind)
	}
	return out
}

// countOf is how many entries of a kind the recorder holds.
func (w *world) countOf(kind entry.Kind) int {
	n := 0
	for _, k := range w.kinds() {
		if k == kind {
			n++
		}
	}
	return n
}

func text(s string) json.RawMessage {
	b, err := json.Marshal(s)
	if err != nil {
		panic(err)
	}
	return b
}

// now is the time the fake clock of the units stands at.
var now = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

// at is a time some minutes after two hours before the clock, so a test's times seen are in the past.
func at(minutes int) time.Time { return now.Add(-2*time.Hour + time.Duration(minutes)*time.Minute) }

// factsOf is the facts of an entry as a map.
func factsOf(t *testing.T, row entry.Row) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(row.Facts, &out); err != nil {
		t.Fatalf("the facts of %s: %v", row.Kind, err)
	}
	return out
}

// wantErr fails the test unless err is the error the label says it should be.
func wantErr(t *testing.T, label string, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Errorf("%s: %v, want %v", label, err, want)
	}
}

// must returns the value of a call, failing the test when the call failed.
func must[T any](t *testing.T, v T, err error) T {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// object is a value of a decoded body that is an object, failing the test when it is not.
func object(t *testing.T, v any) map[string]any {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("not an object: %v", v)
	}
	return m
}

// recorded runs fn in a unit as a person and fails the test unless it recorded exactly the kinds of entry given, in order.
func (w *world) recorded(t *testing.T, scope tenancy.Scope, name string, fn func(ctx context.Context, u *work.Unit) error, want ...entry.Kind) {
	t.Helper()
	before := len(w.rec.Entries())
	if err := w.do(t, scope, false, fn); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	var got []entry.Kind
	for _, e := range w.rec.Entries()[before:] {
		got = append(got, e.Kind)
	}
	if !slices.Equal(got, want) {
		t.Errorf("%s recorded %v, want %v", name, got, want)
	}
}
