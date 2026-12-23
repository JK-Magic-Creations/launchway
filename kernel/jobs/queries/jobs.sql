-- The statements that run bound to one Organization: the jobs of its own table, and the one row of the table of
-- Organizations with work that the Organization's own transactions keep up to date. Every statement of the jobs table
-- names org_id. "Now" is the database's clock unless the caller passes a time (the tests do, to hold time still).

-- name: DatabaseNow :one
SELECT now()::timestamptz AS now;

-- name: InsertJob :one
-- A job. A job whose time has come is pending, a later one is scheduled. A key already held by a pending job of the same
-- kind makes no row (the caller then reads the holder with FindPending).
WITH r AS (
    SELECT coalesce(sqlc.narg('run_at')::timestamptz, sqlc.narg('now')::timestamptz, now()) + interval '1 millisecond' * @delay_ms::bigint AS run_at,
           coalesce(sqlc.narg('now')::timestamptz, now()) AS now
)
INSERT INTO kernel.jobs (org_id, id, topic, payload_version, payload_sealed, state, priority, run_at, dedup_key, max_attempts, timeout_ms, needs, created_at, updated_at)
VALUES (@org_id, @id, @topic, @payload_version, @payload_sealed,
        (SELECT CASE WHEN r.run_at <= r.now THEN 'pending' ELSE 'scheduled' END FROM r),
        @priority, (SELECT r.run_at FROM r), sqlc.narg('dedup_key'), @max_attempts, @timeout_ms, nullif(@needs::int4, 0), (SELECT r.now FROM r), (SELECT r.now FROM r))
ON CONFLICT (org_id, topic, dedup_key) WHERE dedup_key IS NOT NULL AND state IN ('scheduled', 'pending') DO NOTHING
RETURNING id, state, run_at;

-- name: InsertJobs :execrows
-- Many jobs of one kind in one statement, each with its own id and payload, all with the same options, and how many were made.
WITH r AS (
    SELECT coalesce(sqlc.narg('run_at')::timestamptz, sqlc.narg('now')::timestamptz, now()) + interval '1 millisecond' * @delay_ms::bigint AS run_at,
           coalesce(sqlc.narg('now')::timestamptz, now()) AS now
)
INSERT INTO kernel.jobs (org_id, id, topic, payload_version, payload_sealed, state, priority, run_at, max_attempts, timeout_ms, needs, created_at, updated_at)
SELECT @org_id::uuid, unnest(@ids::uuid[]), @topic::text, @payload_version::int4, unnest(@payloads_sealed::bytea[]),
       CASE WHEN r.run_at <= r.now THEN 'pending' ELSE 'scheduled' END,
       @priority::int4, r.run_at, @max_attempts::int4, @timeout_ms::bigint, nullif(@needs::int4, 0), r.now, r.now
FROM r;

-- name: FindPending :one
-- The job that holds a deduplication key, held shared until the transaction ends: a claim (FOR UPDATE SKIP LOCKED) passes over it, so it
-- does not run before the caller's change can be seen. A job claimed meanwhile is no longer waiting and no row comes back.
SELECT id FROM kernel.jobs
WHERE org_id = @org_id AND topic = @topic AND dedup_key = @dedup_key AND state IN ('scheduled', 'pending')
FOR KEY SHARE;

-- name: InsertWake :exec
-- Says the Organization has work or that a job of one at its limit ended. It only adds a row: it takes no lock on the Organization's
-- row of the round or on any row another transaction holds, so nothing a request does can stand in the way of a claim. A ready job
-- is due now; a later one is due at its time. needs, unless it is zero, says that only the servers that have it can run the ready job.
INSERT INTO kernel.job_wakes (id, organization_id, is_ready, is_full_clear, needs, due_at)
VALUES (@id::uuid, @org_id::uuid, @ready::bool, @clears::bool, nullif(@needs::int4, 0),
        CASE WHEN @ready::bool THEN coalesce(sqlc.narg('now')::timestamptz, now())
             ELSE coalesce(sqlc.narg('run_at')::timestamptz, sqlc.narg('now')::timestamptz, now()) + interval '1 millisecond' * @delay_ms::bigint END);

-- name: TakeWakes :many
-- The Organization's wakes, oldest first, a batch at a time, skipping any that another server holds.
SELECT id, is_ready, is_full_clear, coalesce(needs, 0)::int4 AS needs, due_at FROM kernel.job_wakes
WHERE organization_id = @org_id
ORDER BY id
LIMIT @batch::int
FOR UPDATE SKIP LOCKED;

