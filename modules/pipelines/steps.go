package pipelines

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/keys"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/deal"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/definition"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// Step work: a Station that holds a step item reads exactly what to run, and reports how it ended. The server records the attempt and
// goes on with the graph in the same unit of work, under the row lock of the Flight, so two results at once advance the Flight once.

// KindStepQueued is the entry of a step attempt queued for a Station.
const KindStepQueued entry.Kind = "pipelines.step_queued"

// KindStepHeld is the entry of a step a Station read that was not begun, and why; it is written once for as long as the Flight says so.
const KindStepHeld entry.Kind = "pipelines.step_held"

// KindStepStarted is the entry of a step attempt a Station took to run, once.
const KindStepStarted entry.Kind = "pipelines.step_started"

// The codes a Station reports for a step: CodeStepOk when it ran to a success, else why it did not.
const (
	CodeStepOk       = "ok"
	CodeScriptExit   = "script_exit"
	CodeTimeout      = "timeout"
	CodeCouldNotRun  = "could_not_run"
	CodeRefused      = "refused"
	CodeSecretAbsent = "secret_unavailable"
	CodeOther        = "other"
	// CodeOutputMissing: the step ended with 0 and did not write an output its definition names. CodeOutputTooLarge: an output is over a limit.
	// CodeOutputUnusable: it holds what cannot be handed on, such as a link that leads out of it, or a file that could not be read or changed
	// while it was. CodeOutputNotKept: the output did not reach the server.
	CodeOutputMissing  = "output_missing"
	CodeOutputTooLarge = "output_too_large"
	CodeOutputUnusable = "output_unusable"
	CodeOutputNotKept  = "output_not_kept"
	// CodeInputUnavailable: the Station could not fetch an output of a step this one needs, or it was not what was stored. Nothing ran.
	CodeInputUnavailable = "input_unavailable"
	// CodeListFailed: the command that lists what a divided step has to do did not end with 0, or printed what is no list. CodeListTooLong: it
	// lists more than a division holds. CodeListEmpty: it ended with 0 and lists nothing, which is more often a list that failed unseen than a step
	// with nothing to do. CodeListDiffers: it lists other items than the step was divided by. Nothing of the step ran.
	CodeListFailed  = "list_failed"
	CodeListTooLong = "list_too_long"
	CodeListEmpty   = "list_empty"
	CodeListDiffers = "list_differs"
	// CodeCanceled: the Station stopped the step because the server told it to. It is accepted only for a Flight that was canceled.
	CodeCanceled = "canceled"
)

// digestPattern is an image digest as a registry names it.
var digestPattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// StepWork is what a Station is told of a step item it holds: everything to run, and nothing it must resolve beyond the references.
type StepWork struct {
	// Refused says the pool of the Station takes this work no more: the attempt has ended and the Station is given nothing.
	Refused bool
	// GitSilent says Git did not answer what decides about the secrets: the step was not begun, the Flight says so, and nothing else is told.
	GitSilent     bool
	FlightID      uuid.UUID
	Step          string
	Attempt       int
	RepositoryURL string
	Credential    *keys.SecretRef
	Commit        string
	// Ref, RefKind and Event say what the Flight is for: the branch or tag name (or the commit), what it is, and what started it (EventPush
	// or EventManual). A rule of a Station that is limited by branch or event reads them.
	Ref, RefKind, Event string
	// SecretRefs are the patterns on full ref names the secrets may be used on; SecretsWithheld says why the step is given none of the
	// secrets it names (WithheldUnlinked, WithheldRef, WithheldNoGrant, WithheldLateGrant), or is empty.
	SecretRefs      []string
	SecretsWithheld string
	// CredentialWithheld says the pipeline names a credential for the clone and no grant of the use git covers it, so none is given.
	CredentialWithheld string
	// CloneToken is the run-only credential of a repository this installation hosts (see cloneToken). It is a secret: it is in the
	// answer and nowhere else.
	CloneToken string
	// Strict, when not empty, is why the step runs with nothing of root, and where that is changed.
	Strict string
	// Withheld names the secrets the step was given none of, and GrantHint says how to give them: who may grant, and the route.
	Withheld       []WithheldSecret
	GrantHint      string
	Checkout       definition.Checkout
	Image          definition.Image
	Run            string
	Env            map[string]string
	Secrets        map[string]keys.SecretRef
	TimeoutSeconds int
	Artifacts      []definition.Artifact
	// Tests are the patterns of the test result files the Station reads when the step ends.
	Tests []string
	// Outputs are what the step hands on, and Inputs what the steps it needs handed on.
	Outputs []definition.Output
	Inputs  []StepOutput
	// Services are the services the step starts, by name, and Resources what it asks for of CPU and memory, nil when it says nothing.
	Services  []NamedService
	Resources *definition.Resources
	// Split is set for a part of a divided step: the command that lists the items, and which part this is.
	Split *PartWork
}

