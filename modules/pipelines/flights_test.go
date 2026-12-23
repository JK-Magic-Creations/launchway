package pipelines_test

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/moduletest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/stationsfix"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// fixedNow is the time the units of these tests stand at.
var fixedNow = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

// flightWorld is the module in a cell with two Organizations, and the real queue of Station work for the first: Flights are started on
// the module's own code, and the plan work they queue is claimed by a Station of the pool the pipelines name.
type flightWorld struct {
	cell    *wall.Cell
	appURL  string
	erasure *watched
	a, b    tenancy.Scope
	rec     *recordtest.MemoryRecorder
	units   worktest.Units
	records *pipelines.Records
	flights *pipelines.Flights
	fix     *stationsfix.Fixture
	pool    uuid.UUID
	station stationsfix.Station
	repos   *fakeRepos
	clk     *clock.Fake
	auth    *fakeAuth
	queued  *recordedJobs
	told    *toldChecks
	// queueOf is what a queue that runs the jobs of the world is made of.
	queueOf moduletest.QueueParts
}

func newFlightWorld(t *testing.T) *flightWorld {
	t.Helper()
	return newFlightWorldOn(t, "")
}

// newFlightWorldOn is newFlightWorld on a database of the test's own, or on a new one for "".
func newFlightWorldOn(t *testing.T, database string) *flightWorld {
	t.Helper()
	started := moduletest.Start(t, pipelines.Module{}, gitStub{})
	keys := crypttest.New(t)
	erasure := &watched{}
	participants := []tenancy.Participant{keys.Participant()}
	for _, p := range started.Set.Participants(clock.NewFake(fixedNow)) {
		if p.Name() == pipelines.Name {
			erasure.Participant, p = p, erasure
		}
		participants = append(participants, p)
	}
	man := pipelines.Module{}.Manifest()
	cell, appURL := wall.NewCellWith(t, wall.Pool{Database: database, Participants: participants, Settings: started.Set},
		wall.SourceOf(man.Name, wall.Migrations{FS: man.Migrations.FS, Dir: man.Migrations.Dir}))
	a, b := wall.NewOrganization(t, cell, "flights-a"), wall.NewOrganization(t, cell, "flights-b")
	crypttest.Provision(t, keys, a)
	crypttest.Provision(t, keys, b)
	rec := recordtest.Memory()
	if err := started.Set.DeclareKinds(rec.Registry()); err != nil {
		t.Fatal(err)
	}
	fix := stationsfix.New(t, cell, keys, a, map[string]string{pipelines.KindPlanItem: pipelines.Name, pipelines.KindStepItem: pipelines.Name})
	pool, st := fix.Provision(t)
	clk := clock.NewFake(fixedNow)
	told := &toldChecks{}
	repos, queued, auth := &fakeRepos{names: map[uuid.UUID]string{}, branch: map[uuid.UUID]string{}}, &recordedJobs{}, &fakeAuth{denied: map[string]bool{}}
	records := pipelines.New(started.Set.Settings(pipelines.Name)).WithLookups(repos).WithAuthorizer(auth)
	var sealed [][2]string
	for _, c := range man.Sealed {
		sealed = append(sealed, [2]string{c.Table, c.Column})
	}
	return &flightWorld{
		cell: cell, appURL: appURL, erasure: erasure, a: a, b: b, queueOf: moduletest.QueueParts{Cell: cell, Clock: clk, Crypt: keys, Recorder: rec}, rec: rec, records: records, flights: pipelines.NewFlights(records, fix.Units(), clk).WithJobs(queued).WithLedger(ownLedger{}).WithReports(told).UseSealer(crypttest.Sealer(t, keys, sealed...)), fix: fix, pool: pool, station: st, repos: repos, auth: auth, queued: queued, told: told,
		units: worktest.Units{Module: man.Name, Recorder: rec, Checker: wall.Checker(t, cell), Clock: clk}, clk: clk,
	}
}

func (w *flightWorld) do(t *testing.T, scope tenancy.Scope, readOnly bool, fn func(ctx context.Context, u *work.Unit) error) error {
	t.Helper()
	return w.units.Do(actortest.User(t.Context(), person, uuid.New()), scope, readOnly, fn)
}

