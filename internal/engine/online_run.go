package engine

// The runner of online steps. It runs in every server that has open jobs, after the server has started and while it serves: the
// server does not wait for it. One step at a time is run for each job, by the server that holds its lease; a server that dies
// holds the lease until it runs out (a heartbeat extends it), and then another takes the step over from the cursor the last
// committed batch left. A step that fails says why in its row and is tried again after a pause. A step that needs the owner of the
// tables, in a server that is not the owner, is not started: it says why in its row and waits for a server that is.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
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
	// ttl is how long a lease lasts without a heartbeat; poll is the pause between looks at the jobs; retryAfter is how long a
	// failed step waits before it is tried again.
	ttl, poll, retryAfter time.Duration
	now                   func() int64
	// serversBelow counts the connections of servers that do not know schema v; it is Engine.serversBefore.
	serversBelow func(ctx context.Context, v int) (int, error)
	// hook is for tests: it is called at named points and an error it returns stops the runner at that point as a crash would,
	// leaving whatever the database holds (a lease not released, a step done and not recorded).
	hook func(point string, job online.Job) error
	// known is the newest schema this build knows: jobs of newer migrations are another build's to run.
	known int
}

var errKilled = errors.New("online: the runner was stopped at a test's crash point")

// errStepWaits is what runStep returns for a step it did not start because this server cannot run it (it is not the tables' owner):
// the step waits, with its reason in its row, and the runner goes on without it.
var errStepWaits = errors.New("online: the step waits for a server that can run it")

func newHolder() string {
	host, _ := os.Hostname()
	b := make([]byte, 4)
	rand.Read(b)
	return fmt.Sprintf("%s/%d/%s", host, os.Getpid(), hex.EncodeToString(b))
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
			if err := r.jobs().Declare(ctx, n, s.Name, i, s.RunsAs, state, r.now()); err != nil {
				return err
			}
		}
	}
	return nil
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
		open = 0
		var next *online.Job
		var nextStep *onlineStep
		done := map[string]bool{}
		for _, j := range all {
			if j.State == online.StateDone {
				done[j.Job] = true
				continue
			}
			open++
		}
		for i := range all {
			j := all[i]
			if j.State == online.StateDone || j.Migration > r.known || next != nil || waiting[j.Job] {
				continue
			}
			m := onlineOf(j.Migration)
			if m == nil || j.Ordinal >= len(m.steps) || m.steps[j.Ordinal].Name != j.Step {
				continue // not a step this build knows: another build's
			}
			if j.Ordinal > 0 && !done[online.JobName(j.Migration, m.steps[j.Ordinal-1].Name)] {
				continue // the step before it in its migration is not done
			}
			now := r.now()
			if j.State == online.StateRunning && j.LeaseUntil >= now {
				continue // another server holds it
			}
			if j.State == online.StateFailed && now-j.FinishedAt < r.retryAfter.Milliseconds() {
				continue
			}
			if m.kind == kindContract && j.Ordinal == 0 {
				if why, err := r.contractWaits(ctx, j.Migration, m, all); err != nil {
					return open, ran, err
				} else if why != "" {
					if j.LastError != why {
						_ = r.jobs().Note(ctx, j.Migration, j.Step, why)
					}
					continue
				}
			}
			next, nextStep = &all[i], &m.steps[j.Ordinal]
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

// contractWaits says why a contract migration may not start, or "" when it may: the migrations it needs are not all complete, or a
// server that does not know its schema is still connected.
func (r *onlineRunner) contractWaits(ctx context.Context, n int, m *onlineMigration, all []online.Job) (string, error) {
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
	if r.serversBelow == nil {
		return "", nil
	}
	below, err := r.serversBelow(ctx, n)
	if err != nil {
		return "waits: it cannot tell whether servers older than schema " + fmt.Sprint(n) + " are connected (" + err.Error() + ")", nil
	}
	if below > 0 {
		return fmt.Sprintf("waits for %d connection(s) of servers that do not know schema %d to close (the contract step would break them)", below, n), nil
	}
	return "", nil
}

// finishContracts raises the database's minimum code schema for each contract migration whose steps are all done. It is
// idempotent: a crash between the last step and this is mended by the next look.
func (r *onlineRunner) finishContracts(ctx context.Context) error {
	all, err := r.jobs().All(ctx)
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
			if err := store.RaiseMinimum(dbxConn{r.d}, n, r.now()); err != nil {
				return err
			}
		}
	}
	return nil
}