// PartWork is what a Station is told of a part of a divided step before it knows its items.
type PartWork struct {
	List        string
	Part, Parts int
}

// NamedService is a service of the definition with its name.
type NamedService struct {
	Name string
	definition.Service
}

// servicesOf are the services of the definition a step starts.
func servicesOf(d *definition.Definition, step *definition.Step) []NamedService {
	out := make([]NamedService, 0, len(step.Services))
	for _, name := range step.Services {
		out = append(out, NamedService{Name: name, Service: d.Services[name]})
	}
	return out
}

// StepResult is what a Station reports of a step item.
type StepResult struct {
	Fence       int64
	Outcome     string
	Code        string
	ExitCode    *int
	ImageDigest string
	// Artifacts are the artifacts the Station says it wrote, by the name the definition gave: the files in each.
	Artifacts []ArtifactResult
	// Outputs are the outputs the Station wrote. Output names the one a step failed for, with the codes of an output or an input.
	Outputs []OutputResult
	Output  string
	// LogUnfinished says the Station could not end the step's log. None of it is kept, unless LogRefused says why the server took no more of it
	// (the refusals of logcut.go): then what was taken is kept, and says that it is not all.
	LogUnfinished bool
	LogRefused    string
	// Tests is what the test result files of the step say, from a Station that read them.
	Tests *TestsResult
	// Idle says a part of a divided step had no items, so its commands did not run. ItemTimes says how long each item of the part took, in the order
	// the part was given them, below zero for one that is not known.
	Idle      bool
	ItemTimes []int64
}

func (r StepResult) check() error {
	if r.LogRefused != "" && (!r.LogUnfinished || refusedBecause(r.LogRefused) == "") {
		return refuse(ErrInvalid, "log_refused is quota, size, parts, checksum or other, of a log that is unfinished")
	}
	switch r.Outcome {
	case stations.OutcomeSucceeded:
		if r.Code != CodeStepOk || !digestPattern.MatchString(r.ImageDigest) || (r.ExitCode != nil && *r.ExitCode != 0) {
			return refuse(ErrInvalid, "a step that succeeded has the code ok, the digest of the image it ran in and no exit code but zero")
		}
	case stations.OutcomeFailed:
		switch r.Code {
		case CodeScriptExit, CodeTimeout, CodeCouldNotRun, CodeRefused, CodeSecretAbsent, CodeOther, CodeAccessRefused, CodeUnreachable, CodeCanceled,
			CodeOutputMissing, CodeOutputTooLarge, CodeOutputUnusable, CodeOutputNotKept, CodeInputUnavailable, CodeListFailed, CodeListTooLong, CodeListEmpty,
			CodeListDiffers:
		default:
			return refuse(ErrInvalid, "the code of a step that failed is script_exit, timeout, could_not_run, refused, secret_unavailable, credential_refused, unreachable, canceled, output_missing, output_too_large, output_unusable, output_not_kept, input_unavailable, list_failed, list_too_long, list_empty, list_differs or other")
		}
		if r.ImageDigest != "" && !digestPattern.MatchString(r.ImageDigest) {
			return refuse(ErrInvalid, "the digest of an image is sha256: and 64 hexadecimal digits")
		}
		if r.ExitCode != nil && (*r.ExitCode < 0 || *r.ExitCode > 255) {
			return refuse(ErrInvalid, "an exit code is from 0 to 255")
		}
	default:
		return refuse(ErrInvalid, "the outcome is succeeded or failed")
	}
	return nil
}

// stepOf reads the item a Station names as a step item and the attempt, the Flight and the definition it is for.
type stepOf struct {
	attempt pipelinesdb.PipelinesStepAttempt
	flight  pipelinesdb.PipelinesFlight
	pull    *PullTrigger // the pull request the Flight is for, nil for none
	def     *definition.Definition
	pipe    pipelinesdb.PipelinesPipeline
	// part is what a part of a divided step was given, set by takePart; hasPart is false for any other step.
	part    deal.Part
	hasPart bool
}

// heldBy says whether the attempt is the one this item stands for and the Station took it to run: only the Station that read the step
// reports it.
func (s stepOf) heldBy(item, station uuid.UUID) bool {
	return s.attempt.ItemID != nil && *s.attempt.ItemID == item && s.attempt.StationID != nil && *s.attempt.StationID == station
}

// readable says whether the attempt is the one this item stands for and nobody has read it: a step runs once, so an attempt that is
// running is not read again, by another Station or by the one that took it.
func (s stepOf) readable(item uuid.UUID) bool {
	return s.attempt.ItemID != nil && *s.attempt.ItemID == item && s.attempt.StationID == nil && flight.StepStatus(s.attempt.Status) == flight.StepQueued
}

