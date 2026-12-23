package operate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/internal/claimdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/internal/jobsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// The defaults of a job and of a server.
const (
	DefaultMaxAttempts = 5
	DefaultLease       = 30 * time.Second
	DefaultPoll        = time.Second
	DefaultConcurrency = 4
	// DefaultKeyWait is the longest a claim waits on the key service for one Organization in one visit: the key service's own
	// default timeout for one call.
	DefaultKeyWait = 10 * time.Second
	// DefaultHang is how long a singleton may go without showing progress.
	DefaultHang = 5 * time.Minute
	// DefaultViewEvery is how often a server tells the Observer how many jobs the cell has in each state.
	DefaultViewEvery = 10 * time.Second
	// DefaultPeerEvery is how often a server says it is alive.
	DefaultPeerEvery = 5 * time.Second
	// DefaultFoldEvery is how long a fold waits when nothing is left to fold.
	DefaultFoldEvery = time.Second
	// DefaultPool and DefaultTxLimit are the data layer's defaults for the size of the pool and its limit on an idle transaction.
	DefaultPool    = 10
	DefaultTxLimit = 30 * time.Second
	// bulkChunk is how many jobs EnqueueMany sends in one statement.
	bulkChunk = 1000
)

// Retry is the back-off between the attempts of a job: the first retry waits Base, each later one twice as long, never more
// than Limit, with the random spread kernel/wait gives so jobs that failed together do not come back together.
type Retry struct {
	Base  time.Duration
	Limit time.Duration
}

// Config is what a Queue is made from.
type Config struct {
	// Cell is the cell whose database the queue works in. Required.
	Cell *admin.Cell
	// Registry says what the server can run. Required, and sealed by NewQueue.
	Registry *Registry
	// Recorder writes the entries the units of work of jobs record, and Units is the end check of their transactions: one that
	// wrote a row behind the wall and recorded nothing does not commit. Both are required.
	Recorder entry.Recorder
	Units    *work.Checker
	// Crypt seals the arguments of a job and the text of its errors under the Organization's key, which the Organization must have
	// (crypt.Service.Provision). Required.
	Crypt *crypt.Service
	// Clock is the machine's clock, for measuring how long a handler ran and how long an idle server waits. Required; the real
	// clock is chosen where the program is wired.
	Clock clock.Clock
	// StateClock, when set, is the time written into the tables and compared with them (run times, leases, schedules). It is
	// for tests, which hold time still or move it by hand. Left nil, every decision about time is made by the database's own
	// clock, so servers whose clocks disagree still agree on who holds a lease.
	StateClock clock.Clock
	// Observer is told what happens; nil is silent.
	Observer Observer
	// Server is the name of this server in leases and in the record of a schedule. Empty makes a unique one.
	Server string
	// Has says, for each thing a kind of the registry needs (KindOptions.Needs), whether this server has it now: it is asked again and again,
	// so a server that gets it later (a disk that is checked first) begins to claim such jobs then. NewQueue refuses a need Has does not
	// name. Nil is a server that has everything, for a program that runs one server and for tests.
	Has map[string]func() bool
	// Concurrency is how many jobs this server runs at once.
	Concurrency int
	// Lease is how long a claim lasts before the job may be taken from a server that went quiet; a running handler renews it
	// every third of it.
	Lease time.Duration
	// Poll is how long an idle worker waits before it looks for work again.
	Poll time.Duration
	// Tick is how often the server looks at its schedules and singletons.
	Tick time.Duration
	// Retry is the back-off of a failed job.
	Retry Retry
	// Hold is how long an Organization that is suspended is left alone before the next look, and the first wait of a job held back
	// for a fault of the key service; that wait doubles with each hold, up to MaxHoldFactor times Hold.
	Hold time.Duration
	// KeyWait is the longest a claim's transaction waits on the key service for one Organization in one visit: the payloads it has
	// not opened by then are held back. Zero is DefaultKeyWait.
	KeyWait time.Duration
	// MaxLeaked is how many runs of one kind's handler may ignore their cancellation and still be going before the kind is parked
	// with a message for the operator; zero is DefaultMaxLeaked.
	MaxLeaked int
	// Hang is the longest a run of a singleton may go without calling Lease.Progress before it is taken to be hung. Zero is
	// DefaultHang.
	Hang time.Duration
	// Pool is the size of the cell's write pool, which the server holds its own use of to a share of: the handlers and the
	// heartbeat may hold at most half of it, so the requests of the program are never starved by the jobs. Zero is the pool's
	// default size. NewQueue refuses a Concurrency that does not fit.
	Pool int
	// TxLimit is the pool's limit on a transaction left idle; a kind of job that works inside a transaction is held to a run
	// shorter than it. Zero is the pool's default.
	TxLimit time.Duration
	// FullRecheck is the longest an Organization at its limit waits when no job ends to wake it.
	FullRecheck time.Duration
	// ViewEvery is how often each server reads the cell's counts and tells the Observer; zero is DefaultViewEvery.
	ViewEvery time.Duration
	// PeerEvery is how often a server says it is alive and learns which servers are, to share the round with them; zero is
	// DefaultPeerEvery. A server not heard of for three times it is taken to be gone.
	PeerEvery time.Duration
	// FoldEvery is how long a fold of the counts waits after it has folded every change there was; it goes on at once when the
	// changes were more than it could fold in a pass (a backlog), so a large backlog is folded as fast as the server can. Zero is
	// DefaultFoldEvery.
	FoldEvery time.Duration
}

