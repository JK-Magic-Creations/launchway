-- The statements that run bound to no Organization: the claim path's walk over the table of Organizations with work, the
-- schedules of the cell and its singletons. None of them reads or writes a row of the jobs table (the wall shows an unbound
-- transaction none); they read and write the global tables only. "Now" is the database's clock unless the caller passes a time.

-- name: HasWork :one
-- Is there anyone to serve? Two probes of two indexes, one row each, and nothing written: an idle cell asks this and no more.
SELECT (
    (SELECT r.organization_id FROM kernel.job_orgs r WHERE r.is_ready ORDER BY r.organization_id LIMIT 1) IS NOT NULL
    OR (SELECT d.organization_id FROM kernel.job_orgs d WHERE NOT d.is_ready AND d.due_at <= coalesce(sqlc.narg('now')::timestamptz, now()) ORDER BY d.due_at LIMIT 1) IS NOT NULL
)::bool AS has_work;

-- name: HasDue :one
-- Is any Organization waiting for a time that has come? One probe of one index, nothing written.
SELECT ((SELECT d.organization_id FROM kernel.job_orgs d WHERE NOT d.is_ready AND d.due_at <= coalesce(sqlc.narg('now')::timestamptz, now()) ORDER BY d.due_at LIMIT 1) IS NOT NULL)::bool AS due;

-- name: PromoteDueOrganizations :execrows
-- Organizations whose time has come (a scheduled job is due, a lease ended, a wait is over) join the round. A batch, soonest first.
-- The batch is found first, as a list, and the update reads those rows by key: written as a join the planner may read the whole table
-- of the round and hash it, which at a few thousand rows it prefers whatever the statistics say.
UPDATE kernel.job_orgs SET is_ready = true, is_full = false
WHERE organization_id = ANY (ARRAY(
    SELECT d.organization_id FROM kernel.job_orgs d
    WHERE NOT d.is_ready AND d.due_at <= coalesce(sqlc.narg('now')::timestamptz, now())
    ORDER BY d.due_at
    LIMIT @batch_size::int
    FOR UPDATE SKIP LOCKED
));

-- name: NextOrganizations :many
-- The next Organizations of the round after the one a server stopped at, in the order of their ids, among the share of the round the
-- server owns: with parts servers alive, the server whose place is part takes the Organizations whose id names it (the low byte of
-- the id, a random one, modulo parts), so two servers do not visit the same Organization at once; one server (parts one) takes all.
-- Nothing is written, so a turn costs the table no new row version however many turns are taken. The batch is a constant in the
-- statement, so the planner walks the index from the place asked for and stops after eight rows of the share.
SELECT r.organization_id, r.weight FROM kernel.job_orgs r
WHERE r.is_ready AND r.organization_id > @after::uuid AND (position(substring(r.organization_id::text from 36 for 1) in '0123456789abcdef') - 1) % @parts::int = @part::int
ORDER BY r.organization_id
LIMIT 8;

-- name: FirstOrganizations :many
-- The first Organizations of the share: where a server starts again after the last one.
SELECT r.organization_id, r.weight FROM kernel.job_orgs r
WHERE r.is_ready AND (position(substring(r.organization_id::text from 36 for 1) in '0123456789abcdef') - 1) % @parts::int = @part::int
ORDER BY r.organization_id
LIMIT 8;

-- name: NextNeeding :many
-- NextOrganizations for the Organizations whose ready jobs need something the server has, whichever server may run the rest: read from the
-- index of the Organizations that have such jobs, so a server that has nothing special never reads them.
SELECT r.organization_id, r.weight FROM kernel.job_orgs r
WHERE r.needs IS NOT NULL AND r.needs && @has::int4[] AND r.organization_id > @after::uuid
  AND (position(substring(r.organization_id::text from 36 for 1) in '0123456789abcdef') - 1) % @parts::int = @part::int
ORDER BY r.organization_id
LIMIT 8;

