package devices_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/devices"
)

func (w *world) report(t *testing.T, scope tenancy.Scope, d devices.Device, source string, asService bool, facts ...devices.FactIn) (devices.Report, error) {
	t.Helper()
	var out devices.Report
	run := func(ctx context.Context, u *work.Unit) (err error) {
		out, err = w.r.ReportFacts(ctx, u, d.ID, source, facts)
		return err
	}
	var err error
	if asService {
		err = w.service(t, scope, run)
	} else {
		err = w.do(t, scope, false, run)
	}
	return out, err
}

func fact(name, value string, minutes int) devices.FactIn {
	return devices.FactIn{Name: name, Value: text(value), SeenAt: at(minutes)}
}

func (w *world) facts(t *testing.T, scope tenancy.Scope, d devices.Device) []devices.Fact {
	t.Helper()
	var out []devices.Fact
	if err := w.do(t, scope, true, func(ctx context.Context, u *work.Unit) (err error) {
		out, err = w.r.ListFacts(ctx, u, d.ID, "", "", 100)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

// DEV-5: a fact has the time it was seen, and a fact without one cannot be written; nor can one seen in the future, which would
// hold the device's "as of" ahead of the truth.
func TestAFactWithoutATimeCannotBeWritten(t *testing.T) {
	w := newWorld(t)
	d := w.mustCreate(t, w.a, laptop("front-desk"))
	none := devices.FactIn{Name: "os.version", Value: text("15.4")}
	if _, err := w.report(t, w.a, d, "manual", false, none); !errors.Is(err, devices.ErrInvalid) {
		t.Errorf("a fact with no time: %v", err)
	}
	future := devices.FactIn{Name: "os.version", Value: text("15.4"), SeenAt: now.Add(time.Hour)}
	if _, err := w.report(t, w.a, d, "manual", false, future); !errors.Is(err, devices.ErrInvalid) {
		t.Errorf("a fact seen tomorrow: %v", err)
	}
	if got := w.facts(t, w.a, d); len(got) != 0 {
		t.Errorf("facts after the refusals: %v", got)
	}
	if got := w.mustGet(t, w.a, d.ID); got.LastReportedAt != nil {
		t.Errorf("the device reported: %v", got.LastReportedAt)
	}
}

// factLines shows the facts of a device as name, source, value and minutes after the first time of the tests.
func (w *world) factLines(t *testing.T, scope tenancy.Scope, d devices.Device) []string {
	t.Helper()
	var got []string
	for _, f := range w.facts(t, scope, d) {
		got = append(got, fmt.Sprintf("%s/%s=%s@%d", f.Name, f.Source, f.Value, int(f.SeenAt.Sub(at(0)).Minutes())))
	}
	return got
}

// A fact keeps its value, its source and the time it was seen; an older report of the same fact from the same source changes
// nothing, a newer one replaces it, and a second source keeps its own row.
func TestAFactKeepsItsSourceAndTimeAndAnOlderReportChangesNothing(t *testing.T) {
	w := newWorld(t)
	d := w.mustCreate(t, w.a, laptop("front-desk"))
	for _, c := range []struct {
		source  string
		service bool
		facts   []devices.FactIn
		want    devices.Report
	}{
		{"agent", true, []devices.FactIn{fact("os.version", "15.4", 10), fact("disk.encrypted", "true", 10)}, devices.Report{Stored: 2}},
		{"agent", true, []devices.FactIn{fact("os.version", "15.3", 5), fact("disk.encrypted", "false", 20)}, devices.Report{Stored: 1, Stale: 1}},
		{"manual", false, []devices.FactIn{fact("os.version", "unknown", 30)}, devices.Report{Stored: 1}},
	} {
		r, err := w.report(t, w.a, d, c.source, c.service, c.facts...)
		if err != nil || r != c.want {
			t.Fatalf("a report from %s: %+v, %v, want %+v", c.source, r, err, c.want)
		}
	}
	if got := fmt.Sprint(w.factLines(t, w.a, d)); got != `[disk.encrypted/agent="false"@20 os.version/agent="15.4"@10 os.version/manual="unknown"@30]` {
		t.Errorf("facts: %v", got)
	}
}

// The device's latest report is the newest time seen, and it never moves back; the entry of a report names the source and the
// counts and holds no value.
func TestTheLatestReportOfADeviceNeverMovesBack(t *testing.T) {
	w := newWorld(t)
	d := w.mustCreate(t, w.a, laptop("front-desk"))
	if _, err := w.report(t, w.a, d, "agent", true, fact("os.version", "15.4", 30)); err != nil {
		t.Fatal(err)
	}
	d = w.mustGet(t, w.a, d.ID)
	if d.LastReportedAt == nil || !d.LastReportedAt.Equal(at(30)) {
		t.Errorf("the device last reported at %v", d.LastReportedAt)
	}
	if _, err := w.report(t, w.a, d, "agent", true, fact("os.version", "15.1", 1)); err != nil {
		t.Fatal(err)
	}
	if got := w.mustGet(t, w.a, d.ID); !got.LastReportedAt.Equal(at(30)) || got.Version != d.Version {
		t.Errorf("a stale report moved the device: %+v", got)
	}
	last := w.rec.Entries()[len(w.rec.Entries())-1]
	facts := factsOf(t, last)
	if last.Kind != devices.KindFactsReported || facts["source"] != "agent" || facts["stored"] != float64(0) || facts["stale"] != float64(1) || len(facts) != 3 {
		t.Errorf("the entry: %s %s", last.Kind, last.Facts)
	}
}

// A person writes facts as manual or import; the other sources are channels of the device, which only a caller that is not a
// person may report under: a fact that says "the agent saw this" was said from the agent's side.
func TestAPersonCannotReportAsTheAgent(t *testing.T) {
	w := newWorld(t)
	d := w.mustCreate(t, w.a, laptop("front-desk"))
	for _, source := range []string{"agent", "protocol-a", "other"} {
		if _, err := w.report(t, w.a, d, source, false, fact("os.version", "15.4", 1)); !errors.Is(err, devices.ErrSource) {
			t.Errorf("a person as %s: %v", source, err)
		}
	}
	for _, source := range []string{"manual", "import"} {
		if _, err := w.report(t, w.a, d, source, false, fact("note.owner", "x", 1)); err != nil {
			t.Errorf("a person as %s: %v", source, err)
		}
	}
	if _, err := w.report(t, w.a, d, "agent", true, fact("os.version", "15.4", 1)); err != nil {
		t.Errorf("a service as the agent: %v", err)
	}
	if _, err := w.report(t, w.a, d, "Agent Smith", true, fact("os.version", "15.4", 1)); !errors.Is(err, devices.ErrInvalid) {
		t.Errorf("a source that is no word: %v", err)
	}
}

// DEV-7: what may be collected depends on the device. Location is off for every device, and the apps outside the work part of a
// personal device are never listed; the work part's own are.
func TestAPersonalDeviceListsOnlyItsWorkAppsAndNoDeviceReportsLocation(t *testing.T) {
	w := newWorld(t)
	phone := w.mustCreate(t, w.a, devices.NewDevice{Name: "phone", Platform: "mobile-os", Form: "phone", Ownership: devices.Personal, ControlLevel: devices.WorkProfile})
	owned := w.mustCreate(t, w.a, laptop("front-desk"))
	for _, name := range []string{"apps.installed", "apps", "apps.personal.count"} {
		if _, err := w.report(t, w.a, phone, "agent", true, fact(name, "x", 1)); !errors.Is(err, devices.ErrInvalid) {
			t.Errorf("%s from a personal device: %v", name, err)
		}
	}
	if _, err := w.report(t, w.a, phone, "agent", true, fact("apps.work.mail", "1.2", 1)); err != nil {
		t.Errorf("a work app of a personal device: %v", err)
	}
	if _, err := w.report(t, w.a, owned, "agent", true, fact("apps.installed", "2", 1)); err != nil {
		t.Errorf("the apps of an owned device: %v", err)
	}
	for _, d := range []devices.Device{phone, owned} {
		for _, name := range []string{"location", "location.latitude"} {
			if _, err := w.report(t, w.a, d, "agent", true, fact(name, "1", 1)); !errors.Is(err, devices.ErrInvalid) {
				t.Errorf("%s of %s: %v", name, d.Name, err)
			}
		}
	}
}

// A report is taken whole or not at all.
func TestAReportIsTakenWholeOrRefused(t *testing.T) {
	w := newWorld(t)
	d := w.mustCreate(t, w.a, laptop("front-desk"))
	bad := []devices.FactIn{
		fact("os.version", "15.4", 1),
		{Name: "Bad Name", Value: text("x"), SeenAt: at(1)},
	}
	if _, err := w.report(t, w.a, d, "agent", true, bad...); !errors.Is(err, devices.ErrInvalid) {
		t.Fatalf("a report with a bad name: %v", err)
	}
	for name, facts := range map[string][]devices.FactIn{
		"empty":     nil,
		"twice":     {fact("os.version", "1", 1), fact("os.version", "2", 1)},
		"null":      {{Name: "os.version", Value: []byte("null"), SeenAt: at(1)}},
		"not json":  {{Name: "os.version", Value: []byte("15.4.x"), SeenAt: at(1)}},
		"too large": {{Name: "os.version", Value: text(string(make([]byte, 5000))), SeenAt: at(1)}},
	} {
		if _, err := w.report(t, w.a, d, "agent", true, facts...); !errors.Is(err, devices.ErrInvalid) {
			t.Errorf("a report that is %s: %v", name, err)
		}
	}
	if got := w.facts(t, w.a, d); len(got) != 0 {
		t.Errorf("a refused report left facts: %v", got)
	}
	if _, err := w.report(t, w.b, d, "agent", true, fact("os.version", "1", 1)); !errors.Is(err, devices.ErrNotFound) {
		t.Errorf("a report to another Organization's device: %v", err)
	}
}

// DEV-4 in the records: a device that has not reported within the window is silent, and one that never did is never; neither is
// reporting. The window is a setting of the Organization.
func TestADeviceThatHasNotReportedWithinItsWindowIsNotReporting(t *testing.T) {
	w := newWorld(t)
	d := w.mustCreate(t, w.a, laptop("front-desk"))
	window := 24 * time.Hour
	if got := d.ReportingAt(at(0), window); got != devices.Never {
		t.Errorf("before the first report: %s", got)
	}
	if _, err := w.report(t, w.a, d, "agent", true, fact("os.version", "15.4", 0)); err != nil {
		t.Fatal(err)
	}
	d = w.mustGet(t, w.a, d.ID)
	for _, c := range []struct {
		after time.Duration
		want  devices.Reporting
	}{{time.Hour, devices.Reported}, {24 * time.Hour, devices.Reported}, {24*time.Hour + time.Second, devices.Silent}, {30 * 24 * time.Hour, devices.Silent}} {
		if got := d.ReportingAt(at(0).Add(c.after), window); got != c.want {
			t.Errorf("%s after the report: %s, want %s", c.after, got, c.want)
		}
	}
}

// The most facts a device holds is a setting of the Organization: a report that would pass it is refused whole, and one that
// only updates what the device holds is not.
func TestTheMostFactsADeviceHoldsIsASetting(t *testing.T) {
	w := newWorld(t)
	d := w.mustCreate(t, w.a, laptop("front-desk"))
	if err := w.cell.SetModuleSetting(t.Context(), w.a.Organization(), devices.Name, devices.SettingMaxFacts, "10"); err != nil {
		t.Fatal(err)
	}
	var ten []devices.FactIn
	for i := range 10 {
		ten = append(ten, fact(fmt.Sprintf("n.f%d", i), "x", 1))
	}
	if _, err := w.report(t, w.a, d, "agent", true, ten...); err != nil {
		t.Fatalf("ten facts: %v", err)
	}
	if _, err := w.report(t, w.a, d, "agent", true, fact("n.eleventh", "x", 1)); !errors.Is(err, devices.ErrInvalid) {
		t.Errorf("an eleventh fact: %v", err)
	}
	if _, err := w.report(t, w.a, d, "agent", true, fact("n.f1", "y", 2)); err != nil {
		t.Errorf("an update of a fact the device holds: %v", err)
	}
	if got := w.facts(t, w.a, d); len(got) != 10 {
		t.Errorf("facts: %d", len(got))
	}
	// Another Organization keeps the default.
	other := w.mustCreate(t, w.b, laptop("other"))
	if _, err := w.report(t, w.b, other, "agent", true, append(ten, fact("n.eleventh", "x", 1))...); err != nil {
		t.Errorf("eleven facts in the other Organization: %v", err)
	}
}

func TestTheFactsPageInTheOrderOfTheirNamesAndSources(t *testing.T) {
	w := newWorld(t)
	d := w.mustCreate(t, w.a, laptop("front-desk"))
	if _, err := w.report(t, w.a, d, "agent", true, fact("b.one", "1", 1), fact("a.one", "1", 1), fact("c.one", "1", 1)); err != nil {
		t.Fatal(err)
	}
	if _, err := w.report(t, w.a, d, "manual", false, fact("b.one", "2", 1)); err != nil {
		t.Fatal(err)
	}
	var seen []string
	name, source := "", ""
	for {
		var page []devices.Fact
		if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) (err error) {
			page, err = w.r.ListFacts(ctx, u, d.ID, name, source, 2)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		for _, f := range page {
			seen = append(seen, f.Name+"/"+f.Source)
		}
		if len(page) < 2 {
			break
		}
		name, source = page[len(page)-1].Name, page[len(page)-1].Source
	}
	if fmt.Sprint(seen) != "[a.one/agent b.one/agent b.one/manual c.one/agent]" {
		t.Errorf("paged facts: %v", seen)
	}
	err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
		_, err := w.r.ListFacts(ctx, u, uuid.New(), "", "", 2)
		return err
	})
	if !errors.Is(err, devices.ErrNotFound) {
		t.Errorf("the facts of no device: %v", err)
	}
}
