package flight

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/client"
)

// pastLimit is the Retry of a Station whose send limit passed while the server was still in trouble.
func pastLimit(ctx context.Context, _ string, call func(context.Context) error) error {
	if err := call(ctx); err != nil {
		return errors.Join(err, context.DeadlineExceeded)
	}
	return nil
}

var serverTrouble = map[string]*client.Error{
	"in trouble":      {Status: http.StatusServiceUnavailable},
	"asked too often": {Status: http.StatusTooManyRequests},
	"a wrong clock":   {Status: http.StatusUnauthorized, Code: "clock_skew"},
}

// A server that is still in trouble when the send limit passes has not said no: nothing of the step is lost, and the next start
// sends the true result, with the log and the files.
func TestAResultTheServerCouldNotTakeIsDeliveredAtTheNextStart(t *testing.T) {
	whole, want, _, _ := endedRun(t, 0, 0)
	for name, trouble := range serverTrouble {
		for what, everywhere := range map[string]bool{"for the result": false, "for everything": true} {
			t.Run(name+" "+what, func(t *testing.T) {
				r, objs, w, disk := endedRun(t, 1, 0)
				r.m.failure = map[string]error{"step-result": trouble}
				if everywhere {
					objs.failFor = func(sent) error { return trouble }
				}
				h := r.startedAgain(disk, objs, io.Discard)
				if err := h.Deliver(t.Context(), agent.Work{Clock: w.Clock, Retry: pastLimit}); err != nil {
					t.Fatal(err)
				}
				if !hasKept(h) || len(leftIn(t, disk[0])) != 1 || len(leftIn(t, disk[1])) != 2 {
					t.Fatalf("kept %v, left %v", hasKept(h), onDisk(t, disk))
				}
				r.m.failure, objs.failFor = nil, nil
				h = r.startedAgain(disk, objs, io.Discard)
				if err := h.Deliver(t.Context(), agent.Work{Clock: w.Clock, Retry: pastLimit}); err != nil {
					t.Fatal(err)
				}
				r.wantDelivered(1, whole.lastResult(), objs, want)
				if hasKept(h) || len(onDisk(t, disk)) != 0 {
					t.Errorf("left %v", onDisk(t, disk))
				}
			})
		}
	}
}

// The Station's own clock alone does not make a result too old: it is sent first, and one that is far ahead loses nothing.
func TestAClockThatIsADayAheadLosesNothing(t *testing.T) {
	r, objs, _, disk := endedRun(t, 1, 0)
	h := r.startedAgain(disk, objs, io.Discard)
	if err := h.Deliver(t.Context(), agent.Work{Clock: clock.NewFake(endedAt.Add(2 * keptFor)), Retry: pastLimit}); err != nil {
		t.Fatal(err)
	}
	if got := r.lastResult(); got.Outcome != outcomeSucceeded || len(got.Outputs) == 0 || hasKept(h) || len(onDisk(t, disk)) != 0 {
		t.Errorf("%+v; left %v", got, onDisk(t, disk))
	}
}

// A result that says no time it ended is aged from when its file was written, and that time stays though the file is written again.
func TestAKeptResultWithNoEndTimeIsAgedFromItsFile(t *testing.T) {
	r, objs, w, disk := endedRun(t, 1, 0)
	h := r.startedAgain(disk, objs, io.Discard)
	k, err := readKept(disk[1], w.Item.String()+keptSuffix)
	if err != nil {
		t.Fatal(err)
	}
	k.EndedAt = time.Time{}
	h.keep(k)
	if err = os.Chtimes(filepath.Join(disk[1], w.Item.String()+keptSuffix), endedAt, endedAt); err != nil {
		t.Fatal(err)
	}
	trouble := serverTrouble["in trouble"]
	r.m.failure, objs.failFor = map[string]error{"step-result": trouble}, func(sent) error { return trouble }
	for _, at := range []time.Duration{time.Hour, keptFor - time.Minute} {
		if err = h.Deliver(t.Context(), agent.Work{Clock: clock.NewFake(endedAt.Add(at)), Retry: pastLimit}); err != nil {
			t.Fatal(err)
		}
		if !hasKept(h) || len(leftIn(t, disk[0])) != 1 {
			t.Fatalf("after %s: left %v", at, onDisk(t, disk))
		}
	}
	if err = h.Deliver(t.Context(), agent.Work{Clock: clock.NewFake(endedAt.Add(keptFor)), Retry: pastLimit}); err != nil {
		t.Fatal(err)
	}
	if hasKept(h) || !slices.Equal(onDisk(t, disk), []string{w.Item.String() + logSuffix}) { // the server did not take the log
		t.Errorf("a day after its file was written: left %v", onDisk(t, disk))
	}
}

// A file whose name is another way of writing an item's id is no kept result of that item: it goes alone, and the item's result,
// checkout and log stay.
func TestAKeptFileUnderAnotherNameRemovesOnlyItself(t *testing.T) {
	r, objs, w, disk := endedRun(t, 1, 0)
	r.m.failure = map[string]error{"step-result": serverTrouble["in trouble"]}
	objs.failFor = func(sent) error { return serverTrouble["in trouble"] }
	h := r.startedAgain(disk, objs, io.Discard)
	other := []string{"{" + w.Item.String() + "}" + keptSuffix, "urn:uuid:" + w.Item.String() + keptSuffix, uuid.NewString() + "x" + keptSuffix}
	for _, name := range other {
		writeWorkspace(t, disk[1], map[string]string{name: "{"})
	}
	if err := os.Mkdir(filepath.Join(disk[1], "folder"+keptSuffix), 0o700); err != nil {
		t.Fatal(err)
	}
	writeWorkspace(t, disk[1], map[string]string{"folder" + keptSuffix + "/in": "x"})
	if err := h.Deliver(t.Context(), agent.Work{Clock: w.Clock, Retry: pastLimit}); err != nil {
		t.Fatal(err)
	}
	for _, name := range other {
		if _, err := os.Stat(filepath.Join(disk[1], name)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s stays: %v", name, err)
		}
	}
	if !hasKept(h) || len(leftIn(t, disk[0])) != 1 {
		t.Fatalf("the item's own went with them: %v", onDisk(t, disk))
	}
	r.m.failure, objs.failFor = nil, nil
	if err := h.Deliver(t.Context(), agent.Work{Clock: w.Clock}); err != nil || hasKept(h) {
		t.Errorf("%v, kept %v: %v", err, hasKept(h), leftIn(t, disk[1]))
	}
}
