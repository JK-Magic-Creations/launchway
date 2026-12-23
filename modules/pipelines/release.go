package pipelines

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/definition"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// JobPurge is the job that removes a pipeline that is being purged, a page of its work at a time: it lets go of the stored logs and
// artifacts of the page, removes the rows of the page, and queues itself again until nothing is left, when it removes the pipeline and
// records the removal. The purge itself only marks the pipeline and queues the first job, so no unit of work grows with the pipeline.
const JobPurge = "pipelines.purge_pipeline"

// purgePage is the cost of one unit of a purge: a Flight costs one, an attempt costs one and one for each stored object it holds (its log
// and each artifact), a skipped push costs one. A unit stops before the attempt that would pass it (it takes one whole attempt at least),
// and goes on into the next Flights while there is cost left, so a pipeline of many small Flights is not a job for each of them.
const purgePage = 200

// purgeAttempts is how many times the job is tried before it is failed: its pages are idempotent, so a long run of faults is worth
// waiting out, and a person can resume a purge that gave up (Purge on a pipeline that is being purged queues the job again).
const purgeAttempts = 50

// maxObjectsOfAttempt answers what an attempt holds at most: its log, its list of tests and the most artifacts and outputs a step may have.
func maxObjectsOfAttempt() int { return 2 + artifactSlots + definition.MaxOutputs() }

// purgeJob is the payload of JobPurge: the pipeline, its name for the entry of the removal, how far the walk has come, and what the earlier
// units did. The rows that are left are the rest of the work, so a unit that is run again from an earlier payload does what is left;
// the place only keeps it from walking over what was removed.
type purgeJob struct {
	Pipeline uuid.UUID `json:"pipeline"`
	Name     string    `json:"name"`
	Objects  int       `json:"objects"`
	Pages    int       `json:"pages"`
	// FromNumber is the number of the first Flight still to work on; AfterStep and AfterAttempt the last attempt of it that was removed
	// (no step when none was); AfterEvent the last skipped push that was removed.
	FromNumber   int64     `json:"from_number"`
	AfterStep    string    `json:"after_step,omitempty"`
	AfterAttempt int32     `json:"after_attempt,omitempty"`
	AfterEvent   uuid.UUID `json:"after_event,omitempty"`
}

// WithBytes gives the work on pipelines the module's way to the bytes of the steps and its queue of jobs, which a removal for good needs:
// it lets go of the stored objects of the pipeline's logs and artifacts before the rows that name them are removed.
func (r *Records) WithBytes(b byteStore, q jobEnqueuer) *Records {
	r.blobs, r.queue = b, q
	return r
}

func (r *Records) purgeBound() int {
	if r.releaseBatch > 0 {
		return r.releaseBatch
	}
	return purgePage
}

// queuePurge queues the job of a purge, once: a job that waits for the pipeline already is the one that goes on.
func (r *Records) queuePurge(ctx context.Context, u *work.Unit, job purgeJob) error {
	_, err := r.queue.EnqueueFor(ctx, u, JobPurge, job, jobs.DedupKey("purge:"+job.Pipeline.String()), jobs.MaxAttempts(purgeAttempts))
	return err
}

// startPurge is the whole of what a purge does in its own unit: it marks the pipeline as being purged, which takes it out of the
// ordinary trash and ends every read of its Flights, frees its place and its grants, and queues the job that removes what it holds.
// Without a queue of jobs (only where the server gives no bytes either) the pipeline is removed at once.
func (r *Records) startPurge(ctx context.Context, u *work.Unit, id uuid.UUID, name string) error {
	q, org := pipelinesdb.New(u.Tx()), u.Organization()
	if _, err := q.BeginPurge(ctx, pipelinesdb.BeginPurgeParams{OrgID: org, ID: id}); err != nil {
		return err
	}
	if _, err := q.ReleaseSlot(ctx, org); err != nil {
		return err
	}
	if err := removeGrantsOf(ctx, u, GrantToPipeline, id); err != nil {
		return err
	}
	if err := u.Record(ctx, entry.Entry{Kind: KindPurgeStarted, Target: target(id), Facts: map[string]any{"name": name}}); err != nil {
		return err
	}
	job := purgeJob{Pipeline: id, Name: name}
	if r.queue == nil {
		return r.finishPurge(ctx, u, job)
	}
	return r.queuePurge(ctx, u, job)
}

