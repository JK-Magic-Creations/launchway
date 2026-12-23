package pipelines

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/definition"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/plan"
)

// A Flight that ended can run again. The repeat is a Flight of its own, with its own number, its own starter and its own limits, for the same
// ref, commit, definition and event as the first. It may run a part of the steps: the rest are taken over from the first, which means that
// the repeat shows how they ended, their log and their artifacts, and does not run them. What a repeat never gets is more trust than the
// ref has now: a commit that is no longer in the history of its branch or tag runs without secrets.

// ErrCannotRerun means the Flight, or a part of it, cannot run again as it was asked; the detail says why and what to do.
var ErrCannotRerun = errors.New("pipelines: the Flight cannot run again so")

// ErrGitSilent means the Git module could not say whether the commit is still on the ref, which decides about the secrets.
var ErrGitSilent = errors.New("pipelines: the Git server did not say whether the commit is still on the ref")

// ErrUpgrading means that servers of an older release may still run, which would give a repeat what this one keeps from it.
var ErrUpgrading = errors.New("pipelines: the upgrade of this installation is not finished")

// RerunsReady is the last removing migration of running a Flight again. Until it is recorded a server of the older build may answer the
// Stations, and that one does not know that a repeat can be kept from its secrets, nor the image a step must run in.
const RerunsReady = "contract_validate_reruns"

// ledger says which migrations of the module the database has had (module.Kit.Migrated).
type ledger interface {
	Migrated(ctx context.Context, u *work.Unit, name string) (bool, error)
}

// WithLedger gives the work on Flights its way to the ledger of the module's migrations and answers it. Without one no Flight is repeated.
func (f *Flights) WithLedger(l ledger) *Flights {
	f.ledger = l
	return f
}

// stopped says whether a removing migration is recorded: those run once the servers of the build before it have stopped.
func (f *Flights) stopped(ctx context.Context, u *work.Unit, marker string) (bool, error) {
	if f.ledger == nil {
		return false, nil
	}
	return f.ledger.Migrated(ctx, u, marker)
}

// olderBuildsGone refuses until the removing migrations of running a Flight again are recorded.
func (f *Flights) olderBuildsGone(ctx context.Context, u *work.Unit) error {
	gone, err := f.stopped(ctx, u, RerunsReady)
	if err == nil && !gone {
		return refuse(ErrUpgrading, "the upgrade of this installation is not finished: a Flight can be run again once the operator of this installation has run the removing migrations, which nothing runs by itself: after the rollout, when no server of the older release is left, `server migrate -removing -older-builds-stopped`, or an upgrade of the chart with migrate.removing.run. Until then start a new Flight on the ref")
	}
	return err
}

// LookupCommitOnRef is the lookup of the Git module that says whether a ref holds a commit now. Its key is the id of the repository, the
// commit and the full name of the ref, with a space between them.
const LookupCommitOnRef = "git.commit_on_ref"

// WithheldCommit says that the Flight repeats another, and that its commit is no longer in the history of the ref it ran for.
const WithheldCommit = "commit_not_on_ref"

// rerunsShown is how many repeats of a Flight it names.
const rerunsShown = 20

// RerunSelection says what of a Flight runs again: every step when it is empty, the steps that failed or were canceled, or the steps named;
// the steps that need one of those run with it.
type RerunSelection struct {
	Failed bool
	Steps  []string
	// DivideAgain deals the items of the divided steps anew, by the times known now. Without it the repeat keeps the division of the first
	// Flight. It is refused when a part of such a step is taken over, as an item of that part could then be left out.
	DivideAgain bool
}

func (s RerunSelection) all() bool { return !s.Failed && len(s.Steps) == 0 }

// FlightRef names another Flight of the same pipeline.
type FlightRef struct {
	ID     uuid.UUID
	Number int64
}

// TakenStep is a step a repeat does not run, how it ended and the Flight it ran in.
type TakenStep struct {
	Step   string
	Status flight.StepStatus
	From   FlightRef
}

