package pipelines

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/definition"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// A pipeline whose file says supersede runs the newest push to a branch and no older one. It is off unless the file says so: a run that is
// canceled may have been deploying. Only Flights that pushes started are replaced; one that a person started or repeated is theirs.

// JobReplace is the job that cancels the Flights of older pushes once the definition of a newer one was read and wanted it. It is a job and
// not part of the Station's report, which would otherwise wait for every older Flight.
const JobReplace = "pipelines.flight_replace"

// JobStartWaiting is the job that starts the steps of a Flight that waits for the older ones it replaces. It is not part of JobReplace, which a
// server before this one takes too, and which has nothing to do when the Flight no longer replaces any.
const JobStartWaiting = "pipelines.flight_start_waiting"

// CauseReplaced says that a newer push to the same branch, or a newer change to the same pull request, started a Flight that replaces the older ones.
const CauseReplaced = "replaced"

// replaceBatch is how many older Flights one run of the job cancels; it queues another for the rest.
const replaceBatch = 10

// replacesOlder says whether the Flight replaces the older ones: that of a push to a branch when its definition says so, and that of a pull
// request unless its definition says that it does not.
func replacesOlder(fl pipelinesdb.PipelinesFlight, def *definition.Definition) bool {
	if !fl.TriggerPushOrder.Valid || deref(fl.TriggerRefKind) != RefBranch {
		return false
	}
	if def.Supersede == nil {
		return fl.PullNumber.Valid // the merge of an older change is what nobody will ever have
	}
	return *def.Supersede
}

// queueReplace queues the jobs of a Flight that was planned: the one that cancels older ones, and, when it waits for them, the one that starts it.
func (f *Flights) queueReplace(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, def *definition.Definition, waits bool) error {
	if f.queue == nil || !replacesOlder(fl, def) {
		return nil
	}
	if _, err := f.queue.EnqueueFor(ctx, u, JobReplace, flightJob{Flight: fl.ID}); err != nil || !waits {
		return err
	}
	return f.watch(ctx, u, JobStartWaiting, fl.ID, u.Now().Add(olderRecheck))
}

// Replace is the job of a Flight whose definition replaces older ones. It cancels the Flights of older pushes to the branch; or the Flight
// itself, when a newer push was planned before it. A Flight that was canceled meanwhile replaces nothing.
func (f *Flights) Replace(ctx context.Context, u *work.Unit, raw []byte) error {
	var in flightJob
	if err := json.Unmarshal(raw, &in); err != nil {
		return fmt.Errorf("the payload of a job about a Flight: %w", err)
	}
	db := pipelinesdb.New(u.Tx())
	fl, err := db.GetFlight(ctx, pipelinesdb.GetFlightParams{OrgID: u.Organization(), ID: in.Flight})
	switch {
	case tenancy.IsNoRows(err):
		return nil
	case err != nil:
		return err
	case fl.IsCancelRequested || fl.DefinitionID == nil:
		return nil
	}
	on, err := f.replacesHere(ctx, u, fl)
	if err != nil || !on {
		return err
	}
	newer, err := f.newerReplacing(ctx, u, fl)
	if err != nil {
		return err
	}
	if newer != nil {
		return f.replaceBy(ctx, u, fl.ID, *newer)
	}
	older, err := db.LockOlderPushes(ctx, pipelinesdb.LockOlderPushesParams{OrgID: u.Organization(), PipelineID: fl.PipelineID, Ref: fl.Ref, PullNumber: fl.PullNumber, IsProposed: fl.IsProposed, PushOrder: fl.TriggerPushOrder.Int64, Most: replaceBatch})
	if err != nil {
		return err
	}
	for _, o := range older {
		if err = f.stop(ctx, u, o, Cancel{Cause: CauseReplaced, ReplacedBy: &FlightRef{ID: fl.ID, Number: fl.Number}}); err != nil {
			return err
		}
	}
	if len(older) == replaceBatch {
		_, err = f.queue.EnqueueFor(ctx, u, JobReplace, in)
		return err
	}
	_, err = f.startAfterOlder(ctx, u, fl.ID) // at once when nothing of them ran; otherwise JobStartWaiting does it
	return err
}

