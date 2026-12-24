package pipelines

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/definition"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// WithLogger gives the Flights the server's log.
func (f *Flights) WithLogger(l *slog.Logger) *Flights {
	f.log = l
	return f
}

// logUnreadable says once in the server's log why a Station could not use a Flight's repository or definition, by the code.
func (f *Flights) logUnreadable(ctx context.Context, flightID uuid.UUID, code string) {
	if f.log == nil {
		return
	}
	message := "a Station could not read the repository of a Flight"
	switch code {
	case CodeNoRef:
		message = "the ref of a Flight is not in its repository"
	case CodeNoFile:
		message = "the repository of a Flight has no definition file"
	case CodeFileTooLarge:
		message = "the definition file of a Flight is larger than the limit"
	}
	f.log.InfoContext(ctx, message, "flight", flightID, "reason", code)
}

// whyUnreadable is the problem a Flight keeps of what a Station could not read. A refused or failed read of a pipeline whose address is
// not its repository's current address says so: no credential is made for such an address. forPull says the Flight is for a pull request, which is
// never given the credential the pipeline names.
func (f *Flights) whyUnreadable(ctx context.Context, u *work.Unit, pipelineID uuid.UUID, code string, forPull bool) (definition.Problem, error) {
	why := unreadable(code)
	if code != CodeAccessRefused && code != CodeGitFailed {
		return why, nil
	}
	pr, err := pipelinesdb.New(u.Tx()).GetPipelineByID(ctx, pipelinesdb.GetPipelineByIDParams{OrgID: u.Organization(), ID: pipelineID})
	if err != nil {
		return why, err
	}
	if f.isUnlinkedOwn(ctx, u, pr) {
		why.Message = "The Station could not read the repository: it is one of this server's own Git, and the pipeline is not linked to it. Set the pipeline's repository_id."
		return why, nil
	}
	// A lookup that fails leaves the plain message: the report of the Station is not refused for it. An error of the database has ended the
	// transaction, so what follows fails with it all the same.
	_, grants, stale, err := f.linkAndGrants(ctx, u, pr)
	if err != nil && f.log != nil {
		f.log.WarnContext(ctx, "the repository of a pipeline could not be looked up", "pipeline", pipelineID, "error", err)
	}
	ref, named := namedCredential(pr)
	refused := named && code == CodeAccessRefused
	switch {
	case refused && forPull:
		why.Message = "The Station could not read the repository. A Flight for a pull request is never given the credential the pipeline names, so a grant of it changes nothing: it reads with a credential made for the run, of the repository the pipeline is linked to."
	case refused && err == nil && !stale && !covered(grants, UseGit, ref):
		why.Message = fmt.Sprintf("The Station could not read the repository: the pipeline names the credential %s/%s and no grant of it covers the pipeline, so none was given. Grant it: the secret %q of the store %q, use %q, to this pipeline.", ref.Store, ref.Key, ref.Key, ref.Store, UseGit)
	}
	if stale {
		why.Message = "The Station could not read the repository: the pipeline's address is not the repository's current address. Change the pipeline's repository_url to it."
	}
	return why, nil
}

// isUnlinkedOwn says whether a pipeline reads an address of this server's own Git with neither a link nor a credential, as one made before such an
// address was linked by itself.
func (f *Flights) isUnlinkedOwn(ctx context.Context, u *work.Unit, pr pipelinesdb.PipelinesPipeline) bool {
	if _, named := namedCredential(pr); named || pr.RepositoryID != nil || f.records.lookups == nil {
		return false
	}
	_, own, err := f.records.lookups.FindByKey(ctx, u, LookupRepository, pr.RepositoryUrl)
	return err == nil && own
}

// noteProblems keeps on the Flight what a Station could not do for a step that ended: read its repository, keep its log, or read its tests.
func (f *Flights) noteProblems(ctx context.Context, u *work.Unit, s stepOf, in StepResult) error {
	var problems []definition.Problem
	if in.Code == CodeAccessRefused || in.Code == CodeUnreachable {
		f.logUnreadable(ctx, s.flight.ID, in.Code)
		why, err := f.whyUnreadable(ctx, u, s.flight.PipelineID, in.Code, isForPull(s.flight))
		if err != nil {
			return err
		}
		problems = append(problems, why)
	}
	if in.LogRefused != "" {
		problems = append(problems, definition.Problem{Severity: definition.SeverityWarning, Code: codeLogNotKept,
			Message: fmt.Sprintf("The log of step %q was not kept whole: %s. The Station that ran the step has all of it in its work directory, for up to seven days.", s.attempt.Step, refusedBecause(in.LogRefused))})
	} else if in.LogUnfinished {
		problems = append(problems, definition.Problem{Severity: definition.SeverityWarning, Code: codeLogNotKept,
			Message: fmt.Sprintf("The log of step %q was not kept: the server did not store it. The Station that ran the step has it in its work directory, for up to seven days.", s.attempt.Step)})
	}
	if why, ok := outputProblem(s, in); ok {
		problems = append(problems, why)
	}
	if why, ok := listProblem(s, in); ok {
		problems = append(problems, why)
	}
	if p, ok := testsNotRead(s, in); ok {
		problems = append(problems, p)
	}
	return noteFlight(ctx, u, s.flight.ID, problems)
}

// maxFlightProblems is the most problems a Flight holds (flights_problems_check).
const maxFlightProblems = 100

// noteFlight adds to the problems of a Flight that has not ended. It reads the ones the Flight holds under its row lock, in the unit
// that writes them, so that steps that end at the same moment each keep what they say.
func noteFlight(ctx context.Context, u *work.Unit, flightID uuid.UUID, said []definition.Problem) error {
	if len(said) == 0 {
		return nil
	}
	db := pipelinesdb.New(u.Tx())
	row, err := db.LockFlight(ctx, pipelinesdb.LockFlightParams{OrgID: u.Organization(), ID: flightID})
	if err != nil {
		return err
	}
	var held []definition.Problem
	if row.Problems != nil {
		if err = json.Unmarshal(row.Problems, &held); err != nil {
			return fmt.Errorf("the problems of a Flight: %w", err)
		}
	}
	all := addProblems(held, said)
	if len(all) == len(held) {
		return nil
	}
	raw, err := json.Marshal(all)
	if err != nil {
		return err
	}
	_, err = db.SetFlightProblems(ctx, pipelinesdb.SetFlightProblemsParams{OrgID: u.Organization(), ID: flightID, Problems: raw})
	return err
}

// addProblems is held with those of said that it does not hold yet, the first maxFlightProblems of them.
func addProblems(held, said []definition.Problem) []definition.Problem {
	for _, p := range said {
		if len(held) < maxFlightProblems && !slices.Contains(held, p) {
			held = append(held, p)
		}
	}
	return held
}

// codeLogNotKept is the code of the problem of a step whose log was not kept.
const codeLogNotKept definition.Code = "log_not_kept"