// RerunPlan is what a repeat would do.
type RerunPlan struct {
	Of FlightRef
	// Runs are the steps that run again and Taken those that are taken over, each in the order of the definition. Both are empty when
	// ReadsDefinition is set: the first Flight ended before it had steps, so a Station reads the definition again, at the same commit.
	Runs            []string
	Taken           []TakenStep
	ReadsDefinition bool
	// Notes say in words what a person should know before the repeat is started, such as a step that ended with 0 after it was asked to stop.
	Notes []string
	// SecretsWithheld is why no step would be given a secret, or empty.
	SecretsWithheld string
}

// rerun is a repeat that was worked out: what the plan says and what the start needs.
type rerun struct {
	RerunPlan
	first pipelinesdb.PipelinesFlight
	def   *definition.Definition
	taken map[string]uuid.UUID
	pins  map[string]string
	again bool
}

// PlanRerun says what Rerun would do with the same selection, or refuses as it would. It changes nothing.
func (f *Flights) PlanRerun(ctx context.Context, u *work.Unit, id uuid.UUID, sel RerunSelection) (RerunPlan, error) {
	if err := f.olderBuildsGone(ctx, u); err != nil {
		return RerunPlan{}, err
	}
	first, pr, err := firstOf(ctx, u, id, false)
	if err != nil {
		return RerunPlan{}, err
	}
	if err = f.refuseRerunPool(ctx, u, first, pr); err != nil {
		return RerunPlan{}, err
	}
	r, err := f.workOut(ctx, u, first, pr, sel)
	if err != nil {
		return r.RerunPlan, err
	}
	notes, err := f.poolNotes(ctx, u, r)
	r.Notes = append(r.Notes, notes...)
	return r.RerunPlan, err
}

// poolNotes warns of the steps of a repeat whose pool takes their work no more, as what a pool serves may have changed since the Flight
// that is repeated.
func (f *Flights) poolNotes(ctx context.Context, u *work.Unit, r rerun) ([]string, error) {
	if f.units == nil || r.def == nil {
		return nil, nil
	}
	pr, err := pipelinesdb.New(u.Tx()).GetPipelineByID(ctx, pipelinesdb.GetPipelineByIDParams{OrgID: u.Organization(), ID: r.first.PipelineID})
	if err != nil {
		return nil, notFound(err)
	}
	var out []string
	for _, name := range r.Runs {
		at, err := f.placeStep(ctx, u, r.first, pr, r.def, stepNamed(r.def, name))
		if err != nil {
			return nil, err
		}
		if at.refusal != "" {
			out = append(out, fmt.Sprintf("The step %q would fail: %s.", name, at.refusal))
		}
	}
	return out, nil
}

// Rerun starts a Flight that repeats one that ended, for the actor of the unit, and records it.
func (f *Flights) Rerun(ctx context.Context, u *work.Unit, id uuid.UUID, sel RerunSelection) (Flight, error) {
	if !mayStart(u.Actor().Kind) {
		return Flight{}, refuse(ErrInvalid, "only a person, a service account, an agent, the system or an operator starts a Flight")
	}
	if err := f.olderBuildsGone(ctx, u); err != nil {
		return Flight{}, err
	}
	first, pr, err := firstOf(ctx, u, id, true)
	if err != nil {
		return Flight{}, err
	}
	if f.units == nil {
		return Flight{}, ErrNoQueue
	}
	if err = f.refuseRerunPool(ctx, u, first, pr); err != nil {
		return Flight{}, err
	}
	// The Git module is asked here, before the number is taken: other starts of the pipeline do not wait for its answer.
	r, err := f.workOut(ctx, u, first, pr, sel)
	if err != nil {
		return Flight{}, err
	}
	hours, number, err := f.admit(ctx, u, pr.ID)
	if err != nil {
		return Flight{}, err
	}
	return f.beginRerun(ctx, u, pr, r, number, hours)
}

