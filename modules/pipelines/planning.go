package pipelines

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/keys"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/definition"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/plan"
)

// Planning turns the file a Station read into steps. A Station reads the definition file at the Flight's ref in the repository and
// reports the commit and the text of the file; this module checks the text (the server never reaches the repository), keeps it by its
// hash, writes a row for each step and queues the steps that need nothing. Everything one result changes is written in one unit of
// work, or nothing is.

// The kinds of Station work, of entry and of job that planning adds.
const (
	// KindStepItem is the kind of Station work that runs one attempt of a step. The module queues it; its Station routes are the next slice.
	KindStepItem = "pipelines.step"
	// KindFlightPlanned is the entry of a Flight whose definition was read and whose steps were made.
	KindFlightPlanned entry.Kind = "pipelines.flight_planned"
	// KindFlightFinished is the entry of a Flight that ended.
	KindFlightFinished entry.Kind = "pipelines.flight_finished"
	// KindStepFinished is the entry of a step attempt that ended: by a Station's report, or because its condition could not be decided.
	KindStepFinished entry.Kind = "pipelines.step_finished"
	// KindStepLost is the entry of a step attempt the queue lost: no Station finished it within its attempts.
	KindStepLost entry.Kind = "pipelines.step_lost"
	// JobPlanLost and JobStepLost are the jobs the queue's loss of an item of each kind is handed to (the kinds' OnLost).
	JobPlanLost = "pipelines.plan_lost"
	JobStepLost = "pipelines.step_lost"
)

// The causes a Flight or a step attempt ends failed with when no step ran to a failure of its own.
const (
	// CauseDefinitionInvalid: the definition is not there, may not be read or could not be planned. A Git server that does not answer is
	// CauseGitUnreachable.
	CauseDefinitionInvalid = "definition_invalid"
	// CauseStationLost: no Station finished the work within its attempts.
	CauseStationLost = "station_lost"
	// CauseStationRevoked: the Station that ran the step was revoked before it reported.
	CauseStationRevoked = "station_revoked"
	// CauseStepFailed: a step failed, and the Flight with it.
	CauseStepFailed = "step_failed"
	// CauseConditionError: the condition of a step could not be decided.
	CauseConditionError = "condition_error"
	// CauseNothingFailed: a step that runs only after a failure was skipped, because nothing before it failed.
	CauseNothingFailed = "nothing_failed"
	// CausePoolNotAllowed: the pool of Stations the step was to run on takes this pipeline's work no more.
	CausePoolNotAllowed = "pool_not_allowed"
)

// The result a Station reports for a definition: CodeRead when it read the file, else why it could not.
const (
	CodeRead          = "read"
	CodeNoRef         = "no_ref"
	CodeNoFile        = "no_file"
	CodeFileTooLarge  = "file_too_large"
	CodeAccessRefused = "credential_refused"
	CodeGitFailed     = "git_failed"
	CodeNoRepository  = "no_repository"
	CodeUnreachable   = "unreachable"
)

// The kinds of ref a Station may report: what the ref named when it read the file.
const (
	RefBranch = "branch"
	RefTag    = "tag"
	RefCommit = "commit"
)

// stepItemAttempts is how many times a step item is offered while no Station has begun it: a claim that no read followed changed nothing, so the
// item goes back to the queue each time, until the Flight's deadline. One that was begun may have had effects: the queue never offers it again,
// and its attempt is lost.
const stepItemAttempts = 1000

// maxProblems is the most problems a Flight keeps of a definition.
const maxProblems = 100

// lostVersion is the version of the payload of the lost jobs that this module reads (the kernel writes access.LostPayload).
const lostVersion = 1

// commitPattern is a full commit id, as SHA-1 or SHA-256 Git writes it.
var commitPattern = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)

// ErrNotHeld means the Station does not hold the item under that fence, or it is not an item of the kind the route is for.
var ErrNotHeld = errors.New("pipelines: the Station does not hold this item under that fence")

