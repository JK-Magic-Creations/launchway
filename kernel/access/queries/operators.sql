-- name: CountOperators :one
-- How many operators the installation has.
SELECT count(*) FROM kernel.operators;

-- name: InsertOperator :exec
-- A new operator. Only one may have the origin first_operator (a unique index).
INSERT INTO kernel.operators (id, origin, handle_sealed) VALUES (@id, @origin, @handle_sealed);

-- name: GetOperator :one
-- An operator, for its user handle and its state.
SELECT id, state, handle_sealed FROM kernel.operators WHERE id = @id;
