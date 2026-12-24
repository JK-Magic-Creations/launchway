package pipelines

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/definition"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// The errors of the Flights. Match them with errors.Is.
var (
	// ErrNoFlight means there is no such Flight in the Organization.
	ErrNoFlight = errors.New("pipelines: no such Flight")
	// ErrNoPool means the pipeline names no pool of Stations, so no Station could run its Flight.
	ErrNoPool = errors.New("pipelines: the pipeline names no pool of Stations")
	// ErrNoQueue means the server has no queue of Station work, so a Flight could not be given to a Station.
	ErrNoQueue = errors.New("pipelines: the server has no queue of Station work")
	// ErrNoJobs says the server keeps bytes and has no queue of jobs, so it could not remove a pipeline for good a page at a time.
	ErrNoJobs = errors.New("pipelines: the server keeps bytes and has no queue of jobs")
	// ErrFlightLimit means the pipeline already has as many Flights that have not ended as the Organization's setting allows.
	ErrFlightLimit = errors.New("pipelines: the pipeline holds its limit of open Flights")
	// ErrWaitingLimit: the pipelines of a repository hold the most Flights that wait for their definition to be read.
	ErrWaitingLimit = errors.New("pipelines: the pipelines of the repository hold their limit of Flights that wait for their definition")
)

// The settings of the Flights.
const (
	// SettingSilentStationMinutes is how long a step that nothing repeats runs on, and is waited for, when its Station cannot reach the server.
	SettingSilentStationMinutes = "silent_station_minutes"
	// SettingMaxFlightHours is how long a Flight may take, in hours, before it is canceled.
	SettingMaxFlightHours = "max_flight_hours"
	// SettingMaxOpenFlights is how many Flights of one pipeline may be open at once.
	SettingMaxOpenFlights = "max_open_flights"
	// SettingMaxWaitingPushes is how many Flights that pushes to one repository may wait for their definition to be read, in all the
	// pipelines linked to it.
	SettingMaxWaitingPushes = "max_waiting_pushes"
	// SettingPushRetryHours is how long a push that finds its pipeline or repository at a limit is retried before it is given up and recorded.
	SettingPushRetryHours = "push_retry_hours"
)

// KindFlightStarted is the kind of entry of a Flight that was started; TargetFlight is the kind of its target.
const KindFlightStarted entry.Kind = "pipelines.flight_started"

// TargetFlight is the kind of the target of the entry of a Flight.
const TargetFlight = "pipelines.flight"

// KindPlanItem is the kind of Station work that reads the definition of a Flight at its ref. The Station reports it to the module's own
// route, which finishes it.
const KindPlanItem = "pipelines.plan"

// planAttempts is how many times a plan item is offered before it is lost: reading a definition changes nothing, so it may run again.
const planAttempts = 3

// refBound is the longest ref a Flight is asked to run at, in bytes.
const refBound = 256

// mayStart says a kind of principal may start a Flight: a Station never does.
func mayStart(kind entry.ActorKind) bool {
	switch kind {
	case entry.ActorPerson, entry.ActorService, entry.ActorAgent, entry.ActorSystem, entry.ActorOperator:
		return true
	}
	return false
}

var refPattern = regexp.MustCompile(`^[A-Za-z0-9@_{}][A-Za-z0-9._/@+{}-]*$`)

// Flight is a Flight as the module shows it: one run of a pipeline at a ref.
type Flight struct {
	ID         uuid.UUID
	PipelineID uuid.UUID
	// Number is the Flight's number among those of its pipeline, from one.
	Number int64
	Status flight.Status
	// WaitReason is the code that says why a queued Flight waits; empty when it does not.
	WaitReason string
	Ref        string
	// Commit is the commit the ref named when a Station read the definition; empty before that.
	Commit string
	// Inputs are the values of the declared inputs; none before the definition was read.
	Inputs []definition.InputValue
	// DefinitionID is the definition the Flight was planned from; the nil id before that.
	DefinitionID uuid.UUID
	// FileID is the text of the file a Station read for the Flight, and FileReadAt when; the nil id when none was kept.
	FileID     uuid.UUID
	FileReadAt *time.Time
	// readSource is where the definition was read from (stationrule.Source); empty when that is not known or was not one place.
	readSource string
	// RefKind is what the ref named when a Station read the definition: branch, tag or commit; empty before that.
	RefKind string
	// Cause says why a Flight ended failed before or without a step failing; empty otherwise.
	Cause string
	// AllowedFailures is how many steps failed in a Flight that went on without them, once it has ended.
	AllowedFailures int
	// Problems are the problems of a definition that could not be planned, at most a hundred, with their lines and columns.
	Problems      []definition.Problem
	StartedByKind entry.ActorKind
	StartedBy     uuid.UUID
	// Cancel is who canceled the Flight, when and why; nil when nobody did. A canceled Flight whose steps are still being stopped is open.
	Cancel *Cancel
	// Deadline is when the Flight is canceled if it has not ended.
	Deadline   time.Time
	Version    int64
	CreatedAt  time.Time
	StartedAt  *time.Time
	FinishedAt *time.Time
	// Event is what started the Flight, push or manual; of a repeat, what started the first one. The conditions of the steps read it.
	Event string
	// RerunOf is the Flight this one repeats, nil for one that repeats none. SecretsWithheld is why no step of it is given a secret, when
	// that was decided at its start.
	RerunOf         *FlightRef
	SecretsWithheld string
	// Pull is the pull request the Flight is for, nil for any other.
	Pull *PullTrigger
	// Trigger is what the push that started the Flight told; nil for a Flight a person or a service started.
	Trigger *PushTrigger
}