// PlanWork is what a Station is told of a plan item it holds: where to read the definition from. The credential is a reference to a
// store, never a value; the Station resolves it.
type PlanWork struct {
	RepositoryURL  string
	Credential     *keys.SecretRef
	Ref            string
	DefinitionPath string
	// FlightRef, RefKind and Event say what the Flight is for: the ref it was asked to run at (the branch or tag name of a push, where Ref
	// is the pushed commit), what the ref is when it is known (empty before the definition is read, unless a push or a commit says), and
	// what started it (EventPush or EventManual).
	FlightRef, RefKind, Event string
	// CredentialWithheld says the pipeline names a credential for the clone and no grant of the use git covers it, so none is given.
	CredentialWithheld string
	// CloneToken is the run-only credential of a repository this installation hosts (see cloneToken). It is a secret: it is in the
	// answer and nowhere else.
	CloneToken string
	// Refused says the pipeline's pool takes this work no more: the Flight has ended and the Station is given nothing.
	Refused bool
}

// PlanResult is what a Station reports of a plan item: CodeRead with the commit, the kind of ref and the text of the file, or why it could not.
type PlanResult struct {
	Fence      int64
	Outcome    string
	Code       string
	Commit     string
	RefKind    string
	Definition string
}

// check refuses a result that is not one of the two forms.
func (r PlanResult) check() error {
	switch r.Outcome {
	case stations.OutcomeSucceeded:
		switch {
		case r.Code != CodeRead:
			return refuse(ErrInvalid, "a read definition has the code read")
		case !commitPattern.MatchString(r.Commit):
			return refuse(ErrInvalid, "the commit is a full commit id in lower case")
		case r.RefKind != RefBranch && r.RefKind != RefTag && r.RefKind != RefCommit:
			return refuse(ErrInvalid, "the kind of the ref is branch, tag or commit")
		case len(r.Definition) > fileBound():
			return refuse(ErrInvalid, "the definition file is larger than the limit")
		}
	case stations.OutcomeFailed:
		switch r.Code {
		case CodeNoRef, CodeNoFile, CodeFileTooLarge, CodeAccessRefused, CodeGitFailed, CodeNoRepository, CodeUnreachable:
		default:
			return refuse(ErrInvalid, "the code of a definition that could not be read is no_ref, no_file, file_too_large, credential_refused, git_failed, no_repository or unreachable")
		}
		if r.Commit != "" || r.Definition != "" {
			return refuse(ErrInvalid, "a definition that could not be read has no commit and no text")
		}
	default:
		return refuse(ErrInvalid, "the outcome is succeeded or failed")
	}
	return nil
}

// fullCommit is a ref that names a commit by its full id, the one form of ref the server can tell from the others.
func fullCommit(ref string) bool { return commitPattern.MatchString(ref) }

// checkAgainst holds a read definition to the ref the Flight was asked to run at. A ref that is a full commit id is the commit, and is
// reported as one; any other ref is a branch or a tag (the server cannot tell which: only the Station resolves it), never a commit.
func (r PlanResult) checkAgainst(ref string) error {
	if r.Outcome != stations.OutcomeSucceeded {
		return nil
	}
	if fullCommit(ref) {
		if r.Commit != ref || r.RefKind != RefCommit {
			return refuse(ErrInvalid, "the Flight runs at a full commit id: the report names that commit and the kind commit")
		}
		return nil
	}
	if r.RefKind == RefCommit {
		return refuse(ErrInvalid, "the ref of the Flight is a branch or a tag, which the report cannot call a commit")
	}
	return nil
}

