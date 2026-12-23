package flight

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/client"
)

// idleServer gives no work: its claim waits for the loop to end.
type idleServer struct{ told chan struct{} } // told is closed when the server is told that an earlier run ended

func (idleServer) Claim(ctx context.Context, _, _ int) ([]client.Item, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}
func (idleServer) Renew(context.Context, uuid.UUID, int64) (client.Lease, error) {
	return client.Lease{}, nil
}
func (idleServer) Finish(context.Context, uuid.UUID, int64, string, string) (bool, error) {
	return false, nil
}
func (idleServer) Release(context.Context, uuid.UUID, int64) error { return nil }
func (idleServer) Drop(context.Context, uuid.UUID, int64) error    { return nil }
func (s idleServer) DropEarlier(_ context.Context, own bool) error {
	if !own {
		close(s.told)
	}
	return nil
}

// A Station that is never started again still keeps nothing past keptFor: the loop that tries again ages it.
func TestAKeptResultExpiresInAStationThatRunsOn(t *testing.T) {
	r, objs, _, disk := endedRun(t, 1, 3)
	r.m.failure = map[string]error{"step-result": &client.Error{Status: http.StatusServiceUnavailable}}
	h := r.startedAgain(disk, objs, io.Discard)
	clk := clock.NewFake(endedAt)
	var mu sync.Mutex
	var tried []time.Duration // how long after the step ended each wait began
	server := idleServer{told: make(chan struct{})}
	a, err := agent.New(agent.Config{Server: server, Clock: clk, Slots: 1, Wait: func(ctx context.Context, reason string, d time.Duration) error {
		if reason != "the next try to send what was kept" {
			return context.DeadlineExceeded // the try ends at its send limit
		}
		mu.Lock()
		defer mu.Unlock()
		tried = append(tried, clk.Since(endedAt))
		clk.Advance(d)
		if len(tried) > 1000 {
			<-ctx.Done()
		}
		return ctx.Err()
	}})
	if err != nil {
		t.Fatal(err)
	}
	a.Register("pipelines.step", h)
	done := make(chan error, 1)
	go func() { done <- a.Run(t.Context()) }()
	within, end := context.WithTimeout(t.Context(), 30*time.Second)
	defer end()
	select {
	case <-server.told: // said only once nothing is kept
	case <-within.Done():
		t.Error("the result is still kept")
	}
	a.Stop()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(tried) < 100 || slices.Max(tried) > keptFor+5*time.Minute {
		t.Errorf("%d waits, the last %s after the step ended", len(tried), slices.Max(tried))
	}
	if left := onDisk(t, disk); len(left) != 0 || hasKept(h) {
		t.Errorf("left on the disk: %v", left)
	}
}