-- name: ApplyWake :one
-- What the wakes of an Organization say, written into its row of the round: the Organization is in the round when a job is ready (and
-- it is not at its limit, or a job ended), or is looked at again when the time comes. It writes nothing when the row already says so.
-- It says whether it could: false when another transaction holds the row (a visit), which is skipped, never waited for, and the wakes
-- are kept for a later pass.
WITH cur AS (
    SELECT is_ready, is_full, due_at FROM kernel.job_orgs WHERE organization_id = @org_id::uuid FOR NO KEY UPDATE SKIP LOCKED
), up AS (
    INSERT INTO kernel.job_orgs (organization_id, is_ready, is_full, due_at)
    SELECT @org_id::uuid, @ready::bool, false, coalesce(sqlc.narg('due_at')::timestamptz, now())
    WHERE (EXISTS (SELECT 1 FROM cur) OR NOT EXISTS (SELECT 1 FROM kernel.job_orgs p WHERE p.organization_id = @org_id::uuid))
      AND NOT EXISTS (
        SELECT 1 FROM cur WHERE CASE WHEN @ready::bool THEN cur.is_ready OR (cur.is_full AND NOT @clears::bool) ELSE cur.due_at <= coalesce(sqlc.narg('due_at')::timestamptz, now()) END)
    ON CONFLICT (organization_id) DO UPDATE SET
        is_ready = CASE WHEN @ready::bool THEN (NOT job_orgs.is_full OR @clears::bool) OR job_orgs.is_ready ELSE job_orgs.is_ready END,
        is_full = CASE WHEN @ready::bool AND @clears::bool THEN false ELSE job_orgs.is_full END,
        due_at = least(job_orgs.due_at, excluded.due_at)
    RETURNING 1
)
SELECT (EXISTS (SELECT 1 FROM cur) OR NOT EXISTS (SELECT 1 FROM kernel.job_orgs p WHERE p.organization_id = @org_id::uuid))::bool AS applied;

-- name: ApplyNeeds :one
-- What the wakes of ready jobs that not every server can run say, written into the Organization's row of the round: the servers that have
-- what the jobs need visit the Organization for them, and the others do not. An Organization at its limit is left as it is: the job that
-- ends wakes it. A server of an older build looks when the row is due, after the given wait. It says whether it could, as ApplyWake does.
WITH cur AS (
    SELECT is_full, needs FROM kernel.job_orgs WHERE organization_id = @org_id::uuid FOR NO KEY UPDATE SKIP LOCKED
), up AS (
    INSERT INTO kernel.job_orgs (organization_id, is_ready, is_full, needs, due_at)
    SELECT @org_id::uuid, false, false, @needs::int4[], coalesce(sqlc.narg('now')::timestamptz, now()) + interval '1 millisecond' * @look_ms::bigint
    WHERE (EXISTS (SELECT 1 FROM cur) OR NOT EXISTS (SELECT 1 FROM kernel.job_orgs p WHERE p.organization_id = @org_id::uuid))
      AND NOT EXISTS (SELECT 1 FROM cur WHERE cur.is_full OR cur.needs @> @needs::int4[])
    ON CONFLICT (organization_id) DO UPDATE SET
        needs = ARRAY(SELECT DISTINCT n.need FROM unnest(coalesce(job_orgs.needs, '{}') || excluded.needs) AS n (need) ORDER BY n.need),
        due_at = least(job_orgs.due_at, excluded.due_at)
    WHERE NOT job_orgs.is_full
    RETURNING 1
)
SELECT (EXISTS (SELECT 1 FROM cur) OR NOT EXISTS (SELECT 1 FROM kernel.job_orgs p WHERE p.organization_id = @org_id::uuid))::bool AS applied;

-- name: DeleteWakes :exec
-- The wakes that were applied are removed, in the transaction that applied them.
DELETE FROM kernel.job_wakes WHERE organization_id = @org_id AND id = ANY (@ids::uuid[]);

-- name: OrganizationRowExists :one
-- Whether the Organization has a row in the round, locked by anyone or not (no lock is taken): a visit that got no row from
-- LockOrganization uses it to tell a row that is held from one that is gone.
SELECT EXISTS (SELECT 1 FROM kernel.job_orgs WHERE organization_id = @org_id)::bool AS found;

-- name: LockOrganization :one
-- The Organization's row of the round, held for the rest of the transaction: one visit at a time works on an Organization. A row
-- that another transaction holds is skipped, never waited for: the Organization is left for the next pass (a request that is adding a
-- job holds the row shared until it ends, and may be slow). No row comes back for a row that is held or absent.
SELECT weight FROM kernel.job_orgs WHERE organization_id = @org_id FOR UPDATE SKIP LOCKED;

