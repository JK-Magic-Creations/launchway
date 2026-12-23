package pipelines

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/definition"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
)

// StartFlightBody is the body of pipelinesStartFlight: the ref to run at, the pipeline's default branch when it is empty.
type StartFlightBody struct {
	Ref    string       `json:"ref,omitempty"`
	Inputs []GivenInput `json:"inputs,omitempty"`
}

// PrincipalBody names who started a Flight.
type PrincipalBody struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

// FlightBody is a Flight as the API shows it. The wait is present only while the Flight waits.
type FlightBody struct {
	ID         string `json:"id"`
	PipelineID string `json:"pipeline_id"`
	Number     int64  `json:"number"`
	Status     string `json:"status"`
	WaitReason string `json:"wait_reason,omitempty"`
	Wait       string `json:"wait,omitempty"`
	Ref        string `json:"ref"`
	Commit     string `json:"commit,omitempty"`
	// Inputs are the values of the pipeline's declared inputs, once the definition has been read.
	Inputs       []definition.InputValue `json:"inputs,omitempty"`
	DefinitionID string                  `json:"definition_id,omitempty"`
	RefKind      string                  `json:"ref_kind,omitempty"`
	Cause        string                  `json:"cause,omitempty"`
	// AllowedFailures is how many steps failed without stopping the Flight, once it has ended. It is always written, so that nothing that reads
	// a status of succeeded can miss it.
	AllowedFailures int           `json:"allowed_failures"`
	Problems        []ProblemBody `json:"problems,omitempty"`
	StartedBy       PrincipalBody `json:"started_by"`
	Trigger         string        `json:"trigger"`
	Event           string        `json:"event"`
	// RerunOf is the Flight this one repeats, and Reruns the ones that repeat this one, which only a read of one Flight gives.
	RerunOf         *FlightRefBody  `json:"rerun_of,omitempty"`
	Reruns          []FlightRefBody `json:"reruns,omitempty"`
	SecretsWithheld string          `json:"secrets_withheld,omitempty"`
	// PullRequest is the pull request the Flight is for.
	PullRequest *FlightPullBody `json:"pull_request,omitempty"`
	// Stopping says the Flight was canceled and a step of it is still being stopped. Who canceled it, when and for what follows.
	Stopping bool `json:"stopping,omitempty"`
	// CleanUp says that the clean-up of a canceled Flight has time left; a read of one Flight and a cancel give it.
	CleanUp           *CleanUpBody   `json:"clean_up,omitempty"`
	CancelRequested   bool           `json:"cancel_requested"`
	CancelRequestedAt *time.Time     `json:"cancel_requested_at,omitempty"`
	CanceledBy        *PrincipalBody `json:"canceled_by,omitempty"`
	CancelCause       string         `json:"cancel_cause,omitempty"`
	CancelReason      string         `json:"cancel_reason,omitempty"`
	ReplacedBy        *FlightRefBody `json:"replaced_by,omitempty"`
	Deadline          time.Time      `json:"deadline"`
	CreatedAt         time.Time      `json:"created_at"`
	StartedAt         *time.Time     `json:"started_at,omitempty"`
	FinishedAt        *time.Time     `json:"finished_at,omitempty"`
}

// FlightPullBody is the pull request a Flight is for: the commit that was merged with its target (Head), the target branch and the commit it was at.
type FlightPullBody struct {
	Number int64  `json:"number"`
	Head   string `json:"head"`
	Into   string `json:"into"`
	Base   string `json:"base"`
	// Proposed says that the definition is the one the pull request brings.
	Proposed bool `json:"proposed"`
}

// What started a Flight, as the API names it: a push to the pipeline's repository (the push event the Flight keeps says which), or a
// principal who asked for it, or for a repeat of another Flight. A new cause is a new value here and in the contract.
const (
	TriggerPush        = "push"
	TriggerPullRequest = "pull_request"
	TriggerManual      = "manual"
	TriggerRerun       = "rerun"
)

// CleanUpBody is until when a canceled Flight cleans up, and in words what that is and how to stop it.
type CleanUpBody struct {
	EndsAt time.Time `json:"ends_at"`
	Note   string    `json:"note"`
}

