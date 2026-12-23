package pipelines

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/definition"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// A pull request starts a Flight of each pipeline whose definition, as the target branch has it, asks for pull requests. The steps run on the
// change merged with its target and not on the change alone: that is what the target will hold. The Git module makes the merge and says so in a
// signal; one that has conflicts makes none, so there is no Flight, and the pull request itself says why.
//
// From there a pull request is a push of its own: the ref the merge is kept under is its branch, and its revisions order its Flights as pushes
// do, so a newer one replaces the older ones, unless the definition says supersede: false. Two things are different. The
// definition is the target's, so a change cannot decide how it is tested. And no step is given a secret.
//
// A change that touches the definition has its own run as well, in a Flight of its own that is marked proposed (withProposed). It shows what the
// file would do and decides nothing: the two are two lanes, in which neither replaces the other, and only the first one's check counts.
//
// What a Flight came to is told to the Git module (reportPull), which keeps it as a check of the pull request.

// JobPull is the job of a pull request that was merged with its target to be tested: the module subscribes it to SignalPullMerged.
const JobPull = "pipelines.on-pull-request"

// SignalPullMerged is the signal of the Git module, and pullMerged its payload (the Git module's PullTestedSignal, read by name).
const SignalPullMerged = "git.pull_request_test_merge"

type pullMerged struct {
	Repository   uuid.UUID `json:"repository"`
	Number       int64     `json:"number"`
	Order        int64     `json:"order"`
	Ref          string    `json:"ref"`
	Head         string    `json:"head"`
	Base         string    `json:"base"`
	Into         string    `json:"into"`
	Commit       string    `json:"commit"`
	Changed      []string  `json:"changed"`
	ChangedKnown bool      `json:"changed_known"`
	RecordedAt   time.Time `json:"recorded_at"`
	PusherKind   string    `json:"pusher_kind"`
	Pusher       uuid.UUID `json:"pusher"`
	Holds        []string  `json:"holds"`
	// HoldsUnknown says the pusher's rights could not be read.
	HoldsUnknown bool `json:"holds_unknown"`
}

// RefPull is the kind of ref of a Flight for a pull request. A Station never reports it: the server knows it from the start.
const RefPull = "pull_request"

// PullTrigger is the pull request a Flight is for: its number in the Repository, its commit (Head), the commit of the target branch Into it was
// merged with (Base).
type PullTrigger struct {
	Repository uuid.UUID `json:"repository"`
	Number     int64     `json:"number"`
	Head       string    `json:"head"`
	Base       string    `json:"base"`
	Into       string    `json:"into"`
	// Order is which merge to test of the pull request this is: a later one is higher.
	Order int64 `json:"order"`
	// Proposed says that the definition is read at Head, as the pull request has it, and not at Base.
	Proposed bool `json:"proposed,omitempty"`
}

// pullStartVersion is the version of the payload of JobPushStart for a pull request. A server that does not know pull requests refuses it, and
// the job waits for one that does.
const pullStartVersion = 2

// PullsReady is the last removing migration of running pull requests. Until it is recorded a server of the older build may answer the Stations,
// and that one has the definition read at the change and not at its target: the change would decide how it is tested, and this build would
// report that as the check that counts.
const PullsReady = "contract_validate_pull_secrets"

// pullHeldFor is how long a pull request waits before it is looked at again while an older build may still run.
const pullHeldFor = 5 * time.Minute

// holdPull puts a pull request off until the servers of the older build are gone, however long that takes: the job is queued again, so none is
// lost to a number of tries, and the test starts when the upgrade is finished.
func (f *Flights) holdPull(ctx context.Context, u *work.Unit, body module.SignalBody) error {
	_, err := f.queue.EnqueueFor(ctx, u, JobPull, body, jobs.Delay(pullHeldFor), jobs.DedupKey(JobPull+":"+body.ID.String()))
	return err
}

// OnPull is the job of a pull request that was merged with its target: it queues the start of a Flight for every live pipeline linked to the
// repository, as OnPush does. While servers of the older build may run it starts none and waits (PullsReady).
func (f *Flights) OnPull(ctx context.Context, u *work.Unit, raw []byte) error {
	var body module.SignalBody
	if err := json.Unmarshal(raw, &body); err != nil {
		return fmt.Errorf("the payload of a pull request: %w", err)
	}
	if body.Version != 1 || body.Signal != SignalPullMerged {
		return fmt.Errorf("the payload of a pull request is version %d of %q, not one this module reads", body.Version, body.Signal)
	}
	var ev pullMerged
	if err := json.Unmarshal(body.Payload, &ev); err != nil {
		return fmt.Errorf("the pull request: %w", err)
	}
	if ev.Repository == uuid.Nil || ev.Number < 1 || ev.Into == "" || !fullCommit(ev.Commit) || !fullCommit(ev.Head) || !fullCommit(ev.Base) {
		return fmt.Errorf("the pull request %d names no merge to test", ev.Number)
	}
	if f.queue == nil {
		return ErrNoQueue
	}
	gone, err := f.stopped(ctx, u, PullsReady)
	if err != nil {
		return err
	}
	if !gone {
		return f.holdPull(ctx, u, body)
	}
	return f.startEach(ctx, u, ev.Repository, pushStart{Version: pullStartVersion, Event: body.ID, Name: ev.Ref, Kind: RefBranch, Commit: ev.Commit, Changed: ev.Changed, ChangedKnown: ev.ChangedKnown,
		PusherKind: ev.PusherKind, Pusher: ev.Pusher, MayRun: slices.Contains(ev.Holds, PermissionRun), RightsUnknown: ev.HoldsUnknown,
		Push: body.ID, Order: ev.Order, PushedAt: ev.RecordedAt, Pull: &PullTrigger{Repository: ev.Repository, Number: ev.Number, Head: ev.Head, Base: ev.Base, Into: ev.Into, Order: ev.Order}})
}