// A step and the sending of what was kept never hold the files of one item at once, and an item the server gives again keeps nothing of the
// attempt before.
func TestAKeptItemIsNotSentWhileItRunsNorUsedAgain(t *testing.T) {
	r, objs, w, disk := endedRun(t, 1, 3)
	h := r.startedAgain(disk, objs, io.Discard)
	if err := h.begins(t.Context(), w.Item); err != nil {
		t.Fatal(err)
	}
	calls := len(r.m.calls)
	if err := h.Deliver(t.Context(), agent.Work{Clock: w.Clock}); err != nil || hasKept(h) || len(r.m.calls) != calls {
		t.Fatalf("while the item runs: %v, kept %v, %d calls", err, hasKept(h), len(r.m.calls)-calls)
	}
	h.ends(w.Item)
	sent, ok := h.sending(w.Item.String())
	if !ok || !hasKept(h) {
		t.Fatalf("ok %v, kept %v", ok, hasKept(h))
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if err := h.begins(ctx, w.Item); err == nil {
		t.Fatal("a step began while what was kept of its item is sent")
	}
	sent()
	again := w
	again.Fence, again.Secrets = w.Fence+1, r.layer()
	if _, err := h.Handle(t.Context(), again); err != nil {
		t.Fatal(err)
	}
	if got := r.lastResult(); got.Fence != again.Fence || hasKept(h) || len(onDisk(t, disk)) != 0 {
		t.Errorf("the result has fence %d, kept %v, left %v", got.Fence, hasKept(h), onDisk(t, disk))
	}
}

// Each try takes the log up again, and the line that says the Station was started again is written once, however many tries there are.
func TestTheLogSaysOnceThatTheStationWasStartedAgain(t *testing.T) {
	r, objs, w, disk := endedRun(t, 1, 3)
	objs.failFor = func(s sent) error {
		if s.kind == "commit" && s.name == logName {
			return &client.Error{Status: http.StatusServiceUnavailable}
		}
		return nil
	}
	h := r.startedAgain(disk, objs, io.Discard)
	for range 3 {
		if err := h.Deliver(t.Context(), agent.Work{Clock: w.Clock}); err != nil || !hasKept(h) {
			t.Fatalf("%v, kept %v", err, hasKept(h))
		}
	}
	objs.failFor = nil
	if err := h.Deliver(t.Context(), agent.Work{Clock: w.Clock}); err != nil || hasKept(h) {
		t.Fatalf("%v, kept %v", err, hasKept(h))
	}
	if log := string(objs.object(logName)); strings.Count(log, "The Station was started again") != 1 {
		t.Errorf("the log: %s", log)
	}
}

// oneStepServer gives one step item, and answers a renewal as the test says.
type oneStepServer struct {
	idleServer
	mu    sync.Mutex
	items []client.Item
	// gone says that the item is no longer the Station's, and away that nothing reaches the server.
	gone, away func() bool
	// limited is what a wait with a limit does, instead of passing it at once.
	limited func(ctx context.Context) error
	renewed chan struct{} // tells who waits for it of each renewal
	// mended is told of each renewal the server took.
	mended  func()
	dropped int
}

func (s *oneStepServer) Drop(context.Context, uuid.UUID, int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dropped++
	return nil
}

func (s *oneStepServer) drops() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dropped
}

// untilGivenUp is a wait that ends with the call it is of.
func untilGivenUp(ctx context.Context) error {
	<-ctx.Done()
	return ctx.Err()
}

func (s *oneStepServer) Claim(ctx context.Context, _, _ int) ([]client.Item, error) {
	s.mu.Lock()
	items := s.items
	s.items = nil
	s.mu.Unlock()
	if items != nil {
		return items, nil
	}
	return s.idleServer.Claim(ctx, 0, 0)
}

func (s *oneStepServer) Renew(context.Context, uuid.UUID, int64) (client.Lease, error) {
	if s.renewed != nil {
		select {
		case s.renewed <- struct{}{}:
		default: // nobody waits for one
		}
	}
	if s.away != nil && s.away() {
		return client.Lease{}, &client.Unreached{Status: http.StatusBadGateway}
	}
	if s.gone != nil && s.gone() {
		return client.Lease{}, &client.Error{Status: http.StatusConflict}
	}
	if s.mended != nil {
		s.mended()
	}
	return client.Lease{LeaseSeconds: 90}, nil
}

// onAgent runs a Station of one step until over says so, and returns its disk. A wait advances the clock, and one that has a limit has passed it.
func onAgent(t *testing.T, r *rig, server *oneStepServer, clk *clock.Fake, over func(disk []string) bool) []string {
	t.Helper()
	item := client.Item{Item: uuid.New(), Subject: uuid.New(), Kind: "pipelines.step", Fence: 7, LeaseSeconds: 90, RenewInSeconds: 1, LeaseExpiresAt: clk.Now().Add(90 * time.Second)}
	server.items, server.told = []client.Item{item}, make(chan struct{})
	if r.h.Objects == nil {
		r.h.Objects = func(agent.Work) Objects { return newFakeObjects() }
	}
	disk := []string{r.dirs.ws, r.dirs.logs}
	if err := os.MkdirAll(r.dirs.logs, 0o700); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	a, err := agent.New(agent.Config{Server: server, Clock: clk, Slots: 1, StallAfter: 1000 * time.Hour, Jitter: func(d time.Duration) time.Duration { return d }, Wait: func(ctx context.Context, _ string, d time.Duration) error {
		if over(disk) {
			<-ctx.Done()
			return ctx.Err()
		}
		_, isLimited := ctx.Deadline()
		if isLimited && server.limited != nil {
			return server.limited(ctx)
		}
		clk.Advance(d)
		if isLimited {
			return context.DeadlineExceeded
		}
		return ctx.Err()
	}})
	if err != nil {
		t.Fatal(err)
	}
	a.Register("pipelines.step", r.h)
	go func() { done <- a.Run(t.Context()) }()
	within, end := context.WithTimeout(t.Context(), 30*time.Second)
	defer end()
	isOver := false
	looks := wait.Every(within, 10*time.Millisecond, func(context.Context) {
		if isOver = over(disk); isOver {
			end()
		}
	})
	if !isOver {
		t.Errorf("it did not come (%v); on the disk: %v", looks, onDisk(t, disk))
	}
	a.Stop()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	return disk
}