// Step is one attempt of one step of a Flight.
type Step struct {
	ID          uuid.UUID
	FlightID    uuid.UUID
	Name        string
	Attempt     int
	Status      flight.StepStatus
	Needs       []string
	ImageDigest string
	// LogBytes is how long the attempt's log is once its result was accepted, and zero before; HasLog says it has one, LogComplete that
	// the Station ended it; Artifacts is how many named artifacts the attempt kept.
	LogBytes    int64
	HasLog      bool
	LogComplete bool
	Artifacts   int
	ExitCode    *int
	Cause       string
	SkipKind    string
	StationID   uuid.UUID
	// Pool is the name of the pool of Stations the attempt runs or ran on, Labels what a Station must have to take it, and Wait, for a
	// queued attempt, what it is waiting for in words.
	Pool   string
	Labels []string
	Wait   string
	// TakenFrom is the Flight the step ran in, for one that this Flight took over and did not run; nil otherwise.
	TakenFrom *FlightRef
	// Stopping says the Flight was canceled and the Station that runs the attempt has not yet said that it stopped.
	Stopping bool
	// NotBefore is when an attempt that follows a failed one is queued, for a step that waits between its attempts; nil otherwise.
	NotBefore *time.Time
	// FailureAllowed says the step failed for good and the Flight goes on without it.
	FailureAllowed bool
	// AfterFailure is what followed a failed attempt (the After constants), empty when nothing is known.
	AfterFailure string
	// Silent is set for a step whose Station is not heard of: since when, and until when it may run there. MayRunUntil is that time for one
	// that ended without the word of its Station.
	Silent      *stations.Kept
	MayRunUntil *time.Time
	CreatedAt   time.Time
	StartedAt   *time.Time
	FinishedAt  *time.Time
}

// Flights is the module's work on Flights: it starts them and reads them. It holds the queue of Station work, which is nil on a server that
// has none; a start then fails.
type Flights struct {
	// variables reads the variables inputs name; nil when the server has no register of them.
	variables variableReader
	records   *Records
	units     *stations.Units
	// blobs is the module's way to the bytes of its steps: nil on a server that gives none, and a step then keeps no log or artifact.
	blobs byteStore
	queue jobEnqueuer
	// clock says how long a read of a log that waits has left.
	clock clock.Clock
	// log is the server's log; nil says nothing.
	log *slog.Logger
	// ledger says whether the servers of an older build are gone (stopped).
	ledger ledger
	// sealer seals the messages of tests; nil on a server that gives no key service.
	sealer messageSealer
	// reports tells the Git module what the Flights for its pull requests came to.
	reports reporter
}

// NewFlights makes the module's work on Flights from the records of its pipelines and the queue of Station work the kernel hands the
// module, with the clock a read that waits is timed by.
func NewFlights(records *Records, units *stations.Units, clk clock.Clock) *Flights {
	return &Flights{records: records, units: units, clock: clk}
}

// WithBlobs gives the work on Flights its way to the bytes of the steps (Kit.Blobs) and answers it.
func (f *Flights) WithBlobs(b *module.Blobs) *Flights {
	if b != nil {
		f.blobs = kernelStore{b}
	}
	return f
}

func flightTarget(id uuid.UUID) entry.Ref { return entry.Ref{Kind: TargetFlight, ID: id} }

func flightKinds() []entry.Spec { return append(runKinds(), stepKinds()...) }

