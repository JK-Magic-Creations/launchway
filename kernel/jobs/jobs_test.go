package jobs

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/operate"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

var errBoom = errors.New("a handler that always fails")

// module is a module's view of a queue, with what its handlers say they did.
type module struct {
	t      *testing.T
	scope  tenancy.Scope
	reg    *Registry
	queue  *Queue
	op     *operate.Queue
	ran    chan Lease
	failed chan struct{}
}

func noWork(context.Context, tenancy.Tx, Lease, []byte) error { return nil }

// newModule registers a module's kinds through this part and makes the queue the operator would, in a cell with one Organization.
func newModule(t *testing.T) *module {
	t.Helper()
	keys := crypttest.New(t)
	cell, _ := wall.NewCellWith(t, wall.Pool{Participants: []tenancy.Participant{keys.Participant()}})
	m := &module{t: t, scope: wall.NewOrganization(t, cell, "module-a"), ran: make(chan Lease, 16), failed: make(chan struct{}, 4)}
	reg := operate.NewRegistry()
	crypttest.Provision(t, keys, m.scope)
	m.reg = RegistryOf(reg)
	m.must(m.reg.Register("note", func(ctx context.Context, tx tenancy.Tx, lease Lease, _ []byte) error {
		if err := Fenced(ctx, tx, lease); err != nil {
			return err
		}
		m.ran <- lease
		return nil
	}, KindOptions{Timeout: MaxTxTimeout}))
	m.must(m.reg.Register("bad", func(context.Context, tenancy.Tx, Lease, []byte) error {
		m.failed <- struct{}{}
		return errBoom
	}, KindOptions{}))
	m.must(m.reg.RegisterLong("slow", func(context.Context, Lease, []byte) (Record, error) { return nil, nil }, KindOptions{Timeout: DefaultLongTimeout}))
	m.must(m.reg.Register("tick", noWork, KindOptions{}))
	m.must(m.reg.EveryOrganization("tick", time.Hour))
	m.must(m.reg.Register("daily", noWork, KindOptions{}))
	m.must(m.reg.EveryOrganizationAt("daily", "03:30", "UTC"))
	if err := m.reg.Register("note", noWork, KindOptions{}); !errors.Is(err, ErrDuplicateName) {
		t.Errorf("a kind registered twice: %v", err)
	}
	op, err := operate.NewQueue(operate.Config{Cell: cell, Registry: reg, Crypt: keys, Clock: clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)), Poll: 5 * time.Millisecond, Tick: 5 * time.Millisecond})
	m.must(err)
	m.op, m.queue = op, QueueOf(op)
	if err = m.reg.Register("late", noWork, KindOptions{}); !errors.Is(err, ErrSealed) {
		t.Errorf("a registration after the queue was made: %v", err)
	}
	return m
}

func (m *module) must(err error) {
	m.t.Helper()
	if err != nil {
		m.t.Fatal(err)
	}
}

// in runs fn in a transaction bound to the module's Organization.
func (m *module) in(fn func(ctx context.Context, tx tenancy.Tx) error) {
	m.t.Helper()
	m.must(tenancy.InOrg(m.t.Context(), m.scope, tenancy.Options{}, fn))
}

// enqueue adds jobs with every option, and two that fail for good; it returns the first job and the one that waits an hour.
func (m *module) enqueue() (first, later JobID) {
	m.t.Helper()
	far := time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC)
	m.in(func(ctx context.Context, tx tenancy.Tx) (err error) {
		q, scope := m.queue, m.scope
		if first, err = q.Enqueue(ctx, tx, scope, "note", "one", Priority(5), MaxAttempts(3), Timeout(time.Second), PayloadVersion(1)); err != nil {
			return err
		}
		if later, err = q.Enqueue(ctx, tx, scope, "note", "later", Delay(time.Hour), DedupKey("same")); err != nil {
			return err
		}
		if _, err = q.Enqueue(ctx, tx, scope, "note", "at", RunAt(far)); err != nil {
			return err
		}
		if _, err = q.EnqueueMany(ctx, tx, scope, "bad", []any{1, 2}, MaxAttempts(1)); err != nil {
			return err
		}
		if _, err = q.Enqueue(ctx, tx, scope, "note", make([]byte, MaxPayloadBytes)); !errors.Is(err, ErrPayloadTooLarge) {
			m.t.Errorf("a payload over the limit: %v", err)
		}
		if _, err = q.Enqueue(ctx, tx, scope, "", "x"); !errors.Is(err, ErrInvalid) {
			m.t.Errorf("a job with no kind: %v", err)
		}
		return nil
	})
	return first, later
}

