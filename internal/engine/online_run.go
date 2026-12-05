package engine

// The runner of online steps. It runs in every server that has open jobs, after the server has started and while it serves: the
// server does not wait for it. One step at a time is run for each job, by the server that holds its lease; a server that dies
// holds the lease until it runs out (a heartbeat extends it), and then another takes the step over from the cursor the last
// committed batch left. Every time in the table is the database's clock, so servers whose clocks differ agree on whose lease has
// run out; and a step that changes the schema also takes a session advisory lock for as long as it runs, so that a second server
// cannot start the same DDL even if it took the lease (a pause, a partition). A step that fails waits longer each time and is
// parked after a few, for a person to look at. A step that needs the owner of the tables, in a server that is not the owner, is
// not started: it says why in its row and waits for a server that is. The runner supervises itself: a failed read or a panic is
// logged and tried again after a pause that grows, and the runner says it is alive in the roster, so that readiness can tell when
// nothing is running the steps.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/store/online"
)

// onlineRunner runs the open jobs of a database.
type onlineRunner struct {
	d      *dbx
	log    *slog.Logger
	holder string
	// ttl is how long a lease lasts without a heartbeat; poll is the pause between looks at the jobs.
	ttl, poll time.Duration
	// maxAttempts is how many failures in a row park a step.
	maxAttempts int
	// serversBelow lists the servers that do not know schema v and are running (Engine.olderThan).
	serversBelow func(ctx context.Context, v int) ([]string, error)
	// hook is for tests: it is called at named points and an error it returns stops the runner at that point as a crash would,
	// leaving whatever the database holds (a lease not released, a step done and not recorded).
	hook func(point string, job online.Job) error
	// fault is for tests: an error it returns stands for a failed read at the start of a pass.
	fault func() error
	// known is the newest schema this build knows: jobs of newer migrations are another build's to run.
	known int
	// restarts counts the passes that failed and were begun again; retryPause is the first pause before one (a second).
	restarts   int
	retryPause time.Duration
	beatWarned time.Time // when the failure of the runner's heartbeat was last logged
}

var errKilled = errors.New("online: the runner was stopped at a test's crash point")

// errStepWaits is what runStep returns for a step it did not start (this server is not the tables' owner; another server runs it):
// the step waits and the runner goes on without it.
var errStepWaits = errors.New("online: the step waits for a server that can run it")

// newHolder names a runner that is not a server's (MigrateAll): a random id. A server's runner is named by the server's own id
// (Engine.instance), which its log and its row of the roster carry, so an operator can find the server from a job row; no host name
// is written to the database.
func newHolder() string {
	b := make([]byte, 6)
	rand.Read(b)
	return "mig_" + hex.EncodeToString(b)
}

func (r *onlineRunner) jobs() online.Jobs { return online.Jobs{Q: r.d.DB, PG: r.d.pg} }

func (r *onlineRunner) at(point string, j online.Job) error {
	if r.hook != nil {
		return r.hook(point, j)
	}
	return nil
}

// ensureJobs queues the steps of every online migration this build knows and the database has applied, that have no row: a
// database whose migration was applied by a build that did not queue them (a stand-in the repair rebuilt) still gets them done.
func (r *onlineRunner) ensureJobs(ctx context.Context, version int) error {
	for n, m := range onlineByNumber {
		if n > version || n > r.known {
			continue
		}
		for i, s := range m.steps {
			state := online.StateWaiting
			if !r.d.pg {
				state = online.StateDone
			}
			if err := r.jobs().Declare(ctx, n, s.Name, i, s.RunsAs, state); err != nil {
				return err
			}
		}
	}
	return nil
}

// contractNotStarted says whether a migration is a contract that has not started: its steps wait for conditions, and do not hold back the
// migrations after it.
func contractNotStarted(m *onlineMigration, all []online.Job, n int) bool {
	if m == nil || m.kind != kindContract {
		return false
	}
	for _, j := range all {
		if j.Migration == n && j.StartedAt > 0 {
			return false
		}
	}
	return true
}

