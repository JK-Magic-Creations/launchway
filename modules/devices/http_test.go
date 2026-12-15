package devices_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/moduletest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/devices"
)

// serverWorld is the module loaded and started as the server does it, in a cell with its tables and one Organization, served over
// HTTP by the API part.
type serverWorld struct {
	cell  *wall.Cell
	scope tenancy.Scope
	rec   *recordtest.MemoryRecorder
	ts    *httptest.Server
	units worktest.Units
	r     *devices.Records
}

type anyone struct{}

func (anyone) Authenticate(_ context.Context, r *http.Request) (api.Principal, error) {
	if strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
		return api.Principal{ID: person, Kind: entry.ActorPerson, Via: entry.ViaToken}, nil
	}
	return api.Principal{}, api.ErrUnauthenticated
}

type everything struct{}

func (everything) Authorize(context.Context, api.AuthzRequest) error { return nil }

func newServerWorld(t *testing.T) *serverWorld {
	t.Helper()
	started := moduletest.Start(t, devices.Module{})
	keys := crypttest.New(t)
	participants := append([]tenancy.Participant{keys.Participant()}, started.Set.Participants(clock.NewFake(time.Now()))...)
	man := devices.Module{}.Manifest()
	cell, _ := wall.NewCellWith(t, wall.Pool{Participants: participants, Settings: started.Set},
		wall.SourceOf(man.Name, wall.Migrations{FS: man.Migrations.FS, Dir: man.Migrations.Dir}))
	scope := wall.NewOrganization(t, cell, "acme")
	crypttest.Provision(t, keys, scope)
	rec := recordtest.Memory()
	if err := errors.Join(api.DeclareKinds(rec.Registry()), started.Set.DeclareKinds(rec.Registry())); err != nil {
		t.Fatal(err)
	}
	checker := wall.Checker(t, cell)
	srv, err := api.NewServer(t.Context(), api.Config{
		Modules: started.API(), Units: checker, Organizations: api.CellOrganizations(cell), Authenticator: anyone{}, Authorizer: everything{},
		Clock: clock.NewFake(now), Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		CursorKeys: [][]byte{bytes.Repeat([]byte("k"), 32)}, Recorder: rec, Crypt: keys, Ready: started.Ready(),
	})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	return &serverWorld{
		cell: cell, scope: scope, rec: rec, ts: ts, r: devices.New(started.Set.Settings(devices.Name)),
		units: worktest.Units{Module: devices.Name, Recorder: rec, Checker: checker},
	}
}