func (c Config) withDefaults() Config {
	c.Concurrency = orInt(c.Concurrency, DefaultConcurrency)
	c.Lease = orDuration(c.Lease, DefaultLease)
	c.Poll = orDuration(c.Poll, DefaultPoll)
	c.Tick = orDuration(c.Tick, time.Second)
	c.Retry.Base = orDuration(c.Retry.Base, 2*time.Second)
	c.Retry.Limit = orDuration(c.Retry.Limit, 10*time.Minute)
	c.Hold = orDuration(c.Hold, 30*time.Second)
	c.KeyWait = orDuration(c.KeyWait, DefaultKeyWait)
	c.MaxLeaked = orInt(c.MaxLeaked, DefaultMaxLeaked)
	c.Hang = orDuration(c.Hang, DefaultHang)
	c.Pool = orInt(c.Pool, DefaultPool)
	c.TxLimit = orDuration(c.TxLimit, DefaultTxLimit)
	c.FullRecheck = orDuration(c.FullRecheck, 5*time.Second)
	c.ViewEvery = orDuration(c.ViewEvery, DefaultViewEvery)
	c.PeerEvery = orDuration(c.PeerEvery, DefaultPeerEvery)
	c.FoldEvery = orDuration(c.FoldEvery, DefaultFoldEvery)
	if c.Observer == nil {
		c.Observer = silent{}
	}
	return c
}

func orInt(v, def int) int {
	if v > 0 {
		return v
	}
	return def
}

func orDuration(v, def time.Duration) time.Duration {
	if v > 0 {
		return v
	}
	return def
}

// Queue is the jobs part of one cell: what producers enqueue into and what a server runs.
type Queue struct {
	cfg Config
	// crypt seals what jobs carry, in the columns payloadCol and errorCol.
	crypt      *crypt.Service
	payloadCol crypt.Column
	errorCol   crypt.Column
	reg        *Registry
	cell       *admin.Cell
	obs        Observer
	name       string
	// cursor is the Organization this server stopped at in the round; the next read starts after it. Guarded by cursorMu.
	cursor   uuid.UUID
	cursorMu sync.Mutex
	// wakeAfter is the Organization the last read of the wakes of each bucket stopped at, and share this server's part of the round. Guarded by cursorMu.
	wakeAfter bucketCursors
	// stealCursor is where the batches of the whole round stopped, and batches how many batches have been read; guarded by cursorMu.
	stealCursor uuid.UUID
	batches     int
	// staleAfter is the Organization the last walk of the old wakes stopped at, and sweeps how many sweeps there have been; guarded by cursorMu.
	staleAfter uuid.UUID
	sweeps     int
	share      share
	// needShare is this server's part of the Organizations with jobs that need what it has, needCursor where it stopped among them and
	// needWakeAfter where its last read of their wakes stopped; guarded by cursorMu.
	needShare     share
	needCursor    uuid.UUID
	needWakeAfter uuid.UUID
	// silent says a server that is alive does not say what it has: one of an older build.
	silent atomic.Bool
	// elsewhere is what live servers other than this one have, of what the kinds and schedules need; guarded by cursorMu.
	elsewhere []int32
	// unserved is since when this server has seen ready jobs need what no server that is alive has. Used by the watch task alone.
	unserved map[int32]time.Time
	// foldAfter is the Organization the last fold of counts stopped at, in each bucket. Guarded by foldMu.
	foldAfter bucketCursors
	foldMu    sync.Mutex
	// scopes remembers the Scope of the Organizations the server has served: the door reads the Organization's state again for every
	// transaction, so the state in a remembered scope is never relied on. Guarded by scopeMu.
	scopes  map[uuid.UUID]tenancy.Scope
	scopeMu sync.Mutex
	// applying holds the Organizations whose wakes a worker of this server is applying, and folding those whose counts a fold of this
	// server is adding up: a second worker does not, since the database would show it nothing (or, for a fold, a conflict).
	applying orgSet
	// behind says the last pass of a fold spent its budget without emptying the backlog.
	behind  atomic.Bool
	folding orgSet
	// owed are the jobs claimed for an Organization that was suspended before their handler began, to be handed back when it is
	// served again. Guarded by owedMu.
	owed   []*claimed
	owedMu sync.Mutex
	// leaked counts the runs of each kind that ignored their cancellation.
	leaked leaks
	// beat holds one place: the heartbeats take turns.
	beat chan struct{}
	// started is guarded by nothing: Start is called once, from the wiring.
	started bool
}

