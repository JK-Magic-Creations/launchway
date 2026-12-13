-- name: VoidLiveCodes :execrows
-- Voids the live code, if there is one: a new code replaces it.
UPDATE kernel.host_codes SET live = NULL, voided_at = @now::timestamptz WHERE live = 1;

-- name: InsertHostCode :exec
-- A new code, the live one.
INSERT INTO kernel.host_codes (id, purpose, operator_id, verifier_sealed, live, expires_at)
VALUES (@id, @purpose, @operator_id, @verifier_sealed, 1, @expires_at);

-- name: GetLiveCode :one
-- The live code, locked for the rest of the transaction so two redemptions are taken one after the other.
SELECT id, purpose, operator_id, verifier_sealed, attempts, expires_at
FROM kernel.host_codes
WHERE live = 1
FOR UPDATE;

-- name: CountAttempt :exec
-- A wrong try of the live code; the fifth voids it.
UPDATE kernel.host_codes SET attempts = attempts + 1 WHERE id = @id AND live = 1;

-- name: VoidCode :exec
-- Voids a code, used up by wrong tries.
UPDATE kernel.host_codes SET live = NULL, voided_at = @now::timestamptz WHERE id = @id AND live = 1;

-- name: UseCode :execrows
-- Uses a code: it must still be the live one and not expired.
UPDATE kernel.host_codes SET live = NULL, used_at = @now::timestamptz WHERE id = @id AND live = 1 AND expires_at > @now;
