package flight

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/client"
)

// leftRig is a Station whose steps end at the time of its clock, against a server that is told what to refuse, and what its log says.
type leftRig struct {
	*rig
	clk  *clock.Fake
	said *bytes.Buffer
}

func newLeftRig(t *testing.T) leftRig {
	t.Helper()
	r := newRig(t, nil, func(out io.Writer, _ agent.Step) (agent.Outcome, error) {
		_, err := io.WriteString(out, "one line\n")
		return agent.Outcome{}, err
	})
	l := leftRig{rig: r, clk: clock.NewFake(endedAt), said: &bytes.Buffer{}}
	r.h.Log = slog.New(slog.NewTextHandler(l.said, nil))
	return l
}

// ends runs a step to its end, its log refused or taken, and answers the name of its log.
func (l leftRig) ends(isRefused bool) string {
	l.t.Helper()
	objs := newFakeObjects() // the objects are an item's own
	l.withObjects(objs)
	objs.failFor = func(sent) error {
		if isRefused {
			return &client.Error{Status: http.StatusUnprocessableEntity, Code: "storage_full"}
		}
		return nil
	}
	w := work(l.t, 3)
	w.Clock = l.clk
	if res, _, err := l.handle(w); err != nil || !res.Reported {
		l.t.Fatalf("%+v, %v", res, err)
	}
	return w.Item.String() + logSuffix
}

// file makes a file beside the logs that was last written so long before the clock's time. It is as long as size says and takes no room.
func (l leftRig) file(name string, age time.Duration, size int64) string {
	l.t.Helper()
	writeWorkspace(l.t, l.dirs.logs, map[string]string{name: ""})
	path, at := filepath.Join(l.dirs.logs, name), l.clk.Now().Add(-age)
	if err := os.Truncate(path, size); err != nil {
		l.t.Fatal(err)
	}
	if err := os.Chtimes(path, at, at); err != nil {
		l.t.Fatal(err)
	}
	return name
}

func (l leftRig) wantLeft(want ...string) {
	l.t.Helper()
	want = slices.Sorted(slices.Values(want))
	if left := leftIn(l.t, l.dirs.logs); !slices.Equal(left, want) {
		l.t.Errorf("left %v, want %v", left, want)
	}
}

// A Station that keeps no result still removes the logs the server refused, once they are old: the end of the next step does it.
func TestRefusedLogsGoWhenAStepEndsAfterTheirSevenDays(t *testing.T) {
	l := newLeftRig(t)
	logs := []string{l.ends(true), l.ends(true), l.ends(true)}
	l.wantLeft(logs...)
	for _, name := range logs { // the disk has the time of the machine, and the Station that of its clock
		if err := os.Chtimes(filepath.Join(l.dirs.logs, name), l.clk.Now(), l.clk.Now()); err != nil {
			t.Fatal(err)
		}
	}
	l.clk.Advance(leftFor - time.Minute)
	l.ends(false)
	l.wantLeft(logs...)
	l.clk.Advance(time.Minute)
	l.ends(false)
	l.wantLeft()
}

// The untaken logs together hold no more than leftMax: the oldest go first, as many as it takes, and the Station's log names each.
func TestTheOldestUntakenLogsGoWhenTheyHoldTooMuch(t *testing.T) {
	l := newLeftRig(t)
	named := func(age time.Duration, size int64) string { return l.file(uuid.NewString()+logSuffix, age, size) }
	third, first, second := named(time.Hour, leftMax/2), named(3*time.Hour, leftMax/2), named(2*time.Hour, leftMax/2)
	l.ends(false)
	l.wantLeft(second, third)
	if said := l.said.String(); strings.Count(said, "level=WARN") != 1 || !strings.Contains(said, "item="+strings.TrimSuffix(first, logSuffix)) {
		t.Errorf("the Station's log says %s", said)
	}
	refused := l.ends(true) // the log of the step that ends counts as well
	l.wantLeft(third, refused)
}

// Neither its age nor the total removes the log of a step that runs or of one whose result is still kept, and neither counts in the total.
func TestTheLogOfARunningStepAndOfAKeptResultStay(t *testing.T) {
	l := newLeftRig(t)
	running, kept, left := uuid.New(), uuid.New(), uuid.NewString()+logSuffix
	if err := l.h.begins(t.Context(), running); err != nil {
		t.Fatal(err)
	}
	want := []string{
		l.file(running.String()+logSuffix, 2*leftFor, leftMax), l.file(kept.String()+logSuffix, 2*leftFor, leftMax),
		l.file(kept.String()+keptSuffix, 2*leftFor, 2), l.file(left, time.Hour, leftMax),
	}
	l.ends(false)
	l.wantLeft(want...)
	l.h.ends(running)
	l.ends(false)
	l.wantLeft(want[1:]...)
}
