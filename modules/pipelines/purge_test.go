package pipelines_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/moduletest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

const purgeQueries = "modules/pipelines/pipelinesdb"

// rowsOf counts the Flights, attempts, artifacts and outputs the Organization holds: in these worlds, those of the pipeline that is purged.
func (b *bytesWorld) rowsOf(t *testing.T, _ uuid.UUID) int64 {
	t.Helper()
	var n int64
	if err := b.do(t, b.a, true, func(ctx context.Context, u *work.Unit) error {
		h, err := pipelinesdb.New(u.Tx()).CountFlightHoldings(ctx, b.a.Organization().ID())
		n = h.Flights + h.StepAttempts + h.Artifacts + h.Outputs
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return n
}

// pipelineRows says how many rows of the pipeline there are: one while it is there, none after.
func (b *bytesWorld) pipelineRows(t *testing.T, id uuid.UUID) (n int) {
	t.Helper()
	if err := b.do(t, b.a, true, func(ctx context.Context, u *work.Unit) error {
		_, err := pipelinesdb.New(u.Tx()).GetPipelineByID(ctx, pipelinesdb.GetPipelineByIDParams{OrgID: u.Organization(), ID: id})
		if err == nil {
			n = 1
		} else if tenancy.IsNoRows(err) {
			err = nil
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return n
}

// filled is what fill made: every stored object, and the first Flight and its first attempt (which kept an artifact).
type filled struct {
	objects         []uuid.UUID
	flight, attempt uuid.UUID
}

// handOn gives an attempt that kept artifacts an output too, and answers its object.
func handOn(ctx context.Context, q *pipelinesdb.Queries, org, flight, attempt uuid.UUID, arts int32) ([]uuid.UUID, error) {
	if arts == 0 {
		return nil, nil
	}
	object := uuid.New()
	_, err := q.InsertOutput(ctx, pipelinesdb.InsertOutputParams{
		OrgID: org, ID: uuid.New(), FlightID: flight, AttemptID: attempt, Name: "dist", Type: "directory", Path: "dist",
		ObjectID: object, Files: 1, Bytes: 10, Sha256: strings.Repeat("a", 64),
	})
	return []uuid.UUID{object}, err
}

// fill gives a pipeline that has ended Flights: flights Flights of perFlight attempts each, every attempt with a log and arts artifacts and, with artifacts, an output, and skipped pushes, with the module's own statements in one unit (that records one entry, as the unit's check asks).
func (b *bytesWorld) fill(t *testing.T, p pipelines.Pipeline, flights, perFlight int, arts int32, skips int) filled {
	t.Helper()
	var out filled
	if err := b.do(t, b.a, false, func(ctx context.Context, u *work.Unit) error {
		q, org := pipelinesdb.New(u.Tx()), u.Organization()
		for f := 0; f < flights; f++ {
			flight := uuid.New()
			if _, err := q.InsertFlight(ctx, pipelinesdb.InsertFlightParams{OrgID: org, ID: flight, PipelineID: p.ID, Number: int64(1000 + f), Ref: "main", StartedByKind: "person", StartedBy: person, DeadlineAt: time.Now().Add(time.Hour)}); err != nil {
				return err
			}
			if _, err := q.EndFlight(ctx, pipelinesdb.EndFlightParams{OrgID: org, ID: flight, Status: "succeeded"}); err != nil {
				return err
			}
			for a := 0; a < perFlight; a++ {
				attempt, log, step := uuid.New(), uuid.New(), fmt.Sprintf("step-%05d", a)
				if _, err := q.InsertStepAttempt(ctx, pipelinesdb.InsertStepAttemptParams{OrgID: org, ID: attempt, FlightID: flight, Step: step, Attempt: 1, Status: "succeeded", Needs: []byte("[]")}); err != nil {
					return err
				}
				keep := pipelinesdb.KeepAttemptLogParams{OrgID: org, ID: attempt, LogObjectID: &log}
				keep.LogBytes.Int64, keep.LogBytes.Valid = 1, true
				keep.ArtifactCount.Int32, keep.ArtifactCount.Valid = arts, true
				if _, err := q.KeepAttemptLog(ctx, keep); err != nil {
					return err
				}
				out.objects = append(out.objects, log)
				for n := int32(0); n < arts; n++ {
					art := uuid.New()
					if _, err := q.InsertArtifact(ctx, pipelinesdb.InsertArtifactParams{OrgID: org, ID: uuid.New(), FlightID: flight, AttemptID: attempt, Name: fmt.Sprintf("out-%d", n), ObjectID: art, Manifest: []byte("[]")}); err != nil {
						return err
					}
					out.objects = append(out.objects, art)
				}
				handed, err := handOn(ctx, q, org, flight, attempt, arts)
				if err != nil {
					return err
				}
				out.objects = append(out.objects, handed...)
				if f == 0 && a == 0 {
					out.flight, out.attempt = flight, attempt
				}
			}
		}
		for range skips {
			if _, err := q.InsertPushSkip(ctx, pipelinesdb.InsertPushSkipParams{OrgID: org, ID: uuid.New(), EventID: uuid.New(), PipelineID: p.ID}); err != nil {
				return err
			}
		}
		return u.Record(ctx, entry.Entry{Kind: pipelines.KindChanged, Target: entry.Ref{Kind: pipelines.TargetPipeline, ID: p.ID}, Facts: map[string]any{"field": "seed"}})
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

// drain runs the purge jobs the queue holds, the first and the ones each queues, until none is left; every unit is measured by the rows it
// removed and the objects it let go of, and its answer is checked against bound. It answers the number of units.
func (b *bytesWorld) drain(t *testing.T, pipeline uuid.UUID, bound int) (units, most int) {
	t.Helper()
	for len(b.queued.jobs) > 0 {
		j := b.queued.jobs[0]
		b.queued.jobs = b.queued.jobs[1:]
		if j.kind != pipelines.JobPurge || j.options != 2 {
			t.Fatalf("a job of kind %s queued with %d options, want a purge with a key and a number of tries", j.kind, j.options)
		}
		before, releasedBefore := b.rowsOf(t, pipeline), len(b.store.released)
		if err := b.do(t, b.a, false, func(ctx context.Context, u *work.Unit) error { return b.records.PurgeJob(ctx, u, j.payload) }); err != nil {
			t.Fatal(err)
		}
		removed, released := before-b.rowsOf(t, pipeline), len(b.store.released)-releasedBefore
		// A page costs at most bound: a Flight, an attempt and each object it holds one, a skipped push one.
		if removed > int64(bound) || released > bound {
			t.Fatalf("a unit removed %d rows and let go of %d objects, with a page of %d", removed, released, bound)
		}
		units++
		most = max(most, released)
		if units > 100000 {
			t.Fatal("the purge does not end")
		}
	}
	return units, most
}

func (b *bytesWorld) entryCount(kind string) (n int) {
	for _, e := range b.rec.Entries() {
		if string(e.Kind) == kind {
			n++
		}
	}
	return n
}

// Removing a pipeline for good is one bounded unit that marks it and queues one job; the job lets go of the stored logs and artifacts of
// each page of attempts, each as the attempt that holds it, and removes the rows page by page, whatever the size of the pipeline. A removal
// that is refused marks nothing and lets go of nothing.
func TestPurgingAPipelineLetsGoOfItsLogsAndArtifactsAPageAtATime(t *testing.T) {
	b, n, attempt, p := purgedWorld(t, "purgebytes")
	if err := b.purge(t, p, "not-the-name"); err == nil || len(b.store.released) != 0 || len(b.queued.jobs) != 0 {
		t.Fatalf("a removal that was refused released %v and queued %d: %v", b.store.released, len(b.queued.jobs), err)
	}
	b.queued.jobs = nil
	if err := b.purge(t, p, "purgebytes"); err != nil {
		t.Fatal(err)
	}
	if len(b.store.released) != 0 || len(b.queued.jobs) != 1 {
		t.Fatalf("the removal's own unit released %v and queued %d jobs", b.store.released, len(b.queued.jobs))
	}
	b.drain(t, p.ID, 200)
	if len(b.store.released) != 3 || !slices.Contains(b.store.released, n.dist) || !slices.Contains(b.store.released, n.reports) {
		t.Fatalf("the objects let go of: %v", b.store.released)
	}
	b.checkEnded(t, p.ID, attempt)
	if err := b.do(t, b.a, false, func(ctx context.Context, u *work.Unit) error { return b.records.PurgeJob(ctx, u, []byte("{")) }); err == nil {
		t.Error("a payload that is not JSON was run")
	}
}

// checkEnded holds a finished removal to what it must leave: every object let go of as the attempt that held it, nothing of the pipeline left,
// one entry of the start and one of the end.
func (b *bytesWorld) checkEnded(t *testing.T, pipeline, attempt uuid.UUID) {
	t.Helper()
	for _, id := range b.store.released {
		if b.store.holders[id] != attempt {
			t.Errorf("object %v was let go of as %v, want the attempt %v", id, b.store.holders[id], attempt)
		}
	}
	if b.pipelineRows(t, pipeline) != 0 || b.rowsOf(t, pipeline) != 0 {
		t.Error("a pipeline or rows of it are left")
	}
	if b.entryCount(string(pipelines.KindPurgeStarted)) != 1 || b.entryCount(string(pipelines.KindPurged)) != 1 {
		t.Errorf("the entries: started %d, purged %d", b.entryCount(string(pipelines.KindPurgeStarted)), b.entryCount(string(pipelines.KindPurged)))
	}
	b.checkPurgedEntry(t, 3)
}

// checkPurgedEntry holds the entry of the end of a removal to the number of objects it let go of.
func (b *bytesWorld) checkPurgedEntry(t *testing.T, objects int) {
	t.Helper()
	for _, e := range b.rec.Entries() {
		var facts struct{ Objects, Pages int }
		if e.Kind != pipelines.KindPurged {
			continue
		}
		if err := json.Unmarshal(e.Facts, &facts); err != nil || facts.Objects != objects || facts.Pages < 1 {
			t.Errorf("the entry of the removal: %s %v", e.Facts, err)
		}
	}
}

// A pipeline of thousands of attempts is removed with no unit of work larger than a page: the removal's own unit touches a handful of rows
// and queues one job, every job removes at most a page, and when the last one ends nothing of the pipeline is held by anything: every object
// was let go of, once, and no row is left.
func TestPurgingAPipelineOfThousandsOfAttemptsKeepsEveryUnitBounded(t *testing.T) {
	b, _, _, p := purgedWorld(t, "purgebig")
	b.records.SetReleaseBatch(100)
	seeded := b.fill(t, p, 25, 120, 1, 450)
	objects := seeded.objects
	b.store.released = nil
	before := b.rowsOf(t, p.ID)
	if err := b.purge(t, p, "purgebig"); err != nil {
		t.Fatal(err)
	}
	if len(b.queued.jobs) != 1 || b.rowsOf(t, p.ID) != before || len(b.store.released) != 0 {
		t.Fatalf("the removal's own unit queued %d jobs, moved %d rows and let go of %d objects", len(b.queued.jobs), before-b.rowsOf(t, p.ID), len(b.store.released))
	}
	units, _ := b.drain(t, p.ID, 100)
	if units < 30 {
		t.Errorf("only %d units: the work was not paged", units)
	}
	if b.pipelineRows(t, p.ID) != 0 || b.rowsOf(t, p.ID) != 0 {
		t.Error("a pipeline or rows of it are left")
	}
	seen := map[uuid.UUID]int{}
	for _, id := range b.store.released {
		seen[id]++
	}
	for _, id := range objects {
		if seen[id] != 1 {
			t.Fatalf("object %v was let go of %d times", id, seen[id])
		}
	}
	if len(seen) != len(objects)+3 {
		t.Errorf("%d objects let go of, want the %d made and the 3 of the Flight of the world", len(seen), len(objects))
	}
}

// The job can be killed at any point and run again from its first payload: the rows that are left are the work that is left, so what a
// page did is never done twice, and a job delivered after the end does nothing.
func TestThePurgeJobIsIdempotentAndResumable(t *testing.T) {
	b, _, _, p := purgedWorld(t, "purgeagain")
	b.records.SetReleaseBatch(10)
	objects := b.fill(t, p, 3, 40, 1, 25).objects
	b.store.released = nil
	if err := b.purge(t, p, "purgeagain"); err != nil {
		t.Fatal(err)
	}
	first := b.queued.jobs[0]
	run := func(payload []byte) {
		t.Helper()
		if err := b.do(t, b.a, false, func(ctx context.Context, u *work.Unit) error { return b.records.PurgeJob(ctx, u, payload) }); err != nil {
			t.Fatal(err)
		}
	}
	run(first.payload)
	run(first.payload)
	b.queued.jobs = b.queued.jobs[:0]
	// The job killed midway comes back from its first payload, then the queue's own continuation is lost: run from the first payload on.
	for b.pipelineRows(t, p.ID) != 0 {
		run(first.payload)
	}
	b.queued.jobs = nil
	run(first.payload)
	if len(b.queued.jobs) != 0 || b.entryCount(string(pipelines.KindPurged)) != 1 {
		t.Errorf("a job delivered after the end queued %d jobs and left %d entries of the removal", len(b.queued.jobs), b.entryCount(string(pipelines.KindPurged)))
	}
	seen := map[uuid.UUID]int{}
	for _, id := range b.store.released {
		seen[id]++
	}
	for _, id := range objects {
		if seen[id] != 1 {
			t.Fatalf("object %v was let go of %d times", id, seen[id])
		}
	}
	if b.rowsOf(t, p.ID) != 0 {
		t.Error("rows are left")
	}
}

// A pipeline with a Flight that has not ended is not purged, so no step runs while its rows go; one that is being purged starts no Flight.
func TestAPurgeNeverRacesARunningStep(t *testing.T) {
	b := newBytesWorld(t, "purgerace")
	b.records.WithBytes(b.store, b.queued)
	var p pipelines.Pipeline
	if err := b.do(t, b.a, false, func(ctx context.Context, u *work.Unit) (err error) {
		found, err := b.records.Find(ctx, u, "purgerace")
		if err != nil {
			return err
		}
		p, err = b.records.Trash(ctx, u, found.ID, found.Version)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	b.queued.jobs = nil
	if err := b.purge(t, p, "purgerace"); !errors.Is(err, pipelines.ErrOpenFlights) {
		t.Fatalf("a purge with a running Flight: %v", err)
	}
	if len(b.queued.jobs) != 0 || len(b.store.released) != 0 {
		t.Error("a refused purge queued or released something")
	}
	if err := b.do(t, b.a, false, func(ctx context.Context, u *work.Unit) error {
		_, err := b.records.FindTrashed(ctx, u, p.ID)
		return err
	}); err != nil {
		t.Errorf("a pipeline whose purge was refused left the trash: %v", err)
	}
	// End the Flight, purge, and see the pipeline refuse a start while the job has not run.
	b.endWithBytes(t)
	if err := b.purge(t, p, "purgerace"); err != nil {
		t.Fatal(err)
	}
	if err := b.do(t, b.a, false, func(ctx context.Context, u *work.Unit) error {
		_, err := b.flights.Start(ctx, u, "purgerace", "main")
		return err
	}); err == nil {
		t.Error("a Flight started on a pipeline being purged")
	}
	// A removal that was begun is in the trash as purging, cannot be restored, and a purge of it again queues the job again.
	var trashed pipelines.Pipeline
	if err := b.do(t, b.a, false, func(ctx context.Context, u *work.Unit) (err error) {
		trashed, err = b.records.FindTrashed(ctx, u, p.ID)
		return err
	}); err != nil || !trashed.Purging {
		t.Fatalf("a pipeline being purged: %+v %v", trashed, err)
	}
	if err := b.do(t, b.a, false, func(ctx context.Context, u *work.Unit) error {
		_, err := b.records.Restore(ctx, u, p.ID, trashed.Version)
		return err
	}); !errors.Is(err, pipelines.ErrNotFound) {
		t.Errorf("a restore of a pipeline being purged: %v", err)
	}
	if err := b.do(t, b.a, false, func(ctx context.Context, u *work.Unit) error {
		return b.records.Purge(ctx, u, p.ID, trashed.Version, "purgerace")
	}); err != nil || len(b.queued.jobs) != 2 {
		t.Errorf("a second purge of a pipeline being purged: %v, %d jobs queued", err, len(b.queued.jobs))
	}
	b.drain(t, p.ID, 200)
	if b.rowsOf(t, p.ID) != 0 {
		t.Error("rows are left")
	}
}

// planCase is one statement of the walk and the most rows it may read.
type planCase struct {
	query string
	args  []string
	most  int64
}

// checkPlans holds each statement to an index, a page of rows read and no sort.
func (b *bytesWorld) checkPlans(t *testing.T, label string, cases []planCase) {
	t.Helper()
	org := b.a.Organization().ID().String()
	for _, c := range cases {
		plan := testlib.ExplainGenericBound(t, b.appURL, org, purgeQueries, c.query, c.args...)
		t.Logf("%s %-28s indexes %v, rows read %d", label, c.query, plan.Indexes, plan.Read)
		if len(plan.SeqScans) != 0 || len(plan.Indexes) == 0 || plan.Read > c.most || plan.Sorted != 0 {
			t.Errorf("%s: %s reads %v from beginning to end, indexes %v, %d rows (at most %d), sorts %d", label, c.query, plan.SeqScans, plan.Indexes, plan.Read, c.most, plan.Sorted)
		}
	}
}

// cursorOf is the place the next job of a removal works from.
func (b *bytesWorld) cursorOf(t *testing.T) (c struct {
	FromNumber   int64     `json:"from_number"`
	AfterStep    string    `json:"after_step"`
	AfterAttempt int       `json:"after_attempt"`
	AfterEvent   uuid.UUID `json:"after_event"`
}) {
	t.Helper()
	if len(b.queued.jobs) == 0 {
		t.Fatal("no job is queued")
	}
	if err := json.Unmarshal(b.queued.jobs[len(b.queued.jobs)-1].payload, &c); err != nil {
		t.Fatal(err)
	}
	return c
}

// runUntil runs the jobs of a removal one at a time until few rows are left of the kind counted.
func (b *bytesWorld) runUntil(t *testing.T, left func() int64, most int64) {
	t.Helper()
	for left() > most {
		if len(b.queued.jobs) == 0 {
			t.Fatal("the removal ended before the rows were gone")
		}
		j := b.queued.jobs[len(b.queued.jobs)-1]
		b.queued.jobs = b.queued.jobs[:0]
		if err := b.do(t, b.a, false, func(ctx context.Context, u *work.Unit) error { return b.records.PurgeJob(ctx, u, j.payload) }); err != nil {
			t.Fatal(err)
		}
	}
}

// The statements of the walk of a purge are served by indexes, each reading a page and no more, however large the pipeline is, and still
// when most of it has been removed: the walk carries its place, so the dead entries at the low end of an index are not read again.
func TestThePurgeStatementsAreServedByIndexes(t *testing.T) {
	b, _, _, p := purgedWorld(t, "purgeplan")
	seeded := b.fill(t, p, 1500, 2, 1, 3000)
	for _, table := range []string{"flights", "step_attempts", "artifacts", "push_skips"} {
		testlib.Analyze(t, b.appURL, "pipelines."+table)
	}
	lit := func(id uuid.UUID) string { return "'" + id.String() + "'::uuid" }
	list := func(id uuid.UUID) string { return "'{" + id.String() + "}'::uuid[]" }
	orgID := b.a.Organization().ID()
	b.checkPlans(t, "whole", []planCase{
		{"lowestFlightFrom", []string{lit(orgID), lit(p.ID), "1000"}, 3},
		{"attemptsOfFlightAfter", []string{lit(orgID), lit(seeded.flight), "''", "0", "100"}, 105},
		{"artifactObjectsOfAttempts", []string{lit(orgID), list(seeded.attempt)}, 5},
		{"pushSkipsAfter", []string{lit(orgID), lit(p.ID), lit(uuid.Nil), "100"}, 105},
		{"deletePushSkipsByID", []string{lit(orgID), list(seeded.attempt)}, 5},
		{"deleteAttemptsByID", []string{lit(orgID), list(seeded.attempt)}, 5},
		{"deleteFlightsByID", []string{lit(orgID), list(seeded.flight)}, 150},
	})
	if err := b.purge(t, p, "purgeplan"); err != nil {
		t.Fatal(err)
	}
	// Most of the Flights gone: the next Flight, and its attempts after the place the job carries.
	b.runUntil(t, func() int64 { return b.rowsOf(t, p.ID) }, 600)
	c := b.cursorOf(t)
	var next uuid.UUID
	if err := b.do(t, b.a, true, func(ctx context.Context, u *work.Unit) error {
		f, err := pipelinesdb.New(u.Tx()).LowestFlightFrom(ctx, pipelinesdb.LowestFlightFromParams{OrgID: u.Organization(), PipelineID: p.ID, FromNumber: c.FromNumber})
		next = f.ID
		return err
	}); err != nil || c.FromNumber < 1100 {
		t.Fatalf("the place of the job after most of the Flights: %+v, the next Flight %v: %v", c, next, err)
	}
	b.checkPlans(t, "after the Flights", []planCase{
		{"lowestFlightFrom", []string{lit(orgID), lit(p.ID), fmt.Sprint(c.FromNumber)}, 3},
		{"attemptsOfFlightAfter", []string{lit(orgID), lit(next), "'" + c.AfterStep + "'", fmt.Sprint(c.AfterAttempt), "100"}, 105},
	})
	// Most of the skipped pushes gone: the next ones after the event the job carries.
	b.runUntil(t, func() int64 { return b.rowsOf(t, p.ID) }, 0)

	pages := 0
	b.runUntil(t, func() int64 { pages++; return int64(12 - pages) }, 0)
	c = b.cursorOf(t)
	if c.AfterEvent == uuid.Nil {
		t.Fatal("the job carries no place in the skipped pushes")
	}
	b.checkPlans(t, "after the pushes", []planCase{{"pushSkipsAfter", []string{lit(orgID), lit(p.ID), lit(c.AfterEvent), "100"}, 105}})
}

// A page is bounded by what it holds, not by how many attempts it walks: attempts that keep ten artifacts each fill a page of two
// hundred objects with sixteen of them, and an attempt's own objects stay together in one page.
func TestAPurgePageIsBoundedByObjectsNotAttempts(t *testing.T) {
	b, _, _, p := purgedWorld(t, "purgeobjects")
	seeded := b.fill(t, p, 2, 60, 10, 0)
	b.store.released = nil
	if err := b.purge(t, p, "purgeobjects"); err != nil {
		t.Fatal(err)
	}
	units, most := b.drain(t, p.ID, 200)
	if most < 150 || most > 200 {
		t.Errorf("the most objects one unit let go of is %d: a page must hold what the bound allows, and no more than 200", most)
	}
	if want := 2 * 60 * 11 / 200; units < want {
		t.Errorf("%d units for %d objects", units, len(seeded.objects))
	}
	if b.pipelineRows(t, p.ID) != 0 || b.rowsOf(t, p.ID) != 0 {
		t.Error("a pipeline or rows of it are left")
	}
}

// A page goes on into the next Flights until its bound is reached: a pipeline of many small Flights is not a job for each, and each page
// that does not end the removal records one entry.
func TestAPageGoesOnIntoTheNextFlightsUntilItsBoundIsReached(t *testing.T) {
	b, _, _, p := purgedWorld(t, "purgesmall")
	b.fill(t, p, 300, 1, 0, 0)
	if err := b.purge(t, p, "purgesmall"); err != nil {
		t.Fatal(err)
	}
	units, _ := b.drain(t, p.ID, 200)
	if units > 10 {
		t.Errorf("%d units for 300 Flights of one attempt: a page must go on into the next Flights", units)
	}
	if got := b.entryCount(string(pipelines.KindPurgePage)); got != units-1 {
		t.Errorf("%d entries of a page for %d units, want one for each but the last", got, units)
	}
	b.checkPurgedEntry(t, 300+3)
}

// A unit that fails midway (the tenth release of a page) changes nothing: the rows are all there, no entry of the page and no job were
// made, and the unit run again does the page, so every object is let go of once.
func TestAPageThatFailsMidwayChangesNothingAndTheRerunDoesItOnce(t *testing.T) {
	b, _, _, p := purgedWorld(t, "purgefail")
	b.records.SetReleaseBatch(50)
	objects := b.fill(t, p, 3, 40, 1, 25).objects
	b.store.released = nil
	if err := b.purge(t, p, "purgefail"); err != nil {
		t.Fatal(err)
	}
	first := b.queued.jobs[0]
	b.queued.jobs = nil
	before, entries, released := b.rowsOf(t, p.ID), len(b.rec.Entries()), len(b.store.released)
	b.store.releaseFailAt, b.store.releaseErr = b.store.releases+10, errors.New("the store refused the release")
	err := b.do(t, b.a, false, func(ctx context.Context, u *work.Unit) error { return b.records.PurgeJob(ctx, u, first.payload) })
	if !errors.Is(err, b.store.releaseErr) {
		t.Fatalf("a page whose tenth release failed: %v", err)
	}
	// What the store did in the unit that was rolled back is what the blob part undoes with the unit (the test of the blob part holds that).
	b.store.released = b.store.released[:released]
	if b.rowsOf(t, p.ID) != before || len(b.rec.Entries()) != entries || len(b.queued.jobs) != 0 {
		t.Fatalf("the failed page changed %d rows, recorded %d entries and queued %d jobs", before-b.rowsOf(t, p.ID), len(b.rec.Entries())-entries, len(b.queued.jobs))
	}
	b.queued.jobs = []queuedJob{first}
	b.drain(t, p.ID, 50)
	seen := map[uuid.UUID]int{}
	for _, id := range b.store.released {
		seen[id]++
	}
	for _, id := range objects {
		if seen[id] != 1 {
			t.Fatalf("object %v was let go of %d times", id, seen[id])
		}
	}
	if b.pipelineRows(t, p.ID) != 0 {
		t.Error("the pipeline is left")
	}
}

// A hold on the Organization is not a failure of the job: the error the store answers is the hold of the Organization, which the queue holds
// the job for, and the page changed nothing.
func TestAPageUnderAHoldChangesNothingAndAnswersTheHold(t *testing.T) {
	b, _, _, p := purgedWorld(t, "purgehold")
	b.fill(t, p, 2, 5, 1, 0)
	if err := b.purge(t, p, "purgehold"); err != nil {
		t.Fatal(err)
	}
	first := b.queued.jobs[0]
	before := b.rowsOf(t, p.ID)
	b.store.releaseFailAt, b.store.releaseErr = b.store.releases+1, fmt.Errorf("the Organization is held: %w", tenancy.ErrSuspended)
	err := b.do(t, b.a, false, func(ctx context.Context, u *work.Unit) error { return b.records.PurgeJob(ctx, u, first.payload) })
	if !errors.Is(err, tenancy.ErrSuspended) || b.rowsOf(t, p.ID) != before {
		t.Fatalf("a page under a hold: %v, %d rows changed", err, before-b.rowsOf(t, p.ID))
	}
}

// A removal whose job gave up (every try failed) is not lost: it is listed in the trash as purging, cannot be restored, and a purge of it
// again queues the job again, which finishes it.
func TestAPurgeThatGaveUpIsListedAsPurgingAndAPurgeAgainFinishesIt(t *testing.T) {
	b, _, _, p := purgedWorld(t, "purgegaveup")
	b.records.SetReleaseBatch(50)
	b.fill(t, p, 3, 40, 1, 10)
	if err := b.purge(t, p, "purgegaveup"); err != nil {
		t.Fatal(err)
	}
	// The queue ran the job, it failed on every try, and the job is no more.
	b.store.releaseFailAt, b.store.releaseErr = b.store.releases+1, errors.New("the store is down")
	if err := b.do(t, b.a, false, func(ctx context.Context, u *work.Unit) error {
		return b.records.PurgeJob(ctx, u, b.queued.jobs[0].payload)
	}); err == nil {
		t.Fatal("the page did not fail")
	}
	b.queued.jobs = nil
	var listed []pipelines.Pipeline
	if err := b.do(t, b.a, true, func(ctx context.Context, u *work.Unit) (err error) {
		listed, err = b.records.ListTrash(ctx, u, uuid.Nil, 10)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 || listed[0].ID != p.ID || !listed[0].Purging {
		t.Fatalf("the trash: %+v, want the pipeline marked as purging", listed)
	}
	if err := b.do(t, b.a, false, func(ctx context.Context, u *work.Unit) error {
		return b.records.Purge(ctx, u, p.ID, listed[0].Version, "not-the-name")
	}); !errors.Is(err, pipelines.ErrConfirm) || len(b.queued.jobs) != 0 {
		t.Fatalf("a purge again with a wrong name: %v, %d jobs queued", err, len(b.queued.jobs))
	}
	if err := b.do(t, b.a, false, func(ctx context.Context, u *work.Unit) error {
		return b.records.Purge(ctx, u, p.ID, listed[0].Version, "purgegaveup")
	}); err != nil || len(b.queued.jobs) != 1 {
		t.Fatalf("a purge again: %v, %d jobs queued", err, len(b.queued.jobs))
	}
	b.drain(t, p.ID, 50)
	if b.pipelineRows(t, p.ID) != 0 || b.rowsOf(t, p.ID) != 0 || b.entryCount(string(pipelines.KindPurged)) != 1 {
		t.Error("the removal did not finish")
	}
}

// runJob runs the job of a removal in a unit of its own.
func (b *bytesWorld) runJob(t *testing.T, payload []byte) error {
	t.Helper()
	return b.do(t, b.a, false, func(ctx context.Context, u *work.Unit) error { return b.records.PurgeJob(ctx, u, payload) })
}

// Two jobs of one removal that run at once (a job that was delivered twice) take turns on the pipeline's row: no error, and every object is
// let go of once.
func TestTwoPurgeJobsAtOnceTakeTurns(t *testing.T) {
	b, _, _, p := purgedWorld(t, "purgetwice")
	b.records.SetReleaseBatch(50)
	objects := b.fill(t, p, 4, 40, 1, 30).objects
	b.store.released = nil
	if err := b.purge(t, p, "purgetwice"); err != nil {
		t.Fatal(err)
	}
	first := b.queued.jobs[0]
	for round := 0; b.pipelineRows(t, p.ID) != 0; round++ {
		if round > 1000 {
			t.Fatal("the removal does not end")
		}
		errs := make(chan error, 2)
		for range 2 {
			go func() {
				errs <- b.runJob(t, first.payload)
			}()
		}
		for range 2 {
			if err := <-errs; err != nil {
				t.Fatal(err)
			}
		}
	}
	seen := map[uuid.UUID]int{}
	for _, id := range b.store.released {
		seen[id]++
	}
	for _, id := range objects {
		if seen[id] != 1 {
			t.Fatalf("object %v was let go of %d times", id, seen[id])
		}
	}
	if b.entryCount(string(pipelines.KindPurged)) != 1 {
		t.Errorf("%d entries of the end of the removal", b.entryCount(string(pipelines.KindPurged)))
	}
}

// A pipeline that is being purged is read as gone: its Flights, their steps, logs and artifacts are not found.
func TestThePartsOfAPipelineBeingPurgedAreReadAsGone(t *testing.T) {
	b, _, _, p := purgedWorld(t, "purgegone")
	flight := b.flight.ID
	read := func() (errs []error) {
		if err := b.do(t, b.a, true, func(ctx context.Context, u *work.Unit) error {
			_, e1 := b.flights.GetFlight(ctx, u, flight)
			_, e2 := b.flights.FlightSteps(ctx, u, flight, "", 0, 10)
			_, e3 := b.flights.ListArtifacts(ctx, u, flight, "", 0, "", 10)
			_, e4 := b.flights.LogFile(ctx, u, flight, "build", pipelines.LogRead{})
			errs = []error{e1, e2, e3, e4}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		return errs
	}
	for i, err := range read() {
		if err != nil {
			t.Fatalf("read %d before the purge: %v", i, err)
		}
	}
	if err := b.purge(t, p, "purgegone"); err != nil {
		t.Fatal(err)
	}
	for i, err := range read() {
		if !errors.Is(err, pipelines.ErrNoFlight) {
			t.Errorf("read %d of a pipeline being purged: %v, want not found", i, err)
		}
	}
}

// A server that has bytes and no queue of jobs would remove a pipeline in one unit that grows with it: the module does not start there.
func TestAServerWithBytesAndNoQueueDoesNotStartTheModule(t *testing.T) {
	set, err := module.Load(pipelines.Module{}, gitStub{}, identityStub{})
	if err != nil {
		t.Fatal(err)
	}
	deps := moduletest.Deps()
	deps.Blobs, deps.Crypt = module.NewBlobs(nil, nil, nil), crypttest.New(t)
	if err = moduletest.Register(set, &deps); err != nil {
		t.Fatal(err)
	}
	if _, err = set.Start(t.Context(), deps); !errors.Is(err, pipelines.ErrNoJobs) {
		t.Fatalf("a module started with bytes and no queue: %v", err)
	}
}

// lowestRemaining is the Flight a removal works on next, and the log object of its first attempt.
func (b *bytesWorld) lowestRemaining(t *testing.T, p uuid.UUID) (number int64, log uuid.UUID) {
	t.Helper()
	if err := b.do(t, b.a, true, func(ctx context.Context, u *work.Unit) error {
		q := pipelinesdb.New(u.Tx())
		f, err := q.LowestFlightFrom(ctx, pipelinesdb.LowestFlightFromParams{OrgID: u.Organization(), PipelineID: p})
		if err != nil {
			return err
		}
		number = f.Number
		page, err := q.AttemptsOfFlightAfter(ctx, pipelinesdb.AttemptsOfFlightAfterParams{OrgID: u.Organization(), FlightID: f.ID, PageSize: 1})
		if err == nil && len(page) == 1 && page[0].LogObjectID != nil {
			log = *page[0].LogObjectID
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return number, log
}

// A job from the first payload of a removal (a person purged again) goes past a Flight that another job stopped in the middle of; the
// continuation of that other job, with its place in that Flight, then meets the next Flight. Its place is not the next Flight's: it starts the
// Flight from its first attempt, and no object of any Flight is left unreleased or released twice.
func TestAStaleContinuationNeverSkipsTheAttemptsOfAnotherFlight(t *testing.T) {
	b, _, _, p := purgedWorld(t, "purgestale")
	b.records.SetReleaseBatch(50)
	objects := b.fill(t, p, 2, 40, 1, 0).objects
	b.store.released = nil
	if err := b.purge(t, p, "purgestale"); err != nil {
		t.Fatal(err)
	}
	first := b.queued.jobs[0]
	b.queued.jobs = nil
	if err := b.runJob(t, first.payload); err != nil { // one page of the first chain: it stops inside a Flight of the fill
		t.Fatal(err)
	}
	continuation := b.queued.jobs[len(b.queued.jobs)-1]
	b.queued.jobs = nil
	stoppedIn := cursorOf2(t, continuation.payload)
	if stoppedIn == 0 {
		t.Fatal("the page did not stop inside a Flight")
	}
	// The other chain, from the first payload, goes past the Flight.
	for {
		number, _ := b.lowestRemaining(t, p.ID)
		if number > stoppedIn {
			break
		}
		if err := b.runJob(t, first.payload); err != nil {
			t.Fatal(err)
		}
	}
	_, firstLog := b.lowestRemaining(t, p.ID)
	before := len(b.store.released)
	if err := b.runJob(t, continuation.payload); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(b.store.released[before:], firstLog) {
		t.Error("the stale continuation skipped the first attempt of the next Flight: it kept its place from another Flight")
	}
	for b.pipelineRows(t, p.ID) != 0 {
		if err := b.runJob(t, first.payload); err != nil {
			t.Fatal(err)
		}
	}
	seen := map[uuid.UUID]int{}
	for _, id := range b.store.released {
		seen[id]++
	}
	for _, id := range objects {
		if seen[id] != 1 {
			t.Fatalf("object %v was let go of %d times", id, seen[id])
		}
	}
}

// cursorOf2 is the number of the Flight the place of a payload belongs to (zero when it has none).
func cursorOf2(t *testing.T, payload []byte) (n int64) {
	t.Helper()
	var c struct {
		FromNumber int64  `json:"from_number"`
		AfterStep  string `json:"after_step"`
	}
	if err := json.Unmarshal(payload, &c); err != nil {
		t.Fatal(err)
	}
	if c.AfterStep == "" {
		return 0
	}
	return c.FromNumber
}

// A Flight is never removed while an attempt of it is left, whatever the place in the payload says: a place that is past every attempt
// of the Flight (a wrong one) finds none to take, and the Flight, its attempts and what they hold stay for a later page to let go of.
func TestAFlightWithAttemptsLeftIsNeverRemovedWhateverThePlaceSays(t *testing.T) {
	b, _, _, p := purgedWorld(t, "purgeguard")
	b.records.SetReleaseBatch(50)
	objects := b.fill(t, p, 2, 10, 1, 0).objects
	b.store.released = nil
	if err := b.purge(t, p, "purgeguard"); err != nil {
		t.Fatal(err)
	}
	first := b.queued.jobs[0]
	b.queued.jobs = nil
	wrong, err := json.Marshal(map[string]any{"pipeline": p.ID, "name": "purgeguard", "from_number": 1000, "after_step": "step-99999", "after_attempt": 1})
	if err != nil {
		t.Fatal(err)
	}
	if err = b.runJob(t, wrong); err != nil {
		t.Fatal(err)
	}
	if left := b.rowsOf(t, p.ID); left < 20 {
		t.Fatalf("a Flight was removed with its attempts: %d rows left", left)
	}
	for b.pipelineRows(t, p.ID) != 0 {
		if err = b.runJob(t, first.payload); err != nil {
			t.Fatal(err)
		}
	}
	seen := map[uuid.UUID]int{}
	for _, id := range b.store.released {
		seen[id]++
	}
	for _, id := range objects {
		if seen[id] != 1 {
			t.Fatalf("object %v was let go of %d times", id, seen[id])
		}
	}
}
