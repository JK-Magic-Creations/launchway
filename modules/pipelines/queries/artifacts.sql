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

-- name: LowestFlightOfPipeline :one
-- The Flight of a pipeline with the lowest number, the next one a purge works on (there is none when none is left).
SELECT id FROM pipelines.flights WHERE org_id = @org_id AND pipeline_id = @pipeline_id ORDER BY number LIMIT 1;

-- name: AttemptsOfFlightPage :many
-- A page of the attempts of a Flight that a purge lets go of, the first ones by step and attempt, with the stored log each holds. A purge
-- removes the ones it has let go of, so the next page is the first page again.
SELECT id, log_object_id FROM pipelines.step_attempts WHERE org_id = @org_id AND flight_id = @flight_id
ORDER BY step, attempt
LIMIT @page_size::int;

-- name: ArtifactObjectsOfAttempts :many
-- The stored objects the artifacts of some attempts hold, each with its attempt.
SELECT attempt_id, object_id FROM pipelines.artifacts WHERE org_id = @org_id AND attempt_id = ANY(@attempt_ids::uuid[]);

-- name: DeleteAttemptsByID :execrows
-- Removes attempts, with the artifacts they kept (through the foreign key).
DELETE FROM pipelines.step_attempts WHERE org_id = @org_id AND id = ANY(@ids::uuid[]);

-- name: DeleteFlightByID :execrows
-- Removes a Flight that has no attempt left.
DELETE FROM pipelines.flights WHERE org_id = @org_id AND id = @id;

-- name: PushSkipsPage :many
-- A page of the pushes a purged pipeline skipped, which a purge removes: the first ones, in the order of the index of their events.
SELECT id FROM pipelines.push_skips WHERE org_id = @org_id AND pipeline_id = @pipeline_id ORDER BY event_id LIMIT @page_size::int;

-- name: DeletePushSkipsByID :execrows
-- Removes pushes a purged pipeline skipped.
DELETE FROM pipelines.push_skips WHERE org_id = @org_id AND id = ANY(@ids::uuid[]);