// A step whose item is lost while its result is being sent leaves no checkout, log or result.
func TestAStepLostWhileItsResultIsSentLeavesNothing(t *testing.T) {
	r := newRig(t, nil, nil)
	r.m.failure = map[string]error{"step-result": &client.Error{Status: http.StatusServiceUnavailable}}
	isSending := func() bool { return slices.Contains(r.m.parts(), "step-result") }
	clk := clock.NewFake(endedAt)
	disk := onAgent(t, r, &oneStepServer{gone: isSending, limited: untilGivenUp}, clk, func(disk []string) bool {
		return isSending() && len(onDisk(t, disk)) == 0
	})
	// It goes as the step ends, and not a day later as a result that waits.
	if left, since := onDisk(t, disk), clk.Since(endedAt); len(left) != 0 || since > time.Hour {
		t.Errorf("left %v, %s after the step ended", left, since)
	}
}

// caught is a Caller that is not reached while away says so.
type caught struct {
	*fakeModule
	away func() bool
}

func (c caught) Module(ctx context.Context, method, tail string, body []byte) ([]byte, error) {
	if c.away() {
		return nil, &client.Unreached{Status: http.StatusBadGateway}
	}
	return c.fakeModule.Module(ctx, method, tail, body)
}

// allDone is a step that writes its files, says one line and ends well.
func allDone(t *testing.T) func(io.Writer, agent.Step) (agent.Outcome, error) {
	return func(out io.Writer, s agent.Step) (agent.Outcome, error) {
		writeWorkspace(t, s.Workspace, site())
		_, err := io.WriteString(out, "all is done\n")
		return agent.Outcome{}, err
	}
}

// wantAllDone checks that the server has the true result of allDone, with its files and its whole log, which says nothing of a new start.
func (r *rig) wantAllDone(objs *fakeObjects, outputs, artifacts int) {
	r.t.Helper()
	got, log := r.lastResult(), string(objs.object(logName))
	if got.Outcome != outcomeSucceeded || len(got.Outputs) != outputs || len(got.Artifacts) != artifacts || got.LogUnfinished {
		r.t.Errorf("the result: %+v", got)
	}
	if !strings.Contains(log, "all is done") || strings.Contains(log, "started again") || !objs.ended[logName] {
		r.t.Errorf("the log: %s", log)
	}
}

// A server that is away for longer than the lease, from before a step ends until after its log or its files were given up, loses nothing of
// passedLease is what a server that is back answers to the writes of an item whose lease passed while it was away: a conflict, as the real
// one does, until the lease is renewed. The first write always comes before that renewal: only a renewal made after a write was refused
// counts.
type passedLease struct {
	isAway                      func() bool
	isBack, isRefused, isMended atomic.Bool
}

func (p *passedLease) answer(sent) error {
	switch {
	case p.isAway():
		return &client.Unreached{Status: http.StatusBadGateway}
	case p.isBack.Load() && !p.isMended.Load():
		p.isRefused.Store(true)
		return &client.Error{Status: http.StatusConflict}
	}
	return nil
}

func (p *passedLease) renewed() { p.isMended.Store(p.isRefused.Load()) }

