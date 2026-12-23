package pipelines

import (
	"context"
	"fmt"
	"math"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/definition"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// A Git server that does not answer says nothing about the definition: it restarts, or the line to it is cut. The definition of the Flight is
// then read again after a pause, and the Flight waits meanwhile. When it fails is decided as it is for a step that is tried again (judge).

// JobReadAgain has the definition of a Flight read again, once the pause after a read the Git server did not answer is over.
const JobReadAgain = "pipelines.flight_read_again"

// CauseGitUnreachable is the cause of a Flight whose definition could not be read because the Git server did not answer, however often it was
// asked for.
const CauseGitUnreachable = "git_unreachable"

// KindReadFailed is the entry of a read of a definition that the Git server did not answer and that is tried again.
const KindReadFailed entry.Kind = "pipelines.definition_read_failed"

// KindReadQueued is the entry of a definition that is given to a Station again after such a read.
const KindReadQueued entry.Kind = "pipelines.definition_read_queued"

// readPolicy is how often the definition is read again: eight times in about 40 minutes, so that a restart of the Git server is over in seconds
// and an outage of half an hour fails no Flight.
func readPolicy() definition.Step {
	return definition.Step{Retry: &definition.Retry{Times: 8, WaitSeconds: 10, Backoff: 2, On: []string{retryInfrastructure}}}
}

// readLater decides what follows a read of the definition that failed with a code: it says whether another one was asked for.
func (f *Flights) readLater(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, code string) (bool, error) {
	if code != CodeUnreachable || f.queue == nil {
		return false, nil
	}
	reads := fl.FailedReads.Int32
	v := judge(fl, readPolicy(), reads+1, code, u.Now(), u.Now())
	if !v.again {
		return false, nil
	}
	if _, err := pipelinesdb.New(u.Tx()).DelayDefinitionRead(ctx, pipelinesdb.DelayDefinitionReadParams{OrgID: u.Organization(), ID: fl.ID, WaitReason: flight.WaitGitServer}); err != nil {
		return false, err
	}
	if err := u.Record(ctx, entry.Entry{Kind: KindReadFailed, Target: flightTarget(fl.ID), Facts: map[string]any{
		"flight": fl.ID, "reads": int64(reads) + 1, "again_in_seconds": int64(math.Ceil(v.pause.Seconds())),
	}}); err != nil {
		return false, err
	}
	return true, f.watch(ctx, u, JobReadAgain, fl.ID, u.Now().Add(v.pause))
}

// ReadAgain is the job that ends the pause: the read is queued for a Station. A Flight that no longer waits for it, because it was canceled or
// because the job ran before, is left as it is.
func (f *Flights) ReadAgain(ctx context.Context, u *work.Unit, raw []byte) error {
	fl, open, err := openFlight(ctx, u, raw)
	if err != nil || !open || fl.IsCancelRequested || deref(fl.WaitReason) != flight.WaitGitServer {
		return err
	}
	db := pipelinesdb.New(u.Tx())
	pr, err := db.GetPipelineByID(ctx, pipelinesdb.GetPipelineByIDParams{OrgID: u.Organization(), ID: fl.PipelineID})
	if err != nil {
		return fmt.Errorf("the pipeline of a Flight: %w", err)
	}
	if pr.PoolID == nil {
		return f.endFlight(ctx, u, fl, flight.Failed, CauseGitUnreachable, []definition.Problem{unreadable(CodeUnreachable)}, "", "")
	}
	item, err := f.queueRead(ctx, u, *pr.PoolID, fl.ID)
	if err != nil {
		return err
	}
	if _, err = db.QueueDefinitionRead(ctx, pipelinesdb.QueueDefinitionReadParams{
		OrgID: u.Organization(), ID: fl.ID, PlanItemID: item, WaitReason: flight.WaitDefinitionPending, Was: flight.WaitGitServer,
	}); err != nil {
		return err
	}
	return u.Record(ctx, entry.Entry{Kind: KindReadQueued, Target: flightTarget(fl.ID), Facts: map[string]any{"flight": fl.ID, "item": item}})
}

// queueRead gives a pool the work of reading the definition of a Flight.
func (f *Flights) queueRead(ctx context.Context, u *work.Unit, pool, id uuid.UUID) (uuid.UUID, error) {
	return f.units.EnqueueIn(ctx, u, stations.Item{Pool: pool, Kind: KindPlanItem, Subject: id, MaxAttempts: planAttempts})
}

// failUnread ends a Flight whose definition no Station could read. A Flight that a push started, for a ref that the pipeline's definition does not
// run on as it was read last, was asked for by nobody: it ends as one the definition did not want, and is not a failure. For a pull request
// there is no such guess: the definition read last may be that of any branch, and a check that does not apply would let the change be merged
// with nothing run and the target's file never read. It fails, and so does its check.
func (f *Flights) failUnread(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, code string) error {
	pr, err := pipelinesdb.New(u.Tx()).GetPipelineByID(ctx, pipelinesdb.GetPipelineByIDParams{OrgID: u.Organization(), ID: fl.PipelineID})
	if err != nil {
		return notFound(err)
	}
	p, err := pullOf(ctx, u, fl)
	if err != nil {
		return err
	}
	if p != nil && code == CodeNoFile {
		return f.withoutFile(ctx, u, fl, pr, *p)
	}
	if _, asked, _ := wants(fl, p, &definition.Definition{}); asked && p == nil {
		last, lerr := pipelinesdb.New(u.Tx()).LastDefinitionOf(ctx, pipelinesdb.LastDefinitionOfParams{OrgID: u.Organization(), PipelineID: fl.PipelineID})
		if lerr != nil && !tenancy.IsNoRows(lerr) {
			return lerr
		}
		if lerr == nil {
			def, derr := definitionOf(ctx, u, *last)
			if derr != nil {
				return derr
			}
			if wanted, _, _ := wants(fl, p, def); !wanted {
				_, err = f.decideTrigger(ctx, u, fl, pr, def, PlanResult{})
				return err
			}
		}
	}
	why, err := f.whyUnreadable(ctx, u, fl.PipelineID, code, isForPull(fl))
	if err != nil {
		return err
	}
	f.logUnreadable(ctx, fl.ID, code)
	cause := CauseDefinitionInvalid
	if code == CodeUnreachable {
		cause = CauseGitUnreachable
	}
	return f.endFlight(ctx, u, fl, flight.Failed, cause, []definition.Problem{why}, "", "")
}
