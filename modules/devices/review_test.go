package devices_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/devices"
)

// holdOpen keeps the unit it is called in open until release is closed, once the work it was given is done and said so on done.
func holdOpen(t *testing.T, done chan<- struct{}, release <-chan struct{}) {
	close(done)
	select {
	case <-release:
	case <-after(t, 30*time.Second):
	}
}

// after is closed once d has passed, or the test has ended.
func after(t *testing.T, d time.Duration) <-chan struct{} {
	ctx, cancel := context.WithTimeout(t.Context(), d)
	t.Cleanup(cancel)
	return ctx.Done()
}

// holdTargetRetirement retires a target in a unit that stays open until release is closed: the retirement is not seen by any other
// unit until then. It says on retired when the target is retired, and sends the error of the unit on result.
func (w *world) holdTargetRetirement(t *testing.T, tg devices.Target, retired chan<- struct{}, release <-chan struct{}, result chan<- error) {
	result <- w.run(t, func(ctx context.Context, u *work.Unit) error {
		if _, err := w.r.RetireTarget(ctx, u, tg.ID, tg.Version); err != nil {
			close(retired)
			return err
		}
		holdOpen(t, retired, release)
		return nil
	})
}

// holdVersionRetirement is holdTargetRetirement for the retirement of a version of a profile.
func (w *world) holdVersionRetirement(t *testing.T, p devices.Profile, number int, retired chan<- struct{}, release <-chan struct{}, result chan<- error) {
	result <- w.run(t, func(ctx context.Context, u *work.Unit) error {
		if _, err := w.r.RetireVersion(ctx, u, p.ID, number); err != nil {
			close(retired)
			return err
		}
		holdOpen(t, retired, release)
		return nil
	})
}

// moveAssignment moves an assignment to a version and sends the error on result.
func (w *world) moveAssignment(t *testing.T, a devices.Assignment, number int, result chan<- error) {
	result <- w.run(t, func(ctx context.Context, u *work.Unit) error {
		_, err := w.r.MoveAssignment(ctx, u, a.ID, a.Version, number)
		return err
	})
}

// makeAssignment makes an assignment and sends the error on result.
func (w *world) makeAssignment(t *testing.T, tg devices.Target, p devices.Profile, number int, result chan<- error) {
	_, err := w.assign(t, w.a, tg, p, number)
	result <- err
}

// mustWait fails the test when the call answers within a moment: it should be waiting for a retirement.
func mustWait(t *testing.T, what string, answer <-chan error) {
	t.Helper()
	select {
	case err := <-answer:
		t.Fatalf("%s did not wait for the retirement: %v", what, err)
	case <-after(t, 500*time.Millisecond):
	}
}

// An assignment cannot be made on a target while the target is being retired: the retirement holds the target, the assignment waits
// for it, and then finds the target retired, so no live assignment ever names a retired target.
func TestAnAssignmentCannotBeMadeOnATargetThatIsBeingRetired(t *testing.T) {
	w := newWorld(t)
	p := w.profile(t, w.a, "baseline")
	w.mustVersion(t, w.a, p, `{"a":1}`)
	tg := w.target(t, w.a, "clinic")
	retired, release := make(chan struct{}), make(chan struct{})
	retire, assign := make(chan error, 1), make(chan error, 1)
	go w.holdTargetRetirement(t, tg, retired, release, retire)
	<-retired
	go w.makeAssignment(t, tg, p, 1, assign)
	mustWait(t, "the assignment", assign)
	close(release)
	if err := <-retire; err != nil {
		t.Fatalf("the retirement: %v", err)
	}
	wantErr(t, "the assignment after the retirement", <-assign, devices.ErrRetired)
	if live := w.liveAssignments(t, w.a); live != 0 {
		t.Errorf("%d live assignments name a retired target", live)
	}
}

