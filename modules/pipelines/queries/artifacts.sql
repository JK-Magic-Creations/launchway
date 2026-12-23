-- name: AttemptOfStep :one
-- One attempt of a step of a Flight, by the step's name and the attempt's number; the latest attempt when the number is zero.
SELECT * FROM pipelines.step_attempts WHERE org_id = @org_id AND flight_id = @flight_id AND step = @step AND (@attempt::int = 0 OR attempt = @attempt::int)
ORDER BY attempt DESC LIMIT 1;

-- name: KeepAttemptLog :one
-- Notes the log of an attempt: its stored object and size, whether the server ended it and why, and how many artifacts it kept.
UPDATE pipelines.step_attempts
SET log_object_id = sqlc.narg('log_object_id'), log_bytes = sqlc.narg('log_bytes'), artifact_count = sqlc.narg('artifact_count'), log_cut_at = sqlc.narg('log_cut_at'),
    log_cut_cause = sqlc.narg('log_cut_cause')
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
-- How many bytes the artifacts, the outputs and the logs of a Flight hold. The artifacts and the outputs are those of the latest attempt of each step, so that the files of
-- attempts that failed do not take the room of the one that works; the logs are those of all attempts. What it took over is held by the
-- Flight it ran in.
SELECT
    (SELECT COALESCE(SUM(x.bytes), 0) FROM pipelines.artifacts x JOIN pipelines.step_attempts t ON t.org_id = x.org_id AND t.id = x.attempt_id
        WHERE x.org_id = @org_id AND x.flight_id = @flight_id AND t.taken_from IS NULL
        AND NOT EXISTS (SELECT 1 FROM pipelines.step_attempts n WHERE n.org_id = t.org_id AND n.flight_id = t.flight_id AND n.step = t.step AND n.attempt > t.attempt))::int8 AS artifact_bytes,
    (SELECT COALESCE(SUM(x.bytes), 0) FROM pipelines.outputs x JOIN pipelines.step_attempts t ON t.org_id = x.org_id AND t.id = x.attempt_id
        WHERE x.org_id = @org_id AND x.flight_id = @flight_id AND t.taken_from IS NULL
        AND NOT EXISTS (SELECT 1 FROM pipelines.step_attempts n WHERE n.org_id = t.org_id AND n.flight_id = t.flight_id AND n.step = t.step AND n.attempt > t.attempt))::int8 AS output_bytes,
    (SELECT COALESCE(SUM(a.log_bytes), 0) FROM pipelines.step_attempts a WHERE a.org_id = @org_id AND a.flight_id = @flight_id AND a.taken_from IS NULL)::int8 AS log_bytes;

-- name: ListFlightArtifacts :many
-- A page of the artifacts of a Flight, by step, attempt and name: those after the place given (no step for the first page).
SELECT * FROM pipelines.artifacts WHERE org_id = @org_id AND flight_id = @flight_id
  AND (@after_step::text = '' OR (step, attempt, name) > (@after_step::text, @after_attempt::int, @after_name::text))
ORDER BY step, attempt, name
LIMIT @page_size::int;

-- name: GetFlightArtifact :one
-- One artifact of a Flight, by its id.
SELECT * FROM pipelines.artifacts WHERE org_id = @org_id AND flight_id = @flight_id AND id = @id;

-- name: LowestFlightFrom :one
-- The Flight of a pipeline with the lowest number from the one given on (a purge works through them in the order of their numbers, and
-- never looks at the ones it has gone past).
SELECT id, number FROM pipelines.flights WHERE org_id = @org_id AND pipeline_id = @pipeline_id AND number >= @from_number::bigint ORDER BY number LIMIT 1;

-- name: AttemptsOfFlightAfter :many
-- A page of the attempts of a Flight that a purge lets go of, by step and attempt after the place given (no step for the first page), each
-- with what it holds: its stored log, whether it has a stored list of tests, how many artifacts it kept (empty when it was never noted) and how
-- many outputs.
SELECT s.id, s.step, s.attempt, s.log_object_id, s.artifact_count, s.taken_from,
  (SELECT count(*) FROM pipelines.outputs o WHERE o.org_id = @org_id AND o.attempt_id = s.id)::int AS output_count,
  EXISTS (SELECT 1 FROM pipelines.test_reports r WHERE r.org_id = @org_id AND r.attempt_id = s.id AND r.object_id IS NOT NULL) AS has_tests
FROM pipelines.step_attempts s WHERE s.org_id = @org_id AND s.flight_id = @flight_id
  AND (@after_step::text = '' OR (s.step, s.attempt) > (@after_step::text, @after_attempt::int))
ORDER BY s.step, s.attempt
LIMIT @page_size::int;

