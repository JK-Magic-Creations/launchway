# Jobs

## The principle

A tenant's request transaction (enqueue, cancel, retry, subscribe) takes no lock on any row that the claim, wake, fold, expiry or
schedule paths need. A request only inserts rows: the job, and an insert-only wake row that says the Organization has changed. It
never updates or locks a row that is shared by the Organization. The engine's own paths never wait for a lock: they skip what is
held, and whatever is skipped is visited again within a stated bound. No state that liveness needs lives only in a signal that can
be lost: every wake is also found by a periodic scan with an index. Every statement below is held to this.

The bounds of the revisit, in one place:

- a wake row that could not be applied because the Organization's row of the round was held stays, and is taken again at the next
  pass over the wakes: within one `Poll` (and a few milliseconds) of the server whose bucket it is in;
- wakes are applied by tasks of each server that never run a handler (`jobs.wake`, four of them), so a server with every worker in a long job
  still applies them; and any server applies the oldest unapplied wakes of every bucket once they are older than four times
  `Config.Poll` (`staleWakes`): a wake waits at most four polls plus one pass of any live server, whoever's bucket it is in, whether that
  server is busy, dead, or not yet known to be dead;
- the parts move when the number of servers changes, and a server that is killed leaves its part uncovered until the others have
  seen its row grow old: at most three times `Config.PeerEvery`, plus one `PeerEvery` for them to look. In that time the wakes of its
  part are applied by the rule above;
- the old wakes are found by a walk of the Organizations that have wakes, one probe of an index for each Organization (so one with a
  million wakes costs one probe and one whose row is held is passed at once), 256 Organizations a sweep from where the last sweep
  stopped, and every fourth sweep from the start: an old wake of one of the first 256 Organizations that have wakes is reached within
  four sweeps; one of the others waits for the walk to come to it, at most (the Organizations that have any wakes) / 256 sweeps; a
  held Organization's wakes never keep another Organization's from being reached in the same sweep;
- a server whose workers have all been busy at two samples in a row (samples are a `PeerEvery` apart) marks itself saturated in its row,
  and the others leave saturated servers out when they work out the parts, as if they were dead; it is not saturated again until a
  worker has been free at two samples in a row, so it does not flap, and when every server is saturated all share the round. The
  Organizations that are ready in a saturated server's part are therefore served at the other servers' own rate within three to four
  `PeerEvery` of its workers all being busy (two samples to say so, three periods for the others to see it, one to look): the bound is in
  time and the same for one Organization and for a million. One batch in four of every server is of the whole round besides
  (`stealEvery`, from a random place on each server) as a second way, whose bound is in the size of the round, and is not relied on;
- a row of a server that was killed is removed by the servers that live once it is ten periods old (`forgetServersAfter`), found by an
  index on the time it was last seen;
