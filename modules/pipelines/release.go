package pipelines

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// JobReleaseBytes is the job that lets go of a batch of stored objects (logs and artifacts) of a pipeline that was removed for good: the
// removal records how many it left to jobs, and each job carries its own batch, because the rows that named the objects go with the pipeline.
const JobReleaseBytes = "pipelines.release_bytes"

// releaseBatch is how many stored objects one step of a removal lets go of: the first batch in the removal's own transaction, each later one
// in a job of its own.
const releaseBatch = 500

// heldObject is a stored object an attempt held, and the attempt (the record the blob part knows it by).
type heldObject struct {
	Object uuid.UUID `json:"object"`
	Holder uuid.UUID `json:"holder"`
}

// releaseJob is the payload of JobReleaseBytes.
type releaseJob struct {
	Objects []heldObject `json:"objects"`
}

// WithBytes gives the work on pipelines the module's way to the bytes of the steps and its queue of jobs, which a removal for good needs:
// it lets go of the stored objects of the pipeline's logs and artifacts before the rows that name them are removed.
func (r *Records) WithBytes(b byteStore, q jobEnqueuer) *Records {
	r.blobs, r.queue = b, q
	return r
}

// releaseBytesOf lets go of every stored object the pipeline's attempts hold, so the blob part collects them and they stop counting against
// the Organization: the first batch here, in the transaction of the removal, every later batch in a job of its own that the removal queues.
// It answers how many objects there were and how many jobs it queued. Without a store of bytes there is nothing held.
func (r *Records) releaseBytesOf(ctx context.Context, u *work.Unit, pipeline uuid.UUID) (objects, queued int, err error) {
	if r.blobs == nil {
		return 0, 0, nil
	}
	bound := r.releaseBatch
	if bound <= 0 {
		bound = releaseBatch
	}
	q, after := pipelinesdb.New(u.Tx()), uuid.Nil
	for {
		rows, qerr := q.ObjectsOfPipeline(ctx, pipelinesdb.ObjectsOfPipelineParams{OrgID: u.Organization(), PipelineID: pipeline, After: after, PageSize: clampInt32(int64(bound))})
		if qerr != nil {
			return objects, queued, qerr
		}
		held := make([]heldObject, 0, len(rows))
		for _, row := range rows {
			held = append(held, heldObject{Object: row.ObjectID, Holder: row.HolderID})
		}
		if len(held) == 0 {
			return objects, queued, nil
		}
		after = held[len(held)-1].Object
		if objects == 0 {
			err = r.letGo(ctx, u, held)
		} else {
			queued++
			_, err = r.queue.EnqueueFor(ctx, u, JobReleaseBytes, releaseJob{Objects: held})
		}
		objects += len(held)
		if err != nil {
			return objects, queued, err
		}
	}
}

// letGo lets go of a batch of stored objects, each as the attempt that held it. One that is let go of already is not an error.
func (r *Records) letGo(ctx context.Context, u *work.Unit, held []heldObject) error {
	for _, h := range held {
		if err := r.blobs.Release(ctx, u, h.Object, h.Holder); err != nil {
			return err
		}
	}
	return nil
}

// ReleaseBytes is the job of JobReleaseBytes: it lets go of the batch of stored objects it carries.
func (r *Records) ReleaseBytes(ctx context.Context, u *work.Unit, raw []byte) error {
	var in releaseJob
	if err := json.Unmarshal(raw, &in); err != nil {
		return fmt.Errorf("the payload of a release of bytes: %w", err)
	}
	if r.blobs == nil {
		return nil
	}
	return r.letGo(ctx, u, in.Objects)
}