// runPending runs steps, one after another, until none can run now. It returns how many jobs are open (of any migration) when it
// stops, and whether it ran anything.
func (r *onlineRunner) runPending(ctx context.Context) (open int, ran bool, err error) {
	waiting := map[string]bool{} // steps this server cannot run: not looked at again in this pass
	for {
		all, err := r.jobs().All(ctx)
		if err != nil {
			return 0, ran, err
		}
		now, err := r.jobs().Now(ctx)
		if err != nil {
			return 0, ran, err
		}
		open = 0
		done := map[string]bool{}
		openIn := map[int]bool{} // migrations with a step not done
		for _, j := range all {
			if j.State == online.StateDone {
				done[j.Job] = true
				continue
			}
			open++
			if m := onlineOf(j.Migration); m != nil && !contractNotStarted(m, all, j.Migration) {
				openIn[j.Migration] = true
			}
		}
		var next *online.Job
		var nextStep *onlineStep
		for i := range all {
			j := all[i]
			if j.State == online.StateDone || j.State == online.StateParked || j.Migration > r.known || next != nil || waiting[j.Job] {
				continue
			}
			m := onlineOf(j.Migration)
			if m == nil || j.Ordinal >= len(m.steps) || m.steps[j.Ordinal].Name != j.Step {
				continue // not a step this build knows: another build's
			}
			if j.Ordinal > 0 && !done[online.JobName(j.Migration, m.steps[j.Ordinal-1].Name)] {
				continue // the step before it in its migration is not done
			}
			older := false // an older migration's steps are finished first
			for n := range openIn {
				if n < j.Migration {
					older = true
				}
			}
			if older {
				continue
			}
			if j.State == online.StateRunning && j.LeaseUntil >= now {
				continue // another server holds it
			}
			if j.State == online.StateFailed && now-j.FinishedAt < online.RetryDelay(j.Attempts) {
				continue
			}
			step := &m.steps[j.Ordinal]
			if j.StartedAt == 0 && (j.Ordinal == 0 && m.kind == kindContract || step.NeedsNoOlder) {
				if why, err := r.waitsFor(ctx, j.Migration, m, step, all); err != nil {
					return open, ran, err
				} else if why != "" {
					if j.LastError != why {
						_ = r.jobs().Note(ctx, j.Migration, j.Step, why)
					}
					continue
				}
			}
			next, nextStep = &all[i], step
		}
		if next == nil {
			return open, ran, r.finishContracts(ctx)
		}
		if err := r.runStep(ctx, *next, *nextStep); err != nil {
			if errors.Is(err, errStepWaits) {
				waiting[next.Job] = true
				continue
			}
			if errors.Is(err, errKilled) || ctx.Err() != nil {
				return open, ran, err
			}
			r.log.Warn("an online migration step did not finish; it will be tried again", "migration", next.Migration, "step", next.Step, "err", err)
		}
		ran = true
	}
}

