-- name: CountPlatformRoleServers :one
-- How many servers the platform has that are not revoked, counting no more than the limit: the bound on what an operator may
-- register. A revoked server takes no place.
SELECT count(*)::int8 AS n FROM (SELECT 1 FROM kernel.role_servers WHERE owner_org_id IS NULL AND state <> 'revoked' LIMIT @row_limit::int4) AS bounded;

-- name: CountOwnerRoleServers :one
-- How many servers an Organization has that are not revoked, counting no more than the limit: the bound on what it may register.
-- A revoked server takes no place.
SELECT count(*)::int8 AS n FROM (SELECT 1 FROM kernel.role_servers WHERE owner_org_id = @owner_org_id AND state <> 'revoked' LIMIT @row_limit::int4) AS bounded;

-- name: CountHeldPlatformRoleServers :one
-- How many servers the platform holds, revoked ones included, counting no more than the limit: the bound on the rows that revoked
-- servers leave until their erasure removes them.
SELECT count(*)::int8 AS n FROM (SELECT 1 FROM kernel.role_servers WHERE owner_org_id IS NULL LIMIT @row_limit::int4) AS bounded;

-- name: CountHeldOwnerRoleServers :one
-- How many servers an Organization holds, revoked ones included, counting no more than the limit.
SELECT count(*)::int8 AS n FROM (SELECT 1 FROM kernel.role_servers WHERE owner_org_id = @owner_org_id LIMIT @row_limit::int4) AS bounded;

-- name: InsertRoleServer :exec
-- A new role server, pending.
INSERT INTO kernel.role_servers (id, role, name, run_by, owner_org_id, created_at, updated_at)
VALUES (@id, @role, @name, @run_by, @owner_org_id, @now::timestamptz, @now::timestamptz);

-- name: GetRoleServer :one
-- A role server by its id.
SELECT id, role, name, run_by, owner_org_id, state, grant_version, version, created_at, updated_at, revoked_at, revoke_reason
FROM kernel.role_servers WHERE id = @id;

-- name: LockRoleServer :one
-- A role server by its id, locked for the rest of the transaction: what a join, an issue and a revocation take first, so they take
-- their turns one at a time for the server.
SELECT id, role, name, run_by, owner_org_id, state, grant_version, version, created_at, updated_at, revoked_at, revoke_reason
FROM kernel.role_servers WHERE id = @id FOR UPDATE;

-- name: ListPlatformRoleServers :many
-- The platform's servers after a server id, at most the limit, in id order.
SELECT id, role, name, run_by, owner_org_id, state, grant_version, version, created_at, updated_at, revoked_at, revoke_reason
FROM kernel.role_servers WHERE owner_org_id IS NULL AND id > @after ORDER BY id LIMIT @row_limit::int4;

-- name: ListOwnerRoleServers :many
-- An Organization's servers after a server id, at most the limit, in id order.
SELECT id, role, name, run_by, owner_org_id, state, grant_version, version, created_at, updated_at, revoked_at, revoke_reason
FROM kernel.role_servers WHERE owner_org_id = @owner_org_id AND id > @after ORDER BY id LIMIT @row_limit::int4;

-- name: RevokeRoleServer :execrows
-- Revokes a server that is not revoked yet; nothing when it is.
UPDATE kernel.role_servers SET state = 'revoked', revoked_at = @now::timestamptz, revoke_reason = @reason::text, version = version + 1, updated_at = @now::timestamptz
WHERE id = @id AND state <> 'revoked';

-- name: RevokeRoleServerReplicas :execrows
-- Revokes every replica of a server that is not revoked yet, with the reason; at most 256 rows, which the server may never exceed.
UPDATE kernel.role_replicas SET state = 'revoked', revoked_at = @now::timestamptz, revoke_reason = @reason::text, version = version + 1, updated_at = @now::timestamptz
WHERE server_id = @server_id AND state <> 'revoked';

-- name: RevokeOwnerRoleServers :many
-- Revokes a batch of the servers an Organization owns that are not revoked yet, skipping a row another transaction holds, and names
-- them: the Organization's deletion has begun.
UPDATE kernel.role_servers SET state = 'revoked', revoked_at = @now::timestamptz, revoke_reason = 'organization_deleted', version = version + 1, updated_at = @now::timestamptz
WHERE id IN (
    SELECT s.id FROM kernel.role_servers s WHERE s.owner_org_id = @owner_org_id AND s.state <> 'revoked' ORDER BY s.id LIMIT @row_limit::int4 FOR UPDATE SKIP LOCKED
)
RETURNING id;

