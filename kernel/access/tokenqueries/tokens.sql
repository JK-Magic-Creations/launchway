-- name: InsertServiceAccount :exec
-- A new service account of the Organization, active.
INSERT INTO kernel.service_accounts (org_id, id, kind, name, role, created_at)
VALUES (@org_id, @id, @kind, @name, @role, @now::timestamptz);

-- name: GetServiceAccount :one
-- A service account of the Organization by its id: what makes a token for it, and whether the account is still active.
SELECT id, kind, name, role, state, created_at, disabled_at, created_by FROM kernel.service_accounts WHERE org_id = @org_id AND id = @id;

-- name: HoldServiceAccount :one
-- The service account that makes a change, held against a disabling until the end of the transaction (FOR SHARE).
SELECT role, state FROM kernel.service_accounts WHERE org_id = @org_id AND id = @id FOR SHARE;

-- name: LockServiceAccount :one
-- A service account of the Organization, locked against a change until the end of the transaction (FOR NO KEY UPDATE): a token made for it
-- is written while the lock is held, so a disabling that comes beside it waits for the token and ends it, and two tokens made for it
-- at once are made one after the other, which keeps the count of live tokens exact. A mint takes only this row, so it cannot wait
-- for a disabling that waits for it.
SELECT id, kind, name, role, state, created_at, disabled_at, created_by FROM kernel.service_accounts WHERE org_id = @org_id AND id = @id FOR NO KEY UPDATE;

-- name: InsertServiceAccountOnce :execrows
-- A new service account of the Organization, active, unless its name is taken: no row is written then.
INSERT INTO kernel.service_accounts (org_id, id, kind, name, role, created_at, created_by)
VALUES (@org_id, @id, @kind, @name, @role, @now::timestamptz, sqlc.narg('created_by'))
ON CONFLICT (org_id, name) DO NOTHING;

-- name: ListServiceAccounts :many
-- The service accounts of the Organization after an account id, in id order: at most row_limit. Read by the primary key.
SELECT id, kind, name, role, state, created_at, disabled_at, created_by FROM kernel.service_accounts WHERE org_id = @org_id AND id > @after ORDER BY id LIMIT @row_limit;

-- name: ListHolderAuths :many
-- The tokens a member or a service account of the Organization holds, live or ended, after a token id, in id order: at most
-- row_limit, each with when it was last used. Read by the index on the holder, and by the primary key of the use.
SELECT t.id, t.scheme, t.name, t.role, t.created_at, t.expires_at, t.revoked_at, t.revoke_reason, t.connection_id, u.used_at AS last_used_at
FROM kernel.tokens t LEFT JOIN kernel.token_use u ON u.org_id = t.org_id AND u.id = t.id
WHERE t.org_id = @org_id AND t.holder_kind = @holder_kind AND t.holder_id = @holder_id AND t.id > @after
ORDER BY t.id LIMIT @row_limit;

-- name: GetHolderAuth :one
-- A token of the Organization that is held by the holder named, with when it was last used: none for a token of another holder.
SELECT t.id, t.holder_kind, t.holder_id, t.scheme, t.name, t.role, t.created_at, t.expires_at, t.revoked_at, t.revoke_reason, u.used_at AS last_used_at
FROM kernel.tokens t LEFT JOIN kernel.token_use u ON u.org_id = t.org_id AND u.id = t.id
WHERE t.org_id = @org_id AND t.id = @id AND t.holder_kind = @holder_kind AND t.holder_id = @holder_id;

-- name: CountLiveHolderAuths :one
-- How many live tokens (neither revoked nor expired) a holder has, counted to row_limit and no further: the caller holds the holder's
-- row, so the count cannot change under it. Read by the index on the holder.
SELECT count(*)::int8 FROM (
    SELECT 1 FROM kernel.tokens
    WHERE org_id = @org_id AND holder_kind = @holder_kind AND holder_id = @holder_id AND revoked_at IS NULL AND expires_at > @now::timestamptz
    LIMIT @row_limit::int8
) live;

-- name: CountActiveServiceAccounts :one
-- How many active service accounts the Organization has, counted to row_limit and no further. Read by the primary key.
SELECT count(*)::int8 FROM (
    SELECT 1 FROM kernel.service_accounts WHERE org_id = @org_id AND state = 'active' LIMIT @row_limit::int8
) active;

