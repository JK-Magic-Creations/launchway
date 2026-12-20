-- name: AttemptOfStep :one
-- One attempt of a step of a Flight, by the step's name and the attempt's number; the latest attempt when the number is zero.
SELECT * FROM pipelines.step_attempts WHERE org_id = @org_id AND flight_id = @flight_id AND step = @step AND (@attempt::int = 0 OR attempt = @attempt::int)
ORDER BY attempt DESC LIMIT 1;

-- name: KeepAttemptLog :one
-- Notes the log of an attempt: its stored object and size, and how many artifacts it kept.
UPDATE pipelines.step_attempts
SET log_object_id = sqlc.narg('log_object_id'), log_bytes = sqlc.narg('log_bytes'), artifact_count = sqlc.narg('artifact_count')
WHERE org_id = @org_id AND id = @id
RETURNING *;

-- name: InsertArtifact :one
-- An artifact of an attempt, kept once for each name: no row when there is no such attempt of the Flight, or the attempt has the name already.
INSERT INTO pipelines.artifacts (org_id, id, flight_id, attempt_id, step, attempt, name, object_id, files, bytes, manifest)
SELECT a.org_id, @id, a.flight_id, a.id, a.step, a.attempt, @name, @object_id, @files, @bytes, @manifest::jsonb
FROM pipelines.step_attempts a WHERE a.org_id = @org_id AND a.id = @attempt_id AND a.flight_id = @flight_id
ON CONFLICT (org_id, flight_id, step, attempt, name) DO NOTHING
RETURNING *;

-- name: FlightBytes :one
-- How many bytes the artifacts and the logs of a Flight hold, all of its attempts together.
SELECT
    (SELECT COALESCE(SUM(x.bytes), 0) FROM pipelines.artifacts x WHERE x.org_id = @org_id AND x.flight_id = @flight_id)::int8 AS artifact_bytes,
    (SELECT COALESCE(SUM(a.log_bytes), 0) FROM pipelines.step_attempts a WHERE a.org_id = @org_id AND a.flight_id = @flight_id)::int8 AS log_bytes;

-- name: ListFlightArtifacts :many
-- A page of the artifacts of a Flight, by step, attempt and name: those after the place given (no step for the first page).
SELECT * FROM pipelines.artifacts WHERE org_id = @org_id AND flight_id = @flight_id
  AND (@after_step::text = '' OR (step, attempt, name) > (@after_step::text, @after_attempt::int, @after_name::text))
ORDER BY step, attempt, name
LIMIT @page_size::int;

-- name: GetFlightArtifact :one
-- One artifact of a Flight, by its id.
SELECT * FROM pipelines.artifacts WHERE org_id = @org_id AND flight_id = @flight_id AND id = @id;

-- name: ObjectsOfPipeline :many
-- A page of the stored objects the attempts of a pipeline's Flights hold (their logs and their artifacts), each with the attempt that holds it,
-- in the order of the object ids, after the one given (the nil id for the first page).
SELECT o.object_id::uuid AS object_id, o.holder_id::uuid AS holder_id FROM (
    SELECT a.log_object_id AS object_id, a.id AS holder_id
    FROM pipelines.step_attempts a JOIN pipelines.flights f ON f.org_id = a.org_id AND f.id = a.flight_id
    WHERE a.org_id = @org_id AND f.pipeline_id = @pipeline_id AND a.log_object_id IS NOT NULL
    UNION ALL
    SELECT x.object_id, x.attempt_id
    FROM pipelines.artifacts x JOIN pipelines.flights f ON f.org_id = x.org_id AND f.id = x.flight_id
    WHERE x.org_id = @org_id AND f.pipeline_id = @pipeline_id
) o
WHERE o.object_id > @after::uuid
ORDER BY o.object_id
LIMIT @page_size::int;
