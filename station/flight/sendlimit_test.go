package flight

import (
	"context"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/client"
)

// A server that answers 5xx to every part of a log does not hold a step for ever: the call is tried until its own limit, the step reports
// its real outcome, and the result says the log is unfinished.
func TestAStepWhoseLogTheServerNeverTakesStillEnds(t *testing.T) {
	r := newRig(t, nil, func(w io.Writer, _ agent.Step) (agent.Outcome, error) {
		_, err := io.WriteString(w, "output of the step\n")
		return agent.Outcome{}, err
	})
	objs := newFakeObjects()
	objs.failFor = func(sent) error { return &client.Error{Status: http.StatusInternalServerError} }
	r.withObjects(objs)
	r.h.SendLimit = 20 * time.Millisecond
	w := work(t, 1)
	w.Retry = func(ctx context.Context, what string, call func(context.Context) error) error {
		err := call(ctx)
		// As the agent does while the server answers that it is in trouble, until the context ends; the report has no limit and succeeds.
		for what == "the end of the log to reach the server" && err != nil && ctx.Err() == nil {
			err = call(ctx)
		}
		return err
	}
	res, report, err := r.handle(w)
	if err != nil || !res.Reported || report.Outcome != "succeeded" || !report.LogUnfinished {
		t.Fatalf("%+v, %+v, %v", res, report, err)
	}
}