// cleanUpNote is what a person who canceled a Flight is told of its clean-up.
const cleanUpNote = "The steps that run always clean up once the rest has stopped, until this time at the latest. Cancel the Flight once more to stop them too."

// cleanUpBodyOf is the clean-up of a canceled Flight that still has time at now, else nil.
func cleanUpBodyOf(f Flight, now time.Time) *CleanUpBody {
	if !f.Stopping() || f.Cancel.CleanUpEndsAt == nil || !now.Before(*f.Cancel.CleanUpEndsAt) {
		return nil
	}
	return &CleanUpBody{EndsAt: f.Cancel.CleanUpEndsAt.UTC(), Note: cleanUpNote}
}

// FlightRefBody names another Flight of the same pipeline.
type FlightRefBody struct {
	ID     string `json:"id"`
	Number int64  `json:"number"`
}

func flightRefOf(r *FlightRef) *FlightRefBody {
	if r == nil {
		return nil
	}
	return &FlightRefBody{ID: r.ID.String(), Number: r.Number}
}

// ProblemBody is one thing wrong with a definition, with where it is.
type ProblemBody struct {
	Severity   string `json:"severity"`
	Code       string `json:"code"`
	Line       int    `json:"line,omitempty"`
	Column     int    `json:"column,omitempty"`
	Path       string `json:"path,omitempty"`
	Message    string `json:"message"`
	Suggestion string `json:"suggestion,omitempty"`
}

// FlightPage is a page of Flights, newest first.
type FlightPage struct {
	Items      []FlightBody `json:"items"`
	NextCursor *string      `json:"next_cursor,omitempty"`
}

// StepBody is one attempt of one step as the API shows it.
type StepBody struct {
	ID   string `json:"id"`
	Step string `json:"step"`
	// Member says which part of a divided step this is.
	Member  *StepMemberBody `json:"member,omitempty"`
	Attempt int             `json:"attempt"`
	Status  string          `json:"status"`
	// Stopping says the Flight was canceled and the attempt still runs: its Station was told to stop it and has not said that it did.
	Stopping    bool     `json:"stopping,omitempty"`
	Needs       []string `json:"needs"`
	ImageDigest string   `json:"image_digest,omitempty"`
	ExitCode    *int     `json:"exit_code,omitempty"`
	Cause       string   `json:"cause,omitempty"`
	// Explanation says in words what the codes do not, such as what became of a step whose Station was lost.
	Explanation string `json:"explanation,omitempty"`
	// FailureAllowed says the step failed for good and the Flight goes on without it; NotBefore is when an attempt that waits is queued.
	FailureAllowed bool       `json:"failure_allowed,omitempty"`
	NotBefore      *time.Time `json:"not_before,omitempty"`
	// SilentSince is when the Station of an attempt that runs was last heard of, when it does not answer; MayRunUntil is until when it may run the
	// attempt there, also after the attempt was ended here without it.
	SilentSince *time.Time `json:"station_silent_since,omitempty"`
	MayRunUntil *time.Time `json:"may_run_until,omitempty"`
	SkipKind    string     `json:"skip_kind,omitempty"`
	StationID   string     `json:"station_id,omitempty"`
	// Pool is the pool of Stations the attempt runs or ran on, Labels what a Station must have, and Wait what a queued attempt waits for.
	Pool   string   `json:"pool,omitempty"`
	Labels []string `json:"labels,omitempty"`
	Wait   string   `json:"wait,omitempty"`
	// TakenFrom is the Flight the step ran in, when this one took it over and did not run it.
	TakenFrom *FlightRefBody `json:"taken_from,omitempty"`
	// LogBytes is how long the attempt's log is, set once its result was accepted; HasLog says it has one and LogComplete that the Station ended it.
	LogBytes    int64      `json:"log_bytes"`
	HasLog      bool       `json:"has_log"`
	LogComplete bool       `json:"log_complete"`
	Artifacts   int        `json:"artifacts"`
	StartedAt   *time.Time `json:"started_at,omitempty"`
	FinishedAt  *time.Time `json:"finished_at,omitempty"`
}