func loadStep(ctx context.Context, u *work.Unit, subject uuid.UUID) (stepOf, error) {
	db := pipelinesdb.New(u.Tx())
	var s stepOf
	first, err := db.GetStepAttempt(ctx, pipelinesdb.GetStepAttemptParams{OrgID: u.Organization(), ID: subject})
	if err != nil {
		return s, notFound(err)
	}
	if s.flight, err = db.LockFlight(ctx, pipelinesdb.LockFlightParams{OrgID: u.Organization(), ID: first.FlightID}); err != nil {
		return s, notFound(err)
	}
	// The attempt is read again under the Flight's lock: what a unit that held the lock before this one changed is seen.
	if s.attempt, err = db.GetStepAttempt(ctx, pipelinesdb.GetStepAttemptParams{OrgID: u.Organization(), ID: subject}); err != nil {
		return s, notFound(err)
	}
	return s, s.readRest(ctx, u)
}

// readStep is loadStep for a unit that only reads: nothing is held, so what it says may change before the unit ends.
func readStep(ctx context.Context, u *work.Unit, subject uuid.UUID) (stepOf, error) {
	db := pipelinesdb.New(u.Tx())
	var s stepOf
	var err error
	if s.attempt, err = db.GetStepAttempt(ctx, pipelinesdb.GetStepAttemptParams{OrgID: u.Organization(), ID: subject}); err != nil {
		return s, notFound(err)
	}
	if s.flight, err = db.GetFlight(ctx, pipelinesdb.GetFlightParams{OrgID: u.Organization(), ID: s.attempt.FlightID}); err != nil {
		return s, notFound(err)
	}
	return s, s.readRest(ctx, u)
}

// readRest reads the definition, the pipeline and the pull request of the Flight.
func (s *stepOf) readRest(ctx context.Context, u *work.Unit) error {
	db := pipelinesdb.New(u.Tx())
	if s.flight.DefinitionID == nil {
		return ErrNoFlight
	}
	row, err := db.GetDefinition(ctx, pipelinesdb.GetDefinitionParams{OrgID: u.Organization(), ID: *s.flight.DefinitionID})
	if err != nil {
		return fmt.Errorf("the definition of a Flight: %w", err)
	}
	if s.pull, err = pullOf(ctx, u, s.flight); err != nil {
		return err
	}
	if s.def, err = definition.Decode(row.Body); err != nil {
		return fmt.Errorf("the definition of a Flight: %w", err)
	}
	if s.pipe, err = db.GetPipelineByID(ctx, pipelinesdb.GetPipelineByIDParams{OrgID: u.Organization(), ID: s.flight.PipelineID}); err != nil {
		return notFound(err)
	}
	return nil
}

// HeldStep is a Station's read of a step item it holds under the fence. The read moves the attempt to running, records the Station
// that took it, marks the item begun (so it is not handed back) and starts the Flight. A step runs once: a read of an attempt that is
// running is refused, by another Station and by the one that took it. An attempt that ended (a cancel reached it) is refused, as is
// an item of another kind.
func (f *Flights) HeldStep(ctx context.Context, u *work.Unit, item uuid.UUID, fence int64) (StepWork, error) {
	held, err := f.units.HeldIn(ctx, u, u.Actor().Ref, item, fence)
	if err != nil {
		return StepWork{}, err
	}
	if held.Kind != KindStepItem {
		return StepWork{}, ErrNotHeld
	}
	s, err := loadStep(ctx, u, held.Subject)
	if err != nil {
		return StepWork{}, err
	}
	if flight.Status(s.flight.Status).Final() || !s.readable(item) {
		return StepWork{}, ErrNotHeld
	}
	if refused, perr := f.refusedByPool(ctx, u, s, item, fence); perr != nil || refused {
		return StepWork{Refused: refused}, perr
	}
	hold, err := f.holdOf(ctx, u, s)
	if err != nil {
		return StepWork{}, err
	}
	// What Git is asked about is asked before the step begins: when it does not answer, nothing has happened yet, and the Flight says why.
	draft, branch, err := f.draftStepWork(ctx, u, s)
	if errors.Is(err, ErrGitSilent) {
		return StepWork{GitSilent: true}, holdStep(ctx, u, s, flight.WaitGitRef)
	}
	if err != nil {
		return StepWork{}, err
	}
	if err = f.beginStep(ctx, u, s, item, fence, hold); err != nil {
		return StepWork{}, err
	}
	return f.finishStepWork(ctx, u, s, item, fence, draft, branch)
}

