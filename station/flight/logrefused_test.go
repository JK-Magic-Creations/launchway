package flight

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/client"
)

// refusals are the answers of a server that takes no more of a log, by the word the result says it with: the problem, what the Station's log
// and the end of the file say, and how often the part is sent.
var refusals = map[string]struct {
	status int
	code   string
	says   string
	times  int
}{
	"quota":    {http.StatusUnprocessableEntity, "storage_full", "the storage of the Organization is used up", 1},
	"size":     {http.StatusUnprocessableEntity, "object_too_large", "larger than the Organization allows", 1},
	"parts":    {http.StatusUnprocessableEntity, "object_too_many_parts", "the most parts", 1},
	"checksum": {http.StatusBadRequest, "digest_mismatch", "did not arrive as it was sent", 2},
	"other":    {http.StatusUnprocessableEntity, "unprocessable", "refused it", 1},
}

// threeParts is the output of a step that is sent in three parts, the last of them short.
var threeParts = strings.Repeat("0123456789abcde\n", (2*LogChunk+LogChunk/2)/16)

// A log the server takes no more of is not taken: its file stays whole and says why at its end, the result names the cause, the part that was
// sent before is not ended as if it were all, a refused part is not sent for ever, and the step's artifacts are sent as ever.
func TestALogTheServerRefusesStaysAndTheResultSaysWhy(t *testing.T) {
	for cause := range refusals {
		for name, from := range map[string]int64{"the first part": 0, "a later part": LogChunk} {
			t.Run(cause+" "+name, func(t *testing.T) { refusedFrom(t, cause, from) })
		}
	}
}

// refusedFrom runs a step whose log the server refuses for the cause from an offset on.
func refusedFrom(t *testing.T, cause string, from int64) {
	t.Helper()
	c := refusals[cause]
	r := newRig(t, func(w *stepWork) { w.Artifacts = []artifactWork{{Name: "dist", Paths: []string{"dist/"}}} },
		func(out io.Writer, s agent.Step) (agent.Outcome, error) {
			writeWorkspace(t, s.Workspace, map[string]string{"dist/app": "app"})
			_, err := io.WriteString(out, threeParts)
			return agent.Outcome{}, err
		})
	objs, refused := newFakeObjects(), 0
	objs.failFor = func(s sent) error {
		if s.kind != "append" || s.offset < from {
			return nil
		}
		if refused++; refused > 5 {
			return errors.New("the same part is sent for ever")
		}
		return &client.Error{Status: c.status, Code: c.code}
	}
	r.withObjects(objs)
	var said bytes.Buffer
	r.h.Log = slog.New(slog.NewTextHandler(&said, nil))
	w := work(t, 3)
	res, report, err := r.handle(w)
	if err != nil || !res.Reported || report.Outcome != "succeeded" || len(report.Artifacts) != 1 {
		t.Fatalf("%+v, %+v, %v", res, report, err)
	}
	if !report.LogUnfinished || report.LogRefused != cause {
		t.Errorf("the result says unfinished %v, refused %q", report.LogUnfinished, report.LogRefused)
	}
	if refused != c.times || slices.ContainsFunc(objs.callsOf("commit"), func(s sent) bool { return s.name == logName }) {
		t.Errorf("the part was sent %d times, want %d; the ends: %+v", refused, c.times, objs.callsOf("commit"))
	}
	if got := objs.object(logName); int64(len(got)) != from {
		t.Errorf("the server holds %d bytes, want %d", len(got), from)
	}
	leftWhole(t, r.dirs.logs, w.Item.String()+logSuffix, said.String(), c.says)
}

// leftWhole checks that the file of a refused log is there, whole, and that its end and the Station's log say why it was refused.
func leftWhole(t *testing.T, dir, file, said, why string) {
	t.Helper()
	kept, err := fs.ReadFile(os.DirFS(dir), file)
	if err != nil {
		t.Fatalf("the file of the log went: %v", err)
	}
	if _, end, whole := strings.Cut(string(kept), threeParts); !whole || !strings.Contains(end, why) {
		t.Errorf("the file holds %d bytes and ends %q", len(kept), kept[max(0, len(kept)-200):])
	}
	if !strings.Contains(said, why) {
		t.Errorf("the Station's log says %s", said)
	}
}

// A part that was damaged on the way is sent once more, and the log is whole.
func TestAPartThatWasDamagedOnTheWayIsSentOnceMore(t *testing.T) {
	r := newRig(t, nil, func(out io.Writer, _ agent.Step) (agent.Outcome, error) {
		_, err := io.WriteString(out, threeParts)
		return agent.Outcome{}, err
	})
	objs, damaged := newFakeObjects(), false
	objs.failFor = func(s sent) error {
		if s.kind == "append" && s.offset == LogChunk && !damaged {
			damaged = true
			return &client.Error{Status: http.StatusBadRequest, Code: "digest_mismatch"}
		}
		return nil
	}
	r.withObjects(objs)
	w := work(t, 3)
	_, report, err := r.handle(w)
	if err != nil || report.LogUnfinished || report.LogRefused != "" || !damaged {
		t.Fatalf("%+v, %v", report, err)
	}
	if got := objs.object(logName); !strings.Contains(string(got), threeParts) || len(leftIn(t, r.dirs.logs)) != 0 {
		t.Errorf("the server holds %d bytes, and the Station has %v", len(got), leftIn(t, r.dirs.logs))
	}
}

