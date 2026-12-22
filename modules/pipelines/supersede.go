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

// CauseReplaced says that a newer push to the same branch started a Flight, and that the pipeline's file has it replace the older ones.
const CauseReplaced = "replaced"

// replaceBatch is how many older Flights one run of the job cancels; it queues another for the rest.
const replaceBatch = 10

// replacesOlder says whether the Flight is one of a push to a branch whose definition replaces the older ones.
func replacesOlder(fl pipelinesdb.PipelinesFlight, def *definition.Definition) bool {
	return def.Supersede != nil && *def.Supersede && fl.TriggerPushOrder.Valid && deref(fl.TriggerRefKind) == RefBranch
}

// queueReplace queues the job for a Flight that was planned.
func (f *Flights) queueReplace(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, def *definition.Definition) error {
	if f.queue == nil || !replacesOlder(fl, def) {
		return nil
	}
	_, err := f.queue.EnqueueFor(ctx, u, JobReplace, flightJob{Flight: fl.ID})
	return err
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
	older, err := db.LockOlderPushes(ctx, pipelinesdb.LockOlderPushesParams{OrgID: u.Organization(), PipelineID: fl.PipelineID, Ref: fl.Ref, PushOrder: fl.TriggerPushOrder.Int64, Most: replaceBatch})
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
	return f.startAfterOlder(ctx, u, fl.ID)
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
	return pipelinesdb.New(u.Tx()).HasOpenOlderPush(ctx, pipelinesdb.HasOpenOlderPushParams{OrgID: u.Organization(), PipelineID: fl.PipelineID, Ref: fl.Ref, PushOrder: fl.TriggerPushOrder.Int64})
}

// startAfterOlder starts the steps of a Flight that waited for older ones once those have ended, and looks again later while one has not.
func (f *Flights) startAfterOlder(ctx context.Context, u *work.Unit, id uuid.UUID) error {
	fl, open, err := lockOpen(ctx, u, id)
	if err != nil || !open || fl.IsCancelRequested || deref(fl.WaitReason) != flight.WaitOlderStopping {
		return err
	}
	if older, oerr := hasOpenOlder(ctx, u, fl); oerr != nil {
		return oerr
	} else if older {
		return f.watch(ctx, u, JobReplace, fl.ID, u.Now().Add(olderRecheck))
	}
	db := pipelinesdb.New(u.Tx())
	if fl, err = db.SetFlightWait(ctx, pipelinesdb.SetFlightWaitParams{OrgID: u.Organization(), ID: fl.ID, WaitReason: flight.WaitNoStation, Was: flight.WaitOlderStopping}); err != nil {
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
	return f.advance(ctx, u, fl, pr.PoolID, def, "")
}

// newerReplacing is the Flight of the newest push after the one of the Flight that takes its place, or nil. The definition of the newer one
// decides, as it does when the pushes start in their order: a push that took supersede out of the file replaces nothing. It looks at the
// newest replaceBatch of them.
func (f *Flights) newerReplacing(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight) (*FlightRef, error) {
	rows, err := pipelinesdb.New(u.Tx()).NewerPushes(ctx, pipelinesdb.NewerPushesParams{OrgID: u.Organization(), PipelineID: fl.PipelineID, Ref: fl.Ref, PushOrder: fl.TriggerPushOrder.Int64, Most: replaceBatch})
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
	if branch == "" {
		branch = pr.DefaultBranch
	}
	return fl.Ref != branch, err
}