// HeldPlan is a Station's read of a plan item it holds under the fence: where the definition of the Flight is read from. It is a write
// of the unit (the Station is held by a share lock): it writes on the Flight where the definition is read from, and gives the credential as a
// reference.
func (f *Flights) HeldPlan(ctx context.Context, u *work.Unit, item uuid.UUID, fence int64) (PlanWork, error) {
	held, err := f.units.HeldIn(ctx, u, u.Actor().Ref, item, fence)
	if err != nil {
		return PlanWork{}, err
	}
	if held.Kind != KindPlanItem {
		return PlanWork{}, ErrNotHeld
	}
	db := pipelinesdb.New(u.Tx())
	fl, err := db.GetFlight(ctx, pipelinesdb.GetFlightParams{OrgID: u.Organization(), ID: held.Subject})
	if tenancy.IsNoRows(err) {
		return f.heldFileRead(ctx, u, item, fence, held.Subject)
	}
	if err != nil {
		return PlanWork{}, err
	}
	if flight.Status(fl.Status).Final() {
		return PlanWork{}, ErrNotHeld // it was canceled meanwhile: nothing is read for it, and no credential is given
	}
	pr, err := db.GetPipelineByID(ctx, pipelinesdb.GetPipelineByIDParams{OrgID: u.Organization(), ID: fl.PipelineID})
	if err != nil {
		return PlanWork{}, notFound(err)
	}
	if why, werr := f.ownPoolRefusal(ctx, u, pr, eventOf(fl), nil); werr != nil || why != "" {
		if werr != nil {
			return PlanWork{}, werr
		}
		return PlanWork{Refused: true}, f.refusePlan(ctx, u, item, fence, fl.ID, why)
	}
	return f.planWork(ctx, u, pr, PlanWork{FlightRef: fullRefOf(fl), RefKind: refKindOf(fl), Event: eventOf(fl)}, fl, cloneFor{item: item, fence: fence, flight: fl.ID})
}

// planWork adds the repository of the pipeline to a read of its definition: the address, the file and what the Station may clone with.
func (f *Flights) planWork(ctx context.Context, u *work.Unit, pr pipelinesdb.PipelinesPipeline, out PlanWork, fl pipelinesdb.PipelinesFlight, what cloneFor) (PlanWork, error) {
	out.RepositoryURL, out.DefinitionPath = pr.RepositoryUrl, pr.DefinitionPath
	branch, grants, stale, err := f.linkAndGrants(ctx, u, pr)
	if err != nil {
		return PlanWork{}, err
	}
	if what.flight != uuid.Nil {
		if out.Ref, err = f.readFrom(ctx, u, fl, pr, stale); err != nil {
			return PlanWork{}, err
		}
	}
	if ref, named := cloneCredential(pr, fl); named {
		if covered(grants, UseGit, ref) {
			out.Credential = &ref
		} else {
			out.CredentialWithheld = WithheldNoGrant
		}
		withholdStale(&out.Credential, &out.CredentialWithheld, stale)
	}
	if wantsCloneToken(pr, fl, branch.name) {
		if out.CloneToken, err = f.cloneToken(ctx, u, what, *pr.RepositoryID); err != nil {
			return PlanWork{}, err
		}
	}
	return out, nil
}

func notFound(err error) error {
	if tenancy.IsNoRows(err) {
		return ErrNoFlight
	}
	return err
}

// refusePlan ends a Flight whose pipeline's pool stopped taking its work between the start and the Station's read of the plan item.
func (f *Flights) refusePlan(ctx context.Context, u *work.Unit, item uuid.UUID, fence int64, id uuid.UUID, why string) error {
	// The Flight is locked before the item, as a cancel does.
	db := pipelinesdb.New(u.Tx())
	fl, err := db.LockFlight(ctx, pipelinesdb.LockFlightParams{OrgID: u.Organization(), ID: id})
	if err != nil {
		return notFound(err)
	}
	if flight.Status(fl.Status).Final() {
		return ErrNotHeld
	}
	if _, err = f.units.FinishIn(ctx, u, u.Actor().Ref, item, fence, stations.OutcomeFailed, CodeRefused); err != nil {
		return err
	}
	pr, err := db.GetPipelineByID(ctx, pipelinesdb.GetPipelineByIDParams{OrgID: u.Organization(), ID: fl.PipelineID})
	if err != nil {
		return notFound(err)
	}
	return f.endFlight(ctx, u, fl, flight.Failed, CausePoolNotAllowed, []definition.Problem{
		{Severity: definition.SeverityError, Code: definition.CodeValue, File: pr.DefinitionPath, Message: why},
	}, "", "")
}

