package flight

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
)

// A Station that was killed in the middle of a step leaves the step's checkout. It need not get that step again, so the start
// removes it and the step's log, and leaves what is no item's.
func TestTheStartRemovesTheCheckoutsAnEarlierRunLeft(t *testing.T) {
	r := newRig(t, nil, nil)
	left := filepath.Join(r.dirs.ws, uuid.NewString(), "src")
	other := filepath.Join(r.dirs.ws, "not-a-workspace")
	for _, dir := range []string{left, other} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(left, "main.go"), []byte("package main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	log, keep := filepath.Join(r.dirs.logs, uuid.NewString()+".log"), filepath.Join(r.dirs.logs, "station.log")
	if err := os.MkdirAll(r.dirs.logs, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{log, keep} {
		if err := os.WriteFile(file, []byte("output of a step\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.h.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Dir(left)); !os.IsNotExist(err) {
		t.Errorf("the checkout stayed: %v", err)
	}
	if _, err := os.Stat(log); !os.IsNotExist(err) {
		t.Errorf("the step's log stayed: %v", err)
	}
	for _, stays := range []string{other, keep} {
		if _, err := os.Stat(stays); err != nil {
			t.Errorf("what is no item's: %v", err)
		}
	}
}

// A Station asks the same as it stops: the logs of the steps it ran are then still there to read.
func TestAStopKeepsTheLogsOfTheRunsOwnSteps(t *testing.T) {
	r := newRig(t, nil, nil)
	w := work(t, 1)
	if _, _, err := r.handle(w); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(r.dirs.logs, w.Item.String()+".log")
	if _, err := os.Stat(log); err != nil {
		t.Fatalf("the step wrote no log: %v", err)
	}
	if err := r.h.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(log); err != nil {
		t.Errorf("the log went: %v", err)
	}
}

// endsNothing is an executor that cannot end what an earlier run left.
type endsNothing struct{ *fakeExec }

func (endsNothing) EndLeft(context.Context, string) error {
	return errors.New("the runtime does not answer")
}

// While the old containers may still run, their checkouts and logs stay.
func TestNothingIsRemovedWhileTheOldStepsCannotBeEnded(t *testing.T) {
	r := newRig(t, nil, nil)
	left := filepath.Join(r.dirs.ws, uuid.NewString())
	if err := os.Mkdir(left, 0o700); err != nil {
		t.Fatal(err)
	}
	h := NewStepHandler(endsNothing{r.e}, r.g, callerOfModule(r.m), r.dirs.ws, r.dirs.logs)
	if err := h.Recover(t.Context()); err == nil {
		t.Fatal("recovered although the steps were not ended")
	}
	if _, err := os.Stat(left); err != nil {
		t.Errorf("the checkout went: %v", err)
	}
}