// it: the Station does not say that the work ended without a result, and delivers what it has when the server is back.
func TestAStepThatEndedWhileTheServerWasAwayPastTheLeaseIsDelivered(t *testing.T) {
	for name, mutate := range map[string]func(*stepWork){"with outputs": distOutput, "with a log only": nil} {
		t.Run(name, func(t *testing.T) {
			var isAway atomic.Bool
			r := newRig(t, mutate, func(out io.Writer, s agent.Step) (agent.Outcome, error) {
				isAway.Store(true)
				return allDone(t)(out, s)
			})
			r.h.Caller = func(agent.Work) Caller { return caught{r.m, isAway.Load} }
			objs := newFakeObjects()
			lease := &passedLease{isAway: isAway.Load}
			objs.failFor = lease.answer
			r.withObjects(objs)
			clk := clock.NewFake(endedAt)
			server := &oneStepServer{away: isAway.Load, renewed: make(chan struct{}), mended: lease.renewed}
			var isLeft atomic.Bool // the step's own run is over, and its result waits
			server.limited = func(ctx context.Context) error {
				if isLeft.Load() {
					return context.DeadlineExceeded
				}
				clk.Advance(2 * time.Minute) // past the lease; then the renewals see it
				for range 3 {
					select {
					case <-server.renewed:
					case <-ctx.Done():
						return ctx.Err()
					}
				}
				return context.DeadlineExceeded
			}
			disk := onAgent(t, r, server, clk, func(disk []string) bool {
				if isAway.Load() && hasKept(r.h) {
					isLeft.Store(true)
					lease.isBack.Store(true)
					isAway.Store(false)
				}
				return clk.Since(endedAt) > time.Minute && len(onDisk(t, disk)) == 0
			})
			if !lease.isRefused.Load() {
				t.Fatal("no write was refused for the lease that passed: the test did not reach what it is of")
			}
			if !slices.Contains(r.m.parts(), "step-result") || server.drops() != 0 {
				t.Fatalf("the calls: %v; %d times said that the work ended without a result; left %v", r.m.parts(), server.drops(), onDisk(t, disk))
			}
			outputs := 0
			if mutate != nil {
				outputs = 2
			}
			r.wantAllDone(objs, outputs, 0)
		})
	}
}

// What a step leaves is waited for in its own run as after a restart: while the server cannot take an output, the log or an artifact, the
// result is not told and nothing is given up; a later try sends all of it.
func TestWhatTheServerCannotTakeDuringTheStepsRunIsLeftForLater(t *testing.T) {
	for name, trouble := range map[string]*client.Error{
		"in trouble": {Status: http.StatusServiceUnavailable},
		"suspended":  {Status: http.StatusForbidden, Code: "organization_suspended"},
	} {
		for _, object := range []string{"output-1", logName, "artifact-1"} {
			t.Run(name+" for "+object, func(t *testing.T) {
				r := newRig(t, func(w *stepWork) {
					distOutput(w)
					w.Artifacts = []artifactWork{{Name: "site", Paths: []string{"out/"}}}
				}, allDone(t))
				objs := newFakeObjects()
				objs.failFor = func(s sent) error {
					if s.name == object {
						return trouble
					}
					return nil
				}
				r.withObjects(objs)
				w := work(t, 7)
				w.Clock, w.Retry = clock.NewFake(endedAt), pastLimit
				if res, err := r.h.Handle(t.Context(), w); err != nil || !res.Reported || !hasKept(r.h) || slices.Contains(r.m.parts(), "step-result") {
					t.Fatalf("%+v, %v; kept %v; the calls %v", res, err, hasKept(r.h), r.m.parts())
				}
				objs.failFor = nil
				if err := r.h.Deliver(t.Context(), agent.Work{Clock: w.Clock, Retry: pastLimit}); err != nil || hasKept(r.h) {
					t.Fatalf("%v, kept %v", err, hasKept(r.h))
				}
				r.wantAllDone(objs, 2, 1)
				if left := onDisk(t, []string{r.dirs.ws, r.dirs.logs}); len(left) != 0 {
					t.Errorf("left: %v", left)
				}
			})
		}
	}
}

// A result the server does not take during the step's own run is tried again in that run, and dropped after keptFor, whatever the server's trouble.
func TestAResultKeptDuringARunIsBoundedLikeAnyOther(t *testing.T) {
	for name, answer := range map[string]error{
		"the Organization is suspended": &client.Error{Status: http.StatusForbidden, Code: "organization_suspended"},
		"the server is in trouble":      &client.Error{Status: http.StatusServiceUnavailable},
		"a conflict, and a lease held":  &client.Error{Status: http.StatusConflict},
		"nothing of the server answers": &client.Unreached{Status: http.StatusBadGateway},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, nil, nil)
			r.m.failure = map[string]error{"step-result": answer}
			clk := clock.NewFake(endedAt)
			disk := onAgent(t, r, &oneStepServer{}, clk, func(disk []string) bool {
				return len(r.m.parts()) > 3 && len(onDisk(t, disk)) == 0
			})
			if left, since := onDisk(t, disk), clk.Since(endedAt); len(left) != 0 || since < keptFor || since > keptFor+time.Hour {
				t.Errorf("left %v, %s after the step ended", left, since)
			}
		})
	}
}

