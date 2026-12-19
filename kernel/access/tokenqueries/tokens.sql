-- name: InsertServiceAccount :exec
-- A new service account of the Organization, active.
INSERT INTO kernel.service_accounts (org_id, id, kind, name, role, created_at)
VALUES (@org_id, @id, @kind, @name, @role, @now::timestamptz);

-- name: GetServiceAccount :one
-- A service account of the Organization by its id: what makes a token for it, and whether the account is still active.
SELECT id, kind, name, role, state, created_at, disabled_at FROM kernel.service_accounts WHERE org_id = @org_id AND id = @id;

-- name: InsertToken :exec
-- A new API token of the Organization: only the sealed verifier of its secret is kept.
INSERT INTO kernel.tokens (org_id, id, holder_kind, holder_id, scheme, name, role, verifier_sealed, created_at, expires_at, created_by_kind, created_by)
VALUES (@org_id, @id, @holder_kind, @holder_id, @scheme, @name, @role, @verifier_sealed, @now::timestamptz, @expires_at, @created_by_kind, @created_by);

-- name: GetToken :one
-- A token of the Organization by the id its text carries: the holder, grant and sealed verifier every request that carries it is
-- judged on.
SELECT id, holder_kind, holder_id, scheme, role, verifier_sealed, expires_at, revoked_at FROM kernel.tokens WHERE org_id = @org_id AND id = @id;

-- name: RevokeToken :one
-- Revokes a token of the Organization that is not yet revoked, and says whose it was; no row when it is revoked already or not there.
UPDATE kernel.tokens SET revoked_at = @now::timestamptz, revoke_reason = @reason::text
WHERE org_id = @org_id AND id = @id AND revoked_at IS NULL
RETURNING holder_kind, holder_id, scheme;

-- name: EndHolderTokens :many
-- Revokes every token a member or a service account of the Organization holds that is not yet revoked, and names them.
UPDATE kernel.tokens SET revoked_at = @now::timestamptz, revoke_reason = @reason::text
WHERE org_id = @org_id AND holder_kind = @holder_kind AND holder_id = @holder_id AND revoked_at IS NULL
RETURNING id, scheme;