// runStep takes the lease, runs the step with a heartbeat, and records how it ended.
func (r *onlineRunner) runStep(ctx context.Context, j online.Job, s onlineStep) error {
	jobs := r.jobs()
	if r.d.pg && s.RunsAs == online.RunsAsOwner {
		role, not, err := online.Owns(ctx, r.d.DB, s.Tables)
		if err != nil {
			return err
		}
		if len(not) > 0 {
			msg := fmt.Sprintf("step %s of migration %d changes %s, which the database role %q does not own: it waits for a server that connects as the owner "+
				"(start one server with the owner's database address; until a separate migrate command exists, nothing else runs it)", s.Name, j.Migration, strings.Join(not, ", "), role)
			if j.LastError != msg {
				r.log.Warn("an online migration step needs the owner of the tables and this server is not the owner; the step waits", "migration", j.Migration, "step", s.Name, "role", role, "tables", not)
				_ = jobs.Note(ctx, j.Migration, s.Name, msg)
			}
			return errStepWaits
		}
	}
	held, ok, err := jobs.Acquire(ctx, j.Migration, s.Name, r.holder, r.now(), r.ttl.Milliseconds())
	if err != nil || !ok {
		return err
	}
	if err := r.at("acquired", held); err != nil {
		return err
	}
	rctx, cancel := context.WithCancel(ctx)
	lost := make(chan struct{})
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
				if err := jobs.Heartbeat(rctx, held, r.now(), r.ttl.Milliseconds()); errors.Is(err, online.ErrLeaseLost) {
					close(lost)
					cancel()
					return
				}
			}
		}
	}()
	run := &online.Env{DB: r.d.DB, Log: r.log, Job: held}
	run.Checkpoint = online.BatchCheckpoint(r.d.pg, held, r.now, func(cursor string, rows int64) error {
		return r.at("batch", online.Job{Job: held.Job, Migration: held.Migration, Step: held.Step, Cursor: cursor, RowsDone: rows})
	})
	stepErr := s.run(rctx, run)
	cancel()
	<-hbDone
	select {
	case <-lost:
		return fmt.Errorf("%w: it stopped", online.ErrLeaseLost)
	default:
	}
	if errors.Is(stepErr, errKilled) {
		return stepErr
	}
	if stepErr != nil {
		if ctx.Err() != nil { // shutdown: let go of the lease so that another server takes the step at once
			_ = jobs.Hold(context.Background(), held, "")
			return ctx.Err()
		}
		if err := jobs.Fail(ctx, held, r.now(), stepErr.Error()); err != nil && !errors.Is(err, online.ErrLeaseLost) {
			return err
		}
		return stepErr
	}
	if err := r.at("step-done", held); err != nil {
		return err
	}
	if err := jobs.Finish(ctx, held, r.now()); err != nil {
		return err
	}
	r.log.Info("an online migration step is done", "migration", held.Migration, "step", held.Step)
	return r.at("finished", held)
}

// run keeps looking for steps until none is open, or the context ends. A step that waits (for the owner, for older servers to
// go) keeps it looking, slowly.
func (r *onlineRunner) run(ctx context.Context, version int) error {
	if err := r.ensureJobs(ctx, version); err != nil {
		return err
	}
	for {
		open, _, err := r.runPending(ctx)
		if err != nil {
			return err
		}
		if open == 0 {
			return nil
		}
		if err := sleepCtx(ctx, r.poll); err != nil {
			return err
		}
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

// newOnlineRunner is the runner of a server: a lease of thirty seconds, a look every five, a failed step tried again after a minute.
func newOnlineRunner(d *dbx, known int, log *slog.Logger, serversBelow func(context.Context, int) (int, error)) *onlineRunner {
	return &onlineRunner{d: d, log: log, holder: newHolder(), ttl: 30 * time.Second, poll: 5 * time.Second, retryAfter: time.Minute,
		now: func() int64 { return time.Now().UnixMilli() }, serversBelow: serversBelow, known: known}
}

// startOnline starts the runner in a server that finds open jobs: it serves meanwhile, and the runner stops when none is open.
// A server with no open job starts nothing, and SQLite never has one (its steps ran in the migration).
func (e *Engine) startOnline(ctx context.Context) {
	if !e.db.pg || e.schema < schemaJobs {
		return
	}
	started := true
	e.db.onlineOnce.Do(func() { started = false })
	if started {
		return
	}
	info, err := readSchema(ctxQuerier{e.db, ctx})
	if err != nil || info.Database < schemaJobs {
		return
	}
	jobs := online.Jobs{Q: e.db.DB, PG: true}
	if _, open, _, err := jobs.Summary(ctx); err != nil || open == 0 {
		return
	}
	r := newOnlineRunner(e.db, e.schema, e.log, func(ctx context.Context, v int) (int, error) {
		names, err := e.serversBefore(ctx, v)
		return len(names), err
	})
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
// done, or at the first step that cannot run now (a contract step waiting for older servers, a failed step), saying which. It is
// what a separate migrate command will call; until it exists, a server started with the owner's address does the same work in the
// background (startOnline).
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
	if !d.pg || info.Database < schemaJobs {
		return nil
	}
	r := newOnlineRunner(d, known, log, func(ctx context.Context, v int) (int, error) {
		e := &Engine{db: d}
		names, err := e.serversBefore(ctx, v)
		return len(names), err
	})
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
