package pipelines

import (
	"context"
	"maps"
	"strconv"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// The variables every step reads of its run. They are made here and nowhere else, but for the time of the commit, which only the Station that
// has it checked out knows (station/flight). They are values of the environment, never placed into a script, so a branch whose name is a
// command stays a name. A file cannot set a name that starts LAUNCHWAY_; CI and LAUNCHWAY it can, and what it writes stays.
//
// The page "What a step can read" of the reference lists them, held to variablesOfRun by a test.

// variablesOfRun are the variables of a step, all of them for every step: one that has no value for this run is there and empty, so that a
// script under set -u can ask for it.
func variablesOfRun(s stepOf) map[string]string {
	out := map[string]string{
		"CI": "true", "LAUNCHWAY": "true",
		"LAUNCHWAY_RUN_ID": s.flight.ID.String(), "LAUNCHWAY_RUN_NUMBER": strconv.FormatInt(s.flight.Number, 10),
		"LAUNCHWAY_PIPELINE": s.pipe.Name, "LAUNCHWAY_STEP": s.attempt.Step, "LAUNCHWAY_ATTEMPT": strconv.Itoa(int(s.attempt.Attempt)),
		"LAUNCHWAY_EVENT": eventOf(s.flight), "LAUNCHWAY_REF": fullRefOf(s.flight), "LAUNCHWAY_COMMIT": deref(s.flight.Revision),
		"LAUNCHWAY_BRANCH": "", "LAUNCHWAY_TAG": "", "LAUNCHWAY_PULL_REQUEST": "", "LAUNCHWAY_PULL_REQUEST_INTO": "", "LAUNCHWAY_PULL_REQUEST_HEAD": "",
	}
	switch refKindOf(s.flight) {
	case RefBranch:
		out["LAUNCHWAY_BRANCH"] = s.flight.Ref
	case RefTag:
		out["LAUNCHWAY_TAG"] = s.flight.Ref
	}
	if p := s.pull; p != nil {
		out["LAUNCHWAY_PULL_REQUEST"], out["LAUNCHWAY_PULL_REQUEST_INTO"], out["LAUNCHWAY_PULL_REQUEST_HEAD"] = strconv.FormatInt(p.Number, 10), p.Into, p.Head
	}
	return out
}

// stepEnv is the whole environment of a step but for its secrets: what the file writes over what the run says, and for a step that runs after
// a failure, or always, how the Flight stands.
func stepEnv(ctx context.Context, u *work.Unit, s stepOf, written map[string]string) (map[string]string, error) {
	out := variablesOfRun(s)
	partVariables(s, out)
	if err := inputEnv(ctx, u, s.flight.ID, out); err != nil {
		return nil, err
	}
	maps.Copy(out, written)
	if s.step().After == "" {
		return out, nil
	}
	return out, standing(ctx, u, s, out)
}

// The variables a step that runs after a failure, or always, reads how the Flight stands from: failed, canceled or succeeded so far, and the
// names of the steps that failed, at most failedShown, with a comma between them.
const (
	envFlightState = "LAUNCHWAY_FLIGHT_STATE"
	envFailedSteps = "LAUNCHWAY_FAILED_STEPS"
	failedShown    = 20
)

// standing adds how the Flight stands to the variables of a step.
func standing(ctx context.Context, u *work.Unit, s stepOf, env map[string]string) error {
	rows, err := pipelinesdb.New(u.Tx()).LatestAttempts(ctx, pipelinesdb.LatestAttemptsParams{OrgID: u.Organization(), FlightID: s.flight.ID})
	if err != nil {
		return err
	}
	var failed []string
	state := flight.Succeeded
	for _, r := range rows {
		if got := resultOf(r); got.Status == flight.StepFailed {
			failed = append(failed, r.Step)
			if !got.AllowedFailure {
				state = flight.Failed
			}
		}
	}
	if s.flight.IsCancelRequested {
		state = flight.Canceled
	}
	env[envFlightState], env[envFailedSteps] = string(state), strings.Join(failed[:min(len(failed), failedShown)], ",")
	return nil
}