// NewQueue makes a queue and seals its registry.
func NewQueue(cfg Config) (*Queue, error) {
	switch {
	case cfg.Cell == nil:
		return nil, ErrNoCell
	case cfg.Registry == nil:
		return nil, ErrNoRegistry
	case cfg.Clock == nil:
		return nil, ErrNoClock
	case cfg.Crypt == nil:
		return nil, ErrNoCrypt
	case cfg.Recorder == nil || cfg.Units == nil:
		return nil, ErrNoUnits
	}
	cfg = cfg.withDefaults()
	if err := cfg.fits(); err != nil {
		return nil, err
	}
	if err := cfg.saysWhatItHas(); err != nil {
		return nil, err
	}
	cfg.Registry.sealed = true
	name := cfg.Server
	if name == "" {
		id, err := uuid.NewV7()
		if err != nil {
			return nil, err
		}
		name = id.String()
	}
	start, err := uuid.NewRandom()
	if err != nil {
		return nil, err
	}
	// The batches of the whole round start somewhere else than the server's own, and somewhere different on each server, so that
	// servers do not walk the same Organizations together.
	steal, err := uuid.NewRandom()
	if err != nil {
		return nil, err
	}
	payloadCol, err := crypt.SealedColumn("kernel.jobs", "payload_sealed")
	if err != nil {
		return nil, err
	}
	errorCol, err := crypt.SealedColumn("kernel.jobs", "last_error_sealed")
	if err != nil {
		return nil, err
	}
	q := &Queue{crypt: cfg.Crypt, payloadCol: payloadCol, errorCol: errorCol, cfg: cfg, reg: cfg.Registry, cell: cfg.Cell, obs: cfg.Observer, name: name, beat: make(chan struct{}, 1), cursor: start, stealCursor: steal, scopes: map[uuid.UUID]tenancy.Scope{}, applying: orgSet{m: map[uuid.UUID]bool{}}, folding: orgSet{m: map[uuid.UUID]bool{}}, unserved: map[int32]time.Time{}}
	q.silent.Store(true) // until the servers that are alive are read, one may be of an older build
	return q, nil
}

// fits refuses a configuration whose use of the pool could starve the program's own requests, or a kind that works in a transaction
// for as long as the pool lets one sit idle.
func (c Config) fits() error {
	if c.Concurrency+1 > c.Pool/2 {
		return fmt.Errorf("%w: %d workers and a heartbeat would hold more than half of a pool of %d connections: raise Pool or lower Concurrency", ErrInvalid, c.Concurrency, c.Pool)
	}
	for kind, k := range c.Registry.kinds {
		if !k.isLong() && k.opts.Timeout >= c.TxLimit {
			return fmt.Errorf("%w: kind %q may run %s inside a transaction, which is not shorter than the %s the pool lets one sit idle: lower its Timeout, or use RegisterLong", ErrInvalid, kind, k.opts.Timeout, c.TxLimit)
		}
	}
	return nil
}