// A conflict is also the answer of a change the server could not finish: while the lease renews, the result is kept.
func TestAKeptResultAnsweredWithAConflictStaysWhileTheLeaseRenews(t *testing.T) {
	r, objs, w, disk := endedRun(t, 1, 3)
	r.m.failure = map[string]error{"step-result": &client.Error{Status: http.StatusConflict}}
	h := r.startedAgain(disk, objs, io.Discard)
	var renewed error
	work := agent.Work{Clock: w.Clock, Renew: func(context.Context, uuid.UUID, int64) error { return renewed }}
	if err := h.Deliver(t.Context(), work); err != nil || !hasKept(h) {
		t.Fatalf("the lease renews: %v, kept %v", err, hasKept(h))
	}
	renewed = &client.Error{Status: http.StatusConflict}
	if err := h.Deliver(t.Context(), work); err != nil || hasKept(h) || len(onDisk(t, disk)) != 0 {
		t.Fatalf("the lease does not: %v, kept %v, left %v", err, hasKept(h), onDisk(t, disk))
	}
}

// The log is waited for one hour, the outputs for as long as the result is kept.
func TestALogThatCannotBeSentIsWaitedForAnHour(t *testing.T) {
	r, objs, w, disk := endedRun(t, 1, 3)
	objs.failFor = func(s sent) error {
		if s.name == logName {
			return &client.Error{Status: http.StatusServiceUnavailable}
		}
		return nil
	}
	h := r.startedAgain(disk, objs, io.Discard)
	clk := clock.NewFake(endedAt.Add(logWait - time.Minute))
	if err := h.Deliver(t.Context(), agent.Work{Clock: clk}); err != nil || !hasKept(h) {
		t.Fatalf("within the hour: %v, kept %v", err, hasKept(h))
	}
	clk.Advance(2 * time.Minute)
	if err := h.Deliver(t.Context(), agent.Work{Clock: clk}); err != nil || hasKept(h) {
		t.Fatalf("after the hour: %v, kept %v", err, hasKept(h))
	}
	local, err := os.ReadFile(h.logPath(w.Item))
	if got := r.lastResult(); !got.LogUnfinished || err != nil || !strings.Contains(string(local), "the server does not keep this log") {
		t.Errorf("the result: %+v; the log on the disk: %v %s", got, err, local)
	}
}

// An output is waited for as long as the result is kept, also past the hour the log and the artifacts are waited for: the step did not fail.
func TestAnOutputThatCannotBeSentIsWaitedForPastTheHour(t *testing.T) {
	r, objs, _, disk := endedRun(t, 1, 0)
	objs.failFor = func(sent) error { return &client.Error{Status: http.StatusServiceUnavailable} }
	h := r.startedAgain(disk, objs, io.Discard)
	clk := clock.NewFake(endedAt.Add(logWait + time.Minute))
	if err := h.Deliver(t.Context(), agent.Work{Clock: clk}); err != nil || !hasKept(h) {
		t.Fatalf("after the hour: %v, kept %v", err, hasKept(h))
	}
	objs.failFor = func(s sent) error {
		if strings.HasPrefix(s.name, "output-") {
			return nil
		}
		return &client.Error{Status: http.StatusServiceUnavailable}
	}
	if err := h.Deliver(t.Context(), agent.Work{Clock: clk}); err != nil || hasKept(h) {
		t.Fatalf("the outputs are taken: %v, kept %v", err, hasKept(h))
	}
	if got := r.lastResult(); got.Outcome != outcomeSucceeded || len(got.Outputs) != 2 || len(got.Artifacts) != 0 || !got.LogUnfinished {
		t.Errorf("the result: %+v", got)
	}
}

