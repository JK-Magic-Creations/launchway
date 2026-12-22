package jobs

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/operate"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// What a handler is given, and what it returns.
type (
	// Lease is what a handler holds while it runs; see operate.Lease.
	Lease = operate.Lease
	// JobID names a job.
	JobID = operate.JobID
	// Handler is a kind's work inside a transaction bound to the job's Organization.
	Handler = operate.Handler
	// LongHandler is a kind's work that outlasts any transaction; it returns the short write of its result.
	LongHandler = operate.LongHandler
	// Record is the short write that a long handler's result is kept by.
	Record = operate.Record
	// KindOptions are the settings of a kind of job.
	KindOptions = operate.KindOptions
	// Option changes how one job is enqueued.
	Option = operate.Option
	// Stats are the numbers of one Organization's jobs.
	Stats = operate.Stats
	// Stuck is a failed or parked job of one Organization.
	Stuck = operate.Stuck
	// Err is an error of the jobs part; match it with errors.Is.
	Err = operate.Err
)

// The limits a module's settings are held to.
const (
	// MaxPayloadBytes is the largest payload of a job.
	MaxPayloadBytes = operate.MaxPayloadBytes
	// DefaultTxTimeout is how long a handler that works inside a transaction may run when its kind says nothing.
	DefaultTxTimeout = operate.DefaultTxTimeout
	// MaxTxTimeout is the longest a handler may hold its transaction.
	MaxTxTimeout = operate.MaxTxTimeout
	// DefaultLongTimeout is how long a long handler may run when its kind says nothing.
	DefaultLongTimeout = operate.DefaultLongTimeout
	// MaxLongTimeout is the longest a long handler may run.
	MaxLongTimeout = operate.MaxLongTimeout
	// RecordTimeout is how long the short write of a long handler's result may take.
	RecordTimeout = operate.RecordTimeout
	// MinPeriod is the shortest period of a schedule.
	MinPeriod = operate.MinPeriod
	// MaxHandBacks is how many servers may hand a job back for not knowing its kind before it is parked.
	MaxHandBacks = operate.MaxHandBacks
)

// The errors a module can meet.
const (
	// ErrWrongOrganization means a scope was given in a transaction bound to another Organization.
	ErrWrongOrganization = operate.ErrWrongOrganization
	// ErrInvalid means an argument the part refuses.
	ErrInvalid = operate.ErrInvalid
	// ErrPayloadTooLarge means a payload over MaxPayloadBytes.
	ErrPayloadTooLarge = operate.ErrPayloadTooLarge
	// ErrLeaseLost means the lease is no longer the caller's; what it wrote in the same transaction is rolled back.
	ErrLeaseLost = operate.ErrLeaseLost
	// ErrUnknownKind means a kind that is not registered.
	ErrUnknownKind = operate.ErrUnknownKind
	// ErrSealed means the registry is in use and takes no more registrations.
	ErrSealed = operate.ErrSealed
	// ErrDuplicateName means the name is already registered.
	ErrDuplicateName = operate.ErrDuplicateName
	// ErrNotPeriodic means the kind has no schedule of its own for each Organization.
	ErrNotPeriodic = operate.ErrNotPeriodic
	// ErrStopSchedule is what a handler returns to end the schedule of its Organization.
	ErrStopSchedule = operate.ErrStopSchedule
)

// RunAt makes a job run at a time.
func RunAt(t time.Time) Option { return operate.RunAt(t) }

// Delay makes a job wait this long.
func Delay(d time.Duration) Option { return operate.Delay(d) }

// RetryDelay is how long a module waits before it tries something again that it keeps the time of itself, or queues with Delay:
// doubled up to limit, with jitter (see operate.RetryDelay).
func RetryDelay(attempt int, base, limit time.Duration) time.Duration {
	return operate.RetryDelay(attempt, base, limit)
}

// DedupKey allows one waiting job of the kind with this key in the Organization.
func DedupKey(key string) Option { return operate.DedupKey(key) }

// Priority makes a job go before others of lower priority.
func Priority(n int) Option { return operate.Priority(n) }

// MaxAttempts sets how many times a job is tried.
func MaxAttempts(n int) Option { return operate.MaxAttempts(n) }

// Timeout sets how long one run of the job may last.
func Timeout(d time.Duration) Option { return operate.Timeout(d) }

// PayloadVersion sets the version of the payload's shape.
func PayloadVersion(n int) Option { return operate.PayloadVersion(n) }

// Fenced is Lease.Fenced.
func Fenced(ctx context.Context, tx tenancy.Tx, lease Lease) error {
	return operate.Fenced(ctx, tx, lease)
}

// Registry is the part of the registry of kinds a module may use: it says what the module's handlers are.
type Registry struct{ r *operate.Registry }

// RegistryOf is the registry the operator made, seen through what a module may use.
func RegistryOf(r *operate.Registry) *Registry { return &Registry{r: r} }

// Register adds a kind of job owned by module, whose handler works inside a transaction with the module's unit of work. The kind
// starts with the module's name and a dot.
func (r *Registry) Register(module, kind string, h Handler, opts KindOptions) error {
	return r.r.Register(module, kind, h, opts)
}

