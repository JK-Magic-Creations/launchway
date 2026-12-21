package pipelines

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// JobPurge is the job that removes a pipeline that is being purged, a page of its attempts at a time: it lets go of the stored logs and
// artifacts of the page, removes the rows of the page, and queues itself again until nothing is left, when it removes the pipeline and
// records the removal. The purge itself only marks the pipeline and queues the first job, so no unit of work grows with the pipeline.
const JobPurge = "pipelines.purge_pipeline"

// purgePage is how many attempts one unit of a purge lets go of and removes (each with at most the limit of artifacts), and how many
// skipped pushes it removes.
const purgePage = 200

// purgeJob is the payload of JobPurge: the pipeline, its name for the entry of the removal, and what the earlier units did. The rows that
// are left are the rest of the work, so a unit that is run again goes on from where the last committed one ended.
type purgeJob struct {
	Pipeline uuid.UUID `json:"pipeline"`
	Name     string    `json:"name"`
	Objects  int       `json:"objects"`
	Pages    int       `json:"pages"`
}

// WithBytes gives the work on pipelines the module's way to the bytes of the steps and its queue of jobs, which a removal for good needs:
// it lets go of the stored objects of the pipeline's logs and artifacts before the rows that name them are removed.
func (r *Records) WithBytes(b byteStore, q jobEnqueuer) *Records {
	r.blobs, r.queue = b, q
	return r
}

func (r *Records) purgeBound() int32 {
	if r.releaseBatch > 0 {
		return clampInt32(int64(r.releaseBatch))
	}
	return purgePage
}

// startPurge is the whole of what a purge does in its own unit: it marks the pipeline as being purged, which takes it out of the trash,
// frees its place and its grants and ends every read of it, and queues the job that removes what it holds. Without a queue of jobs (a
// server that gives none) there are no bytes to let go of and the pipeline is removed at once.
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
	if r.queue == nil {
		return r.finishPurge(ctx, u, purgeJob{Pipeline: id, Name: name})
	}
	_, err := r.queue.EnqueueFor(ctx, u, JobPurge, purgeJob{Pipeline: id, Name: name})
	return err
}

// finishPurge removes the pipeline, which has nothing left, and records the removal.
func (*Records) finishPurge(ctx context.Context, u *work.Unit, job purgeJob) error {
	if _, err := pipelinesdb.New(u.Tx()).PurgePipeline(ctx, pipelinesdb.PurgePipelineParams{OrgID: u.Organization(), ID: job.Pipeline}); err != nil {
		return err
	}
	return u.Record(ctx, entry.Entry{Kind: KindPurged, Target: target(job.Pipeline), Facts: map[string]any{
		"name": job.Name, "objects": int64(job.Objects), "pages": int64(job.Pages)}})
}

// PurgeJob is the job of JobPurge: one bounded page of the removal of a pipeline that is being purged. It works on the Flight with the lowest
// number: it lets go of the logs and artifacts of a page of its attempts, each as the attempt that holds it (an object let go of already
// is no error), removes those attempts, and removes the Flight with the last of them; with no Flight left it removes a page of the
// skipped pushes, and the pipeline with the last of those. It queues itself again unless it removed the pipeline. A pipeline that is gone
// is the work done, so a job that is delivered again does nothing.
func (r *Records) PurgeJob(ctx context.Context, u *work.Unit, raw []byte) error {
	var job purgeJob
	if err := json.Unmarshal(raw, &job); err != nil {
		return fmt.Errorf("the payload of a purge: %w", err)
	}
	q, org, bound := pipelinesdb.New(u.Tx()), u.Organization(), r.purgeBound()
	if _, err := q.LockPipeline(ctx, pipelinesdb.LockPipelineParams{OrgID: org, ID: job.Pipeline, State: "purging"}); tenancy.IsNoRows(err) {
		return nil
	} else if err != nil {
		return err
	}
	done, rows, released, err := r.purgePageOf(ctx, u, q, job.Pipeline, bound)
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
	_, err = r.queue.EnqueueFor(ctx, u, JobPurge, job)
	return err
}

// purgePageOf does one page of the work: whether nothing is left of the pipeline after it, how many rows it removed and how many objects it
// let go of.
func (r *Records) purgePageOf(ctx context.Context, u *work.Unit, q *pipelinesdb.Queries, pipeline uuid.UUID, bound int32) (done bool, rows int64, released int, err error) {
	org := u.Organization()
	flight, err := q.LowestFlightOfPipeline(ctx, pipelinesdb.LowestFlightOfPipelineParams{OrgID: org, PipelineID: pipeline})
	if tenancy.IsNoRows(err) {
		skips, perr := q.PushSkipsPage(ctx, pipelinesdb.PushSkipsPageParams{OrgID: org, PipelineID: pipeline, PageSize: bound})
		if perr != nil || len(skips) == 0 {
			return perr == nil, 0, 0, perr
		}
		n, perr := q.DeletePushSkipsByID(ctx, pipelinesdb.DeletePushSkipsByIDParams{OrgID: org, Ids: skips})
		return len(skips) < int(bound), n, 0, perr
	}
	if err != nil {
		return false, 0, 0, err
	}
	attempts, err := q.AttemptsOfFlightPage(ctx, pipelinesdb.AttemptsOfFlightPageParams{OrgID: org, FlightID: flight, PageSize: bound})
	if err != nil {
		return false, 0, 0, err
	}
	ids, released, err := r.letGoOfPage(ctx, u, q, attempts)
	if err != nil {
		return false, 0, released, err
	}
	rows = int64(len(ids))
	if len(ids) > 0 {
		if _, err = q.DeleteAttemptsByID(ctx, pipelinesdb.DeleteAttemptsByIDParams{OrgID: org, Ids: ids}); err != nil {
			return false, 0, released, err
		}
	}
	if len(ids) < int(bound) {
		if _, err = q.DeleteFlightByID(ctx, pipelinesdb.DeleteFlightByIDParams{OrgID: org, ID: flight}); err == nil {
			rows++
		}
	}
	return false, rows, released, err
}

// letGoOfPage lets go of the stored log of each attempt of a page and of the artifacts they kept, each as the attempt that holds it. It
// answers the ids of the attempts and how many objects it let go of.
func (r *Records) letGoOfPage(ctx context.Context, u *work.Unit, q *pipelinesdb.Queries, attempts []pipelinesdb.AttemptsOfFlightPageRow) (ids []uuid.UUID, released int, err error) {
	ids = make([]uuid.UUID, 0, len(attempts))
	for _, a := range attempts {
		ids = append(ids, a.ID)
		if a.LogObjectID != nil && r.blobs != nil {
			if err = r.blobs.Release(ctx, u, *a.LogObjectID, a.ID); err != nil {
				return ids, released, err
			}
			released++
		}
	}
	if len(ids) == 0 || r.blobs == nil {
		return ids, released, nil
	}
	arts, err := q.ArtifactObjectsOfAttempts(ctx, pipelinesdb.ArtifactObjectsOfAttemptsParams{OrgID: u.Organization(), AttemptIds: ids})
	if err != nil {
		return ids, released, err
	}
	for _, x := range arts {
		if err = r.blobs.Release(ctx, u, x.ObjectID, x.AttemptID); err != nil {
			return ids, released, err
		}
		released++
	}
	return ids, released, nil
}