// runKinds are the entries of a Flight as a whole, and stepKinds those of its steps.
func runKinds() []entry.Spec {
	return []entry.Spec{{
		Kind: KindFlightStarted, Explain: "A Flight of a pipeline was started at a ref; its number and ref are kept. Of a repeat, also the Flight it repeats, how many steps it took over and why it is given no secrets, if it is not.",
		Fields: []entry.Field{
			{Name: "flight", Type: entry.FieldUUID}, {Name: "pipeline", Type: entry.FieldUUID}, {Name: "number", Type: entry.FieldInt},
			{Name: "ref", Type: entry.FieldString, Max: refBound},
			{Name: "rerun_of", Type: entry.FieldUUID}, {Name: "taken_over", Type: entry.FieldInt}, {Name: "secrets_withheld", Type: entry.FieldString, Max: 64},
		},
	}, {
		Kind: KindFlightPlanned, Explain: "The definition of a Flight was read at a commit, or is that of the Flight it repeats: its steps were made, and those that need nothing were queued.",
		Fields: []entry.Field{
			{Name: "flight", Type: entry.FieldUUID}, {Name: "commit", Type: entry.FieldString, Max: 64},
			{Name: "definition", Type: entry.FieldString, Max: 64}, {Name: "steps", Type: entry.FieldInt},
		},
	}, {
		Kind: KindCancelRequested, Explain: "A cancel of a Flight was asked for: what it is for, whether the one who asked gave a reason (which the Flight holds, not the entry), and how many steps a Station was told to stop.",
		Fields: []entry.Field{
			{Name: "flight", Type: entry.FieldUUID}, {Name: "cause", Type: entry.FieldString, Max: 64}, {Name: "reason_given", Type: entry.FieldBool}, {Name: "stopping", Type: entry.FieldInt},
		},
	}, {
		Kind: KindReadFailed, Explain: "A Station could not read the definition of a Flight because the Git server did not answer: how often that was so by now, and after how long it is read again.",
		Fields: []entry.Field{{Name: "flight", Type: entry.FieldUUID}, {Name: "reads", Type: entry.FieldInt}, {Name: "again_in_seconds", Type: entry.FieldInt}},
	}, {
		Kind: KindReadQueued, Explain: "The definition of a Flight was given to a Station to read again, after a read that the Git server did not answer.",
		Fields: []entry.Field{{Name: "flight", Type: entry.FieldUUID}, {Name: "item", Type: entry.FieldUUID}},
	}, {
		Kind: KindCleanUpHeld, Explain: "The steps of a canceled Flight that run always wait for a Station that does not answer and may still run a step before them: until when they have time.",
		Fields: []entry.Field{{Name: "flight", Type: entry.FieldUUID}, {Name: "until", Type: entry.FieldString, Max: 32}},
	}, {
		Kind: KindCleanUpStopped, Explain: "A person canceled a Flight once more, or forced its end, before its clean-up was done: how many steps that run always were stopped or did not run.",
		Fields: []entry.Field{{Name: "flight", Type: entry.FieldUUID}, {Name: "steps", Type: entry.FieldInt}},
	}, {
		Kind: KindStopForced, Explain: "A canceled Flight was ended by force, although a Station that did not answer may still run a step of it: how many steps, and until when they may run there.",
		Fields: []entry.Field{
			{Name: "flight", Type: entry.FieldUUID}, {Name: "steps", Type: entry.FieldInt}, {Name: "may_run_until", Type: entry.FieldString, Max: 32},
		},
	}, {
		Kind: KindFlightFinished, Explain: "A Flight ended: its final status, and the cause when it failed before or without a step failing.",
		Fields: []entry.Field{
			{Name: "flight", Type: entry.FieldUUID}, {Name: "status", Type: entry.FieldString, Max: 16}, {Name: "cause", Type: entry.FieldString, Max: 64},
		},
	}}
}