// StartWaiting is the job of a Flight that waits for older ones: it starts the steps once those have ended, and looks again later until then.
func (f *Flights) StartWaiting(ctx context.Context, u *work.Unit, raw []byte) error {
	var in flightJob
	if err := json.Unmarshal(raw, &in); err != nil {
		return fmt.Errorf("the payload of a job about a Flight: %w", err)
	}
	waits, err := f.startAfterOlder(ctx, u, in.Flight)
	if err != nil || !waits {
		return err
	}
	return f.watch(ctx, u, JobStartWaiting, in.Flight, u.Now().Add(olderRecheck))
}

// wakeWaiting queues the job again for the Flights of a pipeline that wait for older ones although those have ended: the queue gives a job up that
// failed too often.
func (f *Flights) wakeWaiting(ctx context.Context, u *work.Unit, pipeline uuid.UUID) error {
	rows, err := pipelinesdb.New(u.Tx()).FlightsWaitingForOlder(ctx, pipelinesdb.FlightsWaitingForOlderParams{OrgID: u.Organization(), PipelineID: pipeline, WaitReason: flight.WaitOlderStopping, Most: overdueBatch})
	if err != nil {
		return err
	}
	for _, fl := range rows {
		older, oerr := hasOpenOlder(ctx, u, fl)
		if oerr != nil {
			return oerr
		}
		if older {
			continue
		}
		if err = f.watch(ctx, u, JobStartWaiting, fl.ID, u.Now()); err != nil {
			return err
		}
	}
	return nil
}

// olderRecheck is how often a Flight that waits for the older ones it replaces looks whether they have ended.
const olderRecheck = 10 * time.Second

// waitsForOlder says whether a Flight that is being planned waits with its steps: it replaces the Flights of older pushes to its branch, and one of
// them has not ended. Other branches and other pipelines wait for nothing.
func (f *Flights) waitsForOlder(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, pr pipelinesdb.PipelinesPipeline, def *definition.Definition) (bool, error) {
	if f.queue == nil || !replacesOlder(fl, def) {
		return false, nil
	}
	if on, err := f.replacesOn(ctx, u, fl, pr, def); err != nil || !on {
		return false, err
	}
	return hasOpenOlder(ctx, u, fl)
}

func hasOpenOlder(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight) (bool, error) {
	return pipelinesdb.New(u.Tx()).HasOpenOlderPush(ctx, pipelinesdb.HasOpenOlderPushParams{OrgID: u.Organization(), PipelineID: fl.PipelineID, Ref: fl.Ref, PullNumber: fl.PullNumber, IsProposed: fl.IsProposed, PushOrder: fl.TriggerPushOrder.Int64, Now: u.Now()})
}

// startAfterOlder starts the steps of a Flight that waited for older ones if those have ended, and says whether it still waits for one.
func (f *Flights) startAfterOlder(ctx context.Context, u *work.Unit, id uuid.UUID) (waits bool, err error) {
	fl, open, err := lockOpen(ctx, u, id)
	if err != nil || !open || fl.IsCancelRequested || deref(fl.WaitReason) != flight.WaitOlderStopping {
		return false, err
	}
	if waits, err = hasOpenOlder(ctx, u, fl); err != nil || waits {
		return waits, err
	}
	return false, f.startWaited(ctx, u, fl)
}

