package pipelines

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/pattern"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/definition"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// JobPush is the job of a push: the module subscribes it to the Git module's signal of a moved ref (SignalRefUpdated).
const JobPush = "pipelines.on-push"

// SignalRefUpdated is the signal of the Git module the module subscribes to, and refUpdated its payload (the Git module's
// RefUpdatedSignal, read by name so the two modules do not import each other).
const SignalRefUpdated = "git.ref_updated"

type refUpdated struct {
	Repository   uuid.UUID `json:"repository"`
	Ref          string    `json:"ref"`
	Old          string    `json:"old"`
	New          string    `json:"new"`
	Changed      []string  `json:"changed"`
	ChangedKnown bool      `json:"changed_known"`
	Order        int64     `json:"order"`
	RecordedAt   time.Time `json:"recorded_at"`
	Push         uuid.UUID `json:"push"`
	PusherKind   string    `json:"pusher_kind"`
	Pusher       uuid.UUID `json:"pusher"`
	Holds        []string  `json:"holds"`
	// HoldsUnknown says the pusher's rights could not be read when the push was recorded.
	HoldsUnknown bool `json:"holds_unknown"`
}

// PushTrigger is what a push told the Flight it started: the id of the push's event, the commit the ref moved to, whether the ref is a
// branch or a tag, and the paths the push changed when they are known.
type PushTrigger struct {
	Event   uuid.UUID
	Commit  string
	RefKind string
	// Changed holds the paths of the push when ChangedKnown is set; when it is not, the server could not list them.
	Changed      []string
	ChangedKnown bool
	// Push is the id of the push, and Order the number it was given in its Organization, in the unit that recorded it: a push that follows
	// another has a larger one, which orders it against another push to the same ref.
	Push  uuid.UUID
	Order int64
	// At is when the push was recorded, by the clock of the database; zero when it is not known.
	At time.Time
	// Pull is the pull request the Flight is for, nil for a push. Commit is then the change merged with its target.
	Pull *PullTrigger
}

// column is the value of the changed-paths column: no value when the paths are unknown.
func (t *PushTrigger) column() []string {
	if !t.ChangedKnown {
		return nil
	}
	if t.Changed == nil {
		return []string{}
	}
	return t.Changed
}

// The events that start a Flight, as a step is told of them: EventPush for a Flight a push started, EventPullRequest for one a pull request
// started, EventManual for one a person, a service, an agent or the system asked for.
const (
	EventPush        = "push"
	EventPullRequest = "pull_request"
	EventManual      = "manual"
)

// eventOf is what started a Flight, or the first one when it is a repeat: a repeat decides its conditions as the first did.
func eventOf(fl pipelinesdb.PipelinesFlight) string {
	if fl.Event != nil {
		return *fl.Event // of the Flight this one repeats, or of one for a pull request
	}
	if fl.TriggerEvent != nil {
		return EventPush
	}
	return EventManual
}

// refKindOf is what a Flight's ref is, when it is known: a push says at the start whether it moved a branch or a tag, a full commit id
// is a commit, and any other ref is what the Station reported when it read the definition (empty before that).
func refKindOf(fl pipelinesdb.PipelinesFlight) string {
	switch {
	case isForPull(fl):
		return RefPull
	case fl.TriggerRefKind != nil:
		return *fl.TriggerRefKind
	case fullCommit(fl.Ref):
		return RefCommit
	}
	return deref(fl.RefKind)
}

// fullRefOf is the full name of the ref a Flight runs for: refs/heads/main for the branch main, refs/tags/main for a tag named main,
// the commit id for a commit, refs/launchway/pull/12/merge for the pull request 12, and empty while it is not known what the ref is. A branch and a tag that share a name are two refs.
func fullRefOf(fl pipelinesdb.PipelinesFlight) string {
	switch refKindOf(fl) {
	case RefBranch:
		return "refs/heads/" + fl.Ref
	case RefTag:
		return "refs/tags/" + fl.Ref
	case RefCommit, RefPull:
		return fl.Ref
	}
	return ""
}

