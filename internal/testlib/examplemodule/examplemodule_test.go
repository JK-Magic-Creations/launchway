package examplemodule_test

import (
	"bytes"
	"context"
	"errors"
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
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/examplemodule"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/moduletest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/example"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/example/notesdb"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/example/notesdbcalls"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/operate"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// person is the caller of these tests.
var person = uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a60")

type anyone struct{}

func (anyone) Authenticate(_ context.Context, r *http.Request) (api.Principal, error) {
	if strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
		return api.Principal{ID: person, Kind: entry.ActorPerson, Via: entry.ViaToken}, nil
	}
	return api.Principal{}, api.ErrUnauthenticated
}

type everything struct{}

func (everything) Authorize(context.Context, api.AuthzRequest) error { return nil }

// finished hands the jobs server's ends of runs to the test, and nothing else.
type finished struct{ runs chan operate.Outcome }

func (f finished) Finished(_ string, outcome operate.Outcome, _ time.Duration) { f.runs <- outcome }
func (finished) Round(string)                                                  {}
func (finished) Claimed(string, time.Duration)                                 {}
func (finished) Error(string, error)                                           {}
func (finished) Late(string, time.Duration, string)                            {}
func (finished) Leaked(string, int)                                            {}
func (finished) Counts(operate.View)                                           {}
func (finished) Backlog(int64, time.Duration, int64)                           {}

// world is the example module loaded and started as the server does it, in a cell with its tables and one Organization.
type world struct {
	cell    *admin.Cell
	scope   tenancy.Scope
	rec     *recordtest.MemoryRecorder
	started moduletest.Started
	units   *work.Checker
	keys    *crypt.Service
}

func newWorld(t *testing.T, more ...tenancy.Participant) *world {
	t.Helper()
	started := moduletest.Start(t, examplemodule.Module{})
	keys := crypttest.New(t)
	participants := append([]tenancy.Participant{keys.Participant()}, started.Set.Participants(clock.NewFake(time.Now()))...)
	participants = append(participants, more...)
	cell, _ := wall.NewCellWith(t, wall.Pool{Participants: participants}, wall.SourceOf(example.Name, example.Migrations()))
	scope := wall.NewOrganization(t, cell, "acme")
	crypttest.Provision(t, keys, scope)
	rec := recordtest.Memory()
	if err := errors.Join(api.DeclareKinds(rec.Registry()), started.Set.DeclareKinds(rec.Registry())); err != nil {
		t.Fatal(err)
	}
	var bookkeeping []work.Bookkeeping
	for _, m := range started.Set.Manifests() {
		bookkeeping = append(bookkeeping, m.Bookkeeping...)
	}
	return &world{cell: cell, scope: scope, rec: rec, started: started, units: wall.Checker(t, cell, bookkeeping...), keys: keys}
}