-- name: AnyNeeding :one
-- Has any Organization ready jobs that need something the server has? One probe of the index of the Organizations that have such jobs, nothing
-- written. The order is what holds the planner to that index: without it a table with no statistics is read from beginning to end.
SELECT ((SELECT r.organization_id FROM kernel.job_orgs r WHERE r.needs IS NOT NULL AND r.needs && @has::int4[] ORDER BY r.organization_id LIMIT 1) IS NOT NULL)::bool AS found;

-- name: ListNeedWakes :many
-- The next Organizations with a wake for a job that needs something the server has, after the given one, in the order of the ids: at most
-- 256 rows of the index of such wakes. An Organization with many may be named more than once. Nothing is locked.
SELECT w.organization_id FROM kernel.job_wakes w
WHERE w.needs IS NOT NULL AND w.needs = ANY (@has::int4[]) AND w.organization_id > @after::uuid
ORDER BY w.organization_id LIMIT 256;

-- name: WaitingNeeds :many
-- What ready jobs need that not every server has, and how many Organizations have such jobs, of the first 10,000 that have any.
SELECT n.need::int4 AS need, count(*)::bigint AS organizations FROM (
    SELECT r.needs FROM kernel.job_orgs r WHERE r.needs IS NOT NULL ORDER BY r.organization_id LIMIT 10000
) w, unnest(w.needs) AS n (need)
GROUP BY n.need ORDER BY n.need;