// The reasons a step is given no secrets, which the step work says (secrets_withheld).
const (
	// WithheldUnlinked: the pipeline is linked to no repository of the server, so there is no default branch of the repository's to name.
	WithheldUnlinked = "unlinked"
	// WithheldRef: the ref of the Flight is not one the secrets may be used on.
	WithheldRef = "ref_not_allowed"
	// WithheldLateRef: the ref of the Flight, or where the pipeline reads from, was allowed after what the Flight runs was asked for.
	WithheldLateRef = "allowed_after_start"
	// WithheldPull: the Flight is for a pull request, whose commands nobody has agreed to yet.
	WithheldPull = "pull_request"
)

// secretRefPatterns are the patterns on full ref names that a pipeline's secrets may be used on: the default branch of the repository the
// pipeline is linked to, as Git says it (never what the pipeline row holds, which a member who makes a pipeline writes), and the refs an
// administrator named in the pipeline's secret_refs. Protected refs of the repository will join them when the Git module has rules that
// protect refs.
func secretRefPatterns(pr pipelinesdb.PipelinesPipeline, gitDefault string) []string {
	if gitDefault == "" {
		return slices.Clone(pr.SecretRefs)
	}
	return append([]string{"refs/heads/" + gitDefault}, pr.SecretRefs...)
}

// mayUseSecretsOn says whether a pipeline linked to a repository with that default branch may use its secrets on a full ref. It is the one
// rule of it, for the steps that are given secrets and for whoever asks beforehand (SecretsReach).
func mayUseSecretsOn(pr pipelinesdb.PipelinesPipeline, gitDefault, full string) bool {
	return inScope(secretRefPatterns(pr, gitDefault), full)
}

// secretsWithheldFor says why a Flight may not be given its pipeline's secrets, or nothing when it may: the pipeline is linked to a
// repository the Git module knows, the Flight's full ref is known, is not a commit, and matches a pattern. The patterns are matched on the
// whole name, so a tag named main never matches the rule for the branch main. What was allowed must have been so before what the Flight runs was
// asked for, as a grant must (askedAt).
func secretsWithheldFor(pr pipelinesdb.PipelinesPipeline, fl pipelinesdb.PipelinesFlight, branch defaultBranch) string {
	full := fullRefOf(fl)
	switch {
	case fl.SecretsWithheld != nil:
		return *fl.SecretsWithheld // decided when the Flight was started: it is for a pull request, or repeats another
	case isForPull(fl):
		return WithheldPull
	case pr.RepositoryID == nil || branch.name == "":
		return WithheldUnlinked
	case full == "" || refKindOf(fl) == RefCommit || !mayUseSecretsOn(pr, branch.name, full):
		return WithheldRef
	case !allowedBefore(pr, branch, full, askedAt(fl)):
		return WithheldLateRef
	}
	return ""
}

// defaultBranch is the default branch of the repository a pipeline is linked to, as the Git module says it: its name, empty when the pipeline is
// linked to none, and when it was last made the default one, the zero time when it always was.
type defaultBranch struct {
	name  string
	setAt time.Time
}

// allowedBefore says whether a full ref was allowed for the secrets of a pipeline before a time: the pipeline read from where it reads now, and
// one of the patterns that match the ref was there. A pattern whose time is not kept was there from the start. A time that cannot be read is
// no yes.
func allowedBefore(pr pipelinesdb.PipelinesPipeline, branch defaultBranch, full string, at time.Time) bool {
	if pr.SourceSetAt != nil && !pr.SourceSetAt.Before(at) {
		return false
	}
	if full == "refs/heads/"+branch.name && branch.setAt.Before(at) {
		return true
	}
	since := map[string]time.Time{}
	if len(pr.SecretRefsSince) > 0 && json.Unmarshal(pr.SecretRefsSince, &since) != nil {
		return false
	}
	return slices.ContainsFunc(pr.SecretRefs, func(p string) bool { return since[p].Before(at) && inScope([]string{p}, full) })
}

// The decisions a trigger records.
const (
	DecisionStarted = "started"
	DecisionSkipped = "skipped"
	// CauseNotTriggered is the cause of a Flight a push started and the definition's on.push did not want.
	CauseNotTriggered = "not_triggered"
	// CauseSuperseded is the cause of a Flight a push started and a newer push to the same ref replaced while it waited for its definition.
	CauseSuperseded = "superseded"
)

// KindTriggerDecided is the entry of a push's decision for one pipeline: started, or skipped with the reason.
const KindTriggerDecided entry.Kind = "pipelines.trigger_decided"