// The module's operation is served with the module's unit of work: the note and its entry commit together, and the door ends
// the call with its own entry.
func TestTheExampleModulesOperationRecordsWhatItChanged(t *testing.T) {
	w := newWorld(t)
	srv, err := api.NewServer(t.Context(), api.Config{
		Modules: w.started.API(), Units: w.units, Organizations: api.CellOrganizations(w.cell), Authenticator: anyone{}, Authorizer: everything{},
		Clock: clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)), Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		CursorKeys: [][]byte{bytes.Repeat([]byte("k"), 32)}, Recorder: w.rec, Crypt: w.keys, Ready: w.started.Ready(),
	})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	defer ts.Close()
	req, err := http.NewRequestWithContext(t.Context(), "POST", ts.URL+"/v1/organizations/acme/example/notes", strings.NewReader(`{"body":"remember"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer x")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", uuid.NewString())
	res, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if cerr := res.Body.Close(); cerr != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("add a note: %d, %v", res.StatusCode, cerr)
	}
	var kinds []entry.Kind
	for _, r := range w.rec.Entries() {
		kinds = append(kinds, r.Kind)
	}
	if len(kinds) != 2 || kinds[0] != example.KindNoteAdded || kinds[1] != entry.CallKind {
		t.Errorf("the entries: %v", kinds)
	}
	if got := w.notes(t); len(got) != 1 || got[0].Body != "remember" {
		t.Errorf("the notes: %+v", got)
	}
}

func (w *world) notes(t *testing.T) []example.Note {
	t.Helper()
	var out []example.Note
	units := worktest.Units{Module: example.Name, Recorder: w.rec, Checker: w.units}
	if err := units.Do(t.Context(), w.scope, true, func(ctx context.Context, u *work.Unit) (err error) {
		out, err = example.List(ctx, u, uuid.Nil, 100)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

// The module's job runs with the module's unit of work: it counts a read of every note (bookkeeping) and records nothing.
func TestTheExampleModulesJobRunsInItsUnit(t *testing.T) {
	w := newWorld(t)
	units := worktest.Units{Module: example.Name, Recorder: w.rec, Checker: w.units}
	var note example.Note
	if err := units.Do(actortest.User(t.Context(), person, uuid.New()), w.scope, false, func(ctx context.Context, u *work.Unit) (err error) {
		note, err = example.Add(ctx, u, "read me")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	obs := finished{runs: make(chan operate.Outcome, 4)}
	q, err := operate.NewQueue(operate.Config{Cell: w.cell, Registry: w.started.Jobs, Crypt: w.keys, Recorder: w.rec, Units: w.units, Clock: clock.NewFake(time.Now()), Observer: obs, Poll: 5 * time.Millisecond, Tick: 5 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if err = tenancy.InOrg(t.Context(), w.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		_, eerr := jobs.QueueOf(q).Enqueue(ctx, tx, w.scope, examplemodule.KindTidy, nil, jobs.MaxAttempts(1))
		return eerr
	}); err != nil {
		t.Fatal(err)
	}
	run, err := q.Start(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	outcome := <-obs.runs
	if err = run.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	var reads int64
	if err = units.Do(t.Context(), w.scope, true, func(ctx context.Context, u *work.Unit) (err error) {
		reads, err = example.Reads(ctx, u, note.ID)
		return err
	}); outcome != operate.Succeeded || err != nil || reads != 1 {
		t.Errorf("the job: %s, %d reads, %v", outcome, reads, err)
	}
}

// The module's part in the deletion of an Organization erases its notes and their counts, and is never asked to refuse.
func TestTheExampleModuleErasesWhatItKeepsOfADeletedOrganization(t *testing.T) {
	w := newWorld(t)
	units := worktest.Units{Module: example.Name, Recorder: w.rec, Checker: w.units}
	if err := units.Do(actortest.User(t.Context(), person, uuid.New()), w.scope, false, func(ctx context.Context, u *work.Unit) error {
		n, err := example.Add(ctx, u, "goes")
		if err == nil {
			_, err = example.Get(ctx, u, n.ID)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	op := actortest.Operator(t.Context(), uuid.New(), uuid.New())
	id := w.scope.Organization().ID()
	if _, err := w.cell.BeginDeletion(op, id); err != nil {
		t.Fatal(err)
	}
	for range 10 {
		res, err := w.cell.Sweep(op, id, admin.SweepOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if res.Done {
			return
		}
	}
	t.Error("the deletion did not end")
}

func TestTheWallSuitePassesTheExampleModule(t *testing.T) {
	wall.Run(t, wall.Module[notesdb.Queries]{
		Name:       example.Name,
		Migrations: example.Migrations(),
		New:        func(tx tenancy.Tx) *notesdb.Queries { return notesdb.New(tx) },
		Calls:      notesdbcalls.Calls(),
		Seed: func(ctx context.Context, q *notesdb.Queries, org uuid.UUID, tag string) error {
			for _, body := range []string{tag + " one", tag + " two"} {
				id := uuid.New()
				if _, err := q.AddNote(ctx, notesdb.AddNoteParams{OrgID: org, ID: id, Body: body}); err != nil {
					return err
				}
				if err := q.CountRead(ctx, notesdb.CountReadParams{OrgID: org, ID: id}); err != nil {
					return err
				}
				if _, err := q.AddTag(ctx, notesdb.AddTagParams{OrgID: org, ID: uuid.New(), NoteID: id, Tag: tag}); err != nil {
					return err
				}
			}
			return nil
		},
	})
}

type protocolAnyone struct{}

func (protocolAnyone) AuthenticateTransport(_ context.Context, header string) (api.Principal, error) {
	if header == "Bearer x" {
		return api.Principal{ID: person, Kind: entry.ActorPerson, Via: entry.ViaToken}, nil
	}
	return api.Principal{}, api.ErrUnauthenticated
}

// doorOf serves the module's protocol door beside the API, and returns a client of it: the status, the body and the headers of an answer.
func doorOf(t *testing.T, w *world) func(method, path, auth, body string) (int, string, http.Header) {
	t.Helper()
	doors := w.started.Protocols()
	if len(doors) != 1 || doors[0].Module != "example" || doors[0].Decl.Prefix != examplemodule.ProtocolPrefix {
		t.Fatalf("the doors the module declared: %+v", doors)
	}
	// The door sets the deadlines of a real connection, so its clock is the real time.
	clk := clock.NewFake(time.Now())
	door, err := api.NewProtocol(api.ProtocolConfig{Module: doors[0].Module, ProtocolDecl: doors[0].Decl, Organizations: api.CellOrganizations(w.cell),
		Authenticator: protocolAnyone{}, Authorizer: everything{}, Recorder: w.rec, Units: w.units, Clock: clk, Reserved: admin.CannotBeSlug})
	if err != nil {
		t.Fatal(err)
	}
	srv, err := api.NewServer(t.Context(), api.Config{
		Modules: w.started.API(), Units: w.units, Organizations: api.CellOrganizations(w.cell), Authenticator: anyone{}, Authorizer: everything{}, Clock: clk,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), CursorKeys: [][]byte{bytes.Repeat([]byte("k"), 32)}, Recorder: w.rec, Crypt: w.keys, Ready: w.started.Ready(),
		Protocols: []api.ProtocolMount{{Prefix: doors[0].Decl.Prefix, Handler: door}},
	})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	return func(method, path, auth, body string) (int, string, http.Header) {
		req, rerr := http.NewRequestWithContext(t.Context(), method, ts.URL+path, strings.NewReader(body))
		if rerr != nil {
			t.Fatal(rerr)
		}
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		res, derr := ts.Client().Do(req)
		if derr != nil {
			t.Fatal(derr)
		}
		b, rerr := io.ReadAll(res.Body)
		if cerr := errors.Join(rerr, res.Body.Close()); cerr != nil {
			t.Fatal(cerr)
		}
		return res.StatusCode, string(b), res.Header
	}
}

// The module's protocol door is served beside the API at its prefix: a body is read outside any unit, the note it makes and its entry
// commit together in a short unit of the module's, and a note is read back in another.
func TestTheExampleModulesProtocolDoorStoresAndReadsNotesInTheCallersUnits(t *testing.T) {
	w := newWorld(t)
	do := doorOf(t, w)
	status, id, _ := do("POST", "/v2/acme/notes", "Bearer x", "remember the protocol")
	if status != http.StatusCreated || id == "" {
		t.Fatalf("add a note through the door: %d %q", status, id)
	}
	if status, body, _ := do("GET", "/v2/acme/notes/"+id, "Bearer x", ""); status != http.StatusOK || body != "remember the protocol" {
		t.Errorf("read it back: %d %q", status, body)
	}
	if got := w.notes(t); len(got) != 1 || got[0].Body != "remember the protocol" {
		t.Errorf("the notes: %+v", got)
	}
	var kinds []entry.Kind
	for _, r := range w.rec.Entries() {
		kinds = append(kinds, r.Kind)
	}
	if len(kinds) != 2 || kinds[0] != example.KindNoteAdded || kinds[1] != entry.CallKind {
		t.Errorf("the entries: %v: the note and the end of the call, in the caller's unit", kinds)
	}
}

// The door refuses in the module's own format, asks a caller with no credential to log in, and leaves the API beside it alone.
func TestTheExampleModulesProtocolDoorRefusesInTheModulesOwnFormat(t *testing.T) {
	w := newWorld(t)
	do := doorOf(t, w)
	if status, _, challenge := do("GET", "/v2/acme/notes/"+uuid.NewString(), "", ""); status != http.StatusUnauthorized || challenge.Get("WWW-Authenticate") == "" {
		t.Errorf("a read with no credential: %d, challenge %q", status, challenge.Get("WWW-Authenticate"))
	}
	if status, _, _ := do("POST", "/v2/acme/notes", "Bearer x", strings.Repeat("x", 5000)); status != http.StatusRequestEntityTooLarge {
		t.Errorf("a body past the route's limit: %d", status)
	}
	for name, target := range map[string]string{"an id that is no id": "/v2/acme/notes/nope", "a note that is not there": "/v2/acme/notes/" + uuid.NewString(), "an unknown route": "/v2/acme/other"} {
		if status, body, _ := do("GET", target, "Bearer x", ""); status != http.StatusNotFound || !strings.Contains(body, `"errors"`) {
			t.Errorf("%s: %d %q, want 404 in the module's format", name, status, body)
		}
	}
	if status, _, _ := do("GET", "/v2/", "", ""); status != http.StatusOK {
		t.Errorf("the version check with no credential: %d", status)
	}
	if status, _, _ := do("GET", "/v1/organizations/acme/example/notes", "Bearer x", ""); status == http.StatusUnauthorized || status == http.StatusRequestEntityTooLarge {
		t.Errorf("the API beside the door: %d", status)
	}
}