- the wakes of a suspended Organization are paid once: the Organization is parked (its row of the round held for `Config.Hold`, its wake
  rows removed, in one statement that checks the Organization is still suspended, so one that resumed keeps its wakes), and the look
  after the wait finds its jobs (an Organization that resumes after it was parked is looked at after the wait, at most `Config.Hold`, whichever commits first: the tenancy part does not write to the jobs' tables, so resuming cannot re-arm it), so the cost does not grow with the number of suspended Organizations;
- the end of a job wakes its Organization by the limit as it is when the job ends (not the one it was claimed under), so a limit that was
  lowered cannot leave the Organization out of the round;
- an Organization is also looked at again by its own `due_at` (the next scheduled job, the end of a lease, or the recheck delay),
  which needs no wake at all: a lost signal delays an Organization, it never loses it;
- changes of the counts that were not folded stay in `kernel.job_count_changes` and are folded by the next pass of the fold tasks,
  at most `Config.FoldEvery` after a pass that emptied the backlog and at once after one that did not.

Background work is a job. It is the only way a module does something later, in the background, on a schedule or again
after a failure: no timers, no sleeps, no retry loops, no goroutines of your own. A job is a row in the database, so it
is saved with the change that asked for it, it survives a restart, and it runs with the same Organization wall as every
other piece of code.

This page is for module authors first (what to write), then for the people who run a cell (how it behaves), then for
reviewers (why the tables look the way they do).

There are two packages. `kernel/jobs` is what a module imports: registering a handler (`Register`, `RegisterLong`,
`EveryOrganization`, `EveryOrganizationAt`), `Enqueue`, `EnqueueMany`, `Cancel`, `Retry`, `Stats`, `Stuck`, `Subscribe` and
`Unsubscribe` for the Organization of the transaction it is given, and the lease. `kernel/jobs/operate` is the operator's: it
makes the registry and the queue, starts and stops the queue, registers the schedules and singletons of the whole cell, sweeps
the Organizations being deleted and reads the counts of the whole cell. A module may not import it (the rule `jobs-operate`
refuses it, with a fixture for each operator function), so no module can start or stop the queue, register work of the cell or
read across Organizations. The wiring makes the operator's registry and queue and hands each to the modules through
`jobs.RegistryOf` and `jobs.QueueOf`. In this page `jobs.` is the module's package for registering and enqueueing, and
`operate.` the operator's, for the rest.

## The short version

Register a handler when the program starts:

    reg := jobs.RegistryOf(operatorRegistry)
    err := reg.Register("invoice.send", func(ctx context.Context, tx tenancy.Tx, lease jobs.Lease, payload []byte) error {
        var in struct{ InvoiceID uuid.UUID }
        if err := json.Unmarshal(payload, &in); err != nil {
            return err
        }
        return invoicedb.New(tx).MarkSent(ctx, invoicedb.MarkSentParams{OrgID: lease.Scope.Organization().ID(), ID: in.InvoiceID})
    }, jobs.KindOptions{})

Ask for the work inside the transaction that decided it was needed:

    err := tenancy.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
        if err := invoicedb.New(tx).Finalize(ctx, ...); err != nil {
            return err
        }
        _, err := queue.Enqueue(ctx, tx, scope, "invoice.send", map[string]any{"InvoiceID": id})
        return err
    })

If the transaction rolls back, the job was never made. If it commits, the job will run, at least once, on some server
of the cell.

## What a handler can count on

The handler is called inside a transaction bound to the job's Organization, the same door every module uses. When it
returns nil the transaction commits and the job is deleted in the same commit. When it returns an error, panics, runs out
of time or loses its lease, the transaction rolls back and nothing the handler wrote through `tx` is kept.

So the effect of a job in the database happens exactly once even though the job may be started many times. A handler may
be started again after a crash, after a lost lease or after an error, and each start begins from the committed state.

What a handler does outside the database (an email, a call to another service) is not rolled back. Make those safe to
repeat: give the other side an idempotency key made of `lease.Job` (the same for every try of one job) and keep the
effect small. `lease.Attempt` says which try this is.

The handler gets:

- `ctx`: ends when the job's timeout passes, when the lease is lost, or when the server stops waiting for it. Pass it on
  to everything the handler calls.
- `tx`: the Organization-bound transaction. Use it for every write that belongs to the job.
- `lease`: who you are (`lease.Scope`, `lease.Job`, `lease.Attempt`, `lease.Fence`).
- `payload`: the JSON the job was enqueued with.

### Fencing

A lease is the right to run a job. Every claim of a job gives it a bigger number, the fence. The handler's transaction
checks the fence before the handler starts, and the check holds the job against any other claim until the transaction
ends, so a worker that was paused past its lease and then woke up cannot write: its first check fails with
`jobs.ErrLeaseLost` and the transaction rolls back. If the handler waits a long time before a write that matters, or does
something outside the transaction, call `lease.Fenced(ctx, tx)` first.

A lease is renewed in the background every third of its length while the handler runs. A server that cannot renew (it lost
the database, or another server took the job) cancels the handler's context.

### What may happen in a transaction, and how long

A handler's transaction is for short database work. The pool ends a transaction that sits idle (30 seconds by default), so a
handler that waits for something slow inside its transaction is killed, and would be killed again at every try. Two rules
keep that from happening:

- `Register` takes a handler that works inside the transaction. Its run may take `MaxTxTimeout` (20 seconds) at most, 15
  by default; `Register` and `Enqueue` refuse more, and `NewQueue` refuses a kind whose timeout is not shorter than the
  pool's idle limit (`Config.TxLimit`).
