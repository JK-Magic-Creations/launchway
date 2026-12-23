---
title: "Jobs API"
level: reference
status: exists
question: "Which identifiers do the job packages export, and with which options?"
---

# Jobs API

**Question.** Which identifiers do the job packages export, and with which options?

**Up:** [Job queue](../architecture/jobs/index.md)

Two packages export the job queue. `kernel/jobs` is what a module imports. `kernel/jobs/operate` is the operator's package, and the rule `jobs-operate` refuses its import outside `kernel/jobs` and itself. `kernel/jobs` re-exports the types, constants and options of `operate` and wraps the registry and the queue, so a module sees one surface. In the tables, `jobs.` is `kernel/jobs` and `operate.` is `kernel/jobs/operate`. How to use them is in [add a job kind](../development/add-a-job-kind.md).

## kernel/jobs

### Types

| Identifier | Definition | Meaning |
|---|---|---|
| `Lease` | `operate.Lease` | The claim handed to a handler: `Scope`, `Job`, `Name`, `Fence`, `Attempt`; methods `Fenced`, `Progress` |
| `JobID` | `operate.JobID` (`uuid.UUID`) | The id of a job, version 7 |
| `Handler` | `operate.Handler` | `func(ctx, *work.Unit, payload []byte) error`: a handler that runs in a unit of work |
| `LongHandler` | `operate.LongHandler` | `func(ctx, work.Ref, payload []byte) (Record, error)`: a handler that runs with no transaction |
| `Record` | `operate.Record` | `func(ctx, *work.Unit) error`: the short unit of work that ends a long job |
| `KindOptions` | `operate.KindOptions` | `Version`, `MinVersion`, `Timeout`, `Needs` of a kind |
| `Option` | `operate.Option` | An option of `Enqueue` |
| `Stats` | `operate.Stats` | Counts of the jobs of one Organization |
| `Stuck` | `operate.Stuck` | A failed or parked job |
| `Err` | `operate.Err` | The error type of the part; match with `errors.Is` |
| `Registry` | struct | A registry of kinds, made by `RegistryOf` |
| `Queue` | struct | The queue of one cell, made by `QueueOf` |

### Constants

| Identifier | Value | Meaning |
|---|---|---|
| `MaxPayloadBytes` | 64 KiB (`65536`) | The largest payload |
| `DefaultTxTimeout` | 15 s | Timeout of a kind that runs in a transaction, when `KindOptions.Timeout` is zero |
| `MaxTxTimeout` | 20 s | The largest timeout of a kind in a transaction |
| `DefaultLongTimeout` | 5 minutes | Timeout of a long kind, when `KindOptions.Timeout` is zero |
| `MaxLongTimeout` | 1 hour | The largest timeout of a long kind |
| `RecordTimeout` | 10 s | The longest `Record` transaction |
| `MinPeriod` | 1 s | The shortest period of a schedule |
| `MaxHandBacks` | 20 | Hand-backs of a job before it is parked |

### Errors

| Identifier | Meaning |
|---|---|
| `ErrWrongOrganization` | A scope is not the transaction's Organization |
| `ErrInvalid` | An argument is refused: an empty or long name, a payload that is not JSON, a period that is too short |
| `ErrPayloadTooLarge` | A payload is over `MaxPayloadBytes` |
| `ErrLeaseLost` | The lease of a job, schedule or singleton is no longer the caller's |
| `ErrUnknownKind` | The kind is not registered |
| `ErrSealed` | A registration came after the registry was handed to a queue |
| `ErrDuplicateName` | A name was registered twice |
| `ErrNotPeriodic` | `Subscribe` named a kind that has no schedule of its own for each Organization |
| `ErrStopSchedule` | Returned by a handler to end the schedule of its Organization |

### Functions