// FinishPlan is a Station's report of a plan item it holds. In one unit it finishes the item and, for a Flight still queued, either
// plans it (the definition kept by its hash, a row for each step, the steps that need nothing queued) or fails it with the problems.
// The same report sent again changes nothing and answers replayed. A report for a Flight that is no longer queued finishes the item and
// changes nothing else.
func (f *Flights) FinishPlan(ctx context.Context, u *work.Unit, item uuid.UUID, in PlanResult) (replayed bool, err error) {
	if err = in.check(); err != nil {
		return false, err
	}
	st, err := f.units.StateIn(ctx, u, item)
	if err != nil {
		return false, err
	}
	if st.Kind != KindPlanItem {
		return false, ErrNotHeld
	}
	// The Flight is locked before the item, as a cancel does: the two never wait for each other.
	fl, err := pipelinesdb.New(u.Tx()).LockFlight(ctx, pipelinesdb.LockFlightParams{OrgID: u.Organization(), ID: st.Subject})
	if tenancy.IsNoRows(err) {
		return f.finishFileRead(ctx, u, item, in, st.Subject)
	}
	if err != nil {
		return false, err
	}
	done, err := f.units.FinishIn(ctx, u, u.Actor().Ref, item, in.Fence, in.Outcome, in.Code)
	if err != nil || done.Replayed {
		return done.Replayed, err
	}
	if fl.Status != string(flight.Queued) {
		return false, nil
	}
	if fl.DefinitionID != nil {
		return false, ErrNotHeld // planned already, by another item: a second result is a conflict, not a second set of steps
	}
	ref, err := planRef(ctx, u, fl)
	if err != nil {
		return false, err
	}
	if err = in.checkAgainst(ref); err != nil {
		return false, err
	}
	if in.Outcome == stations.OutcomeFailed {
		if later, lerr := f.readLater(ctx, u, fl, in.Code); lerr != nil || later {
			return false, lerr
		}
		return false, f.failUnread(ctx, u, fl, in.Code)
	}
	in = forTrigger(fl, in)
	return false, f.planRead(ctx, u, fl, in)
}

// planRead parses the definition a Station read for a Flight that is still queued. A definition that does not read fails the Flight; one
// that does is held to the push that started the Flight, if one did, and planned if it was wanted.
func (f *Flights) planRead(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, in PlanResult) error {
	pr, err := pipelinesdb.New(u.Tx()).GetPipelineByID(ctx, pipelinesdb.GetPipelineByIDParams{OrgID: u.Organization(), ID: fl.PipelineID})
	if err != nil {
		return notFound(err)
	}
	if err = keepFile(ctx, u, fl, in.Definition); err != nil {
		return err
	}
	key, ok := definition.PathKey(pr.DefinitionPath)
	if !ok {
		key = pr.Name
	}
	res := definition.Parse([]byte(in.Definition), definition.Options{File: pr.DefinitionPath, Key: key})
	if res.Err() != nil {
		return f.endFlight(ctx, u, fl, flight.Failed, CauseDefinitionInvalid, res.Problems, in.Commit, in.RefKind)
	}
	wanted, err := f.decideTrigger(ctx, u, fl, pr, res.Definition, in)
	if err != nil || !wanted {
		return err
	}
	if replaced, rerr := f.replacedByNewer(ctx, u, fl); rerr != nil || replaced {
		return rerr
	}
	cause, problems, err := f.unrunnable(ctx, u, fl, pr, res)
	if err != nil {
		return err
	}
	if cause != "" {
		return f.endFlight(ctx, u, fl, flight.Failed, cause, problems, in.Commit, in.RefKind)
	}
	waits, err := f.waitsForOlder(ctx, u, fl, pr, res.Definition)
	if err != nil {
		return err
	}
	if err = f.plan(ctx, u, fl, pr, res.Definition, in, waits); err != nil {
		return err
	}
	return f.queueReplace(ctx, u, fl, res.Definition, waits)
}