// beginStep marks the item begun and the attempt as running on the Station of the unit, and has a Flight that was running no longer say that
// a step of it is held back.
func (f *Flights) beginStep(ctx context.Context, u *work.Unit, s stepOf, item uuid.UUID, fence int64, hold time.Duration) error {
	if err := f.units.BeginIn(ctx, u, u.Actor().Ref, item, fence, hold); errors.Is(err, stations.ErrBegun) {
		return ErrNotHeld
	} else if err != nil {
		return err
	}
	if err := markStarted(ctx, u, s); err != nil {
		return err
	}
	// A Flight that was queued lost the reason as it started; one that was running keeps it until it is taken off here.
	if deref(s.flight.WaitReason) != flight.WaitGitRef || flight.Status(s.flight.Status) != flight.Running {
		return nil
	}
	_, err := pipelinesdb.New(u.Tx()).SetStepHold(ctx, pipelinesdb.SetStepHoldParams{OrgID: u.Organization(), ID: s.flight.ID})
	if tenancy.IsNoRows(err) {
		return nil
	}
	return err
}

// holdStep has the Flight say why a step of it was read and not begun, and records it when that is news.
func holdStep(ctx context.Context, u *work.Unit, s stepOf, reason string) error {
	_, err := pipelinesdb.New(u.Tx()).SetStepHold(ctx, pipelinesdb.SetStepHoldParams{OrgID: u.Organization(), ID: s.flight.ID, WaitReason: &reason})
	if tenancy.IsNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return u.Record(ctx, entry.Entry{Kind: KindStepHeld, Target: flightTarget(s.flight.ID), Facts: map[string]any{
		"flight": s.flight.ID, "step": s.attempt.Step, "attempt": int64(s.attempt.Attempt), "reason": reason,
	}})
}

// markStarted records that the Station of the unit runs the attempt, and starts the Flight if this is its first step.
func markStarted(ctx context.Context, u *work.Unit, s stepOf) (err error) {
	db := pipelinesdb.New(u.Tx())
	station := u.Actor().Ref
	if _, err = db.StartStepAttempt(ctx, pipelinesdb.StartStepAttemptParams{OrgID: u.Organization(), ID: s.attempt.ID, StationID: &station}); tenancy.IsNoRows(err) {
		return ErrNotHeld
	} else if err != nil {
		return err
	}
	if err = u.Record(ctx, entry.Entry{Kind: KindStepStarted, Target: flightTarget(s.flight.ID), Facts: map[string]any{
		"flight": s.flight.ID, "step": s.attempt.Step, "attempt": int64(s.attempt.Attempt), "station": station,
	}}); err != nil {
		return err
	}
	if _, err = db.StartFlight(ctx, pipelinesdb.StartFlightParams{OrgID: u.Organization(), ID: s.flight.ID}); err != nil && !tenancy.IsNoRows(err) {
		return err
	}
	return nil
}

// refusedByPool ends an attempt whose pool takes the work no more, and says whether it did.
func (f *Flights) refusedByPool(ctx context.Context, u *work.Unit, s stepOf, item uuid.UUID, fence int64) (bool, error) {
	allowed, err := f.mayStillRun(ctx, u, s)
	if err != nil || allowed {
		return false, err
	}
	return true, f.refuseStep(ctx, u, s, item, fence)
}

// mayStillRun says whether the pool the attempt was queued for still takes this pipeline's work, as the Station reads it: what a pool
// serves may have changed since. An attempt an earlier build queued names no pool: its item is on the pipeline's own.
func (f *Flights) mayStillRun(ctx context.Context, u *work.Unit, s stepOf) (bool, error) {
	id := poolOf(s.attempt.PoolID)
	named, _ := s.def.StationOf(s.step())
	own := named == "" || id == poolOf(s.pipe.PoolID)
	if id == uuid.Nil {
		id, own = poolOf(s.pipe.PoolID), true
	}
	pool, there, err := f.units.PoolIn(ctx, u, id)
	if err != nil || !there {
		return false, err
	}
	why, err := f.refusalOf(ctx, u, s.pipe, poolAsk{pool: pool, own: own, event: eventOf(s.flight), read: &s.flight, handOut: true})
	return why == "", err
}

// refuseStep ends an attempt and its item when the pool takes the work no more, and goes on with the Flight.
func (f *Flights) refuseStep(ctx context.Context, u *work.Unit, s stepOf, item uuid.UUID, fence int64) error {
	if _, err := f.units.FinishIn(ctx, u, u.Actor().Ref, item, fence, stations.OutcomeFailed, CodeRefused); err != nil {
		return err
	}
	if _, err := f.failForPool(ctx, u, s.flight, s.attempt, s.step()); err != nil {
		return err
	}
	return f.advance(ctx, u, s.flight, s.pipe, s.def)
}

// holdOf is how long the Station of a step works on when it cannot reach the server: as long as the setting says for a step that nothing runs again
// by itself when its Station is lost, so that an outage of the server or of a line ends no work; and zero, which is the length of a common
// lease, for one that another attempt follows, which waits for that lease, or whose definition says if_disconnected: stop.
func (f *Flights) holdOf(ctx context.Context, u *work.Unit, s stepOf) (time.Duration, error) {
	step := s.step()
	if step.IfDisconnected == definition.IfDisconnectedStop || repeats(step, s.attempt.Attempt, CauseStationLost) {
		return 0, nil
	}
	minutes, err := f.records.settings.Int(ctx, u, SettingSilentStationMinutes)
	return time.Duration(minutes) * time.Minute, err
}