-- name: ArtifactObjectsOfAttempts :many
-- The stored objects the artifacts and the test reports of some attempts hold, each with its attempt. An attempt that was taken over holds none: the one that ran does.
SELECT x.attempt_id, x.object_id FROM pipelines.artifacts x JOIN pipelines.step_attempts a ON a.org_id = x.org_id AND a.id = x.attempt_id
WHERE x.org_id = @org_id AND x.attempt_id = ANY(@attempt_ids::uuid[]) AND a.taken_from IS NULL
UNION ALL
SELECT r.attempt_id, r.object_id::uuid FROM pipelines.test_reports r
WHERE r.org_id = @org_id AND r.attempt_id = ANY(@attempt_ids::uuid[]) AND r.ran_attempt_id = r.attempt_id AND r.object_id IS NOT NULL;

-- name: ArtifactsOfAttempt :many
-- The artifacts of one attempt, by name: a step keeps at most the ten its definition names.
SELECT name, object_id FROM pipelines.artifacts WHERE org_id = @org_id AND attempt_id = @attempt_id ORDER BY name LIMIT 100;

-- name: DeleteAttemptsByID :execrows
-- Removes attempts, with the artifacts they kept (through the foreign key).
DELETE FROM pipelines.step_attempts WHERE org_id = @org_id AND id = ANY(@ids::uuid[]);

-- name: DeleteFlightsByID :execrows
-- Removes Flights that have no attempt left.
DELETE FROM pipelines.flights WHERE org_id = @org_id AND id = ANY(@ids::uuid[]);

-- name: PushSkipsAfter :many
-- A page of the pushes a purged pipeline skipped, in the order of the index of their events, after the event given (the nil id for the
-- first page).
SELECT id, event_id FROM pipelines.push_skips WHERE org_id = @org_id AND pipeline_id = @pipeline_id AND event_id > @after_event::uuid ORDER BY event_id LIMIT @page_size::int;

-- name: DeletePushSkipsByID :execrows
-- Removes pushes a purged pipeline skipped.
DELETE FROM pipelines.push_skips WHERE org_id = @org_id AND id = ANY(@ids::uuid[]);

-- name: FlightsWithAttempts :many
-- The Flights among some that still have an attempt, lowest number first: a purge never removes one of them, since its attempts and
-- what they hold would go with it.
SELECT f.id, f.number FROM pipelines.flights f
WHERE f.org_id = @org_id AND f.id = ANY(@ids::uuid[])
  AND EXISTS (SELECT 1 FROM pipelines.step_attempts a WHERE a.org_id = f.org_id AND a.flight_id = f.id)
ORDER BY f.number;

-- name: InsertOutput :execrows
-- An output of an attempt, kept once for each name.
INSERT INTO pipelines.outputs (org_id, id, flight_id, attempt_id, step, name, type, path, object_id, files, bytes, sha256)
SELECT a.org_id, @id, a.flight_id, a.id, a.step, @name, @type, @path, @object_id, @files, @bytes, @sha256
FROM pipelines.step_attempts a WHERE a.org_id = @org_id AND a.id = @attempt_id AND a.flight_id = @flight_id
ON CONFLICT (org_id, attempt_id, name) DO NOTHING;

-- name: OutputsOfAttempt :many
-- The outputs of one attempt, by name.
SELECT * FROM pipelines.outputs WHERE org_id = @org_id AND attempt_id = @attempt_id ORDER BY name LIMIT 100;

-- name: OutputsForSteps :many
-- What the steps named handed on in a Flight: the outputs of the latest attempt of each, by step and name. A step has at most ten.
SELECT o.* FROM pipelines.outputs o JOIN pipelines.step_attempts a ON a.org_id = o.org_id AND a.id = o.attempt_id
WHERE o.org_id = @org_id AND o.flight_id = @flight_id AND o.step = ANY(@steps::text[])
    AND NOT EXISTS (SELECT 1 FROM pipelines.step_attempts n WHERE n.org_id = a.org_id AND n.flight_id = a.flight_id AND n.step = a.step AND n.attempt > a.attempt)
ORDER BY o.step, o.name
LIMIT 10000;

-- name: OutputObjectsOfAttempts :many
-- The stored objects the outputs of some attempts hold, each with its attempt. An attempt that was taken over holds none: the one that ran does.
SELECT x.attempt_id, x.object_id FROM pipelines.outputs x JOIN pipelines.step_attempts a ON a.org_id = x.org_id AND a.id = x.attempt_id
WHERE x.org_id = @org_id AND x.attempt_id = ANY(@attempt_ids::uuid[]) AND a.taken_from IS NULL;

-- name: TakeOverOutput :execrows
-- An output of an attempt, shown by the attempt that takes it over: the stored object is the same.
INSERT INTO pipelines.outputs (org_id, id, flight_id, attempt_id, step, name, type, path, object_id, files, bytes, sha256, created_at)
SELECT n.org_id, @id, n.flight_id, n.id, n.step, x.name, x.type, x.path, x.object_id, x.files, x.bytes, x.sha256, x.created_at
FROM pipelines.outputs x JOIN pipelines.step_attempts n ON n.org_id = x.org_id AND n.id = @attempt_id
WHERE x.org_id = @org_id AND x.attempt_id = @source_id AND x.name = @name;

-- name: GetOutput :one
-- One output, by its id.
SELECT * FROM pipelines.outputs WHERE org_id = @org_id AND id = @id;