| Function | Meaning |
|---|---|
| `RunAt(t time.Time) Option` | Wait for the time (the database's clock) |
| `Delay(d time.Duration) Option` | Wait for the duration |
| `DedupKey(key string) Option` | One waiting job for the Organization, kind and key |
| `Priority(n int) Option` | Order within the Organization |
| `MaxAttempts(n int) Option` | Attempts before the job is `failed` |
| `Timeout(d time.Duration) Option` | Limit of one run, not negative, checked against the maximum of the kind when the enqueuing server knows the kind |
| `PayloadVersion(n int) Option` | Version of the payload |
| `Fenced(ctx, tx, lease) error` | `lease.Fenced`: the lease is still the caller's, or `ErrLeaseLost` |
| `RegistryOf(r *operate.Registry) *Registry` | Wraps the operator's registry |
| `QueueOf(q *operate.Queue) *Queue` | Wraps the operator's queue |

### Methods of `Registry`

| Method | Meaning |
|---|---|
| `Register(module, kind string, h Handler, opts KindOptions) error` | A handler that runs in a unit of work of the module (`work.Unit`) in the Organization's transaction; the kind starts with the module's name and a dot |
| `RegisterLong(module, kind string, h LongHandler, opts KindOptions) error` | A handler that runs with no transaction, given the job's `work.Ref`, and returns a `Record` that runs in a unit of work of the module |
| `EveryOrganization(kind string, period time.Duration) error` | A schedule of each subscribed Organization, by period |
| `EveryOrganizationAt(kind, at, zone string) error` | A daily schedule of each subscribed Organization at `HH:MM` in a time zone |

### Methods of `Queue`

Each takes the caller's transaction `tx` and the `scope` of its Organization, and returns `ErrWrongOrganization` when they differ. A module enqueues through `Units` instead, with its unit of work.

| Method | Returns | Meaning |
|---|---|---|
| `Enqueue(ctx, tx, scope, kind, payload, opts...)` | `JobID, error` | Adds a job in the caller's transaction |
| `EnqueueMany(ctx, tx, scope, kind, payloads, opts...)` | `[]JobID, error` | Adds jobs in chunks of 1,000; does not accept `DedupKey` |
| `Cancel(ctx, tx, scope, id)` | `bool, error` | Removes a `scheduled` or `pending` job |
| `Retry(ctx, tx, scope, id)` | `bool, error` | Sets a `failed` or `parked` job to `pending` with `attempts = 0` |
| `Stats(ctx, tx, scope)` | `Stats, error` | Counts of the Organization's jobs by state, of those held back for a fault of the key service (`Held`), and the age of its oldest ready job |
| `Stuck(ctx, tx, scope, after, n)` | `[]Stuck, error` | Failed and parked jobs, and those held back for a fault of the key service (with `HeldBy`, `Holds`, `FirstHeldAt`), after an id, in id order, at most `n` and at most 500 |
| `Subscribe(ctx, tx, scope, kind)` | `error` | Starts the Organization's schedule for the kind, with `DedupKey("every")` |
| `Unsubscribe(ctx, tx, scope, kind)` | `error` | Ends it |

### `Units`

`Queue.Units()` returns the queue's forms that take a unit of work, the only ones on a module's surface: a value with no other method, so a module handed it reaches nothing else of the queue.

| Method | Returns | Meaning |
|---|---|---|
| `EnqueueFor(ctx, u, kind, payload, opts...)` | `JobID, error` | Adds a job of the unit's own module in the unit's transaction; a kind of another module is `ErrInvalid` |

## kernel/jobs/operate

### Construction and running

| Identifier | Meaning |
|---|---|
| `NewRegistry() *Registry` | An empty registry |
| `NewQueue(cfg Config) (*Queue, error)` | Seals the registry and refuses a `Concurrency` that does not fit the pool or a kind in a transaction whose timeout is not below `TxLimit` |
| `Queue.Start(ctx) (*Running, error)` | Starts workers and tasks; `ErrStarted` on a second call |
| `Running.Stop(ctx) error` | Stops claims, waits until `ctx` ends, cancels the rest, then (at most 5 seconds more, on the context given to `Start`) waits for them to end, writes that canceled schedule runs ended, hands back the leases and removes the server's row |
| `SweepDeletions(reg, cell, period) error` | Registers the schedule `tenancy.sweep` (`SweepName`) that deletes the rows of Organizations being deleted |
| `ReviveParked(reg, period) error` | Registers the schedule `jobs.revive` (`ReviveName`) that puts back jobs parked because no server knew their kind, once this one does |
| `Registry.Every(name, period, run CellFunc) error` | A schedule of the cell |
| `Registry.Prefer(schedule, need string) error` | Leaves a schedule of the cell to a live server that has the need (`Config.Has`). While none is alive any server runs it |
| `Registry.Singleton(name, run CellFunc) error` | Work that one server runs at a time |
| `Queue.OperatorView(ctx) (View, error)` | The counts of the whole cell, exact, without reading `kernel.jobs` |
| `Queue.FoldCounts(ctx) (int, error)` | One batch of folds |
| `Queue.FoldUntil(ctx, budget) (folded int, drained bool, err error)` | Folds until none is left or the budget is spent |

### Config

| Field | Default | Meaning |
|---|---|---|
| `Cell` | required | The cell whose database the queue works in |
| `Registry` | required | What the server can run |
| `Has` | everything | For each need of the registry, whether this server has it now, asked at every claim. A need it leaves out is refused |
| `Crypt` | required (`ErrNoCrypt`) | The key service that seals the payload and the error text of a job |
| `Clock` | required | Measures how long a handler ran and how long an idle worker waits |
| `StateClock` | nil | The time written into the tables; nil means the database's clock |
| `Observer` | silent | Told what happens |
| `Server` | unique name | The server's name in leases and schedule records |
| `Concurrency` | 4 | Jobs run at once (`DefaultConcurrency`) |
| `Lease` | 30 s | `DefaultLease` |
| `Poll` | 1 s | `DefaultPoll` |
| `Tick` | 1 s | How often schedules and singletons are looked at |
| `Retry` | `Base` 2 s, `Limit` 10 minutes | Back-off |
| `Hold` | 30 s | How long a suspended Organization is left alone, the delay of a hand-back, and the first wait of a job held back for a fault of the key service (doubling with each hold to `MaxHoldFactor`, 16, times `Hold`) |
| `KeyWait` | 10 s | The longest a claim's transaction waits on the key service for one Organization in one visit |
| `MaxLeaked` | 3 | `DefaultMaxLeaked` |
| `Hang` | 5 minutes | `DefaultHang` |
| `Pool` | 10 | `DefaultPool` |
| `TxLimit` | 30 s | `DefaultTxLimit` |
| `FullRecheck` | 5 s | The longest an Organization at its limit waits when no job ends |
| `ViewEvery` | 10 s | `DefaultViewEvery` |
| `PeerEvery` | 5 s | `DefaultPeerEvery` |
| `FoldEvery` | 1 s | `DefaultFoldEvery` |

### Observer

`Observer` is an interface whose methods may be called from many goroutines and must not block.

| Method | Called when |
|---|---|
| `Round(name string)` | The part makes a trip to the database on its own account |
| `Claimed(kind string, waited time.Duration)` | A job is claimed |
| `Finished(kind string, outcome Outcome, took time.Duration)` | A run ends |
| `Error(op string, err error)` | The part could not do something and tries again |
| `Late(name string, late time.Duration, reason string)` | A schedule fired late; the reason is `server_down` or `queue_backed_up` |
| `Leaked(kind string, running int)` | The number of leaked runs of a kind changes |
| `Counts(view View)` | Each `ViewEvery`, with the counts of the cell and what jobs wait for that no live server has (`Unserved`) |
| `Backlog(changes int64, oldest time.Duration, wakes int64)` | Each `ViewEvery`, with the changes and wakes waiting |

`Outcome` values are `succeeded`, `retried`, `failed`, `parked`, `lease_lost`, `held` and `released`.

### Errors

The operator package defines the errors of `kernel/jobs` and eight more. `ErrHung` (a singleton showed no progress for `Hang`), `ErrIgnoredStop` (cell work did not end when told to), `ErrNoCell`, `ErrNoRegistry`, `ErrNoClock` (a queue made without one), `ErrNoCrypt` (a queue made without a key service) and `ErrNoPayload` (a claimed job that holds no sealed payload) and `ErrStarted` (`Start` called twice). `ErrHung` and `ErrIgnoredStop` are given to the `Observer`.

## Enqueue options

| Option | Default | Range | Effect |
|---|---|---|---|
| `RunAt(t)` | now | any time | The job is `scheduled` until `t` by the database's clock |
| `Delay(d)` | 0 | not negative | The job is `scheduled` for `d` |
| `DedupKey(key)` | none | 1 to 200 bytes | A waiting job of the same Organization, kind and key is returned, and nothing is written; it does not start before the transaction that was given it ends |
| `Priority(n)` | 0 | any `int32` | Higher runs first within the Organization |
| `MaxAttempts(n)` | 5 (`DefaultMaxAttempts`) | at least 1 | Attempts before `failed` |
| `Timeout(d)` | the kind's | not negative; at most `MaxTxTimeout` for a `Register` kind and `MaxLongTimeout` for a `RegisterLong` kind, checked when the enqueuing server knows the kind | Limit of one run |
| `PayloadVersion(n)` | 1 | at least 1 | The version the handler must understand |

A payload is marshalled as JSON. `json.RawMessage` is used as given and `nil` is `{}`. A payload over `MaxPayloadBytes` is `ErrPayloadTooLarge` and a payload that is not JSON is `ErrInvalid`.

## Handler signatures

```go
type Handler func(ctx context.Context, tx tenancy.Tx, lease Lease, payload []byte) error
type LongHandler func(ctx context.Context, lease Lease, payload []byte) (Record, error)
type Record func(ctx context.Context, tx tenancy.Tx) error
type CellFunc func(ctx context.Context, lease Lease) error
```

| Type | Runs | Ends |
|---|---|---|
| `Handler` | In a unit of work of the kind's module, in a transaction bound to the job's Organization, after the fence was checked. | Returning nil deletes the job in the same transaction, once the end of the unit passed. |
| `LongHandler` | With no transaction. | A nil `Record` deletes the job. |
| `CellFunc` | Bound to no Organization. It opens its own transactions through the scope of each Organization it serves and calls `Fenced` inside them. | Its `ctx` ends when the lease is lost or the server stops. |

| `KindOptions` field | Meaning |
|---|---|
| `Version` | The newest payload version the handler understands. |
| `MinVersion` | The oldest payload version the handler understands. Zero means 1. |
| `Timeout` | The limit of one run. Zero means `DefaultTxTimeout` for `Register` and `DefaultLongTimeout` for `RegisterLong`. A value above `MaxTxTimeout` or `MaxLongTimeout` is refused. |
| `Needs` | The name of what a job of the kind needs of its server and not every server has. Only a server that has it claims the job. Empty means any server. |
