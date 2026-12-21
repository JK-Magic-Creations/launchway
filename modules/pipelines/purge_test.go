package pipelines_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

const purgeQueries = "modules/pipelines/pipelinesdb"

// rowsOf counts the Flights, attempts and artifacts the Organization holds: in these worlds, those of the pipeline that is purged.
func (b *bytesWorld) rowsOf(t *testing.T, _ uuid.UUID) int64 {
	t.Helper()
	var n int64
	if err := b.do(t, b.a, true, func(ctx context.Context, u *work.Unit) error {
		h, err := pipelinesdb.New(u.Tx()).CountFlightHoldings(ctx, b.a.Organization().ID())
		n = h.Flights + h.StepAttempts + h.Artifacts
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

// fill gives a pipeline that has ended Flights: flights Flights of perFlight attempts each, every attempt with a log and every second one with
// an artifact, and skipped pushes, with the module's own statements in one unit (that records one entry, as the unit's check asks).
func (b *bytesWorld) fill(t *testing.T, p pipelines.Pipeline, flights, perFlight, skips int) filled {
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
				if _, err := q.KeepAttemptLog(ctx, pipelinesdb.KeepAttemptLogParams{OrgID: org, ID: attempt, LogObjectID: &log, LogBytes: pgtype.Int8{Int64: 1, Valid: true}}); err != nil {
					return err
				}
				out.objects = append(out.objects, log)
				if a%2 != 0 {
					continue
				}
				art := uuid.New()
				if _, err := q.InsertArtifact(ctx, pipelinesdb.InsertArtifactParams{OrgID: org, ID: uuid.New(), FlightID: flight, AttemptID: attempt, Name: "out", ObjectID: art, Manifest: []byte("[]")}); err != nil {
					return err
				}
				out.objects = append(out.objects, art)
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
func (b *bytesWorld) drain(t *testing.T, pipeline uuid.UUID, bound int) (units int) {
	t.Helper()
	for len(b.queued.jobs) > 0 {
		j := b.queued.jobs[0]
		b.queued.jobs = b.queued.jobs[1:]
		if j.kind != pipelines.JobPurge {
			t.Fatalf("a job of kind %s", j.kind)
		}
		before, releasedBefore := b.rowsOf(t, pipeline), len(b.store.released)
		if err := b.do(t, b.a, false, func(ctx context.Context, u *work.Unit) error { return b.records.PurgeJob(ctx, u, j.payload) }); err != nil {
			t.Fatal(err)
		}
		removed, released := before-b.rowsOf(t, pipeline), len(b.store.released)-releasedBefore
		// A page is at most bound attempts, with their artifacts, then a Flight; or at most bound skipped pushes.
		if removed > int64(2*bound+1) || released > 2*bound {
			t.Fatalf("a unit removed %d rows and let go of %d objects, with a page of %d", removed, released, bound)
		}
		units++
		if units > 100000 {
			t.Fatal("the purge does not end")
		}
	}
	return units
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
	seeded := b.fill(t, p, 25, 120, 450)
	objects := seeded.objects
	b.store.released = nil
	before := b.rowsOf(t, p.ID)
	if err := b.purge(t, p, "purgebig"); err != nil {
		t.Fatal(err)
	}
	if len(b.queued.jobs) != 1 || b.rowsOf(t, p.ID) != before || len(b.store.released) != 0 {
		t.Fatalf("the removal's own unit queued %d jobs, moved %d rows and let go of %d objects", len(b.queued.jobs), before-b.rowsOf(t, p.ID), len(b.store.released))
	}
	units := b.drain(t, p.ID, 100)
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
	objects := b.fill(t, p, 3, 40, 25).objects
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

// A pipeline with a Flight that has not ended is not purged, so no step runs while its rows go; one that is being purged is out of the trash,
// starts no Flight and is read as gone.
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
	// End the Flight, purge, and see the pipeline gone to every read and start while the job has not run.
	b.endWithBytes(t)
	if err := b.purge(t, p, "purgerace"); err != nil {
		t.Fatal(err)
	}
	if err := b.do(t, b.a, false, func(ctx context.Context, u *work.Unit) error {
		_, err := b.records.FindTrashed(ctx, u, p.ID)
		return err
	}); !errors.Is(err, pipelines.ErrNotFound) {
		t.Errorf("a pipeline being purged is still in the trash: %v", err)
	}
	if err := b.do(t, b.a, false, func(ctx context.Context, u *work.Unit) error {
		_, err := b.flights.Start(ctx, u, "purgerace", "main")
		return err
	}); err == nil {
		t.Error("a Flight started on a pipeline being purged")
	}
	if err := b.do(t, b.a, false, func(ctx context.Context, u *work.Unit) error {
		return b.records.Purge(ctx, u, p.ID, p.Version, "purgerace")
	}); !errors.Is(err, pipelines.ErrNotFound) {
		t.Errorf("a second purge of a pipeline being purged: %v", err)
	}
	b.drain(t, p.ID, 200)
	if b.rowsOf(t, p.ID) != 0 {
		t.Error("rows are left")
	}
}

// The statements of the walk of a purge are served by indexes, each reading a page and no more, however large the pipeline is.
func TestThePurgeStatementsAreServedByIndexes(t *testing.T) {
	b, _, _, p := purgedWorld(t, "purgeplan")
	seeded := b.fill(t, p, 300, 10, 3000)
	flight, attempt := seeded.flight, seeded.attempt
	for _, table := range []string{"flights", "step_attempts", "artifacts", "push_skips"} {
		testlib.Analyze(t, b.appURL, "pipelines."+table)
	}
	lit := func(id uuid.UUID) string { return "'" + id.String() + "'::uuid" }
	list := func(id uuid.UUID) string { return "'{" + id.String() + "}'::uuid[]" }
	orgID := b.a.Organization().ID()
	org := orgID.String()
	for _, c := range []struct {
		query string
		args  []string
		most  int64
	}{
		{"lowestFlightOfPipeline", []string{lit(orgID), lit(p.ID)}, 3},
		{"attemptsOfFlightPage", []string{lit(orgID), lit(flight), "100"}, 105},
		{"artifactObjectsOfAttempts", []string{lit(orgID), list(attempt)}, 5},
		{"pushSkipsPage", []string{lit(orgID), lit(p.ID), "100"}, 105},
		{"deletePushSkipsByID", []string{lit(orgID), list(attempt)}, 5},
		{"deleteAttemptsByID", []string{lit(orgID), list(attempt)}, 5},
		{"deleteFlightByID", []string{lit(orgID), lit(flight)}, 150},
	} {
		plan := testlib.ExplainGenericBound(t, b.appURL, org, purgeQueries, c.query, c.args...)
		t.Logf("%-28s indexes %v, rows read %d", c.query, plan.Indexes, plan.Read)
		if len(plan.SeqScans) != 0 || len(plan.Indexes) == 0 || plan.Read > c.most || plan.Sorted != 0 {
			t.Errorf("%s reads %v from beginning to end, indexes %v, %d rows (at most %d), sorts %d", c.query, plan.SeqScans, plan.Indexes, plan.Read, c.most, plan.Sorted)
		}
	}
}