func triggerKinds() []entry.Spec {
	return []entry.Spec{{
		Kind: KindUnlinked, Explain: "A pipeline was unlinked from the hosted repository it was linked to, and why.",
		Fields: []entry.Field{{Name: "pipeline", Type: entry.FieldUUID}, {Name: "repository", Type: entry.FieldUUID}, {Name: "reason", Type: entry.FieldString, Max: 200}},
	}, {
		Kind: KindTriggerDecided, Explain: "A push was weighed for a pipeline: it started a Flight, or it did not, with the reason in words.",
		Fields: []entry.Field{
			{Name: "pipeline", Type: entry.FieldUUID}, {Name: "flight", Type: entry.FieldUUID}, {Name: "ref", Type: entry.FieldString, Max: refBound},
			{Name: "decision", Type: entry.FieldString, Max: 16}, {Name: "reason", Type: entry.FieldString, Max: 200},
		},
	}}
}

// JobUnlink is the job of a repository removed for good: the module subscribes it to the Git module's signal (SignalRemoved).
const JobUnlink = "pipelines.unlink-repository"

// SignalRemoved is the signal of the Git module for a repository removed for good, and removed its payload.
const SignalRemoved = "git.repository_removed"

type removed struct {
	Repository uuid.UUID `json:"repository"`
}

// KindUnlinked is the entry of a pipeline whose link to a hosted repository was taken off, and why.
const KindUnlinked entry.Kind = "pipelines.pipeline_unlinked"

// Unlink is the job of a repository removed for good: every pipeline linked to it is unlinked and loses the credential it named, since
// another repository may take the address, and each says why in the ledger. A
// pipeline linked to nothing starts no Flight for a push, and shows no link.
func Unlink(ctx context.Context, u *work.Unit, raw []byte) error {
	var body module.SignalBody
	if err := json.Unmarshal(raw, &body); err != nil {
		return fmt.Errorf("the payload of a removed repository: %w", err)
	}
	var gone removed
	if body.Version != 1 || body.Signal != SignalRemoved || json.Unmarshal(body.Payload, &gone) != nil || gone.Repository == uuid.Nil {
		return fmt.Errorf("the payload of a removed repository is not one this module reads")
	}
	q := pipelinesdb.New(u.Tx())
	cleared, err := q.ClearAccessOfRepository(ctx, pipelinesdb.ClearAccessOfRepositoryParams{OrgID: u.Organization(), RepositoryID: &gone.Repository})
	if err != nil {
		return err
	}
	for _, id := range cleared {
		if err = u.Record(ctx, entry.Entry{Kind: KindChanged, Target: target(id), Facts: map[string]any{"field": "credential", "cleared_by": "repository"}}); err != nil {
			return err
		}
	}
	ids, err := q.UnlinkRepository(ctx, pipelinesdb.UnlinkRepositoryParams{OrgID: u.Organization(), RepositoryID: &gone.Repository})
	if err != nil {
		return err
	}
	if err = removeGrantsOf(ctx, u, GrantToRepository, gone.Repository); err != nil {
		return err
	}
	for _, id := range ids {
		if err = u.Record(ctx, entry.Entry{Kind: KindUnlinked, Target: entry.Ref{Kind: TargetPipeline, ID: id}, Facts: map[string]any{
			"pipeline": id, "repository": gone.Repository, "reason": "the repository was removed for good",
		}}); err != nil {
			return err
		}
	}
	return nil
}

// maxLinked is the most pipelines of one repository a push is weighed for: the most an Organization may hold.
const maxLinked = 10001

// JobPushStart is the job that starts the Flight of one pipeline for one push; the job of the push queues one for each pipeline linked to
// the repository, so each pipeline is started in a unit of its own, retried alone, and none stalls another.
const JobPushStart = "pipelines.start-push"

