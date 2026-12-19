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
-- row when it had ended (a cancel reached it first).
UPDATE pipelines.step_attempts
SET status = @status, exit_code = sqlc.narg('exit_code')::int, image_reference = sqlc.narg('image_reference'), cause = sqlc.narg('cause'),
    finished_at = now()
WHERE org_id = @org_id AND id = @id AND status IN ('queued', 'claimed', 'running')
RETURNING *;