// refuseRerunPool refuses a repeat whose pipeline's own pool takes no such work.
func (f *Flights) refuseRerunPool(ctx context.Context, u *work.Unit, first pipelinesdb.PipelinesFlight, pr pipelinesdb.PipelinesPipeline) error {
	read := &first
	if first.DefinitionID == nil {
		read = nil // the repeat reads its definition anew
	}
	why, err := f.ownPoolRefusal(ctx, u, pr, eventOf(first), read)
	if err != nil || why == "" {
		return err
	}
	return refuse(ErrNoPool, why)
}

// firstOf finds the Flight to repeat and its pipeline, which hold is set to keep from a change until the unit ends, and refuses what cannot
// run again whatever is chosen.
func firstOf(ctx context.Context, u *work.Unit, id uuid.UUID, hold bool) (first pipelinesdb.PipelinesFlight, pr pipelinesdb.PipelinesPipeline, err error) {
	db := pipelinesdb.New(u.Tx())
	if first, err = db.GetFlight(ctx, pipelinesdb.GetFlightParams{OrgID: u.Organization(), ID: id}); err != nil {
		return first, pr, notFound(err)
	}
	if hold {
		pr, err = db.LockLiveShared(ctx, pipelinesdb.LockLiveSharedParams{OrgID: u.Organization(), ID: first.PipelineID})
	} else {
		pr, err = db.GetPipelineByID(ctx, pipelinesdb.GetPipelineByIDParams{OrgID: u.Organization(), ID: first.PipelineID})
	}
	switch {
	case tenancy.IsNoRows(err) || err == nil && (pr.IsArchived || pr.State != "live"):
		return first, pr, refuse(ErrCannotRerun, "the pipeline is archived or in the trash: bring it back first")
	case err != nil:
		return first, pr, err
	case poolOf(pr.PoolID) == uuid.Nil:
		return first, pr, refuse(ErrNoPool, "the pipeline names no pool of Stations: name one in the pipeline before starting a Flight")
	case !flight.Status(first.Status).Final():
		return first, pr, refuse(ErrCannotRerun, fmt.Sprintf("Flight %d has not ended: wait for its end or cancel it", first.Number))
	case deref(first.Cause) == CauseNotTriggered:
		return first, pr, refuse(ErrCannotRerun, fmt.Sprintf("Flight %d ran nothing, because its definition does not want the push: start a new Flight on %s", first.Number, first.Ref))
	case commitOf(first) == "":
		return first, pr, refuse(ErrCannotRerun, fmt.Sprintf("Flight %d ended before its commit was known, so there is nothing to repeat: start a new Flight on %s", first.Number, first.Ref))
	}
	return first, pr, nil
}

// commitOf is the commit a Flight ran at: the one a Station read, or the one the push or the person who started it named.
func commitOf(fl pipelinesdb.PipelinesFlight) string {
	switch {
	case fl.Revision != nil:
		return *fl.Revision
	case fl.TriggerCommit != nil:
		return *fl.TriggerCommit
	case fullCommit(fl.Ref):
		return fl.Ref
	}
	return ""
}

// workOut decides a repeat: which steps run and which are taken over, and whether it is given secrets.
func (f *Flights) workOut(ctx context.Context, u *work.Unit, first pipelinesdb.PipelinesFlight, pr pipelinesdb.PipelinesPipeline, sel RerunSelection) (rerun, error) {
	r := rerun{RerunPlan: RerunPlan{Of: FlightRef{ID: first.ID, Number: first.Number}}, first: first, again: sel.DivideAgain, taken: map[string]uuid.UUID{}, pins: map[string]string{}}
	var err error
	switch {
	case first.DefinitionID != nil:
		if err = f.chooseSteps(ctx, u, &r, sel); err != nil {
			return r, err
		}
	case sel.all():
		r.ReadsDefinition = true
	default:
		return r, refuse(ErrCannotRerun, fmt.Sprintf("Flight %d ended before it had steps: run all of it again", first.Number))
	}
	r.SecretsWithheld, err = f.secretsOfRerun(ctx, u, pr, r)
	return r, err
}