// timeoutOf is the time a run of a job of the kind may take: the one asked for, held to what the kind allows; when none was
// asked for, the kind's own (a kind this server does not know gets the in-transaction default).
func (q *Queue) timeoutOf(kind string, asked time.Duration) time.Duration {
	k, known := q.reg.kinds[kind]
	most, def := MaxTxTimeout, DefaultTxTimeout
	if known {
		def = k.opts.Timeout
		if k.isLong() {
			most = MaxLongTimeout
		}
	}
	if asked == 0 {
		return def
	}
	return min(asked, most)
}

// now is the time to write into a statement: nil lets the database use its own clock.
func (q *Queue) now() *time.Time {
	if q.cfg.StateClock == nil {
		return nil
	}
	t := q.cfg.StateClock.Now()
	return &t
}

// databaseNow is the time the tables are judged by, for the places that must compute with it in Go.
func (q *Queue) databaseNow(ctx context.Context, jq *jobsdb.Queries) (time.Time, error) {
	if t := q.now(); t != nil {
		return *t, nil
	}
	return jq.DatabaseNow(ctx)
}

// Option changes how a job is enqueued.
type Option func(*options)

type options struct {
	delay       time.Duration
	runAt       *time.Time
	dedup       *string
	priority    int32
	maxAttempts int32
	timeout     time.Duration
	version     int32
}

// RunAt makes the job wait for the time. The time is the database's: a clock that is ahead or behind it moves the job.
func RunAt(t time.Time) Option { return func(o *options) { o.runAt = &t } }

// Delay makes the job wait for the duration, counted on the database's clock.
func Delay(d time.Duration) Option { return func(o *options) { o.delay = d } }

// RetryDelay is how long to wait before try number attempt (the first retry is 1): base, doubled for each earlier one and never
// above limit (kernel/wait.Backoff), spread over the upper half of that (kernel/wait.Jitter).
func RetryDelay(attempt int, base, limit time.Duration) time.Duration {
	return wait.Jitter(wait.Backoff(attempt, base, limit))
}

// DedupKey makes the job unique for its Organization and kind while it is waiting: another Enqueue with the same key finds
// this job and returns its id instead of making a second one. The job found does not start before the transaction that
// found it has ended, so that transaction's change is not missed; it waits as long as that transaction is open, and a
// Cancel of it waits too. A job that has started no longer holds the key.
func DedupKey(key string) Option { return func(o *options) { o.dedup = &key } }

// Priority puts the job before others of its Organization with a lower number (the default is zero; negative is lower).
// It orders the jobs of one Organization only: no Organization's priorities can push another's behind.
func Priority(n int) Option { return func(o *options) { o.priority = clamp32(n) } }

// MaxAttempts is how many times the job is tried before it is failed (the default is DefaultMaxAttempts).
func MaxAttempts(n int) Option { return func(o *options) { o.maxAttempts = clamp32(n) } }

// Timeout is how long one run of the job may take: no more than its kind allows, which is also the default.
func Timeout(d time.Duration) Option { return func(o *options) { o.timeout = d } }

// PayloadVersion records which version of the payload this is (the default is 1); a handler says which versions it understands.
func PayloadVersion(n int) Option { return func(o *options) { o.version = clamp32(n) } }

func buildOptions(opts []Option) (options, error) {
	o := options{maxAttempts: DefaultMaxAttempts, version: 1}
	for _, f := range opts {
		f(&o)
	}
	switch {
	case o.maxAttempts < 1, o.timeout < 0, o.version < 1, o.delay < 0:
		return o, fmt.Errorf("%w: attempts, timeout and version must be positive and the delay not negative", ErrInvalid)
	case o.dedup != nil && (*o.dedup == "" || len(*o.dedup) > 200):
		return o, fmt.Errorf("%w: a deduplication key is 1 to 200 bytes", ErrInvalid)
	}
	return o, nil
}

// encode makes the JSON of a payload and holds it to the limit.
func encode(payload any) ([]byte, error) {
	var body []byte
	switch p := payload.(type) {
	case nil:
		body = []byte("{}")
	case json.RawMessage:
		body = p
	default:
		var err error
		if body, err = json.Marshal(p); err != nil {
			return nil, fmt.Errorf("%w: the payload is not JSON: %w", ErrInvalid, err)
		}
	}
	if len(body) > MaxPayloadBytes {
		return nil, fmt.Errorf("%w: %d bytes, at most %d", ErrPayloadTooLarge, len(body), MaxPayloadBytes)
	}
	if !json.Valid(body) {
		return nil, fmt.Errorf("%w: the payload is not JSON", ErrInvalid)
	}
	return body, nil
}