// pipeline makes a pipeline of the Organization that names the world's pool.
func (w *flightWorld) pipeline(t *testing.T, scope tenancy.Scope, name string) pipelines.Pipeline {
	t.Helper()
	in := pipe(name)
	in.PoolID = w.pool
	var p pipelines.Pipeline
	if err := w.do(t, scope, false, func(ctx context.Context, u *work.Unit) (err error) {
		p, err = w.records.Create(ctx, u, in)
		return err
	}); err != nil {
		t.Fatalf("make %s: %v", name, err)
	}
	return p
}

func (w *flightWorld) start(t *testing.T, scope tenancy.Scope, pipeline, ref string) (pipelines.Flight, error) {
	t.Helper()
	var f pipelines.Flight
	err := w.do(t, scope, false, func(ctx context.Context, u *work.Unit) (err error) {
		f, err = w.flights.Start(ctx, u, pipeline, ref)
		return err
	})
	return f, err
}

func (w *flightWorld) mustStart(t *testing.T, scope tenancy.Scope, pipeline, ref string) pipelines.Flight {
	t.Helper()
	f, err := w.start(t, scope, pipeline, ref)
	if err != nil {
		t.Fatalf("start a Flight of %s: %v", pipeline, err)
	}
	return f
}

func (w *flightWorld) entriesOf(kind entry.Kind) []entry.Row {
	var out []entry.Row
	for _, r := range w.rec.Entries() {
		if r.Kind == kind {
			out = append(out, r)
		}
	}
	return out
}

// A started Flight is queued and says why it waits: no Station has read its definition. It takes the pipeline's default branch when no
// ref is given, a deadline of the setting's length, the first number, and the person that started it. The plan work for the
// pipeline's pool is queued with it, and a Station of that pool claims it, with the Flight as its subject.
func TestAStartedFlightWaitsForItsDefinitionWithAReason(t *testing.T) {
	w := newFlightWorld(t)
	w.pipeline(t, w.a, "payments")
	f := w.mustStart(t, w.a, "payments", "")
	if f.Status != flight.Queued || f.WaitReason != flight.WaitDefinitionPending || f.Number != 1 || f.Ref != "main" {
		t.Fatalf("the Flight: %+v", f)
	}
	if !f.Deadline.Equal(fixedNow.Add(24*time.Hour)) || f.Commit != "" || f.DefinitionID != uuid.Nil || f.StartedAt != nil || f.FinishedAt != nil {
		t.Errorf("the Flight's deadline and what it does not know yet: %+v", f)
	}
	if f.StartedByKind != entry.ActorPerson || f.StartedBy != person || f.Cancel != nil {
		t.Errorf("who started it: %+v", f)
	}
}

// The plan work queued with a Flight is claimed by a Station of the pool, with the Flight as its subject, and the Flight reads back as it
// was started.
func TestTheStartOfAFlightQueuesItsPlanWork(t *testing.T) {
	w := newFlightWorld(t)
	w.pipeline(t, w.a, "payments")
	f := w.mustStart(t, w.a, "payments", "")
	item, _ := w.fix.ClaimQueued(t, w.station)
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
		st, err := w.fix.Units().StateIn(ctx, u, item)
		if err != nil || st.Kind != pipelines.KindPlanItem || st.Subject != f.ID {
			t.Errorf("the item the Station claimed: %+v, %v", st, err)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var read pipelines.Flight
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) (err error) {
		read, err = w.flights.GetFlight(ctx, u, f.ID)
		return err
	}); err != nil || read.ID != f.ID || read.Status != flight.Queued || read.WaitReason != flight.WaitDefinitionPending {
		t.Errorf("the Flight read back: %+v, %v", read, err)
	}
}