// resumePurge queues the job of a pipeline that is being purged again, for a purge that gave up: pages are idempotent, and a job that
// waits already is not queued twice.
func (r *Records) resumePurge(ctx context.Context, u *work.Unit, row pipelinesdb.PipelinesPipeline) error {
	if r.queue == nil {
		return r.finishPurge(ctx, u, purgeJob{Pipeline: row.ID, Name: row.Name})
	}
	return r.queuePurge(ctx, u, purgeJob{Pipeline: row.ID, Name: row.Name})
}

// finishPurge removes the pipeline, which has nothing left, and records the removal.
func (r *Records) finishPurge(ctx context.Context, u *work.Unit, job purgeJob) error {
	if err := r.unplace(ctx, u, job.Pipeline); err != nil {
		return err
	}
	if _, err := pipelinesdb.New(u.Tx()).PurgePipeline(ctx, pipelinesdb.PurgePipelineParams{OrgID: u.Organization(), ID: job.Pipeline}); err != nil {
		return err
	}
	return u.Record(ctx, entry.Entry{Kind: KindPurged, Target: target(job.Pipeline), Facts: map[string]any{
		"name": job.Name, "objects": int64(job.Objects), "pages": int64(job.Pages)}})
}

// PurgeJob is the job of JobPurge: one bounded page of the removal of a pipeline that is being purged, from the place its payload names:
// the Flights in the order of their numbers, in each a run of attempts (the objects of each let go of, each as the attempt that holds it,
// an object let go of already is no error; then the attempts removed), a Flight removed with its last attempts; with no Flight left a run
// of the skipped pushes, and the pipeline with the last of those. It queues itself again unless it removed the pipeline. A pipeline that
// is gone is the work done, so a job that is delivered again does nothing. An Organization that is suspended holds the job (the error
// the blob part answers is also tenancy.ErrSuspended), and nothing of the page is done.
func (r *Records) PurgeJob(ctx context.Context, u *work.Unit, raw []byte) error {
	var job purgeJob
	if err := json.Unmarshal(raw, &job); err != nil {
		return fmt.Errorf("the payload of a purge: %w", err)
	}
	q := pipelinesdb.New(u.Tx())
	if _, err := q.LockPurging(ctx, pipelinesdb.LockPurgingParams{OrgID: u.Organization(), ID: job.Pipeline}); tenancy.IsNoRows(err) {
		return nil
	} else if err != nil {
		return err
	}
	done, rows, released, err := r.purgePageOf(ctx, u, q, &job)
	if err != nil {
		return err
	}
	job.Objects += released
	job.Pages++
	if done {
		return r.finishPurge(ctx, u, job)
	}
	if err = u.Record(ctx, entry.Entry{Kind: KindPurgePage, Target: target(job.Pipeline), Facts: map[string]any{"rows": rows, "objects": int64(released)}}); err != nil {
		return err
	}
	return r.queuePurge(ctx, u, job)
}

// purgePageOf does one page of the work and moves the place in the job on: whether nothing is left of the pipeline after it, how many
// rows it removed and how many objects it let go of. A page ends when its cost (purgePage) is spent.
func (r *Records) purgePageOf(ctx context.Context, u *work.Unit, q *pipelinesdb.Queries, job *purgeJob) (done bool, rows int64, released int, err error) {
	org, budget := u.Organization(), r.purgeBound()
	start, flightsLeft := budget, true
	var emptied []uuid.UUID
	for budget > 0 && flightsLeft {
		flight, ferr := q.LowestFlightFrom(ctx, pipelinesdb.LowestFlightFromParams{OrgID: org, PipelineID: job.Pipeline, FromNumber: job.FromNumber})
		if tenancy.IsNoRows(ferr) {
			flightsLeft = false
			break
		}
		if ferr != nil {
			return false, rows, released, ferr
		}
		// The place in the Flight belongs to the Flight it was made in: a job that comes from another chain's payload may find another one.
		if flight.Number != job.FromNumber {
			job.AfterStep, job.AfterAttempt = "", 0
		}
		budget--
		taken, spent, n, finished, rerr := r.purgeAttempts(ctx, u, q, job, flight.ID, budget, budget == start-1)
		released += n
		rows += int64(taken)
		budget -= spent
		if rerr != nil {
			return false, rows, released, rerr
		}
		if !finished {
			job.FromNumber = flight.Number
			break
		}
		emptied = append(emptied, flight.ID)
		job.FromNumber, job.AfterStep, job.AfterAttempt = flight.Number+1, "", 0
	}
	if len(emptied) > 0 {
		n, derr := r.deleteEmptied(ctx, q, job, org, emptied)
		if derr != nil {
			return false, rows, released, derr
		}
		rows += n
	}
	if flightsLeft {
		return false, rows, released, nil
	}
	// No Flight is left to the walk, and the removal of the pipeline takes whatever Flight is left with it: look from the start once more, so a
	// Flight the walk went past (a wrong place) is not removed with objects that were never let go of.
	if _, ferr := q.LowestFlightFrom(ctx, pipelinesdb.LowestFlightFromParams{OrgID: org, PipelineID: job.Pipeline}); ferr == nil {
		job.FromNumber, job.AfterStep, job.AfterAttempt = 0, "", 0
		return false, rows, released, nil
	} else if !tenancy.IsNoRows(ferr) {
		return false, rows, released, ferr
	}
	done, n, err := r.purgeRest(ctx, u, q, job, budget)
	return done, rows + n, released, err
}