// Enqueue adds a job to the Organization of scope in the caller's own transaction tx (the one tenancy.InOrg gave it): the job
// exists if and only if that transaction commits. payload is marshalled as JSON (json.RawMessage is used as it is; nil is {}).
//
// With DedupKey, a job of the same kind and key that is still waiting is returned instead of a second one, and nothing is
// written. That job is held until tx ends: no server starts it before, so its run sees what tx committed. The kind need not be
// registered on the server that enqueues it: any server of the cell may run it, and a server that does not know the kind parks the
// job, with the reason, instead of dropping it.
func (q *Queue) Enqueue(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, kind string, payload any, opts ...Option) (JobID, error) {
	if err := holds(scope); err != nil {
		return uuid.Nil, err
	}
	if err := checkName("kind", kind); err != nil {
		return uuid.Nil, err
	}
	o, err := buildOptions(opts)
	if err != nil {
		return uuid.Nil, err
	}
	if err = q.holdTimeout(kind, &o); err != nil {
		return uuid.Nil, err
	}
	body, err := encode(payload)
	if err != nil {
		return uuid.Nil, err
	}
	org := scope.Organization().ID()
	jq := jobsdb.New(tx)
	// A job that is claimed or removed between the failed insert and the read of its key leaves the key free: the second try inserts.
	for range 2 {
		id, err := uuid.NewV7()
		if err != nil {
			return uuid.Nil, err
		}
		sealed, err := q.sealPayload(ctx, tx, scope, id, body)
		if err != nil {
			return uuid.Nil, err
		}
		row, err := jq.InsertJob(ctx, jobsdb.InsertJobParams{
			OrgID: org, ID: id, Topic: kind, PayloadVersion: o.version, PayloadSealed: sealed, Priority: o.priority, DedupKey: o.dedup, Needs: q.needOf(kind),
			MaxAttempts: o.maxAttempts, TimeoutMs: o.timeout.Milliseconds(), RunAt: o.runAt, Now: q.now(), DelayMs: o.delay.Milliseconds(),
		})
		if err == nil {
			return row.ID, q.touch(ctx, jq, org, kind, o)
		}
		if !tenancy.IsNoRows(err) || o.dedup == nil {
			return uuid.Nil, wrongOrganization(err)
		}
		existing, err := jq.FindPending(ctx, jobsdb.FindPendingParams{OrgID: org, Topic: kind, DedupKey: o.dedup})
		if err == nil {
			return existing, nil
		}
		if !tenancy.IsNoRows(err) {
			return uuid.Nil, err
		}
	}
	return uuid.Nil, tenancy.ErrConflict
}

// EnqueueMany adds many jobs of one kind with the same options, one statement for each thousand, and returns their ids in order.
// It takes no DedupKey (the jobs would all have it).
func (q *Queue) EnqueueMany(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, kind string, payloads []any, opts ...Option) ([]JobID, error) {
	if err := holds(scope); err != nil {
		return nil, err
	}
	if err := checkName("kind", kind); err != nil {
		return nil, err
	}
	o, err := buildOptions(opts)
	if err != nil {
		return nil, err
	}
	if err = q.holdTimeout(kind, &o); err != nil {
		return nil, err
	}
	if o.dedup != nil {
		return nil, fmt.Errorf("%w: many jobs cannot share a deduplication key", ErrInvalid)
	}
	org := scope.Organization().ID()
	jq := jobsdb.New(tx)
	ids := make([]JobID, 0, len(payloads))
	for start := 0; start < len(payloads); start += bulkChunk {
		chunk := payloads[start:min(start+bulkChunk, len(payloads))]
		chunkIDs := make([]uuid.UUID, len(chunk))
		bodies := make([]crypt.Sealed, len(chunk))
		for i, p := range chunk {
			if chunkIDs[i], err = uuid.NewV7(); err != nil {
				return nil, err
			}
			body, eerr := encode(p)
			if eerr != nil {
				return nil, eerr
			}
			if bodies[i], err = q.sealPayload(ctx, tx, scope, chunkIDs[i], body); err != nil {
				return nil, err
			}
		}
		if _, err = jq.InsertJobs(ctx, jobsdb.InsertJobsParams{
			OrgID: org, Ids: chunkIDs, Topic: kind, PayloadVersion: o.version, PayloadsSealed: crypt.SealedBytes(bodies), Priority: o.priority, Needs: q.needOf(kind),
			MaxAttempts: o.maxAttempts, TimeoutMs: o.timeout.Milliseconds(), RunAt: o.runAt, Now: q.now(), DelayMs: o.delay.Milliseconds(),
		}); err != nil {
			return nil, wrongOrganization(err)
		}
		ids = append(ids, chunkIDs...)
	}
	if len(ids) > 0 {
		if err = q.touch(ctx, jq, org, kind, o); err != nil {
			return nil, err
		}
	}
	return ids, nil
}