// StepList is every attempt of the steps of a Flight.
type StepList struct {
	Items      []StepBody `json:"items"`
	NextCursor *string    `json:"next_cursor,omitempty"`
}

func flightBodyOf(f Flight) FlightBody {
	out := FlightBody{
		ID: f.ID.String(), PipelineID: f.PipelineID.String(), Number: f.Number, Status: string(f.Status), WaitReason: f.WaitReason,
		Ref: f.Ref, Commit: f.Commit, Inputs: f.Inputs, StartedBy: PrincipalBody{Kind: string(f.StartedByKind), ID: f.StartedBy.String()},
		Stopping: f.Stopping(), Deadline: f.Deadline.UTC(), CreatedAt: f.CreatedAt.UTC(),
		StartedAt: utc(f.StartedAt), FinishedAt: utc(f.FinishedAt),
	}
	if c := f.Cancel; c != nil {
		out.CancelRequested, out.CancelRequestedAt, out.CancelCause, out.CancelReason, out.ReplacedBy = true, utc(c.At), c.Cause, c.Reason, flightRefOf(c.ReplacedBy)
		if c.ByKind != "" {
			out.CanceledBy = &PrincipalBody{Kind: string(c.ByKind), ID: c.By.String()}
		}
	}
	out.Trigger, out.Event, out.RerunOf, out.SecretsWithheld = TriggerManual, f.Event, flightRefOf(f.RerunOf), f.SecretsWithheld
	switch {
	case f.RerunOf != nil:
		out.Trigger = TriggerRerun
	case f.Pull != nil:
		out.Trigger = TriggerPullRequest
	case f.Trigger != nil:
		out.Trigger = TriggerPush
	}
	if p := f.Pull; p != nil {
		out.PullRequest = &FlightPullBody{Number: p.Number, Head: p.Head, Into: p.Into, Base: p.Base, Proposed: p.Proposed}
	}
	if f.WaitReason != "" {
		out.Wait = flight.WaitSentence(f.WaitReason)
	}
	if f.DefinitionID != uuid.Nil {
		out.DefinitionID = f.DefinitionID.String()
	}
	out.RefKind, out.Cause, out.AllowedFailures = f.RefKind, f.Cause, f.AllowedFailures
	out.Problems = problemsOf(f.Problems)
	if len(out.Problems) == 0 {
		out.Problems = nil
	}
	return out
}

// problemsOf shows the problems of a definition as the API does: the same body for a Flight that could not be planned and for a check.
func problemsOf(in []definition.Problem) []ProblemBody {
	out := make([]ProblemBody, 0, len(in))
	for _, p := range in {
		out = append(out, ProblemBody{
			Severity: string(p.Severity), Code: string(p.Code), Line: p.Line, Column: p.Column, Path: p.Path, Message: p.Message, Suggestion: p.Suggestion,
		})
	}
	return out
}

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

func stepBodyOf(s Step) StepBody {
	out := StepBody{
		ID: s.ID.String(), Step: s.Name, Attempt: s.Attempt, Status: string(s.Status), Stopping: s.Stopping, Needs: s.Needs, ImageDigest: s.ImageDigest,
		ExitCode: s.ExitCode, Cause: s.Cause, SkipKind: s.SkipKind, StartedAt: utc(s.StartedAt), FinishedAt: utc(s.FinishedAt),
		TakenFrom: flightRefOf(s.TakenFrom), LogBytes: s.LogBytes, HasLog: s.HasLog, LogComplete: s.LogComplete, Artifacts: s.Artifacts,
		Explanation: strings.TrimSpace(s.explain()), FailureAllowed: s.FailureAllowed, Pool: s.Pool, Labels: s.Labels, Wait: s.Wait,
	}
	if s.Status == flight.StepPending {
		out.NotBefore = utc(s.NotBefore)
	}
	if of, part, ok := definition.PartOf(s.Name); ok {
		out.Member = &StepMemberBody{Of: of, Part: part}
	}
	out.MayRunUntil = utc(s.MayRunUntil)
	if s.Silent != nil {
		out.SilentSince, out.MayRunUntil = utc(&s.Silent.Renewed), utc(&s.Silent.Until)
	}
	if out.Needs == nil {
		out.Needs = []string{}
	}
	if s.StationID != uuid.Nil {
		out.StationID = s.StationID.String()
	}
	return out
}

