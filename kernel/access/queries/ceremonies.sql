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