// An assignment cannot be moved to a version while the version is being retired.
func TestAnAssignmentCannotBeMovedToAVersionThatIsBeingRetired(t *testing.T) {
	w := newWorld(t)
	p, _, a := w.assigned(t)
	retired, release := make(chan struct{}), make(chan struct{})
	retire, move := make(chan error, 1), make(chan error, 1)
	go w.holdVersionRetirement(t, p, 2, retired, release, retire)
	<-retired
	go w.moveAssignment(t, a, 2, move)
	mustWait(t, "the move", move)
	close(release)
	if err := <-retire; err != nil {
		t.Fatalf("the retirement: %v", err)
	}
	wantErr(t, "the move after the retirement", <-move, devices.ErrRetired)
	var got devices.Assignment
	err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) (err error) {
		got, err = w.r.GetAssignment(ctx, u, a.ID)
		return err
	})
	if err != nil || got.VersionNumber != 1 {
		t.Errorf("the assignment after the refused move: %+v, %v", got, err)
	}
}

// liveAssignments counts the live assignments of an Organization.
func (w *world) liveAssignments(t *testing.T, scope tenancy.Scope) int {
	t.Helper()
	n := 0
	err := w.do(t, scope, true, func(ctx context.Context, u *work.Unit) error {
		all, err := w.r.ListAssignments(ctx, u, uuid.Nil, uuid.Nil, 100)
		for _, a := range all {
			if a.Live {
				n++
			}
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// The content of a version is kept as the text its checksum is of, and shown as it is: a number is not written back in another
// form (1e2 is not 100, -0 is not 0), whether the version is read by itself or in a list.
func TestTheContentOfAVersionIsTheTextItsChecksumIsOf(t *testing.T) {
	w := newWorld(t)
	p := w.profile(t, w.a, "baseline")
	for _, c := range []struct{ given, want string }{
		{`{"a":1e2,"b":-0,"c":1.0,"d":1E+2}`, `{"a":1e2,"b":-0,"c":1.0,"d":1E+2}`},
		{`{ "z": 1, "a": {"y": 2, "b": 3} }`, `{"a":{"b":3,"y":2},"z":1}`},
		{"{}\n  \n", `{}`},
	} {
		v := w.mustVersion(t, w.a, p, c.given)
		sum := sha256.Sum256([]byte(c.want))
		if string(v.Content) != c.want || v.Checksum != hex.EncodeToString(sum[:]) {
			t.Errorf("%s made %s with checksum %s", c.given, v.Content, v.Checksum)
		}
		var read devices.ProfileVersion
		var listed []devices.ProfileVersion
		err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) (err error) {
			if read, err = w.r.GetVersion(ctx, u, p.ID, v.Number); err == nil {
				listed, err = w.r.ListVersions(ctx, u, p.ID, v.Number-1, 1)
			}
			return err
		})
		if err != nil || len(listed) != 1 {
			t.Fatalf("read: %v", err)
		}
		for what, got := range map[string]devices.ProfileVersion{"created": v, "read": read, "listed": listed[0]} {
			hash := sha256.Sum256(got.Content)
			if string(got.Content) != c.want || got.Checksum != v.Checksum || hex.EncodeToString(hash[:]) != got.Checksum {
				t.Errorf("%s %s: %s with checksum %s", what, c.given, got.Content, got.Checksum)
			}
		}
	}
}

// Nothing may follow the one JSON object of a version: not text that is no JSON, not a second value, not a closing bracket.
func TestAVersionIsRefusedAnythingAfterItsObject(t *testing.T) {
	w := newWorld(t)
	p := w.profile(t, w.a, "baseline")
	for _, content := range []string{`{} x`, `{}}`, `{} {}`, `{"a":1}]`, `{"a":1} 2`, `{}garbage`} {
		_, err := w.version(t, w.a, p, content)
		wantErr(t, fmt.Sprintf("the content %q", content), err, devices.ErrInvalid)
	}
	if got := w.getProfile(t, w.a, p.ID); got.LatestNumber != 0 {
		t.Errorf("a refusal numbered a version: %d", got.LatestNumber)
	}
}

// The rule of what a personal device may be asked for follows the ownership, whatever the control level, and it reads a name the
// way it is meant: in lower case, with an underscore or a dash as a dot. It holds names only; the module says nothing of values.
func TestWhatAPersonalDeviceMayBeAskedForFollowsItsOwnershipAndTheNameInAnySpelling(t *testing.T) {
	w := newWorld(t)
	inventoried := w.mustCreate(t, w.a, devices.NewDevice{Name: "own", Platform: "mobile-os", Form: "phone", Ownership: devices.Personal, ControlLevel: devices.InventoryOnly})
	managed := w.mustCreate(t, w.a, devices.NewDevice{Name: "work", Platform: "mobile-os", Form: "phone", Ownership: devices.Personal, ControlLevel: devices.WorkProfile})
	owned := w.mustCreate(t, w.a, laptop("front-desk"))
	refused := []string{"apps", "apps.installed", "apps_installed", "apps-installed", "apps_personal_count", "apps-personal", "apps.workshop", "apps_workshop.x"}
	for _, d := range []devices.Device{inventoried, managed} {
		for _, name := range refused {
			_, err := w.report(t, w.a, d, "agent", true, fact(name, "x", 1))
			wantErr(t, fmt.Sprintf("%s of the %s personal device", name, d.ControlLevel), err, devices.ErrInvalid)
		}
		for _, name := range []string{"apps.work.mail", "apps_work_mail", "apps-work-mail", "appsx.y", "os.version"} {
			if _, err := w.report(t, w.a, d, "agent", true, fact(name, "x", 1)); err != nil {
				t.Errorf("%s of the %s personal device: %v", name, d.ControlLevel, err)
			}
		}
	}
	for _, d := range []devices.Device{inventoried, managed, owned} {
		for _, name := range []string{"location", "location.latitude", "location_latitude", "location-latitude", "location_city.name"} {
			_, err := w.report(t, w.a, d, "agent", true, fact(name, "1", 1))
			wantErr(t, fmt.Sprintf("%s of %s", name, d.Name), err, devices.ErrInvalid)
		}
		if _, err := w.report(t, w.a, d, "agent", true, fact("locations.count", "1", 1)); err != nil {
			t.Errorf("a name that only begins like location: %v", err)
		}
	}
	if _, err := w.report(t, w.a, owned, "agent", true, fact("apps_installed", "2", 1)); err != nil {
		t.Errorf("the apps of an organization's device: %v", err)
	}
}

// A time seen later than the clock is refused, with no allowance: just before now and now are taken, just after is not.
func TestATimeSeenIsNeverLaterThanTheClock(t *testing.T) {
	w := newWorld(t)
	d := w.mustCreate(t, w.a, laptop("front-desk"))
	at := func(name string, seen time.Time) error {
		_, err := w.report(t, w.a, d, "agent", true, devices.FactIn{Name: name, Value: text("x"), SeenAt: seen})
		return err
	}
	if err := at("n.before", now.Add(-time.Nanosecond)); err != nil {
		t.Errorf("just before now: %v", err)
	}
	if err := at("n.now", now); err != nil {
		t.Errorf("now: %v", err)
	}
	for _, later := range []time.Duration{time.Nanosecond, time.Second, time.Minute, 4 * time.Minute} {
		wantErr(t, fmt.Sprintf("%s after now", later), at("n.after", now.Add(later)), devices.ErrInvalid)
	}
}

// A report holds at most MaxFactsPerReport facts, and the limit is held before the device is looked up or any fact is read.
func TestAReportOverItsLimitIsRefusedBeforeAnythingIsLookedUp(t *testing.T) {
	w := newWorld(t)
	d := w.mustCreate(t, w.a, laptop("front-desk"))
	many := func(n int) []devices.FactIn {
		var out []devices.FactIn
		for i := range n {
			out = append(out, fact(fmt.Sprintf("n.f%03d", i), "x", 1))
		}
		return out
	}
	run := func(id uuid.UUID, facts []devices.FactIn) error {
		return w.service(t, w.a, func(ctx context.Context, u *work.Unit) error {
			_, err := w.r.ReportFacts(ctx, u, id, "agent", facts)
			return err
		})
	}
	wantErr(t, "a report of one fact more than the limit, for no device", run(uuid.New(), many(devices.MaxFactsPerReport+1)), devices.ErrInvalid)
	wantErr(t, "the same for a device", run(d.ID, many(devices.MaxFactsPerReport+1)), devices.ErrInvalid)
	if got := w.facts(t, w.a, d); len(got) != 0 {
		t.Errorf("a refused report left %d facts", len(got))
	}
	if err := run(d.ID, many(devices.MaxFactsPerReport)); err != nil {
		t.Errorf("a report of the limit: %v", err)
	}
	wantErr(t, "a report of the limit for no device", run(uuid.New(), many(devices.MaxFactsPerReport)), devices.ErrNotFound)
}

// A target, a profile or a version that is another Organization's, or that does not exist, is the same answer, "no such record", on
// creating and on moving an assignment, and an error of the database is not read as one.
func TestAnAssignmentThatNamesWhatIsNotTheOrganizationsIsNotFoundLikeWhatDoesNotExist(t *testing.T) {
	w := newWorld(t)
	p, tg, a := w.assigned(t)
	foreignProfile := w.profile(t, w.b, "baseline")
	w.mustVersion(t, w.b, foreignProfile, `{}`)
	foreignTarget := w.target(t, w.b, "clinic")
	missing := devices.Profile{ID: uuid.New()}
	for name, in := range map[string]devices.NewAssignment{
		"a target of another Organization":  {Target: foreignTarget.ID, Profile: p.ID, Number: 1},
		"a target that is not there":        {Target: uuid.New(), Profile: p.ID, Number: 1},
		"a profile of another Organization": {Target: tg.ID, Profile: foreignProfile.ID, Number: 1},
		"a profile that is not there":       {Target: tg.ID, Profile: missing.ID, Number: 1},
		"a version that is not there":       {Target: tg.ID, Profile: p.ID, Number: 77},
		"a version number beyond any":       {Target: tg.ID, Profile: p.ID, Number: 1 << 31},
	} {
		err := w.run(t, func(ctx context.Context, u *work.Unit) error { _, e := w.r.CreateAssignment(ctx, u, in); return e })
		wantErr(t, name, err, devices.ErrNotFound)
	}
	for name, id := range map[string]uuid.UUID{"an assignment of another Organization": a.ID, "an assignment that is not there": uuid.New()} {
		err := w.do(t, w.b, false, func(ctx context.Context, u *work.Unit) error { _, e := w.r.MoveAssignment(ctx, u, id, 1, 1); return e })
		wantErr(t, "moving "+name, err, devices.ErrNotFound)
	}
	err := w.run(t, func(ctx context.Context, u *work.Unit) error {
		_, e := w.r.MoveAssignment(ctx, u, a.ID, a.Version, 77)
		return e
	})
	wantErr(t, "moving to a version that is not there", err, devices.ErrNotFound)
	// A refusal of the database is its own error, not "no such record".
	err = w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
		_, e := w.r.CreateAssignment(ctx, u, devices.NewAssignment{Target: tg.ID, Profile: p.ID, Number: 2})
		return e
	})
	if err == nil || errors.Is(err, devices.ErrNotFound) {
		t.Errorf("a creation in a unit that may not write: %v", err)
	}
}