// readFrom is the ref a Station is to read the definition of a Flight at, once the Flight keeps where that is.
func (f *Flights) readFrom(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, pr pipelinesdb.PipelinesPipeline, stale bool) (string, error) {
	if err := f.recordReadFrom(ctx, u, fl.ID, pr, stale); err != nil {
		return "", err
	}
	return planRef(ctx, u, fl)
}

// planRef is the ref a Station reads the definition at: the commit a push moved the ref to when the Flight was started by a push, the commit
// of the Flight it repeats, the target's commit for a pull request (whatever the change does to the file, which has a Flight of its own), and otherwise the ref the Flight was
// asked to run at.
func planRef(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight) (string, error) {
	p, err := pullOf(ctx, u, fl)
	switch {
	case err != nil:
		return "", err
	case p != nil && p.Proposed:
		return p.Head, nil
	case p != nil:
		return p.Base, nil
	case fl.RerunOf != nil && fl.Revision != nil:
		return *fl.Revision, nil
	case fl.TriggerCommit != nil:
		return *fl.TriggerCommit, nil
	}
	return fl.Ref, nil
}

// forTrigger gives a result the kind of ref a push moved, or that the repeated Flight ran for: the Station read a commit, and the Flight
// runs for the branch or the tag. For a pull request it read the target's commit, and the Flight runs at the merge.
func forTrigger(fl pipelinesdb.PipelinesFlight, in PlanResult) PlanResult {
	if isForPull(fl) {
		in.Commit = commitOf(fl)
	}
	if fl.RerunOf != nil && fl.RefKind != nil {
		in.RefKind = *fl.RefKind
	}
	if fl.TriggerRefKind != nil {
		in.RefKind = *fl.TriggerRefKind
	}
	return in
}

// wants says whether the definition wants what started a Flight, or started the one it repeats, and why in words. asked is false when a person
// or a program asked for the Flight: there is nothing to decide. p is the pull request the Flight is for, nil for none.
func wants(fl pipelinesdb.PipelinesFlight, p *PullTrigger, def *definition.Definition) (wanted, asked bool, reason string) {
	if p != nil {
		wanted, reason = decidePull(def.On.PullRequest, *p, fl.TriggerChanged, fl.TriggerChanged != nil)
		return wanted, true, reason
	}
	kind, pushed := pushedKind(fl)
	if !pushed {
		return true, false, ""
	}
	wanted, reason = decidePush(def.On.Push, kind, fl.Ref, fl.TriggerChanged, fl.TriggerChanged != nil)
	return wanted, true, reason
}

// pushedKind is the kind of ref of the push that a Flight runs for, or that the Flight it repeats ran for; ok is false for one no push started.
func pushedKind(fl pipelinesdb.PipelinesFlight) (kind string, ok bool) {
	switch {
	case fl.TriggerRefKind != nil:
		return *fl.TriggerRefKind, true
	case fl.RerunOf != nil && eventOf(fl) == EventPush:
		return deref(fl.RefKind), true
	}
	return "", false
}

// decideTrigger holds a Flight that a push or a pull request started to the triggers of the definition that was read: it records the decision with its
// reason, and when the push was not wanted it ends the Flight canceled with the cause not_triggered. It answers whether to plan; a Flight
// no push started is always planned. A repeat that reads the definition because the first Flight ended before it had one is held to it as the
// first would have been: its steps are told that they run for a push. What the push changed is not known then, which matches any paths filter.
func (f *Flights) decideTrigger(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, pr pipelinesdb.PipelinesPipeline, def *definition.Definition, in PlanResult) (bool, error) {
	pull, err := pullOf(ctx, u, fl)
	if err != nil {
		return false, err
	}
	wanted, asked, reason := wants(fl, pull, def)
	if !asked {
		return true, nil
	}
	decision := DecisionStarted
	if !wanted {
		decision = DecisionSkipped
	}
	if err = u.Record(ctx, entry.Entry{Kind: KindTriggerDecided, Target: flightTarget(fl.ID), Facts: map[string]any{
		"pipeline": pr.ID, "flight": fl.ID, "ref": truncate(fl.Ref, refBound), "decision": decision, "reason": truncate(reason, 200),
	}}); err != nil {
		return false, err
	}
	if wanted {
		return true, nil
	}
	if err = f.endFlight(ctx, u, fl, flight.Canceled, CauseNotTriggered, nil, in.Commit, in.RefKind); err != nil {
		return false, err
	}
	return false, f.reportLeftOut(ctx, u, fl, pull, def)
}