// draftStepWork reads what a step is to run and which of its secrets it is given, by the repository's default branch as Git says it, the
// grants that cover the pipeline, and whether the commit is still on its ref. It changes nothing, so the step can still be left as it was.
func (f *Flights) draftStepWork(ctx context.Context, u *work.Unit, s stepOf) (StepWork, defaultBranch, error) {
	branch, grants, stale, err := f.linkAndGrants(ctx, u, s.pipe)
	if err != nil {
		return StepWork{}, branch, err
	}
	out, err := stepWorkOf(s, branch, grants, u.Slug())
	if err == nil {
		out.Env, err = stepEnv(ctx, u, s, out.Env)
	}
	out.Strict = s.def.StrictOf(s.step())
	withholdStale(&out.Credential, &out.CredentialWithheld, stale)
	if err == nil {
		err = f.recheck(ctx, u, s, &out)
	}
	return out, branch, err
}

// finishStepWork makes what belongs to a step that began: the strictness of its pool, its clone credential and its inputs. When secrets
// were withheld the trail says so.
func (f *Flights) finishStepWork(ctx context.Context, u *work.Unit, s stepOf, item uuid.UUID, fence int64, out StepWork, branch defaultBranch) (StepWork, error) {
	var err error
	if f.units != nil {
		err = f.strictPool(ctx, u, s, &out)
	}
	if err == nil && out.Checkout.Enabled && wantsCloneToken(s.pipe, s.flight, branch.name) {
		if out.CloneToken, err = f.cloneToken(ctx, u, cloneFor{item: item, fence: fence, flight: s.flight.ID}, *s.pipe.RepositoryID); err != nil {
			return StepWork{}, err
		}
	}
	if err == nil {
		out.Inputs, err = inputsOf(ctx, u, s)
	}
	if err != nil || out.SecretsWithheld == "" {
		return out, err
	}
	return out, u.Record(ctx, entry.Entry{Kind: KindSecretWithheld, Target: flightTarget(s.flight.ID), Facts: map[string]any{
		"flight": s.flight.ID, "step": s.attempt.Step, "reason": out.SecretsWithheld, "withheld": int64(len(out.Withheld)), "first": firstWithheld(out.Withheld),
	}})
}

// strictPool makes the step's work strict when the pool it was queued for allows no installs, which is asked as it is handed out.
// A pool that cannot be found allows none.
func (f *Flights) strictPool(ctx context.Context, u *work.Unit, s stepOf, out *StepWork) error {
	id := poolOf(s.attempt.PoolID)
	if id == uuid.Nil {
		id = poolOf(s.pipe.PoolID)
	}
	pool, there, err := f.units.PoolIn(ctx, u, id)
	switch {
	case err != nil:
		return err
	case !there:
		out.Strict = "the pool the step was queued for is gone, so nothing says it allows installs"
		return nil
	case !pool.Strict:
		return nil
	}
	out.Strict = fmt.Sprintf("the pool %q is set to strict steps. To allow installs, someone who manages Stations sets it with setStationPoolInstalls (PUT station-pools/{pool}/installs)", pool.Name)
	return nil
}

// firstWithheld names the first secret reference a step was given none of, for the entry that says so.
func firstWithheld(w []WithheldSecret) string {
	if len(w) == 0 {
		return ""
	}
	return truncate(w[0].Store+"/"+w[0].Key, 256)
}

// WithheldSecret is a secret a step names and was given none of.
type WithheldSecret struct{ Name, Store, Key, Field string }

// linkAndGrants reads what decides what a pipeline is given: the default branch of the repository it is linked to, as the Git module says it
// now, and the grants that can cover it. The branch is empty, and the grants of the repository are left out, for a pipeline linked to
// none, one whose repository the module no longer knows, and one whose address is no longer the repository's own (the repository was
// renamed and the old name taken by another): it is treated as linked to nothing.
func (f *Flights) linkAndGrants(ctx context.Context, u *work.Unit, pr pipelinesdb.PipelinesPipeline) (branch defaultBranch, grants []Grant, stale bool, err error) {
	grants, err = grantsFor(ctx, u, pr)
	if err != nil {
		return defaultBranch{}, nil, false, err
	}
	if pr.RepositoryID == nil || f.records.lookups == nil {
		return defaultBranch{}, grantsOfPipeline(grants), false, nil
	}
	found, ok, err := f.records.lookups.Find(ctx, u, LookupRepository, *pr.RepositoryID)
	if err != nil {
		return defaultBranch{}, nil, false, err
	}
	if !ok || found.Address == "" || !isAddress(pr.RepositoryUrl, found.Address) {
		return defaultBranch{}, grantsOfPipeline(grants), true, nil // stale: the address is not, or no longer, that of the repository the pipeline is linked to
	}
	branch.name = found.DefaultBranch
	if at := found.Attributes[attributeDefaultBranchSet]; at != "" {
		if branch.setAt, err = time.Parse(time.RFC3339Nano, at); err != nil {
			return defaultBranch{}, nil, false, fmt.Errorf("when the default branch was set: %w", err)
		}
	}
	return branch, grants, false, nil
}