// Over the API the same: the answer for another Organization's target, profile or version is the answer for one that is not there,
// and a list narrowed to such a target is an empty page, as a search of the trail by a target is.
func TestTheAssignmentOperationsAnswerAForeignRecordAsAnAbsentOne(t *testing.T) {
	w := newServerWorld(t)
	profile := fmt.Sprint(w.call(t, "POST", "/device-profiles", `{"name":"baseline"}`, "Idempotency-Key", key()).body["id"])
	w.call(t, "POST", "/device-profiles/"+profile+"/versions", `{"content":"{}"}`, "Idempotency-Key", key())
	target := fmt.Sprint(w.call(t, "POST", "/device-targets", `{"name":"clinic","expression":"true"}`, "Idempotency-Key", key()).body["id"])
	other := wall.NewOrganization(t, w.cell, "other")
	var otherTarget devices.Target
	err := w.units.Do(actortest.User(t.Context(), person, uuid.New()), other, false, func(ctx context.Context, u *work.Unit) (err error) {
		otherTarget, err = w.r.CreateTarget(ctx, u, devices.NewTarget{Name: "clinic", Expression: "true"})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	foreign := otherTarget.ID.String()
	absent := uuid.NewString()
	create := func(target string, version int) answer {
		return w.call(t, "POST", "/device-assignments", fmt.Sprintf(`{"target":"%s","profile":"%s","profile_version":%d}`, target, profile, version), "Idempotency-Key", key())
	}
	a, b := create(foreign, 1), create(absent, 1)
	expect(t, "a target of another Organization", a, http.StatusNotFound)
	expect(t, "a target that is not there", b, http.StatusNotFound)
	if a.body["detail"] != b.body["detail"] || a.body["code"] != b.body["code"] {
		t.Errorf("not the same answer: %v and %v", a.body, b.body)
	}
	expect(t, "a version that is not there", create(target, 9), http.StatusNotFound)
	for _, id := range []string{foreign, absent} {
		page := w.call(t, "GET", "/device-assignments?target="+id, "")
		expect(t, "the assignments of a target that is not the Organization's", page, 200)
		if n := len(items(t, page)); n != 0 {
			t.Errorf("%d assignments of %s", n, id)
		}
	}
}

// The ETag of a device says whether it is reporting, which the clock and the Organization's window decide: a copy read as reporting
// is not the same copy once the window ended, so a conditional read and a conditional change see it.
func TestTheETagOfADeviceFollowsWhetherItIsReporting(t *testing.T) {
	w := newServerWorld(t)
	id := fmt.Sprint(w.call(t, "POST", "/devices", newLaptop, "Idempotency-Key", key()).body["id"])
	seen := now.Add(-90 * time.Minute).Format(time.RFC3339)
	w.call(t, "POST", "/devices/"+id+"/facts", fmt.Sprintf(`{"facts":[{"name":"os.version","value":"15","seen_at":"%s"}]}`, seen), "Idempotency-Key", key())
	first := w.call(t, "GET", "/devices/"+id, "")
	expect(t, "reporting", first, 200, "reporting", "reporting")
	if same := w.call(t, "GET", "/devices/"+id, "", "If-None-Match", first.etag); same.status != http.StatusNotModified {
		t.Errorf("an unchanged device read again: %d", same.status)
	}
	if err := w.cell.SetModuleSetting(t.Context(), w.scope.Organization(), devices.Name, devices.SettingReportWindow, "1"); err != nil {
		t.Fatal(err)
	}
	second := w.call(t, "GET", "/devices/"+id, "", "If-None-Match", first.etag)
	expect(t, "the same device after the window ended", second, 200, "reporting", "silent")
	if second.etag == first.etag || strings.TrimSpace(second.etag) == "" {
		t.Errorf("the ETag did not change with the status: %q and %q", first.etag, second.etag)
	}
	expect(t, "a change from the copy read as reporting", w.call(t, "PATCH", "/devices/"+id, `{"name":"late"}`, "If-Match", first.etag, "Idempotency-Key", key()), 412)
	expect(t, "a change from the copy read as silent", w.call(t, "PATCH", "/devices/"+id, `{"name":"on time"}`, "If-Match", second.etag, "Idempotency-Key", key()), 200, "name", "on time")
}
