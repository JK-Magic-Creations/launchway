package flight

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/client"
)

// killer kills a Station at a moment: it keeps the disk as it is then, and ends everything the Station does. A moment is just before or just after
// something the Station asks of the runtime or of the server, once the commands of the step have ended.
type killer struct {
	t       *testing.T
	mu      sync.Mutex
	at, now int // the moment to kill at, and how many have passed
	dirs    []string
	kept    []string // the disk as it was
	kill    context.CancelFunc
}

func (k *killer) moment() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.now++
	if k.now < k.at || k.at == 0 {
		return nil
	}
	if k.kept == nil {
		for _, dir := range k.dirs {
			to := filepath.Join(k.t.TempDir(), filepath.Base(dir))
			if err := errors.Join(os.CopyFS(to, os.DirFS(dir)), sameModesAndTimes(to, dir)); err != nil {
				k.t.Error(err)
			}
			k.kept = append(k.kept, to)
		}
		k.kill()
	}
	return context.Canceled
}

// sameModesAndTimes gives a copy the modes and the times of the original, which os.CopyFS does not keep and a disk does.
func sameModesAndTimes(to, from string) error {
	return fs.WalkDir(os.DirFS(from), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		at := filepath.Join(to, name)
		return errors.Join(os.Chmod(at, info.Mode().Perm()), os.Chtimes(at, info.ModTime(), info.ModTime()))
	})
}

// around has a call made between two moments.
func (k *killer) around(call func() error) error {
	if err := k.moment(); err != nil {
		return err
	}
	return errors.Join(call(), k.moment())
}

// killedExec, killedObjects and killedModule are what the Station asks, with the killer around each.
type killedExec struct {
	*fakeExec
	k *killer
}

func (e killedExec) Cleanup(context.Context, agent.Step) error {
	return e.k.around(func() error { return nil })
}

type killedObjects struct {
	Objects
	k *killer
}

func (o killedObjects) AppendObject(ctx context.Context, item uuid.UUID, name string, fence, offset int64, data []byte) (n int64, err error) {
	err = o.k.around(func() (aerr error) {
		n, aerr = o.Objects.AppendObject(ctx, item, name, fence, offset, data)
		return aerr
	})
	return n, err
}

func (o killedObjects) StartObject(ctx context.Context, item uuid.UUID, name string, fence, size int64) (part int64, n int, err error) {
	err = o.k.around(func() (serr error) { part, n, serr = o.Objects.StartObject(ctx, item, name, fence, size); return serr })
	return part, n, err
}

func (o killedObjects) UploadObjectPart(ctx context.Context, item uuid.UUID, name string, fence int64, n int, data []byte) error {
	return o.k.around(func() error { return o.Objects.UploadObjectPart(ctx, item, name, fence, n, data) })
}

func (o killedObjects) CommitObject(ctx context.Context, item uuid.UUID, name string, fence, size int64, sum string) (n int64, err error) {
	err = o.k.around(func() (cerr error) { n, cerr = o.Objects.CommitObject(ctx, item, name, fence, size, sum); return cerr })
	return n, err
}

type killedModule struct {
	*fakeModule
	k *killer
}

func (m killedModule) Module(ctx context.Context, method, tail string, body []byte) (out []byte, err error) {
	if !strings.HasSuffix(tail, "/step-result") {
		return m.fakeModule.Module(ctx, method, tail, body)
	}
	err = m.k.around(func() (merr error) { out, merr = m.fakeModule.Module(ctx, method, tail, body); return merr })
	return out, err
}