// holds refuses a zero scope. A scope for another Organization than the transaction is bound to is refused by the database before
// anything of it is kept: the wall refuses its job, and the table of the round refuses its row (see wrongOrganization).
func holds(scope tenancy.Scope) error {
	if scope.IsZero() {
		return tenancy.ErrNoScope
	}
	return nil
}

// boundTo refuses a zero scope and a scope for another Organization than the one the transaction is bound to, for the calls that
// would otherwise find nothing of that other Organization and say so as if there were nothing.
func boundTo(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) error {
	err := tenancy.BoundTo(ctx, tx, scope)
	if errors.Is(err, tenancy.ErrWrongOrganization) {
		return ErrWrongOrganization
	}
	return err
}

// wrongOrganization names what the wall says when a statement names an Organization the transaction is not bound to.
func wrongOrganization(err error) error {
	if tenancy.IsWallViolation(err) {
		return fmt.Errorf("%w: %w", ErrWrongOrganization, err)
	}
	return err
}

// holdTimeout fills in the timeout of a job and refuses one longer than its kind allows, when this server knows the kind.
func (q *Queue) holdTimeout(kind string, o *options) error {
	if k, known := q.reg.kinds[kind]; known && o.timeout > 0 {
		most := MaxTxTimeout
		if k.isLong() {
			most = MaxLongTimeout
		}
		if o.timeout > most {
			return fmt.Errorf("%w: a run of kind %q may take %s at most", ErrInvalid, kind, most)
		}
	}
	o.timeout = q.timeoutOf(kind, o.timeout)
	return nil
}

// touch tells the round that the Organization has work, in the same transaction as the job: it adds a row (a wake) and takes no lock.
// A ready job that needs what not every server has wakes the servers that have it.
func (q *Queue) touch(ctx context.Context, jq *jobsdb.Queries, org uuid.UUID, kind string, o options) error {
	if o.delay == 0 && o.runAt == nil {
		return wrongOrganization(q.wakeFor(ctx, jq, org, q.needOf(kind)))
	}
	return wrongOrganization(q.wake(ctx, jq, org, false, false, o.runAt, o.delay))
}

// wakeFor adds a wake of the Organization for a ready job that needs what the number names (zero: any server can run it).
func (q *Queue) wakeFor(ctx context.Context, jq *jobsdb.Queries, org uuid.UUID, need int32) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	return jq.InsertWake(ctx, jobsdb.InsertWakeParams{ID: id, OrgID: org, Ready: true, Needs: need, Now: q.now()})
}

// wake adds a wake of the Organization: a ready job (ready), a job that ended in an Organization that was at its limit (clears), or a
// later time to look. It only adds a row, so no transaction that writes it waits for another or makes another wait.
func (q *Queue) wake(ctx context.Context, jq *jobsdb.Queries, org uuid.UUID, ready, clears bool, runAt *time.Time, delay time.Duration) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	return jq.InsertWake(ctx, jobsdb.InsertWakeParams{ID: id, OrgID: org, Ready: ready, Clears: clears, RunAt: runAt, Now: q.now(), DelayMs: delay.Milliseconds()})
}

// Cancel removes a job that has not started and says whether it did; a job that is running is left to finish.
func (*Queue) Cancel(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, id JobID) (bool, error) {
	if err := boundTo(ctx, tx, scope); err != nil {
		return false, err
	}
	n, err := jobsdb.New(tx).CancelJob(ctx, jobsdb.CancelJobParams{OrgID: scope.Organization().ID(), ID: id})
	return n == 1, err
}