// chooseSteps works out the steps of a repeat from the attempts of the first Flight.
func (f *Flights) chooseSteps(ctx context.Context, u *work.Unit, r *rerun, sel RerunSelection) error {
	var err error
	if r.def, err = definitionOf(ctx, u, *r.first.DefinitionID); err != nil {
		return err
	}
	rows, err := pipelinesdb.New(u.Tx()).LatestAttempts(ctx, pipelinesdb.LatestAttemptsParams{OrgID: u.Organization(), FlightID: r.first.ID})
	if err != nil {
		return err
	}
	g := newGraph(r.def, rows)
	runs, err := g.chosen(r.first.Number, sel)
	if err != nil {
		return err
	}
	for _, s := range r.def.Steps {
		a := g.row[s.Name]
		if runs[s.Name] {
			r.Runs = append(r.Runs, s.Name)
			if pin := pinOf(a); pin != "" {
				r.pins[s.Name] = pin
			}
			if stoppedWithZero(a) {
				r.Notes = append(r.Notes, fmt.Sprintf("The step %q ended with 0 after it was asked to stop, which does not say that its work was done: it runs again. If you know that it was done, name the steps to run without it.", a.Step))
			}
			continue
		}
		if err = f.takeable(ctx, u, r.first.Number, a); err != nil {
			return err
		}
		if stoppedWithZero(a) {
			r.Notes = append(r.Notes, fmt.Sprintf("The step %q ended with 0 after it was asked to stop, which does not say that its work was done. It is taken over as done, because the steps to run were named without it.", a.Step))
		}
		from := r.Of
		if a.TakenFrom != nil {
			from = FlightRef{ID: *a.TakenFrom, Number: a.TakenFromNumber.Int64}
		}
		if s.Member != nil && sel.DivideAgain {
			return refuse(ErrCannotRerun, fmt.Sprintf("the step %q is not divided again while its part %d is taken over from Flight %d: run the whole step, or keep the division", s.Member.Of, s.Member.Part, r.first.Number))
		}
		r.Taken, r.taken[s.Name] = append(r.Taken, TakenStep{Step: s.Name, Status: flight.StepStatus(a.Status), From: from}), a.ID
	}
	return nil
}

// definitionOf reads the definition a Flight was planned from.
func definitionOf(ctx context.Context, u *work.Unit, id uuid.UUID) (*definition.Definition, error) {
	row, err := pipelinesdb.New(u.Tx()).GetDefinition(ctx, pipelinesdb.GetDefinitionParams{OrgID: u.Organization(), ID: id})
	if err != nil {
		return nil, fmt.Errorf("the definition of a Flight: %w", err)
	}
	def, err := definition.Decode(row.Body)
	if err != nil {
		return nil, fmt.Errorf("the definition of a Flight: %w", err)
	}
	return def, nil
}

// pinOf is the digest of the image an attempt ran in, or was to run in.
func pinOf(a pipelinesdb.PipelinesStepAttempt) string {
	if a.ImageReference != nil {
		return *a.ImageReference
	}
	return deref(a.ImagePin)
}

// chosen is the steps a selection runs again: those it names and every step that needs one of them, however far.
func (g *graph) chosen(number int64, sel RerunSelection) (map[string]bool, error) {
	var todo []string
	switch {
	case sel.Failed && len(sel.Steps) > 0:
		return nil, refuse(ErrInvalid, "choose the failed steps or name steps, not both")
	case sel.Failed:
		for name, s := range g.result {
			if s.Status == flight.StepFailed && !s.AllowedFailure || s.Status == flight.StepCanceled {
				todo = append(todo, name)
			}
		}
		if len(todo) == 0 {
			return nil, refuse(ErrCannotRerun, fmt.Sprintf("no step of Flight %d failed or was canceled: name the steps to run again, or run all of it", number))
		}
	case len(sel.Steps) > 0:
		for _, name := range sel.Steps {
			named := g.named(name)
			if len(named) == 0 {
				return nil, refuse(ErrInvalid, fmt.Sprintf("Flight %d has no step %q", number, truncate(name, 100)))
			}
			todo = append(todo, named...)
		}
	default:
		for name := range g.step {
			todo = append(todo, name)
		}
	}
	runs := map[string]bool{}
	for len(todo) > 0 {
		name := todo[0]
		todo = todo[1:]
		if !runs[name] {
			runs[name] = true
			todo = append(todo, g.dependents[name]...)
		}
	}
	return runs, nil
}

