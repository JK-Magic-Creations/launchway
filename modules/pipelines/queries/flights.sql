-- name: LockLiveShared :one
-- The live pipeline of an id, held against a change while a Flight is started: a trash or an archive waits for the start, and starts
-- of one pipeline do not wait for each other here (the number's row serializes them).
SELECT * FROM pipelines.pipelines WHERE org_id = @org_id AND id = @id AND state = 'live' FOR SHARE;

-- name: TakeFlightNumber :one
-- The number of the next Flight of a pipeline, taken on the pipeline's counter row: the row is made by the first start and locked by every
-- one after it until the start's transaction ends, so two starts at once take two numbers. No row when there is no such pipeline.
INSERT INTO pipelines.flight_counters (org_id, id, pipeline_id, next_number)
SELECT p.org_id, @id, p.id, 2 FROM pipelines.pipelines p WHERE p.org_id = @org_id AND p.id = @pipeline_id
ON CONFLICT (org_id, pipeline_id) DO UPDATE SET next_number = pipelines.flight_counters.next_number + 1
RETURNING (next_number - 1)::bigint AS number;

-- name: CountOpenFlights :one
-- How many Flights of a pipeline are not final, counted up to most and no further. A Flight a push started that still waits for its
-- definition to be read is not counted: it has not been wanted yet. Nor is one that was canceled and is stopping: it starts nothing more.
SELECT count(*)::bigint AS open FROM (
    SELECT 1 FROM pipelines.flights WHERE org_id = @org_id AND pipeline_id = @pipeline_id AND status IN ('queued', 'running')
        AND NOT (trigger_event IS NOT NULL AND definition_id IS NULL) AND NOT is_cancel_requested LIMIT @most::int
) AS held;

-- name: CountWaitingPushes :one
-- How many Flights that pushes to a repository started wait for their definition to be read, in all the pipelines linked to it, counted
-- up to most and no further.
SELECT count(*)::bigint AS waiting FROM (
    SELECT 1 FROM pipelines.flights f JOIN pipelines.pipelines p ON p.org_id = f.org_id AND p.id = f.pipeline_id
    WHERE f.org_id = @org_id AND p.repository_id = @repository_id AND f.status = 'queued' AND f.trigger_event IS NOT NULL AND f.definition_id IS NULL
    LIMIT @most::int
) AS held;

-- name: LockWaitingPushes :many
-- The Flights of a pipeline that a push to the same ref, or the same pull request, started and that still wait for their definition, locked: a
-- newer push replaces them. lane is the kind of the ref, or for a pull request pull_request, and proposed for a run of its own definition. In the
-- order of their ids, so that two starts for one ref never each hold one the other asks for.
SELECT w.* FROM pipelines.flights w
WHERE w.org_id = @org_id AND w.pipeline_id = @pipeline_id AND w.ref = @ref
    AND @lane::text = CASE WHEN w.event IS DISTINCT FROM 'pull_request' THEN w.trigger_ref_kind WHEN EXISTS (SELECT 1 FROM pipelines.flight_pulls p WHERE p.org_id = w.org_id AND p.flight_id = w.id AND p.is_proposed) THEN 'proposed' ELSE 'pull_request' END
    AND w.status = 'queued' AND w.trigger_event IS NOT NULL AND w.definition_id IS NULL
ORDER BY w.id
FOR UPDATE;

-- name: HasStartedNewerPush :one
-- Whether a push after the one numbered push_order to the same ref of a pipeline, or the same pull request, started a Flight that the definition
-- wanted and nobody canceled, open or ended: the conditions of NewerPushes, for a push that has no Flight yet. lane is as in LockWaitingPushes.
SELECT (EXISTS (
    SELECT 1 FROM pipelines.flights n
    WHERE n.org_id = @org_id AND n.pipeline_id = @pipeline_id AND n.ref = @ref AND n.trigger_push_order > @push_order::bigint
        AND @lane::text = CASE WHEN n.event IS DISTINCT FROM 'pull_request' THEN n.trigger_ref_kind WHEN EXISTS (SELECT 1 FROM pipelines.flight_pulls p WHERE p.org_id = n.org_id AND p.flight_id = n.id AND p.is_proposed) THEN 'proposed' ELSE 'pull_request' END
        AND n.trigger_ref_kind = 'branch' AND n.definition_id IS NOT NULL AND NOT n.is_cancel_requested
)) AS started;

-- name: LockOlderPushes :many
-- The open Flights of the same pipeline and branch, or the same pull request, that a push before the one of the Flight given started, locked, oldest
-- first, at most most of them. One that was canceled and is stopping is left out. Only the rows of o are locked.
SELECT o.* FROM pipelines.flights o
WHERE o.org_id = @org_id AND o.status IN ('queued', 'running') AND NOT o.is_cancel_requested AND o.id IN (
    SELECT f.id FROM pipelines.flights f JOIN pipelines.flights mine ON mine.org_id = f.org_id AND mine.pipeline_id = f.pipeline_id AND mine.ref = f.ref
        AND mine.event IS NOT DISTINCT FROM f.event AND EXISTS (SELECT 1 FROM pipelines.flight_pulls p WHERE p.org_id = mine.org_id AND p.flight_id = mine.id AND p.is_proposed)
            = EXISTS (SELECT 1 FROM pipelines.flight_pulls p WHERE p.org_id = f.org_id AND p.flight_id = f.id AND p.is_proposed)
    WHERE mine.org_id = @org_id AND mine.id = @id AND f.trigger_ref_kind = 'branch' AND f.trigger_push_order < mine.trigger_push_order
        AND f.status IN ('queued', 'running'))
ORDER BY o.trigger_push_order
LIMIT @most::int
FOR UPDATE;

-- name: HasOpenOlderPush :one
-- Whether a step of a Flight of the same pipeline and branch, or the same pull request, that a push before the one of the Flight given started may
-- still run: that Flight has not ended, one that is stopping included, or it ended without the word of a Station that may run a step of it for a
-- while yet.
SELECT (EXISTS (
    SELECT 1 FROM pipelines.flights f JOIN pipelines.flights mine ON mine.org_id = f.org_id AND mine.pipeline_id = f.pipeline_id AND mine.ref = f.ref
        AND mine.event IS NOT DISTINCT FROM f.event AND EXISTS (SELECT 1 FROM pipelines.flight_pulls p WHERE p.org_id = mine.org_id AND p.flight_id = mine.id AND p.is_proposed)
            = EXISTS (SELECT 1 FROM pipelines.flight_pulls p WHERE p.org_id = f.org_id AND p.flight_id = f.id AND p.is_proposed)
    WHERE mine.org_id = @org_id AND mine.id = @id AND f.trigger_ref_kind = 'branch' AND f.trigger_push_order < mine.trigger_push_order
        AND f.status IN ('queued', 'running')
) OR EXISTS (
    SELECT 1 FROM pipelines.step_attempts a JOIN pipelines.flights f ON f.org_id = a.org_id AND f.id = a.flight_id JOIN pipelines.flights mine ON mine.org_id = f.org_id AND mine.pipeline_id = f.pipeline_id AND mine.ref = f.ref
        AND mine.event IS NOT DISTINCT FROM f.event AND EXISTS (SELECT 1 FROM pipelines.flight_pulls p WHERE p.org_id = mine.org_id AND p.flight_id = mine.id AND p.is_proposed)
            = EXISTS (SELECT 1 FROM pipelines.flight_pulls p WHERE p.org_id = f.org_id AND p.flight_id = f.id AND p.is_proposed)
    WHERE a.org_id = @org_id AND a.may_run_until_at > @now::timestamptz
        AND mine.org_id = @org_id AND mine.id = @id AND f.trigger_ref_kind = 'branch' AND f.trigger_push_order < mine.trigger_push_order
))::boolean AS open;

-- name: FlightsWaitingForOlder :many
-- The queued Flights of a pipeline that were planned to wait for older ones and that nobody canceled, at most most of them.
SELECT * FROM pipelines.flights
WHERE org_id = @org_id AND pipeline_id = @pipeline_id AND status = 'queued' AND wait_reason = @wait_reason::text AND NOT is_cancel_requested
ORDER BY number
LIMIT @most::int;

-- name: SetFlightWait :one
-- Why a queued Flight that was planned waits. No row when it no longer waits for the reason given before.
UPDATE pipelines.flights SET wait_reason = @wait_reason::text, version = version + 1
WHERE org_id = @org_id AND id = @id AND status = 'queued' AND wait_reason = @was::text
RETURNING *;

-- name: SetStepHold :one
-- Why a step of an open Flight is held back, or with no reason that it is not. No row when the Flight ended or says so already.
UPDATE pipelines.flights SET wait_reason = sqlc.narg('wait_reason')::text, version = version + 1
WHERE org_id = @org_id AND id = @id AND status IN ('queued', 'running') AND wait_reason IS DISTINCT FROM sqlc.narg('wait_reason')::text
RETURNING *;

-- name: DelayDefinitionRead :one
-- A queued Flight whose definition the Git server did not give: one more read that failed, and what the Flight waits for.
UPDATE pipelines.flights SET failed_reads = COALESCE(failed_reads, 0) + 1, wait_reason = @wait_reason::text, version = version + 1
WHERE org_id = @org_id AND id = @id AND status = 'queued' AND definition_id IS NULL
RETURNING id;

-- name: QueueDefinitionRead :one
-- The item that reads the definition of a queued Flight again. No row when the Flight no longer waits for the reason given before.
UPDATE pipelines.flights SET plan_item_id = @plan_item_id::uuid, wait_reason = @wait_reason::text, version = version + 1
WHERE org_id = @org_id AND id = @id AND status = 'queued' AND wait_reason = @was::text
RETURNING id;

-- name: LastDefinitionOf :one
-- The definition of the newest Flight of a pipeline that was planned, but for one a pull request proposes.
SELECT l.definition_id FROM pipelines.flights l
WHERE l.org_id = @org_id AND l.pipeline_id = @pipeline_id AND l.definition_id IS NOT NULL
    AND NOT EXISTS (SELECT 1 FROM pipelines.flight_pulls p WHERE p.org_id = l.org_id AND p.flight_id = l.id AND p.is_proposed)
ORDER BY l.number DESC LIMIT 1;

-- name: NewerPushes :many
-- The Flights of the same pipeline and branch, or the same pull request, that a push after the one of the Flight given started, that the definition wanted and nobody
-- canceled, open or ended, newest first, at most most of them: a start that waited for room can come after the start of a newer push.
SELECT n.* FROM pipelines.flights f
JOIN pipelines.flights n ON n.org_id = f.org_id AND n.pipeline_id = f.pipeline_id AND n.ref = f.ref AND n.trigger_push_order > f.trigger_push_order
    AND n.event IS NOT DISTINCT FROM f.event AND EXISTS (SELECT 1 FROM pipelines.flight_pulls p WHERE p.org_id = n.org_id AND p.flight_id = n.id AND p.is_proposed)
        = EXISTS (SELECT 1 FROM pipelines.flight_pulls p WHERE p.org_id = f.org_id AND p.flight_id = f.id AND p.is_proposed)
WHERE f.org_id = @org_id AND f.id = @id AND n.trigger_ref_kind = 'branch' AND n.definition_id IS NOT NULL AND NOT n.is_cancel_requested
ORDER BY n.trigger_push_order DESC
LIMIT @most::int;

-- name: InsertFlight :one
-- A new Flight, queued and waiting for its definition: no row when there is no such pipeline.
INSERT INTO pipelines.flights (org_id, id, pipeline_id, number, status, wait_reason, ref, started_by_kind, started_by, deadline_at, plan_item_id, created_at)
SELECT p.org_id, @id, p.id, @number, 'queued', @wait_reason, @ref, @started_by_kind, @started_by, @deadline_at, @plan_item_id, now()
FROM pipelines.pipelines p WHERE p.org_id = @org_id AND p.id = @pipeline_id
RETURNING *;

-- name: InsertTriggeredFlight :one
-- A new Flight that a push or a change of a pull request started, queued and waiting for its definition, with what the push told: the event, the commit, the kind of
-- the ref and the changed paths (null when unknown). No row when there is no such pipeline; the one event starts one Flight of a pipeline.
INSERT INTO pipelines.flights (org_id, id, pipeline_id, number, status, wait_reason, ref, ref_kind, started_by_kind, started_by, deadline_at, plan_item_id, created_at,
    trigger_event, trigger_commit, trigger_ref_kind, trigger_changed, trigger_push, trigger_push_order, asked_at)
SELECT p.org_id, @id, p.id, @number, 'queued', @wait_reason, @ref, @trigger_ref_kind::text, @started_by_kind, @started_by, @deadline_at, @plan_item_id, now(),
    @trigger_event, @trigger_commit, @trigger_ref_kind::text, sqlc.narg('trigger_changed')::text[], @trigger_push, @trigger_push_order,
    COALESCE(sqlc.narg('pushed_at')::timestamptz, now())
FROM pipelines.pipelines p WHERE p.org_id = @org_id AND p.id = @pipeline_id
RETURNING *;

-- name: RecordReadFrom :execrows
-- Where the plan work of a Flight names the definition to be read from. The first says; another that differs leaves no source at all, and
-- no row is written when there is nothing new to say.
UPDATE pipelines.flights SET
    read_source = CASE WHEN read_source IS NULL THEN @source::text ELSE '' END,
    read_repository = CASE WHEN read_source IS NULL THEN sqlc.narg('repository')::uuid END
WHERE org_id = @org_id AND id = @id
    AND (read_source IS NULL OR (read_source <> '' AND (read_source <> @source::text OR read_repository IS DISTINCT FROM sqlc.narg('repository')::uuid)));

-- name: SetFlightForPull :one
-- The Flight is for a pull request: that is its event, and no step of it is given a secret.
UPDATE pipelines.flights SET event = @event::text, secrets_withheld = @secrets_withheld::text WHERE org_id = @org_id AND id = @id
RETURNING *;

-- name: InsertFlightPull :execrows
-- The pull request of a Flight: nothing when there is no such Flight, or it has one.
INSERT INTO pipelines.flight_pulls (org_id, id, flight_id, repository_id, number, head, base, target, test_order, is_proposed)
SELECT f.org_id, @id, f.id, @repository_id::uuid, @number::bigint, @head::text, @base::text, @target::text, @test_order::bigint, @is_proposed::boolean
FROM pipelines.flights f WHERE f.org_id = @org_id AND f.id = @flight_id
ON CONFLICT (org_id, flight_id) DO NOTHING;

-- name: PullsOfFlights :many
-- The pull requests of Flights, for those that have one.
SELECT * FROM pipelines.flight_pulls WHERE org_id = @org_id AND flight_id = ANY(@flight_ids::uuid[]);

-- name: EraseFlightPulls :execrows
-- A batch of the pull requests of an Organization's Flights, for its deletion.
DELETE FROM pipelines.flight_pulls
WHERE pipelines.flight_pulls.org_id = @org_id::uuid AND pipelines.flight_pulls.id IN (
    SELECT p.id FROM pipelines.flight_pulls p WHERE p.org_id = @org_id::uuid ORDER BY p.id LIMIT @batch::int
);

-- name: InsertRerun :one
-- A new Flight that repeats one that ended: the same pipeline, ref, commit, definition and event, queued with a number, a starter and a
-- deadline of its own. What it runs was asked for when the first of its family was. It waits for its definition when the first one had none, else for a Station. No row when there is no such Flight.
INSERT INTO pipelines.flights (org_id, id, pipeline_id, number, status, wait_reason, ref, ref_kind, revision, definition_id, file_id, file_read_at, event, rerun_of, rerun_of_number, secrets_withheld,
    started_by_kind, started_by, deadline_at, plan_item_id, created_at, asked_at, repeated_in_person_at, read_source, read_repository)
SELECT f.org_id, @id, f.pipeline_id, @number, 'queued', @wait_reason, f.ref, COALESCE(f.ref_kind, f.trigger_ref_kind), COALESCE(f.revision, f.trigger_commit), f.definition_id, f.file_id, f.file_read_at,
    @event::text, f.id, f.number, sqlc.narg('secrets_withheld'), @started_by_kind, @started_by, @deadline_at, sqlc.narg('plan_item_id'), now(),
    COALESCE(f.asked_at, f.created_at), CASE WHEN @in_person::boolean THEN now() END,
    CASE WHEN f.definition_id IS NOT NULL THEN f.read_source END, CASE WHEN f.definition_id IS NOT NULL THEN f.read_repository END
FROM pipelines.flights f WHERE f.org_id = @org_id AND f.id = @first_id AND f.status IN ('succeeded', 'failed', 'canceled')
RETURNING *;

-- name: RerunsOf :many
-- The Flights that repeat a Flight, newest first, at most most of them.
SELECT id, number FROM pipelines.flights WHERE org_id = @org_id AND rerun_of = @first_id::uuid ORDER BY number DESC LIMIT @most::int;

-- name: TakeOverStep :one
-- An attempt of a Flight that shows how the step ended in an earlier one, with its log and the count of its artifacts: it does not run. A
-- step that was taken over before names the Flight it really ran in. A step that was stopped and ended with 0, which a person chose to take
-- over as done, has succeeded here, and its cause keeps that it was stopped. A failure that was allowed stays one.
INSERT INTO pipelines.step_attempts (org_id, id, flight_id, step, attempt, status, needs, image_reference, exit_code, cause, skip_kind, log_object_id, log_bytes,
    artifact_count, station_id, pool_id, created_at, started_at, finished_at, taken_from, taken_from_number, failure_allowed_at, after_failure, log_cut_at, log_cut_cause)
SELECT a.org_id, @id, @flight_id, a.step, 1,
    CASE WHEN a.exit_code = 0 AND a.failure_allowed_at IS NULL AND (a.status = 'canceled' OR a.cause = 'timeout') THEN 'succeeded' ELSE a.status END,
    a.needs, a.image_reference, a.exit_code,
    CASE WHEN a.exit_code = 0 AND a.status = 'canceled' THEN 'canceled' ELSE a.cause END,
    a.skip_kind, a.log_object_id, a.log_bytes,
    a.artifact_count, a.station_id, a.pool_id, now(), a.started_at, a.finished_at, COALESCE(a.taken_from, a.flight_id), COALESCE(a.taken_from_number, f.number),
    a.failure_allowed_at, a.after_failure, a.log_cut_at, a.log_cut_cause
FROM pipelines.step_attempts a JOIN pipelines.flights f ON f.org_id = a.org_id AND f.id = a.flight_id
WHERE a.org_id = @org_id AND a.id = @source_id
RETURNING *;

-- name: TakeOverArtifact :execrows
-- An artifact of an attempt, by its name, shown by the attempt that takes it over: the stored file is the same.
INSERT INTO pipelines.artifacts (org_id, id, flight_id, attempt_id, step, attempt, name, object_id, files, bytes, manifest, created_at)
SELECT n.org_id, @id, n.flight_id, n.id, n.step, n.attempt, x.name, x.object_id, x.files, x.bytes, x.manifest, x.created_at
FROM pipelines.artifacts x JOIN pipelines.step_attempts n ON n.org_id = x.org_id AND n.id = @attempt_id
WHERE x.org_id = @org_id AND x.attempt_id = @source_id AND x.name = @name;

-- name: PinStepImage :execrows
-- The digest an attempt that has not begun must run in.
UPDATE pipelines.step_attempts SET image_pin = @image_pin WHERE org_id = @org_id AND id = @id AND status = 'pending';

-- name: TriggeredFlight :one
-- The Flight a push event started in a pipeline, when it did.
SELECT id FROM pipelines.flights WHERE org_id = @org_id AND pipeline_id = @pipeline_id AND trigger_event = @trigger_event;

-- name: LivePipelinesOfRepository :many
-- The live, unarchived pipelines linked to a hosted repository, oldest first, at most most of them.
SELECT * FROM pipelines.pipelines
WHERE org_id = @org_id AND repository_id = @repository_id AND state = 'live' AND NOT is_archived
ORDER BY created_at, id
LIMIT @most::int;

-- name: KeepDefinition :one
-- The row of a definition, made when no row of the Organization holds its SHA-256 yet and kept as it is when one does; its id either way.
INSERT INTO pipelines.definitions (org_id, id, sha256, body, schema_version, created_at)
VALUES (@org_id, @id, @sha256, @body::jsonb, @schema_version, now())
ON CONFLICT (org_id, sha256) DO UPDATE SET schema_version = pipelines.definitions.schema_version
RETURNING id;

-- name: InsertStepAttempt :one
-- A new attempt of a step of a Flight, with the status and the steps it waits for given: no row when there is no such Flight.
INSERT INTO pipelines.step_attempts (org_id, id, flight_id, step, attempt, status, needs, created_at)
SELECT f.org_id, @id, f.id, @step, @attempt, @status, @needs::jsonb, now()
FROM pipelines.flights f WHERE f.org_id = @org_id AND f.id = @flight_id
RETURNING *;

-- name: InsertNextAttempt :one
-- The attempt after one that failed, waiting until the time given when there is one: it needs what the failed one needed and runs in the image
-- that one ran in, or was to run in. No row when the attempt has not failed.
INSERT INTO pipelines.step_attempts (org_id, id, flight_id, step, attempt, status, needs, image_pin, due_at, created_at)
SELECT a.org_id, @id, a.flight_id, a.step, a.attempt + 1, 'pending', a.needs, COALESCE(a.image_reference, a.image_pin), sqlc.narg('due_at'), now()
FROM pipelines.step_attempts a WHERE a.org_id = @org_id AND a.id = @failed AND a.status = 'failed'
RETURNING *;

-- name: GetFlight :one
-- A Flight of an id, unless its pipeline is being purged (it is read as gone then).
SELECT f.* FROM pipelines.flights f WHERE f.org_id = @org_id AND f.id = @id
  AND NOT EXISTS (SELECT 1 FROM pipelines.pipelines p WHERE p.org_id = f.org_id AND p.id = f.pipeline_id AND p.purging_at IS NOT NULL);

-- name: GetFlightByNumber :one
-- A Flight of a pipeline by its number, unless its pipeline is being purged (it is read as gone then). The unique index on the
-- Organization, the pipeline and the number finds it.
SELECT f.* FROM pipelines.flights f WHERE f.org_id = @org_id AND f.pipeline_id = @pipeline_id AND f.number = @number
  AND NOT EXISTS (SELECT 1 FROM pipelines.pipelines p WHERE p.org_id = f.org_id AND p.id = f.pipeline_id AND p.purging_at IS NOT NULL);

-- name: ListFlights :many
-- A page of the Flights of a pipeline, newest first, those with a number below the last one seen (the largest number for the first page).
SELECT * FROM pipelines.flights
WHERE org_id = @org_id AND pipeline_id = @pipeline_id AND number < @before::bigint
ORDER BY number DESC
LIMIT @page_size::int;

-- name: ListWantedFlights :many
-- The same page without the Flights a push started and the definition did not want (not_triggered) and those a newer push replaced (superseded).
SELECT * FROM pipelines.flights
WHERE org_id = @org_id AND pipeline_id = @pipeline_id AND number < @before::bigint AND (cause IS NULL OR cause NOT IN ('not_triggered', 'superseded'))
ORDER BY number DESC
LIMIT @page_size::int;

-- name: ListFlightSteps :many
-- A page of the attempts of the steps of a Flight, by step name and attempt: those after the step and attempt given (no step name for
-- the first page), at most page_size of them.
SELECT * FROM pipelines.step_attempts WHERE org_id = @org_id AND flight_id = @flight_id
  AND (@after_step::text = '' OR (step, attempt) > (@after_step::text, @after_attempt::int))
ORDER BY step, attempt
LIMIT @page_size::int;

-- name: EraseAttempts :execrows
-- A batch of an Organization's step attempts, for its deletion.
DELETE FROM pipelines.step_attempts
WHERE pipelines.step_attempts.org_id = @org_id::uuid AND pipelines.step_attempts.id IN (
    SELECT s.id FROM pipelines.step_attempts s WHERE s.org_id = @org_id::uuid ORDER BY s.id LIMIT @batch::int
);

-- name: EraseFlights :execrows
-- A batch of an Organization's Flights, for its deletion.
DELETE FROM pipelines.flights
WHERE pipelines.flights.org_id = @org_id::uuid AND pipelines.flights.id IN (
    SELECT f.id FROM pipelines.flights f WHERE f.org_id = @org_id::uuid ORDER BY f.id LIMIT @batch::int
);

-- name: EraseDefinitions :execrows
-- A batch of an Organization's definitions, for its deletion.
DELETE FROM pipelines.definitions
WHERE pipelines.definitions.org_id = @org_id::uuid AND pipelines.definitions.id IN (
    SELECT d.id FROM pipelines.definitions d WHERE d.org_id = @org_id::uuid ORDER BY d.id LIMIT @batch::int
);

-- name: EraseFlightCounters :execrows
-- A batch of an Organization's Flight numbers, for its deletion.
DELETE FROM pipelines.flight_counters
WHERE pipelines.flight_counters.org_id = @org_id::uuid AND pipelines.flight_counters.id IN (
    SELECT c.id FROM pipelines.flight_counters c WHERE c.org_id = @org_id::uuid ORDER BY c.id LIMIT @batch::int
);

-- name: CountFlightHoldings :one
-- How many rows of each table of Flights the Organization holds, for a test that reads them as the owner after a deletion.
SELECT
    (SELECT count(*) FROM pipelines.definitions d WHERE d.org_id = @org_id::uuid)::bigint AS definitions,
    (SELECT count(*) FROM pipelines.definition_files t WHERE t.org_id = @org_id::uuid)::bigint AS definition_files,
    (SELECT count(*) FROM pipelines.flight_pulls p WHERE p.org_id = @org_id::uuid)::bigint AS flight_pulls,
    (SELECT count(*) FROM pipelines.flights f WHERE f.org_id = @org_id::uuid)::bigint AS flights,
    (SELECT count(*) FROM pipelines.step_attempts a WHERE a.org_id = @org_id::uuid)::bigint AS step_attempts,
    (SELECT count(*) FROM pipelines.flight_counters c WHERE c.org_id = @org_id::uuid)::bigint AS flight_counters,
    (SELECT count(*) FROM pipelines.artifacts x WHERE x.org_id = @org_id::uuid)::bigint AS artifacts,
    (SELECT count(*) FROM pipelines.outputs o WHERE o.org_id = @org_id::uuid)::bigint AS outputs,
    (SELECT count(*) FROM pipelines.flight_inputs i WHERE i.org_id = @org_id::uuid)::bigint AS flight_inputs;

-- name: GetPipelineByID :one
-- The pipeline of an id, live or not: a Flight keeps running its plan work if its pipeline was moved after it started.
SELECT * FROM pipelines.pipelines WHERE org_id = @org_id AND id = @id;

-- name: LockFlight :one
-- A Flight of an id, locked for a change: the plan result, the end of a step and a cancel of one Flight run one after the other.
SELECT * FROM pipelines.flights WHERE org_id = @org_id AND id = @id FOR UPDATE;

-- name: LockOverdueFlights :many
-- The open Flights of a pipeline that are past their deadline, locked, at most most of them; one another unit works on is left to it.
SELECT * FROM pipelines.flights
WHERE org_id = @org_id AND pipeline_id = @pipeline_id AND status IN ('queued', 'running') AND deadline_at <= @now::timestamptz
ORDER BY number
LIMIT @most::int
FOR UPDATE SKIP LOCKED;

-- name: PlanFlight :one
-- The commit, the kind of ref and the definition a queued Flight was planned from; it then waits for a Station to claim a step. No row when
-- the Flight is no longer queued.
UPDATE pipelines.flights
SET revision = @revision, ref_kind = @ref_kind, definition_id = @definition_id, wait_reason = @wait_reason, version = version + 1
WHERE org_id = @org_id AND id = @id AND status = 'queued'
RETURNING *;

-- name: EndFlight :one
-- A Flight that has not ended, ended in the status given with the cause and the problems that say why (none for a success), and with
-- the commit and kind of ref a Station read when it got that far. No row when the Flight had ended.
UPDATE pipelines.flights
SET status = @status, wait_reason = NULL, cause = sqlc.narg('cause'), problems = COALESCE(sqlc.narg('problems')::jsonb, problems),
    revision = COALESCE(sqlc.narg('revision'), revision), ref_kind = COALESCE(sqlc.narg('ref_kind'), ref_kind),
    allowed_failures = (SELECT count(*) FROM pipelines.step_attempts a WHERE a.org_id = @org_id AND a.flight_id = @id AND a.failure_allowed_at IS NOT NULL),
    finished_at = now(), version = version + 1
WHERE org_id = @org_id AND id = @id AND status IN ('queued', 'running')
RETURNING *;

-- name: SetFlightProblems :execrows
-- The problems of a Flight that has not ended. The caller holds the Flight's row lock and has read the ones it holds (noteFlight).
UPDATE pipelines.flights SET problems = @problems::jsonb
WHERE org_id = @org_id AND id = @id AND status IN ('queued', 'running');

-- name: GetStepAttempt :one
-- One attempt of a step, by its id.
SELECT * FROM pipelines.step_attempts WHERE org_id = @org_id AND id = @id;

-- name: AttemptsThatMayRun :many
-- The attempts of the step that a Station may still run although nobody wants them any more, in every Flight of the family of the one given: the
-- first, which repeats none, its repeats and theirs. One ended without the word of its Station, which may run it until the time it says; another
-- runs in a canceled Flight that has not ended, for as long as the Station keeps its item.
WITH RECURSIVE up AS (
    SELECT f.id, f.rerun_of FROM pipelines.flights f WHERE f.org_id = @org_id AND f.id = @flight_id
    UNION
    SELECT p.id, p.rerun_of FROM up JOIN pipelines.flights p ON p.org_id = @org_id AND p.id = up.rerun_of
), family AS (
    SELECT up.id FROM up
    UNION
    SELECT c.id FROM family JOIN pipelines.flights c ON c.org_id = @org_id AND c.rerun_of = family.id
)
SELECT a.may_run_until_at, a.item_id FROM family
JOIN pipelines.flights f ON f.org_id = @org_id AND f.id = family.id
JOIN pipelines.step_attempts a ON a.org_id = @org_id AND a.flight_id = family.id
WHERE a.step = @step AND (a.may_run_until_at > @now::timestamptz OR (a.status = 'running' AND f.is_cancel_requested AND f.status IN ('queued', 'running')))
ORDER BY a.may_run_until_at DESC NULLS LAST, a.id LIMIT 1000;

-- name: DelayStepAttempt :execrows
-- A pending attempt that is not queued before the time given.
UPDATE pipelines.step_attempts SET due_at = @due_at::timestamptz WHERE org_id = @org_id AND id = @id AND status = 'pending';

-- name: LatestAttempts :many
-- The latest attempt of each step of a Flight, by step name: what the graph's
-- advance reads. A Flight has at most the step limit of steps, so this is a bounded read.
SELECT DISTINCT ON (step) * FROM pipelines.step_attempts WHERE org_id = @org_id AND flight_id = @flight_id
ORDER BY step, attempt DESC
LIMIT 1000;

-- name: QueueStepAttempt :one
-- A pending attempt made ready, with the queue item a Station will hold for it. No row when the attempt is not pending.
UPDATE pipelines.step_attempts SET status = 'queued', item_id = @item_id, pool_id = @pool_id
WHERE org_id = @org_id AND id = @id AND status = 'pending'
RETURNING *;

-- name: SkipStepAttempt :one
-- A pending attempt that will not run, and why: its condition was false, or a step it needs did not succeed. No row when the attempt is
-- not pending.
UPDATE pipelines.step_attempts SET status = 'skipped', skip_kind = @skip_kind, cause = sqlc.narg('cause'), finished_at = now()
WHERE org_id = @org_id AND id = @id AND status = 'pending'
RETURNING *;

-- name: FailStepAttempt :one
-- An attempt that has not ended, ended failed with the code that says why and whether the Flight goes on without it. No row when it had
-- ended.
UPDATE pipelines.step_attempts SET status = 'failed', cause = @cause, failure_allowed_at = CASE WHEN sqlc.arg(is_failure_allowed)::boolean THEN now() END,
    after_failure = sqlc.narg('after_failure'), may_run_until_at = sqlc.narg('may_run_until'), finished_at = now()
WHERE org_id = @org_id AND id = @id AND status IN ('pending', 'queued', 'claimed', 'running')
RETURNING *;

-- name: RequestCancel :one
-- An open Flight that a cancel was asked for, with who asked, when, why and for what. The first one stands: no row when one was asked for
-- before, or when the Flight had ended.
UPDATE pipelines.flights f
SET is_cancel_requested = true, cancel_requested_at = @now::timestamptz, cancel_requested_by_kind = @by_kind::text, cancel_requested_by = @by::uuid,
    cancel_cause = @cause::text, cancel_reason = sqlc.narg('reason'), replaced_by = sqlc.narg('replaced_by'), replaced_by_number = (SELECT n.number FROM pipelines.flights n WHERE n.org_id = @org_id AND n.id = sqlc.narg('replaced_by')),
    clean_up_ends_at = sqlc.narg('clean_up_ends_at')::timestamptz, wait_reason = NULL, version = f.version + 1
WHERE f.org_id = @org_id AND f.id = @id AND f.status IN ('queued', 'running') AND NOT f.is_cancel_requested
RETURNING *;

-- name: MoveCleanUp :one
-- Until when the clean-up of a canceled Flight may run, moved.
UPDATE pipelines.flights SET clean_up_ends_at = @until::timestamptz WHERE org_id = @org_id AND id = @id AND is_cancel_requested RETURNING *;

-- name: CancelStepAttempt :execrows
-- An attempt that has not ended, ended canceled, with a cause when the cancel had to end it without its Station. No row changes when it had
-- ended.
UPDATE pipelines.step_attempts SET status = 'canceled', cause = sqlc.narg('cause'), may_run_until_at = sqlc.narg('may_run_until'), finished_at = now()
WHERE org_id = @org_id AND id = @id AND status IN ('pending', 'queued', 'claimed', 'running');

-- name: GetDefinition :one
-- The normalized definition of an id.
SELECT * FROM pipelines.definitions WHERE org_id = @org_id AND id = @id;

-- name: StartStepAttempt :one
-- A queued or claimed attempt, taken by the Station that read it: running from now, with the Station that holds it. No row when the
-- attempt had ended or is running already.
UPDATE pipelines.step_attempts SET status = 'running', station_id = @station_id, started_at = now()
WHERE org_id = @org_id AND id = @id AND status IN ('queued', 'claimed')
RETURNING *;

-- name: StartFlight :one
-- A queued Flight whose first step began: running from now, and waiting for nothing. No row when it is not queued.
UPDATE pipelines.flights SET status = 'running', wait_reason = NULL, started_at = now(), version = version + 1
WHERE org_id = @org_id AND id = @id AND status = 'queued'
RETURNING *;

-- name: FinishStepAttempt :one
-- An attempt that has not ended, ended in the status given with the exit code, the image digest and the cause a Station reported. No
-- row when it had ended (a cancel reached it first), or when success is reported for an attempt that never started.
UPDATE pipelines.step_attempts
SET status = @status, exit_code = sqlc.narg('exit_code')::int, image_reference = sqlc.narg('image_reference'), cause = sqlc.narg('cause'),
    failure_allowed_at = CASE WHEN sqlc.arg(is_failure_allowed)::boolean THEN now() END, after_failure = sqlc.narg('after_failure'), finished_at = now()
WHERE org_id = @org_id AND id = @id AND (status = 'running' OR (@status::text <> 'succeeded' AND status IN ('queued', 'claimed')))
RETURNING *;

-- name: InsertPushSkip :execrows
-- Keeps that a push started no Flight of a pipeline; no row changes when it was kept before, or when there is no such pipeline.
INSERT INTO pipelines.push_skips (org_id, id, pipeline_id, event_id)
SELECT p.org_id, @id, p.id, @event_id FROM pipelines.pipelines p WHERE p.org_id = @org_id AND p.id = @pipeline_id
ON CONFLICT (org_id, pipeline_id, event_id) DO NOTHING;

-- name: KeepDefinitionFile :one
-- The row of a text of a pipeline, made when the pipeline has none with its SHA-256 yet and kept as it is when it does; its id either way,
-- and no row when there is no such pipeline.
INSERT INTO pipelines.definition_files (org_id, id, pipeline_id, sha256, body, created_at)
SELECT p.org_id, @id, p.id, @sha256, @body, now()
FROM pipelines.pipelines p WHERE p.org_id = @org_id AND p.id = @pipeline_id
ON CONFLICT (org_id, pipeline_id, sha256) DO UPDATE SET sha256 = pipelines.definition_files.sha256
RETURNING id;

-- name: SetFlightFile :execrows
-- The text a Station read for a Flight that is still queued.
UPDATE pipelines.flights SET file_id = @file_id::uuid, file_read_at = @read_at::timestamptz
WHERE org_id = @org_id AND id = @id AND status = 'queued';

-- name: GetDefinitionFile :one
-- The text of an id.
SELECT body FROM pipelines.definition_files WHERE org_id = @org_id AND id = @id;

-- name: NewestFlightWithFile :one
-- The newest Flight of a pipeline whose file a Station read and was kept, at the ref given or at any when it is empty, among the newest Flights of
-- the pipeline: at most window_size of them are looked at, and only those that read it from the source given. With no ref none of a pull
-- request is given: its file is not the pipeline's.
WITH newest AS (
    SELECT f.id, f.number, f.ref, f.event, f.file_id, f.definition_id, f.read_source FROM pipelines.flights f
    WHERE f.org_id = @org_id AND f.pipeline_id = @pipeline_id ORDER BY f.number DESC LIMIT @window_size::int
)
SELECT n.id FROM newest n
WHERE (@ref::text = '' AND n.event IS DISTINCT FROM 'pull_request' OR n.ref = @ref::text) AND n.read_source = @source::text
    AND n.file_id IS NOT NULL
ORDER BY n.number DESC LIMIT 1;

-- name: NewestFlightAt :one
-- The newest Flight of a pipeline at the ref given or at any when it is empty, among its newest Flights as above: it says why no file was read.
WITH newest AS (
    SELECT f.id, f.number, f.ref, f.event FROM pipelines.flights f
    WHERE f.org_id = @org_id AND f.pipeline_id = @pipeline_id ORDER BY f.number DESC LIMIT @window_size::int
)
SELECT n.id FROM newest n WHERE (@ref::text = '' AND n.event IS DISTINCT FROM 'pull_request' OR n.ref = @ref::text) ORDER BY n.number DESC LIMIT 1;

-- name: DeleteDefinitionFiles :execrows
-- A page of the texts of a pipeline that is removed for good.
DELETE FROM pipelines.definition_files
WHERE pipelines.definition_files.org_id = @org_id::uuid AND pipelines.definition_files.id IN (
    SELECT d.id FROM pipelines.definition_files d WHERE d.org_id = @org_id::uuid AND d.pipeline_id = @pipeline_id::uuid ORDER BY d.sha256 LIMIT @batch::int
);

-- name: EraseDefinitionFiles :execrows
-- A batch of the texts of an Organization, for its deletion.
DELETE FROM pipelines.definition_files
WHERE pipelines.definition_files.org_id = @org_id::uuid AND pipelines.definition_files.id IN (
    SELECT d.id FROM pipelines.definition_files d WHERE d.org_id = @org_id::uuid ORDER BY d.id LIMIT @batch::int
);

-- name: DefaultBranchOf :one
-- The default branch of a pipeline.
SELECT default_branch FROM pipelines.pipelines WHERE org_id = @org_id AND id = @id;

-- name: GoingFlights :many
-- The Flights of a pipeline that go on, at most row_limit (the index of the open ones). Those of pull requests are in none of its sums.
SELECT f.id, f.number, f.status, f.ref, f.ref_kind, f.trigger_ref_kind, f.finished_at, f.created_at FROM pipelines.flights f
WHERE f.org_id = @org_id AND f.pipeline_id = @pipeline_id AND f.status IN ('queued', 'running') AND f.event IS DISTINCT FROM 'pull_request' LIMIT @row_limit;

-- name: NewestFlight :many
-- The newest Flight of a pipeline that is not one of a pull request.
SELECT f.id, f.number, f.status, f.ref, f.ref_kind, f.trigger_ref_kind, f.finished_at, f.created_at FROM pipelines.flights f
WHERE f.org_id = @org_id AND f.pipeline_id = @pipeline_id AND f.event IS DISTINCT FROM 'pull_request' ORDER BY f.number DESC LIMIT 1;

-- name: NewestDecidedFlight :many
-- The newest Flight of a pipeline at a ref that succeeded or failed. It walks the pipeline's Flights from the newest until one
-- is found: no index names the ref, which is text a build before still writes.
SELECT f.id, f.number, f.status, f.ref, f.ref_kind, f.trigger_ref_kind, f.finished_at, f.created_at FROM pipelines.flights f
WHERE f.org_id = @org_id AND f.pipeline_id = @pipeline_id AND f.ref = @ref AND f.status IN ('succeeded', 'failed')
    AND coalesce(f.trigger_ref_kind, f.ref_kind, '') IN ('', 'branch')
ORDER BY f.number DESC LIMIT 1;

-- name: CountFlightDays :many
-- One statement, so that all of it is of one moment: the Flights of a pipeline that ended on each day from since on, counted
-- (part 1), and the ids of those that ended at or after recent, newest first, at most row_limit (part 2). All and failed are
-- found by an index each: an index names no column of text, so which are of pull requests, that are not counted, is read from
-- the rows. Part 2 names those too: a report that was made of one is taken out with it.
SELECT 1::int4 AS part, d.day::int4 AS day, sum(d.runs)::int8 AS runs, sum(d.failed)::int8 AS failed, '00000000-0000-0000-0000-000000000000'::uuid AS flight_id
FROM (
    SELECT floor(extract(epoch FROM f.finished_at) / 86400)::int4 AS day, count(*) AS runs, 0::int8 AS failed FROM pipelines.flights f
    WHERE f.org_id = @org_id AND f.pipeline_id = @pipeline_id AND f.finished_at >= @since::timestamptz AND f.event IS DISTINCT FROM 'pull_request'
    GROUP BY 1
    UNION ALL
    SELECT floor(extract(epoch FROM f.finished_at) / 86400)::int4, 0::int8, count(*) FROM pipelines.flights f
    WHERE f.org_id = @org_id AND f.pipeline_id = @pipeline_id AND f.finished_at >= @since::timestamptz AND f.status = 'failed' AND f.event IS DISTINCT FROM 'pull_request'
    GROUP BY 1
) d
GROUP BY d.day
UNION ALL
(SELECT 2, 0, 0, 0, f.id FROM pipelines.flights f
WHERE f.org_id = @org_id AND f.pipeline_id = @pipeline_id AND f.finished_at >= @recent::timestamptz
ORDER BY f.finished_at DESC LIMIT @row_limit);

-- name: InsertFileRead :one
-- A read of the file of a pipeline that was asked for. It gives no row when one of the same ref waits already, or when there is no such pipeline.
INSERT INTO pipelines.file_reads (org_id, id, pipeline_id, ref, source, asked_by_kind, asked_by, created_at)
SELECT p.org_id, @id, p.id, @ref, @source, @asked_by_kind, @asked_by, @created_at FROM pipelines.pipelines p WHERE p.org_id = @org_id AND p.id = @pipeline_id
ON CONFLICT (org_id, pipeline_id, ref) WHERE status = 'waiting' DO NOTHING
RETURNING *;

-- name: SetFileReadItem :execrows
UPDATE pipelines.file_reads SET item_id = @item_id WHERE org_id = @org_id AND id = @id;

-- name: LockFileReads :exec
-- The lock those who ask for reads in an Organization take for the rest of their transaction: two that ask at once do not both pass the bound on how
-- many wait, and the second is given the read of the first when it asks for the same.
SELECT pg_advisory_xact_lock(hashtextextended('pipelines.file-reads:' || (@org_id::uuid)::text, 0));

-- name: CountWaitingFileReads :one
-- How many reads of the Organization wait, counted to a limit, and how many of them the principal given asked for.
SELECT count(*) AS waiting, count(*) FILTER (WHERE asked_by = @asked_by) AS own
FROM (SELECT r.asked_by FROM pipelines.file_reads r WHERE r.org_id = @org_id AND r.status = 'waiting' LIMIT @most::int) w;

-- name: GetFileRead :one
SELECT * FROM pipelines.file_reads WHERE org_id = @org_id AND id = @id;

-- name: LockFileRead :one
SELECT * FROM pipelines.file_reads WHERE org_id = @org_id AND id = @id FOR UPDATE;

-- name: NewestFileRead :one
-- The newest read of a pipeline that was asked for, of the source given, at the ref given or at any when it is empty; of those that brought a
-- file when with_file.
SELECT * FROM pipelines.file_reads
WHERE org_id = @org_id AND pipeline_id = @pipeline_id AND source = @source AND (@ref::text = '' OR ref = @ref::text) AND (NOT @with_file::bool OR status = 'read')
ORDER BY id DESC LIMIT 1;

-- name: EndFileRead :execrows
UPDATE pipelines.file_reads SET status = @status, code = sqlc.narg('code'), problem = sqlc.narg('problem'), revision = sqlc.narg('revision'), ref_kind = sqlc.narg('ref_kind'),
    file_id = sqlc.narg('file_id'), ended_at = @ended_at
WHERE org_id = @org_id AND id = @id AND status = 'waiting';

-- name: DeleteOldFileReads :execrows
-- The ended reads of a pipeline past the newest ones.
DELETE FROM pipelines.file_reads d
WHERE d.org_id = @org_id AND d.pipeline_id = @pipeline_id AND d.status <> 'waiting' AND d.id < (
    SELECT r.id FROM pipelines.file_reads r WHERE r.org_id = @org_id AND r.pipeline_id = @pipeline_id ORDER BY r.id DESC OFFSET @kept::int LIMIT 1
);

-- name: EraseFileReads :execrows
DELETE FROM pipelines.file_reads d
WHERE d.org_id = @org_id::uuid AND d.id IN (SELECT r.id FROM pipelines.file_reads r WHERE r.org_id = @org_id::uuid ORDER BY r.id LIMIT @batch::int);

-- name: SetFlightGiven :exec
-- The values a start gave for inputs, kept until the definition that declares them has been read.
INSERT INTO pipelines.flight_inputs (org_id, id, given) VALUES (@org_id, @id, @given::jsonb);

-- name: SetFlightInputs :exec
-- The value every declared input of a Flight has. The caller holds the Flight's row lock.
INSERT INTO pipelines.flight_inputs (org_id, id, resolved) VALUES (@org_id, @id, @resolved::jsonb)
ON CONFLICT (org_id, id) DO UPDATE SET resolved = excluded.resolved;

-- name: CopyFlightInputs :exec
-- A repeat of a Flight runs with the inputs of the one it repeats: it reads no variable again.
INSERT INTO pipelines.flight_inputs (org_id, id, given, resolved)
SELECT s.org_id, @id, s.given, s.resolved FROM pipelines.flight_inputs s WHERE s.org_id = @org_id AND s.id = @source_id;

-- name: GivenInputs :one
-- What a Flight's start gave, with the values its inputs have once they have them.
SELECT given, resolved FROM pipelines.flight_inputs WHERE org_id = @org_id AND id = @id;

-- name: ResolvedInputs :one
-- The values a Flight's inputs have; what its start gave is not read.
SELECT resolved FROM pipelines.flight_inputs WHERE org_id = @org_id AND id = @id;