-- name: InsertAuth :exec
-- A new API token of the Organization: only the sealed verifier of its secret is kept.
INSERT INTO kernel.tokens (org_id, id, holder_kind, holder_id, scheme, name, role, verifier_sealed, created_at, expires_at, created_by_kind, created_by, connection_id)
VALUES (@org_id, @id, @holder_kind, @holder_id, @scheme, @name, @role, @verifier_sealed, @now::timestamptz, @expires_at, @created_by_kind, @created_by, @connection_id);

-- name: GetAuth :one
-- A token of the Organization by the id its text carries: the holder, grant and sealed verifier every request that carries it is
-- judged on, and, for a service account's token, the kind of the account (service or agent), which names the caller in the ledger.
SELECT t.id, t.holder_kind, t.holder_id, t.scheme, t.role, t.verifier_sealed, t.expires_at, t.revoked_at, t.name, t.created_by_kind,
       COALESCE((SELECT a.kind FROM kernel.service_accounts a WHERE a.org_id = t.org_id AND a.id = t.holder_id), '')::text AS account_kind
FROM kernel.tokens t WHERE t.org_id = @org_id AND t.id = @id;

-- name: RevokeAuth :one
-- Revokes a token of the Organization that is not yet revoked, and says whose it was; no row when it is revoked already or not there.
UPDATE kernel.tokens SET revoked_at = @now::timestamptz, revoke_reason = @reason::text
WHERE org_id = @org_id AND id = @id AND revoked_at IS NULL
RETURNING holder_kind, holder_id, scheme;

-- name: EndHolderAuths :many
-- Revokes every token a member or a service account of the Organization holds that is neither revoked nor expired, and names them: a
-- token that expired already has nothing to end and is left as it is.
UPDATE kernel.tokens SET revoked_at = @now::timestamptz, revoke_reason = @reason::text
WHERE org_id = @org_id AND holder_kind = @holder_kind AND holder_id = @holder_id AND revoked_at IS NULL AND expires_at > @now::timestamptz
RETURNING id, scheme;

-- name: EndConnectionAuths :execrows
-- Revokes every live token that members made on the word of a connection of the Organization, whoever holds it. It reads the tokens of the
-- Organization once, when a connection is turned off or removed.
UPDATE kernel.tokens SET revoked_at = @now::timestamptz, revoke_reason = 'revoked'
WHERE org_id = @org_id AND connection_id = @connection_id::uuid AND revoked_at IS NULL AND expires_at > @now::timestamptz;

-- name: EndMakerConnectionAuths :many
-- Revokes every live token one member made on the word of a connection, whoever holds it, and names them.
UPDATE kernel.tokens SET revoked_at = @now::timestamptz, revoke_reason = 'revoked'
WHERE org_id = @org_id AND connection_id = @connection_id::uuid AND created_by = @created_by::uuid AND revoked_at IS NULL AND expires_at > @now::timestamptz
RETURNING id, holder_kind, holder_id;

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

-- name: CountLiveHolderAuthsOfRole :one
-- How many live tokens (neither revoked nor expired) of the grant given a holder has, counted to row_limit and no further. Read by
-- the index on the holder.
SELECT count(*)::int8 FROM (
    SELECT 1 FROM kernel.tokens
    WHERE org_id = @org_id AND holder_kind = @holder_kind AND holder_id = @holder_id AND role = @role AND revoked_at IS NULL AND expires_at > @now::timestamptz
    LIMIT @row_limit::int8
) live;

-- name: ListServiceAuthsMadeBy :many
-- The live tokens of service accounts of the Organization a member made, after a token id, in id order: at most row_limit.
SELECT id, name, created_at FROM kernel.tokens
WHERE org_id = @org_id AND holder_kind = 'service' AND created_by = @created_by::uuid AND revoked_at IS NULL AND expires_at > @now::timestamptz AND id > @after
ORDER BY id LIMIT @row_limit;

-- name: ListServiceAccountsMadeBy :many
-- The active service accounts of the Organization a member made, after an account id, in id order: at most row_limit.
SELECT id, name, created_at FROM kernel.service_accounts
WHERE org_id = @org_id AND created_by = @created_by::uuid AND state = 'active' AND id > @after ORDER BY id LIMIT @row_limit;

-- name: AnyServiceAccountWithoutMaker :one
-- Whether the Organization has an active service account whose maker was not recorded.
SELECT EXISTS (SELECT 1 FROM kernel.service_accounts WHERE org_id = @org_id AND state = 'active' AND created_by IS NULL);