// Retry puts a failed or parked job back in the queue with its attempts again, and says whether there was one.
func (q *Queue) Retry(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, id JobID) (bool, error) {
	if err := boundTo(ctx, tx, scope); err != nil {
		return false, err
	}
	jq := jobsdb.New(tx)
	org := scope.Organization().ID()
	n, err := jq.RetryJob(ctx, jobsdb.RetryJobParams{OrgID: org, ID: id, Now: q.now()})
	if err != nil || n == 0 {
		return false, err
	}
	return true, q.wake(ctx, jq, org, true, false, nil, 0)
}

// Stuck is a job that needs a person: it failed for good or is parked.
type Stuck struct {
	ID       JobID
	Kind     string
	State    string
	Attempts int
	// Reason is the last error of a failed job, the reason a job is parked, or why a job is held back, bounded in size.
	Reason string
	// HeldBy is why a job is held back for a fault that is not its own (one of the Held words), or empty; Holds is how many times it
	// was held and FirstHeldAt when it first was. A held job waits until the fault ends or a person acts: it is never parked for it.
	HeldBy      string
	Holds       int
	FirstHeldAt time.Time
	UpdatedAt   time.Time
}

// Stuck lists the failed and parked jobs of the Organization, and those held back, after the given id, in id order, at most n.
func (q *Queue) Stuck(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, after JobID, n int) ([]Stuck, error) {
	if err := boundTo(ctx, tx, scope); err != nil {
		return nil, err
	}
	rows, err := jobsdb.New(tx).ListStuck(ctx, jobsdb.ListStuckParams{OrgID: scope.Organization().ID(), AfterID: after, PageSize: clamp32(min(max(n, 1), 500))})
	if err != nil {
		return nil, err
	}
	out := make([]Stuck, 0, len(rows))
	for _, r := range rows {
		s := Stuck{ID: r.ID, Kind: r.Topic, State: r.State, Attempts: int(r.Attempts), UpdatedAt: r.UpdatedAt, Holds: int(r.Holds)}
		if r.HoldReason != nil {
			s.HeldBy = *r.HoldReason
		}
		if r.FirstHeldAt != nil {
			s.FirstHeldAt = *r.FirstHeldAt
		}
		switch {
		case r.State != "failed" && r.State != "parked":
			s.Reason = "held back: " + s.HeldBy
		case r.ParkReason != nil:
			s.Reason = *r.ParkReason
		case !r.LastErrorSealed.IsZero():
			text, oerr := q.crypt.Open(ctx, tx, scope, q.errorCol, r.ID, r.LastErrorSealed)
			if oerr != nil {
				class, _ := openFailure(oerr)
				if class == "" {
					return nil, fmt.Errorf("jobs: open the last error of a job: %w", oerr)
				}
				s.Reason = "the last error cannot be opened: " + class
				break
			}
			s.Reason = string(text)
		}
		out = append(out, s)
	}
	return out, nil
}

// Stats says how many jobs of one Organization are in each state, and how long its oldest ready job has waited. It counts, so
// it is for a person looking, not for a hot path.
type Stats struct {
	Scheduled, Pending, Running, Failed, Parked int64
	// Held is how many of the scheduled and pending jobs are held back for a fault of the key service.
	Held        int64
	OldestReady time.Duration
}

// Stats reads the Organization's numbers.
func (q *Queue) Stats(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) (Stats, error) {
	if err := boundTo(ctx, tx, scope); err != nil {
		return Stats{}, err
	}
	r, err := jobsdb.New(tx).OrganizationStats(ctx, jobsdb.OrganizationStatsParams{OrgID: scope.Organization().ID(), Now: q.now()})
	return Stats{Scheduled: r.Scheduled, Pending: r.Pending, Running: r.Running, Failed: r.Failed, Parked: r.Parked, Held: r.Held,
		OldestReady: time.Duration(r.OldestReadyMs) * time.Millisecond}, err
}