- Slow work is done with no transaction at all. `RegisterLong` takes a handler that is given no transaction, may run up to
  `MaxLongTimeout` (an hour), and returns a `Record`: the short transaction that writes what it found. The server checks the
  lease again in that transaction, runs the record, and deletes the job in the same commit (`RecordTimeout`, 10 seconds):

        reg.RegisterLong("report.build", func(ctx context.Context, lease jobs.Lease, payload []byte) (jobs.Record, error) {
            file, err := buildTheReport(ctx, payload) // slow, no transaction held
            if err != nil {
                return nil, err
            }
            return func(ctx context.Context, tx tenancy.Tx) error { return reportdb.New(tx).Save(ctx, ...) }, nil
        }, jobs.KindOptions{Timeout: 10 * time.Minute})

If a handler is killed for sitting idle anyway (a pool configured more tightly than the queue was told), the attempt fails
with a message that says what to do, and the job waits the longest back-off before its next try; its attempts are the
bound, as for any failure.

The jobs may hold at most half of the pool: the workers plus one connection for all heartbeats (`Config.Concurrency + 1`)
must fit in half of `Config.Pool`, which says how large the cell's write pool is. `NewQueue` refuses a larger server, so a
burst of jobs cannot make a request wait for a connection.

## Enqueue options

    queue.Enqueue(ctx, tx, scope, "report.build", payload,
        jobs.Delay(10*time.Minute),     // or jobs.RunAt(t)
        jobs.DedupKey("monthly-2026-03"),
        jobs.Priority(5),
        jobs.MaxAttempts(3),
        jobs.Timeout(2*time.Minute),
        jobs.PayloadVersion(2),
    )

- `Delay` and `RunAt`: wait. Times are the database's: a server whose clock is wrong cannot move a job.
- `DedupKey`: at most one waiting job of this kind and key for the Organization. A second `Enqueue` finds the first and
  returns its id. Once the job has started the key is free again.
- `Priority`: higher runs first among the Organization's own jobs. It never lets one Organization pass another.
- `MaxAttempts` (default 5) and `Timeout` (default 5 minutes).
- `PayloadVersion`: payloads are JSON, at most 64 KiB, and carry a version. A kind says which versions its handler reads
  (`KindOptions{Version: 2, MinVersion: 1}`). A job whose version is outside the range is parked, not run.

`EnqueueMany` adds many jobs of one kind in a few statements. `Cancel` removes a job that has not started. `Retry` puts a
failed or parked job back. `Stuck` lists the jobs that need a person; `Stats` counts an Organization's jobs by state. Every call
with a scope refuses a scope that is not the transaction's own Organization (`ErrWrongOrganization`) and a zero scope
(`tenancy.ErrNoScope`): `Cancel`, `Retry`, `Stuck`, `Stats` and `Unsubscribe` compare it on entry, since a query for another
Organization's rows finds none and would say so as if there were nothing, and the others are refused by the wall.

## Hand-backs, leaks and state changes

- A job claimed just before its Organization was suspended or began its deletion is handed back without its attempt: the
  handler never ran, so the attempt does not count (a `MaxAttempts(1)` job is not failed for it). The write that hands it back
  is refused while the Organization is not served, so the server owes it and pays it as soon as the Organization is served
  again (`payOwed`, once a tick).
- A server that does not know a job's kind, or its payload version, does not park it at once: another server of a rolling
  deploy may. The job goes back for `Hold` and the count of hand-backs is kept; after `MaxHandBacks` (20) it is parked with the
  reason and the count.
- A handler that ignores its context is given up on when the run's time ends; its goroutine is counted (`Observer.Leaked`)
  until it ends. A handler that is in the middle of a statement then is not waited for and its transaction is not rolled back on the
  connection the statement is using (two users of one connection is a race in the driver): later statements through the handle are
  refused, the connection leaves the pool, and the statement's own end closes it, so the database rolls back. At `Config.MaxLeaked` (3) runs of one kind going on, the kind is parked with a message for the operator, and
  is served again when the stuck runs end.
- Suspending or deleting an Organization waits only for the handlers running now. Each holds the Organization's lock for the
  few seconds its transaction may last (the long form holds it only for the short record), and the jobs that were to begin after
  the change queue behind it and find the new state.
- A lease that ends on the last attempt of a job of a per-Organization schedule fails the job, shows the failure, and makes the
  next run, as a failing handler does.

## Failure, retries and parking

A failed attempt waits, then tries again: the delay doubles each time from `Config.Retry.Base` up to `Retry.Limit`, with the
jitter from `kernel/wait` so jobs that failed together do not come back together. After the last attempt the job is
`failed`: it stays in the table with its error text (cut to 2,000 bytes) until someone retries or cancels it. A failing job
never blocks the others: they are claimed by their own order, and a failed job is out of the line.