// isAddress says whether a pipeline's address is the one the Git module says a repository has, a .git after it or not.
func isAddress(url, address string) bool {
	return address != "" && strings.TrimSuffix(strings.TrimSuffix(url, "/"), ".git") == address
}

// withholdStale takes the clone credential from the work of a pipeline whose address is no longer its repository's own: the address may now
// name another repository, which a credential must not be sent to.
func withholdStale(credential **keys.SecretRef, why *string, stale bool) {
	if stale && *credential != nil {
		*credential, *why = nil, WithheldUnlinked
	}
}

// grantsOfPipeline keeps the grants made to the pipeline itself.
func grantsOfPipeline(grants []Grant) []Grant {
	return slices.DeleteFunc(slices.Clone(grants), func(g Grant) bool { return g.TargetKind != GrantToPipeline })
}

// namedCredential is the credential reference a pipeline names, none when it names none.
func namedCredential(pr pipelinesdb.PipelinesPipeline) (keys.SecretRef, bool) {
	if pr.CredentialStore == nil || pr.CredentialKey == nil {
		return keys.SecretRef{}, false
	}
	return keys.SecretRef{Store: *pr.CredentialStore, Key: *pr.CredentialKey, Field: deref(pr.CredentialField)}, true
}

func stepWorkOf(s stepOf, branch defaultBranch, grants []Grant, org string) (StepWork, error) {
	var step *definition.Step
	for i := range s.def.Steps {
		if s.def.Steps[i].Name == s.attempt.Step {
			step = &s.def.Steps[i]
		}
	}
	if step == nil {
		return StepWork{}, fmt.Errorf("the step %q is not in the definition of its Flight", s.attempt.Step)
	}
	out := StepWork{
		FlightID: s.flight.ID, Step: step.Name, Attempt: int(s.attempt.Attempt), RepositoryURL: s.pipe.RepositoryUrl, Commit: deref(s.flight.Revision),
		Ref: fullRefOf(s.flight), RefKind: refKindOf(s.flight), Event: eventOf(s.flight), SecretRefs: secretRefPatterns(s.pipe, branch.name),
		Checkout: s.def.Checkout, Image: pinnedImage(step.Image, s.attempt.ImagePin), Run: step.Run, Env: step.Env, Secrets: step.Secrets, TimeoutSeconds: step.TimeoutSeconds, Artifacts: step.Artifacts, Outputs: step.Outputs,
		Services: servicesOf(s.def, step), Resources: step.Resources, Tests: s.tests(),
	}
	if step.Member != nil && step.Split != nil {
		out.Split = &PartWork{List: step.Split.List, Part: step.Member.Part, Parts: step.Member.Parts}
	}
	if len(out.Secrets) > 0 {
		out.Secrets, out.SecretsWithheld, out.Withheld = secretsGiven(s, branch, grants, step.Secrets)
		switch out.SecretsWithheld {
		case WithheldNoGrant:
			out.GrantHint = grantHint(org, s.pipe, out.Withheld)
		case WithheldLateGrant:
			out.GrantHint = lateHint(out.Withheld)
		case WithheldLateRef:
			out.GrantHint = lateRefHint
		}
	}
	if ref, named := cloneCredential(s.pipe, s.flight); named {
		if covered(grants, UseGit, ref) {
			out.Credential = &ref // the credential to clone the repository is not one of the step's secrets, and is granted as the use git
		} else {
			out.CredentialWithheld = WithheldNoGrant
		}
	}
	return out, nil
}