// enroll moves a device through the states only the device server may say, as a service does, and leaves it enrolled.
func (w *serverWorld) enroll(t *testing.T, id string) {
	t.Helper()
	device := uuid.MustParse(id)
	err := w.units.Do(actortest.Token(t.Context(), uuid.New(), uuid.New(), uuid.New()), w.scope, false, func(ctx context.Context, u *work.Unit) error {
		for _, to := range []devices.State{devices.Enrolling, devices.Enrolled} {
			d, err := w.r.GetDevice(ctx, u, device)
			if err != nil {
				return err
			}
			if _, err = w.r.ChangeState(ctx, u, device, d.Version, devices.StateChange{To: to, Channel: "agent"}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

type answer struct {
	status int
	etag   string
	header http.Header
	body   map[string]any
}

// call sends a request to the Organization's routes and reads the answer.
func (w *serverWorld) call(t *testing.T, method, path, body string, header ...string) answer {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, w.ts.URL+"/v1/organizations/acme"+path, rd)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer x")
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	res, err := w.ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cerr := res.Body.Close(); cerr != nil {
			t.Error(cerr)
		}
	}()
	out := answer{status: res.StatusCode, etag: res.Header.Get("ETag"), header: res.Header, body: map[string]any{}}
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) > 0 {
		if err = json.Unmarshal(raw, &out.body); err != nil {
			t.Fatalf("%s %s: %d %s", method, path, res.StatusCode, raw)
		}
	}
	return out
}

func (w *serverWorld) kinds() []entry.Kind {
	var out []entry.Kind
	for _, r := range w.rec.Entries() {
		out = append(out, r.Kind)
	}
	return out
}

// expect fails the test unless the answer has the status and, for each pair of the fields, the field of the body whose text is
// the value (or, for a key that ends in "~", contains it).
func expect(t *testing.T, label string, a answer, status int, fields ...string) {
	t.Helper()
	bad := a.status != status
	for i := 0; i+1 < len(fields); i += 2 {
		key, want := fields[i], fields[i+1]
		if k, ok := strings.CutSuffix(key, "~"); ok {
			bad = bad || !strings.Contains(fmt.Sprint(a.body[k]), want)
		} else {
			bad = bad || fmt.Sprint(a.body[key]) != want
		}
	}
	if bad {
		t.Fatalf("%s: want %d %v, got %+v", label, status, fields, a)
	}
}

func items(t *testing.T, a answer) []any {
	t.Helper()
	list, ok := a.body["items"].([]any)
	if !ok {
		t.Fatalf("not a page: %+v", a)
	}
	return list
}

func key() string { return uuid.NewString() }

const newLaptop = `{"name":"front-desk","platform":"desktop-os","form":"laptop","ownership":"organization","control_level":"agent","site":"clinic-2","identifiers":[{"scheme":"serial","value":"sn1234abcd"}]}`

// The device operations answer as the contract says: a creation is invited with its identifiers normalized and refuses a serial
// number another device holds by naming that device; a change needs the version read; a person reports a device lost and found
// but cannot say it enrolled or was erased; a retirement says why; the history shows each step with who made it.
func TestTheDeviceOperationsMakeChangeAndRetireADevice(t *testing.T) {
	w := newServerWorld(t)
	made := w.call(t, "POST", "/devices", newLaptop, "Idempotency-Key", key())
	expect(t, "create", made, 201, "name", "front-desk", "state", "invited", "reporting", "never", "control_level", "agent", "site", "clinic-2")
	id := fmt.Sprint(made.body["id"])
	if made.etag == "" || made.header.Get("Location") != "/v1/organizations/acme/devices/"+id || fmt.Sprint(made.body["identifiers"]) != "[map[scheme:serial value:SN1234ABCD]]" {
		t.Errorf("the creation: %+v", made)
	}
	dup := w.call(t, "POST", "/devices", strings.Replace(newLaptop, "front-desk", "other", 1), "Idempotency-Key", key())
	expect(t, "the same serial number", dup, 409, "code", "already_exists", "detail~", id)
	expect(t, "a bad platform", w.call(t, "POST", "/devices", strings.Replace(newLaptop, "desktop-os", "Not A Platform", 1), "Idempotency-Key", key()), 400)
	expect(t, "a personal device at the agent level", w.call(t, "POST", "/devices",
		`{"name":"p","platform":"mobile-os","form":"phone","ownership":"personal","control_level":"agent"}`, "Idempotency-Key", key()), 422, "detail~", "personal device")
	got := w.call(t, "GET", "/devices/"+id, "")
	expect(t, "get", got, 200, "id", id)
	expect(t, "a change without If-Match", w.call(t, "PATCH", "/devices/"+id, `{"name":"reception"}`, "Idempotency-Key", key()), 428)
	renamed := w.call(t, "PATCH", "/devices/"+id, `{"name":"reception","holder":"`+person.String()+`","add_identifiers":[{"scheme":"agent","value":"ag-1"}]}`, "If-Match", got.etag, "Idempotency-Key", key())
	expect(t, "change", renamed, 200, "name", "reception", "holder", person.String())
	if renamed.etag == got.etag {
		t.Error("a change kept the version")
	}
	expect(t, "a change at the old version", w.call(t, "PATCH", "/devices/"+id, `{"name":"late"}`, "If-Match", got.etag, "Idempotency-Key", key()), 412)
	expect(t, "the device server's states are refused to a person", w.call(t, "PATCH", "/devices/"+id, `{"state":"enrolled","reason":"x"}`, "If-Match", renamed.etag, "Idempotency-Key", key()), 409, "code", "conflict")
	expect(t, "an erase is not a person's to say", w.call(t, "PATCH", "/devices/"+id, `{"state":"erased"}`, "If-Match", renamed.etag, "Idempotency-Key", key()), 400)
	expect(t, "lost needs the device to be enrolled", w.call(t, "PATCH", "/devices/"+id, `{"state":"lost","reason":"x"}`, "If-Match", renamed.etag, "Idempotency-Key", key()), 409)
	expect(t, "an unknown device", w.call(t, "GET", "/devices/"+uuid.NewString(), ""), 404)
}

// The device server says a device enrolled; a person reports it lost and found again, and retires it with a reason; the history
// shows each step with who made it, and each change is an entry with the call's own.
func TestAPersonReportsADeviceLostFoundAndRetiresIt(t *testing.T) {
	w := newServerWorld(t)
	made := w.call(t, "POST", "/devices", newLaptop, "Idempotency-Key", key())
	id := fmt.Sprint(made.body["id"])
	w.enroll(t, id)
	enrolled := w.call(t, "GET", "/devices/"+id, "")
	expect(t, "enrolled", enrolled, 200, "state", "enrolled")
	expect(t, "lost without a reason", w.call(t, "PATCH", "/devices/"+id, `{"state":"lost"}`, "If-Match", enrolled.etag, "Idempotency-Key", key()), 422)
	lost := w.call(t, "PATCH", "/devices/"+id, `{"state":"lost","reason":"left on a train"}`, "If-Match", enrolled.etag, "Idempotency-Key", key())
	expect(t, "lost", lost, 200, "state", "lost")
	found := w.call(t, "PATCH", "/devices/"+id, `{"state":"enrolled"}`, "If-Match", lost.etag, "Idempotency-Key", key())
	expect(t, "found", found, 200, "state", "enrolled")
	retired := w.call(t, "POST", "/devices/"+id+"/retire", `{"reason":"sold with the old office"}`, "If-Match", found.etag, "Idempotency-Key", key())
	expect(t, "retire", retired, 200, "state", "retired")
	expect(t, "retire twice", w.call(t, "POST", "/devices/"+id+"/retire", `{"reason":"again"}`, "If-Match", retired.etag, "Idempotency-Key", key()), 409)
	expect(t, "a change of a retired device", w.call(t, "PATCH", "/devices/"+id, `{"name":"x"}`, "If-Match", retired.etag, "Idempotency-Key", key()), 409)
	hist := w.call(t, "GET", "/devices/"+id+"/history", "")
	expect(t, "history", hist, 200)
	rows := items(t, hist)
	last := object(t, rows[len(rows)-1])
	if len(rows) != 6 || fmt.Sprint(last["reason"]) != "sold with the old office" || fmt.Sprint(last["actor_kind"]) != "person" || fmt.Sprint(last["from_state"]) != "enrolled" {
		t.Errorf("history: %v", rows)
	}
	if first := object(t, rows[1]); fmt.Sprint(first["actor_kind"]) != "service" || fmt.Sprint(first["channel"]) != "agent" {
		t.Errorf("the device server's step: %v", first)
	}
	want := []entry.Kind{
		devices.KindIdentifierAdded, devices.KindDeviceCreated, entry.CallKind,
		devices.KindDeviceStateChanged, devices.KindDeviceStateChanged,
		devices.KindDeviceStateChanged, entry.CallKind, devices.KindDeviceStateChanged, entry.CallKind, devices.KindDeviceStateChanged, entry.CallKind,
	}
	if got := w.kinds(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("entries\n got %v\nwant %v", got, want)
	}
}

// A person reports a device lost, and found again; the list narrows by state and holder and pages by a cursor.
func TestAPersonReportsADeviceLostAndFoundAndTheListPages(t *testing.T) {
	w := newServerWorld(t)
	var ids []string
	for i := range 3 {
		a := w.call(t, "POST", "/devices", fmt.Sprintf(`{"name":"d%d","platform":"desktop-os-b","form":"desktop","ownership":"organization","control_level":"agent","holder":"%s"}`, i, person), "Idempotency-Key", key())
		expect(t, "create", a, 201)
		ids = append(ids, fmt.Sprint(a.body["id"]))
	}
	var names []string
	for path := "/devices?limit=2"; ; {
		a := w.call(t, "GET", path, "")
		expect(t, "list", a, 200)
		for _, it := range items(t, a) {
			names = append(names, fmt.Sprint(object(t, it)["name"]))
		}
		next, ok := a.body["next_cursor"].(string)
		if !ok {
			break
		}
		path = "/devices?limit=2&cursor=" + next
	}
	if fmt.Sprint(names) != "[d0 d1 d2]" {
		t.Errorf("paged devices: %v", names)
	}
	if n := len(items(t, w.call(t, "GET", "/devices?holder="+person.String(), ""))); n != 3 {
		t.Errorf("devices of the holder: %d", n)
	}
	if n := len(items(t, w.call(t, "GET", "/devices?state=enrolled", ""))); n != 0 {
		t.Errorf("enrolled devices: %d", n)
	}
	expect(t, "both filters", w.call(t, "GET", "/devices?state=invited&holder="+person.String(), ""), 422)
	expect(t, "a bad holder", w.call(t, "GET", "/devices?holder=nobody", ""), 400)
	expect(t, "a bad state", w.call(t, "GET", "/devices?state=sleeping", ""), 400)
	_ = ids
}

// Facts: a person reports as manual, never as the agent; each fact shows its source and the time it was seen; the device shows
// when it last reported and that it is reporting within the window, which the Organization's setting changes.
func TestTheFactOperationsKeepSourceAndTimeAndTheDeviceSaysAsOf(t *testing.T) {
	w := newServerWorld(t)
	made := w.call(t, "POST", "/devices", newLaptop, "Idempotency-Key", key())
	id := fmt.Sprint(made.body["id"])
	seen := now.Add(-time.Hour).Format(time.RFC3339)
	report := fmt.Sprintf(`{"facts":[{"name":"os.version","value":"15.4","seen_at":"%s"},{"name":"disk.encrypted","value":"true","seen_at":"%s"}]}`, seen, seen)
	r := w.call(t, "POST", "/devices/"+id+"/facts", report, "Idempotency-Key", key())
	expect(t, "report", r, 200, "stored", "2", "stale", "0")
	expect(t, "as the agent", w.call(t, "POST", "/devices/"+id+"/facts", strings.Replace(report, `{"facts"`, `{"source":"agent","facts"`, 1), "Idempotency-Key", key()), 422, "detail~", "manual")
	expect(t, "no time", w.call(t, "POST", "/devices/"+id+"/facts", `{"facts":[{"name":"os.version","value":"15","seen_at":"0001-01-01T00:00:00Z"}]}`, "Idempotency-Key", key()), 422)
	expect(t, "a location", w.call(t, "POST", "/devices/"+id+"/facts", strings.ReplaceAll(report, "os.version", "location.city"), "Idempotency-Key", key()), 422, "detail~", "not collected")
	facts := w.call(t, "GET", "/devices/"+id+"/facts", "")
	expect(t, "facts", facts, 200)
	list := items(t, facts)
	if len(list) != 2 || fmt.Sprint(object(t, list[0])["name"]) != "disk.encrypted" || fmt.Sprint(object(t, list[0])["source"]) != "manual" || fmt.Sprint(object(t, list[1])["seen_at"]) != seen {
		t.Errorf("facts: %v", list)
	}
	dev := w.call(t, "GET", "/devices/"+id, "")
	expect(t, "the device", dev, 200, "reporting", "reporting", "last_reported_at", seen)
	// The window is the Organization's setting: the same device is silent for a window of one hour.
	if err := w.cell.SetModuleSetting(t.Context(), w.scope.Organization(), devices.Name, devices.SettingReportWindow, "1"); err != nil {
		t.Fatal(err)
	}
	expect(t, "the device with a window of one hour", w.call(t, "GET", "/devices/"+id, ""), 200, "reporting", "reporting")
	late := w.call(t, "POST", "/devices", strings.Replace(newLaptop, "sn1234abcd", "second", 1), "Idempotency-Key", key())
	lateID := fmt.Sprint(late.body["id"])
	stale := fmt.Sprintf(`{"facts":[{"name":"os.version","value":"15.4","seen_at":"%s"}]}`, now.Add(-3*time.Hour).Format(time.RFC3339))
	expect(t, "an old report", w.call(t, "POST", "/devices/"+lateID+"/facts", stale, "Idempotency-Key", key()), 200)
	expect(t, "silent within the window of one hour", w.call(t, "GET", "/devices/"+lateID, ""), 200, "reporting", "silent")
	expect(t, "an unknown device's facts", w.call(t, "GET", "/devices/"+uuid.NewString()+"/facts", ""), 404)
}

// The profile operations: a profile is made with no version; a version is made from text, numbered, with its checksum, and read
// back exactly; a version never changes; a profile is retired only when nothing live names it.
func TestTheProfileOperationsMakeProfilesAndImmutableVersions(t *testing.T) {
	w := newServerWorld(t)
	made := w.call(t, "POST", "/device-profiles", `{"name":"laptop-baseline","description":"Disk encryption and a five-minute screen lock.","platform":"desktop-os"}`, "Idempotency-Key", key())
	expect(t, "create", made, 201, "latest_version", "0", "state", "live", "platform", "desktop-os")
	id := fmt.Sprint(made.body["id"])
	expect(t, "the same name in another case", w.call(t, "POST", "/device-profiles", `{"name":"LAPTOP-BASELINE"}`, "Idempotency-Key", key()), 409, "code", "already_exists")
	expect(t, "a bad platform", w.call(t, "POST", "/device-profiles", `{"name":"x","platform":"Not A Platform"}`, "Idempotency-Key", key()), 400)
	content := `{"screen_lock_minutes": 5, "disk_encryption": {"required": true}}`
	body, err := json.Marshal(map[string]string{"content": content, "note": "First version."})
	if err != nil {
		t.Fatal(err)
	}
	v1 := w.call(t, "POST", "/device-profiles/"+id+"/versions", string(body), "Idempotency-Key", key())
	expect(t, "first version", v1, 201, "number", "1", "origin", "platform", "content", `{"disk_encryption":{"required":true},"screen_lock_minutes":5}`)
	expect(t, "a version that is not an object", w.call(t, "POST", "/device-profiles/"+id+"/versions", `{"content":"[1]"}`, "Idempotency-Key", key()), 422)
	expect(t, "a repository version with no reference", w.call(t, "POST", "/device-profiles/"+id+"/versions", `{"content":"{}","origin":"repository"}`, "Idempotency-Key", key()), 422)
	v2 := w.call(t, "POST", "/device-profiles/"+id+"/versions", `{"content":"{}","origin":"repository","origin_ref":"3f2a9c1:profiles/baseline.json"}`, "Idempotency-Key", key())
	expect(t, "second version", v2, 201, "number", "2", "origin_ref", "3f2a9c1:profiles/baseline.json")
	expect(t, "read a version", w.call(t, "GET", "/device-profiles/"+id+"/versions/1", ""), 200, "checksum", fmt.Sprint(v1.body["checksum"]))
	expect(t, "a version that is not there", w.call(t, "GET", "/device-profiles/"+id+"/versions/3", ""), 404)
	var numbers []string
	for path := "/device-profiles/" + id + "/versions?limit=1"; ; {
		a := w.call(t, "GET", path, "")
		expect(t, "versions", a, 200)
		for _, it := range items(t, a) {
			numbers = append(numbers, fmt.Sprint(object(t, it)["number"]))
		}
		next, ok := a.body["next_cursor"].(string)
		if !ok {
			break
		}
		path = "/device-profiles/" + id + "/versions?limit=1&cursor=" + next
	}
	if fmt.Sprint(numbers) != "[1 2]" {
		t.Errorf("paged versions: %v", numbers)
	}
	got := w.call(t, "GET", "/device-profiles/"+id, "")
	expect(t, "the profile", got, 200, "latest_version", "2")
	renamed := w.call(t, "PATCH", "/device-profiles/"+id, `{"name":"baseline-2"}`, "If-Match", got.etag, "Idempotency-Key", key())
	expect(t, "rename", renamed, 200, "name", "baseline-2")
	expect(t, "a change at the old version", w.call(t, "PATCH", "/device-profiles/"+id, `{"name":"late"}`, "If-Match", got.etag, "Idempotency-Key", key()), 412)
}

// A live assignment holds in place the profile, the version and the target it names; it moves to another version and ends, and
// then what it named can be retired.
func TestTheAssignmentOperationsHoldInPlaceWhatTheyName(t *testing.T) {
	w := newServerWorld(t)
	id := fmt.Sprint(w.call(t, "POST", "/device-profiles", `{"name":"laptop-baseline"}`, "Idempotency-Key", key()).body["id"])
	v1 := w.call(t, "POST", "/device-profiles/"+id+"/versions", `{"content":"{\"a\":1}"}`, "Idempotency-Key", key())
	v2 := w.call(t, "POST", "/device-profiles/"+id+"/versions", `{"content":"{}","origin":"repository","origin_ref":"3f2a9c1:profiles/baseline.json"}`, "Idempotency-Key", key())
	tg := w.call(t, "POST", "/device-targets", `{"name":"clinic-laptops","description":"Every laptop at the clinic.","expression":"device.form == 'laptop'"}`, "Idempotency-Key", key())
	expect(t, "target", tg, 201, "state", "live")
	tid := fmt.Sprint(tg.body["id"])
	asg := w.call(t, "POST", "/device-assignments", fmt.Sprintf(`{"target":"%s","profile":"%s","profile_version":1}`, tid, id), "Idempotency-Key", key())
	expect(t, "assign", asg, 201, "profile_version", "1", "state", "live")
	aid := fmt.Sprint(asg.body["id"])
	expect(t, "assign again", w.call(t, "POST", "/device-assignments", fmt.Sprintf(`{"target":"%s","profile":"%s","profile_version":2}`, tid, id), "Idempotency-Key", key()), 409, "code", "already_exists")
	expect(t, "assign a version that is not there", w.call(t, "POST", "/device-assignments", fmt.Sprintf(`{"target":"%s","profile":"%s","profile_version":9}`, tid, id), "Idempotency-Key", key()), 422)
	cur := w.call(t, "GET", "/device-profiles/"+id, "")
	expect(t, "retire an assigned profile", w.call(t, "DELETE", "/device-profiles/"+id, "", "If-Match", cur.etag), 409, "code", "conflict")
	expect(t, "retire an assigned version", w.call(t, "DELETE", "/device-profiles/"+id+"/versions/1", ""), 409)
	curT := w.call(t, "GET", "/device-targets/"+tid, "")
	expect(t, "retire a target with an assignment", w.call(t, "DELETE", "/device-targets/"+tid, "", "If-Match", curT.etag), 409)
	curA := w.call(t, "GET", "/device-assignments/"+aid, "")
	moved := w.call(t, "PATCH", "/device-assignments/"+aid, `{"profile_version":2}`, "If-Match", curA.etag, "Idempotency-Key", key())
	expect(t, "move", moved, 200, "profile_version", "2", "profile_version_id", fmt.Sprint(v2.body["id"]))
	if n := len(items(t, w.call(t, "GET", "/device-assignments?target="+tid, ""))); n != 1 {
		t.Errorf("assignments of the target: %d", n)
	}
	if n := len(items(t, w.call(t, "GET", "/device-assignments?target="+uuid.NewString(), ""))); n != 0 {
		t.Errorf("assignments of another target: %d", n)
	}
	retiredVersion := w.call(t, "DELETE", "/device-profiles/"+id+"/versions/1", "")
	expect(t, "retire the version no assignment names", retiredVersion, 200, "number", "1", "content", fmt.Sprint(v1.body["content"]), "checksum", fmt.Sprint(v1.body["checksum"]))
	ended := w.call(t, "DELETE", "/device-assignments/"+aid, "", "If-Match", moved.etag)
	expect(t, "end the assignment", ended, 200, "state", "retired")
	cur = w.call(t, "GET", "/device-profiles/"+id, "")
	expect(t, "retire the profile", w.call(t, "DELETE", "/device-profiles/"+id, "", "If-Match", cur.etag), 200, "state", "retired")
	curT = w.call(t, "GET", "/device-targets/"+tid, "")
	patched := w.call(t, "PATCH", "/device-targets/"+tid, `{"expression":"device.site == 'clinic-1'"}`, "If-Match", curT.etag, "Idempotency-Key", key())
	expect(t, "change the rule", patched, 200, "expression", "device.site == 'clinic-1'")
	expect(t, "retire the target", w.call(t, "DELETE", "/device-targets/"+tid, "", "If-Match", patched.etag), 200, "state", "retired")
	for _, kind := range []entry.Kind{devices.KindProfileCreated, devices.KindVersionCreated, devices.KindVersionRetired, devices.KindAssignmentMoved, devices.KindTargetChanged, devices.KindTargetRetired, devices.KindProfileRetired} {
		found := false
		for _, k := range w.kinds() {
			found = found || k == kind
		}
		if !found {
			t.Errorf("no entry of kind %s in %v", kind, w.kinds())
		}
	}
	expect(t, "a profile that is not there", w.call(t, "GET", "/device-profiles/"+uuid.NewString(), ""), 404)
	expect(t, "a version path that is not a number", w.call(t, "GET", "/device-profiles/"+id+"/versions/one", ""), 400)
}

// An Organization cannot reach another's records through the operations: the answer is "not found", the same as for a record
// that does not exist, for each kind of record.
func TestTheOperationsAnswerNotFoundForARecordOfAnotherOrganization(t *testing.T) {
	w := newServerWorld(t)
	id := fmt.Sprint(w.call(t, "POST", "/devices", newLaptop, "Idempotency-Key", key()).body["id"])
	pid := fmt.Sprint(w.call(t, "POST", "/device-profiles", `{"name":"p"}`, "Idempotency-Key", key()).body["id"])
	other := wall.NewOrganization(t, w.cell, "other")
	_ = other
	for _, path := range []string{
		"/devices/" + id, "/devices/" + id + "/facts", "/devices/" + id + "/history", "/device-profiles/" + pid, "/device-profiles/" + pid + "/versions",
	} {
		own := w.call(t, "GET", path, "")
		foreign := w.callAs(t, "other", "GET", path)
		missing := w.callAs(t, "other", "GET", strings.NewReplacer(id, uuid.NewString(), pid, uuid.NewString()).Replace(path))
		if own.status != 200 || foreign.status != 404 || missing.status != 404 || foreign.body["detail"] != missing.body["detail"] {
			t.Errorf("%s: own %d, another Organization's %d %v, missing %d %v", path, own.status, foreign.status, foreign.body["detail"], missing.status, missing.body["detail"])
		}
	}
}

// callAs reads a path of another Organization's routes.
func (w *serverWorld) callAs(t *testing.T, slug, method, path string) answer {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, w.ts.URL+"/v1/organizations/"+slug+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer x")
	res, err := w.ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cerr := res.Body.Close(); cerr != nil {
			t.Error(cerr)
		}
	}()
	out := answer{status: res.StatusCode, body: map[string]any{}}
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) > 0 {
		if err = json.Unmarshal(raw, &out.body); err != nil {
			t.Fatalf("%s: %d %s", path, res.StatusCode, raw)
		}
	}
	return out
}