// A ref is a branch, a tag or a commit id as Git names them, and nothing a command line or a path would take for more. A refused ref
// starts no Flight.
func TestARefIsCheckedBeforeAFlightIsStarted(t *testing.T) {
	w := newFlightWorld(t)
	w.pipeline(t, w.a, "payments")
	for _, ref := range []string{"main", "release/1.2", "v1.0.0", "feature/a_b-c+d@e", "0123456789abcdef0123456789abcdef01234567", "@", "fix{1}"} {
		if _, err := w.start(t, w.a, "payments", ref); err != nil {
			t.Errorf("the ref %q: %v", ref, err)
		}
	}
	for _, ref := range []string{"-rf", "--upload-pack=x", "a..b", "a b", "a\nb", "refs//heads", "a@{1}", "x/", "x.", "x.lock", "~1", "a:b", "a?b", "a*b", "a\\b", "/x", ".x", "+x", "$(x)", "`x`", "a;b",
		strings.Repeat("a", 257)} {
		if _, err := w.start(t, w.a, "payments", ref); !errors.Is(err, pipelines.ErrInvalid) {
			t.Errorf("the ref %q: %v", ref, err)
		}
	}
	if got := len(w.entriesOf(pipelines.KindFlightStarted)); got != 7 {
		t.Errorf("%d Flights were started, want 7", got)
	}
}

// createPlain makes a pipeline of the Organization from the values given, with no pool unless they name one.
func (w *flightWorld) createPlain(t *testing.T, scope tenancy.Scope, in pipelines.NewPipeline) pipelines.Pipeline {
	t.Helper()
	var p pipelines.Pipeline
	if err := w.do(t, scope, false, func(ctx context.Context, u *work.Unit) (err error) {
		p, err = w.records.Create(ctx, u, in)
		return err
	}); err != nil {
		t.Fatalf("make %s: %v", in.Name, err)
	}
	return p
}

// A pipeline that names no pool has no Station to run its Flights: the start is refused and nothing is made.
func TestAPipelineWithNoPoolStartsNoFlight(t *testing.T) {
	w := newFlightWorld(t)
	w.createPlain(t, w.a, pipe("nopool"))
	if _, err := w.start(t, w.a, "nopool", ""); !errors.Is(err, pipelines.ErrNoPool) {
		t.Errorf("a start with no pool: %v", err)
	}
	if len(w.entriesOf(pipelines.KindFlightStarted)) != 0 {
		t.Errorf("a refused start was recorded")
	}
	// Naming a pool in a change makes the pipeline startable, and the change is recorded as a change of its pool.
	var p pipelines.Pipeline
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) (err error) {
		p, err = w.records.Find(ctx, u, "nopool")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		got, err := w.records.Update(ctx, u, p.ID, p.Version, pipelines.Change{PoolID: &w.pool})
		if err == nil && got.PoolID != w.pool {
			t.Errorf("the pool after the change: %v", got.PoolID)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.start(t, w.a, "nopool", ""); err != nil {
		t.Errorf("a start once the pool is named: %v", err)
	}
}

// Flights are numbered from one for each pipeline, in the order they were started, and a number is never taken twice, also when the
// starts are at once.
func TestFlightNumbersArePerPipelineAndNeverRepeat(t *testing.T) {
	w := newFlightWorld(t)
	w.pipeline(t, w.a, "one")
	w.pipeline(t, w.a, "two")
	for want := int64(1); want <= 3; want++ {
		if f := w.mustStart(t, w.a, "one", ""); f.Number != want {
			t.Errorf("the Flight of one: number %d, want %d", f.Number, want)
		}
	}
	if f := w.mustStart(t, w.a, "two", ""); f.Number != 1 {
		t.Errorf("the first Flight of another pipeline: number %d", f.Number)
	}
	const racers = 10
	numbers := make(chan int64, racers)
	var wg sync.WaitGroup
	for range racers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			f, err := w.start(t, w.a, "one", "")
			if err != nil {
				t.Errorf("a start at once: %v", err)
			}
			numbers <- f.Number
		}()
	}
	wg.Wait()
	close(numbers)
	var got []int64
	for n := range numbers {
		got = append(got, n)
	}
	slices.Sort(got)
	for i, n := range got {
		if n != int64(4+i) {
			t.Fatalf("the numbers of %d starts at once: %v, want 4 to 13 with no gap and no repeat", racers, got)
		}
	}
}