// endedRun runs a step that ends with 3 or with files to hand on and to keep, on a Station that is killed at a moment (0 is never). It answers the
// disk as the Station left it, nil when the step was over before the moment came.
func endedRun(t *testing.T, at int, exit int) (r *rig, objs *fakeObjects, w agent.Work, disk []string) {
	t.Helper()
	r = newRig(t, func(w *stepWork) {
		distOutput(w)
		w.Artifacts = []artifactWork{{Name: "site", Paths: []string{"out/"}}}
		w.Ref, w.RefKind, w.Event = "refs/heads/main", "branch", "push"
		w.Secrets = []secretWork{{Name: "DEPLOY_KEY", Store: "inline", Key: "deploy", Refs: []string{"refs/heads/main"}}}
	}, func(out io.Writer, s agent.Step) (agent.Outcome, error) {
		writeWorkspace(t, s.Workspace, map[string]string{"out/dist/app": strings.Repeat("app", 700), "version.txt": "2.1\n"})
		_, err := io.WriteString(out, "the key is "+fakeValue+"\nthe last line")
		return agent.Outcome{Exit: exit}, err
	})
	objs = newFakeObjects()
	ctx, kill := context.WithCancel(t.Context())
	defer kill()
	k := &killer{t: t, at: at, dirs: []string{r.dirs.ws, r.dirs.logs}, kill: kill}
	if err := os.MkdirAll(r.dirs.logs, 0o700); err != nil {
		t.Fatal(err)
	}
	r.h = NewStepHandler(killedExec{r.e, k}, r.g, func(agent.Work) Caller { return killedModule{r.m, k} }, r.dirs.ws, r.dirs.logs)
	r.h.Objects = func(agent.Work) Objects { return killedObjects{objs, k} }
	w = work(t, 7)
	w.Secrets, w.Clock, w.Lease = r.layer(), clock.NewFake(endedAt), func() time.Duration { return time.Minute }
	_, err := r.h.Handle(ctx, w)
	if (err == nil) != (k.kept == nil) {
		t.Fatalf("killed at %d: %v", at, err)
	}
	return r, objs, w, k.kept
}

var endedAt = time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)

// startedAgain is the Station started again on the disk it left; its steps may not run.
func (r *rig) startedAgain(disk []string, objs *fakeObjects, said io.Writer) *StepHandler {
	r.t.Helper()
	h := NewStepHandler(r.e, r.g, callerOfModule(r.m), disk[0], disk[1])
	h.Objects = func(agent.Work) Objects { return objs }
	h.Log = slog.New(slog.NewTextHandler(said, nil))
	if err := h.Recover(r.t.Context()); err != nil {
		r.t.Fatal(err)
	}
	return h
}

func (r *rig) lastResult() (out stepResult) {
	r.t.Helper()
	if err := json.Unmarshal([]byte(r.m.last(r.t).body), &out); err != nil {
		r.t.Fatal(err)
	}
	return out
}

// holdsNoSecret checks that no file of the Station's disk holds the secret, and that a kept result is for the Station alone.
func holdsNoSecret(t *testing.T, dirs []string) {
	t.Helper()
	for _, dir := range dirs {
		root := os.DirFS(dir)
		if err := fs.WalkDir(root, ".", func(name string, d fs.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() {
				return err
			}
			raw, err := fs.ReadFile(root, name)
			if bytes.Contains(raw, []byte(fakeValue)) {
				t.Errorf("%s holds the secret", name)
			}
			return err
		}); err != nil {
			t.Error(err)
		}
	}
}

// A step that the Station ends because it stops is neither kept nor reported: what the runtime says of it, that it was killed, would be shown as the
// cause of a failure it did not have. One that ended well meanwhile is reported.
func TestAStepTheStopEndedIsNeitherKeptNorReported(t *testing.T) {
	for name, exit := range map[string]int{"killed": 137, "ended well": 0} {
		t.Run(name, func(t *testing.T) {
			var r *rig
			r = newRig(t, nil, func(io.Writer, agent.Step) (agent.Outcome, error) {
				return agent.Outcome{Exit: exit, OOM: exit == 137}, r.h.StopAll(t.Context())
			})
			res, err := r.h.Handle(t.Context(), work(t, 7))
			isTold := slices.Contains(r.m.parts(), "step-result")
			if exit == 0 {
				if err != nil || !res.Reported || !isTold {
					t.Errorf("%+v, %v; told %v", res, err, isTold)
				}
				return
			}
			if !errors.Is(err, agent.ErrStopping) || !res.Started || res.Reported || res.Code != "" || isTold || hasKept(r.h) {
				t.Errorf("%+v, %v; told %v, kept %v", res, err, isTold, hasKept(r.h))
			}
		})
	}
}