// What cannot be removed is tried again, and nothing of it is sent again; the result's file goes last.
func TestAFailedRemovalIsTriedAgainAndNothingIsSentAgain(t *testing.T) {
	r, objs, w, disk := endedRun(t, 1, 3)
	h := r.startedAgain(disk, objs, io.Discard)
	// A directory that is a file makes the removal of the workspace fail, whoever runs the test.
	workspaces, inTheWay := h.Workspaces, filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(inTheWay, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	h.Workspaces = inTheWay
	if err := h.Deliver(t.Context(), agent.Work{Clock: w.Clock}); err != nil {
		t.Fatal(err)
	}
	calls := len(r.m.calls)
	kept, err := h.Kept()
	if err != nil || len(kept) != 1 || kept[0].Item != uuid.Nil {
		t.Fatalf("what is left is only to be removed: %+v, %v", kept, err)
	}
	h.Workspaces = workspaces
	if err = h.Deliver(t.Context(), agent.Work{Clock: w.Clock}); err != nil || len(r.m.calls) != calls {
		t.Fatalf("%v, %d calls more", err, len(r.m.calls)-calls)
	}
	if left := onDisk(t, disk); len(left) != 0 {
		t.Errorf("left: %v", left)
	}
}

// A directory that cannot be read is not the same as nothing kept.
func TestKeptSaysThatItCannotSayWhatIsKept(t *testing.T) {
	r, objs, _, disk := endedRun(t, 1, 3)
	h := r.startedAgain(disk, objs, io.Discard)
	h.logDir = filepath.Join(disk[1], "file")
	if err := os.WriteFile(h.logDir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if kept, err := h.Kept(); err == nil {
		t.Errorf("kept %+v, and no error", kept)
	}
}

// A result whose file cannot be opened or read now is not a broken one: it stays with its checkout, and what is kept is not known meanwhile.
func TestAKeptResultThatCannotBeOpenedNowStays(t *testing.T) {
	for name, target := range map[string]string{"it cannot be opened": "itself", "it cannot be read": "."} {
		t.Run(name, func(t *testing.T) {
			r, objs, w, disk := endedRun(t, 1, 3)
			h := r.startedAgain(disk, objs, io.Discard)
			file, aside := h.keptPath(w.Item), filepath.Join(t.TempDir(), "aside")
			if target == "itself" {
				target = filepath.Base(file)
			}
			// A link that leads to itself, and one to a directory, fail whoever runs the test.
			if err := errors.Join(os.Rename(file, aside), os.Symlink(target, file)); err != nil {
				t.Fatal(err)
			}
			if kept, err := h.Kept(); err == nil {
				t.Errorf("kept %+v, and no error", kept)
			}
			calls := len(r.m.calls)
			if err := h.Deliver(t.Context(), agent.Work{Clock: w.Clock}); err != nil || len(r.m.calls) != calls {
				t.Fatalf("%v, %d calls more", err, len(r.m.calls)-calls)
			}
			if _, err := os.Lstat(file); err != nil || len(leftIn(t, disk[0])) != 1 {
				t.Fatalf("the result went: %v; left %v", err, onDisk(t, disk))
			}
			if err := os.Rename(aside, file); err != nil {
				t.Fatal(err)
			}
			if err := h.Deliver(t.Context(), agent.Work{Clock: w.Clock}); err != nil || hasKept(h) || r.lastResult().Code != stepScriptExit {
				t.Errorf("%v, kept %v, %+v", err, hasKept(h), r.lastResult())
			}
		})
	}
}

// Only the server's own answer says that a result was taken.
func TestAPageWith200IsNoAnswerToAResult(t *testing.T) {
	for _, page := range []string{"<html>Sign in</html>", `{"message":"ok"}`, ""} {
		err := report(t.Context(), answering(page), agent.Work{Item: uuid.New()}, "step-result", struct{}{})
		var away *client.Unreached
		if !errors.As(err, &away) || !client.MayTryAgain(err) {
			t.Errorf("%q: %v", page, err)
		}
	}
	if err := report(t.Context(), answering(`{"replayed":true}`), agent.Work{Item: uuid.New()}, "step-result", struct{}{}); err != nil {
		t.Error(err)
	}
}

// answering is a Caller whose every answer is the same text.
type answering string

func (a answering) Module(context.Context, string, string, []byte) ([]byte, error) {
	return []byte(a), nil
}
func (answering) ModulePart(context.Context, string, int64, int64, int64) ([]byte, error) {
	return nil, nil
}