// startWaited queues the first steps of a Flight that waits for no older one any more.
func (f *Flights) startWaited(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight) error {
	db := pipelinesdb.New(u.Tx())
	fl, err := db.SetFlightWait(ctx, pipelinesdb.SetFlightWaitParams{OrgID: u.Organization(), ID: fl.ID, WaitReason: flight.WaitNoStation, Was: flight.WaitOlderStopping})
	if err != nil {
		return err
	}
	def, err := definitionOf(ctx, u, *fl.DefinitionID)
	if err != nil {
		return err
	}
	pr, err := db.GetPipelineByID(ctx, pipelinesdb.GetPipelineByIDParams{OrgID: u.Organization(), ID: fl.PipelineID})
	if err != nil {
		return notFound(err)
	}
	return f.advance(ctx, u, fl, pr.PoolID, def)
}

// newerReplacing is the Flight of the newest push after the one of the Flight that takes its place, or nil. The definition of the newer one
// decides, as it does when the pushes start in their order: a push that took supersede out of the file replaces nothing. It looks at the
// newest replaceBatch of them.
func (f *Flights) newerReplacing(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight) (*FlightRef, error) {
	rows, err := pipelinesdb.New(u.Tx()).NewerPushes(ctx, pipelinesdb.NewerPushesParams{OrgID: u.Organization(), PipelineID: fl.PipelineID, Ref: fl.Ref, PullNumber: fl.PullNumber, IsProposed: fl.IsProposed, PushOrder: fl.TriggerPushOrder.Int64, Most: replaceBatch})
	if err != nil {
		return nil, err
	}
	for _, n := range rows {
		on, rerr := f.replacesHere(ctx, u, n)
		if rerr != nil {
			return nil, rerr
		}
		if on {
			return &FlightRef{ID: n.ID, Number: n.Number}, nil
		}
	}
	return nil, nil
}

// replacedByNewer cancels the Flight of a push that is being planned when a newer push to its branch was planned before it and takes its place, and
// says so: no step of it is queued. A definition can be read late, after an outage. A newer one that is planned at the same moment finds this
// Flight open, waits for it and cancels it.
func (f *Flights) replacedByNewer(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight) (bool, error) {
	if !fl.TriggerPushOrder.Valid || deref(fl.TriggerRefKind) != RefBranch {
		return false, nil
	}
	newer, err := f.newerReplacing(ctx, u, fl)
	if err != nil || newer == nil {
		return false, err
	}
	return true, f.stop(ctx, u, fl, Cancel{Cause: CauseReplaced, ReplacedBy: newer})
}

// replaceBy cancels a Flight for a newer one, unless it ended or was canceled meanwhile.
func (f *Flights) replaceBy(ctx context.Context, u *work.Unit, id uuid.UUID, newer FlightRef) error {
	fl, open, err := lockOpen(ctx, u, id)
	if err != nil || !open || fl.IsCancelRequested {
		return err
	}
	return f.stop(ctx, u, fl, Cancel{Cause: CauseReplaced, ReplacedBy: &newer})
}

// replacesHere says whether the definition of the Flight replaces older ones on the branch it runs for: on the default branch only when it
// says so for that too. The default branch is the one Git says now.
func (f *Flights) replacesHere(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight) (bool, error) {
	def, err := definitionOf(ctx, u, *fl.DefinitionID)
	if err != nil || !replacesOlder(fl, def) {
		return false, err
	}
	pr, err := pipelinesdb.New(u.Tx()).GetPipelineByID(ctx, pipelinesdb.GetPipelineByIDParams{OrgID: u.Organization(), ID: fl.PipelineID})
	if err != nil {
		return false, err
	}
	return f.replacesOn(ctx, u, fl, pr, def)
}

// replacesOn is replacesHere for a definition that replaces older Flights, with the pipeline read.
func (f *Flights) replacesOn(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, pr pipelinesdb.PipelinesPipeline, def *definition.Definition) (bool, error) {
	if def.SupersedeDefaultBranch {
		return true, nil
	}
	branch, _, _, err := f.linkAndGrants(ctx, u, pr)
	if branch.name == "" {
		branch.name = pr.DefaultBranch
	}
	return fl.Ref != branch.name, err
}