// A Station killed at any moment after the commands of a step ended tells the server the true result when it starts again, with the whole log and all
// files, and the commands ran once: they may be ones that nothing may repeat.
func TestAStationKilledAfterAStepEndedDeliversItsResultWhenItStartsAgain(t *testing.T) {
	for name, exit := range map[string]int{"succeeded": 0, "failed": 3} {
		t.Run(name, func(t *testing.T) {
			whole, want, _, _ := endedRun(t, 0, exit)
			tried := 0
			for {
				r, objs, w, disk := endedRun(t, tried+1, exit)
				if disk == nil {
					break
				}
				tried++
				holdsNoSecret(t, disk)
				h := r.startedAgain(disk, objs, io.Discard)
				if !hasKept(h) {
					t.Fatalf("killed at %d: nothing was kept", tried)
				}
				if err := h.Deliver(t.Context(), agent.Work{Clock: w.Clock}); err != nil {
					t.Fatalf("killed at %d: %v", tried, err)
				}
				r.wantDelivered(tried, whole.lastResult(), objs, want)
				if left := slices.Concat(leftIn(t, disk[0]), leftIn(t, disk[1])); len(left) != 0 || hasKept(h) {
					t.Errorf("killed at %d: the Station still has %v", tried, left)
				}
			}
			if tried < 19 {
				t.Errorf("only %d moments were tried", tried)
			}
		})
	}
}

// wantDelivered checks the result, the files and the log of a step whose Station was killed at a moment against those of a run that was not.
func (r *rig) wantDelivered(at int, result stepResult, objs, want *fakeObjects) {
	r.t.Helper()
	got := r.lastResult()
	if len(got.Outputs) != len(result.Outputs) {
		r.t.Fatalf("killed at %d: the outputs are %+v, want %+v", at, got.Outputs, result.Outputs)
	}
	for i, o := range got.Outputs { // a tar file holds the times of its files, so its digest is of this run
		if sum := sumHex(objs.object(outputSlot(i))); o.SHA256 != sum {
			r.t.Errorf("killed at %d: the output %s is said to be %s, and is %s", at, o.Name, o.SHA256, sum)
		}
		got.Outputs[i].SHA256 = result.Outputs[i].SHA256
	}
	if len(r.e.steps) != 1 || !sameJSON(r.t, got, result) {
		r.t.Errorf("killed at %d: the commands ran %d times; the result is %+v, want %+v", at, len(r.e.steps), got, result)
	}
	for _, object := range []string{"artifact-1", "output-1", "output-2"} {
		if len(objs.object(object)) != len(want.object(object)) || objs.ended[object] != want.ended[object] {
			r.t.Errorf("killed at %d: %s is not what the step wrote", at, object)
		}
	}
	if log := string(objs.object(logName)); !objs.ended[logName] || strings.Count(log, "the key is ***\nthe last line") != 1 || strings.Count(log, "pulling the image") != 1 {
		r.t.Errorf("killed at %d: the log: %q", at, log)
	}
}