// unreadable is the problem a Flight keeps of a definition the Station could not read.
func unreadable(code string) definition.Problem {
	words := map[string]string{
		CodeNoRef:         "The ref does not name a branch, a tag or a commit in the repository.",
		CodeNoFile:        "The repository has no definition file at that path on that ref.",
		CodeFileTooLarge:  "The definition file is larger than the limit.",
		CodeAccessRefused: "The Station could not read the repository: the Git server refused the credential, or the Station had none it may send there.",
		CodeGitFailed:     "The Station could not read the repository: Git failed.",
		CodeNoRepository:  "The Station could not read the repository: there is no repository at the pipeline's address, or the credential may not see it (the Git server answered that it was not found).",
		CodeUnreachable:   "The Station could not read the repository: the Git server could not be reached.",
	}
	return definition.Problem{Severity: definition.SeverityError, Code: definition.Code(code), Message: words[code]}
}

// plan keeps the definition, writes the steps of a Flight and queues those that need nothing, unless the Flight waits for older ones.
func (f *Flights) plan(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, pr pipelinesdb.PipelinesPipeline, def *definition.Definition, in PlanResult, waits bool) error {
	def, err := withParts(ctx, u, pr.ID, def)
	if err != nil {
		return err
	}
	p, err := plan.Manual(def)
	if err != nil {
		return fmt.Errorf("planning a definition that was read: %w", err)
	}
	if _, err = definition.Decode(p.DefinitionJSON); err != nil {
		return fmt.Errorf("the definition that was read does not read back: %w", err)
	}
	db := pipelinesdb.New(u.Tx())
	defID, err := uuid.NewV7()
	if err != nil {
		return err
	}
	defID, err = db.KeepDefinition(ctx, pipelinesdb.KeepDefinitionParams{
		OrgID: u.Organization(), ID: defID, Sha256: p.DefinitionDigest[:], Body: p.DefinitionJSON, SchemaVersion: clampInt32(int64(def.Schema)),
	})
	if err != nil {
		return err
	}
	wait := flight.WaitNoStation
	if waits {
		wait = flight.WaitOlderStopping
	}
	refKind := in.RefKind
	commit := in.Commit
	if _, err = db.PlanFlight(ctx, pipelinesdb.PlanFlightParams{
		OrgID: u.Organization(), ID: fl.ID, Revision: &commit, RefKind: &refKind, DefinitionID: &defID, WaitReason: &wait,
	}); err != nil {
		return notFound(err)
	}
	fl.Revision, fl.RefKind = &commit, &refKind
	if err = f.makeSteps(ctx, u, fl, p, nil, nil); err != nil {
		return err
	}
	if waits {
		return nil // Replace starts it when the older Flights have ended
	}
	return f.advance(ctx, u, fl, pr, def)
}

// makeSteps makes the first attempt of each step of a planned Flight and records the plan. Of a Flight that repeats another, taken names
// the attempts whose end is taken over, by step, and pins the digests the steps that run ran in before.
func (*Flights) makeSteps(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, p plan.Plan, taken map[string]uuid.UUID, pins map[string]string) error {
	steps := 0
	for _, n := range p.Nodes {
		if n.Step == nil {
			continue // the clone step is not a row: its options go to every step
		}
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		if source, ok := taken[n.Name]; ok {
			err = takeOver(ctx, u, id, fl.ID, source)
		} else {
			err = makeStep(ctx, u, id, fl.ID, *n.Step, pins[n.Name])
		}
		if err != nil {
			return err
		}
		steps++
	}
	return u.Record(ctx, entry.Entry{Kind: KindFlightPlanned, Target: flightTarget(fl.ID), Facts: map[string]any{
		"flight": fl.ID, "commit": deref(fl.Revision), "definition": hex.EncodeToString(p.DefinitionDigest[:]), "steps": int64(steps),
	}})
}