func stepKinds() []entry.Spec {
	return []entry.Spec{{
		Kind: KindStepFinished, Explain: "A step attempt ended: its status, the cause when it failed and whether the Flight goes on without it, its exit code and the digest of the image it ran in.",
		Fields: []entry.Field{
			{Name: "flight", Type: entry.FieldUUID}, {Name: "step", Type: entry.FieldString, Max: 64}, {Name: "attempt", Type: entry.FieldInt},
			{Name: "status", Type: entry.FieldString, Max: 16}, {Name: "cause", Type: entry.FieldString, Max: 64}, {Name: "exit_code", Type: entry.FieldInt},
			{Name: "image_digest", Type: entry.FieldString, Max: 80}, {Name: "log_bytes", Type: entry.FieldInt}, {Name: "artifacts", Type: entry.FieldInt},
			{Name: "failure_allowed", Type: entry.FieldBool},
		},
	}, {
		Kind: KindOutputKept, Explain: "A step attempt handed a file or a directory to the steps that need it: which output, how many files and bytes, and the SHA-256 of what is stored.",
		Fields: []entry.Field{
			{Name: "flight", Type: entry.FieldUUID}, {Name: "step", Type: entry.FieldString, Max: 64}, {Name: "attempt", Type: entry.FieldInt},
			{Name: "name", Type: entry.FieldString, Max: 64}, {Name: "files", Type: entry.FieldInt}, {Name: "bytes", Type: entry.FieldInt},
			{Name: "sha256", Type: entry.FieldString, Max: 64},
		},
	}, {
		Kind: KindStepDivided, Explain: "The items of a step were dealt to its parts, from the list of the first part that ran it: how many parts and items, and whether the times of earlier runs or only the names decided.",
		Fields: []entry.Field{
			{Name: "flight", Type: entry.FieldUUID}, {Name: "step", Type: entry.FieldString, Max: 64}, {Name: "parts", Type: entry.FieldInt},
			{Name: "items", Type: entry.FieldInt}, {Name: "dealt_by", Type: entry.FieldString, Max: 8},
		},
	}, {
		Kind: KindArtifactDropped, Explain: "An artifact or a log a Station sent for a step attempt was not kept, and why: it was missing, unlisted, refused, not the files listed, over a limit, or past the Flight's budget",
		Fields: []entry.Field{
			{Name: "flight", Type: entry.FieldUUID}, {Name: "step", Type: entry.FieldString, Max: 64}, {Name: "attempt", Type: entry.FieldInt},
			{Name: "name", Type: entry.FieldString, Max: 64}, {Name: "reason", Type: entry.FieldString, Max: 32}, {Name: "bytes", Type: entry.FieldInt},
		},
	}, {
		Kind: KindStepQueued, Explain: "A step attempt was queued for a Station: its needs all succeeded and its condition held.",
		Fields: []entry.Field{{Name: "flight", Type: entry.FieldUUID}, {Name: "step", Type: entry.FieldString, Max: 64}, {Name: "attempt", Type: entry.FieldInt}},
	}, {
		Kind: KindStepHeld, Explain: "A step attempt a Station read was not begun, as something it depends on did not answer: the reason, which the Flight shows while it lasts.",
		Fields: []entry.Field{{Name: "flight", Type: entry.FieldUUID}, {Name: "step", Type: entry.FieldString, Max: 64}, {Name: "attempt", Type: entry.FieldInt}, {Name: "reason", Type: entry.FieldString, Max: 40}},
	}, {
		Kind: KindStepStarted, Explain: "A Station took a step attempt to run: the attempt is running from now.",
		Fields: []entry.Field{
			{Name: "flight", Type: entry.FieldUUID}, {Name: "step", Type: entry.FieldString, Max: 64}, {Name: "attempt", Type: entry.FieldInt}, {Name: "station", Type: entry.FieldUUID},
		},
	}, {
		Kind: KindStepLost, Explain: "A step attempt was failed as lost: the Station that had begun it did not finish it.",
		Fields: []entry.Field{
			{Name: "flight", Type: entry.FieldUUID}, {Name: "step", Type: entry.FieldString, Max: 64}, {Name: "attempt", Type: entry.FieldInt}, {Name: "fence", Type: entry.FieldInt},
			{Name: "failure_allowed", Type: entry.FieldBool},
		},
	}, {
		Kind: KindStepRetried, Explain: "A step attempt failed and is followed by another, as its definition asks: the attempt that failed and its cause, the number of the next and the pause before it.",
		Fields: []entry.Field{
			{Name: "flight", Type: entry.FieldUUID}, {Name: "step", Type: entry.FieldString, Max: 64}, {Name: "attempt", Type: entry.FieldInt},
			{Name: "cause", Type: entry.FieldString, Max: 64}, {Name: "next", Type: entry.FieldInt}, {Name: "pause_seconds", Type: entry.FieldInt},
		},
	}}
}

func fromFlightRow(r pipelinesdb.PipelinesFlight, pull *PullTrigger) Flight {
	f := Flight{
		ID: r.ID, PipelineID: r.PipelineID, Number: r.Number, Status: flight.Status(r.Status), Ref: r.Ref,
		StartedByKind: entry.ActorKind(r.StartedByKind), StartedBy: r.StartedBy, Cancel: cancelOf(r),
		Deadline: r.DeadlineAt, Version: r.Version, CreatedAt: r.CreatedAt, StartedAt: r.StartedAt, FinishedAt: r.FinishedAt,
	}
	if r.WaitReason != nil {
		f.WaitReason = *r.WaitReason
	}
	if r.Revision != nil {
		f.Commit = *r.Revision
	}
	if r.DefinitionID != nil {
		f.DefinitionID = *r.DefinitionID
	}
	f.FileID, f.FileReadAt, f.readSource = deref2(r.FileID), r.FileReadAt, deref(r.ReadSource)
	f.RefKind, f.Cause, f.AllowedFailures = deref(r.RefKind), deref(r.Cause), int(r.AllowedFailures.Int32)
	f.Event, f.SecretsWithheld = eventOf(r), deref(r.SecretsWithheld)
	if r.RerunOf != nil {
		f.RerunOf = &FlightRef{ID: *r.RerunOf, Number: r.RerunOfNumber.Int64}
	}
	if r.TriggerEvent != nil {
		f.Trigger = &PushTrigger{Event: *r.TriggerEvent, Commit: deref(r.TriggerCommit), RefKind: deref(r.TriggerRefKind), Changed: r.TriggerChanged, ChangedKnown: r.TriggerChanged != nil, Push: deref2(r.TriggerPush), Order: r.TriggerPushOrder.Int64, Pull: pull}
	}
	if f.Pull = pull; pull != nil {
		f.RefKind = RefPull
	}
	if len(r.Problems) > 0 {
		if err := json.Unmarshal(r.Problems, &f.Problems); err != nil {
			f.Problems = []definition.Problem{{Severity: definition.SeverityError, Code: "problems_unreadable", Message: "The problems of this definition could not be read."}}
		}
	}
	return f
}