// flightProblem turns the Flights' errors into the API's, and the pipeline's errors as the pipeline routes do.
func flightProblem(err error) error {
	switch {
	case errors.Is(err, ErrNoFlight):
		return api.NewError("not_found", "There is no such Flight.")
	case errors.Is(err, ErrGitSilent):
		return api.NewError("unavailable", "The Git server did not say whether the commit is still on its ref, which decides whether the Flight may use secrets. Try again in a moment.").WithCause(err).WithRetryAfter(5)
	case errors.Is(err, ErrEnded), errors.Is(err, ErrCannotRerun), errors.Is(err, ErrUpgrading):
		return api.NewError("conflict", sentence(err))
	case errors.Is(err, ErrNoLog):
		return api.NewError("not_found", "The step has no log.")
	case errors.Is(err, ErrNoOutput):
		return api.NewError("not_found", "There is no such output for this step: it is not one of its inputs, or it is no longer kept.")
	case errors.Is(err, ErrNoArtifact):
		return api.NewError("not_found", "There is no such artifact.")
	case errors.Is(err, ErrNoFileRead), errors.Is(err, ErrFileReadLimit), errors.Is(err, ErrNoFile):
		return fileProblem(err)
	case errors.Is(err, ErrNoPart):
		return api.NewError("not_found", "The Flight has no such part of a divided step, or it was not given its items yet.")
	case errors.Is(err, ErrListsTooLong):
		return api.NewError("payload_too_large", sentence(err))
	case errors.Is(err, ErrNoTests):
		return api.NewError("not_found", "There is no such list of tests.")
	case errors.Is(err, ErrNotHeld), errors.Is(err, stations.ErrFence), errors.Is(err, stations.ErrConflict):
		return api.NewError("conflict", "The Station does not hold this item under that fence.")
	case errors.Is(err, stations.ErrNotFound):
		return api.NewError("not_found", "There is no such item.")
	case errors.Is(err, stations.ErrOutcome):
		return api.NewError("unprocessable", "The request cannot be applied.")
	case errors.Is(err, ErrNoPool), errors.Is(err, ErrFlightLimit):
		return api.NewError("unprocessable", sentence(err))
	}
	return problem(err)
}

// fileProblem is flightProblem for the errors of the file of a pipeline.
func fileProblem(err error) error {
	switch {
	case errors.Is(err, ErrNoFileRead):
		return api.NewError("not_found", "There is no such read of the file. Only the newest reads of a pipeline are kept.")
	case errors.Is(err, ErrFileReadLimit):
		return api.NewError("unavailable", sentence(err)).WithCause(err).WithRetryAfter(10)
	default:
		return api.NewError("not_found", sentence(err))
	}
}

func (h *handlers) startFlight(ctx context.Context, call *api.OrgCall, in StartFlightBody) (FlightBody, error) {
	f, err := h.startGiven(ctx, call.Unit, call.Path("pipeline"), in.Ref, in.Inputs)
	if err != nil {
		return FlightBody{}, flightProblem(err)
	}
	call.SetStatus(201)
	call.SetLocation("/v1/organizations/" + call.Unit.Slug() + "/flights/" + f.ID.String())
	return flightBodyOf(f), nil
}

// CancelFlightBody is the body of pipelinesCancelFlight: why, in the words of the one who asks, or nothing.
type CancelFlightBody struct {
	Reason string `json:"reason,omitempty"`
	// Force ends the steps of a canceled Flight whose Stations do not answer, which may still be running there.
	Force bool `json:"force,omitempty"`
}