// pushStart is the payload of the job that starts one pipeline's Flight for a push.
type pushStart struct {
	Version      int       `json:"v"`
	Pipeline     uuid.UUID `json:"pipeline"`
	Event        uuid.UUID `json:"event"`
	Name         string    `json:"name"`
	Kind         string    `json:"kind"`
	Commit       string    `json:"commit"`
	Changed      []string  `json:"changed"`
	ChangedKnown bool      `json:"changed_known"`
	PusherKind   string    `json:"pusher_kind"`
	Pusher       uuid.UUID `json:"pusher"`
	// MayRun says the pusher held pipelines.run in the Organization when the push was recorded.
	MayRun bool `json:"may_run"`
	// RightsUnknown says they could not be read (the authorizer failed), so MayRun is false for that reason.
	RightsUnknown bool `json:"rights_unknown"`
	// Push and Order order the push against another to the same ref; Until is when a start that finds a limit held is given up.
	Push  uuid.UUID `json:"push"`
	Order int64     `json:"order"`
	Until time.Time `json:"until"`
	// Held is how many times the start found a limit held and was queued again.
	Held int `json:"held,omitempty"`
	// PushedAt is when the push was recorded, by the clock of the database; zero in a job queued by a server that did not say it.
	PushedAt time.Time `json:"pushed_at"`
	// Pull is set, and Version is pullStartVersion, when a pull request and not a push is to start the Flight.
	Pull *PullTrigger `json:"pull,omitempty"`
}

// jobEnqueuer is the module's way to queue its own jobs (module.Jobs).
type jobEnqueuer interface {
	EnqueueFor(ctx context.Context, u *work.Unit, kind string, payload any, opts ...jobs.Option) (jobs.JobID, error)
}

// WithJobs gives the work on Flights the module's way to queue its own jobs, which the job of a push needs.
func (f *Flights) WithJobs(q jobEnqueuer) *Flights {
	f.queue = q
	return f
}

// OnPush is the job of a ref a push moved. For every live pipeline linked to the repository it queues the job that starts that pipeline's
// Flight (StartPush), once for each pipeline however often the signal is delivered. A ref that is neither a branch nor a tag, and one the
// push deleted, start nothing.
func (f *Flights) OnPush(ctx context.Context, u *work.Unit, raw []byte) error {
	var body module.SignalBody
	if err := json.Unmarshal(raw, &body); err != nil {
		return fmt.Errorf("the payload of a push: %w", err)
	}
	if body.Version != 1 || body.Signal != SignalRefUpdated {
		return fmt.Errorf("the payload of a push is version %d of %q, not one this module reads", body.Version, body.Signal)
	}
	var ev refUpdated
	if err := json.Unmarshal(body.Payload, &ev); err != nil {
		return fmt.Errorf("the push: %w", err)
	}
	kind, name, ok := refOf(ev.Ref)
	if !ok || zeroID(ev.New) || ev.Repository == uuid.Nil {
		return nil
	}
	if f.queue == nil {
		return ErrNoQueue
	}
	start := pushStart{Version: 1, Event: body.ID, Name: name, Kind: kind, Commit: ev.New, Changed: ev.Changed, ChangedKnown: ev.ChangedKnown,
		PusherKind: ev.PusherKind, Pusher: ev.Pusher, MayRun: slices.Contains(ev.Holds, PermissionRun), RightsUnknown: ev.HoldsUnknown,
		Push: ev.Push, Order: ev.Order, PushedAt: ev.RecordedAt}
	return f.startEach(ctx, u, ev.Repository, start)
}

// startEach queues the start of a Flight of every live pipeline linked to the repository, once for each however often the event is delivered.
func (f *Flights) startEach(ctx context.Context, u *work.Unit, repository uuid.UUID, start pushStart) error {
	rows, err := pipelinesdb.New(u.Tx()).LivePipelinesOfRepository(ctx, pipelinesdb.LivePipelinesOfRepositoryParams{
		OrgID: u.Organization(), RepositoryID: &repository, Most: maxLinked,
	})
	if err != nil {
		return err
	}
	hours, err := f.records.settings.Int(ctx, u, SettingPushRetryHours)
	if err != nil {
		return err
	}
	start.Until = u.Now().Add(time.Duration(hours) * time.Hour)
	for _, row := range rows {
		start.Pipeline = row.ID
		for _, s := range withProposed(start, row.DefinitionPath) {
			if err = f.queueStart(ctx, u, s); err != nil {
				return err
			}
		}
	}
	return nil
}

// pushStartAttempts is how many times the job that starts a pipeline's Flight for a push is tried when it fails. A start that finds a limit
// held is no failure and uses none of them: it is queued again (queueHeld) for as long as the setting push_retry_hours says.
const pushStartAttempts = 20

// A start held at a limit is looked at again after a wait that grows with the times it was held.
const (
	pushHeldBackoff    = 15 * time.Second
	pushHeldBackoffMax = 5 * time.Minute
)