// A server that does not know why a log was refused refuses the result for the field. The result goes again without it, once.
func TestAnOlderServerIsToldTheResultWithoutTheCause(t *testing.T) {
	for _, status := range []int{http.StatusBadRequest, http.StatusUnprocessableEntity} {
		r := newRig(t, nil, func(out io.Writer, _ agent.Step) (agent.Outcome, error) {
			_, err := io.WriteString(out, "one line\n")
			return agent.Outcome{}, err
		})
		objs := newFakeObjects()
		objs.failFor = func(sent) error { return &client.Error{Status: http.StatusUnprocessableEntity, Code: "unprocessable"} }
		r.withObjects(objs)
		r.m.sequence = map[string][]error{"step-result": {&client.Error{Status: status, Code: "invalid_request"}}}
		res, report, err := r.handle(work(t, 3))
		if err != nil || !res.Reported || !report.LogUnfinished || report.LogRefused != "" {
			t.Errorf("%d: %+v, %+v, %v", status, res, report, err)
		}
		if n := len(r.m.parts()); n != 3 { // the step, the result, the result again
			t.Errorf("%d: the calls were %v", status, r.m.parts())
		}
	}
}

// A kept result whose log the server refuses when the Station starts again is sent with the cause, and the log stays.
func TestAKeptLogTheServerRefusesAfterARestartStays(t *testing.T) {
	r, objs, w, disk := endedRun(t, 1, 0)
	objs.failFor = func(s sent) error {
		if s.kind == "append" {
			return &client.Error{Status: http.StatusUnprocessableEntity, Code: "storage_full"}
		}
		return nil
	}
	h := r.startedAgain(disk, objs, io.Discard)
	if err := h.Deliver(t.Context(), agent.Work{Clock: w.Clock}); err != nil {
		t.Fatal(err)
	}
	if out := r.lastResult(); !out.LogUnfinished || out.LogRefused != "quota" || len(out.Artifacts) != 1 {
		t.Errorf("the result: %+v", out)
	}
	if left := onDisk(t, disk); hasKept(h) || !slices.Equal(left, []string{w.Item.String() + logSuffix}) {
		t.Errorf("left %v", left)
	}
}

// A log the server did not take stays for its seven days, also when the Station is started again, and goes at the first start after them.
func TestALogTheServerDidNotTakeOutlivesARestart(t *testing.T) {
	r, objs, w, disk := endedRun(t, 1, 0)
	objs.failFor = func(sent) error { return &client.Error{Status: http.StatusUnprocessableEntity, Code: "storage_full"} }
	h := r.startedAgain(disk, objs, io.Discard)
	if err := h.Deliver(t.Context(), agent.Work{Clock: w.Clock}); err != nil {
		t.Fatal(err)
	}
	log := w.Item.String() + logSuffix
	setAge := func(age time.Duration) {
		at := w.Clock.Now().Add(-age)
		if err := os.Chtimes(filepath.Join(disk[1], log), at, at); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		age  time.Duration
		want []string
	}{{leftFor - time.Hour, []string{log}}, {leftFor, nil}} {
		setAge(c.age)
		h = r.startedAgain(disk, objs, io.Discard)
		if err := h.Deliver(t.Context(), agent.Work{Clock: w.Clock}); err != nil {
			t.Fatal(err)
		}
		if left := onDisk(t, disk); !slices.Equal(left, c.want) {
			t.Errorf("after a restart %s later: %v, want %v", c.age, left, c.want)
		}
	}
}

// The log a step of the same item left is not part of the log of the item's next step.
func TestAStepThatIsGivenAgainStartsWithAnEmptyLog(t *testing.T) {
	r := newRig(t, nil, func(out io.Writer, _ agent.Step) (agent.Outcome, error) {
		_, err := io.WriteString(out, "the second run\n")
		return agent.Outcome{}, err
	})
	objs := newFakeObjects()
	r.withObjects(objs)
	w := work(t, 3)
	writeWorkspace(t, r.dirs.logs, map[string]string{w.Item.String() + logSuffix: "the first run\n", uuid.NewString() + logSuffix: "another item\n"})
	if _, _, err := r.handle(w); err != nil {
		t.Fatal(err)
	}
	if got := string(objs.object(logName)); strings.Contains(got, "the first run") || !strings.Contains(got, "the second run") {
		t.Errorf("the server holds %q", got)
	}
	if len(leftIn(t, r.dirs.logs)) != 1 {
		t.Errorf("left %v", leftIn(t, r.dirs.logs))
	}
}