func (m *module) stats() Stats {
	m.t.Helper()
	var s Stats
	m.in(func(ctx context.Context, tx tenancy.Tx) (err error) {
		s, err = m.queue.Stats(ctx, tx, m.scope)
		return err
	})
	return s
}

// A module does all of its work with background jobs through this part: it registers its handlers, enqueues, cancels and retries
// for its own Organization, subscribes to its schedule and takes the lease its handler is given.
func TestAModuleRegistersEnqueuesCancelsAndRetriesThroughThisPartAndTheQueueRunsIt(t *testing.T) {
	m := newModule(t)
	first, later := m.enqueue()
	var cancelled, again bool
	m.in(func(ctx context.Context, tx tenancy.Tx) (err error) {
		if cancelled, err = m.queue.Cancel(ctx, tx, m.scope, later); err != nil {
			return err
		}
		again, err = m.queue.Cancel(ctx, tx, m.scope, later)
		return err
	})
	if !cancelled || again {
		t.Errorf("cancelling a waiting job: %v, and again: %v", cancelled, again)
	}
	m.run(first)
	stuck := m.stuck()
	retried, missing := m.retry(stuck[0].ID, first)
	if s := m.stats(); !retried || missing || s.Failed != 1 || s.Pending != 1 || s.Scheduled != 1 {
		t.Errorf("after the retry: retried %v, retried a job that was not stuck %v, %+v", retried, missing, s)
	}
}

// run starts the queue, waits for the first job's handler and the two jobs that fail, and stops it;
func (m *module) run(first JobID) {
	m.t.Helper()
	runner, err := m.op.Start(m.t.Context())
	m.must(err)
	got := <-m.ran
	if got.Job != first || got.Attempt != 1 || got.Scope.Organization().ID() != m.scope.Organization().ID() {
		m.t.Errorf("the handler's lease: %+v, want job %s", got, first)
	}
	<-m.failed
	<-m.failed
	m.must(runner.Stop(m.t.Context()))
}

// stuck lists the two jobs that failed for good.
func (m *module) stuck() []Stuck {
	m.t.Helper()
	var stuck []Stuck
	m.in(func(ctx context.Context, tx tenancy.Tx) (err error) {
		stuck, err = m.queue.Stuck(ctx, tx, m.scope, uuid.Nil, 10)
		return err
	})
	if len(stuck) != 2 || stuck[0].State != "failed" {
		m.t.Fatalf("stuck: %+v", stuck)
	}
	return stuck
}

// retry puts a stuck job back, and tries it for a job that finished, which is not stuck.
func (m *module) retry(stuck, finished JobID) (retried, missing bool) {
	m.t.Helper()
	m.in(func(ctx context.Context, tx tenancy.Tx) (err error) {
		if retried, err = m.queue.Retry(ctx, tx, m.scope, stuck); err != nil {
			return err
		}
		missing, err = m.queue.Retry(ctx, tx, m.scope, finished)
		return err
	})
	return retried, missing
}

// An Organization subscribes to the schedule of a kind and leaves it.
func TestAnOrganizationSubscribesToItsScheduleAndLeavesIt(t *testing.T) {
	m := newModule(t)
	m.in(func(ctx context.Context, tx tenancy.Tx) error { return m.queue.Subscribe(ctx, tx, m.scope, "tick") })
	if s := m.stats(); s.Scheduled != 1 {
		t.Errorf("subscribed: %+v", s)
	}
	m.in(func(ctx context.Context, tx tenancy.Tx) error { return m.queue.Unsubscribe(ctx, tx, m.scope, "tick") })
	if s := m.stats(); s.Scheduled != 0 {
		t.Errorf("unsubscribed: %+v", s)
	}
}

// The options of a job are the part's own and mean what the queue's do.
func TestTheOptionsAndLimitsAreThoseOfTheQueue(t *testing.T) {
	if MaxTxTimeout != operate.MaxTxTimeout || MaxLongTimeout != operate.MaxLongTimeout || MaxPayloadBytes != operate.MaxPayloadBytes || MinPeriod != operate.MinPeriod || MaxHandBacks != operate.MaxHandBacks {
		t.Error("a limit differs from the queue's")
	}
	if DefaultTxTimeout != operate.DefaultTxTimeout || DefaultLongTimeout != operate.DefaultLongTimeout || RecordTimeout != operate.RecordTimeout {
		t.Error("a default differs from the queue's")
	}
	for name, err := range map[string]error{
		"wrong organization": ErrWrongOrganization, "payload too large": ErrPayloadTooLarge, "lease lost": ErrLeaseLost, "not periodic": ErrNotPeriodic, "stop the schedule": ErrStopSchedule,
	} {
		if err == nil || errors.Is(err, ErrInvalid) {
			t.Errorf("%s is not an error of its own: %v", name, err)
		}
	}
}