-- name: ListWoken :many
-- The next wakes of one bucket (the last hex digit of the Organization's id) after the given Organization, in the order of the ids,
-- read from the index of the bucket: at most 256 rows are read, whatever the number of wakes waiting, and no row of another bucket.
-- An Organization with many wakes may be named more than once. Nothing is locked.
SELECT w.organization_id FROM kernel.job_wakes w
WHERE (position(substring(w.organization_id::text from 36 for 1) in '0123456789abcdef') - 1) = @bucket::int AND w.organization_id > @after::uuid
ORDER BY w.organization_id LIMIT 256;

-- name: StaleWoken :many
-- The Organizations that have wakes, of any bucket, in the order of their ids after the given one, 256 at a time, each with whether its
-- oldest wake came due longer ago than the given time (is_stale): what a server takes on when the server whose buckets they are is
-- busy, gone or not yet known to be. It is a walk with one probe of an index for each Organization (the next Organization after the
-- last, with its oldest wake), so an Organization with a million wakes costs one probe, and one whose row is held is passed at once.
WITH RECURSIVE walk (organization_id, due_at, n) AS (
    (SELECT w.organization_id, w.due_at, 1 FROM kernel.job_wakes w WHERE w.organization_id > @after::uuid
     ORDER BY w.organization_id, w.due_at LIMIT 1)
    UNION ALL
    SELECT nx.organization_id, nx.due_at, walk.n + 1 FROM walk,
    LATERAL (SELECT w.organization_id, w.due_at FROM kernel.job_wakes w WHERE w.organization_id > walk.organization_id
             ORDER BY w.organization_id, w.due_at LIMIT 1) nx
    WHERE walk.n < 256
)
SELECT walk.organization_id, (walk.due_at < coalesce(sqlc.narg('now')::timestamptz, now()) - interval '1 millisecond' * @older_ms::bigint)::bool AS is_stale FROM walk;

-- name: WakeBacklog :one
-- How many wakes wait, counted no higher than the cap.
SELECT (SELECT count(*) FROM (SELECT 1 FROM kernel.job_wakes LIMIT @cap::int) c)::bigint AS rows;

-- name: ForgetWakes :exec
DELETE FROM kernel.job_wakes WHERE organization_id = @organization_id;

-- name: RegisterServer :exec
-- The server is alive: its row says so, with the time, whether every one of its workers has been busy for a while (is_saturated) and what it
-- has that a job may need.
INSERT INTO kernel.job_servers (id, name, seen_at, is_saturated, has)
VALUES (@id::uuid, @name::text, coalesce(sqlc.narg('now')::timestamptz, now()), @is_saturated::bool, @has::int4[])
ON CONFLICT (name) DO UPDATE SET seen_at = excluded.seen_at, is_saturated = excluded.is_saturated, has = excluded.has;

-- name: LiveServers :many
-- The servers seen within the given time, by name, whether each is saturated, what it has, and whether it is of a build that does not say.
SELECT name, is_saturated, coalesce(has, '{}')::int4[] AS has, (has IS NULL)::bool AS is_silent FROM kernel.job_servers WHERE seen_at > coalesce(sqlc.narg('now')::timestamptz, now()) - interval '1 millisecond' * @within_ms::bigint ORDER BY name;

-- name: ForgetServer :exec
-- A server that stops takes its row away.
DELETE FROM kernel.job_servers WHERE name = @name;

-- name: ChangesBacklog :one
-- How many changes of the counts wait to be folded, counted no higher than the cap, and how long the oldest has waited, in milliseconds
-- (zero for none): the first entry of the index by time.
SELECT (SELECT count(*) FROM (SELECT 1 FROM kernel.job_count_changes LIMIT @cap::int) c)::bigint AS rows,
       coalesce((SELECT (extract(epoch FROM (now() - min(o.changed_at))) * 1000)::bigint FROM kernel.job_count_changes o), 0)::bigint AS oldest_ms;

-- name: HoldOrganization :exec
-- The Organization is suspended: it leaves the round and is looked at again after the given delay.
UPDATE kernel.job_orgs SET is_ready = false, is_full = false, needs = NULL,
    due_at = coalesce(sqlc.narg('now')::timestamptz, now()) + interval '1 millisecond' * @delay_ms::bigint
WHERE organization_id = @organization_id;

-- name: ForgetOrganization :exec
-- The Organization is being deleted, or is gone: no more turns. Its jobs are swept with the rest of its rows.
DELETE FROM kernel.job_orgs WHERE organization_id = @organization_id;

-- name: Gauges :one
-- What the round holds, for a dashboard: Organizations in the round, waiting for a time, at their limit, and how long the
-- longest-due one has been waiting.
SELECT
    count(*) FILTER (WHERE is_ready)::bigint AS ready,
    count(*) FILTER (WHERE NOT is_ready AND NOT is_full)::bigint AS waiting,
    count(*) FILTER (WHERE is_full)::bigint AS full,
    coalesce((extract(epoch FROM (coalesce(sqlc.narg('now')::timestamptz, now()) - min(due_at) FILTER (WHERE due_at <= coalesce(sqlc.narg('now')::timestamptz, now())))) * 1000)::bigint, 0)::bigint AS longest_due_ms
FROM kernel.job_orgs;

-- name: RegisterSchedule :exec
-- A schedule of the cell, as a server starts: new, it first fires one period from now; known, only its period is brought up to
-- date, and its place in time stays, so every server agrees on when it fires.
INSERT INTO kernel.job_schedules (id, name, period_ms, next_at)
VALUES (@id::uuid, @name::text, @period_ms::bigint, coalesce(sqlc.narg('now')::timestamptz, now()) + interval '1 millisecond' * @period_ms::bigint)
ON CONFLICT (name) DO UPDATE SET period_ms = excluded.period_ms;

-- name: SchedulesDue :one
-- Is any schedule due, other than those left to other servers? One probe of one index.
SELECT EXISTS (SELECT 1 FROM kernel.job_schedules WHERE next_at <= coalesce(sqlc.narg('now')::timestamptz, now()) AND name <> ALL (@leave::text[])) AS due;

-- name: FireSchedules :many
-- Fires the schedules that are due: one UPDATE, so of any number of servers asking at once each schedule is handed to one. The
-- next time is the first whole period after now (a period missed is not run again, it is recorded). A schedule whose last
-- run is still going is not fired again. Lateness beyond the grace is recorded with its reason: the previous run ending after
-- the time this one was due means the queue was backed up, otherwise no server was there to fire it. Those named in leave are left to
-- other servers.
UPDATE kernel.job_schedules SET
    fence = fence + 1,
    last_fired_at = coalesce(sqlc.narg('now')::timestamptz, now()),
    fired_by = @fired_by::text,
    running_until_at = coalesce(sqlc.narg('now')::timestamptz, now()) + interval '1 millisecond' * greatest(@run_limit_ms::bigint, period_ms * 3),
    late_ms = (extract(epoch FROM (coalesce(sqlc.narg('now')::timestamptz, now()) - next_at)) * 1000)::bigint,
    missed_periods = floor((extract(epoch FROM (coalesce(sqlc.narg('now')::timestamptz, now()) - next_at)) * 1000) / period_ms)::int4,
    late_reason = CASE
        WHEN (extract(epoch FROM (coalesce(sqlc.narg('now')::timestamptz, now()) - next_at)) * 1000) <= @grace_ms::bigint THEN NULL
        WHEN last_finished_at >= next_at THEN 'queue_backed_up'
        ELSE 'server_down'
    END,
    next_at = next_at + interval '1 millisecond' * ((floor((extract(epoch FROM (coalesce(sqlc.narg('now')::timestamptz, now()) - next_at)) * 1000) / period_ms) + 1) * period_ms)
WHERE id IN (
    SELECT d.id FROM kernel.job_schedules d
    WHERE d.next_at <= coalesce(sqlc.narg('now')::timestamptz, now()) AND d.name <> ALL (@leave::text[])
      AND (d.running_until_at IS NULL OR d.running_until_at <= coalesce(sqlc.narg('now')::timestamptz, now()))
    ORDER BY d.next_at
    LIMIT @batch_size::int
    FOR UPDATE SKIP LOCKED
)
RETURNING name, fence, late_ms, missed_periods, late_reason;

-- name: FinishSchedule :exec
-- The run ended: the schedule is no longer running (a later late start is not the queue's fault).
UPDATE kernel.job_schedules SET running_until_at = NULL, last_finished_at = coalesce(sqlc.narg('now')::timestamptz, now()) WHERE name = @name AND fence = @fence;

-- name: CheckSchedule :one
-- Is this still the run the database handed out? The same fence, locked against a later firing of a new run being taken for it.
SELECT fence FROM kernel.job_schedules WHERE name = @name AND fence = @fence FOR KEY SHARE;

-- name: SingletonHeld :one
-- Does another holder have the singleton, with a lease that has not ended? Nothing written.
SELECT EXISTS (
    SELECT 1 FROM kernel.job_singletons
    WHERE name = @name AND holder <> @holder AND lease_expires_at > coalesce(sqlc.narg('now')::timestamptz, now())
) AS held;

-- name: RenewSingleton :execrows
-- The holder that has the singleton, with a lease that has not ended, extends it. It changes no key and takes no lock a writer
-- under the fence holds, so a renewal never waits for the run it keeps alive.
UPDATE kernel.job_singletons SET lease_expires_at = coalesce(sqlc.narg('now')::timestamptz, now()) + interval '1 millisecond' * @lease_ms::bigint
WHERE name = @name AND holder = @holder AND fence = @fence AND lease_expires_at > coalesce(sqlc.narg('now')::timestamptz, now());

-- name: LockSingleton :one
-- Before a takeover: the row, locked against every writer that holds the fence (FOR UPDATE refuses their FOR KEY SHARE until their
-- transaction ends), so the old holder either finishes its write first or finds the fence gone. No row when nobody ever held it.
SELECT fence FROM kernel.job_singletons WHERE name = @name FOR UPDATE;

-- name: AcquireSingleton :one
-- Takes the singleton, or renews it for the holder that has it; no row comes back when another holds it with a lease that has not
-- ended. The fence grows each time the holder changes, and when the lease had ended even for the same holder (the work it
-- began may still be running somewhere, and must lose).
INSERT INTO kernel.job_singletons (id, name, holder, fence, lease_expires_at)
VALUES (@id::uuid, @name::text, @holder::text, 1, coalesce(sqlc.narg('now')::timestamptz, now()) + interval '1 millisecond' * @lease_ms::bigint)
ON CONFLICT (name) DO UPDATE SET
    holder = excluded.holder,
    fence = CASE WHEN job_singletons.holder = excluded.holder AND job_singletons.lease_expires_at > coalesce(sqlc.narg('now')::timestamptz, now())
                 THEN job_singletons.fence ELSE job_singletons.fence + 1 END,
    lease_expires_at = excluded.lease_expires_at
WHERE job_singletons.holder = excluded.holder OR job_singletons.lease_expires_at <= coalesce(sqlc.narg('now')::timestamptz, now())
RETURNING fence;

-- name: ReleaseSingleton :exec
-- The holder lets go (a server that stops): the lease ends now, so another may take it at once.
UPDATE kernel.job_singletons SET lease_expires_at = coalesce(sqlc.narg('now')::timestamptz, now())
WHERE name = @name AND holder = @holder AND fence = @fence;

-- name: CheckSingleton :one
-- Is this still the holder's lease? The same fence, not ended, locked until the transaction ends.
SELECT fence FROM kernel.job_singletons
WHERE name = @name AND fence = @fence AND lease_expires_at > coalesce(sqlc.narg('now')::timestamptz, now())
FOR KEY SHARE;

-- name: CountRound :one
-- How many Organizations are in the round. A reading for the tests and for an operator: it counts, so it is not for a hot path.
SELECT count(*) FROM kernel.job_orgs;

-- name: OperatorView :one
-- The whole cell's jobs by state: the counts each Organization has folded, and the changes not yet folded, added up; and how long the
-- oldest ready job has been ready, as of the last fold (none: nothing). The jobs themselves are not read.
WITH folded AS (
    SELECT coalesce(sum(scheduled), 0) AS scheduled, coalesce(sum(pending), 0) AS pending, coalesce(sum(running), 0) AS running,
           coalesce(sum(failed), 0) AS failed, coalesce(sum(parked), 0) AS parked, count(*) AS organizations, min(oldest_ready_at) AS oldest
    FROM kernel.job_counts
), unfolded AS (
    SELECT coalesce(sum(scheduled), 0) AS scheduled, coalesce(sum(pending), 0) AS pending, coalesce(sum(running), 0) AS running,
           coalesce(sum(failed), 0) AS failed, coalesce(sum(parked), 0) AS parked
    FROM kernel.job_count_changes
)
SELECT (f.scheduled + u.scheduled)::bigint AS scheduled, (f.pending + u.pending)::bigint AS pending, (f.running + u.running)::bigint AS running,
       (f.failed + u.failed)::bigint AS failed, (f.parked + u.parked)::bigint AS parked, f.organizations::bigint AS organizations,
       coalesce((extract(epoch FROM (coalesce(sqlc.narg('now')::timestamptz, now()) - f.oldest)) * 1000)::bigint, 0)::bigint AS oldest_ready_ms
FROM folded f, unfolded u;

-- name: OrganizationsWithParked :many
-- The Organizations whose folded counts say they have a parked job, after an Organization, in the order of their ids. The counts of the
-- cell are walked once by the pages of one run together.
SELECT organization_id FROM kernel.job_counts WHERE organization_id > @after::uuid AND parked > 0 ORDER BY organization_id LIMIT @row_limit;

-- name: ChangedOrganizations :many
-- The next changes of the counts of one bucket (the last hex digit of the Organization's id) after the given Organization, in the order
-- of the ids, read from the index of the bucket: at most 512 rows are read and no row of another bucket. An Organization with many
-- changes may be named more than once.
SELECT c.organization_id FROM kernel.job_count_changes c
WHERE (position(substring(c.organization_id::text from 36 for 1) in '0123456789abcdef') - 1) = @bucket::int AND c.organization_id > @after::uuid
ORDER BY c.organization_id LIMIT 512;

-- name: ForgetCounts :exec
-- The Organization is gone with its jobs: its counts and changes go too.
DELETE FROM kernel.job_counts WHERE organization_id = @organization_id;

-- name: ForgetChanges :exec
DELETE FROM kernel.job_count_changes WHERE organization_id = @organization_id;

-- name: OrganizationCounts :one
-- One Organization's jobs by state, as the counts add up for it (its folded row and the changes not yet folded), and how long its
-- oldest ready job had waited at its last fold (zero for none).
SELECT
    ((SELECT coalesce(sum(b.scheduled), 0) FROM kernel.job_counts b WHERE b.organization_id = @org_id) + (SELECT coalesce(sum(c.scheduled), 0) FROM kernel.job_count_changes c WHERE c.organization_id = @org_id))::bigint AS scheduled,
    ((SELECT coalesce(sum(b.pending), 0) FROM kernel.job_counts b WHERE b.organization_id = @org_id) + (SELECT coalesce(sum(c.pending), 0) FROM kernel.job_count_changes c WHERE c.organization_id = @org_id))::bigint AS pending,
    ((SELECT coalesce(sum(b.running), 0) FROM kernel.job_counts b WHERE b.organization_id = @org_id) + (SELECT coalesce(sum(c.running), 0) FROM kernel.job_count_changes c WHERE c.organization_id = @org_id))::bigint AS running,
    ((SELECT coalesce(sum(b.failed), 0) FROM kernel.job_counts b WHERE b.organization_id = @org_id) + (SELECT coalesce(sum(c.failed), 0) FROM kernel.job_count_changes c WHERE c.organization_id = @org_id))::bigint AS failed,
    ((SELECT coalesce(sum(b.parked), 0) FROM kernel.job_counts b WHERE b.organization_id = @org_id) + (SELECT coalesce(sum(c.parked), 0) FROM kernel.job_count_changes c WHERE c.organization_id = @org_id))::bigint AS parked,
    coalesce((SELECT (extract(epoch FROM (coalesce(sqlc.narg('now')::timestamptz, now()) - b.oldest_ready_at)) * 1000)::bigint FROM kernel.job_counts b WHERE b.organization_id = @org_id), 0)::bigint AS oldest_ready_ms,
    (SELECT count(*) FROM kernel.job_counts b WHERE b.organization_id = @org_id)::bigint AS rows;

-- name: ForgetStaleServers :exec
-- The rows of servers not seen for longer than the given time are removed: a server that was killed leaves its row behind.
DELETE FROM kernel.job_servers WHERE seen_at < coalesce(sqlc.narg('now')::timestamptz, now()) - interval '1 millisecond' * @older_ms::bigint;

-- name: ParkOrganization :exec
-- The Organization is suspended (as this statement sees it: one that has resumed is left as it is, with its wakes): it leaves the round
-- and is looked at again after the given delay, whether or not it had a row; its wakes seen by this statement are removed, since the
-- look after the delay finds what they said. A wake added after the statement began is not seen and stays.
WITH suspended AS (
    SELECT 1 FROM kernel.organizations o WHERE o.id = @organization_id::uuid AND o.state = 'suspended'
), parked AS (
    INSERT INTO kernel.job_orgs (organization_id, is_ready, is_full, due_at)
    SELECT @organization_id::uuid, false, false, coalesce(sqlc.narg('now')::timestamptz, now()) + interval '1 millisecond' * @delay_ms::bigint
    WHERE EXISTS (SELECT 1 FROM suspended)
    ON CONFLICT (organization_id) DO UPDATE SET is_ready = false, is_full = false, needs = NULL, due_at = excluded.due_at
    RETURNING 1
)
DELETE FROM kernel.job_wakes WHERE organization_id = @organization_id::uuid AND EXISTS (SELECT 1 FROM parked);

-- name: CountServers :one
-- How many rows of servers the table holds, alive or not.
SELECT count(*) FROM kernel.job_servers;