func fromStepRow(r pipelinesdb.PipelinesStepAttempt) (Step, error) {
	s := Step{
		ID: r.ID, FlightID: r.FlightID, Name: r.Step, Attempt: int(r.Attempt), Status: flight.StepStatus(r.Status),
		CreatedAt: r.CreatedAt, StartedAt: r.StartedAt, FinishedAt: r.FinishedAt, NotBefore: r.DueAt, FailureAllowed: r.FailureAllowedAt != nil, MayRunUntil: r.MayRunUntilAt,
	}
	if err := json.Unmarshal(r.Needs, &s.Needs); err != nil {
		return Step{}, fmt.Errorf("the needs of a step attempt: %w", err)
	}
	if r.ImageReference != nil {
		s.ImageDigest = *r.ImageReference
	}
	if r.ExitCode.Valid {
		code := int(r.ExitCode.Int32)
		s.ExitCode = &code
	}
	s.HasLog, s.Artifacts = r.LogObjectID != nil, int(r.ArtifactCount.Int32)
	s.LogBytes, s.LogComplete = r.LogBytes.Int64, r.LogObjectID != nil && r.LogCutAt == nil
	if r.LogCutAt != nil {
		s.LogBytes += int64(len(cutNoteOf(r))) // as a read of it says
	}
	if r.Cause != nil {
		s.Cause = *r.Cause
	}
	s.SkipKind, s.AfterFailure = deref(r.SkipKind), deref(r.AfterFailure)
	if r.TakenFrom != nil {
		s.TakenFrom = &FlightRef{ID: *r.TakenFrom, Number: r.TakenFromNumber.Int64}
	}
	if r.StationID != nil {
		s.StationID = *r.StationID
	}
	return s, nil
}

// validRef checks the ref a Flight is asked to run at: a branch, a tag or a full commit id, as Git names them, with nothing a command
// line or a path would take for more. Only a Station resolves it.
func validRef(ref string) error {
	switch {
	case len(ref) > refBound:
		return refuse(ErrInvalid, fmt.Sprintf("a ref is at most %d bytes", refBound))
	case !refPattern.MatchString(ref):
		if c, held := oddInRef(ref); held {
			return refuse(ErrInvalid, fmt.Sprintf("a ref uses only letters a to z, digits and . _ / @ + { } -, and %q holds %q", ref, c))
		}
		return refuse(ErrInvalid, "a ref is not empty and does not start with . / + or -")
	case strings.Contains(ref, "..") || strings.Contains(ref, "//") || strings.Contains(ref, "@{") || strings.HasSuffix(ref, "/") ||
		strings.HasSuffix(ref, ".") || strings.HasSuffix(ref, ".lock"):
		return refuse(ErrInvalid, "a ref cannot hold '..', '//', '@{' or end with '/', '.' or '.lock'")
	}
	return nil
}

// noPullRef refuses a start by hand at a ref a pull request is kept under: such a Flight would be one of a branch, with what a branch is given.
func noPullRef(ref string) error {
	if strings.HasPrefix(ref, "refs/launchway/") || strings.HasPrefix(ref, "refs/pull/") {
		return refuse(ErrInvalid, "a pull request is not run by its ref: have it tested on the pull request (gitTestPullRequest), or start a Flight on its branch")
	}
	return nil
}

// oddInRef is the first character of a ref that refPattern takes nowhere in one.
func oddInRef(ref string) (string, bool) {
	for _, r := range ref {
		if !refPattern.MatchString("a" + string(r)) {
			return string(r), true
		}
	}
	return "", false
}

// Start starts a Flight of the live pipeline of the unit's Organization with the name given, at ref (the pipeline's default branch when
// ref is empty), and records it. The Flight waits, queued, for a Station of the pipeline's pool to read its definition: the plan work is
// queued in the same unit, so a Flight and its work exist together or not at all. An archived, trashed or missing pipeline is
// ErrNotFound; a pipeline with no pool is ErrNoPool; one that holds its limit of open Flights is ErrFlightLimit.
func (f *Flights) Start(ctx context.Context, u *work.Unit, pipeline, ref string) (Flight, error) {
	return f.StartWith(ctx, u, pipeline, ref, nil)
}

