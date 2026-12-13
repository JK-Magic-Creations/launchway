-- name: InsertKey :exec
-- A passkey of an operator. Its credential id is unique across the installation (a unique constraint).
INSERT INTO kernel.operator_passkeys (id, operator_id, credential, public_key, algorithm, sign_count, aaguid, is_backup_eligible, is_backed_up)
VALUES (@id, @operator_id, @credential, @public_key, @algorithm, @sign_count, @aaguid, @is_backup_eligible, @is_backed_up);

-- name: GetKeyByID :one
-- The passkey a sign-in names by its credential id.
SELECT id, operator_id, public_key, sign_count, is_backup_eligible
FROM kernel.operator_passkeys
WHERE credential = @credential;

-- name: UseKey :execrows
-- A sign-in with the passkey: its counter, its backup state and when it was used. It changes the row only if the counter is still
-- what the sign-in read, so two sign-ins that raced cannot both count.
UPDATE kernel.operator_passkeys
SET sign_count = @sign_count, is_backed_up = @is_backed_up, last_used_at = @used_at::timestamptz
WHERE id = @id AND sign_count = @read_count;

-- name: ListKeys :many
-- The passkeys of an operator, oldest first: at most 100.
SELECT id, algorithm, aaguid, is_backup_eligible, is_backed_up, created_at, last_used_at
FROM kernel.operator_passkeys
WHERE operator_id = @operator_id
ORDER BY created_at, id
LIMIT 100;

-- name: ListKeyIDs :many
-- The credential ids of an operator's passkeys, for the options of a ceremony: at most 100.
SELECT credential FROM kernel.operator_passkeys WHERE operator_id = @operator_id ORDER BY created_at, id LIMIT 100;

-- name: CountKeys :one
-- How many passkeys an operator has.
SELECT count(*) FROM kernel.operator_passkeys WHERE operator_id = @operator_id;

-- name: DeleteKey :execrows
-- Removes a passkey of the operator; another operator's passkey is not found.
DELETE FROM kernel.operator_passkeys WHERE id = @id AND operator_id = @operator_id;

-- name: DeleteOperatorKeys :many
-- Removes every passkey of the operator (a recovery replaces them), and returns their ids.
DELETE FROM kernel.operator_passkeys WHERE operator_id = @operator_id RETURNING id;