// Subscribe starts the per-Organization schedule of a kind (see Registry.EveryOrganization) for the Organization of scope: one
// job at the next whole period, then one after each. It is idempotent. An Organization that never subscribes costs nothing.
func (q *Queue) Subscribe(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, kind string) error {
	if err := holds(scope); err != nil {
		return err
	}
	e, ok := q.reg.kinds[kind]
	if !ok {
		return fmt.Errorf("%w: %q", ErrUnknownKind, kind)
	}
	if !e.recurring() {
		return fmt.Errorf("%w: %q", ErrNotPeriodic, kind)
	}
	now, err := q.databaseNow(ctx, jobsdb.New(tx))
	if err != nil {
		return err
	}
	_, err = q.Enqueue(ctx, tx, scope, kind, nil, RunAt(nextRun(e, scope.Organization().ID(), now)), DedupKey(scheduleKey), MaxAttempts(DefaultMaxAttempts))
	return err
}

// Unsubscribe removes the waiting job of the schedule. A run already under way makes the next one when it ends unless its
// handler returns ErrStopSchedule.
func (*Queue) Unsubscribe(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, kind string) error {
	if err := boundTo(ctx, tx, scope); err != nil {
		return err
	}
	key := scheduleKey
	_, err := jobsdb.New(tx).CancelScheduled(ctx, jobsdb.CancelScheduledParams{OrgID: scope.Organization().ID(), Topic: kind, DedupKey: &key})
	return err
}

// scheduleKey is the deduplication key of the job of a per-Organization schedule.
const scheduleKey = "every"

// nextWholePeriod is the first multiple of the period after t, counted from the epoch, so every server agrees.
func nextWholePeriod(t time.Time, period time.Duration) time.Time {
	p := period.Milliseconds()
	return time.UnixMilli((t.UnixMilli()/p + 1) * p).UTC()
}

// failure is a handler's error as the table keeps it: bounded text for the person who reads it, never branched on.
type failure struct{ text string }

func (f *failure) Error() string { return f.text }

// recorded is the error as the table keeps it: its text, cut at a character to the size the table accepts.
func recorded(err error) *failure {
	f := &failure{text: err.Error()}
	f.text = cutText(f.text, 2000)
	return f
}

// cutText cuts text to at most n bytes without splitting a character.
func cutText(text string, n int) string {
	if len(text) <= n {
		return text
	}
	cut := n
	for cut > 0 && !isRuneStart(text[cut]) {
		cut--
	}
	return text[:cut]
}

func isRuneStart(b byte) bool { return b&0xC0 != 0x80 }

var _ error = (*failure)(nil)

// orgSet is a set of Organizations that one piece of work at a time may hold.
type orgSet struct {
	mu sync.Mutex
	m  map[uuid.UUID]bool
}

// begin takes the Organization, and says false when it is already taken.
func (s *orgSet) begin(org uuid.UUID) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m[org] {
		return false
	}
	s.m[org] = true
	return true
}

// end gives the Organization back.
func (s *orgSet) end(org uuid.UUID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, org)
}

// clamp32 is n held to what an int32 can carry.
func clamp32(n int) int32 {
	if n > math.MaxInt32 {
		return math.MaxInt32
	}
	if n < math.MinInt32 {
		return math.MinInt32
	}
	return int32(n)
}

// View is the whole cell's jobs by state, for an operator: how many wait for their time (Scheduled), are ready (Pending), run, failed
// for good or are parked, in how many Organizations, and how long the oldest ready job has been ready.
type View struct {
	Scheduled, Pending, Running, Failed, Parked int64
	Organizations                               int64
	OldestReady                                 time.Duration
	// Unserved is what ready jobs need that no server that is alive has: they wait, with their attempts, until one has it.
	Unserved []Unserved
}

// OperatorView reads the counts every Organization keeps and sums them: a read of one small table with a row for each Organization
// that has jobs, whatever the number of jobs; the jobs are not read.
func (q *Queue) OperatorView(ctx context.Context) (View, error) {
	var v View
	err := admin.ReadGlobal(ctx, q.cell, func(ctx context.Context, tx tenancy.Tx) error {
		r, err := claimdb.New(tx).OperatorView(ctx, q.now())
		if err != nil {
			return err
		}
		v = View{Scheduled: r.Scheduled, Pending: r.Pending, Running: r.Running, Failed: r.Failed, Parked: r.Parked, Organizations: r.Organizations,
			OldestReady: max(time.Duration(r.OldestReadyMs)*time.Millisecond, 0)}
		return nil
	})
	return v, err
}