-- name: RevokeServersReplicas :execrows
-- Revokes every replica of the servers named that is not revoked yet, with the reason.
UPDATE kernel.role_replicas SET state = 'revoked', revoked_at = @now::timestamptz, revoke_reason = @reason::text, version = version + 1, updated_at = @now::timestamptz
WHERE server_id = ANY(@server_ids::uuid[]) AND state <> 'revoked';

-- name: AnyLiveOwnerRoleServer :one
-- Whether an Organization still owns a server that is not revoked.
SELECT EXISTS (SELECT 1 FROM kernel.role_servers WHERE owner_org_id = @owner_org_id AND state <> 'revoked') AS live;

-- name: CountRoleReplicas :one
-- How many replicas a server has that are not revoked, counting no more than the limit: the bound on what may join it. A revoked
-- replica takes no place, and neither does a pending one that has waited too long, so replicas that expired and joined again do not
-- lock the server out; the sweep removes them in time.
SELECT count(*)::int8 AS n FROM (
    SELECT 1 FROM kernel.role_replicas WHERE server_id = @server_id AND state <> 'revoked' AND NOT (state = 'pending' AND created_at < @pending_before::timestamptz) LIMIT @row_limit::int4
) AS bounded;

-- name: RejectPendingRoleReplicas :execrows
-- Refuses a batch of the pending replicas of a server, at most the limit; how many were. The ones that can still be confirmed come
-- first, then the ones that waited too long and are not swept yet, each in id order, so the live ones are always refused: they are
-- at most what a server may hold, and the expired ones that crowd the rest are refused after them.
UPDATE kernel.role_replicas SET state = 'revoked', revoked_at = @now::timestamptz, revoke_reason = 'rejected', version = version + 1, updated_at = @now::timestamptz
WHERE id IN (
    SELECT r.id FROM kernel.role_replicas r WHERE r.server_id = @server_id AND r.state = 'pending'
    ORDER BY (r.created_at < @pending_before::timestamptz), r.id LIMIT @row_limit::int4 FOR UPDATE
);

-- name: SweepPendingRoleReplicas :execrows
-- Removes a batch of the replicas that joined before the time given and were never confirmed or refused, skipping a row another
-- transaction holds: a confirmation of one is refused already.
DELETE FROM kernel.role_replicas WHERE id IN (
    SELECT r.id FROM kernel.role_replicas r WHERE r.state = 'pending' AND r.created_at < @before::timestamptz ORDER BY r.created_at LIMIT @row_limit::int4 FOR UPDATE SKIP LOCKED
);

-- name: InsertRoleReplica :exec
-- A new replica, pending.
INSERT INTO kernel.role_replicas (id, server_id, public_key, key_expires_at, versions, created_at, updated_at)
VALUES (@id, @server_id, @public_key, @key_expires_at, @versions::text[], @now::timestamptz, @now::timestamptz);

-- name: GetRoleReplica :one
-- A replica by its id.
SELECT id, server_id, public_key, key_version, key_expires_at, state, versions, version, created_at, updated_at,
       confirmed_at, confirmed_by_kind, confirmed_by, revoked_at, revoke_reason, previous_public_key, previous_key_version, previous_key_used_at, rotated_at
FROM kernel.role_replicas WHERE id = @id;

-- name: LockRoleReplica :one
-- A replica by its id, locked for the rest of the transaction: no other statement of the transaction locks a row of its server
-- after it, so the order of the locks of a replica and its server is the same everywhere.
SELECT id, server_id, public_key, key_version, key_expires_at, state, versions, version, created_at, updated_at,
       confirmed_at, confirmed_by_kind, confirmed_by, revoked_at, revoke_reason, previous_public_key, previous_key_version, previous_key_used_at, rotated_at
FROM kernel.role_replicas WHERE id = @id FOR UPDATE;

-- name: ListRoleReplicas :many
-- The replicas of a server after a replica id, at most the limit, in id order.
SELECT id, server_id, public_key, key_version, key_expires_at, state, versions, version, created_at, updated_at,
       confirmed_at, confirmed_by_kind, confirmed_by, revoked_at, revoke_reason, previous_public_key, previous_key_version, previous_key_used_at, rotated_at
FROM kernel.role_replicas WHERE server_id = @server_id AND id > @after ORDER BY id LIMIT @row_limit::int4;

-- name: ConfirmRoleReplica :execrows
-- Makes a pending replica active, by whom and when; nothing when it is not pending.
UPDATE kernel.role_replicas SET state = 'active', confirmed_at = @now::timestamptz, confirmed_by_kind = @by_kind, confirmed_by = @by, version = version + 1, updated_at = @now::timestamptz
WHERE id = @id AND state = 'pending';

-- name: RevokeRoleReplica :execrows
-- Revokes a replica that is not revoked yet, with the reason; nothing when it is.
UPDATE kernel.role_replicas SET state = 'revoked', revoked_at = @now::timestamptz, revoke_reason = @reason::text, version = version + 1, updated_at = @now::timestamptz
WHERE id = @id AND state <> 'revoked';