-- name: ListExpiredLeases :many
-- Running jobs whose lease has ended, by the database's clock, oldest first, skipping any a handler holds (a handler that has checked its fence
-- holds its job until its transaction ends). Under the wall a comparison with coalesce(...) cannot use the index (the planner does
-- not trust it with rows the policy has not yet hidden), so the time is either now() or a plain parameter, and there are two statements.
SELECT id, attempts, max_attempts, fence FROM kernel.jobs
WHERE org_id = @org_id AND state = 'running' AND lease_expires_at <= now()
ORDER BY lease_expires_at
LIMIT @batch_size::int
FOR UPDATE SKIP LOCKED;


-- name: ListExpiredLeasesAt :many
-- ListExpiredLeases at a time the caller gives (the tests hold time still). Running jobs whose lease has ended, oldest first, skipping any a handler holds (a handler that has checked its fence
-- holds its job until its transaction ends).
SELECT id, attempts, max_attempts, fence FROM kernel.jobs
WHERE org_id = @org_id AND state = 'running' AND lease_expires_at <= @now::timestamptz
ORDER BY lease_expires_at
LIMIT @batch_size::int
FOR UPDATE SKIP LOCKED;

-- name: ExpireJob :one
-- A job that goes back to waiting gives up its deduplication key when another job of its Organization, kind and key already waits: the index
-- of waiting keys admits one, and a job that kept its key would break it (and, in a visit, stop the Organization's queue).
-- A job whose lease ended counts as a failed attempt: another try after the delay, or failed when none is left. The reason is
-- sealed by the caller.
UPDATE kernel.jobs SET
    state = CASE WHEN attempts >= max_attempts THEN 'failed' ELSE 'scheduled' END,
    dedup_key = CASE WHEN dedup_key IS NOT NULL AND EXISTS (
        SELECT 1 FROM kernel.jobs w WHERE w.org_id = kernel.jobs.org_id AND w.topic = kernel.jobs.topic AND w.dedup_key = kernel.jobs.dedup_key
          AND w.state IN ('scheduled', 'pending') AND w.id <> kernel.jobs.id) THEN NULL ELSE dedup_key END,
    run_at = coalesce(sqlc.narg('now')::timestamptz, now()) + interval '1 millisecond' * @delay_ms::bigint,
    last_error_sealed = @last_error_sealed,
    lease_expires_at = NULL, leased_by = NULL,
    updated_at = coalesce(sqlc.narg('now')::timestamptz, now())
WHERE kernel.jobs.org_id = @org_id AND kernel.jobs.id = @id AND kernel.jobs.fence = @fence AND kernel.jobs.state = 'running'
RETURNING topic, state;

-- name: PromoteScheduled :execrows
-- Scheduled jobs whose time has come become pending, a batch at a time, soonest first. The batch is found first, as a list, so
-- the update reads those rows by key and never the Organization's whole set of waiting jobs.
UPDATE kernel.jobs j SET state = 'pending', updated_at = now()
WHERE j.org_id = @org_id AND j.id = ANY (ARRAY(
    SELECT s.id FROM kernel.jobs s
    WHERE s.org_id = @org_id AND s.state = 'scheduled' AND s.run_at <= now()
    ORDER BY s.run_at
    LIMIT @batch_size::int
    FOR UPDATE SKIP LOCKED
));


-- name: PromoteScheduledAt :execrows
-- PromoteScheduled at a time the caller gives (the tests hold time still). Scheduled jobs whose time has come become pending, a batch at a time, soonest first. The batch is found first, as a list, so
-- the update reads those rows by key and never the Organization's whole set of waiting jobs.
UPDATE kernel.jobs j SET state = 'pending', updated_at = @now::timestamptz
WHERE j.org_id = @org_id AND j.id = ANY (ARRAY(
    SELECT s.id FROM kernel.jobs s
    WHERE s.org_id = @org_id AND s.state = 'scheduled' AND s.run_at <= @now::timestamptz
    ORDER BY s.run_at
    LIMIT @batch_size::int
    FOR UPDATE SKIP LOCKED
));

-- name: CountRunning :one
-- How many jobs of the Organization run, counted no higher than the cap (its limit, which is all the caller needs).
SELECT count(*)::int AS running FROM (
    SELECT 1 FROM kernel.jobs WHERE org_id = @org_id AND state = 'running' LIMIT @cap::int
) r;

-- name: ClaimJobs :many
-- The next jobs of the Organization this server can run, up to the number asked: the highest priority, then the oldest. They are the first
-- entries of the index of the jobs any server can run, and for each thing the server has (has) the first entries of the index of the jobs
-- that need it, so the jobs it cannot run are not read, however many wait. The lease ends after the given time and the fence grows. A job a
-- handler, a cancel or another claim holds is skipped.
UPDATE kernel.jobs SET
    state = 'running', attempts = attempts + 1, fence = fence + 1,
    lease_expires_at = coalesce(sqlc.narg('now')::timestamptz, now()) + interval '1 millisecond' * @lease_ms::bigint,
    leased_by = @leased_by::text,
    updated_at = coalesce(sqlc.narg('now')::timestamptz, now())
WHERE kernel.jobs.org_id = @org_id AND kernel.jobs.id = ANY (ARRAY(
    SELECT c.id FROM (
        SELECT a.id, a.priority, a.run_at FROM (
            SELECT j.id, j.priority, j.run_at FROM kernel.jobs j
            WHERE j.org_id = @org_id AND j.state = 'pending' AND j.needs IS NULL
            ORDER BY j.priority DESC, j.run_at, j.id
            LIMIT @batch::int
            FOR UPDATE SKIP LOCKED
        ) a
        UNION ALL
        SELECT s.id, s.priority, s.run_at FROM unnest(@has::int4[]) AS h (need), LATERAL (
            SELECT j.id, j.priority, j.run_at FROM kernel.jobs j
            WHERE j.org_id = @org_id AND j.state = 'pending' AND j.needs IS NOT NULL AND j.needs = h.need
            ORDER BY j.priority DESC, j.run_at, j.id
            LIMIT @batch::int
            FOR UPDATE SKIP LOCKED
        ) s
    ) c
    ORDER BY c.priority DESC, c.run_at, c.id
    LIMIT @batch::int
))
RETURNING id, topic, payload_version, kernel.jobs.payload_sealed, attempts, releases, max_attempts, timeout_ms, fence, lease_expires_at, run_at, dedup_key, priority, holds,
          (extract(epoch FROM (coalesce(sqlc.narg('now')::timestamptz, now()) - run_at)) * 1000)::bigint AS waited_ms;

-- name: OrganizationNeeds :one
-- What the Organization has to do, from probes of its own indexes: a pending job any server can run, what the pending jobs need that not
-- every server has (one probe for each such thing, and one more), the time the next scheduled job comes due, the time the next lease ends
-- (in milliseconds since the epoch, zero for none).
WITH RECURSIVE found AS (
    (SELECT f.needs AS need FROM kernel.jobs f WHERE f.org_id = @org_id AND f.state = 'pending' AND f.needs IS NOT NULL ORDER BY f.needs LIMIT 1)
    UNION ALL
    SELECT (SELECT g.needs FROM kernel.jobs g WHERE g.org_id = @org_id AND g.state = 'pending' AND g.needs IS NOT NULL AND g.needs > found.need
            ORDER BY g.needs LIMIT 1)
    FROM found WHERE found.need IS NOT NULL
)
SELECT
    EXISTS (SELECT 1 FROM kernel.jobs p WHERE p.org_id = @org_id AND p.state = 'pending' AND p.needs IS NULL) AS has_pending,
    ARRAY(SELECT n.need FROM found n WHERE n.need IS NOT NULL ORDER BY n.need)::int4[] AS needs,
    coalesce((SELECT (extract(epoch FROM min(q.run_at)) * 1000)::bigint FROM kernel.jobs q WHERE q.org_id = @org_id AND q.state = 'scheduled'), 0)::bigint AS next_run_ms,
    coalesce((SELECT (extract(epoch FROM min(l.lease_expires_at)) * 1000)::bigint FROM kernel.jobs l WHERE l.org_id = @org_id AND l.state = 'running'), 0)::bigint AS next_lease_ms;

-- name: SettleOrganization :execrows
-- After a claim, the Organization's row says what it needs next. It is in the round of every server (is_ready) when a job any server can
-- run is pending and a slot is free, and in the round of the servers that have what the others need (needs) when such a job is; at its
-- limit (is_full) it is looked at again when something ends (a completion wakes it) or after the given delay; otherwise it is looked at
-- when a scheduled job comes due or a lease ends. When only jobs that need something wait, it is also looked at by any server after
-- look_ms, for a server of an older build, which knows of no needs; a look that is still to come is not moved. The row is written only when
-- it would change: an Organization that stays in the round is visited again and again and its row is not touched, so no row version is made
-- by a turn.
UPDATE kernel.job_orgs o SET is_ready = @is_ready::bool, is_full = @is_full::bool, needs = sqlc.narg('needs')::int4[], due_at = v.due_at, weight = @weight::int4
FROM (
    SELECT c.organization_id, CASE
        WHEN @is_ready::bool THEN coalesce(sqlc.narg('now')::timestamptz, now())
        ELSE least(sqlc.narg('next_run')::timestamptz, sqlc.narg('next_lease')::timestamptz,
                   CASE WHEN @is_full::bool THEN coalesce(sqlc.narg('now')::timestamptz, now()) + interval '1 millisecond' * @recheck_ms::bigint END,
                   CASE WHEN sqlc.narg('needs')::int4[] IS NULL THEN NULL
                        WHEN NOT c.is_ready AND c.due_at > coalesce(sqlc.narg('now')::timestamptz, now())
                         AND c.due_at <= coalesce(sqlc.narg('now')::timestamptz, now()) + interval '1 millisecond' * @look_ms::bigint THEN c.due_at
                        ELSE coalesce(sqlc.narg('now')::timestamptz, now()) + interval '1 millisecond' * @look_ms::bigint END)
    END AS due_at
    FROM kernel.job_orgs c WHERE c.organization_id = @org_id
) v
WHERE o.organization_id = @org_id AND v.organization_id = o.organization_id
  AND (o.is_ready IS DISTINCT FROM @is_ready::bool OR o.is_full IS DISTINCT FROM @is_full::bool OR o.needs IS DISTINCT FROM sqlc.narg('needs')::int4[]
    OR o.weight IS DISTINCT FROM @weight::int4 OR (NOT @is_ready::bool AND o.due_at IS DISTINCT FROM v.due_at));

-- name: DropIdleOrganization :exec
-- The Organization has no job left to do: its row goes. It checks again, in the one statement, that nothing is waiting.
DELETE FROM kernel.job_orgs o
WHERE o.organization_id = @org_id
  AND NOT EXISTS (SELECT 1 FROM kernel.jobs j WHERE j.org_id = @org_id AND j.state = 'pending')
  AND NOT EXISTS (SELECT 1 FROM kernel.jobs j WHERE j.org_id = @org_id AND j.state = 'scheduled')
  AND NOT EXISTS (SELECT 1 FROM kernel.jobs j WHERE j.org_id = @org_id AND j.state = 'running');

-- name: CompleteJob :execrows
-- The job is done and gone. Nothing happens unless the lease is still this worker's: the same fence, still running.
DELETE FROM kernel.jobs WHERE org_id = @org_id AND id = @id AND fence = @fence AND state = 'running';

-- name: FailJob :one
-- A job that goes back to waiting gives up its deduplication key when another job of its Organization, kind and key already waits: the index
-- of waiting keys admits one, and a job that kept its key would break it (and, in a visit, stop the Organization's queue).
-- A failed attempt: another try after the delay, or failed for good when none is left. The error text is cut to what the table keeps
-- (2000 characters) and sealed by the caller.
UPDATE kernel.jobs SET
    state = CASE WHEN attempts >= max_attempts THEN 'failed' ELSE 'scheduled' END,
    dedup_key = CASE WHEN dedup_key IS NOT NULL AND EXISTS (
        SELECT 1 FROM kernel.jobs w WHERE w.org_id = kernel.jobs.org_id AND w.topic = kernel.jobs.topic AND w.dedup_key = kernel.jobs.dedup_key
          AND w.state IN ('scheduled', 'pending') AND w.id <> kernel.jobs.id) THEN NULL ELSE dedup_key END,
    run_at = coalesce(sqlc.narg('now')::timestamptz, now()) + interval '1 millisecond' * @delay_ms::bigint,
    last_error_sealed = @last_error_sealed,
    lease_expires_at = NULL, leased_by = NULL,
    updated_at = coalesce(sqlc.narg('now')::timestamptz, now())
WHERE kernel.jobs.org_id = @org_id AND kernel.jobs.id = @id AND kernel.jobs.fence = @fence AND kernel.jobs.state = 'running'
RETURNING state, run_at;

-- name: ParkJob :execrows
-- A job this server cannot run (a kind or a version it does not know) waits for a person or a server that can.
UPDATE kernel.jobs SET state = 'parked', park_reason = substring(@park_reason::text from 1 for 500), lease_expires_at = NULL, leased_by = NULL,
    updated_at = coalesce(sqlc.narg('now')::timestamptz, now())
WHERE org_id = @org_id AND id = @id AND fence = @fence AND state = 'running';

-- name: ExtendLease :execrows
-- The heartbeat: the lease ends later, and only if it is still this worker's.
UPDATE kernel.jobs SET
    lease_expires_at = coalesce(sqlc.narg('now')::timestamptz, now()) + interval '1 millisecond' * @lease_ms::bigint,
    updated_at = coalesce(sqlc.narg('now')::timestamptz, now())
WHERE org_id = @org_id AND id = @id AND fence = @fence AND state = 'running';

-- name: ReleaseJob :execrows
-- A job that goes back to waiting gives up its deduplication key when another job of its Organization, kind and key already waits: the index
-- of waiting keys admits one, and a job that kept its key would break it (and, in a visit, stop the Organization's queue).
-- A server that stops hands back what it was running: pending again, and the attempt it began does not count.
UPDATE kernel.jobs SET state = 'pending', attempts = greatest(attempts - 1, 0), lease_expires_at = NULL, leased_by = NULL,
    dedup_key = CASE WHEN dedup_key IS NOT NULL AND EXISTS (
        SELECT 1 FROM kernel.jobs w WHERE w.org_id = kernel.jobs.org_id AND w.topic = kernel.jobs.topic AND w.dedup_key = kernel.jobs.dedup_key
          AND w.state IN ('scheduled', 'pending') AND w.id <> kernel.jobs.id) THEN NULL ELSE dedup_key END,
    updated_at = coalesce(sqlc.narg('now')::timestamptz, now())
WHERE kernel.jobs.org_id = @org_id AND kernel.jobs.id = @id AND kernel.jobs.fence = @fence AND kernel.jobs.state = 'running';

-- name: DeferJob :execrows
-- A job that goes back to waiting gives up its deduplication key when another job of its Organization, kind and key already waits: the index
-- of waiting keys admits one, and a job that kept its key would break it (and, in a visit, stop the Organization's queue).
-- A server that does not know the kind or the version of the payload hands the job back for another server to take, after the
-- delay (a rolling deploy has servers of two builds side by side): the attempt it began does not count, and the hand-backs are
-- counted so that a job nobody can run is parked in the end.
UPDATE kernel.jobs SET state = 'scheduled', attempts = greatest(attempts - 1, 0), releases = releases + 1,
    dedup_key = CASE WHEN dedup_key IS NOT NULL AND EXISTS (
        SELECT 1 FROM kernel.jobs w WHERE w.org_id = kernel.jobs.org_id AND w.topic = kernel.jobs.topic AND w.dedup_key = kernel.jobs.dedup_key
          AND w.state IN ('scheduled', 'pending') AND w.id <> kernel.jobs.id) THEN NULL ELSE dedup_key END,
    run_at = coalesce(sqlc.narg('now')::timestamptz, now()) + interval '1 millisecond' * @delay_ms::bigint,
    last_error_sealed = @last_error_sealed, lease_expires_at = NULL, leased_by = NULL,
    updated_at = coalesce(sqlc.narg('now')::timestamptz, now())
WHERE kernel.jobs.org_id = @org_id AND kernel.jobs.id = @id AND kernel.jobs.fence = @fence AND kernel.jobs.state = 'running';

-- name: NeedJob :execrows
-- A job that goes back to waiting gives up its deduplication key when another job of its Organization, kind and key already waits: the index
-- of waiting keys admits one, and a job that kept its key would break it (and, in a visit, stop the Organization's queue).
-- A claimed job that needs what this server does not have, and that did not say so (a server of an older build made it), says it from now
-- on and is ready for a server that has it: the attempt it began does not count, nor does it count as handed back.
UPDATE kernel.jobs SET state = 'pending', needs = nullif(@needs::int4, 0), attempts = greatest(attempts - 1, 0), lease_expires_at = NULL, leased_by = NULL,
    dedup_key = CASE WHEN dedup_key IS NOT NULL AND EXISTS (
        SELECT 1 FROM kernel.jobs w WHERE w.org_id = kernel.jobs.org_id AND w.topic = kernel.jobs.topic AND w.dedup_key = kernel.jobs.dedup_key
          AND w.state IN ('scheduled', 'pending') AND w.id <> kernel.jobs.id) THEN NULL ELSE dedup_key END,
    updated_at = coalesce(sqlc.narg('now')::timestamptz, now())
WHERE kernel.jobs.org_id = @org_id AND kernel.jobs.id = @id AND kernel.jobs.fence = @fence AND kernel.jobs.state = 'running';

-- name: HoldJob :execrows
-- A job that goes back to waiting gives up its deduplication key when another job of its Organization, kind and key already waits: the index
-- of waiting keys admits one, and a job that kept its key would break it (and, in a visit, stop the Organization's queue).
-- A claimed job whose payload this server cannot open now, for a cause that is not the job's (the key service is down or refuses,
-- or a key was rotated a moment ago on another server), waits and is claimed again: the attempt it began does not count, nor does
-- it count as handed back. The caller gives the wait (it doubles with each hold); the holds, the time of the first and the cause
-- (a fixed word) are kept for a person to see.
UPDATE kernel.jobs SET state = 'scheduled', attempts = greatest(attempts - 1, 0),
    dedup_key = CASE WHEN dedup_key IS NOT NULL AND EXISTS (
        SELECT 1 FROM kernel.jobs w WHERE w.org_id = kernel.jobs.org_id AND w.topic = kernel.jobs.topic AND w.dedup_key = kernel.jobs.dedup_key
          AND w.state IN ('scheduled', 'pending') AND w.id <> kernel.jobs.id) THEN NULL ELSE dedup_key END,
    run_at = coalesce(sqlc.narg('now')::timestamptz, now())
        + interval '1 millisecond' * @delay_ms::bigint,
    holds = holds + 1,
    first_held_at = coalesce(first_held_at, coalesce(sqlc.narg('now')::timestamptz, now())),
    hold_reason = substring(@hold_reason::text from 1 for 50),
    lease_expires_at = NULL, leased_by = NULL,
    updated_at = coalesce(sqlc.narg('now')::timestamptz, now())
WHERE kernel.jobs.org_id = @org_id AND kernel.jobs.id = @id AND kernel.jobs.fence = @fence AND kernel.jobs.state = 'running';

-- name: ClearHold :execrows
-- A held job whose payload opened at last is held no more.
UPDATE kernel.jobs SET holds = 0, first_held_at = NULL, hold_reason = NULL
WHERE org_id = @org_id AND id = @id AND fence = @fence AND state = 'running';

-- name: CheckFence :one
-- Is the lease still this worker's? The same fence, still running, not ended. The row is locked against a claim (a claim takes
-- it FOR UPDATE, which this lock refuses) until the transaction ends, while the heartbeat (which changes no key) goes on.
SELECT fence FROM kernel.jobs
WHERE org_id = @org_id AND id = @id AND fence = @fence AND state = 'running'
  AND lease_expires_at > coalesce(sqlc.narg('now')::timestamptz, now())
FOR KEY SHARE;

-- name: RetryJob :execrows
-- A person puts a failed or parked job back: pending, with its attempts again. Like a job that goes back to waiting, it gives up its deduplication
-- key when another job of its Organization, kind and key already waits.
UPDATE kernel.jobs SET state = 'pending', attempts = 0, last_error_sealed = NULL, park_reason = NULL,
    dedup_key = CASE WHEN dedup_key IS NOT NULL AND EXISTS (
        SELECT 1 FROM kernel.jobs w WHERE w.org_id = kernel.jobs.org_id AND w.topic = kernel.jobs.topic AND w.dedup_key = kernel.jobs.dedup_key
          AND w.state IN ('scheduled', 'pending') AND w.id <> kernel.jobs.id) THEN NULL ELSE dedup_key END,
    run_at = coalesce(sqlc.narg('now')::timestamptz, now()), updated_at = coalesce(sqlc.narg('now')::timestamptz, now())
WHERE kernel.jobs.org_id = @org_id AND kernel.jobs.id = @id AND kernel.jobs.state IN ('failed', 'parked');

-- name: ListParkedOfKinds :many
-- The jobs of the Organization of one of the kinds given that were parked for a reason that starts with the words given, oldest first.
SELECT id FROM kernel.jobs
WHERE org_id = @org_id AND state = 'parked' AND topic = ANY(@topics::text[]) AND starts_with(park_reason, @reason::text)
ORDER BY id LIMIT @row_limit;

-- name: CancelJob :execrows
-- A job that has not started is removed; one that has is left to finish.
DELETE FROM kernel.jobs WHERE org_id = @org_id AND id = @id AND state IN ('scheduled', 'pending');

-- name: CancelScheduled :execrows
-- The waiting job of a per-Organization schedule is removed.
DELETE FROM kernel.jobs WHERE org_id = @org_id AND topic = @topic AND dedup_key = @dedup_key AND state IN ('scheduled', 'pending');

-- name: ListStuck :many
-- The failed and parked jobs of the Organization, and those held back, after the given id, in id order.
SELECT id, topic, state, attempts, last_error_sealed, park_reason, holds, first_held_at, hold_reason, updated_at FROM kernel.jobs
WHERE org_id = @org_id AND (state IN ('failed', 'parked') OR holds > 0) AND id > @after_id::uuid
ORDER BY id
LIMIT @page_size::int;

-- name: OrganizationStats :one
-- How many jobs of the Organization are in each state, and how long the oldest ready one has waited.
SELECT
    count(*) FILTER (WHERE state = 'scheduled')::bigint AS scheduled,
    count(*) FILTER (WHERE state = 'pending')::bigint AS pending,
    count(*) FILTER (WHERE state = 'running')::bigint AS running,
    count(*) FILTER (WHERE state = 'failed')::bigint AS failed,
    count(*) FILTER (WHERE state = 'parked')::bigint AS parked,
    count(*) FILTER (WHERE holds > 0 AND state IN ('scheduled', 'pending'))::bigint AS held,
    coalesce((extract(epoch FROM (coalesce(sqlc.narg('now')::timestamptz, now()) - min(run_at) FILTER (WHERE state = 'pending'))) * 1000)::bigint, 0)::bigint AS oldest_ready_ms
FROM kernel.jobs WHERE org_id = @org_id;

-- name: EnsureCounts :exec
-- The Organization's row of counts exists, so that a fold has a row to lock.
INSERT INTO kernel.job_counts (organization_id) VALUES (@org_id) ON CONFLICT (organization_id) DO NOTHING;

-- name: LockCountsRow :one
-- The Organization's row of counts, locked for a fold. A row that another fold holds comes back as none: that fold does the work.
SELECT scheduled, pending, running, failed, parked,
       coalesce(oldest_ready_at, 'epoch'::timestamptz)::timestamptz AS oldest_ready_at, (oldest_ready_at IS NOT NULL)::bool AS has_oldest
FROM kernel.job_counts WHERE organization_id = @org_id FOR UPDATE SKIP LOCKED;

-- name: SumChanges :one
-- What the changes of the Organization's counts add up to, and the earliest ready time that joined and that left.
SELECT coalesce(sum(scheduled), 0)::bigint AS scheduled, coalesce(sum(pending), 0)::bigint AS pending, coalesce(sum(running), 0)::bigint AS running,
       coalesce(sum(failed), 0)::bigint AS failed, coalesce(sum(parked), 0)::bigint AS parked,
       coalesce(min(joined_oldest_at), 'epoch'::timestamptz)::timestamptz AS joined_oldest_at, (count(joined_oldest_at) > 0)::bool AS has_joined,
       coalesce(min(left_oldest_at), 'epoch'::timestamptz)::timestamptz AS left_oldest_at, (count(left_oldest_at) > 0)::bool AS has_left
FROM kernel.job_count_changes WHERE organization_id = @org_id;

-- name: DeleteChanges :exec
-- The changes that were added up are removed: in the transaction that added them up, which sees one snapshot, these are the same rows,
-- and a change added since stays.
DELETE FROM kernel.job_count_changes WHERE organization_id = @org_id;

-- name: ApplyCounts :exec
-- The sum of the changes is added to the Organization's row of counts, and the time of its oldest ready job is set.
UPDATE kernel.job_counts SET
    scheduled = scheduled + @scheduled::bigint, pending = pending + @pending::bigint, running = running + @running::bigint,
    failed = failed + @failed::bigint, parked = parked + @parked::bigint, oldest_ready_at = sqlc.narg('oldest')::timestamptz
WHERE organization_id = @org_id;

-- name: OldestPending :one
-- When the Organization's oldest ready job was due, and whether it has one: one pass over the ready entries of the claim's two indexes (the
-- ready jobs have no index of their own by time, which would tempt the planner to sort all of them for every claim); asked only
-- when the job that was the oldest has left, by a fold, not by a claim.
SELECT coalesce(min(run_at), 'epoch'::timestamptz)::timestamptz AS oldest, (count(*) > 0)::bool AS found FROM (
    SELECT a.run_at FROM kernel.jobs a WHERE a.org_id = @org_id AND a.state = 'pending' AND a.needs IS NULL
    UNION ALL
    SELECT b.run_at FROM kernel.jobs b WHERE b.org_id = @org_id AND b.state = 'pending' AND b.needs IS NOT NULL
) AS ready;

-- name: DropEmptyCounts :exec
-- An Organization with no jobs has no row of counts.
DELETE FROM kernel.job_counts WHERE organization_id = @org_id AND scheduled + pending + running + failed + parked = 0;