// waitsFor says why a step may not start, or "" when it may. A contract migration waits for the migrations it needs to be complete,
// for an operator to release it, and for the servers that do not know its schema to be gone; a step that checks what servers write
// waits for those servers alone.
func (r *onlineRunner) waitsFor(ctx context.Context, n int, m *onlineMigration, step *onlineStep, all []online.Job) (string, error) {
	if m.kind == kindContract {
		for _, d := range m.needs {
			complete, any := true, false
			for _, j := range all {
				if j.Migration == d {
					any = true
					complete = complete && j.State == online.StateDone
				}
			}
			if !any || !complete {
				return fmt.Sprintf("waits for the online steps of migration %d to finish", d), nil
			}
		}
		released, err := (online.Actions{Q: r.d.DB, PG: r.d.pg}).Released(ctx, n)
		if err != nil {
			return "", err
		}
		if !released {
			return fmt.Sprintf("waiting for release: this contract migration removes what builds before schema %d need and cannot be undone; an operator releases it with "+
				"`launchway doctor migrations --release %d --reason \"...\"`", n, n), nil
		}
	}
	older := func() (string, error) {
		if r.serversBelow == nil {
			return "", nil
		}
		below, err := r.serversBelow(ctx, n)
		if err != nil {
			return "waits: it cannot tell whether servers older than schema " + fmt.Sprint(n) + " are running (" + err.Error() + ")", nil
		}
		if len(below) > 0 {
			return fmt.Sprintf("waits for %d server(s) that do not know schema %d to stop (%s): the step would break them", len(below), n, strings.Join(below[:min(len(below), 3)], ", ")), nil
		}
		return "", nil
	}
	// Look first: while an older server runs, the minimum is not raised (that would make it unready before the contract can proceed).
	if why, err := older(); why != "" || err != nil {
		return why, err
	}
	if m.kind == kindContract && step == &m.steps[0] {
		// Then raise the minimum, then look AGAIN: a build older than the contract that starts from here on is refused, and one that
		// appeared between the first look and the raise is seen by the second. Raising it is idempotent.
		now, err := r.jobs().Now(ctx)
		if err != nil {
			return "", err
		}
		if err := store.RaiseMinimum(dbxConn{r.d}, n, now); err != nil {
			return "", err
		}
		return older()
	}
	return "", nil
}

// finishContracts raises the database's minimum code schema for each contract migration whose steps are all done. It is
// idempotent: the minimum was raised before the first step, and a crash after the last is mended by the next look.
func (r *onlineRunner) finishContracts(ctx context.Context) error {
	all, err := r.jobs().All(ctx)
	if err != nil {
		return err
	}
	now, err := r.jobs().Now(ctx)
	if err != nil {
		return err
	}
	for n, m := range onlineByNumber {
		if m.kind != kindContract || n > r.known {
			continue
		}
		complete, any := true, false
		for _, j := range all {
			if j.Migration == n {
				any = true
				complete = complete && j.State == online.StateDone
			}
		}
		if any && complete {
			if err := store.RaiseMinimum(dbxConn{r.d}, n, now); err != nil {
				return err
			}
		}
	}
	return nil
}

