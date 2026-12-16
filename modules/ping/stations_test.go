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

// inUnit runs fn in a unit of the module for the test's Organization, as a call of a member.
func inUnit(t *testing.T, w *world, fn func(ctx context.Context, call *api.OrgCall) error) {
	t.Helper()
	err := w.units.Do(t.Context(), w.scope, false, func(ctx context.Context, u *work.Unit) error {
		return fn(ctx, &api.OrgCall{Call: &api.Call{Principal: api.Principal{ID: user7}}, Unit: u})
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A pool that is not an id is refused as unprocessable; a pool that is one queues an echo, answered with the echo and its item.
func TestAMemberQueuesAnEchoForAPool(t *testing.T) {
	w := newWorld(t)
	se := stationEchoesFor(t, w)
	inUnit(t, w, func(ctx context.Context, call *api.OrgCall) error {
		if _, err := se.queue(ctx, call, StationEchoQueue{Pool: "not-a-pool"}); !isUnprocessable(err) {
			t.Errorf("a pool that is not an id: %v", err)
		}
		echo, err := se.queue(ctx, call, StationEchoQueue{Pool: uuid.New().String()})
		if err != nil || echo.ID == "" || echo.Item == "" {
			t.Errorf("queue: %+v, %v", echo, err)
		}
		return nil
	})
}

// A member cancels a queued echo once: the second cancel changes nothing, and an item that is not there is not found. The module's own
// finish records its entry in the unit, and a read or finish of an item that is not there is a conflict.
func TestAMemberCancelsAnEchoOnceAndTheStationAnswersAreConflicts(t *testing.T) {
	w := newWorld(t)
	se := stationEchoesFor(t, w)
	inUnit(t, w, func(ctx context.Context, call *api.OrgCall) error {
		echo, err := se.queue(ctx, call, StationEchoQueue{Pool: uuid.New().String()})
		if err != nil {
			t.Fatal(err)
		}
		item, echoID := mustParse(t, echo.Item), mustParse(t, echo.ID)
		if out, cerr := se.canceled(ctx, call.Unit, item); cerr != nil || !out.Canceled {
			t.Errorf("cancel of a queued echo: %+v, %v", out, cerr)
		}
		if out, cerr := se.canceled(ctx, call.Unit, item); cerr != nil || out.Canceled {
			t.Errorf("cancel of a final echo: %+v, %v", out, cerr)
		}
		if err = finalize(ctx, call.Unit, item, echoID, StationEchoResult{Fence: 1, Outcome: stations.OutcomeFailed, Code: "no_match"}); err != nil {
			t.Errorf("the module's finish of its echo: %v", err)
		}
		return nil
	})
	inUnit(t, w, func(ctx context.Context, call *api.OrgCall) error {
		if _, err := se.canceled(ctx, call.Unit, uuid.New()); !isNotFound(err) {
			t.Errorf("cancel of an item that is not there: %v", err)
		}
		if _, err := se.held(ctx, call.Unit, uuid.New(), 1); !isConflict(err) {
			t.Errorf("a read of an item that is not there: %v", err)
		}
		finish := StationEchoResult{Fence: 1, Outcome: stations.OutcomeSucceeded, Code: "ok"}
		if _, err := se.finished(ctx, call.Unit, uuid.New(), finish); !isConflict(err) {
			t.Errorf("a finish of an item that is not there: %v", err)
		}
		return nil
	})
}

// A route given no item, or a Station's route in a unit that is not a Station's, answers as an item the Station does not hold.
func TestTheStationRoutesRefuseARequestWithNoItem(t *testing.T) {
	w := newWorld(t)
	se := stationEchoesFor(t, w)
	inUnit(t, w, func(ctx context.Context, call *api.OrgCall) error {
		if _, err := se.cancel(ctx, call, api.None{}); !isNotFound(err) {
			t.Errorf("cancel with no item: %v", err)
		}
		if _, err := se.get(ctx, call, StationEchoFence{Fence: 1}); !isConflict(err) {
			t.Errorf("a read with no item: %v", err)
		}
		finish := StationEchoResult{Fence: 1, Outcome: stations.OutcomeSucceeded, Code: "ok"}
		if _, err := se.finish(ctx, call, finish); !isConflict(err) {
			t.Errorf("a finish with no item: %v", err)
		}
		return nil
	})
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

func mustParse(t *testing.T, s string) uuid.UUID {
	t.Helper()
	id, err := uuid.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return id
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

// The module's finish writes its own entry, ping.station_echo.finished, naming the echo and the result, in the unit that finishes it:
// the queue records none of it. The entry is read from the test's ledger after the unit commits.
func TestTheModulesFinishWritesItsEntryInTheSameUnit(t *testing.T) {
	w := newWorld(t)
	se := stationEchoesFor(t, w)
	var echoID, item uuid.UUID
	inUnit(t, w, func(ctx context.Context, call *api.OrgCall) error {
		echo, err := se.queue(ctx, call, StationEchoQueue{Pool: uuid.New().String()})
		if err != nil {
			t.Fatal(err)
		}
		echoID, item = mustParse(t, echo.ID), mustParse(t, echo.Item)
		return nil
	})
	before := len(w.rec.Entries())
	inUnit(t, w, func(ctx context.Context, call *api.OrgCall) error {
		return finalize(ctx, call.Unit, item, echoID, StationEchoResult{Fence: 1, Outcome: stations.OutcomeSucceeded, Code: "ok"})
	})
	entries := w.rec.Entries()
	if len(entries) != before+1 {
		t.Fatalf("the finish wrote %d entries, want 1", len(entries)-before)
	}
	got := entries[len(entries)-1]
	if got.Kind != KindStationEchoFinished || got.Target.ID != echoID {
		t.Errorf("the entry is %+v, want %s of the echo %v", got, KindStationEchoFinished, echoID)
	}
}