// StartWith starts a Flight as Start does, with values for the inputs its definition declares. Whether they fit is known once the
// definition has been read: a Flight whose inputs do not fails with the cause inputs_refused.
func (f *Flights) StartWith(ctx context.Context, u *work.Unit, pipeline, ref string, given map[string]string) (Flight, error) {
	by := u.Actor()
	if !mayStart(by.Kind) {
		return Flight{}, refuse(ErrInvalid, "only a person, a service account, an agent, the system or an operator starts a Flight")
	}
	row, pool, err := f.live(ctx, u, pipeline)
	if err != nil {
		return Flight{}, err
	}
	if ref == "" {
		ref = row.DefaultBranch
	}
	if err = errors.Join(validRef(ref), noPullRef(ref)); err != nil {
		return Flight{}, err
	}
	if f.units == nil {
		return Flight{}, ErrNoQueue
	}
	why, err := f.ownPoolRefusal(ctx, u, row, EventManual, nil)
	if err != nil {
		return Flight{}, err
	}
	if why != "" {
		return Flight{}, refuse(ErrNoPool, why)
	}
	hours, number, err := f.admit(ctx, u, row.ID)
	if err != nil {
		return Flight{}, err
	}
	if err = checkGiven(given); err != nil {
		return Flight{}, err
	}
	fl, err := f.begin(ctx, u, row, pool, ref, number, hours, by, nil)
	if err != nil || len(given) == 0 {
		return fl, err
	}
	raw, err := json.Marshal(given)
	if err != nil {
		return Flight{}, err
	}
	return fl, pipelinesdb.New(u.Tx()).SetFlightGiven(ctx, pipelinesdb.SetFlightGivenParams{OrgID: u.Organization(), ID: fl.ID, Given: raw})
}

// begin makes the Flight of a pipeline at ref, with the number and the hours admit gave, queues the work that reads its definition and
// records it, as by. trigger is what a push told, nil for a Flight a principal asked for.
func (f *Flights) begin(ctx context.Context, u *work.Unit, row pipelinesdb.PipelinesPipeline, pool uuid.UUID, ref string, number, hours int64, by entry.Actor, trigger *PushTrigger) (Flight, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return Flight{}, err
	}
	wait := flight.WaitDefinitionPending
	deadline := u.Now().Add(time.Duration(hours) * time.Hour)
	item, err := f.queueRead(ctx, u, pool, id)
	if err != nil {
		return Flight{}, err
	}
	var inserted pipelinesdb.PipelinesFlight
	if trigger == nil {
		inserted, err = pipelinesdb.New(u.Tx()).InsertFlight(ctx, pipelinesdb.InsertFlightParams{
			OrgID: u.Organization(), ID: id, PipelineID: row.ID, Number: number, WaitReason: &wait, Ref: ref, StartedByKind: string(by.Kind), StartedBy: by.Ref,
			DeadlineAt: deadline, PlanItemID: &item,
		})
	} else {
		params := pipelinesdb.InsertTriggeredFlightParams{
			OrgID: u.Organization(), ID: id, PipelineID: row.ID, Number: number, WaitReason: &wait, Ref: ref, StartedByKind: string(by.Kind), StartedBy: by.Ref,
			DeadlineAt: deadline, PlanItemID: &item, TriggerEvent: &trigger.Event, TriggerCommit: &trigger.Commit, TriggerRefKind: trigger.RefKind, TriggerChanged: trigger.column(), TriggerPush: &trigger.Push,
		}
		if !trigger.At.IsZero() {
			params.PushedAt = &trigger.At
		}
		params.TriggerPushOrder.Int64, params.TriggerPushOrder.Valid = trigger.Order, true
		if inserted, err = pipelinesdb.New(u.Tx()).InsertTriggeredFlight(ctx, params); err == nil {
			inserted, err = forPull(ctx, u, inserted, trigger.Pull)
		}
	}
	if tenancy.IsNoRows(err) {
		return Flight{}, ErrNotFound
	}
	if err != nil {
		return Flight{}, err
	}
	if err = f.records.report(ctx, u, inserted, ""); err != nil {
		return Flight{}, err
	}
	if err = f.watch(ctx, u, JobDeadline, inserted.ID, inserted.DeadlineAt); err != nil {
		return Flight{}, err
	}
	err = u.Record(ctx, entry.Entry{Kind: KindFlightStarted, Target: flightTarget(id), Facts: map[string]any{
		"flight": id, "pipeline": row.ID, "number": number, "ref": ref,
	}})
	if err != nil {
		return Flight{}, err
	}
	if err = f.reportPull(ctx, u, inserted, checkPending); err != nil {
		return Flight{}, err
	}
	return flightOf(ctx, u, inserted)
}

// live finds the live pipeline of the name and holds it while the Flight is made, so a pipeline moved to the trash or archived meanwhile
// waits for this start. It answers the pipeline's row and its pool; a pipeline with no pool is ErrNoPool.
func (f *Flights) live(ctx context.Context, u *work.Unit, pipeline string) (pipelinesdb.PipelinesPipeline, uuid.UUID, error) {
	found, err := f.records.Find(ctx, u, pipeline)
	if err != nil {
		return pipelinesdb.PipelinesPipeline{}, uuid.Nil, err
	}
	row, err := pipelinesdb.New(u.Tx()).LockLiveShared(ctx, pipelinesdb.LockLiveSharedParams{OrgID: u.Organization(), ID: found.ID})
	if tenancy.IsNoRows(err) || err == nil && row.IsArchived {
		return row, uuid.Nil, ErrNotFound
	}
	if err != nil {
		return row, uuid.Nil, err
	}
	pool := poolOf(row.PoolID)
	if pool == uuid.Nil {
		return row, pool, refuse(ErrNoPool, "the pipeline names no pool of Stations: name one in the pipeline before starting a Flight")
	}
	return row, pool, nil
}

