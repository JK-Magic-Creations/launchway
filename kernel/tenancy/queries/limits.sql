-- name: FindLimit :many
-- The Organization's own amount for a limit, if the operator set one: no row means the default.
SELECT amount FROM kernel.organization_limits WHERE org_id = @org_id AND limit_key = @limit_key LIMIT 1;

-- name: SetLimit :one
INSERT INTO kernel.organization_limits (org_id, id, limit_key, amount)
VALUES (@org_id, @id, @limit_key, @amount)
ON CONFLICT (org_id, limit_key) DO UPDATE SET amount = EXCLUDED.amount, updated_at = now()
RETURNING amount;
