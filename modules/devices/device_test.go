package devices_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/devices"
)

// A device is made invited, with its identifiers normalized, a first row of history and one entry; another Organization sees none
// of it.
func TestADeviceIsMadeInvitedWithItsIdentifiersAHistoryRowAndAnEntry(t *testing.T) {
	w := newWorld(t)
	in := laptop("front-desk", serial(" sn1234abcd "), devices.Identifier{Scheme: "mac", Value: "AA:BB:CC:00:11:22"})
	in.Holder, in.Site = person, "clinic-2"
	d := w.mustCreate(t, w.a, in)
	if d.State != devices.Invited || d.Version != 1 || d.Holder != person || d.Site != "clinic-2" || d.LastReportedAt != nil {
		t.Errorf("the device: %+v", d)
	}
	if got := fmt.Sprint(d.Identifiers); got != "[{serial SN1234ABCD} {mac aabbcc001122}]" {
		t.Errorf("the identifiers are normalized: %s", got)
	}
	if got := fmt.Sprint(w.kinds()); got != "[devices.identifier_added devices.identifier_added devices.device_created]" {
		t.Errorf("entries: %s", got)
	}
	var rows []devices.HistoryRow
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) (err error) {
		rows, err = w.r.History(ctx, u, d.ID, uuid.Nil, 10)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].From != "" || rows[0].To != devices.Invited || rows[0].ActorKind != "person" || rows[0].Actor != person {
		t.Errorf("the history: %+v", rows)
	}
	if _, err := w.get(t, w.b, d.ID); !errors.Is(err, devices.ErrNotFound) {
		t.Errorf("another Organization reads the device: %v", err)
	}
}

// DEV-6: the same serial number twice is one asset. The second creation is refused naming the first device, in any case and
// spacing of the value, whether the first holds it with others or alone; another Organization may hold the same value.
func TestTheSameSerialNumberTwiceIsOneAsset(t *testing.T) {
	w := newWorld(t)
	first := w.mustCreate(t, w.a, laptop("one", serial("SN1234ABCD"), devices.Identifier{Scheme: "agent", Value: "ag-1"}))
	for _, again := range []string{"SN1234ABCD", "sn1234abcd", "  Sn1234abcd "} {
		_, err := w.create(t, w.a, laptop("two", serial(again)))
		var held *devices.Held
		if !errors.As(err, &held) || held.Device != first.ID || !errors.Is(err, devices.ErrTaken) {
			t.Fatalf("serial %q again: %v", again, err)
		}
	}
	// A refused creation made nothing: not the device, not an identifier, not an entry.
	var n int
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
		page, err := w.r.ListDevices(ctx, u, devices.Filter{}, uuid.Nil, 10)
		n = len(page)
		return err
	}); err != nil || n != 1 {
		t.Errorf("devices after the refusals: %d, %v", n, err)
	}
	// The same value under another scheme is another identifier, and in another Organization it is its own.
	w.mustCreate(t, w.a, laptop("three", devices.Identifier{Scheme: "hardware-uuid", Value: "SN1234ABCD"}))
	w.mustCreate(t, w.b, laptop("four", serial("SN1234ABCD")))
	// Adding an identifier another device holds is refused, whatever it is added to.
	other := w.mustCreate(t, w.a, laptop("five", serial("SOMETHING")))
	err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, err := w.r.UpdateDevice(ctx, u, other.ID, other.Version, devices.DeviceChange{AddIdentifiers: []devices.Identifier{serial("sn1234abcd")}})
		return err
	})
	if !errors.Is(err, devices.ErrTaken) {
		t.Errorf("an identifier another device holds, added: %v", err)
	}
	// A device given the same identifier twice is refused as a whole.
	if _, err = w.create(t, w.a, laptop("six", serial("DUP"), serial("dup"))); !errors.Is(err, devices.ErrTaken) {
		t.Errorf("the same identifier twice: %v", err)
	}
}