// makeStep makes the first attempt of a step, which waits to be decided; pin is the digest it must run in, or empty.
func makeStep(ctx context.Context, u *work.Unit, id, flightID uuid.UUID, step definition.Step, pin string) error {
	needs, err := json.Marshal(step.Needs)
	if err != nil {
		return err
	}
	db := pipelinesdb.New(u.Tx())
	if _, err = db.InsertStepAttempt(ctx, pipelinesdb.InsertStepAttemptParams{
		OrgID: u.Organization(), ID: id, FlightID: flightID, Step: step.Name, Attempt: 1, Status: string(flight.StepPending), Needs: needs,
	}); err != nil || pin == "" {
		return err
	}
	_, err = db.PinStepImage(ctx, pipelinesdb.PinStepImageParams{OrgID: u.Organization(), ID: id, ImagePin: &pin})
	return err
}

// endFlight ends a Flight that has not ended, with the cause and the problems that say why, and records it.
func (f *Flights) endFlight(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, status flight.Status, cause string, problems []definition.Problem, commit, refKind string) error {
	if len(problems) > maxProblems {
		problems = problems[:maxProblems]
	}
	params := pipelinesdb.EndFlightParams{OrgID: u.Organization(), ID: fl.ID, Status: string(status)}
	if cause != "" {
		params.Cause = &cause
	}
	if len(problems) > 0 {
		raw, err := json.Marshal(problems)
		if err != nil {
			return err
		}
		params.Problems = raw
	}
	if commit != "" {
		params.Revision = &commit
	}
	if refKind != "" {
		params.RefKind = &refKind
	}
	ended, err := pipelinesdb.New(u.Tx()).EndFlight(ctx, params)
	if err != nil {
		return notFound(err)
	}
	if refKind != "" {
		fl.RefKind = &refKind
	}
	if err = f.records.report(ctx, u, fl, string(status)); err != nil {
		return err
	}
	if err = f.reportPull(ctx, u, ended, endCheck(status, cause)); err != nil {
		return err
	}
	return u.Record(ctx, entry.Entry{Kind: KindFlightFinished, Target: flightTarget(fl.ID), Facts: map[string]any{
		"flight": fl.ID, "status": string(status), "cause": cause,
	}})
}

// lostPayload is the payload of the lost job: the kind of the item, what it was for (its subject), the attempts and the fence of the loss.
type lostPayload struct {
	Version int       `json:"v"`
	Kind    string    `json:"kind"`
	Subject uuid.UUID `json:"subject"`
	Attempt int       `json:"attempt"`
	Fence   int64     `json:"fence"`
	Code    string    `json:"code"`
	Item    uuid.UUID `json:"item"`
	Until   time.Time `json:"until"`
}

func readLost(raw []byte, kind string) (lostPayload, error) {
	var in lostPayload
	if err := json.Unmarshal(raw, &in); err != nil {
		return in, fmt.Errorf("the payload of a lost item: %w", err)
	}
	if in.Version != lostVersion || in.Kind != kind {
		return in, fmt.Errorf("the payload of a lost item is version %d of %q, not one this module reads", in.Version, in.Kind)
	}
	return in, nil
}