// FinishStep is a Station's report of a step item it holds. In one unit it finishes the item, ends the attempt with the digest, the
// exit code and the cause, records it, and goes on with the graph under the Flight's row lock. The same report again answers replayed.
// A report for an attempt that ended already (a cancel reached it first) finishes the item and changes nothing else.
func (f *Flights) FinishStep(ctx context.Context, u *work.Unit, item uuid.UUID, in StepResult) (replayed bool, err error) {
	in.Tests = in.Tests.usable()
	if err = in.check(); err != nil {
		return false, err
	}
	// The Flight is locked before the item, as a cancel does: the two never wait for each other.
	s, err := f.lockReported(ctx, u, item, in)
	if err != nil {
		return false, err
	}
	done, err := f.units.FinishIn(ctx, u, u.Actor().Ref, item, in.Fence, in.Outcome, in.Code)
	if err != nil || done.Replayed {
		return done.Replayed, err
	}
	if err = s.takes(item, u.Actor().Ref, in); err != nil {
		return false, err
	}
	if err = s.takePart(ctx, u, in); err != nil {
		return false, err
	}
	in, outs, err := f.takeOutputs(ctx, u, s, item, in)
	if err != nil {
		return false, err
	}
	v := verdict{}
	if in.Outcome == stations.OutcomeFailed {
		v = judge(s.flight, s.step(), s.attempt.Attempt, in.Code, u.Now(), time.Time{})
	}
	status, ended, err := f.endAttempt(ctx, u, s, item, in, v)
	if err != nil || !ended {
		return false, err
	}
	if err = f.keepBytes(ctx, u, s, item, in, outs); err != nil {
		return false, err
	}
	if err = f.recordFinished(ctx, u, s, in, status, v); err != nil {
		return false, err
	}
	return false, f.follow(ctx, u, s, in.Code, v)
}

// lockReported locks the Flight of the step a Station reports on and loads the step.
func (f *Flights) lockReported(ctx context.Context, u *work.Unit, item uuid.UUID, in StepResult) (stepOf, error) {
	st, err := f.units.StateIn(ctx, u, item)
	if err != nil {
		return stepOf{}, err
	}
	if st.Kind != KindStepItem {
		return stepOf{}, ErrNotHeld
	}
	if in.Tests != nil && len(in.Tests.Unsuccessful) > 0 && f.sealer != nil {
		if err = f.sealer.WarmIn(ctx, u); err != nil { // before the lock: the messages of the tests are sealed under it
			return stepOf{}, err
		}
	}
	return loadStep(ctx, u, st.Subject)
}

// takes says whether the attempt takes the report of a Station for an item. A failure may come before the read (the Station could not start the
// step); a success only from the Station that read it; and only a step of a Flight that was canceled was stopped.
func (s stepOf) takes(item, station uuid.UUID, in StepResult) error {
	switch {
	case !s.heldBy(item, station) && (in.Outcome != stations.OutcomeFailed || !s.readable(item)):
		return ErrNotHeld
	case in.Code == CodeCanceled && !s.flight.IsCancelRequested:
		return refuse(ErrInvalid, "nobody canceled the Flight of this step")
	}
	return nil
}

// recordFinished writes the entry of an attempt a Station finished, and says on the Flight when its repository could not be read or its
// log was not kept.
func (f *Flights) recordFinished(ctx context.Context, u *work.Unit, s stepOf, in StepResult, status string, v verdict) error {
	facts, err := finishedFacts(ctx, u, s, in, status)
	if err != nil {
		return err
	}
	facts["failure_allowed"] = v.allowed
	if err = u.Record(ctx, entry.Entry{Kind: KindStepFinished, Target: flightTarget(s.flight.ID), Facts: facts}); err != nil {
		return err
	}
	return f.noteProblems(ctx, u, s, in)
}

// endAttempt ends the attempt as the Station reported it and says the status it has now. ended is false for an attempt that had ended
// already (a cancel reached it first): nothing else changes, and what the Station wrote for it is let go of.
func (f *Flights) endAttempt(ctx context.Context, u *work.Unit, s stepOf, item uuid.UUID, in StepResult, v verdict) (status string, ended bool, err error) {
	params := finishParams(u.Organization(), s.attempt.ID, in)
	params.IsFailureAllowed, params.AfterFailure = v.allowed, orNil(v.after)
	if _, err = pipelinesdb.New(u.Tx()).FinishStepAttempt(ctx, params); err == nil {
		return params.Status, true, nil
	}
	switch {
	case tenancy.IsNoRows(err) && flight.StepStatus(s.attempt.Status).Final():
		return "", false, f.letGoOf(ctx, u, item, s.attempt)
	case tenancy.IsNoRows(err):
		return "", false, refuse(ErrNotHeld, "a step that was never read cannot have succeeded")
	}
	return "", false, err
}

// finishParams is how a Station's report ends the attempt: the status the outcome gives, the cause when it failed, the digest and the exit code.
func finishParams(org, attempt uuid.UUID, in StepResult) pipelinesdb.FinishStepAttemptParams {
	params := pipelinesdb.FinishStepAttemptParams{OrgID: org, ID: attempt, Status: string(flight.StepSucceeded)}
	if in.Outcome == stations.OutcomeFailed {
		params.Status = string(flight.StepFailed)
		params.Cause = &in.Code
	}
	if in.Code == CodeCanceled {
		params.Status, params.Cause = string(flight.StepCanceled), nil // the Flight says who canceled it and why
	}
	if in.ImageDigest != "" {
		params.ImageReference = &in.ImageDigest
	}
	if in.ExitCode != nil {
		params.ExitCode.Int32, params.ExitCode.Valid = clampInt32(int64(*in.ExitCode)), true
	}
	return params
}