// admit takes the next number of the pipeline's Flights and refuses a start over the limit of open Flights. The refusal ends the unit, which
// rolls back, so a start that is refused takes no number. It answers the hours a Flight may last and the number. The counter row is locked from the take until the unit ends, so
// the count of open Flights is of a pipeline no other start is changing, and two starts at once cannot both take the last place.
func (f *Flights) admit(ctx context.Context, u *work.Unit, pipeline uuid.UUID) (hours, number int64, err error) {
	if hours, err = f.records.settings.Int(ctx, u, SettingMaxFlightHours); err != nil {
		return 0, 0, err
	}
	most, err := f.records.settings.Int(ctx, u, SettingMaxOpenFlights)
	if err != nil {
		return 0, 0, err
	}
	q, org := pipelinesdb.New(u.Tx()), u.Organization()
	counter, err := uuid.NewV7()
	if err != nil {
		return 0, 0, err
	}
	number, err = q.TakeFlightNumber(ctx, pipelinesdb.TakeFlightNumberParams{OrgID: org, ID: counter, PipelineID: pipeline})
	if tenancy.IsNoRows(err) {
		return 0, 0, ErrNotFound
	}
	if err != nil {
		return 0, 0, err
	}
	if err = f.endOverdue(ctx, u, pipeline); err != nil {
		return 0, 0, err
	}
	open, err := q.CountOpenFlights(ctx, pipelinesdb.CountOpenFlightsParams{OrgID: org, PipelineID: pipeline, Most: clampInt32(most)})
	if err != nil {
		return 0, 0, err
	}
	if open >= most {
		return 0, 0, refuse(ErrFlightLimit, fmt.Sprintf("the pipeline already holds its limit of %d Flights that have not ended", most))
	}
	return hours, number, nil
}

// clampInt32 holds a setting, which its declaration bounds far below the limit, to the size of a statement's argument.
func clampInt32(n int64) int32 {
	if n > 1<<30 {
		return 1 << 30
	}
	if n < 0 {
		return 0
	}
	return int32(n)
}

// GetFlight reads a Flight of the unit's Organization by its id.
func (*Flights) GetFlight(ctx context.Context, u *work.Unit, id uuid.UUID) (Flight, error) {
	row, err := pipelinesdb.New(u.Tx()).GetFlight(ctx, pipelinesdb.GetFlightParams{OrgID: u.Organization(), ID: id})
	if tenancy.IsNoRows(err) {
		return Flight{}, ErrNoFlight
	}
	if err != nil {
		return Flight{}, err
	}
	out, err := flightOf(ctx, u, row)
	if err != nil {
		return Flight{}, err
	}
	return out, withInputs(ctx, u, &out)
}

// GetFlightByNumber reads a Flight of the live pipeline with the name given by its number among the Flights of the pipeline. A number
// that no Flight of the pipeline has, and a pipeline that is not there in the unit's Organization, are the same ErrNoFlight.
func (f *Flights) GetFlightByNumber(ctx context.Context, u *work.Unit, pipeline string, number int64) (Flight, error) {
	found, err := f.records.Find(ctx, u, pipeline)
	if errors.Is(err, ErrNotFound) {
		return Flight{}, ErrNoFlight
	}
	if err != nil {
		return Flight{}, err
	}
	row, err := pipelinesdb.New(u.Tx()).GetFlightByNumber(ctx, pipelinesdb.GetFlightByNumberParams{OrgID: u.Organization(), PipelineID: found.ID, Number: number})
	if tenancy.IsNoRows(err) {
		return Flight{}, ErrNoFlight
	}
	if err != nil {
		return Flight{}, err
	}
	out, err := flightOf(ctx, u, row)
	if err != nil {
		return Flight{}, err
	}
	return out, withInputs(ctx, u, &out)
}

// ListFlights reads a page of the Flights of the live pipeline with the name given, newest first: those with a number below before (zero
// for the first page), at most size of them. They carry no inputs: one Flight shows its own.
func (f *Flights) ListFlights(ctx context.Context, u *work.Unit, pipeline string, before int64, size int32, includeSkipped bool) ([]Flight, error) {
	found, err := f.records.Find(ctx, u, pipeline)
	if err != nil {
		return nil, err
	}
	if before <= 0 {
		before = 1<<63 - 1
	}
	db, page := pipelinesdb.New(u.Tx()), pipelinesdb.ListFlightsParams{OrgID: u.Organization(), PipelineID: found.ID, Before: before, PageSize: size}
	var rows []pipelinesdb.PipelinesFlight
	if includeSkipped {
		rows, err = db.ListFlights(ctx, page)
	} else {
		rows, err = db.ListWantedFlights(ctx, pipelinesdb.ListWantedFlightsParams(page))
	}
	if err != nil {
		return nil, err
	}
	pulls, err := pullsOf(ctx, u, rows...)
	out := make([]Flight, 0, len(rows))
	for _, r := range rows {
		out = append(out, fromFlightRow(r, pulls[r.ID]))
	}
	return out, err
}