// purgeRest removes what a pipeline without Flights still has, a page of each kind at a time.
func (r *Records) purgeRest(ctx context.Context, u *work.Unit, q *pipelinesdb.Queries, job *purgeJob, budget int) (done bool, rows int64, err error) {
	done, rows, err = r.purgeSkips(ctx, u, q, job, budget)
	if err != nil || !done {
		return false, rows, err
	}
	n, err := q.DeleteItemTimes(ctx, pipelinesdb.DeleteItemTimesParams{OrgID: u.Organization(), PipelineID: job.Pipeline, Batch: eraseBatch})
	if rows += n; err != nil || n == eraseBatch {
		return false, rows, err
	}
	// The texts of its file are the last: no Flight names one any more.
	n, err = q.DeleteDefinitionFiles(ctx, pipelinesdb.DeleteDefinitionFilesParams{OrgID: u.Organization(), PipelineID: job.Pipeline, Batch: filesPage})
	return n < filesPage, rows + n, err
}

// deleteEmptied removes Flights the page found empty, and never one that still has an attempt, whatever the place in the job says: the
// removal of a Flight takes its attempts and their artifacts with it, and an object they hold would then never be let go of. A Flight that
// still has one is left, and the walk goes back to it (the lowest of them) from its first attempt, so the next page lets its objects go.
func (*Records) deleteEmptied(ctx context.Context, q *pipelinesdb.Queries, job *purgeJob, org uuid.UUID, emptied []uuid.UUID) (int64, error) {
	held, err := q.FlightsWithAttempts(ctx, pipelinesdb.FlightsWithAttemptsParams{OrgID: org, Ids: emptied})
	if err != nil {
		return 0, err
	}
	if len(held) > 0 {
		skip := make(map[uuid.UUID]bool, len(held))
		for _, h := range held {
			skip[h.ID] = true
		}
		job.FromNumber, job.AfterStep, job.AfterAttempt = held[0].Number, "", 0
		emptied = slices.DeleteFunc(slices.Clone(emptied), func(id uuid.UUID) bool { return skip[id] })
	}
	if len(emptied) == 0 {
		return 0, nil
	}
	return q.DeleteFlightsByID(ctx, pipelinesdb.DeleteFlightsByIDParams{OrgID: org, Ids: emptied})
}