A panic in a handler is caught by `kernel/spawn`, counted as a failed attempt, and rolled back like any other error.

A job whose kind is not registered on the server that claimed it, or whose payload version the handler does not read, is
parked with the reason written down. Parked is a state to look at, never a drop: deploy the handler and call `Retry`.

## Schedules

    reg.Every("trim.audit", time.Hour, func(ctx context.Context, lease operate.Lease) error { ... })

`reg` is the operator's `*operate.Registry`: a schedule of the cell is the installation's, not a module's.

A schedule of the cell runs once each period however many servers there are. The servers race on one statement in the
database and one of them wins; the winner runs the function on its own task. The decision uses the database's clock.

If no server was there at the time (all down, or the queue was behind), the run starts late and the part records how late
and why: `server_down` (nobody was there) or `queue_backed_up` (the last run was still going or ended after this one was
due). A missed period is never made up: the next run is at the next whole period. A schedule is not fired again while its
last run goes on.

For work every Organization wants, register the kind and ask for a schedule per Organization:

    reg.Register("digest.send", handler, jobs.KindOptions{})
    reg.EveryOrganization("digest.send", 24*time.Hour)
    ...
    queue.Subscribe(ctx, tx, scope, "digest.send")   // in the transaction that turns the feature on

A subscribed Organization has one waiting job; the run that finishes enqueues the next one at the next whole period. An
Organization that never subscribed costs nothing: no row, no query. Return `jobs.ErrStopSchedule` from the handler (or call
`Unsubscribe`) to end it.

### Schedules in a time zone, and spread

`EveryOrganization` runs a kind at the next whole period; `EveryOrganizationAt(kind, "09:00", "America/Chicago")` runs it every
day at that time on the clock of the zone. The zone is from the zone database and checked at registration. When the clocks go
forward over the time, the run is at the first instant after the gap; when they go back over it, the run is once, at the first
of the two. Each Organization's runs are moved by a fixed spread taken from its id (up to a tenth of the period and at most five
minutes; a minute for a daily one), so the runs of Organizations do not all fall in the same second.

### Stopping the work of the cell

`Stop` returns at its deadline whatever a schedule's run or a singleton's run does: work that ignores its context is left
behind and reported to the Observer (`ErrIgnoredStop`). A singleton's run must call `lease.Progress()` at least once in
`Config.Hang` (five minutes); one that does not is cancelled and its lease is left to lapse, so another server takes over.

### Deleting Organizations

Nothing but a schedule completes a deletion: `operate.SweepDeletions(registry, cell, period)` registers one, which sweeps each
Organization that is being deleted a bounded number of batches at a time, until its rows (its jobs with them) are gone, and
takes it out of the round.

## Singletons

    reg.Singleton("search.reindex", func(ctx context.Context, lease operate.Lease) error { ... })

Also on the operator's registry.

Exactly one server of the cell runs it. The holder renews a lease in the database; if it stops or is cut off, another
server takes over once the lease has ended, with a larger fence, and the old holder's context is cancelled. A takeover first
waits for any write the old holder has under its fence (`lease.Fenced` locks the singleton's row until the transaction
ends), so the two never write at the same time; and a holder that cannot renew its lease for two thirds of its length
cancels its own run before the lease ends. Cell-wide work
checks `lease.Fenced` inside `admin.Global` before a write that must not be repeated.

## Organizations and states

- A suspended Organization's jobs wait. They are not claimed; the round looks at the Organization again after
  `Config.Hold`, so they run soon after it is resumed.
- A deleting or deleted Organization's jobs are not claimed. The tenancy sweep finds the job table in the catalogue
  (`org_id` column) and deletes the rows with the rest of the Organization's data.
- Each Organization may run at most `tenancy.LimitRunningJobs` jobs at once (default 20; the operator can change it per
  Organization). The same number is its weight in the round.

## Starting and stopping

    queue, err := operate.NewQueue(operate.Config{Cell: cell, Registry: reg, Clock: clock.Real(), Observer: obs})
    running, err := queue.Start(ctx)
    ...
    err = running.Stop(shutdownCtx)