// runStep takes the lease and the step's advisory lock, runs the step with a heartbeat, and records how it ended.
func (r *onlineRunner) runStep(ctx context.Context, j online.Job, s onlineStep) error {
	jobs := r.jobs()
	if r.d.pg && s.RunsAs == online.RunsAsOwner {
		role, not, err := online.Owns(ctx, r.d.DB, s.Tables)
		if err != nil {
			return err
		}
		if len(not) > 0 {
			msg := fmt.Sprintf("step %s of migration %d changes %s, which the database role %q does not own: it waits for a server that connects as the owner "+
				"(start one server with the owner's database address: `launchway migrate` does not yet run online steps, so until it does nothing else runs it)", s.Name, j.Migration, strings.Join(not, ", "), role)
			if j.LastError != msg {
				r.log.Warn("an online migration step needs the owner of the tables and this server is not the owner; the step waits", "migration", j.Migration, "step", s.Name, "role", role, "tables", not)
				_ = jobs.Note(ctx, j.Migration, s.Name, msg)
			}
			return errStepWaits
		}
	}
	held, ok, err := jobs.Acquire(ctx, j.Migration, s.Name, r.holder, r.ttl.Milliseconds())
	if err != nil {
		return err
	}
	if !ok {
		return errStepWaits
	}
	var lock *online.Lock
	if r.d.pg {
		// The lease says who should run the step; the lock says who is running it. A server that took the lease while another still
		// ran the step (a clock, a pause) must not start the same DDL beside it.
		lk, got, err := online.StepLock(ctx, r.d.DB, j.Migration, j.Ordinal)
		if err != nil {
			_ = jobs.Hold(ctx, held, "")
			return err
		}
		if !got {
			_ = jobs.Hold(ctx, held, "")
			return errStepWaits
		}
		defer lk.Release()
		lock = lk
	}
	if err := r.at("acquired", held); err != nil {
		return err
	}
	rctx, cancel := context.WithCancel(ctx)
	defer cancel() // whatever happens below, the heartbeat stops with the step
	lost := make(chan struct{})
	var lockErr error // set by the heartbeat before it cancels the step; read after hbDone
	hbDone := make(chan struct{})
	go func() {
		defer close(hbDone)
		t := time.NewTicker(max(r.ttl/3, time.Millisecond))
		defer t.Stop()
		for {
			select {
			case <-rctx.Done():
				return
			case <-t.C:
				if err := jobs.Heartbeat(rctx, held, r.ttl.Milliseconds()); errors.Is(err, online.ErrLeaseLost) {
					close(lost)
					cancel()
					return
				}
				if lock != nil {
					if err := lock.Alive(rctx); err != nil && rctx.Err() == nil {
						lockErr = err
						cancel()
						return
					}
					r.beat(rctx) // the runner is alive for as long as a step runs, however long it is
				}
			}
		}
	}()
	run := &online.Env{DB: r.d.DB, Log: r.log, Job: held}
	run.Checkpoint = online.BatchCheckpoint(r.d.pg, held, func(cursor string, rows int64) error {
		return r.at("batch", online.Job{Job: held.Job, Migration: held.Migration, Step: held.Step, Cursor: cursor, RowsDone: rows})
	})
	panicked := false
	stepErr := func() (err error) {
		defer func() { // a panic in a step is a failed step, recorded and counted toward parking, not a step that hangs for ever
			if p := recover(); p != nil {
				panicked = true
				r.log.Error("an online migration step panicked", "migration", held.Migration, "step", held.Step, "panic", fmt.Sprint(p), "stack", string(debug.Stack()))
				err = fmt.Errorf("the step panicked: %v", p)
			}
		}()
		return s.run(rctx, run)
	}()
	cancel()
	<-hbDone
	select {
	case <-lost:
		return fmt.Errorf("%w: it stopped", online.ErrLeaseLost)
	default:
	}
	if lockErr != nil {
		stepErr = lockErr // the step was stopped because it was no longer protected: it failed, and says why
	}
	if errors.Is(stepErr, errKilled) {
		return stepErr
	}
	if stepErr != nil {
		if ctx.Err() != nil { // shutdown: let go of the lease so that another server takes the step at once
			if panicked {
				r.log.Warn("an online migration step panicked while the server was stopping; it is not counted as a failed attempt", "migration", held.Migration, "step", held.Step, "err", stepErr)
			}
			_ = jobs.Hold(context.Background(), held, "")
			return ctx.Err()
		}
		if err := jobs.Fail(ctx, held, stepErr.Error(), r.maxAttempts); err != nil && !errors.Is(err, online.ErrLeaseLost) {
			return err
		}
		return stepErr
	}
	if err := r.at("step-done", held); err != nil {
		return err
	}
	if err := jobs.Finish(ctx, held); err != nil {
		return err
	}
	r.log.Info("an online migration step is done", "migration", held.Migration, "step", held.Step)
	return r.at("finished", held)
}

// pass is one look at the jobs: queue what is missing, run what can run. It returns how many are open.
func (r *onlineRunner) pass(ctx context.Context, version int) (open int, err error) {
	defer func() {
		if p := recover(); p != nil {
			r.log.Error("the online runner panicked", "panic", fmt.Sprint(p), "stack", string(debug.Stack()))
			err = fmt.Errorf("the online runner panicked: %v", p)
		}
	}()
	if r.fault != nil {
		if err := r.fault(); err != nil {
			return 0, err
		}
	}
	if err := r.ensureJobs(ctx, version); err != nil {
		return 0, err
	}
	open, _, err = r.runPending(ctx)
	return open, err
}