func (h *handlers) cancelFlight(ctx context.Context, call *api.OrgCall, in CancelFlightBody) (FlightBody, error) {
	id, err := flightID(call)
	if err != nil {
		return FlightBody{}, err
	}
	var f Flight
	switch {
	case in.Force && in.Reason != "":
		return FlightBody{}, api.NewError("unprocessable", "The reason goes with the cancel, not with force: the Flight keeps the first one.")
	case in.Force:
		f, err = h.Force(ctx, call.Unit, id)
	default:
		f, err = h.Cancel(ctx, call.Unit, id, in.Reason)
	}
	if err != nil {
		return FlightBody{}, flightProblem(err)
	}
	out := flightBodyOf(f)
	out.CleanUp = cleanUpBodyOf(f, call.Unit.Now())
	return out, nil
}

// RerunFlightBody is the body of pipelinesRerunFlight: what runs again, every step when it is empty.
type RerunFlightBody struct {
	Failed bool     `json:"failed,omitempty"`
	Steps  []string `json:"steps,omitempty"`
	// DivideAgain deals the items of the divided steps anew.
	DivideAgain bool `json:"divide_again,omitempty"`
}

// RerunPlanBody is what a repeat of a Flight would do.
type RerunPlanBody struct {
	RerunOf         FlightRefBody   `json:"rerun_of"`
	Runs            []string        `json:"runs"`
	Taken           []TakenStepBody `json:"taken"`
	ReadsDefinition bool            `json:"reads_definition"`
	Notes           []string        `json:"notes,omitempty"`
	SecretsWithheld string          `json:"secrets_withheld,omitempty"`
}

// TakenStepBody is a step a repeat would take over.
type TakenStepBody struct {
	Step      string        `json:"step"`
	Status    string        `json:"status"`
	TakenFrom FlightRefBody `json:"taken_from"`
}

func (h *handlers) rerunFlight(ctx context.Context, call *api.OrgCall, in RerunFlightBody) (FlightBody, error) {
	id, err := flightID(call)
	if err != nil {
		return FlightBody{}, err
	}
	f, err := h.Rerun(ctx, call.Unit, id, RerunSelection(in))
	if err != nil {
		return FlightBody{}, flightProblem(err)
	}
	call.SetStatus(201)
	call.SetLocation("/v1/organizations/" + call.Unit.Slug() + "/flights/" + f.ID.String())
	return flightBodyOf(f), nil
}

func (h *handlers) planRerun(ctx context.Context, call *api.OrgCall, _ api.None) (RerunPlanBody, error) {
	id, err := flightID(call)
	if err != nil {
		return RerunPlanBody{}, err
	}
	failed, _ := call.Query("failed")
	sel := RerunSelection{Failed: failed == "true"}
	again, _ := call.Query("divide_again")
	sel.DivideAgain = again == "true"
	if steps, _ := call.Query("steps"); steps != "" {
		sel.Steps = strings.Split(steps, ",")
	}
	p, err := h.PlanRerun(ctx, call.Unit, id, sel)
	if err != nil {
		return RerunPlanBody{}, flightProblem(err)
	}
	out := RerunPlanBody{RerunOf: *flightRefOf(&p.Of), Runs: append([]string{}, p.Runs...), Taken: make([]TakenStepBody, 0, len(p.Taken)), ReadsDefinition: p.ReadsDefinition, Notes: p.Notes, SecretsWithheld: p.SecretsWithheld}
	for _, t := range p.Taken {
		out.Taken = append(out.Taken, TakenStepBody{Step: t.Step, Status: string(t.Status), TakenFrom: *flightRefOf(&t.From)})
	}
	return out, nil
}

func (h *handlers) listFlights(ctx context.Context, call *api.OrgCall, _ api.None) (FlightPage, error) {
	page, err := call.Page()
	if err != nil {
		return FlightPage{}, err
	}
	var before int64
	if len(page.After) > 0 {
		if before, err = strconv.ParseInt(page.After[0], 10, 64); err != nil || before < 1 {
			return FlightPage{}, api.ErrCursor
		}
	}
	skipped, _ := call.Query("include_skipped")
	rows, err := h.ListFlights(ctx, call.Unit, call.Path("pipeline"), before, page.Fetch(), skipped == "true")
	if err != nil {
		return FlightPage{}, flightProblem(err)
	}
	rows, next, err := api.Paginate(page, rows, func(f Flight) []string { return []string{strconv.FormatInt(f.Number, 10)} })
	out := FlightPage{Items: make([]FlightBody, 0, len(rows)), NextCursor: next}
	for _, f := range rows {
		out.Items = append(out.Items, flightBodyOf(f))
	}
	return out, err
}