// queueStart queues the start of one pipeline's Flight, one waiting job for each event and pipeline.
func (f *Flights) queueStart(ctx context.Context, u *work.Unit, s pushStart, opts ...jobs.Option) error {
	opts = append(opts, jobs.DedupKey(s.Event.String()+":"+s.Pipeline.String()), jobs.MaxAttempts(pushStartAttempts))
	_, err := f.queue.EnqueueFor(ctx, u, JobPushStart, s, opts...)
	return err
}

// takeItsPlace ends the Flights of the ref that still wait for their definition, which this start replaces, unless it is to be made later
// or not at all: a reason says why it is not made, and held that a limit is held and it was queued again. A start that is held ends no
// Flight. It ends the pipeline's overdue Flights first, as a start does, and takes no Flight number.
func (f *Flights) takeItsPlace(ctx context.Context, u *work.Unit, row pipelinesdb.PipelinesPipeline, in pushStart) (reason string, held bool, err error) {
	if err = f.endOverdue(ctx, u, row.ID); err != nil {
		return "", false, err
	}
	older, reason, err := overtaken(ctx, u, row.ID, in)
	if err != nil || reason != "" {
		return reason, false, err
	}
	// The Flights that wait for their definition are not open, so ending them makes no room among the open ones: that limit is looked at first.
	full, err := f.openHeld(ctx, u, row)
	if err != nil {
		return "", false, err
	}
	if full != "" {
		return "", true, f.queueHeld(ctx, u, in)
	}
	for _, waiting := range older {
		if err = f.endFlight(ctx, u, waiting, flight.Canceled, CauseSuperseded, nil, "", ""); err != nil {
			return "", false, err
		}
	}
	if full, err = f.limitHeld(ctx, u, row); err != nil || full == "" {
		return "", false, err
	}
	return "", true, f.queueHeld(ctx, u, in)
}

// overtaken gives the Flights of the ref that still wait for their definition, locked, or says why a newer push leaves nothing to start: it waits
// too, or it started while this start was held, so that an old commit would follow a newer one (a tag is no line of commits). Whether one started is
// asked once the waiting ones are locked: a newer Flight that is planned at this moment waits no more when the lock is given, and has started.
func overtaken(ctx context.Context, u *work.Unit, pipeline uuid.UUID, in pushStart) (older []pipelinesdb.PipelinesFlight, reason string, err error) {
	older, newer, err := waitingOfRef(ctx, u, pipeline, in)
	if err != nil {
		return nil, "", err
	}
	if newer {
		return nil, "superseded: a newer push to the ref is waiting for its definition", nil
	}
	if in.Held == 0 || in.Kind == RefTag {
		return older, "", nil
	}
	started, err := pipelinesdb.New(u.Tx()).HasStartedNewerPush(ctx, pipelinesdb.HasStartedNewerPushParams{OrgID: u.Organization(), PipelineID: pipeline, Ref: in.Name, Lane: in.lane(), PushOrder: in.Order})
	if err != nil {
		return nil, "", err
	}
	if started {
		return nil, "superseded: a newer push to the ref started first", nil
	}
	return older, "", nil
}

// queueHeld queues the start of a push that found a limit held once more, after a wait.
func (f *Flights) queueHeld(ctx context.Context, u *work.Unit, in pushStart) error {
	if f.queue == nil {
		return ErrNoQueue
	}
	in.Held++
	return f.queueStart(ctx, u, in, jobs.Delay(jobs.RetryDelay(in.Held, pushHeldBackoff, pushHeldBackoffMax)))
}

// PermissionRun is the permission to start Flights, which a pusher must hold for a push to start any.
const PermissionRun = "pipelines.run"