// purgeAttempts works on the attempts of one Flight from the place in the job, within the budget: it lets go of the objects of the ones it
// takes and removes them: an attempt whose objects pass the budget is taken alone when it is the first work of the page (force), or else
// left for the next page, so a page never holds more than its budget unless one attempt does. It answers how many attempts it took, what they cost, how many objects it
// let go of, and whether the Flight has no attempt left.
func (r *Records) purgeAttempts(ctx context.Context, u *work.Unit, q *pipelinesdb.Queries, job *purgeJob, flight uuid.UUID, budget int, force bool) (taken, spent, released int, finished bool, err error) {
	limit := max(budget, 1)
	page, err := q.AttemptsOfFlightAfter(ctx, pipelinesdb.AttemptsOfFlightAfterParams{OrgID: u.Organization(), FlightID: flight, AfterStep: job.AfterStep, AfterAttempt: job.AfterAttempt, PageSize: clampInt32(int64(limit))})
	if err != nil {
		return 0, 0, 0, false, err
	}
	chosen := make([]pipelinesdb.AttemptsOfFlightAfterRow, 0, len(page))
	for _, a := range page {
		cost := 1 + maxObjectsOfAttempt()
		if a.ArtifactCount.Valid {
			cost = 1 + int(a.ArtifactCount.Int32) + int(a.OutputCount)
			if a.LogObjectID != nil {
				cost++
			}
			if a.HasTests {
				cost++
			}
		}
		if spent+cost > budget && (len(chosen) > 0 || !force) {
			break
		}
		chosen = append(chosen, a)
		spent += cost
	}
	finished = len(chosen) == len(page) && len(page) < limit
	if len(chosen) == 0 {
		return 0, 0, 0, finished, nil
	}
	ids := make([]uuid.UUID, 0, len(chosen))
	for _, a := range chosen {
		ids = append(ids, a.ID)
	}
	if released, err = r.letGoOfPage(ctx, u, q, chosen, ids); err != nil {
		return 0, 0, released, false, err
	}
	if _, err = q.DeleteAttemptsByID(ctx, pipelinesdb.DeleteAttemptsByIDParams{OrgID: u.Organization(), Ids: ids}); err != nil {
		return 0, 0, released, false, err
	}
	last := chosen[len(chosen)-1]
	job.AfterStep, job.AfterAttempt = last.Step, last.Attempt
	return len(chosen), spent, released, finished, nil
}

// purgeSkips removes a run of the pushes the pipeline skipped from the place in the job, within the budget. It answers whether that was
// the last of them (nothing else is left of the pipeline) and how many it removed.
func (*Records) purgeSkips(ctx context.Context, u *work.Unit, q *pipelinesdb.Queries, job *purgeJob, budget int) (done bool, removed int64, err error) {
	org, limit := u.Organization(), clampInt32(int64(max(budget, 1)))
	skips, err := q.PushSkipsAfter(ctx, pipelinesdb.PushSkipsAfterParams{OrgID: org, PipelineID: job.Pipeline, AfterEvent: job.AfterEvent, PageSize: limit})
	if err != nil || len(skips) == 0 {
		return err == nil, 0, err
	}
	ids := make([]uuid.UUID, 0, len(skips))
	for _, s := range skips {
		ids = append(ids, s.ID)
	}
	removed, err = q.DeletePushSkipsByID(ctx, pipelinesdb.DeletePushSkipsByIDParams{OrgID: org, Ids: ids})
	job.AfterEvent = skips[len(skips)-1].EventID
	return len(skips) < int(limit), removed, err
}

// letGoOfPage lets go of the stored log of each attempt of a page and of the artifacts they kept, each as the attempt that holds it. It
// answers how many objects it let go of.
func (r *Records) letGoOfPage(ctx context.Context, u *work.Unit, q *pipelinesdb.Queries, attempts []pipelinesdb.AttemptsOfFlightAfterRow, ids []uuid.UUID) (released int, err error) {
	if r.blobs == nil {
		return 0, nil
	}
	for _, a := range attempts {
		if a.LogObjectID == nil || a.TakenFrom != nil { // the attempt that ran holds what one that took it over shows
			continue
		}
		if err = r.blobs.Release(ctx, u, *a.LogObjectID, a.ID); err != nil {
			return released, err
		}
		released++
	}
	arts, err := q.ArtifactObjectsOfAttempts(ctx, pipelinesdb.ArtifactObjectsOfAttemptsParams{OrgID: u.Organization(), AttemptIds: ids})
	if err != nil {
		return released, err
	}
	for _, x := range arts {
		if err = r.blobs.Release(ctx, u, x.ObjectID, x.AttemptID); err != nil {
			return released, err
		}
		released++
	}
	outs, err := q.OutputObjectsOfAttempts(ctx, pipelinesdb.OutputObjectsOfAttemptsParams{OrgID: u.Organization(), AttemptIds: ids})
	if err != nil {
		return released, err
	}
	for _, x := range outs {
		if err = r.blobs.Release(ctx, u, x.ObjectID, x.AttemptID); err != nil {
			return released, err
		}
		released++
	}
	return released, nil
}