`NewQueue` seals the registry: everything is registered at start-up, nothing later. `Start` begins the workers
(`Config.Concurrency`, default 4) and the task that watches schedules and singletons. `Stop` stops claiming at once, lets
running handlers finish until its context ends, then cancels the rest. A job whose handler was cancelled by the stop is
handed back as it was (the interrupted attempt does not count), and singletons are released so another server takes over
at once. Stop returns the context's error if the handlers did not finish in time.

Servers that must not run jobs (a request-only process) simply never call `Start`; they can still `Enqueue`.

## Watching it

`Config.Observer` is a plain interface; the part imports no metrics package. It is told about each trip to the database that
the part makes on its own account (`Round`), each claim with how long the job waited (`Claimed`), each end of a run
(`Finished`, with the outcome and the time), each late schedule (`Late`) and each error the part retries (`Error`). A
metrics adapter turns these into counters and histograms. The age of the oldest ready job is the largest `Claimed` wait;
queue depth for an Organization is `Stats`. There is no depth per kind across Organizations on purpose: no query may count
across the wall.

The cell as a whole is `OperatorView`: how many jobs are scheduled, ready, running, failed and parked, in how many Organizations,
and how long the oldest ready job has been ready. Each server reads it every `Config.ViewEvery` and tells the Observer
(`Counts`). It is read from the counts, never from the jobs. The same tick tells the Observer the backlog
(`Backlog`): how many changes of the counts wait to be folded (capped at a hundred thousand so the read costs the same at a million),
how old the oldest is, and how many wake rows wait. The triggers on `kernel.jobs` do not write the Organization's row of
counts: in the statement that changes the jobs they add one row to `kernel.job_count_changes` for each Organization the statement
touched (what it added to each state and took from it, and the earliest ready time that joined and that left). Adding a row waits
for no lock, so no change of a job ever waits for another, and the many workers of one busy Organization do not take turns on one
row. Each server runs fold tasks of its own (`foldWorkers` of them), which add an Organization's changes into its row of
`kernel.job_counts` in one transaction bound to that Organization (the row locked with `SKIP LOCKED`: a fold that finds it taken
leaves the work to the one that has it) and remove them. A task folds batch after batch until nothing is left or a time budget is
spent, and goes on at once if the budget was spent, so a backlog is worked down at the speed the database allows instead of at a
fixed number of Organizations a second; when the backlog is empty it waits `Config.FoldEvery`. A fold that is cancelled half way
rolls back and loses nothing. The part of the round a server folds is its own (see below), so servers do not repeat each other's
work. `TestTenThousandOrganizationsChangingForThirtySecondsLeaveABoundedBacklogOfChanges` changes ten thousand Organizations without
a break for thirty seconds and asserts the number of changes waiting stays below one for each Organization and does not grow, and that
one call folds the rest when the changes stop. The age of the oldest change is reported to the Observer and logged, not asserted.
The operator view adds the unfolded changes up in one pass (it was five); measured on a million unfolded rows that pass is about 70 ms,
and the folds are prioritised without a bound to tune: extra fold tasks run as soon as a pass spends its budget without emptying the
backlog, so a backlog is worked down by up to eight tasks a server instead of two.
the oldest ready job is looked up again in the index when a job that may have been the oldest left. The cell's counts are the rows
of both tables added up, exact at every moment; only `OldestReady` is as of the last fold. A check on the table (no count below
zero) turns a drift into a failed statement. `TestTheCountsEqualAFullCountAfterTenThousandMixedOperationsUnderEightWorkers` and
`TestReadingTheCountsNeverTouchesTheJobsTable` hold it to that.

### Locks: who holds what, and why nothing stalls

A request of an Organization (its transaction may stay open as long as the pool allows) inserts rows and locks only the job rows it
changes (cancel, retry). It takes no lock on the Organization's row of the round, on its row of counts or on any wake. A worker of
a server must never wait for a lock a request holds, because the workers are shared by all Organizations. Every lock the server's
paths take:

