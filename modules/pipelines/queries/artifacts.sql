-- name: GetAttemptByStep :one
-- One attempt of a step of a Flight, by the step's name and the attempt's number.
SELECT * FROM pipelines.step_attempts WHERE org_id = @org_id AND flight_id = @flight_id AND step = @step AND attempt = @attempt;

-- name: LatestAttemptOfStep :one
-- The latest attempt of a step of a Flight.
SELECT * FROM pipelines.step_attempts WHERE org_id = @org_id AND flight_id = @flight_id AND step = @step ORDER BY attempt DESC LIMIT 1;

-- name: KeepAttemptLog :one
-- Notes the log of an attempt: its stored object, its size and whether the Station ended it, and how many artifacts it kept.
UPDATE pipelines.step_attempts
SET log_object_id = sqlc.narg('log_object_id'), log_bytes = sqlc.narg('log_bytes'), log_complete = sqlc.narg('log_complete'), artifact_count = @artifact_count
WHERE org_id = @org_id AND id = @id
RETURNING *;

-- name: InsertArtifact :one
-- An artifact of an attempt, kept once for each name: no row when there is no such attempt of the Flight, or the attempt has the name already.
INSERT INTO pipelines.artifacts (org_id, id, flight_id, attempt_id, step, attempt, name, object_id, files, bytes, manifest)
SELECT a.org_id, @id, a.flight_id, a.id, a.step, a.attempt, @name, @object_id, @files, @bytes, @manifest::jsonb
FROM pipelines.step_attempts a WHERE a.org_id = @org_id AND a.id = @attempt_id AND a.flight_id = @flight_id
ON CONFLICT (org_id, flight_id, step, attempt, name) DO NOTHING
RETURNING *;

-- name: FlightArtifactBytes :one
-- How many bytes the artifacts of a Flight hold, all of its attempts together.
SELECT COALESCE(SUM(bytes), 0)::int8 AS total FROM pipelines.artifacts WHERE org_id = @org_id AND flight_id = @flight_id;

-- name: ListFlightArtifacts :many
-- A page of the artifacts of a Flight, by step, attempt and name: those after the place given (no step for the first page).
SELECT * FROM pipelines.artifacts WHERE org_id = @org_id AND flight_id = @flight_id
  AND (@after_step::text = '' OR (step, attempt, name) > (@after_step::text, @after_attempt::int, @after_name::text))
ORDER BY step, attempt, name
LIMIT @page_size::int;

-- name: GetFlightArtifact :one
-- One artifact of a Flight, by its id.
SELECT * FROM pipelines.artifacts WHERE org_id = @org_id AND flight_id = @flight_id AND id = @id;