func leftIn(t *testing.T, dir string) (names []string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func sameJSON(t *testing.T, a, b any) bool {
	t.Helper()
	x, xerr := json.Marshal(a)
	y, yerr := json.Marshal(b)
	if err := errors.Join(xerr, yerr); err != nil {
		t.Fatal(err)
	}
	return bytes.Equal(x, y)
}

// onDisk are the names left in the directory of the workspaces and in that of the logs.
func onDisk(t *testing.T, disk []string) []string {
	t.Helper()
	return slices.Concat(leftIn(t, disk[0]), leftIn(t, disk[1]))
}

// A result the server takes no more, because the run is gone, the item is another's or the Station is revoked, is said in the Station's log
// and removed with the checkout of the step. The log, which the server did not take either, stays for the operator.
func TestAKeptResultTheServerRefusesIsSaidAndRemoved(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusConflict, http.StatusUnauthorized, http.StatusForbidden} {
		r, objs, w, disk := endedRun(t, 1, 0)
		refused := &client.Error{Status: status}
		r.m.failure = map[string]error{"step-result": refused}
		objs.failFor = func(sent) error { return refused }
		var said bytes.Buffer
		h := r.startedAgain(disk, objs, &said)
		if len(leftIn(t, disk[0])) != 1 {
			t.Fatalf("%d: the start did not keep the checkout: %v", status, onDisk(t, disk))
		}
		if err := h.Deliver(t.Context(), agent.Work{Clock: w.Clock}); err != nil {
			t.Fatal(err)
		}
		if hasKept(h) || !slices.Equal(onDisk(t, disk), []string{w.Item.String() + logSuffix}) || !strings.Contains(said.String(), "does not take the kept result") {
			t.Errorf("%d: left %v; said %s", status, onDisk(t, disk), said.String())
		}
	}
}

// What is left of a step whose result went for good stays no longer than leftFor: a log the server did not take is for the operator.
func TestTheLogOfAResultTheServerDidNotTakeStaysUntilItIsOld(t *testing.T) {
	r, objs, w, disk := endedRun(t, 1, 0)
	objs.failFor = func(sent) error { return &client.Error{Status: http.StatusRequestEntityTooLarge} }
	h := r.startedAgain(disk, objs, io.Discard)
	if err := h.Deliver(t.Context(), agent.Work{Clock: w.Clock}); err != nil {
		t.Fatal(err)
	}
	if left := onDisk(t, disk); hasKept(h) || !slices.Equal(left, []string{w.Item.String() + logSuffix}) {
		t.Fatalf("left %v", left)
	}
	old := w.Clock.Now().Add(-leftFor - time.Hour)
	if err := os.Chtimes(filepath.Join(disk[1], w.Item.String()+logSuffix), old, old); err != nil {
		t.Fatal(err)
	}
	if err := h.Deliver(t.Context(), agent.Work{Clock: w.Clock}); err != nil || len(leftIn(t, disk[1])) != 0 {
		t.Errorf("an old log stays: %v, %v", leftIn(t, disk[1]), err)
	}
}

// No checkout stays for longer than keptFor: a result that is older is sent once, and removed if the server does not take it; a
// Station that cannot reach its server gives it up. Only a log that the server did not take is left.
func TestAKeptResultIsNotKeptForEver(t *testing.T) {
	r, objs, w, disk := endedRun(t, 1, 0)
	r.m.failure = map[string]error{"step-result": &client.Error{Status: http.StatusServiceUnavailable}}
	h := r.startedAgain(disk, objs, io.Discard)
	before := len(r.m.calls)
	if err := h.Deliver(t.Context(), agent.Work{Clock: clock.NewFake(endedAt.Add(keptFor))}); err != nil {
		t.Fatal(err)
	}
	if left := onDisk(t, disk); len(left) != 0 || hasKept(h) || len(r.m.calls) != before+1 {
		t.Errorf("a start a day later leaves %v, after %d calls", left, len(r.m.calls)-before)
	}

	r, objs, w, disk = endedRun(t, 1, 0)
	later := clock.NewFake(endedAt)
	objs.failFor = func(sent) error {
		later.Advance(keptFor / 2)
		return errors.New("no route to the server")
	}
	r.m.failure = map[string]error{"step-result": errors.New("no route to the server")}
	h = r.startedAgain(disk, objs, io.Discard)
	if err := h.Deliver(t.Context(), agent.Work{Clock: later}); err != nil {
		t.Fatal(err)
	}
	if left := onDisk(t, disk); !slices.Equal(left, []string{w.Item.String() + logSuffix}) || hasKept(h) {
		t.Errorf("a day without a server leaves %v (%v)", left, w.Item)
	}
}