| Path | Locks | Who else may hold it | Why it cannot stall |
| --- | --- | --- | --- |
| request enqueue | none beyond the new rows: the job and one wake row, both inserted | nobody can hold a row that does not exist yet | nothing to wait for; the claim cannot be in the way of a request, and a request cannot be in the way of the claim |
| request cancel, retry | the job's own row | the claim and expiry (which skip it), a handler | the claim skips a held job; a wake row is inserted, not an Organization row updated |
| wake discovery | none: a read of the wake indexes, by the server's own buckets and by age, in the server's wake task | - | a read |
| wake apply | the wake rows of one Organization (`FOR UPDATE SKIP LOCKED`) and its row of the round (a skip-locked upsert) | another server's apply, another visit | a held row is skipped and the wake rows stay for the next pass |
| claim visit | the Organization's row of the round, `FOR UPDATE SKIP LOCKED` | another visit | a held row comes back as none: the Organization is left for the next pass; the visit waits for nothing |
| claim visit | jobs: lease expiry and promotion pick their rows `SKIP LOCKED`, the claim `SKIP LOCKED`, all inside the visit's row of the round | a request that cancels or retries a job, a handler | a job held by another is skipped |
| claim visit | the counts: none (rows are added) | nobody can hold an added row | nothing to wait for |
| claim visit, settle | the row of the round, already held by the visit | - | already ours |
| heartbeat | the job's own row (`UPDATE`) | only a request that cancels it | a short statement that waits at most for that one statement; the lease is the judge |
| complete, fail, park, release, defer | the job's own row, which this run owns by its fence; the counts: none; the row of the round by a skip-locked upsert, and a wake row if it was held | nobody else changes a running job | no other holder; a held row of the round leaves a wake row |
| schedules | `FireSchedules ... FOR UPDATE SKIP LOCKED` on the schedule row | another server | skipped |
| fold of counts | the Organization's row of counts `SKIP LOCKED` | another fold | skipped |
| servers' own rows | one row for each server (`kernel.job_servers`), written by that server about every `PeerEvery` | nobody | one row, one writer |