// The lanes of the Flights that wait for their definition, in each of which a newer one replaces the older. A push has the kind of its ref.
const (
	lanePull     = "pull_request"
	laneProposed = "proposed"
)

// lane is the lane of the Flight a push or a pull request starts.
func (in pushStart) lane() string {
	switch {
	case in.Pull == nil:
		return in.Kind
	case in.Pull.Proposed:
		return laneProposed
	}
	return lanePull
}

// withProposed is the start of a pipeline for an event, and for a pull request that changes the pipeline's definition, or may, the one that runs
// it as the change has it. That one is an event of its own, made from the first, so it is started once however often the signal comes.
func withProposed(start pushStart, path string) []pushStart {
	if start.Pull == nil || start.ChangedKnown && !slices.Contains(start.Changed, path) {
		return []pushStart{start}
	}
	own, pull := start, *start.Pull
	pull.Proposed = true
	own.Pull, own.Event = &pull, uuid.NewSHA1(start.Event, []byte("proposed"))
	return []pushStart{start, own}
}

// keepPull keeps the pull request of a Flight that was just inserted, of a start or of a repeat.
func keepPull(ctx context.Context, u *work.Unit, id uuid.UUID, p PullTrigger) error {
	own, err := uuid.NewV7()
	if err != nil {
		return err
	}
	kept, err := pipelinesdb.New(u.Tx()).InsertFlightPull(ctx, pipelinesdb.InsertFlightPullParams{OrgID: u.Organization(), ID: own, FlightID: id, RepositoryID: p.Repository, Number: p.Number,
		Head: p.Head, Base: p.Base, Target: p.Into, TestOrder: p.Order, IsProposed: p.Proposed})
	if err == nil && kept != 1 {
		err = fmt.Errorf("the pull request of the Flight %s was not kept", id)
	}
	return err
}

// forPull makes the Flight that was just inserted one for the pull request, before anything reads it.
func forPull(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, p *PullTrigger) (pipelinesdb.PipelinesFlight, error) {
	if p == nil {
		return fl, nil
	}
	if err := keepPull(ctx, u, fl.ID, *p); err != nil {
		return fl, err
	}
	return pipelinesdb.New(u.Tx()).SetFlightForPull(ctx, pipelinesdb.SetFlightForPullParams{OrgID: u.Organization(), ID: fl.ID, Event: EventPullRequest, SecretsWithheld: WithheldPull})
}

// repeatsPull gives a Flight that repeats another the pull request of that one, if it has one.
func repeatsPull(ctx context.Context, u *work.Unit, id uuid.UUID, first pipelinesdb.PipelinesFlight) error {
	p, err := pullOf(ctx, u, first)
	if err != nil || p == nil {
		return err
	}
	return keepPull(ctx, u, id, *p)
}

// isForPull says whether a Flight is for a pull request. Which one it is, is read with pullOf.
func isForPull(fl pipelinesdb.PipelinesFlight) bool { return deref(fl.Event) == EventPullRequest }

// pullOf is the pull request a Flight is for, nil when it is for none.
func pullOf(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight) (*PullTrigger, error) {
	all, err := pullsOf(ctx, u, fl)
	return all[fl.ID], err
}

// pullsOf are the pull requests of those of the Flights that are for one, by the id of the Flight. It asks for nothing when none is.
func pullsOf(ctx context.Context, u *work.Unit, of ...pipelinesdb.PipelinesFlight) (map[uuid.UUID]*PullTrigger, error) {
	var ids []uuid.UUID
	for _, fl := range of {
		if isForPull(fl) {
			ids = append(ids, fl.ID)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := pipelinesdb.New(u.Tx()).PullsOfFlights(ctx, pipelinesdb.PullsOfFlightsParams{OrgID: u.Organization(), FlightIds: ids})
	if err != nil {
		return nil, err
	}
	if len(rows) != len(ids) {
		return nil, fmt.Errorf("%d Flights are for a pull request and %d of them say which", len(ids), len(rows))
	}
	out := make(map[uuid.UUID]*PullTrigger, len(rows))
	for _, r := range rows {
		out[r.FlightID] = &PullTrigger{Repository: r.RepositoryID, Number: r.Number, Head: r.Head, Base: r.Base, Into: r.Target, Order: r.TestOrder, Proposed: r.IsProposed}
	}
	return out, nil
}

// flightOf is a Flight as the module gives it, with the pull request it is for.
func flightOf(ctx context.Context, u *work.Unit, r pipelinesdb.PipelinesFlight) (Flight, error) {
	p, err := pullOf(ctx, u, r)
	if err != nil {
		return Flight{}, err
	}
	return fromFlightRow(r, p), nil
}

// definitionOf says in words whose definition runs.
func (p PullTrigger) definitionOf() string {
	if p.Proposed {
		return "of the pull request"
	}
	return "of the branch " + p.Into
}

// decidePull says whether the on.pull_request of a definition wants a pull request, and why in words: into names the target branches, none for
// any, and paths and paths_ignore narrow it as they do a push, by what the pull request changes.
func decidePull(t *definition.PullRequestTrigger, p PullTrigger, changed []string, known bool) (bool, string) {
	if t == nil {
		return false, fmt.Sprintf("the definition %s has no on.pull_request", p.definitionOf())
	}
	if len(t.Into) > 0 && !anyMatch(t.Into, p.Into) {
		return false, fmt.Sprintf("the target branch %s matches none of on.pull_request.into", p.Into)
	}
	return decidePaths("the pull request "+strconv.FormatInt(p.Number, 10), "on.pull_request", t.Paths, t.PathsIgnore, changed, known)
}