// StartPush is the job that starts the Flight of one pipeline for a push, as the pusher, or records why it does not. It starts none for a
// pusher who does not hold pipelines.run (the right to push is not the right to run what a file names, secrets included), for a pipeline
// with no pool, or for a ref a Flight cannot run at; those leave an entry. A Flight of the same push exists already: nothing. A newer push
// to the same ref replaces a Flight still waiting for its definition (it ends canceled with the cause superseded). Flights waiting for
// their definition are counted apart from open Flights, in a cap for the repository; a start past that cap, or past the pipeline's open
// Flights, takes no Flight number and is queued again, so it is made when there is room, or recorded as given up.
func (f *Flights) StartPush(ctx context.Context, u *work.Unit, raw []byte) error {
	var in pushStart
	if err := json.Unmarshal(raw, &in); err != nil {
		return fmt.Errorf("the payload of the start of a push: %w", err)
	}
	if !in.readable() {
		return fmt.Errorf("the payload of the start of a push is version %d, not one this module reads", in.Version)
	}
	t := PushTrigger{Event: in.Event, Commit: in.Commit, RefKind: in.Kind, Changed: in.Changed, ChangedKnown: in.ChangedKnown, Push: in.Push, Order: in.Order, At: in.PushedAt, Pull: in.Pull}
	if f.units == nil {
		return ErrNoQueue
	}
	row, ok, err := startable(ctx, u, in.Pipeline, t)
	if err != nil || !ok {
		return err
	}
	by := entry.Actor{Kind: entry.ActorKind(in.PusherKind), Ref: in.Pusher}
	pool := poolOf(row.PoolID)
	reason, err := f.refusedStart(ctx, u, row, in, by, pool)
	if err != nil {
		return err
	}
	if reason != "" {
		return skipped(ctx, u, row.ID, in.Event, in.Name, reason)
	}
	reason, held, err := f.takeItsPlace(ctx, u, row, in)
	switch {
	case err != nil || held:
		return err
	case reason != "":
		return skipped(ctx, u, row.ID, in.Event, in.Name, reason)
	}
	// A limit reached between that look and this start is refused with an error, and the queue tries again.
	if err = f.roomToWait(ctx, u, row); err != nil {
		return err
	}
	hours, number, err := f.admit(ctx, u, row.ID)
	if err != nil {
		return err
	}
	_, err = f.begin(ctx, u, row, pool, in.Name, number, hours, by, &t)
	return err
}

// readable says whether this module reads the version of the payload.
func (in pushStart) readable() bool {
	return in.Version == 1 || in.Version == pullStartVersion && in.Pull != nil
}

// event is what starts the Flight, as a pool and a step are told it.
func (in pushStart) event() string {
	if in.Pull != nil {
		return EventPullRequest
	}
	return EventPush
}

// refusedStart says why the start of a push is not made and not retried, or nothing when it may go on.
func (f *Flights) refusedStart(ctx context.Context, u *work.Unit, row pipelinesdb.PipelinesPipeline, in pushStart, by entry.Actor, pool uuid.UUID) (string, error) {
	if reason := refusalOf(in, by, pool); reason != "" {
		return reason, nil
	}
	if reason, err := f.ownPoolRefusal(ctx, u, row, in.event(), nil); err != nil || reason != "" {
		return reason, err
	}
	return f.holdsOff(ctx, u, row, in)
}

// startable finds the pipeline a push is to start a Flight of, held against a change while it is started, and says whether there is one to
// start: not when the event started a Flight of it before (the job is delivered again), and not when the pipeline was archived, trashed,
// or removed since the push was queued, or was linked to its repository after the push.
func startable(ctx context.Context, u *work.Unit, pipeline uuid.UUID, t PushTrigger) (pipelinesdb.PipelinesPipeline, bool, error) {
	db := pipelinesdb.New(u.Tx())
	if _, err := db.TriggeredFlight(ctx, pipelinesdb.TriggeredFlightParams{OrgID: u.Organization(), PipelineID: pipeline, TriggerEvent: &t.Event}); err == nil {
		return pipelinesdb.PipelinesPipeline{}, false, nil
	} else if !tenancy.IsNoRows(err) {
		return pipelinesdb.PipelinesPipeline{}, false, err
	}
	row, err := db.LockLiveShared(ctx, pipelinesdb.LockLiveSharedParams{OrgID: u.Organization(), ID: pipeline})
	if tenancy.IsNoRows(err) || err == nil && (row.IsArchived || t.Pull == nil && t.Order <= row.LinkedPushOrder.Int64) {
		return row, false, nil
	}
	return row, err == nil, err
}

// holdsOff says why the start of a push is given up, or nothing when it may go on: it was retried past its time and still finds a limit held.
func (f *Flights) holdsOff(ctx context.Context, u *work.Unit, row pipelinesdb.PipelinesPipeline, in pushStart) (string, error) {
	if u.Now().After(in.Until) {
		reason, err := f.limitHeld(ctx, u, row)
		if err != nil || reason != "" {
			return "gave_up: " + reason, err
		}
	}
	return "", nil
}