func TestADeviceIsRefusedValuesTheTablesCouldNotKeep(t *testing.T) {
	w := newWorld(t)
	for name, in := range map[string]devices.NewDevice{
		"no name":                                {Platform: "desktop-os", Form: "laptop", Ownership: devices.OrganizationOwned, ControlLevel: devices.Agent},
		"a name with a space":                    laptop(" padded"),
		"a long name":                            laptop(strings.Repeat("n", 101)),
		"an unknown platform":                    {Name: "x", Platform: "Not A Platform", Form: "laptop", Ownership: devices.OrganizationOwned, ControlLevel: devices.Agent},
		"an unknown kind":                        {Name: "x", Platform: "desktop-os", Form: "toaster", Ownership: devices.OrganizationOwned, ControlLevel: devices.Agent},
		"an unknown owner":                       {Name: "x", Platform: "desktop-os", Form: "laptop", Ownership: "nobody", ControlLevel: devices.Agent},
		"an unknown level":                       {Name: "x", Platform: "desktop-os", Form: "laptop", Ownership: devices.OrganizationOwned, ControlLevel: "all"},
		"a personal device managed by the agent": {Name: "x", Platform: "desktop-os", Form: "laptop", Ownership: devices.Personal, ControlLevel: devices.Agent},
		"a work profile on an owned device":      {Name: "x", Platform: "mobile-os", Form: "phone", Ownership: devices.OrganizationOwned, ControlLevel: devices.WorkProfile},
		"a bad scheme":                           laptop("x", devices.Identifier{Scheme: "Serial No", Value: "1"}),
		"a bad mac":                              laptop("x", devices.Identifier{Scheme: "mac", Value: "12:34"}),
		"an identifier with a space":             laptop("x", serial("A B")),
		"too many identifiers":                   laptop("x", slices.Repeat([]devices.Identifier{serial("S")}, 17)...),
	} {
		if _, err := w.create(t, w.a, in); !errors.Is(err, devices.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(w.rec.Entries()) != 0 {
		t.Errorf("a refusal left entries: %v", w.kinds())
	}
	// A personal device is managed at the work-profile level, or only inventoried; a shared one like an owned one.
	if _, err := w.create(t, w.a, devices.NewDevice{Name: "phone", Platform: "mobile-os", Form: "phone", Ownership: devices.Personal, ControlLevel: devices.WorkProfile}); err != nil {
		t.Errorf("a personal phone at the work-profile level: %v", err)
	}
	if _, err := w.create(t, w.a, devices.NewDevice{Name: "own", Platform: "mobile-os-b", Form: "phone", Ownership: devices.Personal, ControlLevel: devices.InventoryOnly}); err != nil {
		t.Errorf("a personal phone inventoried only: %v", err)
	}
	if _, err := w.create(t, w.a, devices.NewDevice{Name: "tablet", Platform: "mobile-os", Form: "tablet", Ownership: devices.Shared, ControlLevel: devices.Supervised, Site: "front desk"}); err != nil {
		t.Errorf("a shared supervised tablet: %v", err)
	}
}

// The machine allows exactly the steps it lists, and a refused step changes nothing: not the state, not the history, not the
// ledger.
func TestTheStateMachineAllowsOnlyItsStepsAndAnIllegalOneChangesNothing(t *testing.T) {
	allowed := map[devices.State][]devices.State{
		devices.Invited:    {devices.Enrolling, devices.Retired},
		devices.Enrolling:  {devices.Invited, devices.Enrolled, devices.Retired},
		devices.Enrolled:   {devices.Unenrolled, devices.Lost, devices.Erased, devices.Retired},
		devices.Unenrolled: {devices.Invited, devices.Enrolling, devices.Retired},
		devices.Lost:       {devices.Enrolled, devices.Erased, devices.Retired},
		devices.Erased:     {devices.Invited, devices.Enrolling, devices.Retired},
		devices.Retired:    nil,
	}
	for _, from := range devices.States() {
		for _, to := range devices.States() {
			if got, want := devices.CanChange(from, to), slices.Contains(allowed[from], to); got != want {
				t.Errorf("%s to %s: the machine says %v, want %v", from, to, got, want)
			}
		}
	}
	w := newWorld(t)
	d := w.mustCreate(t, w.a, laptop("front-desk"))
	before := len(w.rec.Entries())
	for _, to := range []devices.State{devices.Enrolled, devices.Lost, devices.Erased, devices.Unenrolled, "sleeping", ""} {
		if _, err := w.moveTo(t, w.a, d, to, "because"); !errors.Is(err, devices.ErrTransition) {
			t.Errorf("an invited device to %q: %v", to, err)
		}
	}
	if got := w.mustGet(t, w.a, d.ID); got.State != devices.Invited || got.Version != d.Version || len(w.rec.Entries()) != before {
		t.Errorf("after the refusals: %+v, %d entries more", got, len(w.rec.Entries())-before)
	}
}

// history reads the history of a device, oldest first.
func (w *world) history(t *testing.T, scope tenancy.Scope, id uuid.UUID) []devices.HistoryRow {
	t.Helper()
	var rows []devices.HistoryRow
	err := w.do(t, scope, true, func(ctx context.Context, u *work.Unit) (err error) {
		rows, err = w.r.History(ctx, u, id, uuid.Nil, 50)
		return err
	})
	return must(t, rows, err)
}

// A device that left management, was lost or was erased comes back as the same asset: its id and identifiers do not change.
func TestADeviceWalksTheLifeCycleAsOneAsset(t *testing.T) {
	w := newWorld(t)
	d := w.mustCreate(t, w.a, laptop("front-desk", serial("SN1")))
	id := d.ID
	for _, to := range []devices.State{devices.Enrolling, devices.Enrolled, devices.Lost, devices.Enrolled, devices.Unenrolled, devices.Enrolling, devices.Enrolled, devices.Erased, devices.Enrolling, devices.Enrolled, devices.Retired} {
		d = w.mustMoveTo(t, w.a, d, to)
		if d.ID != id || d.State != to || len(d.Identifiers) != 1 {
			t.Fatalf("after %s: %+v", to, d)
		}
	}
	// A retired device is the end: nothing changes it.
	_, err := w.moveTo(t, w.a, d, devices.Enrolled, "again")
	wantErr(t, "a retired device enrolled", err, devices.ErrTransition)
	renamed := w.run(t, func(ctx context.Context, u *work.Unit) error {
		name := "renamed"
		_, e := w.r.UpdateDevice(ctx, u, id, d.Version, devices.DeviceChange{Name: &name})
		return e
	})
	wantErr(t, "a retired device renamed", renamed, devices.ErrRetired)
	if n := w.countOf(devices.KindDeviceStateChanged); n != 11 {
		t.Errorf("state entries: %d", n)
	}
}

// Every step is a row of the history of the device with the channel, the reason and who made it, each following the one before.
func TestEveryStepOfADeviceIsARowOfItsHistory(t *testing.T) {
	w := newWorld(t)
	d := w.mustCreate(t, w.a, laptop("front-desk"))
	for _, to := range []devices.State{devices.Enrolling, devices.Enrolled, devices.Retired} {
		d = w.mustMoveTo(t, w.a, d, to)
	}
	rows := w.history(t, w.a, d.ID)
	if len(rows) != 4 {
		t.Fatalf("history rows: %d", len(rows))
	}
	last := rows[len(rows)-1]
	if last.From != devices.Enrolled || last.To != devices.Retired || last.Channel != "agent" || last.Reason != "because" || last.ActorKind != "service" {
		t.Errorf("the last row: %+v", last)
	}
	for i := 1; i < len(rows); i++ {
		if rows[i].From != rows[i-1].To || rows[i].ID.String() <= rows[i-1].ID.String() {
			t.Errorf("row %d does not follow row %d: %+v after %+v", i, i-1, rows[i], rows[i-1])
		}
	}
}

// A loss and a retirement say why, and the reason is in the history and the entry.
func TestALossAndARetirementNeedAReason(t *testing.T) {
	w := newWorld(t)
	d := w.mustCreate(t, w.a, laptop("front-desk"))
	d = w.mustMoveTo(t, w.a, w.mustMoveTo(t, w.a, d, devices.Enrolling), devices.Enrolled)
	for _, reason := range []string{"", "  ", strings.Repeat("r", 251), "line\nbreak"} {
		if _, err := w.moveTo(t, w.a, d, devices.Lost, reason); !errors.Is(err, devices.ErrInvalid) {
			t.Errorf("lost with the reason %q: %v", reason, err)
		}
		if _, err := w.moveTo(t, w.a, d, devices.Retired, reason); !errors.Is(err, devices.ErrInvalid) {
			t.Errorf("retired with the reason %q: %v", reason, err)
		}
	}
	lost, err := w.moveTo(t, w.a, d, devices.Lost, "left on a train; police report 1182")
	if err != nil || lost.State != devices.Lost {
		t.Fatalf("lost: %+v, %v", lost, err)
	}
	got := w.rec.Entries()[len(w.rec.Entries())-1]
	if facts := factsOf(t, got); got.Kind != devices.KindDeviceStateChanged || facts["reason"] != "left on a train; police report 1182" || facts["to"] != "lost" {
		t.Errorf("the entry: %+v", got)
	}
}

// A change names the version it was read at, and a stale one changes nothing.
func TestAChangeAtAnOldVersionIsRefusedAndEachChangeIsItsOwnEntry(t *testing.T) {
	w := newWorld(t)
	d := w.mustCreate(t, w.a, laptop("front-desk"))
	update := func(version int64, c devices.DeviceChange) (devices.Device, error) {
		var out devices.Device
		err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) (err error) {
			out, err = w.r.UpdateDevice(ctx, u, d.ID, version, c)
			return err
		})
		return out, err
	}
	name, site, holder := "reception", "clinic-1", person
	changed, err := update(d.Version, devices.DeviceChange{Name: &name, Site: &site, Holder: &holder})
	if err != nil || changed.Name != name || changed.Site != site || changed.Holder != person || changed.Version != d.Version+1 {
		t.Fatalf("change: %+v, %v", changed, err)
	}
	if got := fmt.Sprint(w.kinds()); got != "[devices.device_created devices.device_changed devices.device_changed devices.device_changed]" {
		t.Errorf("entries: %s", got)
	}
	if _, err = update(d.Version, devices.DeviceChange{Name: ptr("late")}); !errors.Is(err, devices.ErrVersion) {
		t.Errorf("a change at the old version: %v", err)
	}
	// The same values change nothing: no new version and no entry; an empty site and the zero holder take them away.
	before := len(w.rec.Entries())
	same, err := update(changed.Version, devices.DeviceChange{Name: &name, Site: &site})
	if err != nil || same.Version != changed.Version || len(w.rec.Entries()) != before {
		t.Errorf("the same values: %+v, %v, %d entries more", same, err, len(w.rec.Entries())-before)
	}
	empty, none := "", uuid.Nil
	cleared, err := update(changed.Version, devices.DeviceChange{Site: &empty, Holder: &none})
	if err != nil || cleared.Site != "" || cleared.Holder != uuid.Nil {
		t.Errorf("cleared: %+v, %v", cleared, err)
	}
	if _, err = update(cleared.Version, devices.DeviceChange{Name: ptr("")}); !errors.Is(err, devices.ErrInvalid) {
		t.Errorf("an empty name: %v", err)
	}
}

