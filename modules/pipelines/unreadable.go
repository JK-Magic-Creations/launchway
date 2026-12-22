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

// logUnreadable says once in the server's log that a Station could not read the repository of a Flight, and why, by the code.
func (f *Flights) logUnreadable(ctx context.Context, flightID uuid.UUID, code string) {
	if f.log != nil {
		f.log.InfoContext(ctx, "a Station could not read the repository of a Flight", "flight", flightID, "reason", code)
	}
}

// noteUnreadable keeps on the Flight that a step's checkout could not read the repository, where an operator looks; the first such
// problem stays.
func (f *Flights) noteUnreadable(ctx context.Context, u *work.Unit, flightID uuid.UUID, code string) error {
	if code != CodeAccessRefused && code != CodeUnreachable {
		return nil
	}
	f.logUnreadable(ctx, flightID, code)
	raw, err := json.Marshal([]definition.Problem{unreadable(code)})
	if err != nil {
		return err
	}
	_, err = pipelinesdb.New(u.Tx()).NoteFlightProblems(ctx, pipelinesdb.NoteFlightProblemsParams{OrgID: u.Organization(), ID: flightID, Problems: raw})
	return err
}