// named are the steps a name stands for: the step, or for a step that is divided all of its parts.
func (g *graph) named(name string) []string {
	if _, ok := g.step[name]; ok {
		return []string{name}
	}
	var parts []string
	for _, n := range g.order {
		if m := g.step[n].Member; m != nil && m.Of == name {
			parts = append(parts, n)
		}
	}
	return parts
}

// stoppedWithZero says whether an attempt was asked to stop, by a cancel or at its timeout, and then ended with 0. Many tools end so without
// having finished, so it did not succeed; only a person can know that it did.
func stoppedWithZero(a pipelinesdb.PipelinesStepAttempt) bool {
	return a.FailureAllowedAt == nil && a.ExitCode.Valid && a.ExitCode.Int32 == 0 && (flight.StepStatus(a.Status) == flight.StepCanceled || flight.StepStatus(a.Status) == flight.StepFailed && deref(a.Cause) == CodeTimeout)
}

// takeable refuses to take over an attempt whose end a repeat cannot stand on: it neither succeeded nor was skipped nor failed
// with the leave of its definition, or an artifact of it is
// gone. What a skipped step needs is taken over too, so it would be skipped again. An attempt that ended with 0 after it was asked to stop is
// only here when a person named the steps to run and left it out: the failed steps include it. When steps can wait for an approval, an approval must never be
// taken over here: it was given for the Flight it was asked in, and a repeat asks again.
func (f *Flights) takeable(ctx context.Context, u *work.Unit, number int64, a pipelinesdb.PipelinesStepAttempt) error {
	if s := flight.StepStatus(a.Status); s != flight.StepSucceeded && s != flight.StepSkipped && a.FailureAllowedAt == nil && !stoppedWithZero(a) {
		how := "failed"
		if s == flight.StepCanceled {
			how = "was canceled"
		}
		return refuse(ErrCannotRerun, fmt.Sprintf("the step %q %s in Flight %d and is not among the steps to run again: add it, or run the failed steps", a.Step, how, number))
	}
	if f.blobs == nil {
		return nil
	}
	if err := f.outputsKept(ctx, u, a); err != nil || a.ArtifactCount.Int32 == 0 {
		return err
	}
	kept, err := pipelinesdb.New(u.Tx()).ArtifactsOfAttempt(ctx, pipelinesdb.ArtifactsOfAttemptParams{OrgID: u.Organization(), AttemptID: a.ID})
	if err != nil {
		return err
	}
	for _, x := range kept {
		_, err = f.blobs.Read(ctx, u, x.ObjectID)
		if errors.Is(err, blob.ErrNotFound) || module.IsQuarantined(err) {
			return refuse(ErrCannotRerun, fmt.Sprintf("the artifact %q of the step %q is no longer kept: add the step to those to run again", x.Name, a.Step))
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// secretsOfRerun decides, when a repeat starts, whether its steps are kept from their secrets whatever the ref rule and the grants say: the
// commit must be in the history of the ref now. Whether the ref is one the secrets may be used on is asked for each step, as for any
// Flight. A repeat that cannot be decided is not started.
func (f *Flights) secretsOfRerun(ctx context.Context, u *work.Unit, pr pipelinesdb.PipelinesPipeline, r rerun) (string, error) {
	if isForPull(r.first) {
		return WithheldPull, nil
	}
	if r.def != nil && !slices.ContainsFunc(r.def.Steps, func(s definition.Step) bool { return len(s.Secrets) > 0 && !r.isTaken(s.Name) }) {
		return "", nil // no step that runs asks for one
	}
	ref := fullRefOf(r.first)
	switch {
	case pr.RepositoryID == nil || f.records.lookups == nil:
		return WithheldUnlinked, nil
	case !strings.HasPrefix(ref, "refs/"):
		return WithheldRef, nil
	}
	return f.gone(ctx, u, *pr.RepositoryID, commitOf(r.first), ref)
}

// gone is WithheldCommit when a ref of a repository no longer holds a commit, and empty when it does. It is one short question to the Git
// module, which is an error when it is not answered.
func (f *Flights) gone(ctx context.Context, u *work.Unit, repository uuid.UUID, commit, ref string) (string, error) {
	_, ok, err := f.records.lookups.FindByKey(ctx, u, LookupCommitOnRef, repository.String()+" "+commit+" "+ref)
	switch {
	case err != nil:
		return "", fmt.Errorf("%w: %w", ErrGitSilent, err)
	case !ok:
		return WithheldCommit, nil
	}
	return "", nil
}

// recheck asks again whether the commit is on its ref when a step is about to be given secrets, and takes them out of its work when it is not. It
// asks for a repeat of a Flight, and for a repeated attempt of any: hours can lie between the start of a Flight and either.
func (f *Flights) recheck(ctx context.Context, u *work.Unit, s stepOf, out *StepWork) error {
	if s.flight.RerunOf == nil && s.attempt.Attempt == 1 || len(out.Secrets) == 0 || s.pipe.RepositoryID == nil {
		return nil
	}
	if f.records.lookups == nil {
		return ErrGitSilent
	}
	why, err := f.gone(ctx, u, *s.pipe.RepositoryID, commitOf(s.flight), fullRefOf(s.flight))
	if err != nil || why == "" {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(out.Secrets)) {
		ref := out.Secrets[name]
		out.Withheld = append(out.Withheld, WithheldSecret{Name: name, Store: ref.Store, Key: ref.Key, Field: ref.Field})
	}
	out.Secrets, out.SecretsWithheld, out.GrantHint = nil, why, ""
	return nil
}

func (r rerun) isTaken(step string) bool { _, ok := r.taken[step]; return ok }

// beginRerun makes the Flight that was worked out and records it. With a definition its steps are made at once and the first are queued;
// without one a Station reads the definition, as for any Flight.
func (f *Flights) beginRerun(ctx context.Context, u *work.Unit, pr pipelinesdb.PipelinesPipeline, r rerun, number, hours int64) (Flight, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return Flight{}, err
	}
	by, wait := u.Actor(), flight.WaitNoStation
	params := pipelinesdb.InsertRerunParams{
		OrgID: u.Organization(), ID: id, FirstID: r.first.ID, Number: number, Event: eventOf(r.first), StartedByKind: string(by.Kind), StartedBy: by.Ref,
		DeadlineAt: u.Now().Add(time.Duration(hours) * time.Hour), InPerson: by.InPerson(),
	}
	if r.ReadsDefinition {
		wait = flight.WaitDefinitionPending
		item, qerr := f.queueRead(ctx, u, *pr.PoolID, id)
		if qerr != nil {
			return Flight{}, qerr
		}
		params.PlanItemID = &item
	}
	params.WaitReason = &wait
	if r.SecretsWithheld != "" {
		params.SecretsWithheld = &r.SecretsWithheld
	}
	fl, err := pipelinesdb.New(u.Tx()).InsertRerun(ctx, params)
	if err != nil {
		return Flight{}, notFound(err)
	}
	if err = repeatsPull(ctx, u, fl.ID, r.first); err != nil {
		return Flight{}, err
	}
	if err = pipelinesdb.New(u.Tx()).CopyFlightInputs(ctx, pipelinesdb.CopyFlightInputsParams{OrgID: u.Organization(), ID: fl.ID, SourceID: r.first.ID}); err != nil {
		return Flight{}, err
	}
	if err = f.records.report(ctx, u, fl, ""); err != nil {
		return Flight{}, err
	}
	if err = f.watch(ctx, u, JobDeadline, fl.ID, fl.DeadlineAt); err != nil {
		return Flight{}, err
	}
	if err = u.Record(ctx, entry.Entry{Kind: KindFlightStarted, Target: flightTarget(id), Facts: map[string]any{
		"flight": id, "pipeline": pr.ID, "number": number, "ref": fl.Ref, "rerun_of": r.first.ID, "taken_over": int64(len(r.Taken)), "secrets_withheld": r.SecretsWithheld,
	}}); err != nil {
		return Flight{}, err
	}
	if err = f.reportPull(ctx, u, fl, checkPending); err != nil {
		return Flight{}, err
	}
	if r.ReadsDefinition {
		out, ferr := flightOf(ctx, u, fl)
		if ferr != nil {
			return Flight{}, ferr
		}
		return out, withInputs(ctx, u, &out)
	}
	if err = f.stepsOfRerun(ctx, u, fl, pr, r); err != nil {
		return Flight{}, err
	}
	return f.GetFlight(ctx, u, id)
}

// stepsOfRerun makes the steps of a repeat that has its definition, and queues the first.
func (f *Flights) stepsOfRerun(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, pr pipelinesdb.PipelinesPipeline, r rerun) error {
	p, err := plan.Manual(r.def)
	if err != nil {
		return fmt.Errorf("planning the definition of a Flight again: %w", err)
	}
	if err = f.makeSteps(ctx, u, fl, p, r.taken, r.pins); err != nil {
		return err
	}
	if !r.again {
		if err = takeOverSplits(ctx, u, fl.ID, r.first.ID); err != nil {
			return err
		}
	}
	return f.advance(ctx, u, fl, pr, r.def)
}

// takeOver makes the attempt of a repeat that shows how a step ended in an earlier Flight, with its log, its artifacts and its tests.
func takeOver(ctx context.Context, u *work.Unit, id, flightID, source uuid.UUID) error {
	db := pipelinesdb.New(u.Tx())
	if _, err := db.TakeOverStep(ctx, pipelinesdb.TakeOverStepParams{OrgID: u.Organization(), ID: id, FlightID: flightID, SourceID: source}); err != nil {
		return notFound(err)
	}
	kept, err := db.ArtifactsOfAttempt(ctx, pipelinesdb.ArtifactsOfAttemptParams{OrgID: u.Organization(), AttemptID: source})
	if err != nil {
		return err
	}
	for _, x := range kept {
		shown, ierr := uuid.NewV7()
		if ierr != nil {
			return ierr
		}
		if _, err = db.TakeOverArtifact(ctx, pipelinesdb.TakeOverArtifactParams{OrgID: u.Organization(), ID: shown, AttemptID: id, SourceID: source, Name: x.Name}); err != nil {
			return err
		}
	}
	if err = takeOverOutputs(ctx, u, id, source); err != nil {
		return err
	}
	shown, err := uuid.NewV7()
	if err != nil {
		return err
	}
	_, err = db.TakeOverTests(ctx, pipelinesdb.TakeOverTestsParams{OrgID: u.Organization(), ID: shown, AttemptID: id, SourceID: source})
	return err
}

// RerunsOf names the Flights that repeat a Flight, newest first, at most rerunsShown of them.
func (*Flights) RerunsOf(ctx context.Context, u *work.Unit, id uuid.UUID) ([]FlightRef, error) {
	rows, err := pipelinesdb.New(u.Tx()).RerunsOf(ctx, pipelinesdb.RerunsOfParams{OrgID: u.Organization(), FirstID: id, Most: rerunsShown})
	out := make([]FlightRef, 0, len(rows))
	for _, r := range rows {
		out = append(out, FlightRef{ID: r.ID, Number: r.Number})
	}
	return out, err
}

// pinnedImage is an image as a step is given it: the one of the definition, or that image at the digest the step ran in before.
func pinnedImage(img definition.Image, pin *string) definition.Image {
	if pin == nil || img.Pinned || img.Digest != "" {
		return img
	}
	img.Ref = strings.TrimSuffix(img.Ref, ":"+img.Tag) + "@" + *pin
	img.Digest, img.Pinned = *pin, true
	return img
}