// A retried start is the client's to make safe with a key (the API's); the module itself makes one Flight for each call, and a refused
// call makes none and takes no number.
func TestARefusedStartTakesNoNumber(t *testing.T) {
	w := newFlightWorld(t)
	w.pipeline(t, w.a, "payments")
	w.mustStart(t, w.a, "payments", "")
	if _, err := w.start(t, w.a, "payments", "a..b"); !errors.Is(err, pipelines.ErrInvalid) {
		t.Fatalf("a bad ref: %v", err)
	}
	if f := w.mustStart(t, w.a, "payments", ""); f.Number != 2 {
		t.Errorf("the Flight after a refused start: number %d, want 2", f.Number)
	}
}

// An archived pipeline, one in the trash and one that is not there start no Flight, and answer as a pipeline that is not there.
func TestAnArchivedOrTrashedPipelineStartsNoFlight(t *testing.T) {
	w := newFlightWorld(t)
	archived, trashed := w.pipeline(t, w.a, "archived"), w.pipeline(t, w.a, "trashed")
	yes := true
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		if _, err := w.records.Update(ctx, u, archived.ID, archived.Version, pipelines.Change{Archived: &yes}); err != nil {
			return err
		}
		_, err := w.records.Trash(ctx, u, trashed.ID, trashed.Version)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"archived", "trashed", "missing", "not a name!"} {
		if _, err := w.start(t, w.a, name, ""); !errors.Is(err, pipelines.ErrNotFound) {
			t.Errorf("a start of %q: %v", name, err)
		}
	}
	if len(w.entriesOf(pipelines.KindFlightStarted)) != 0 {
		t.Errorf("a refused start was recorded")
	}
	// Taken out of the archive, the pipeline starts a Flight again.
	no := false
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		p, err := w.records.Find(ctx, u, "archived")
		if err != nil {
			return err
		}
		_, err = w.records.Update(ctx, u, p.ID, p.Version, pipelines.Change{Archived: &no})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	w.mustStart(t, w.a, "archived", "")
}