// run keeps looking for steps until none is open, or the context ends. A step that waits (for the owner, for older servers to
// go) keeps it looking, slowly. A failed read does not end it: it is logged, and the pass begins again after a pause that grows
// (one second, doubling, at most a minute), for as long as there is something to do.
func (r *onlineRunner) run(ctx context.Context, version int) error {
	pause := cmpOr(r.retryPause, time.Second)
	for {
		open, err := r.pass(ctx, version)
		switch {
		case errors.Is(err, errKilled):
			return err
		case ctx.Err() != nil:
			return ctx.Err()
		case err != nil:
			r.restarts++
			r.log.Error("the online migration runner failed a pass; it begins again", "err", err, "in", pause, "restarts", r.restarts)
			if e := sleepCtx(ctx, pause); e != nil {
				return e
			}
			pause = min(pause*2, 60*cmpOr(r.retryPause, time.Second))
			continue
		}
		pause = cmpOr(r.retryPause, time.Second)
		if open == 0 {
			return nil
		}
		r.beat(ctx)
		if err := sleepCtx(ctx, r.poll); err != nil {
			return err
		}
	}
}

// beat says to the roster, in a row of its own, that the runner is alive (between passes and for as long as a step runs): readiness says
// attention when open steps have nobody. A failure is logged when it begins and again at most every five minutes, and its end once.
func (r *onlineRunner) beat(ctx context.Context) {
	if !r.d.pg {
		return
	}
	err := (online.Roster{Q: r.d.DB, PG: true}).Beat(ctx, r.holder+"/online", buildName(), r.known, online.RunnerRole)
	switch {
	case err != nil && ctx.Err() == nil && time.Since(r.beatWarned) > 5*time.Minute:
		r.beatWarned = time.Now()
		r.log.Warn("the online runner could not write its heartbeat", "err", err)
	case err == nil && !r.beatWarned.IsZero():
		r.beatWarned = time.Time{}
		r.log.Info("the online runner writes its heartbeat again")
	}
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// newOnlineRunner is the runner of a server: a lease of thirty seconds, a look every five, a step parked after six failures.
func newOnlineRunner(d *dbx, known int, log *slog.Logger, serversBelow func(context.Context, int) ([]string, error)) *onlineRunner {
	return &onlineRunner{d: d, log: log, holder: newHolder(), ttl: 30 * time.Second, poll: 5 * time.Second, maxAttempts: 6,
		serversBelow: serversBelow, known: known}
}

// olderThan lists the servers that do not know schema v and are running: those in the roster seen within a minute, whatever role
// they connect as, and the connections of this role that do not name themselves or name an older schema (builds before the roster
// wrote no row).
func (e *Engine) olderThan(ctx context.Context, v int) ([]string, error) {
	var out []string
	if e.db.pg {
		names, err := (online.Roster{Q: e.db.DB, PG: true}).Below(ctx, v, 60_000)
		if err != nil {
			return nil, err
		}
		out = append(out, names...)
	}
	conns, err := e.serversBefore(ctx, v)
	if err != nil {
		return nil, err
	}
	for _, c := range conns {
		out = append(out, "a connection named "+fmt.Sprintf("%q", c))
	}
	return out, nil
}

// onlineTick is called by the reaper, often: it starts the runner when there are open jobs, and says every ten seconds that this
// server is running (the roster), and removes the rows of servers silent for a day.
func (e *Engine) onlineTick(ctx context.Context) {
	if !e.db.pg || e.schema < schemaHardening {
		return
	}
	if last := e.db.beatAt.Load(); time.Since(time.UnixMilli(last)) >= 10*time.Second && e.db.beatAt.CompareAndSwap(last, time.Now().UnixMilli()) {
		roster := online.Roster{Q: e.db.DB, PG: true}
		if err := roster.Beat(ctx, e.instance, buildName(), e.schema, "server"); err != nil {
			if w := e.db.beatWarned.Load(); w == 0 || time.Since(time.UnixMilli(w)) > 5*time.Minute { // when it begins, then at most every five minutes
				e.db.beatWarned.Store(time.Now().UnixMilli())
				e.log.Warn("could not write this server's row of the roster", "err", err)
			}
		} else {
			if e.db.beatWarned.Load() != 0 {
				e.db.beatWarned.Store(0)
				e.log.Info("this server writes its row of the roster again")
			}
			e.db.rosterID.Store(e.instance)
			_ = roster.Prune(ctx, 24*3_600_000)
			e.auditOnlineActions(ctx)
		}
	}
	e.startOnline(ctx)
}

// startOnline starts the runner in a server that finds open jobs: it serves meanwhile, and the runner stops when none is open.
// A server with no open job starts nothing, and SQLite never has one (its steps ran in the migration).
func (e *Engine) startOnline(ctx context.Context) {
	if !e.db.pg || e.schema < schemaHardening {
		return
	}
	started := true
	e.db.onlineOnce.Do(func() { started = false })
	if started {
		return
	}
	info, err := readSchema(ctxQuerier{e.db, ctx})
	if err != nil || info.Database < schemaHardening {
		return
	}
	st, err := (online.Jobs{Q: e.db.DB, PG: true}).Summary(ctx, 0, 0)
	if err != nil || st.Open == 0 {
		return
	}
	r := newOnlineRunner(e.db, e.schema, e.log, e.olderThan)
	r.holder = e.instance
	e.log.Info("the online migration runner starts", "server", e.instance, "open_steps", st.Open)
	e.bg.Add(1)
	go func() {
		defer e.bg.Done()
		if err := r.run(ctx, info.Database); err != nil && ctx.Err() == nil {
			e.log.Error("the online migration steps stopped", "err", err)
		}
	}()
}

// MigrateAll brings the database at addr to the schema this build knows and then runs every online step to the end, in this
// process, as the role the address names: the owner of the tables, for the steps that change them. It returns when every step is
// done, or at the first step that cannot run now (a contract step waiting for release or for older servers, a failed step), saying
// which. `launchway migrate` does not call it yet (it applies the transaction part of each migration and no online step), so the online
// steps that need the owner are run by a server started with the owner's address, in the background (startOnline); until the command
// runs them, a server with server.migrate: never cannot do that work.
func MigrateAll(ctx context.Context, addr string, log *slog.Logger) error {
	known, err := knownSchema()
	if err != nil {
		return err
	}
	if log == nil {
		log = slog.Default()
	}
	d, info, err := openDB(addr, 0, known, log)
	if err != nil {
		return err
	}
	defer d.Close()
	if !d.pg || info.Database < schemaHardening {
		return nil
	}
	e := &Engine{db: d}
	r := newOnlineRunner(d, known, log, e.olderThan)
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = (online.Roster{Q: d.DB, PG: true}).Delete(ctx, r.holder)
	}()
	if err := r.ensureJobs(ctx, info.Database); err != nil {
		return err
	}
	open, _, err := r.runPending(ctx)
	if err != nil {
		return err
	}
	if open > 0 {
		all, err := r.jobs().All(ctx)
		if err != nil {
			return err
		}
		var left []string
		for _, j := range all {
			if j.State != online.StateDone {
				msg := j.Job + " " + j.State
				if j.LastError != "" {
					msg += " (" + j.LastError + ")"
				}
				left = append(left, msg)
			}
		}
		return fmt.Errorf("online migration steps are not done: %s", strings.Join(left, "; "))
	}
	return nil
}

func cmpOr(d, fallback time.Duration) time.Duration {
	if d > 0 {
		return d
	}
	return fallback
}