// limitHeld says whether a start finds a limit held (in the words of a start that is given up), without changing
// anything: the open Flights of the pipeline, or the Flights waiting for their definition in the repository's pipelines. The error is a
// failure to look.
func (f *Flights) limitHeld(ctx context.Context, u *work.Unit, row pipelinesdb.PipelinesPipeline) (string, error) {
	full, err := f.openHeld(ctx, u, row)
	if err != nil || full != "" || row.RepositoryID == nil {
		return full, err
	}
	db := pipelinesdb.New(u.Tx())
	most, err := f.records.settings.Int(ctx, u, SettingMaxWaitingPushes)
	if err != nil {
		return "", err
	}
	waiting, err := db.CountWaitingPushes(ctx, pipelinesdb.CountWaitingPushesParams{OrgID: u.Organization(), RepositoryID: row.RepositoryID, Most: clampInt32(most)})
	if err != nil {
		return "", err
	}
	if waiting >= most {
		return fmt.Sprintf("the pipelines of the repository still hold their limit of %d Flights waiting for their definition after the time a push is retried", most), nil
	}
	return "", nil
}

// openHeld is limitHeld for the open Flights of the pipeline alone.
func (f *Flights) openHeld(ctx context.Context, u *work.Unit, row pipelinesdb.PipelinesPipeline) (string, error) {
	most, err := f.records.settings.Int(ctx, u, SettingMaxOpenFlights)
	if err != nil {
		return "", err
	}
	open, err := pipelinesdb.New(u.Tx()).CountOpenFlights(ctx, pipelinesdb.CountOpenFlightsParams{OrgID: u.Organization(), PipelineID: row.ID, Most: clampInt32(most)})
	if err != nil || open < most {
		return "", err
	}
	return fmt.Sprintf("the pipeline still holds its limit of %d open Flights after the time a push is retried", most), nil
}

// refusalOf says why a push starts no Flight of a pipeline, in words, or nothing when it may: the pusher may not run it, the pipeline has
// no pool, or the ref is not one a Flight runs at.
func refusalOf(in pushStart, by entry.Actor, pool uuid.UUID) string {
	switch {
	case in.RightsUnknown:
		return "pusher_rights_unreadable: the pusher's rights could not be read when the push was recorded, so no Flight was started for them"
	case !in.MayRun:
		return "pusher_may_not_run: the pusher does not hold pipelines.run in this Organization"
	case !mayStart(by.Kind):
		return "pusher_may_not_run: what pushed is not a principal that starts Flights"
	case pool == uuid.Nil:
		return "the pipeline names no pool of Stations"
	case validRef(in.Name) != nil:
		return "the name of the ref is not one a Flight runs at"
	}
	return ""
}

// waitingOfRef locks the Flights that pushes to the same ref of the pipeline started and that still wait for their definition. Pushes are
// ordered by the number each was given in the unit that recorded it, whatever order the jobs are delivered in: when one that waits is newer
// than this one, this one is the older and replaces nothing, and newer is true. Otherwise they are the ones this start replaces.
func waitingOfRef(ctx context.Context, u *work.Unit, pipeline uuid.UUID, in pushStart) (older []pipelinesdb.PipelinesFlight, newer bool, err error) {
	rows, err := pipelinesdb.New(u.Tx()).LockWaitingPushes(ctx, pipelinesdb.LockWaitingPushesParams{OrgID: u.Organization(), PipelineID: pipeline, Ref: in.Name, Lane: in.lane()})
	if err != nil {
		return nil, false, err
	}
	for _, waiting := range rows {
		if waiting.TriggerPushOrder.Int64 > in.Order {
			return nil, true, nil
		}
	}
	return rows, false, nil
}

// roomToWait refuses a start when the repository's pipelines already hold the most Flights waiting for their definition that the
// setting allows.
func (f *Flights) roomToWait(ctx context.Context, u *work.Unit, pipeline pipelinesdb.PipelinesPipeline) error {
	if pipeline.RepositoryID == nil {
		return nil
	}
	most, err := f.records.settings.Int(ctx, u, SettingMaxWaitingPushes)
	if err != nil {
		return err
	}
	waiting, err := pipelinesdb.New(u.Tx()).CountWaitingPushes(ctx, pipelinesdb.CountWaitingPushesParams{OrgID: u.Organization(), RepositoryID: pipeline.RepositoryID, Most: clampInt32(most)})
	if err != nil {
		return err
	}
	if waiting >= most {
		return refuse(ErrWaitingLimit, fmt.Sprintf("the pipelines of the repository already hold %d Flights that wait for their definition to be read", most))
	}
	return nil
}