// RegisterLong adds a kind of job of the long form owned by module: slow work outside any transaction, then a short unit of work.
func (r *Registry) RegisterLong(module, kind string, h LongHandler, opts KindOptions) error {
	return r.r.RegisterLong(module, kind, h, opts)
}

// EveryOrganization makes a kind a schedule of its own for each Organization that subscribes (Queue.Subscribe).
func (r *Registry) EveryOrganization(kind string, period time.Duration) error {
	return r.r.EveryOrganization(kind, period)
}

// EveryOrganizationAt is EveryOrganization once a day at a time of day (HH:MM) on the clock of a time zone.
func (r *Registry) EveryOrganizationAt(kind, at, zone string) error {
	return r.r.EveryOrganizationAt(kind, at, zone)
}

// Queue is the part of the queue a module may use: it works for the Organization of the transaction it is given.
type Queue struct{ q *operate.Queue }

// QueueOf is the queue the operator made, seen through what a module may use.
func QueueOf(q *operate.Queue) *Queue { return &Queue{q: q} }

// Enqueue adds a job of a kind in the caller's transaction, for the Organization the transaction is bound to.
func (q *Queue) Enqueue(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, kind string, payload any, opts ...Option) (JobID, error) {
	return q.q.Enqueue(ctx, tx, scope, kind, payload, opts...)
}

// EnqueueMany adds a job of a kind for each payload, in the caller's transaction.
func (q *Queue) EnqueueMany(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, kind string, payloads []any, opts ...Option) ([]JobID, error) {
	return q.q.EnqueueMany(ctx, tx, scope, kind, payloads, opts...)
}

// Cancel removes a job that has not started and says whether it did.
func (q *Queue) Cancel(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, id JobID) (bool, error) {
	return q.q.Cancel(ctx, tx, scope, id)
}

// Retry puts a failed or parked job back and says whether it did.
func (q *Queue) Retry(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, id JobID) (bool, error) {
	return q.q.Retry(ctx, tx, scope, id)
}

// Stats are the numbers of the Organization's own jobs.
func (q *Queue) Stats(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) (Stats, error) {
	return q.q.Stats(ctx, tx, scope)
}

// Stuck lists the Organization's failed and parked jobs after an id.
func (q *Queue) Stuck(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, after JobID, n int) ([]Stuck, error) {
	return q.q.Stuck(ctx, tx, scope, after, n)
}

// Subscribe starts the Organization's schedule of a kind registered with EveryOrganization.
func (q *Queue) Subscribe(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, kind string) error {
	return q.q.Subscribe(ctx, tx, scope, kind)
}

// Unsubscribe ends the Organization's schedule of a kind.
func (q *Queue) Unsubscribe(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, kind string) error {
	return q.q.Unsubscribe(ctx, tx, scope, kind)
}

// Units is the queue as a module uses it: it enqueues a job of the module's own in the transaction of the module's unit of work,
// and does nothing else. A module is handed Units, never the Queue, whose other forms take a transaction and a Scope and are the
// kernel's: every exported method of a type a module can reach is on its surface (rule module-surface, and the test that walks
// what a module reaches).
type Units struct {
	q    *Queue
	late *Late
}

// Units is the queue as a module uses it.
func (q *Queue) Units() *Units { return &Units{q: q} }

// ErrNoQueue means a module enqueued before the server made its job queue (a module's Start runs before it): enqueue from a
// handler or a unit of work, never from Start.
var ErrNoQueue = errors.New("jobs: the job queue is not running yet")

// Late is the queue of a server that gives the modules their Units before the queue exists: the queue needs the registry the
// modules fill when they start, so it is made after them. The server makes a Late, gives the modules its Units, and Sets the queue
// once it is made.
type Late struct{ q atomic.Pointer[Queue] }

// Units is the queue as a module uses it, which enqueues once Set has been called.
func (l *Late) Units() *Units { return &Units{late: l} }

// ErrQueueSet means a Late was given a queue twice, or none: it has one queue for the life of the server.
var ErrQueueSet = errors.New("jobs: the queue is nil or was already set")

// Set gives the Late its queue, once.
func (l *Late) Set(q *Queue) error {
	if q == nil || !l.q.CompareAndSwap(nil, q) {
		return ErrQueueSet
	}
	return nil
}

func (j *Units) queue() (*Queue, error) {
	q := j.q
	if q == nil && j.late != nil {
		q = j.late.q.Load()
	}
	if q == nil {
		return nil, ErrNoQueue
	}
	return q, nil
}

// EnqueueFor adds a job of kind to the queue of the unit's Organization, in the unit's transaction: it is claimed only when the
// unit's work commits. A unit enqueues only kinds that start with its own module's name (ErrInvalid otherwise). That is all this
// form checks: a module is given module.Jobs (Kit.Jobs), which also holds it to the kinds its manifest declares.
func (j *Units) EnqueueFor(ctx context.Context, u *work.Unit, kind string, payload any, opts ...Option) (JobID, error) {
	if !strings.HasPrefix(kind, u.Module()+".") {
		return JobID{}, fmt.Errorf("%w: kind %q is not of module %q", ErrInvalid, kind, u.Module())
	}
	q, err := j.queue()
	if err != nil {
		return JobID{}, err
	}
	ctx, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return JobID{}, err
	}
	return q.q.Enqueue(ctx, k.Tx, k.Scope, kind, payload, opts...)
}