func ptr[T any](v T) *T { return &v }

// listed reads a page of the devices of the first Organization.
func (w *world) listed(t *testing.T, f devices.Filter, after uuid.UUID, size int32) ([]devices.Device, error) {
	t.Helper()
	var out []devices.Device
	err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) (err error) {
		out, err = w.r.ListDevices(ctx, u, f, after, size)
		return err
	})
	return out, err
}

func namesOf(ds []devices.Device) string {
	var out []string
	for _, d := range ds {
		out = append(out, d.Name)
	}
	return strings.Join(out, ",")
}

// The list narrows by state or by holder, in the order of the ids, and not both at once.
func TestTheListNarrowsByStateOrHolder(t *testing.T) {
	w := newWorld(t)
	boss := uuid.New()
	var ids []uuid.UUID
	for i := range 5 {
		in := laptop(fmt.Sprintf("d%d", i))
		if i%2 == 0 {
			in.Holder = boss
		}
		d := w.mustCreate(t, w.a, in)
		if i < 2 {
			w.mustMoveTo(t, w.a, d, devices.Enrolling)
		}
		ids = append(ids, d.ID)
	}
	for _, c := range []struct {
		name   string
		filter devices.Filter
		after  uuid.UUID
		size   int32
		want   string
	}{
		{"all", devices.Filter{}, uuid.Nil, 10, "d0,d1,d2,d3,d4"},
		{"a page after d1", devices.Filter{}, ids[1], 2, "d2,d3"},
		{"enrolling", devices.Filter{State: devices.Enrolling}, uuid.Nil, 10, "d0,d1"},
		{"held by the boss", devices.Filter{Holder: boss}, uuid.Nil, 10, "d0,d2,d4"},
	} {
		got, err := w.listed(t, c.filter, c.after, c.size)
		if err != nil || namesOf(got) != c.want {
			t.Errorf("%s: %s, %v", c.name, namesOf(got), err)
		}
	}
	_, err := w.listed(t, devices.Filter{State: devices.Invited, Holder: boss}, uuid.Nil, 10)
	wantErr(t, "both filters", err, devices.ErrInvalid)
	_, err = w.listed(t, devices.Filter{State: "sleeping"}, uuid.Nil, 10)
	wantErr(t, "an unknown state", err, devices.ErrInvalid)
}

// Another Organization's list holds none of the first one's devices.
func TestTheListOfAnotherOrganizationHoldsNoneOfTheDevices(t *testing.T) {
	w := newWorld(t)
	w.mustCreate(t, w.a, laptop("d0"))
	err := w.do(t, w.b, true, func(ctx context.Context, u *work.Unit) error {
		got, lerr := w.r.ListDevices(ctx, u, devices.Filter{}, uuid.Nil, 10)
		if lerr == nil && len(got) != 0 {
			lerr = errors.New("the other Organization sees devices")
		}
		return lerr
	})
	if err != nil {
		t.Error(err)
	}
}
