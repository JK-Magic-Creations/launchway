package ping

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// stationEchoesFor makes the module's Station echoes on a queue of the test's recorder, in the module's units of work.
func stationEchoesFor(t *testing.T, w *world) stationEchoes {
	t.Helper()
	q, err := stations.New(stations.Config{Clock: clock.NewFake(time.Now()), Recorder: w.rec, ModuleKinds: map[string]string{KindStationEcho: Name}})
	if err != nil {
		t.Fatal(err)
	}
	return stationEchoes{units: q.Units(func(context.Context, tenancy.Tx, tenancy.Scope, uuid.UUID, string) error { return nil })}
}

// A member queues an echo for a pool, cancels it once, and not again; a route given no item, or an item that is not there, says so.
// The Stations' routes refuse a caller that is not a Station, with the answer of a missing item.
func TestTheStationEchoesQueueCancelAndRefuseWhatTheyDoNotOwn(t *testing.T) {
	w := newWorld(t)
	se := stationEchoesFor(t, w)
	pool := uuid.New()
	var echo StationEchoQueued
	err := w.units.Do(t.Context(), w.scope, false, func(ctx context.Context, u *work.Unit) error {
		call := &api.OrgCall{Call: &api.Call{Principal: api.Principal{ID: user7}}, Unit: u}
		if _, err := se.queue(ctx, call, StationEchoQueue{Pool: "not-a-pool"}); !isUnprocessable(err) {
			t.Errorf("a pool that is not an id: %v", err)
		}
		var err error
		echo, err = se.queue(ctx, call, StationEchoQueue{Pool: pool.String()})
		if err != nil || echo.ID == "" || echo.Item == "" {
			t.Fatalf("queue: %+v, %v", echo, err)
		}
		if _, err = se.cancel(ctx, call, api.None{}); !isNotFound(err) {
			t.Errorf("cancel with no item: %v", err)
		}
		item, err := uuid.Parse(echo.Item)
		if err != nil {
			t.Fatal(err)
		}
		if out, err := se.canceled(ctx, u, item); err != nil || !out.Canceled {
			t.Errorf("cancel of a queued echo: %+v, %v", out, err)
		}
		if out, err := se.canceled(ctx, u, item); err != nil || out.Canceled {
			t.Errorf("cancel of a final echo: %+v, %v", out, err)
		}
		echoID, err := uuid.Parse(echo.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err := finalize(ctx, u, item, echoID, StationEchoResult{Fence: 1, Outcome: stations.OutcomeFailed, Code: "no_match"}); err != nil {
			t.Errorf("the module's finish of its echo: %v", err)
		}
		if _, err := se.canceled(ctx, u, uuid.New()); !isNotFound(err) {
			t.Errorf("cancel of an item that is not there: %v", err)
		}
		if _, err := se.held(ctx, u, uuid.New(), 1); !isConflict(err) {
			t.Errorf("a read of an item that is not there: %v", err)
		}
		if _, err := se.finished(ctx, u, uuid.New(), StationEchoResult{Fence: 1, Outcome: stations.OutcomeSucceeded, Code: "ok"}); !isConflict(err) {
			t.Errorf("a finish of an item that is not there: %v", err)
		}
		if _, err = se.get(ctx, call, StationEchoFence{Fence: 1}); !isConflict(err) {
			t.Errorf("a read with no item: %v", err)
		}
		if _, err = se.finish(ctx, call, StationEchoResult{Fence: 1, Outcome: stations.OutcomeSucceeded, Code: "ok"}); !isConflict(err) {
			t.Errorf("a finish with no item: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// isUnprocessable, isNotFound and isConflict say what an answer of the API is.
func isUnprocessable(err error) bool { return answerCode(err) == "unprocessable" }
func isNotFound(err error) bool      { return answerCode(err) == "not_found" }
func isConflict(err error) bool      { return answerCode(err) == "conflict" }

func answerCode(err error) string {
	var e *api.Error
	if errors.As(err, &e) {
		return e.Code()
	}
	return ""
}

// The queue's answers map to the answers of the Stations' routes: a conflict for an item the Station does not hold, not found for one
// that is not there, unprocessable for a result the queue refuses; any other failure is passed on as it is.
func TestTheQueuesAnswersBecomeTheRoutesAnswers(t *testing.T) {
	for _, c := range []struct {
		in   error
		code string
	}{
		{stations.ErrFence, "conflict"}, {stations.ErrConflict, "conflict"}, {stations.ErrNotFound, "not_found"}, {stations.ErrOutcome, "unprocessable"},
	} {
		if got := answerCode(stationEchoError(c.in)); got != c.code {
			t.Errorf("%v: %q, want %q", c.in, got, c.code)
		}
	}
	if err := stationEchoError(stations.ErrItem); !errors.Is(err, stations.ErrItem) {
		t.Errorf("an error the routes do not name: %v", err)
	}
}
