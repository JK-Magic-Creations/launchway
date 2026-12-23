-- name: InsertCeremony :exec
-- A ceremony that has started.
INSERT INTO kernel.ceremonies (id, kind, challenge, binding_sealed, handle_sealed, session_id, host_code_id, operator_id, expires_at)
VALUES (@id, @kind, @challenge, @binding_sealed, @handle_sealed, @session_id, @host_code_id, @operator_id, @expires_at);

-- name: GetCeremony :one
-- A ceremony that has not been used, locked for the rest of the transaction.
SELECT id, kind, challenge, binding_sealed, handle_sealed, session_id, host_code_id, operator_id, expires_at
FROM kernel.ceremonies
WHERE id = @id AND used_at IS NULL
FOR UPDATE;

-- name: UseCeremony :execrows
-- Uses a ceremony, once.
UPDATE kernel.ceremonies SET used_at = @now::timestamptz WHERE id = @id AND used_at IS NULL;

-- name: SpendCeremony :execrows
-- The row of a ceremony that was held in its cookie, written at its end and already used: no row means it was used before.
INSERT INTO kernel.ceremonies (id, kind, challenge, binding_sealed, handle_sealed, host_code_id, operator_id, expires_at, used_at)
VALUES (@id, @kind, @challenge, @binding_sealed, @handle_sealed, @host_code_id, @operator_id, @expires_at, @used_at)
ON CONFLICT (id) DO NOTHING;

-- name: CountCeremonies :one
-- How many ceremonies are kept, of operators and of people: what a test reads to see that a start keeps nothing.
SELECT (SELECT count(*) FROM kernel.ceremonies) + (SELECT count(*) FROM kernel.person_ceremonies);
