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
-- How many Flights of a pipeline are not final, counted up to most and no further.
SELECT count(*)::bigint AS open FROM (
    SELECT 1 FROM pipelines.flights WHERE org_id = @org_id AND pipeline_id = @pipeline_id AND status IN ('queued', 'running') LIMIT @most::int
) AS held;

-- name: InsertFlight :one
-- A new Flight, queued and waiting for its definition: no row when there is no such pipeline.
INSERT INTO pipelines.flights (org_id, id, pipeline_id, number, status, wait_reason, ref, started_by_kind, started_by, deadline_at, created_at)
SELECT p.org_id, @id, p.id, @number, 'queued', @wait_reason, @ref, @started_by_kind, @started_by, @deadline_at, now()
FROM pipelines.pipelines p WHERE p.org_id = @org_id AND p.id = @pipeline_id
RETURNING *;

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

-- name: GetFlight :one
-- A Flight of an id.
SELECT * FROM pipelines.flights WHERE org_id = @org_id AND id = @id;

-- name: ListFlights :many
-- A page of the Flights of a pipeline, newest first, those with a number below the last one seen (the largest number for the first page).
SELECT * FROM pipelines.flights
WHERE org_id = @org_id AND pipeline_id = @pipeline_id AND number < @before::bigint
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
    (SELECT count(*) FROM pipelines.flights f WHERE f.org_id = @org_id::uuid)::bigint AS flights,
    (SELECT count(*) FROM pipelines.step_attempts a WHERE a.org_id = @org_id::uuid)::bigint AS step_attempts,
    (SELECT count(*) FROM pipelines.flight_counters c WHERE c.org_id = @org_id::uuid)::bigint AS flight_counters;