`TestAnOrganizationsJobsRunAtTheSameRateWhileItsOwnRequestsOverlapWithoutABreak` keeps four request transactions of a busy
Organization open at every moment and asserts its jobs run at close to the rate they run with none open (an earlier design that
locked the Organization's row of the round at enqueue ran two of 571 jobs in fifteen seconds). A held-open request cannot stall
anything either: `TestRequestsHoldingTransactionsOpenDoNotSlowAnotherOrganizationsJobs` holds eight open and asserts another
Organization's fifty jobs take about as long as without them. `TestRandomRequestsServersKilledFoldsAndSuspensionsLoseNoJobAndLeaveTheCountsExact`
runs random requests (some open for a while, some rolled back) while one, two and four servers run, folds are killed and an
Organization is suspended and resumed, and asserts every committed job ran once, nothing waited more than a stated bound, the counts
are exact and no lock timed out; the seed is in its log.

### Parts of the round, and limits of one

Each server says it is alive about every `Config.PeerEvery` (one row, the only write of the servers that is not about work). A
server's place among the live servers, by name, names its part of the round: the Organizations whose id (one hex digit of it)
gives that place modulo the number of servers. A server visits, folds and applies the wakes of its own part, so two servers do not
hold the same Organization and none visits what the other has just emptied; a server whose part is empty reads the whole round, so
no work waits for an idle server, and every fourth batch of every server is of the whole round, so none waits for a busy one. Wakes and
changes of the counts carry their bucket (the last hex digit of the Organization's id) in an index, so a server reads only its own
buckets, at most 256 rows of wakes and 512 of changes at a time, and the oldest wakes of any bucket from an index on their time; the wake
rows of one Organization are not coalesced when they are written (a request only inserts), but each read is bounded and a pass applies
all of an Organization's wakes (256 at a time) in one transaction. A server that dies is dropped from the list after three times
`PeerEvery` and the others take its part; its row is removed after ten periods. `TestSmallOrganizationsFinishAsFastOnManyServersWhileOneHoldsAHundredThousandJobs` runs one Organization of a hundred
thousand jobs and nine hundred and ninety-nine of ten, with the same thirty-two workers over one, two, four and eight servers, and
asserts that the servers make about the same number of visits for the same jobs whatever the number of servers, with under
15% of the visits finding nothing and under 15% finding the Organization held. The time is logged. Measured with the benchmark (no
observer, no extra instrumentation) eight servers take about 10% longer than one for the small Organizations; in the test, whose
observer and short ticks cost more, up to 40% on a loaded machine. The visits are equal, so the cause is not contention between
servers, the partition leaving gaps or the big Organization (it is the same with the big Organization left out); what is left is the
cost of eight sets of connections, ticks and folds on one database, which no count of trips can show.

When an Organization is at a limit of running jobs, the end of a job that was one of the limit wakes it at once (inside its own
transaction when the row is free, by a wake row when it is held), and the worker that ran the job takes the Organization again
without reading the round. `TestAnOrganizationWithALimitOfOneRunsOneJobAfterAnotherAtTheHandlersPace` asserts a limit of one with a
3 ms handler and one worker waits for a poll at most once in twenty jobs and claims about once for each job: the next job is claimed
without waiting for a poll interval. It counts waits for a poll, not elapsed time (before, it ran about 22 jobs a second, waiting a
recheck after each).

### One busy Organization

A visit claims as many jobs as the server has workers free (`ClaimJobs`, bounded by the Organization's limit and by 32), only when
the Organization is alone in the pass (when others wait their turn a visit claims one, so a backlog does not take the round). Only
one visit at a time works on an Organization on one server; the workers that did not get it wait for the jobs it hands over.
`TestOneBusyOrganizationIsServedWithFewTripsToTheDatabaseForEachJobByThirtyTwoWorkers` runs twenty thousand jobs of one Organization through
32 workers and asserts at least four jobs for each claim, at most one trip of the part's own for every two jobs and under a quarter of
the visits finding the Organization held.

### What is asserted where

Nothing in `make check` depends on how busy the machine is. The tests assert counts: trips to the database, claims for each job, jobs
for each claim, visits that found nothing or a held Organization, waits for a poll, lock waits (a claim that failed on a lock timeout is an
error and fails the test), changes waiting to be folded, and comparisons within one run (with requests open and with none, one server and
eight, the first and the last thousand turns of the round by their cheapest segment). The soak test measures how long a job waited in
claims the servers made meanwhile, not in seconds. The only clocks left in the tests are the deadline that tells a stall from a slow run
and the count of looks without progress in the soak test, which find a hang and say nothing of speed.

The bounds of the principle are asserted logically, by what a server does after a stated number of its own steps, with a fake clock where
it is the age of a wake: `TestTheWakeOfAnOrganizationInThePartOfABusyServerIsAppliedByAnotherServerOnceItIsOld` (not before four polls,
by the next pass after), `TestTenThousandReadyOrganizationsOfASaturatedServerAreServedAtTheIdleServersOrdinaryRate` (batches of the idle server: ready Organizations divided by eight), `TestAServerIsSaturatedAfterTwoFullSamplesAndFreeAfterTwoFreeOnes`, `TestTheRoundIsSharedByTheServersThatAreNotSaturated`, `TestAnOldWakeBehindTheWalkOfOldWakesWaitsForAtMostAFewSweeps`, `TestAHundredThousandHeldWakesDoNotKeepAnotherOrganizationsOldWakeFromBeingApplied`, `TestAnOrganizationReadyInThePartOfABusyServerIsVisitedByAnotherWithinAFewBatches`, `TestAParkOfAnOrganizationThatHasResumedKeepsItsWakes`,
`TestAServerWhoseOnlyWorkerIsInALongJobStillAppliesTheWakesOfItsPart`, `TestTheRowsOfKilledServersAreRemovedByTheServersThatLive`,
`TestTheWakesOfASuspendedOrganizationArePaidOnceAndResumingFindsItsJobs`,
`TestAJobThatEndsOnAnotherServerThanTheOneHoldingTheOrganizationPutsItBackInTheRoundAtOnce` and
`TestLoweringAnOrganizationsLimitDoesNotLoseTheWakeWhenTheJobsThatKeptItFullEnd`. The soak test kills a server whose only worker is held
by a job that never ends and one that holds leases, outright (its row stays, its leases run out), while the others go on, and asserts the
exactly-once effect by notes written in the jobs' own transactions, the bound on waits in claims, and the removal of the killed servers'
rows. The reads of the wakes and the changes are held to their indexes at ten thousand Organizations by the plan test.

The absolute figures are `make bench-jobs`, which runs alone, prints jobs a second for the busy Organization, a limit of one with a 3 ms
handler, and small Organizations over one and eight servers, and fails a figure below 30% of the one in
`kernel/jobs/operate/testdata/bench-figures.txt`. It is not part of `make check`.

The counts are held to the trigger branches directly: after each kind of change of a job the test reads the counts before a fold (the
trigger's own rows added up) and after it, against counting the jobs. Insert: ready, delayed and many-in-one-statement jobs, and a job
with a held key (no change). Delete: cancel of a delayed and of the oldest ready job, a finished run. Update: claim (pending to
running), hand-back, lease end, a run failing for good, failing for a retry, set aside as parked, retried from failed and from parked,
promotion of a delayed job to ready (the oldest ready time joining by an update). Each is `TestTheCountsAreExactForEachKindOfChangeOfAJob`.

## Why the tables look like this

The queue has to be fair across a million Organizations, cost nothing for the idle ones, and never scan.

`kernel.jobs` (behind the wall, one row per waiting or stuck job; a finished job is deleted):

- State is one of scheduled (waiting for `run_at`), pending (ready), running (leased), failed, parked.
- Partial indexes, each led by `org_id`: pending jobs in claim order `(org_id, priority desc, run_at, id)`; scheduled jobs
  by `(org_id, run_at)`; running jobs by `(org_id, lease_expires_at)`; the deduplication key (unique while scheduled or
  pending); failed and parked jobs. Each statement of the claim path reads one of them, so cost does not grow with the
  number of rows of other states or other Organizations.
- `fence` increases on every claim; `attempts` counts claims.

`kernel.job_orgs` (not walled; one row for each Organization that has work, none for idle ones): this is the round. An
Organization is ready (it has a pending job and a free slot), full (at its limit; it comes back when one of its jobs ends),
or waiting for a time (its next scheduled job or lease end). A worker reads the next eight ready Organizations after the one it stopped at, in the order of their ids, and wraps round at the
end; an Organization whose weight (its limit of running jobs) is a multiple of the default is in the batch that many times.
Every Organization gets a turn in each pass over the round, a million jobs or one. A turn writes nothing: the row of the round
is written when the Organization's state changes (it becomes ready, full or idle) and not before, so a long transaction held
open elsewhere keeps no pile of dead versions in front of the scan (a design that added to a counter on every turn made the
cost of a turn grow with the number of turns while one was open: 0.5 to 24 ms over fifty thousand). The visit's lock on the
row (`FOR UPDATE SKIP LOCKED`) makes servers that visit the same Organization take turns without waiting. The tables that are written all the time carry
their own storage settings in the migration: free room in each page for updates (`fillfactor`) and autovacuum after a few
hundred dead rows instead of a fraction of the table. The test `TestATurnOfTheRoundCostsTheSameAfterFiftyThousandTurnsWithATransactionHeldOpen`
holds a repeatable-read transaction open through fifty thousand turns and asserts the cost of a turn stays within a small factor.

`kernel.job_schedules` and `kernel.job_singletons` (not walled; one row per name): the decision of who runs what is one
`UPDATE` on the database's clock.

The claim itself runs in the Organization's own transaction (so the wall applies to everything but the round). The only
cross-Organization reads are the peek ("is anyone ready?", read-only, no outbox event) and the batch that takes turns (read
only); an idle cell makes the peek and nothing else, whatever the number of Organizations.

## What was measured

On a development machine, with one million queued jobs in ten thousand Organizations (seventy ready and thirty waiting in
each, a mix of priorities, running jobs among them), with generic plans, bound to one Organization:

- every statement of the claim path reads only through indexes: no sequential scan, no row read and thrown away beyond a
  handful (`TestTheClaimPathUsesOnlyIndexesWithAMillionQueuedJobs` prints the indexes each plan uses);
- claims a second, claim only (no handler): about 700 with one worker and about 3,100 with eight, measured by the
  database's clock; the rate is a property of the round trips, not of the table size.

The test fails if any claim-path statement reads a table from beginning to end. One lesson from writing it: under the wall
a comparison like `run_at <= coalesce($1, now())` cannot use an index (the planner will not trust it with rows the policy
has not hidden yet), so each time-driven query has a form with plain `now()` and one with a plain parameter.

Fairness is tested directly: with one Organization holding 100,000 jobs and 99 holding ten each, all the small ones finish
within a thousand claims, and the large one has run about ten.

## Known follow-up

Resuming a parked Organization is bounded by `Config.Hold`, because the tenancy part does not write to the jobs' tables. The better
form is a consumer on the jobs side of the resume event the tenancy part's outbox already carries, which re-arms the Organization at
once and replaces the `Hold` bound. Not built yet.