-- name: ListBranchAuths :many
-- The live tokens of an Organization that were given the role of a developer or a maintainer, by id after the one given: what a role that
-- begins to push changes for them.
SELECT id, scheme, role FROM kernel.tokens
WHERE org_id = @org_id AND id > @after AND revoked_at IS NULL AND expires_at > @now::timestamptz AND role IN ('developer', 'maintainer')
ORDER BY id LIMIT @page_size;

-- name: ListBranchServiceAccounts :many
-- The active service accounts and agents of an Organization with the role of a developer or a maintainer, by id after the one given.
SELECT id, kind, role FROM kernel.service_accounts
WHERE org_id = @org_id AND id > @after AND state = 'active' AND role IN ('developer', 'maintainer')
ORDER BY id LIMIT @page_size;

-- name: GetLiveDelegation :one
-- The delegation of a token that has not ended, with its maker. Read by the unique index of the live ones.
SELECT d.id, d.maker_id, d.is_everything, d.areas, d.secrets, d.allow_mcp, d.allow_irreversible, d.networks, d.created_at, d.expires_at FROM kernel.delegations d
WHERE d.org_id = @org_id AND d.token_id = @token_id AND d.ended_at IS NULL AND d.expires_at > @now::timestamptz;

-- name: HoldLiveDelegation :one
-- GetLiveDelegation, holding the row until the transaction ends: ending it waits for the decision it is making.
SELECT d.id, d.maker_id, d.is_everything, d.areas, d.secrets, d.allow_mcp, d.allow_irreversible, d.networks, d.created_at, d.expires_at FROM kernel.delegations d
WHERE d.org_id = @org_id AND d.token_id = @token_id AND d.ended_at IS NULL AND d.expires_at > @now::timestamptz FOR SHARE;

-- name: GetDelegation :one
-- A delegation by its id, ended or not: what a join code made by it stands on.
SELECT token_id, maker_id, created_at, expires_at, ended_at FROM kernel.delegations WHERE org_id = @org_id AND id = @id;

-- name: InsertDelegation :exec
INSERT INTO kernel.delegations (org_id, id, token_id, maker_id, is_everything, areas, secrets, allow_mcp, allow_irreversible, networks, created_at, expires_at)
VALUES (@org_id, @id, @token_id, @maker_id, @is_everything, @areas, @secrets, @allow_mcp, @allow_irreversible, @networks, @now::timestamptz, @expires_at);

-- name: EndLiveDelegation :many
-- Ends the live delegation of a token, before another is made for it, and names it.
UPDATE kernel.delegations SET ended_at = @now::timestamptz, ended_by = @ended_by::uuid
WHERE org_id = @org_id AND token_id = @token_id AND ended_at IS NULL RETURNING id, maker_id;

-- name: EndDelegations :many
-- Ends the live delegations of a maker (every maker's when none is named), or the one of them named (only_id), and names them.
UPDATE kernel.delegations SET ended_at = @now::timestamptz, ended_by = @ended_by::uuid
WHERE org_id = @org_id AND ended_at IS NULL AND (sqlc.narg('maker_id')::uuid IS NULL OR maker_id = sqlc.narg('maker_id')::uuid)
  AND (sqlc.narg('only_id')::uuid IS NULL OR id = sqlc.narg('only_id')::uuid)
RETURNING id, maker_id;

-- name: ListDelegations :many
-- The delegations a member made (every member's when none is named), newest ids last, after an id: at most row_limit, each with how
-- often it was used.
SELECT d.id, d.maker_id, d.token_id, d.is_everything, d.allow_irreversible, d.areas, d.secrets, d.allow_mcp, d.networks, d.created_at, d.expires_at, d.ended_at,
       (SELECT count(*) FROM kernel.delegation_uses u WHERE u.org_id = d.org_id AND u.delegation_id = d.id)::int8 AS uses
FROM kernel.delegations d WHERE d.org_id = @org_id AND (sqlc.narg('maker_id')::uuid IS NULL OR d.maker_id = sqlc.narg('maker_id')::uuid)
  AND d.id > @after ORDER BY d.id LIMIT @row_limit;

-- name: InsertDelegationUse :exec
INSERT INTO kernel.delegation_uses (org_id, id, delegation_id, operation, request_ref, used_at) VALUES (@org_id, @id, @delegation_id, @operation, @request_ref, @now::timestamptz);