// FlightSteps reads a page of the attempts of the steps of a Flight of the unit's Organization, by step name and attempt: those after the
// step and attempt given (no step name for the first page), at most size of them.
func (f *Flights) FlightSteps(ctx context.Context, u *work.Unit, id uuid.UUID, afterStep string, afterAttempt int, size int32) ([]Step, error) {
	of, err := f.GetFlight(ctx, u, id)
	if err != nil {
		return nil, err
	}
	rows, err := pipelinesdb.New(u.Tx()).ListFlightSteps(ctx, pipelinesdb.ListFlightStepsParams{
		OrgID: u.Organization(), FlightID: id, AfterStep: afterStep, AfterAttempt: clampInt32(int64(afterAttempt)), PageSize: size,
	})
	if err != nil {
		return nil, err
	}
	kept, err := f.keptBy(ctx, u, rows)
	if err != nil {
		return nil, err
	}
	cleanUp := map[string]bool{} // what a cancel does not stop; it is asked for only while the Flight is stopping
	if of.Stopping() && of.DefinitionID != uuid.Nil {
		if cleanUp, err = cleanUpOf(ctx, u, pipelinesdb.PipelinesFlight{DefinitionID: &of.DefinitionID, CleanUpEndsAt: of.Cancel.CleanUpEndsAt}, u.Now()); err != nil {
			return nil, err
		}
	}
	out := make([]Step, 0, len(rows))
	for _, r := range rows {
		step, serr := fromStepRow(r)
		if serr != nil {
			return nil, serr
		}
		step.Stopping = of.Stopping() && !step.Status.Final() && !cleanUp[step.Name]
		if k, ok := kept[r.ID]; ok && k.Silent {
			step.Silent = &k
		}
		out = append(out, step)
	}
	return out, f.placeAttempts(ctx, u, of, rows, out)
}

// keptBy says how the Stations of the attempts that run keep them, by the attempt.
func (f *Flights) keptBy(ctx context.Context, u *work.Unit, rows []pipelinesdb.PipelinesStepAttempt) (map[uuid.UUID]stations.Kept, error) {
	of := map[uuid.UUID]uuid.UUID{}
	for _, r := range rows {
		if r.ItemID != nil && flight.StepStatus(r.Status) == flight.StepRunning {
			of[*r.ItemID] = r.ID
		}
	}
	if len(of) == 0 || f.units == nil {
		return nil, nil
	}
	byItem, err := f.units.KeptIn(ctx, u, slices.Collect(maps.Keys(of)))
	out := make(map[uuid.UUID]stations.Kept, len(byItem))
	for item, k := range byItem {
		out[of[item]] = k
	}
	return out, err
}

// flightSettings are the module's settings of the Flights.
func flightSettings() []module.Setting {
	return []module.Setting{{
		Name: SettingMaxFlightHours, Explain: "How long a Flight may take, in hours, before it is canceled.",
		Class: blob.ClassOperational, Type: module.SettingInt, Default: "24", Min: 1, Max: 720, Organization: true,
	}, {
		Name: SettingMaxOpenFlights, Explain: "How many Flights of one pipeline may be open at once: queued or running. A start past it is refused.",
		Class: blob.ClassOperational, Type: module.SettingInt, Default: "100", Min: 1, Max: 10000, Organization: true,
	}, {
		Name: SettingMaxWaitingPushes, Explain: "How many Flights that pushes to one repository may wait for their definition to be read, in all the pipelines linked to it. They do not count as open Flights until the definition is read and wants the push; a newer push to the same ref replaces an older one that waits.",
		Class: blob.ClassOperational, Type: module.SettingInt, Default: "50", Min: 1, Max: 10000, Organization: true,
	}, {
		Name: SettingSilentStationMinutes, Explain: "How many minutes a step that nothing repeats by itself runs on when its Station cannot reach the server, and how long the server waits for that Station before it calls the step lost. A lower value finds a machine that died sooner; a higher one outlasts a longer outage.",
		Class: blob.ClassOperational, Type: module.SettingInt, Default: "30", Min: 2, Max: 1440, Organization: true,
	}, {
		Name: SettingPushRetryHours, Explain: "How many hours a push that finds its pipeline or its repository at a limit of Flights is retried before it is given up; the giving up is recorded with its reason.",
		Class: blob.ClassOperational, Type: module.SettingInt, Default: "2", Min: 1, Max: 72, Organization: true,
	}}
}

func deref2(id *uuid.UUID) uuid.UUID {
	if id == nil {
		return uuid.Nil
	}
	return *id
}