// One Organization cannot start, list, read or see the steps of another's Flight, and each answer is the one for a Flight that is not
// there.
func TestAFlightOfAnotherOrganizationIsNotFound(t *testing.T) {
	w := newFlightWorld(t)
	w.pipeline(t, w.a, "payments")
	f := w.mustStart(t, w.a, "payments", "")
	w.createPlain(t, w.b, pipe("payments"))
	if err := w.do(t, w.b, true, func(ctx context.Context, u *work.Unit) error {
		if _, err := w.flights.GetFlight(ctx, u, f.ID); !errors.Is(err, pipelines.ErrNoFlight) {
			t.Errorf("read of another Organization's Flight: %v", err)
		}
		if _, err := w.flights.FlightSteps(ctx, u, f.ID, "", 0, 100); !errors.Is(err, pipelines.ErrNoFlight) {
			t.Errorf("the steps of another Organization's Flight: %v", err)
		}
		if _, err := w.flights.GetFlight(ctx, u, uuid.New()); !errors.Is(err, pipelines.ErrNoFlight) {
			t.Errorf("read of a Flight that is not there: %v", err)
		}
		rows, err := w.flights.ListFlights(ctx, u, "payments", 0, 10, false)
		if err != nil || len(rows) != 0 {
			t.Errorf("the Flights of the other Organization's pipeline of the same name: %d, %v", len(rows), err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.start(t, w.b, "payments", ""); !errors.Is(err, pipelines.ErrNoPool) {
		t.Errorf("a start of the other Organization's own pipeline of that name has no pool, and no Flight of A's: %v", err)
	}
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
		rows, err := w.flights.ListFlights(ctx, u, "payments", 0, 10, false)
		if err != nil || len(rows) != 1 || rows[0].ID != f.ID {
			t.Errorf("A's Flights: %d, %v", len(rows), err)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// The Flights of a pipeline are listed newest first, a page at a time, and the cursor is the number the last page ended at.
func TestTheFlightsOfAPipelineArePagedNewestFirst(t *testing.T) {
	w := newFlightWorld(t)
	w.pipeline(t, w.a, "payments")
	for range 5 {
		w.mustStart(t, w.a, "payments", "")
	}
	var seen []int64
	before := int64(0)
	for range 3 {
		if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
			rows, err := w.flights.ListFlights(ctx, u, "payments", before, 2, false)
			for _, r := range rows {
				seen = append(seen, r.Number)
				before = r.Number
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(seen, []int64{5, 4, 3, 2, 1}) {
		t.Errorf("the pages: %v", seen)
	}
}

// A pipeline holds at most the setting's number of Flights that have not ended: the next start is refused, also when the starts are at
// once, and a refused start leaves no Flight and takes no number.
func TestAPipelineHoldsALimitOfOpenFlights(t *testing.T) {
	w := newFlightWorld(t)
	w.pipeline(t, w.a, "payments")
	w.pipeline(t, w.a, "other")
	if err := w.cell.SetModuleSetting(t.Context(), w.a.Organization(), pipelines.Name, pipelines.SettingMaxOpenFlights, "3"); err != nil {
		t.Fatal(err)
	}
	const racers = 8
	errs := make(chan error, racers)
	var wg sync.WaitGroup
	for range racers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := w.start(t, w.a, "payments", "")
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	var won, refused int
	for err := range errs {
		switch {
		case err == nil:
			won++
		case errors.Is(err, pipelines.ErrFlightLimit):
			refused++
		default:
			t.Errorf("a start failed for another reason: %v", err)
		}
	}
	if won != 3 || refused != racers-3 {
		t.Fatalf("starts at once: %d made, %d refused, want 3 and %d", won, refused, racers-3)
	}
	if f := w.mustStart(t, w.a, "other", ""); f.Number != 1 {
		t.Errorf("the limit is for each pipeline: the other pipeline's first Flight is number %d", f.Number)
	}
	if got := len(w.entriesOf(pipelines.KindFlightStarted)); got != 4 {
		t.Errorf("%d starts were recorded, want 4", got)
	}
}

// Every start is one entry of the ledger that names the Flight, its pipeline, its number and its ref, and a unit that wrote a Flight
// without it would be refused by the end check of units, so the Flight and the entry exist together.
func TestEveryFlightWriteIsRecorded(t *testing.T) {
	w := newFlightWorld(t)
	p := w.pipeline(t, w.a, "payments")
	before := len(w.rec.Entries())
	f := w.mustStart(t, w.a, "payments", "release/1")
	rows := w.entriesOf(pipelines.KindFlightStarted)
	if len(rows) != 1 || len(w.rec.Entries()) != before+1 {
		t.Fatalf("a start recorded %d entries of its kind and %d in all", len(rows), len(w.rec.Entries())-before)
	}
	var facts map[string]any
	if err := json.Unmarshal(rows[0].Facts, &facts); err != nil {
		t.Fatal(err)
	}
	if rows[0].Target.Kind != pipelines.TargetFlight || rows[0].Target.ID != f.ID || rows[0].Actor.Ref != person ||
		facts["flight"] != f.ID.String() || facts["pipeline"] != p.ID.String() || facts["number"] != float64(1) || facts["ref"] != "release/1" {
		t.Errorf("the entry: %+v %v", rows[0], facts)
	}
	// A Flight written with no entry is refused at the end of the unit.
	err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, ierr := pipelinesdb.New(u.Tx()).InsertFlight(ctx, pipelinesdb.InsertFlightParams{
			OrgID: u.Organization(), ID: uuid.New(), PipelineID: p.ID, Number: 99, Ref: "main", StartedByKind: "person", StartedBy: person, DeadlineAt: fixedNow,
		})
		return ierr
	})
	if err == nil {
		t.Errorf("a Flight written with no entry was accepted")
	}
}

// The steps of a Flight are listed with each attempt's status, the steps it waits for and what it kept; a Flight with none lists none.
func TestTheStepsOfAFlightAreListedByStepAndAttempt(t *testing.T) {
	w := newFlightWorld(t)
	w.pipeline(t, w.a, "payments")
	f := w.mustStart(t, w.a, "payments", "")
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
		steps, err := w.flights.FlightSteps(ctx, u, f.ID, "", 0, 100)
		if err != nil || len(steps) != 0 {
			t.Errorf("the steps of a Flight not planned yet: %v, %v", steps, err)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	// The planner (a later slice) writes the attempts; the rows here are made with its query, as the wall suite makes them.
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		q := pipelinesdb.New(u.Tx())
		for _, s := range []struct {
			step    string
			attempt int32
			needs   string
		}{{"test", 1, `["build"]`}, {"build", 1, `[]`}, {"build", 2, `[]`}} {
			if _, err := q.InsertStepAttempt(ctx, pipelinesdb.InsertStepAttemptParams{
				OrgID: u.Organization(), ID: uuid.New(), FlightID: f.ID, Step: s.step, Attempt: s.attempt, Status: "pending", Needs: []byte(s.needs),
			}); err != nil {
				return err
			}
		}
		return u.Record(ctx, entry.Entry{Kind: pipelines.KindFlightStarted, Target: entry.Ref{Kind: pipelines.TargetFlight, ID: f.ID},
			Facts: map[string]any{"flight": f.ID, "pipeline": f.PipelineID, "number": f.Number, "ref": f.Ref}})
	}); err != nil {
		t.Fatal(err)
	}
	w.readStepsInPages(t, f.ID)
}

// readStepsInPages reads the attempts of the steps of a Flight at once and one at a time, following the position of the last one read:
// the pages join to the whole, in order, with nothing twice and nothing cut.
func (w *flightWorld) readStepsInPages(t *testing.T, id uuid.UUID) {
	t.Helper()
	want := []string{"build/1/pending/[]", "build/2/pending/[]", "test/1/pending/[build]"}
	describe := func(steps []pipelines.Step) (out []string) {
		for _, s := range steps {
			out = append(out, fmt.Sprintf("%s/%d/%s/%v", s.Name, s.Attempt, s.Status, s.Needs))
		}
		return out
	}
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
		steps, err := w.flights.FlightSteps(ctx, u, id, "", 0, 100)
		if got := describe(steps); err != nil || !slices.Equal(got, want) {
			t.Errorf("the steps: %v, %v", got, err)
		}
		var paged []string
		step, attempt := "", 0
		for range 5 {
			page, err := w.flights.FlightSteps(ctx, u, id, step, attempt, 1)
			if err != nil || len(page) > 1 {
				t.Fatalf("a page of one: %v, %v", page, err)
			}
			if len(page) == 0 {
				break
			}
			paged = append(paged, describe(page)...)
			step, attempt = page[0].Name, page[0].Attempt
		}
		if !slices.Equal(paged, want) {
			t.Errorf("the steps in pages of one: %v, want %v", paged, want)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// A pipeline that has a Flight which has not ended is not removed for good: the purge is refused and the pipeline stays in the trash.
func TestAPipelineWithAnOpenFlightIsNotPurged(t *testing.T) {
	w := newFlightWorld(t)
	p := w.pipeline(t, w.a, "payments")
	w.mustStart(t, w.a, "payments", "")
	var trashed pipelines.Pipeline
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) (err error) {
		trashed, err = w.records.Trash(ctx, u, p.ID, p.Version)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		return w.records.Purge(ctx, u, p.ID, trashed.Version, "payments")
	}); !errors.Is(err, pipelines.ErrOpenFlights) {
		t.Errorf("a purge with an open Flight: %v", err)
	}
	// A trash lookup locks the row for the change that follows, so it runs in a unit that may write.
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, err := w.records.FindTrashed(ctx, u, p.ID)
		return err
	}); err != nil {
		t.Errorf("the pipeline after the refused purge: %v", err)
	}
}

// insertFilesOf writes an artifact and an output of an attempt, and the pull request of its Flight: they go with those, and with the Organization.
func insertFilesOf(ctx context.Context, q *pipelinesdb.Queries, org, flightID, attempt uuid.UUID) error {
	if _, err := q.InsertFlightPull(ctx, pipelinesdb.InsertFlightPullParams{
		OrgID: org, ID: uuid.New(), FlightID: flightID, RepositoryID: uuid.New(), Number: 7, Head: pullHead, Base: pullBase, Target: "main", TestOrder: 1,
	}); err != nil {
		return err
	}
	if _, err := q.InsertArtifact(ctx, pipelinesdb.InsertArtifactParams{
		OrgID: org, ID: uuid.New(), FlightID: flightID, AttemptID: attempt, Name: "dist",
		ObjectID: uuid.New(), Files: 1, Bytes: 10, Manifest: []byte("[]"),
	}); err != nil {
		return err
	}
	_, err := q.InsertOutput(ctx, pipelinesdb.InsertOutputParams{
		OrgID: org, ID: uuid.New(), FlightID: flightID, AttemptID: attempt, Name: "dist", Type: "directory", Path: "dist",
		ObjectID: uuid.New(), Files: 1, Bytes: 10, Sha256: strings.Repeat("a", 64),
	})
	return err
}

// The module erases the Flights, their steps, their definitions and their numbers of a deleted Organization, through more than one
// batch, and leaves another Organization's as they were.
func TestErasingAnOrganizationRemovesItsFlights(t *testing.T) {
	w := newFlightWorld(t)
	w.pipeline(t, w.b, "kept")
	keptFlight := w.mustStart(t, w.b, "kept", "")
	p := w.pipeline(t, w.a, "gone")
	w.pipeline(t, w.a, "gone-started")
	const flights = 520
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		q := pipelinesdb.New(u.Tx())
		for n := range int64(flights) {
			f, err := q.InsertFlight(ctx, pipelinesdb.InsertFlightParams{
				OrgID: u.Organization(), ID: uuid.New(), PipelineID: p.ID, Number: n + 1, Ref: "main", StartedByKind: "person", StartedBy: person, DeadlineAt: fixedNow,
			})
			if err != nil {
				return err
			}
			attempt, aerr := q.InsertStepAttempt(ctx, pipelinesdb.InsertStepAttemptParams{
				OrgID: u.Organization(), ID: uuid.New(), FlightID: f.ID, Step: "build", Attempt: 1, Status: "pending", Needs: []byte("[]"),
			})
			if aerr != nil {
				return aerr
			}
			if n == 0 {
				if err = q.SetFlightGiven(ctx, pipelinesdb.SetFlightGivenParams{OrgID: u.Organization(), ID: f.ID, Given: []byte("{}")}); err != nil {
					return err
				}
				if err = insertFilesOf(ctx, q, u.Organization(), f.ID, attempt.ID); err != nil {
					return err
				}
			}
		}
		sum := sha256.Sum256([]byte("definition"))
		if _, err := q.KeepDefinition(ctx, pipelinesdb.KeepDefinitionParams{OrgID: u.Organization(), ID: uuid.New(), Sha256: sum[:], Body: []byte("{}"), SchemaVersion: 1}); err != nil {
			return err
		}
		if _, err := q.KeepDefinitionFile(ctx, pipelinesdb.KeepDefinitionFileParams{OrgID: u.Organization(), ID: uuid.New(), PipelineID: p.ID, Sha256: sum[:], Body: []byte("{}")}); err != nil {
			return err
		}
		return u.Record(ctx, entry.Entry{Kind: pipelines.KindFlightStarted, Target: entry.Ref{Kind: pipelines.TargetFlight, ID: uuid.New()},
			Facts: map[string]any{"flight": uuid.New(), "pipeline": p.ID, "number": int64(1), "ref": "main"}})
	}); err != nil {
		t.Fatal(err)
	}
	w.mustStart(t, w.a, "gone-started", "")
	w.deleteAndCheck(t, holdings{Definitions: 1, DefinitionFiles: 1, FlightPulls: 1, Flights: flights + 1, StepAttempts: flights, FlightCounters: 1, Artifacts: 1, Outputs: 1, FlightInputs: 1})
	if err := w.do(t, w.b, true, func(ctx context.Context, u *work.Unit) error {
		rows, err := w.flights.ListFlights(ctx, u, "kept", 0, 10, false)
		if err != nil || len(rows) != 1 || rows[0].ID != keptFlight.ID {
			t.Errorf("the other Organization's Flights after the deletion: %d, %v", len(rows), err)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// holdings is how many rows of the tables of Flights an Organization holds.
type holdings struct{ Definitions, DefinitionFiles, FlightPulls, Flights, StepAttempts, FlightCounters, Artifacts, Outputs, FlightInputs int64 }

// deleteAndCheck deletes the first Organization, which holds want, and sees that all of it goes and nothing of the other's does.
func (w *flightWorld) deleteAndCheck(t *testing.T, want holdings) {
	t.Helper()
	before := w.holdingsOf(t, w.a)
	if before != want {
		t.Fatalf("what the Organization holds before its deletion: %+v, want %+v", before, want)
	}
	kept := w.holdingsOf(t, w.b)
	wall.DeleteOrganization(t, w.cell, w.a, 60)
	w.erasure.checkErasure(t, before)
	if after := w.holdingsOf(t, w.b); after != kept {
		t.Errorf("what the other Organization holds after the deletion: %+v, want %+v", after, kept)
	}
}

// holdingsOf counts the rows of the tables of Flights that the Organization of the scope holds, in the module's own read of them.
func (w *flightWorld) holdingsOf(t *testing.T, scope tenancy.Scope) holdings {
	t.Helper()
	var out holdings
	if err := w.do(t, scope, true, func(ctx context.Context, u *work.Unit) error {
		row, err := pipelinesdb.New(u.Tx()).CountFlightHoldings(ctx, u.Organization())
		out = holdings{row.Definitions, row.DefinitionFiles, row.FlightPulls, row.Flights, row.StepAttempts, row.FlightCounters, row.Artifacts, row.Outputs, row.FlightInputs}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

// watched is the module's part in the deletion of an Organization, with a look at what the module holds of the Organization after each
// of its calls: the kernel asks a participant again and again, and removes what is left of the Organization's rows only when every
// participant has said it is done, so what the module holds when it says so is what it left for the kernel.
type watched struct {
	tenancy.Participant
	mu    sync.Mutex
	calls []watchedCall
}

// watchedCall is one call of the module's Erase: what it answered and what the Organization held of the module's tables after it.
type watchedCall struct {
	done bool
	held holdings
}

func (p *watched) Erase(ctx context.Context, e *tenancy.Erasure) (bool, error) {
	done, err := p.Participant.Erase(ctx, e)
	if err != nil {
		return done, err
	}
	var held holdings
	err = e.InOrg(ctx, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		row, countErr := pipelinesdb.New(tx).CountFlightHoldings(ctx, e.Organization())
		held = holdings{row.Definitions, row.DefinitionFiles, row.FlightPulls, row.Flights, row.StepAttempts, row.FlightCounters, row.Artifacts, row.Outputs, row.FlightInputs}
		return countErr
	})
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, watchedCall{done: done, held: held})
	return done, err
}

// checkErasure reads the calls the module's part answered in a deletion: the attempts went before the Flights, the Flights before the
// definitions they name, and the module said it was done only when none of its tables held a row of the Organization.
func (p *watched) checkErasure(t *testing.T, before holdings) {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.calls) < 4 {
		t.Fatalf("the module was asked %d times to erase: %+v", len(p.calls), p.calls)
	}
	var sawDone bool
	for n, c := range p.calls {
		if c.held.Flights < before.Flights && c.held.StepAttempts != 0 {
			t.Errorf("call %d: Flights were erased while %d attempts were still held", n, c.held.StepAttempts)
		}
		if c.held.Definitions < before.Definitions && c.held.Flights != 0 {
			t.Errorf("call %d: definitions were erased while %d Flights still named them", n, c.held.Flights)
		}
		if c.done && c.held != (holdings{}) {
			t.Errorf("call %d: the module said it was done while it held %+v", n, c.held)
		}
		sawDone = sawDone || c.done
	}
	if !sawDone {
		t.Errorf("the module never said it was done")
	}
}

// A module started with no queue of Station work refuses a start before it takes a Flight number, so the next start, with a queue, is
// number one.
func TestAStartWithNoQueueTakesNoNumber(t *testing.T) {
	w := newFlightWorld(t)
	w.pipeline(t, w.a, "payments")
	bare := pipelines.NewFlights(w.records, nil, w.clk)
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, err := bare.Start(ctx, u, "payments", "")
		return err
	}); !errors.Is(err, pipelines.ErrNoQueue) {
		t.Errorf("a start with no queue: %v", err)
	}
	if f := w.mustStart(t, w.a, "payments", ""); f.Number != 1 {
		t.Errorf("the first Flight after a refused start is number %d", f.Number)
	}
}