// skipped records that a push started no Flight of a pipeline and why, once for each pipeline and push however often the job is delivered.
func skipped(ctx context.Context, u *work.Unit, pipeline, event uuid.UUID, ref, reason string) error {
	n, err := pipelinesdb.New(u.Tx()).InsertPushSkip(ctx, pipelinesdb.InsertPushSkipParams{OrgID: u.Organization(), ID: uuid.New(), PipelineID: pipeline, EventID: event})
	if err != nil || n == 0 {
		return err
	}
	return u.Record(ctx, entry.Entry{Kind: KindTriggerDecided, Target: entry.Ref{Kind: TargetPipeline, ID: pipeline}, Facts: map[string]any{
		"pipeline": pipeline, "ref": truncate(ref, refBound), "decision": DecisionSkipped, "reason": reason,
	}})
}

// refOf names what a full ref is: a branch or a tag and its short name, or false for any other ref.
func refOf(ref string) (kind, name string, ok bool) {
	if n, found := strings.CutPrefix(ref, "refs/heads/"); found && n != "" {
		return RefBranch, n, true
	}
	if n, found := strings.CutPrefix(ref, "refs/tags/"); found && n != "" {
		return RefTag, n, true
	}
	return "", "", false
}

func zeroID(id string) bool { return id != "" && strings.Trim(id, "0") == "" }

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// decidePush says whether the on.push of a definition wants a push, and why in words. A push of a branch is wanted when the file lists no
// branch and no tag (any branch), or lists a pattern the branch matches; a push of a tag, when a listed tag pattern matches it. On a branch
// the paths narrow it: with paths, one changed path must match one of them; with paths_ignore, not every changed path may match one of
// them. A push whose changed paths are unknown matches every paths filter, and says so. The patterns are those of pattern.Path.
func decidePush(t *definition.PushTrigger, kind, name string, changed []string, known bool) (bool, string) {
	if t == nil {
		return false, "the definition has no on.push"
	}
	switch kind {
	case RefBranch:
		if !t.AllBranches && !anyMatch(t.Branches, name) {
			return false, fmt.Sprintf("the branch %s matches none of on.push.branches", name)
		}
	case RefTag:
		if !anyMatch(t.Tags, name) {
			return false, fmt.Sprintf("the tag %s matches none of on.push.tags", name)
		}
		return true, fmt.Sprintf("the tag %s matches on.push.tags", name)
	default:
		return false, "the push is not of a branch or a tag"
	}
	return decidePaths("the branch "+name, "on.push", t.Paths, t.PathsIgnore, changed, known)
}

// decidePaths narrows an event that a trigger matched by the paths it changed. who and trigger are named in the reason.
func decidePaths(who, trigger string, paths, ignore, changed []string, known bool) (bool, string) {
	matches := who + " matches " + trigger
	if len(paths) == 0 && len(ignore) == 0 {
		return true, matches
	}
	if !known {
		return true, matches + ", and the changed paths are unknown, so the paths filter is taken as matching"
	}
	if len(paths) > 0 {
		for _, p := range changed {
			if anyMatch(paths, p) {
				return true, fmt.Sprintf("%s and the path %s matches %s.paths", matches, p, trigger)
			}
		}
		return false, "no changed path matches " + trigger + ".paths"
	}
	for _, p := range changed {
		if !anyMatch(ignore, p) {
			return true, fmt.Sprintf("%s and the path %s is not in %s.paths_ignore", matches, p, trigger)
		}
	}
	return false, "every changed path matches " + trigger + ".paths_ignore"
}

func anyMatch(patterns []string, s string) bool {
	for _, p := range patterns {
		if pattern.Path(p, s) {
			return true
		}
	}
	return false
}

// inScope says whether one of the patterns of a grant covers the whole of the full ref: a star never crosses a slash, as on the
// Station (pattern.Scope).
func inScope(patterns []string, ref string) bool {
	return slices.ContainsFunc(patterns, func(p string) bool { return pattern.Scope(p, ref) })
}
