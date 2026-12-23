// Package agent is the loop of the Station program: it claims work from the server, runs the handler of each item's kind in its own
// task, renews each item's lease while the handler runs, and finishes or hands back each item. It runs no work itself: a handler is
// registered for a kind of item, and an item of a kind with no handler is handed back.
package agent

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/station/client"
	"github.com/jk-magic-creations/launchway-kernel/station/secrets"
)

// Work is an item a handler runs: what it is for, the fence every write names, and the client to make the Station's other calls
// with. LeaseExpires is when the lease ends unless it is renewed.
type Work struct {
	Item, Subject uuid.UUID
	Kind          string
	Fence         int64
	Attempt       int
	LeaseExpires  time.Time
	Client        *client.Client
	// Secrets is the Station's one store layer, the only way a handler reads a secret; nil when the Station was started with no
	// store file.
	Secrets *secrets.Layer
	// Retry runs call under ctx and runs it again, with a growing wait, while it fails because the server cannot be reached or answers
	// that it is in trouble (a 5xx or a 429), until it works, the server gives a final answer, or ctx ends. A handler that reports to a
	// route of its own owner uses it for the report, which the server takes again under the same fence.
	Retry func(ctx context.Context, what string, call func(context.Context) error) error
	// Stopping is closed when the Station begins to stop, which is before the handler's context ends. A handler that waits for
	// something that may never come ends its wait by it. Nil is never closed.
	Stopping <-chan struct{}
	// Stopped is closed when the server asks for this item to be stopped, for example because a person canceled its run. The handler ends the
	// work and reports it; its context does not end, so that it can. Nil is never closed.
	Stopped <-chan struct{}
	// Lost is closed when the Station no longer holds the item: the server said so, or the lease ran out by the Station's own clock while the
	// server could not be reached. Another Station may have the item then, so the handler ends the work and reports nothing. Nil is never closed.
	Lost <-chan struct{}
	// Ended is called by a handler once nothing of the item runs any more and only its report is left: a lease that cannot be renewed then no
	// longer ends the handler, which goes on trying to report. It is false when the item was lost before. Nil when nobody asks.
	Ended func() bool
	// Began is called by a handler that has read what to do: the lease is renewed at once, because the server may give an item that was begun a
	// longer one, which counts only once the Station knows of it. Nil when nobody asks.
	Began func(ctx context.Context)
	// Lease is how long the Station keeps the item when it cannot reach the server, as the last renewal said. Nil when nobody asks.
	Lease func() time.Duration
	// Clock is the program's clock, by which a handler bounds a wait.
	Clock clock.Clock
}

// Result is how a handler ended. Outcome is "succeeded" or "failed" and Code a result code of the work. Reported is true when the
// handler has already given the result to the route of its own owner, so the agent does not finish the item. Digest is the digest of
// the image a step ran, when the handler ran one: the agent logs it, and the generic finish route does not carry it.
type Result struct {
	Outcome, Code string
	Reported      bool
	Digest        string
	// Exit is the exit status of a step that ran, whatever its outcome, or nil when it has none.
	Exit *int
	// Started is true when the handler has read or started the work at the server. The server refuses a release of work it has begun
	// (a conflict), so such an item is never handed back, when the program stops or otherwise; the lease runs out and the server fails
	// the item as lost. Release asks the agent to hand the item back, for a handler that failed before the server could have begun it.
	Started bool
	Release bool
}

// Handler runs an item. It returns when its work is done or when its context ends, and a context that ends is the agent's
// signal that the item's lease is lost or the Station is stopping.
type Handler interface {
	Handle(ctx context.Context, w Work) (Result, error)
}

// Server is the part of the client the loop uses. The client implements it; a test gives a fake.
type Server interface {
	Claim(ctx context.Context, limit, seconds int) ([]client.Item, error)
	Renew(ctx context.Context, item uuid.UUID, fence int64) (client.Lease, error)
	Finish(ctx context.Context, item uuid.UUID, fence int64, outcome, code string) (bool, error)
	Release(ctx context.Context, item uuid.UUID, fence int64) error
	Drop(ctx context.Context, item uuid.UUID, fence int64) error
	DropEarlier(ctx context.Context, own bool) error
}

// Stopper is a handler that holds work running outside the agent's own calls, such as a container. When the grace period of a shutdown
// is over, the agent calls StopAll on each registered handler that is one, under its shutdown context, before it cancels the handlers.
type Stopper interface {
	StopAll(ctx context.Context) error
}

// ItemStopper is a handler whose work on one item runs outside the agent's own calls and can be ended there. When the Station loses the item,
// the agent calls StopItem before it cancels the handler, and again once the handler has ended, until it works: what still runs would work
// beside the next attempt of the item.
type ItemStopper interface {
	StopItem(ctx context.Context, item uuid.UUID) error
}

