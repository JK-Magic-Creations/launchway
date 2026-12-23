package flight

import (
	"context"
	"io"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/client"
)

// A server that answers 5xx to every part of a log does not hold a step for ever: the call is tried until its own limit, and the step ends. Its
// result waits for the log for an hour, and then says that the log is unfinished.
func TestAStepWhoseLogTheServerNeverTakesStillEnds(t *testing.T) {
	r := newRig(t, nil, func(w io.Writer, _ agent.Step) (agent.Outcome, error) {
		_, err := io.WriteString(w, "output of the step\n")
		return agent.Outcome{}, err
	})
	objs := newFakeObjects()
	objs.failFor = func(sent) error { return &client.Error{Status: http.StatusInternalServerError} }
	r.withObjects(objs)
	r.h.SendLimit = 20 * time.Millisecond
	clk := clock.NewFake(endedAt)
	w := work(t, 1)
	w.Clock = clk
	w.Retry = func(ctx context.Context, what string, call func(context.Context) error) error {
		err := call(ctx)
		// As the agent does while the server answers that it is in trouble, until the context ends.
		for err != nil && ctx.Err() == nil {
			err = call(ctx)
		}
		return err
	}
	if res, err := r.h.Handle(t.Context(), w); err != nil || !res.Reported || !hasKept(r.h) || slices.Contains(r.m.parts(), "step-result") {
		t.Fatalf("%+v, %v; kept %v; the calls %v", res, err, hasKept(r.h), r.m.parts())
	}
	clk.Advance(logWait)
	if err := r.h.Deliver(t.Context(), agent.Work{Clock: clk, Retry: w.Retry}); err != nil || hasKept(r.h) {
		t.Fatalf("after the hour: %v, kept %v", err, hasKept(r.h))
	}
	if got := r.lastResult(); got.Outcome != outcomeSucceeded || !got.LogUnfinished {
		t.Fatalf("the result: %+v", got)
	}
}