-- name: CountRoleJoinCodes :one
-- How many codes a server has that can still join (not voided, not used up, not expired) and how many rows it holds that the sweep has
-- not removed, each counting no more than its limit: the two bounds on what may be issued.
SELECT
    (SELECT count(*) FROM (SELECT 1 FROM kernel.role_join_codes WHERE server_id = @of_server::uuid AND voided_at IS NULL AND uses_left > 0 AND expires_at > @now::timestamptz LIMIT @live_limit::int4) AS live_bounded)::int8 AS live,
    (SELECT count(*) FROM (SELECT 1 FROM kernel.role_join_codes WHERE server_id = @of_server::uuid LIMIT @held_limit::int4) AS held_bounded)::int8 AS held;

-- name: InsertRoleJoinCode :exec
-- A new join code of a server: only the sealed verifier of its secret is kept.
INSERT INTO kernel.role_join_codes (id, server_id, verifier_sealed, uses, uses_left, created_at, expires_at, issued_by_kind, issued_by)
VALUES (@id, @server_id, @verifier_sealed, @uses, @uses, @now::timestamptz, @expires_at, @issued_by_kind, @issued_by);

-- name: GetRoleJoinTarget :one
-- The server a code names and who owns it, without the code's secret: what says in which transaction the code is tried.
SELECT c.server_id, s.run_by, s.owner_org_id
FROM kernel.role_join_codes c JOIN kernel.role_servers s ON s.id = c.server_id WHERE c.id = @id;

-- name: ReadRoleJoinCode :one
-- A code of a server by its id, locked for the rest of the transaction so two joins take their uses one after the other.
SELECT id, server_id, verifier_sealed, uses_left, expires_at, voided_at FROM kernel.role_join_codes WHERE id = @id AND server_id = @server_id FOR UPDATE;

-- name: UseRoleJoinCode :execrows
-- Takes one use of a code that is not voided, not used up and not expired; nothing otherwise.
UPDATE kernel.role_join_codes SET uses_left = uses_left - 1
WHERE id = @id AND uses_left > 0 AND voided_at IS NULL AND expires_at > @now::timestamptz;

-- name: GetRoleJoinCode :one
-- A code by its id with its server's owner, for the one who voids it.
SELECT c.id, c.server_id, c.uses_left, c.expires_at, c.voided_at, s.owner_org_id
FROM kernel.role_join_codes c JOIN kernel.role_servers s ON s.id = c.server_id WHERE c.id = @id;

-- name: VoidRoleJoinCode :execrows
-- Voids a code that is not voided yet; nothing when it is.
UPDATE kernel.role_join_codes SET voided_at = @now::timestamptz WHERE id = @id AND voided_at IS NULL;

-- name: VoidRoleJoinCodesMadeBy :many
-- Voids every join code a member issued for the servers of their Organization that a replica could still join with, and names them.
UPDATE kernel.role_join_codes SET voided_at = @now::timestamptz
WHERE server_id IN (SELECT s.id FROM kernel.role_servers s WHERE s.owner_org_id = @of_org::uuid) AND issued_by_kind = 'person' AND issued_by = @issued_by
    AND voided_at IS NULL AND uses_left > 0 AND expires_at > @now::timestamptz
RETURNING id, server_id;

-- name: SweepRoleJoinCodes :execrows
-- Removes a batch of the codes that expired a day ago or more, skipping a row another transaction holds.
DELETE FROM kernel.role_join_codes WHERE id IN (
    SELECT c.id FROM kernel.role_join_codes c WHERE c.expires_at < @before::timestamptz ORDER BY c.expires_at LIMIT @row_limit::int4 FOR UPDATE SKIP LOCKED
);

-- name: MarkRoleServerReady :execrows
-- Test support only: nothing in production calls it. R2b replaces it with the move that the self-check of a server's first replica
-- gates.
-- Makes a pending server ready: the move the self-check of its first replica makes; nothing when it is not pending.
UPDATE kernel.role_servers SET state = 'ready', version = version + 1, updated_at = @now::timestamptz WHERE id = @id AND state = 'pending';

-- name: SweepRoleReplicas :execrows
-- Removes a batch of the replicas revoked before the time given, skipping a row another transaction holds: a revoked replica is
-- refused already, so its row is only history.
DELETE FROM kernel.role_replicas WHERE id IN (
    SELECT r.id FROM kernel.role_replicas r WHERE r.revoked_at IS NOT NULL AND r.revoked_at < @before::timestamptz ORDER BY r.revoked_at LIMIT @row_limit::int4 FOR UPDATE SKIP LOCKED
);