// finishedFacts are the facts of the entry of a step attempt that a Station finished: what stepFinishedFacts says, and how much it kept of
// its log and how many artifacts. They are read from the row after the bytes were noted, so the entry holds what the module holds.
func finishedFacts(ctx context.Context, u *work.Unit, s stepOf, in StepResult, status string) (map[string]any, error) {
	facts := stepFinishedFacts(s, in, status)
	row, err := pipelinesdb.New(u.Tx()).GetStepAttempt(ctx, pipelinesdb.GetStepAttemptParams{OrgID: u.Organization(), ID: s.attempt.ID})
	if err != nil {
		return nil, err
	}
	facts["artifacts"] = int64(row.ArtifactCount.Int32)
	if row.LogBytes.Valid {
		facts["log_bytes"] = row.LogBytes.Int64
	}
	return facts, nil
}

func stepFinishedFacts(s stepOf, in StepResult, status string) map[string]any {
	facts := map[string]any{"flight": s.flight.ID, "step": s.attempt.Step, "attempt": int64(s.attempt.Attempt), "status": status, "cause": "", "image_digest": in.ImageDigest}
	if status == string(flight.StepFailed) {
		facts["cause"] = in.Code
	}
	if status == string(flight.StepCanceled) {
		facts["cause"] = deref(s.flight.CancelCause)
	}
	if in.ExitCode != nil {
		facts["exit_code"] = int64(*in.ExitCode)
	}
	return facts
}

// secretsGiven decides which of a step's secrets it is given: none in a Flight for a pull request, whatever its ref and the patterns are, as
// what kind of run it is comes before every other question; none when the pipeline file was read where its secrets may not be used (the
// ref rule: unlinked, ref_not_allowed), and otherwise those a grant covers for the pipeline that was made before what the Flight runs was asked
// for; the others are withheld with no_grant, or with granted_after_start when only later grants cover them. It answers what was given, why
// anything was withheld, and what was.
func secretsGiven(s stepOf, branch defaultBranch, grants []Grant, named map[string]keys.SecretRef) (map[string]keys.SecretRef, string, []WithheldSecret) {
	why := secretsWithheldFor(s.pipe, s.flight, branch)
	given := map[string]keys.SecretRef{}
	var withheld, late []WithheldSecret
	inTime := grantedBefore(grants, askedAt(s.flight))
	for _, name := range slices.Sorted(maps.Keys(named)) {
		ref := named[name]
		if why != "" || !covered(grants, UseSecret, ref) {
			withheld = append(withheld, WithheldSecret{Name: name, Store: ref.Store, Key: ref.Key, Field: ref.Field})
			continue
		}
		if !covered(inTime, UseSecret, ref) {
			late = append(late, WithheldSecret{Name: name, Store: ref.Store, Key: ref.Key, Field: ref.Field})
			continue
		}
		given[name] = ref
	}
	switch {
	case why != "":
	case len(withheld) > 0:
		why = WithheldNoGrant
	case len(late) > 0:
		why = WithheldLateGrant
	}
	withheld = append(withheld, late...)
	if len(given) == 0 {
		given = nil
	}
	return given, why, withheld
}

// lateRefHint says, for a step that was given no secret because its ref, or the source of its pipeline, was allowed too late, what to do.
const lateRefHint = "The ref of this Flight, or where the pipeline reads from, was allowed to use the secrets after what this Flight runs was asked for, so they are not given to it: the person who allowed it had not seen this run. Start a new Flight, or have a person who is signed in run this one again; a repeat by a token or an agent is given none."

// lateHint says, for a step that was given no secret because it was granted too late for its Flight, what to do.
func lateHint(withheld []WithheldSecret) string {
	if len(withheld) == 0 {
		return ""
	}
	return fmt.Sprintf("The secret %s/%s was granted after what this Flight runs was asked for, so it is not given to it: the person who granted it had not seen this run. Start a new Flight, or have a person who is signed in run this one again; a repeat by a token or an agent is given none.",
		withheld[0].Store, withheld[0].Key)
}

// grantHint says, for a step that was given no secret for want of a grant, exactly which grant is missing and how to make it.
func grantHint(org string, pr pipelinesdb.PipelinesPipeline, withheld []WithheldSecret) string {
	if len(withheld) == 0 {
		return ""
	}
	w := withheld[0]
	return fmt.Sprintf("No grant covers the secret %s/%s for the pipeline %s. A member who holds secrets.grant (an owner or a maintainer) grants it with POST /v1/organizations/%s/secret-grants, naming the store %q, the key %q, the pipeline %s as the target, and what it reads: the repository_url %s and the definition_path %s.",
		w.Store, w.Key, pr.Name, org, w.Store, w.Key, pr.ID, pr.RepositoryUrl, pr.DefinitionPath)
}