// flightID is the id of the Flight of a route; an id that is not one names no Flight.
func flightID(call *api.OrgCall) (uuid.UUID, error) {
	id, err := uuid.Parse(call.Path("flight"))
	if err != nil {
		return uuid.Nil, flightProblem(ErrNoFlight)
	}
	return id, nil
}

func (h *handlers) getFlight(ctx context.Context, call *api.OrgCall, _ api.None) (FlightBody, error) {
	id, err := flightID(call)
	if err != nil {
		return FlightBody{}, err
	}
	f, err := h.GetFlight(ctx, call.Unit, id)
	if err != nil {
		return FlightBody{}, flightProblem(err)
	}
	return h.withReruns(ctx, call, f)
}

func (h *handlers) getFlightByNumber(ctx context.Context, call *api.OrgCall, _ api.None) (FlightBody, error) {
	number, err := strconv.ParseInt(call.Path("number"), 10, 64)
	if err != nil || number < 1 {
		return FlightBody{}, flightProblem(ErrNoFlight)
	}
	f, err := h.GetFlightByNumber(ctx, call.Unit, call.Path("pipeline"), number)
	if err != nil {
		return FlightBody{}, flightProblem(err)
	}
	return h.withReruns(ctx, call, f)
}

func (h *handlers) listFlightSteps(ctx context.Context, call *api.OrgCall, _ api.None) (StepList, error) {
	id, err := flightID(call)
	if err != nil {
		return StepList{}, err
	}
	page, err := call.Page()
	if err != nil {
		return StepList{}, err
	}
	var afterStep string
	var afterAttempt int64
	if len(page.After) > 0 {
		if len(page.After) != 2 {
			return StepList{}, api.ErrCursor
		}
		afterStep = page.After[0]
		if afterAttempt, err = strconv.ParseInt(page.After[1], 10, 32); err != nil || afterAttempt < 1 {
			return StepList{}, api.ErrCursor
		}
	}
	steps, err := h.FlightSteps(ctx, call.Unit, id, afterStep, int(afterAttempt), page.Fetch())
	if err != nil {
		return StepList{}, flightProblem(err)
	}
	steps, next, err := api.Paginate(page, steps, func(s Step) []string { return []string{s.Name, strconv.Itoa(s.Attempt)} })
	out := StepList{Items: make([]StepBody, 0, len(steps)), NextCursor: next}
	for _, s := range steps {
		out.Items = append(out.Items, stepBodyOf(s))
	}
	return out, err
}

// withReruns is a Flight as a read of it alone answers it: with the Flights that repeat it.
func (h *handlers) withReruns(ctx context.Context, call *api.OrgCall, f Flight) (FlightBody, error) {
	out := flightBodyOf(f)
	out.CleanUp = cleanUpBodyOf(f, call.Unit.Now())
	reruns, err := h.RerunsOf(ctx, call.Unit, f.ID)
	for _, r := range reruns {
		out.Reruns = append(out.Reruns, *flightRefOf(&r))
	}
	return out, err
}

// GivenInput is the value a start gives for one input.
type GivenInput struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// startGiven starts a Flight with the values of a request, each name given once.
func (h *handlers) startGiven(ctx context.Context, u *work.Unit, pipeline, ref string, inputs []GivenInput) (Flight, error) {
	given := make(map[string]string, len(inputs))
	for _, in := range inputs {
		if _, twice := given[in.Name]; twice {
			return Flight{}, refuse(ErrInvalid, "an input is given twice")
		}
		given[in.Name] = in.Value
	}
	return h.StartWith(ctx, u, pipeline, ref, given)
}