// Recoverer is a handler whose work can outlive the program. Before the loop claims anything it calls Recover on each registered handler that
// is one, until it works: what an earlier run of the program left running belongs to an item that is no longer held.
type Recoverer interface {
	Recover(ctx context.Context) error
}

// Deliverer is a handler that keeps the result of finished work on the Station's disk until the server took it. After Recover, and before the
// server is told that nothing of an earlier run is left, the agent calls Deliver on each registered handler that is one, with a Work that names no
// item: it sends what was kept, each under the fence it was held under. Kept says whether anything waits for that.
type Deliverer interface {
	Deliver(ctx context.Context, w Work) error
	Kept() bool
}

// Config is what the loop runs with. Only Server, Clock and Slots are needed; the rest default as their comments say.
type Config struct {
	Server Server
	// Client is handed to each handler in its Work; nil for a loop that does not need one.
	Client *client.Client
	// Secrets is handed to each handler in its Work; nil when the Station has no store file.
	Secrets *secrets.Layer
	Clock   clock.Clock
	// Slots is how many items run at once, and the most a claim takes.
	Slots int
	// Grace is how long running handlers may go on after the Station is asked to stop.
	Grace time.Duration
	// Pacer sets the rhythm of the renewals (default wait.Real()); Wait and Jitter are the waits of the loop (default wait.For and
	// wait.Jitter). Tests replace them to run without real time.
	Pacer  wait.Pacer
	Wait   func(ctx context.Context, reason string, d time.Duration) error
	Jitter func(time.Duration) time.Duration
	// StallAfter is how long the loop may go without asking for work before the program is judged stuck and ended (default defaultStall).
	StallAfter time.Duration
	// Log receives what the loop does. It never holds a key or a join code.
	Log *slog.Logger
}

// Timing of the loop: how long a claim waits for work, the back-off of a failed call, the pause before a claim when an item of a kind
// with no handler was handed back, and the longest a stopping Station waits for a handler that did not end.
const (
	claimWait      = 20
	backoffFirst   = time.Second
	backoffLimit   = 30 * time.Second
	unknownPause   = 5 * time.Second
	hardStopWait   = 10 * time.Second
	minRenewPeriod = time.Second
	// leaseMargin is how long before the end of a lease that could not be renewed the work of its item is asked to end, at most a quarter of
	// the lease, and killTime the part of it that is left to end by force what has not ended by then.
	leaseMargin = 20 * time.Second
	killTime    = 5 * time.Second
)

