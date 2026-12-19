-- name: InsertServiceAccount :exec
-- A new service account of the Organization, active.
INSERT INTO kernel.service_accounts (org_id, id, kind, name, role, created_at)
VALUES (@org_id, @id, @kind, @name, @role, @now::timestamptz);

-- name: GetServiceAccount :one
-- A service account of the Organization by its id: what makes a token for it, and whether the account is still active.
SELECT id, kind, name, role, state, created_at, disabled_at FROM kernel.service_accounts WHERE org_id = @org_id AND id = @id;

-- name: InsertAuth :exec
-- A new API token of the Organization: only the sealed verifier of its secret is kept.
INSERT INTO kernel.tokens (org_id, id, holder_kind, holder_id, scheme, name, role, verifier_sealed, created_at, expires_at, created_by_kind, created_by)
VALUES (@org_id, @id, @holder_kind, @holder_id, @scheme, @name, @role, @verifier_sealed, @now::timestamptz, @expires_at, @created_by_kind, @created_by);

-- name: GetAuth :one
-- A token of the Organization by the id its text carries: the holder, grant and sealed verifier every request that carries it is
-- judged on, and, for a service account's token, the kind of the account (service or agent), which names the caller in the ledger.
SELECT t.id, t.holder_kind, t.holder_id, t.scheme, t.role, t.verifier_sealed, t.expires_at, t.revoked_at,
       COALESCE((SELECT a.kind FROM kernel.service_accounts a WHERE a.org_id = t.org_id AND a.id = t.holder_id), '')::text AS account_kind
FROM kernel.tokens t WHERE t.org_id = @org_id AND t.id = @id;

-- name: RevokeAuth :one
-- Revokes a token of the Organization that is not yet revoked, and says whose it was; no row when it is revoked already or not there.
UPDATE kernel.tokens SET revoked_at = @now::timestamptz, revoke_reason = @reason::text
WHERE org_id = @org_id AND id = @id AND revoked_at IS NULL
RETURNING holder_kind, holder_id, scheme;

-- name: EndHolderAuths :many
-- Revokes every token a member or a service account of the Organization holds that is not yet revoked, and names them.
UPDATE kernel.tokens SET revoked_at = @now::timestamptz, revoke_reason = @reason::text
WHERE org_id = @org_id AND holder_kind = @holder_kind AND holder_id = @holder_id AND revoked_at IS NULL
RETURNING id, scheme;

-- name: DisableServiceAccount :one
-- Disables an active service account of the Organization, and says it did; no row when it is disabled already or not there. The
-- account's tokens end with it (EndHolderAuths), in the same transaction.
UPDATE kernel.service_accounts SET state = 'disabled', disabled_at = @now::timestamptz
WHERE org_id = @org_id AND id = @id AND state = 'active'
RETURNING id;

-- name: UpsertAuthUse :exec
-- What a server noted of the use of a token since it last wrote: when it was last used, from where, and how many requests were
-- made in the hour the count is for (added to what another server wrote for the same hour, replacing the count of an earlier
-- hour). The time of the last use only moves forward, and the address of a row that exists is left to SetAuthUseAddress, which
-- moves it only for the use that is the last.
INSERT INTO kernel.token_use (org_id, id, used_at, uses_hour, hour_at, last_addr_sealed)
VALUES (@org_id, @id, @used_at, @uses, @hour_at, @last_addr_sealed)
ON CONFLICT (org_id, id) DO UPDATE SET
    used_at = GREATEST(kernel.token_use.used_at, excluded.used_at),
    uses_hour = CASE
        WHEN kernel.token_use.hour_at = excluded.hour_at THEN kernel.token_use.uses_hour + excluded.uses_hour
        WHEN kernel.token_use.hour_at < excluded.hour_at THEN excluded.uses_hour
        ELSE kernel.token_use.uses_hour END,
    hour_at = GREATEST(kernel.token_use.hour_at, excluded.hour_at);

-- name: SetAuthUseAddress :exec
-- Moves the address a token was last used from to the one of the use at the time given, unless a later use is the row's: a write
-- of an older use never puts its address over a newer one.
UPDATE kernel.token_use SET last_addr_sealed = @last_addr_sealed
WHERE org_id = @org_id AND id = @id AND used_at = @used_at;

-- name: GetAuthUse :one
-- When a token was last used, how often in its current hour, and the address it was last used from, sealed.
SELECT used_at, uses_hour, hour_at, last_addr_sealed FROM kernel.token_use WHERE org_id = @org_id AND id = @id;