// PlanLost is the job of a plan item the queue lost: the Flight that waited for its definition is failed with the cause station_lost. A
// Flight that is no longer queued (the result, or a cancel, reached it first) is left as it is.
func (f *Flights) PlanLost(ctx context.Context, u *work.Unit, raw []byte) error {
	in, err := readLost(raw, KindPlanItem)
	if err != nil {
		return err
	}
	fl, err := pipelinesdb.New(u.Tx()).LockFlight(ctx, pipelinesdb.LockFlightParams{OrgID: u.Organization(), ID: in.Subject})
	if tenancy.IsNoRows(err) {
		return lostFileRead(ctx, u, in.Subject)
	}
	if err != nil {
		return fmt.Errorf("the Flight of a lost plan item: %w", err)
	}
	if fl.Status != string(flight.Queued) || fl.DefinitionID != nil {
		return nil
	}
	return f.endFlight(ctx, u, fl, flight.Failed, CauseStationLost, nil, "", "")
}

// StepLost is the job of a step item the queue lost: the attempt is failed with the cause station_lost, the graph goes on from there
// (what needed it is skipped) and the Flight ends when every step has. An attempt that has already ended is left as it is.
func (f *Flights) StepLost(ctx context.Context, u *work.Unit, raw []byte) error {
	in, err := readLost(raw, KindStepItem)
	if err != nil {
		return err
	}
	s, err := loadStep(ctx, u, in.Subject)
	if err != nil {
		return fmt.Errorf("the attempt of a lost step item: %w", err)
	}
	att, fl := s.attempt, s.flight
	if att.ItemID == nil || in.Item != uuid.Nil && *att.ItemID != in.Item {
		return nil // an item the attempt does not stand on: it is not this attempt's loss (a payload with no item is taken as the attempt's own)
	}
	if fl.IsCancelRequested && !flight.StepStatus(att.Status).Final() && !cleansUp(fl, s.step(), u.Now()) {
		// Its Station was told to stop it and is gone: the step ends as canceled, not as failed.
		if err = f.cancelStep(ctx, u, fl, att, CauseStationSilent, in.Until); err != nil {
			return err
		}
		return f.advance(ctx, u, fl, s.pipe, s.def)
	}
	cause := CauseStationLost
	if in.Code == CauseStationRevoked {
		cause = CauseStationRevoked
	}
	// The Station may not have heard of its revocation: it runs the step until its lease ends, and no other attempt begins before that.
	v := judge(fl, s.step(), att.Attempt, cause, u.Now(), in.Until)
	if _, err = pipelinesdb.New(u.Tx()).FailStepAttempt(ctx, pipelinesdb.FailStepAttemptParams{OrgID: u.Organization(), ID: att.ID, Cause: &cause, IsFailureAllowed: v.allowed, AfterFailure: orNil(v.after), MayRunUntil: later(in.Until, u.Now())}); err != nil {
		if tenancy.IsNoRows(err) {
			return nil // it had ended
		}
		return err
	}
	if err = f.keepLost(ctx, u, s); err != nil {
		return err
	}
	if err = u.Record(ctx, entry.Entry{Kind: KindStepLost, Target: flightTarget(fl.ID), Facts: map[string]any{
		"flight": fl.ID, "step": att.Step, "attempt": int64(att.Attempt), "fence": in.Fence, "failure_allowed": v.allowed,
	}}); err != nil {
		return err
	}
	return f.follow(ctx, u, s, cause, v)
}

// later is a time that is still to come, or nil.
func later(at, now time.Time) *time.Time {
	if !at.After(now) {
		return nil
	}
	return &at
}

// unrunnable says why a definition that reads cannot be run for this Flight, with the cause to end it with; an empty cause when it can.
// It gives the Flight's inputs their values on the way.
func (f *Flights) unrunnable(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, pr pipelinesdb.PipelinesPipeline, res definition.Result) (string, []definition.Problem, error) {
	problems, err := f.poolProblems(ctx, u, fl, pr, res.Pools)
	if err != nil || len(problems) > 0 {
		return CauseDefinitionInvalid, problems, err
	}
	refused, err := f.giveInputs(ctx, u, fl, res.Definition)
	if err != nil || len(refused) > 0 {
		return CauseInputsRefused, refused, err
	}
	return "", nil, nil
}
