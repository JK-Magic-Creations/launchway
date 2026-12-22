package pipelines

import (
	"context"
	"encoding/json"
	"log/slog"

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
// no longer its repository's own (the repository was renamed or moved) says so: no credential is made for such an address.
func (f *Flights) whyUnreadable(ctx context.Context, u *work.Unit, pipelineID uuid.UUID, code string) (definition.Problem, error) {
	why := unreadable(code)
	if code != CodeAccessRefused && code != CodeGitFailed {
		return why, nil
	}
	pr, err := pipelinesdb.New(u.Tx()).GetPipelineByID(ctx, pipelinesdb.GetPipelineByIDParams{OrgID: u.Organization(), ID: pipelineID})
	if err != nil {
		return why, err
	}
	_, _, stale, err := f.linkAndGrants(ctx, u, pr)
	if stale {
		why.Message = "The Station could not read the repository: the pipeline's address is no longer its repository's (it was renamed or moved). Change the pipeline's repository_url to the repository's address."
	}
	return why, err
}

// noteUnreadable keeps on the Flight that a step's checkout could not read the repository, where an operator looks; the first such
// problem stays.
func (f *Flights) noteUnreadable(ctx context.Context, u *work.Unit, flightID, pipelineID uuid.UUID, code string) error {
	if code != CodeAccessRefused && code != CodeUnreachable {
		return nil
	}
	f.logUnreadable(ctx, flightID, code)
	why, err := f.whyUnreadable(ctx, u, pipelineID, code)
	if err != nil {
		return err
	}
	raw, err := json.Marshal([]definition.Problem{why})
	if err != nil {
		return err
	}
	_, err = pipelinesdb.New(u.Tx()).NoteFlightProblems(ctx, pipelinesdb.NoteFlightProblemsParams{OrgID: u.Organization(), ID: flightID, Problems: raw})
	return err
}
