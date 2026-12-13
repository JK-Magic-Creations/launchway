-- name: CountOperators :one
-- How many operators the installation has.
SELECT count(*) FROM kernel.operators;

-- name: InsertOperator :exec
-- A new operator. Only one may have the origin first_operator (a unique index).
INSERT INTO kernel.operators (id, origin, handle_sealed) VALUES (@id, @origin, @handle_sealed);

-- name: GetOperator :one
-- An operator, for its user handle and its state.
SELECT id, state, handle_sealed FROM kernel.operators WHERE id = @id;

-- name: LockOperator :one
-- Locks the operator's row for the rest of the transaction, so changes to the operator's passkeys are made one after the other.
SELECT id FROM kernel.operators WHERE id = @id FOR UPDATE;