// A server that cannot be reached leaves the result for the next call, and so does a Station that is stopped meanwhile.
func TestAKeptResultWaitsForAServerThatIsAway(t *testing.T) {
	r, objs, w, disk := endedRun(t, 1, 3)
	away := &client.Unreached{Status: http.StatusBadGateway}
	r.m.failure = map[string]error{"step-result": &client.Error{Status: http.StatusServiceUnavailable}}
	objs.failFor = func(sent) error { return away }
	h := r.startedAgain(disk, objs, io.Discard)
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if err := h.Deliver(ctx, agent.Work{Clock: w.Clock}); !errors.Is(err, context.Canceled) || !hasKept(h) {
		t.Fatalf("the Station was stopped: %v, kept %v", err, hasKept(h))
	}
	if err := h.Deliver(t.Context(), agent.Work{Clock: w.Clock}); err != nil || !hasKept(h) {
		t.Fatalf("the server is away: %v, kept %v", err, hasKept(h))
	}
	objs.failFor, r.m.failure = nil, nil
	if err := h.Deliver(t.Context(), agent.Work{Clock: w.Clock}); err != nil || hasKept(h) {
		t.Fatalf("%v, kept %v", err, hasKept(h))
	}
	if got := r.lastResult(); got.Code != stepScriptExit || got.LogUnfinished || !strings.Contains(string(objs.object(logName)), "The Station was started again") {
		t.Errorf("the result: %+v; the log: %s", got, objs.object(logName))
	}
}

// The secrets of a step are not on the disk, so what its tests printed cannot be made fit to be sent: the run says why it has no tests.
func TestTheTestResultsOfAKilledStationAreNotReadLater(t *testing.T) {
	r, objs, w, disk := endedRun(t, 1, 0)
	k, err := readKept(disk[1], w.Item.String()+keptSuffix)
	if err != nil {
		t.Fatal(err)
	}
	k.HasReports = true
	h := r.startedAgain(disk, objs, io.Discard)
	h.keep(k)
	if err = h.Deliver(t.Context(), agent.Work{Clock: w.Clock}); err != nil {
		t.Fatal(err)
	}
	if got := r.lastResult(); got.Outcome != outcomeSucceeded || got.Tests == nil || len(got.Tests.Problems) != 1 || !strings.Contains(got.Tests.Problems[0].Text, "started again") {
		t.Errorf("%+v", got)
	}
}

// A file that is no kept result, or one that was made for another item, stops nothing: it goes, with the checkout of the item
// it is named after. Nothing says whether the server has the log, so that stays.
func TestAKeptResultThatCannotBeReadIsRemoved(t *testing.T) {
	r := newRig(t, nil, nil)
	broken := uuid.NewString()
	writeWorkspace(t, r.dirs.logs, map[string]string{broken + keptSuffix: "{", broken + logSuffix: "what the step said", uuid.NewString() + keptSuffix: `{"item":"` + uuid.NewString() + `"}`})
	writeWorkspace(t, r.dirs.ws, map[string]string{broken + "/source.go": "package main"})
	var said bytes.Buffer
	disk := []string{r.dirs.ws, r.dirs.logs}
	h := r.startedAgain(disk, newFakeObjects(), &said)
	if err := h.Deliver(t.Context(), agent.Work{Clock: clock.NewFake(endedAt)}); err != nil || !slices.Equal(onDisk(t, disk), []string{broken + logSuffix}) || strings.Count(said.String(), "could not be read") != 2 {
		t.Errorf("%v; left %v; said %s", err, onDisk(t, disk), said.String())
	}
}

func hasKept(h *StepHandler) bool {
	kept, err := h.Kept()
	return err != nil || len(kept) > 0
}