// codePattern is the shape of a result code, as the server accepts it.
var codePattern = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,63}$`)

// Agent runs the loop. It is made with New, given its handlers with Register, and run with Run; Stop asks it to end.
type Agent struct {
	cfg      Config
	handlers map[string]Handler

	mu      sync.Mutex
	stopped bool
	cancel  context.CancelFunc
}

// New returns an agent for the configuration, with defaults for what the configuration leaves out.
func New(cfg Config) (*Agent, error) {
	switch {
	case cfg.Server == nil:
		return nil, errors.New("agent: a server is needed")
	case cfg.Clock == nil:
		return nil, errors.New("agent: a clock is needed")
	case cfg.Slots < 1:
		return nil, errors.New("agent: at least one slot is needed")
	case cfg.Grace < 0:
		return nil, errors.New("agent: the grace period is negative")
	}
	if cfg.Pacer == nil {
		cfg.Pacer = wait.Real()
	}
	if cfg.Wait == nil {
		cfg.Wait = wait.For
	}
	if cfg.Jitter == nil {
		cfg.Jitter = wait.Jitter
	}
	if cfg.StallAfter <= 0 {
		cfg.StallAfter = defaultStall
	}
	if cfg.Log == nil {
		cfg.Log = slog.New(slog.DiscardHandler)
	}
	return &Agent{cfg: cfg, handlers: map[string]Handler{}}, nil
}

// Register gives the handler for items of a kind. Handlers are registered before Run.
func (a *Agent) Register(kind string, h Handler) {
	a.handlers[kind] = h
}

// run is the state of one call of Run. root is the caller's context, which the loop's calls use; hard is the context of the
// handlers, cancelled only when the grace period is over or the loop fails; stopCtx ends when Stop is called.
type run struct {
	a          *Agent
	root, hard context.Context
	hardCancel context.CancelFunc
	stopCtx    context.Context
	stopCancel context.CancelFunc
	sem        chan struct{}
	freed      chan struct{}

	mu    sync.Mutex
	tasks map[uuid.UUID]*live
	err   error
	pulse pulse
	// dropped is set when an item was left to its lease as the program stopped.
	dropped atomic.Bool
}

// Stop asks a running loop to end: it stops claiming at once, gives running handlers the grace period and hands back what they
// hold. A Stop before Run makes Run return at once. Stop may be called more than once.
func (a *Agent) Stop() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.stopped = true
	if a.cancel != nil {
		a.cancel()
	}
}

// Run runs the loop until Stop is called or the server refuses the Station. ctx is the root of every call the loop makes and every
// handler's context: its owner cancels it only to end the program, so a signal never cuts a write short. Stop stops claiming; the
// handlers get the grace period, then are cancelled, and each item still held is handed back. It returns an error that matches
// client.ErrRefused when the server refused the Station's credential, and nil otherwise.
func (a *Agent) Run(ctx context.Context) error {
	a.mu.Lock()
	if a.stopped {
		a.mu.Unlock()
		return nil
	}
	stopCtx, stopCancel := context.WithCancel(ctx)
	a.cancel = stopCancel
	a.mu.Unlock()
	defer stopCancel()
	hard, hardCancel := context.WithCancel(ctx)
	defer hardCancel()
	r := &run{
		a: a, root: ctx, hard: hard, hardCancel: hardCancel, stopCtx: stopCtx, stopCancel: stopCancel,
		sem: make(chan struct{}, a.cfg.Slots), freed: make(chan struct{}, 1), tasks: map[uuid.UUID]*live{},
	}
	if err := r.watched(ctx, r.claims); err != nil {
		r.fail(err)
	}
	r.drain(ctx)
	r.sayStopped(ctx)
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.err
}

// fail records the first error that ends the loop, stops claiming, ends the work the handlers hold outside the agent's calls and then cancels
// the handlers. In that order: a handler whose context has ended cannot stop its container or its pod any more. The first caller does it, so
// that no other one cancels the handlers while it is under way.
func (r *run) fail(err error) {
	r.mu.Lock()
	first := r.err == nil
	if first {
		r.err = err
	}
	r.mu.Unlock()
	if !first {
		return
	}
	r.stopCancel()
	r.a.shutdown(r.root)
	r.hardCancel()
}

// claims claims work until the loop stops, and returns the error that ends it when the server refused the Station. A failure to reach
// the server is waited out with back-off, which grows and starts again after a claim that answers.
func (r *run) claims() error {
	ctx := r.stopCtx
	r.recover()
	r.deliver()
	if !ended(ctx) {
		if err := r.sayStarted(ctx); err != nil {
			return err
		}
	}
	attempt := 0
	for ctx.Err() == nil {
		free := cap(r.sem) - len(r.sem)
		if free == 0 {
			r.pulse.beat(r.now(), waitsForSlot)
			select {
			case <-r.freed:
			case <-ctx.Done():
			}
			continue
		}
		r.pulse.beat(r.now(), asksForWork)
		claimed, err := r.a.cfg.Server.Claim(ctx, free, claimWait)
		r.pulse.beat(r.now(), hasAnswer)
		if err != nil {
			attempt++
			if done, ferr := r.afterFailedClaim(err, attempt); done {
				return ferr
			}
			continue
		}
		attempt = 0
		started, reason := r.begin(r.hard, claimed, r.a.cfg.Clock.Now())
		// A round that started nothing would claim the same items again at once, so only such a round waits; one that started any item
		// continues, however many of its items were handed back.
		if started == 0 && reason != "" && r.stopCtx.Err() == nil && !r.pause(reason, unknownPause) {
			return nil
		}
	}
	return nil
}

// recover ends what an earlier run of the program left running, and is tried again until it works: a Station that cannot say what runs on it
// takes no work.
func (r *run) recover() {
	for kind, h := range r.a.handlers {
		rec, ok := h.(Recoverer)
		for attempt := 1; ok && !ended(r.stopCtx); attempt++ {
			err := rec.Recover(r.stopCtx)
			if err == nil {
				break
			}
			r.a.cfg.Log.Warn("what an earlier run of the program left could not be ended; no work is claimed until it is", "kind", kind, "error", err, "attempt", attempt)
			if r.a.cfg.Wait(r.stopCtx, "what an earlier run left to be ended", r.backoff(attempt)) != nil {
				return
			}
		}
	}
}

// deliver has the results sent that an earlier run of the program kept, while the server still counts their items as this Station's.
func (r *run) deliver() {
	for kind, h := range r.a.handlers {
		d, ok := h.(Deliverer)
		if !ok || ended(r.stopCtx) {
			continue
		}
		w := Work{Kind: kind, Client: r.a.cfg.Client, Retry: r.again, Stopping: r.stopCtx.Done(), Clock: r.a.cfg.Clock}
		if err := d.Deliver(r.stopCtx, w); err != nil && !ended(r.stopCtx) {
			r.a.cfg.Log.Warn("what an earlier run of the program finished was not all sent", "kind", kind, "error", err)
		}
	}
}

// sayStarted tells the server, before the first claim, that nothing runs of what an earlier run of the program held: those items are lost now and
// not when their leases end. It is tried again until the server answers. A server that does not know the call finds them lost by their leases.
func (r *run) sayStarted(ctx context.Context) error {
	for attempt := 1; ; attempt++ {
		err := r.a.cfg.Server.DropEarlier(ctx, false)
		switch {
		case err == nil, ended(ctx):
			return nil
		case errors.Is(err, client.ErrRefused):
			return err
		case !client.MayTryAgain(err):
			r.a.cfg.Log.Warn("the server did not take the word that an earlier run ended; what it held is lost when its leases end", "error", err)
			return nil
		}
		r.a.cfg.Log.Warn("the server did not answer; trying again before work is claimed", "error", err, "attempt", attempt)
		if !r.pause("the server to answer", r.backoff(attempt)) {
			return nil
		}
	}
}

// sayStopped tells the server, once the program stops and nothing it held runs any more, that it works on none of it. It is said once: a server
// that cannot be reached finds the items lost when their leases end, or hears it when the program starts again.
func (r *run) sayStopped(ctx context.Context) {
	r.mu.Lock()
	still, refused := len(r.tasks), errors.Is(r.err, client.ErrRefused)
	r.mu.Unlock()
	if still > 0 || refused || !r.dropped.Load() {
		return
	}
	dctx, cancel := context.WithTimeout(ctx, hardStopWait)
	defer cancel()
	for kind, h := range r.a.handlers {
		if d, is := h.(Deliverer); is && d.Kept() {
			return // the server would call that work lost, and its result is sent when the program starts again
		}
		if rec, is := h.(Recoverer); is {
			if err := rec.Recover(dctx); err != nil {
				r.a.cfg.Log.Warn("something this Station ran may still run, so its items are left to their leases", "kind", kind, "error", err)
				return
			}
		}
	}
	if err := r.a.cfg.Server.DropEarlier(dctx, true); err != nil {
		r.a.cfg.Log.Warn("the server was not told that the work of this Station ended; it is lost when its lease ends", "error", err)
	}
}

// afterFailedClaim handles a claim that did not answer. It reports whether the loop ends, and with what error: a refusal ends it with
// the refusal, a stop ends it with none, and a failure to reach the server waits and lets the loop claim again.
func (r *run) afterFailedClaim(err error, attempt int) (bool, error) {
	if errors.Is(err, client.ErrRefused) {
		return true, err
	}
	if ended(r.stopCtx) {
		return true, nil
	}
	r.a.cfg.Log.Warn("the server did not answer the claim; trying again", "error", err, "attempt", attempt)
	return !r.pause("the server to answer", r.backoff(attempt)), nil
}

// ended says whether a context has ended, without comparing its error.
func ended(ctx context.Context) bool {
	select {
	case <-ctx.Done():
		return true
	default:
		return false
	}
}

// begin takes the items a claim gave, each running under the context hard: each is handed back when the loop is stopping, when its kind has no handler or when its earlier
// attempt still runs here, and otherwise started in its own task. It returns how many items it started and, when it handed back an
// item for a reason the next claim would meet again, that reason.
func (r *run) begin(hard context.Context, claimed []client.Item, claimedAt time.Time) (int, string) {
	started, reason := 0, ""
	for _, it := range claimed {
		if r.stopCtx.Err() != nil {
			// Stopping: an item claimed as the Station stops is handed back, not started.
			r.handBack(it, r.alive)
			continue
		}
		if _, ok := r.a.handlers[it.Kind]; !ok {
			r.a.cfg.Log.Warn("no handler for this kind of work; handing the item back", "item", it.Item.String(), "kind", it.Kind)
			r.handBack(it, r.alive)
			reason = "a kind of work this Station does not run"
			continue
		}
		switch r.start(hard, it, claimedAt) {
		case startedItem:
			started++
		case busyItem:
			reason = "an item's running attempt to end"
		}
	}
	return started, reason
}

// pause waits for d, for a reason, unless the handlers are cancelled first. It reports whether the wait ran its full length.
func (r *run) pause(reason string, d time.Duration) bool {
	return r.a.cfg.Wait(r.hard, reason, d) == nil
}

// backoff is the delay before attempt number n of a failed call.
func (r *run) backoff(n int) time.Duration {
	return r.a.cfg.Jitter(wait.Backoff(n, backoffFirst, backoffLimit))
}

// live is a running attempt of an item on this Station.
type live struct {
	task  *spawn.Task
	fence int64
	// cancel ends the task's context. superseded is set before it is called when the server has given the item to this Station again
	// under a higher fence: the attempt is fenced out, so it writes nothing.
	cancel     context.CancelFunc
	superseded atomic.Bool
	// lostAt is when the item was lost, in nanoseconds of the clock, and hasEnded says that its handler returned.
	lostAt   atomic.Int64
	hasEnded atomic.Bool
	// lose ends the attempt when the item is no longer held; nil until the task has begun. It is read and set under the run's lock.
	lose func()
}

// started says what start did with an item.
type started int

const (
	startedItem started = iota // the item runs in its own task
	busyItem                   // the item's earlier attempt still runs here; the claim was handed back
	handedBack                 // the loop is stopping; the claim was handed back
)

// start takes a slot and runs the item in its own task. An item that still has a task on this Station is never started a second
// time: both attempts would use the same workspace. Such a claim is handed back, so the server offers the item again later; a hand
// back does not count the claim, so the attempt is not lost. A claim under a higher fence than the running attempt's means the
// server has fenced that attempt out, so it is cancelled and writes nothing: an old handler that ignores its context cannot make the
// item cycle for ever.
func (r *run) start(hard context.Context, it client.Item, claimedAt time.Time) started {
	select {
	case r.sem <- struct{}{}:
	case <-r.stopCtx.Done():
		r.handBack(it, r.alive)
		return handedBack
	}
	name := fmt.Sprintf("item %s", it.Item)
	// The check and the entry are one step under the lock, and the task is entered before it can end: done takes the same lock, so
	// it cannot remove an entry that is not yet there.
	r.mu.Lock()
	if old, busy := r.tasks[it.Item]; busy {
		end := func() {}
		if it.Fence > old.fence && old.superseded.CompareAndSwap(false, true) {
			if end = old.lose; end == nil {
				end = old.cancel
			}
		}
		r.mu.Unlock()
		end()
		<-r.sem
		r.a.cfg.Log.Warn("the item still has a running attempt on this Station; handing the claim back", "item", it.Item.String(), "fence", it.Fence, "running_fence", old.fence)
		r.handBack(it, r.alive)
		return busyItem
	}
	tctx, cancel := context.WithCancel(hard)
	l := &live{fence: it.Fence, cancel: cancel}
	l.task = spawn.Go(tctx, name, func(c context.Context) error {
		defer r.done(it.Item, l)
		r.item(c, r.root, it, claimedAt, l)
		return nil
	})
	r.tasks[it.Item] = l
	r.mu.Unlock()
	return startedItem
}

// done frees the slot of an item and removes its entry, if the entry is still the one of the task that ended.
func (r *run) done(item uuid.UUID, l *live) {
	l.cancel()
	r.mu.Lock()
	if r.tasks[item] == l {
		delete(r.tasks, item)
	}
	r.mu.Unlock()
	<-r.sem
	select {
	case r.freed <- struct{}{}:
	default:
	}
}

// handled is what a handler gave when it ended.
type handled struct {
	res Result
	err error
}

// item runs one item: its handler, the renewal of its lease while the handler runs, and its end. It is a task of the agent, so a
// refusal it meets ends the loop through fail.
func (r *run) item(ctx, root context.Context, it client.Item, claimedAt time.Time, l *live) {
	log := r.a.cfg.Log.With("item", it.Item.String(), "kind", it.Kind, "fence", it.Fence)
	h := r.a.handlers[it.Kind]
	hctx, cancel := context.WithCancel(ctx)
	defer cancel()
	dropped, stopped := make(chan struct{}), make(chan struct{})
	k := &keeper{r: r, it: it, log: log, lease: leaseOf(it.LeaseSeconds, it.RenewInSeconds, it.LeaseExpiresAt, claimedAt), cancel: cancel, lost: dropped, lostAt: &l.lostAt, stop: sync.OnceFunc(func() { close(stopped) })}
	k.until = claimedAt.Add(k.lease)
	if s, is := h.(ItemStopper); is {
		k.stopNow = func() error { // under the program's own context, as the handler's may have ended
			sctx, end := context.WithTimeout(root, hardStopWait)
			defer end()
			return s.StopItem(sctx, it.Item)
		}
	}
	r.mu.Lock()
	l.lose = k.drop
	r.mu.Unlock()
	renewer := spawn.Go(hctx, "renew "+it.Item.String(), k.keep)
	w := Work{Item: it.Item, Subject: it.Subject, Kind: it.Kind, Fence: it.Fence, Attempt: it.Attempt, LeaseExpires: it.LeaseExpiresAt, Client: r.a.cfg.Client, Secrets: r.a.cfg.Secrets, Retry: r.again, Stopping: r.stopCtx.Done(), Stopped: stopped, Lost: dropped, Ended: k.end, Began: k.began, Lease: k.length, Clock: r.a.cfg.Clock}
	// The handler delivers its result over fin, which it closes when it ends, so the result is never read from memory the handler may
	// still be writing.
	fin := make(chan handled, 1)
	handler := spawn.Go(hctx, "handler "+it.Item.String(), func(c context.Context) error {
		defer close(fin)
		res, err := h.Handle(c, w)
		fin <- handled{res: res, err: err}
		return err
	})
	herr := handler.Wait(root)
	l.hasEnded.Store(true)
	cancel()
	if werr := renewer.Wait(root); werr != nil && !errors.Is(werr, context.Canceled) {
		log.Warn("the renewals ended with an error", "error", werr)
	}
	if k.isLost() {
		if k.stopOutside() && k.lapsed.Load() {
			r.drop(it)
		}
		return
	}
	if l.superseded.Load() {
		log.Warn("the item was given to this Station again under a higher fence; this attempt is fenced out and writes nothing")
		return
	}
	var res Result
	select {
	case got, ok := <-fin:
		if ok {
			res, herr = got.res, got.err
		}
	default:
		// The root ends only when the program ends. A handler that already reported its own result has finished the item at the server,
		// and one that has not is recovered by the lease, so no wait is needed: the item is left to its lease.
		log.Warn("the handler had not ended when the program stopped; the item is left to its lease")
		r.dropped.Store(true)
		return
	}
	r.conclude(ctx, it, res, herr)
}

// keeper renews the lease of an item while its handler runs, and hears in the answers that the item was stopped or is lost.
type keeper struct {
	r     *run
	it    client.Item
	log   *slog.Logger
	lease time.Duration
	// until is when the lease the server gave last ends, by the Station's own clock: its length counted from before the renewal was asked for,
	// so the two clocks need not agree. The reading is monotonic, so setting the machine's clock does not move it. Only the renewals write it, one at a time
	// (turn), and with it the length of the lease.
	until time.Time
	turn  sync.Mutex
	// lapsed says that the Station ended the work by itself, as its lease ran out: the server does not know.
	lapsed atomic.Bool
	// stop tells the handler to end the work and report it; cancel ends the handler's context.
	stop, cancel func()
	// stopNow ends by force what the handler runs outside its own calls; nil when there is nothing of the kind.
	stopNow func() error

	mu sync.Mutex
	// lost is closed, once, when the item is no longer held. over is set when nothing of the item runs any more.
	lost           chan struct{}
	lostAt         *atomic.Int64
	isGone, isOver bool
}

// leaseOf is how long a lease lasts: what the server says. From a server that does not, it is what is left of it by the Station's clock, which
// may be ahead of the server's, so it is never less than the three renewals that fit in every lease.
func leaseOf(seconds, renew int, expires, now time.Time) time.Duration {
	if seconds > 0 {
		return time.Duration(seconds) * time.Second
	}
	return max(expires.Sub(now), 3*time.Duration(renew)*time.Second)
}

// end is the Ended of the item's Work.
func (k *keeper) end() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.isOver = !k.isGone
	return k.isOver
}

func (k *keeper) isLost() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.isGone
}

// lose marks the item as no longer held, which its handler hears. It is false when it was before.
func (k *keeper) lose() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.isGone {
		return false
	}
	k.isGone = true
	k.lostAt.Store(k.r.now().UnixNano())
	close(k.lost)
	return true
}

// drop ends the work of an item that another Station may have by now: by force and at once.
func (k *keeper) drop() {
	if !k.lose() {
		return
	}
	if k.stopNow != nil {
		if err := k.stopNow(); err != nil {
			k.log.Warn("the work of a lost item could not be ended yet; it is tried again", "error", err)
		}
	}
	k.cancel()
}

// margin is how long before the end of the lease the work is asked to end.
func (k *keeper) margin() time.Duration { return min(leaseMargin, k.lease/4) }

// lapse ends the work of an item whose lease could not be renewed and is about to end. The server may give the item to another Station then,
// and it cannot be asked: the work is asked to end, and ended by force when the lease is nearly over. A handler with nothing left but its
// report goes on.
func (k *keeper) lapse(ctx context.Context) {
	k.mu.Lock()
	over := k.isOver
	k.mu.Unlock()
	if over || !k.lose() {
		return
	}
	k.lapsed.Store(true)
	k.log.Warn("the lease could not be renewed and is about to end; the work is ended, as another Station may be given the item")
	if k.stopNow == nil {
		k.cancel()
		return
	}
	k.stop()
	left := k.until.Sub(k.r.a.cfg.Clock.Now()) - min(killTime, k.margin()/2)
	if left > 0 && k.r.a.cfg.Wait(ctx, "the work of a lost item to end", left) != nil {
		return // the handler ended, or the program does
	}
	if err := k.stopNow(); err != nil {
		k.log.Warn("the work of a lost item could not be ended yet; it is tried again", "error", err)
	}
	k.cancel()
}

// stopOutside makes sure that nothing of a lost item runs on once its handler has ended, and tries until it works or the program stops: the
// item keeps its slot meanwhile, as what runs keeps the machine busy. It says whether that worked.
func (k *keeper) stopOutside() bool {
	for attempt := 1; k.stopNow != nil; attempt++ {
		err := k.stopNow()
		if err == nil {
			return true
		}
		k.log.Warn("the work of a lost item could not be ended; trying again", "error", err, "attempt", attempt)
		if !k.r.pause("the work of a lost item to end", k.r.backoff(attempt)) {
			return false
		}
	}
	return true
}

// keep renews as often as the server asks, which it says with the claim and again in each answer.
func (k *keeper) keep(ctx context.Context) error {
	period := k.first()
	for {
		beat, again := context.WithCancel(ctx)
		err := wait.EveryOn(beat, k.r.a.cfg.Pacer, period, func(c context.Context) {
			if next := k.renew(c, period); next != period {
				period = next
				again()
			}
		})
		again()
		if ctx.Err() != nil || !errors.Is(err, context.Canceled) {
			return err
		}
	}
}

// period is the time between two renewals: what the server asks for, or a third of the lease from a server that asks for nothing, and never
// longer than that third, so that two renewals may fail before the lease ends.
func (k *keeper) period(seconds int) time.Duration {
	third := max(k.lease/3, minRenewPeriod)
	if seconds <= 0 {
		return third
	}
	return min(max(time.Duration(seconds)*time.Second, minRenewPeriod), third)
}

// first is the period the claim asked for. The commands may begin, which renews, while the renewals start: the lease is read under the lock.
func (k *keeper) first() time.Duration {
	k.turn.Lock()
	defer k.turn.Unlock()
	return k.period(k.it.RenewInSeconds)
}

// renew renews the lease once and answers the time to the next renewal. When it fails and the next one would come too late to end the work
// before the lease does, the work is ended now.
func (k *keeper) renew(ctx context.Context, period time.Duration) time.Duration {
	k.turn.Lock()
	defer k.turn.Unlock()
	asked := k.r.a.cfg.Clock.Now()
	last := k.until.Add(-k.margin())
	// An answer that comes after that is of no use, and waiting for it would let the lease run out.
	rctx, cancel := context.WithTimeout(ctx, max(last.Sub(asked), minRenewPeriod))
	defer cancel()
	got, err := k.r.a.cfg.Server.Renew(rctx, k.it.Item, k.it.Fence)
	switch {
	case err == nil:
		if k.isLost() {
			return period // the answer came while the work was being ended: it is not begun again
		}
		if l := leaseOf(got.LeaseSeconds, got.RenewInSeconds, got.LeaseExpiresAt, asked); l > 0 {
			k.lease = l // an answer that says nothing of the length leaves it as it was
		}
		k.until = asked.Add(k.lease)
		if got.Stop {
			k.log.Info("the server asks for the item to be stopped")
			k.stop()
		}
		return k.period(got.RenewInSeconds)
	case errors.Is(err, client.ErrRefused):
		k.r.fail(err)
	case errors.Is(err, client.ErrConflict), errors.Is(err, client.ErrNotFound):
		k.log.Warn("the lease is lost; the handler is cancelled", "error", err)
		k.drop()
	default:
		k.log.Warn("the lease was not renewed; trying again at the next renewal", "error", err)
		if k.r.a.cfg.Clock.Now().Add(period).After(last) {
			k.lapse(ctx)
		}
	}
	return period
}

// began is the Began of the item's Work: a renewal now. One that fails is made again at the next.
func (k *keeper) began(ctx context.Context) { k.renew(ctx, k.first()) }

// length is the Lease of the item's Work.
func (k *keeper) length() time.Duration {
	k.turn.Lock()
	defer k.turn.Unlock()
	return k.lease
}

// drop tells the server that the Station ended the work of an item by itself, since the server may wait for it for as long as the lease it gave
// last, which the Station may not have heard of.
func (r *run) drop(it client.Item) {
	err := r.retry("the server to hear that the work of a lost item ended", func(c context.Context) error {
		return r.a.cfg.Server.Drop(c, it.Item, it.Fence)
	})
	switch {
	case errors.Is(err, client.ErrRefused):
		r.fail(err)
	case err != nil:
		r.a.cfg.Log.Warn("the server was not told that the work of an item ended; it is lost when its lease ends", "item", it.Item.String(), "error", err)
	}
}

// conclude ends an item whose handler has ended: nothing when the handler reported its own result, a hand-back when the program is
// stopping, and otherwise the finish with the handler's result, or a failure when it gave none the server accepts.
func (r *run) conclude(ctx context.Context, it client.Item, res Result, herr error) {
	log := r.a.cfg.Log.With("item", it.Item.String(), "kind", it.Kind, "fence", it.Fence)
	if res.Reported {
		return
	}
	if res.Digest != "" {
		log.Info("step ran", "digest", res.Digest)
	}
	if res.Release && !res.Started {
		r.handBack(it)
		return
	}
	isCut := errors.Is(herr, ErrStopping) // its work is ended before the handler's context is, and it had begun
	if isCut || ctx.Err() != nil {
		if isCut || res.Started {
			log.Warn("the work had begun when the program stopped; the item is given up")
			r.dropped.Store(true)
			return
		}
		r.handBack(it)
		return
	}
	outcome, code := res.Outcome, res.Code
	if herr != nil {
		log.Warn("the handler failed", "error", herr)
		outcome, code = "failed", "handler_error"
	} else if (outcome != "succeeded" && outcome != "failed") || !codePattern.MatchString(code) {
		log.Warn("the handler gave a result the server does not accept", "outcome", outcome, "code", code)
		outcome, code = "failed", "handler_error"
	}
	r.finish(it, outcome, code)
}

// finish writes the item's result, trying the same finish again while the server cannot be reached.
func (r *run) finish(it client.Item, outcome, code string) {
	log := r.a.cfg.Log.With("item", it.Item.String(), "fence", it.Fence)
	err := r.retry("the result to be written", func(c context.Context) error {
		_, err := r.a.cfg.Server.Finish(c, it.Item, it.Fence, outcome, code)
		return err
	})
	switch {
	case err == nil:
		log.Info("item finished", "outcome", outcome, "code", code)
	case errors.Is(err, client.ErrRefused):
		r.fail(err)
	case errors.Is(err, client.ErrConflict), errors.Is(err, client.ErrNotFound):
		log.Warn("the item is no longer held; its result was not written", "error", err)
	default:
		log.Warn("the item's result was not written; the server will hand the item back when its lease ends", "error", err)
	}
}

// handBack gives an item back under its fence, trying again while the server cannot be reached. each is called before every try.
func (r *run) handBack(it client.Item, each ...func()) {
	log := r.a.cfg.Log.With("item", it.Item.String(), "fence", it.Fence)
	err := r.retry("the item to be handed back", func(c context.Context) error {
		for _, f := range each {
			f()
		}
		return r.a.cfg.Server.Release(c, it.Item, it.Fence)
	})
	switch {
	case err == nil:
		log.Info("item handed back")
	case errors.Is(err, client.ErrRefused):
		r.fail(err)
	case errors.Is(err, client.ErrConflict):
		// The work was begun by a request whose answer was lost, and nothing of it ran here: the server hears that now, and not when a lease that
		// may be long ends. An item this Station holds no more is not changed by it.
		log.Warn("the item could not be handed back; the server is told that nothing of it runs here", "error", err)
		r.drop(it)
	default:
		log.Warn("the item was not handed back; the server will queue it again when its lease ends", "error", err)
	}
}

// retry runs a call of the server, and when the server cannot be reached waits and runs it again, until it answers, the loop's
// handlers are cancelled, or the answer is one a retry does not change. The calls are made with the caller's context, which no stop
// cancels, so a write that has begun is not cut short; the waits end when the handlers are cancelled.
func (r *run) retry(what string, call func(context.Context) error) error {
	for attempt := 1; ; attempt++ {
		err := call(r.root)
		if err == nil || !client.MayTryAgain(err) {
			return err
		}
		r.a.cfg.Log.Warn("the server did not answer; trying again", "error", err, "for", what, "attempt", attempt)
		if !r.pause(what, r.backoff(attempt)) {
			return err
		}
	}
}

// again is the Retry of a handler's Work: the call is made under ctx, the item's own, so a lost lease ends it.
func (r *run) again(ctx context.Context, what string, call func(context.Context) error) error {
	for attempt := 1; ; attempt++ {
		err := call(ctx)
		if err == nil || !client.MayTryAgain(err) {
			return err
		}
		r.a.cfg.Log.Warn("the server did not take it; trying again", "error", err, "for", what, "attempt", attempt)
		if werr := r.a.cfg.Wait(ctx, what, r.backoff(attempt)); werr != nil {
			return errors.Join(err, werr)
		}
	}
}

// shutdown ends the work the handlers hold outside the agent's calls, once the grace period is over. Each handler that is a Stopper is
// stopped under the context of the run, which the caller ends only when the program ends, so the stop does not depend on the contexts of
// the items, which the stop cancels.
func (a *Agent) shutdown(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, hardStopWait)
	defer cancel()
	for kind, h := range a.handlers {
		st, ok := h.(Stopper)
		if !ok {
			continue
		}
		if err := st.StopAll(ctx); err != nil {
			a.cfg.Log.Warn("the work of a kind could not be stopped", "kind", kind, "error", err)
		}
	}
}

// drain waits for the running items, first for the grace period, then cancels the handlers and waits for them to end, for a bounded
// time, since a handler that ignores its context is not waited for for ever.
func (r *run) drain(root context.Context) {
	r.mu.Lock()
	tasks := make([]*spawn.Task, 0, len(r.tasks))
	for _, l := range r.tasks {
		tasks = append(tasks, l.task)
	}
	r.mu.Unlock()
	graceCtx, cancelGrace := context.WithTimeout(root, r.a.cfg.Grace)
	defer cancelGrace()
	for _, t := range tasks {
		if err := t.Wait(graceCtx); err != nil {
			r.a.shutdown(root)
			r.hardCancel()
			r.a.cfg.Log.Warn("the handlers did not end within the grace period; stopping their work and cancelling them")
			break
		}
	}
	hardCtx, cancelHard := context.WithTimeout(root, hardStopWait)
	defer cancelHard()
	for _, t := range tasks {
		if err := t.Wait(hardCtx); err != nil {
			r.a.cfg.Log.Warn("a handler did not end after it was cancelled; its item is left to its lease", "task", t.Name())
			return
		}
	}
}
