-- name: InsertPool :exec
-- A new pool of the Organization's Stations.
INSERT INTO kernel.station_pools (org_id, id, name, created_by) VALUES (@org_id, @id, @name, sqlc.narg('created_by'));

-- name: GetPool :one
-- A pool of the Organization by its id.
SELECT id, name, created_at, created_by, serves, serves_sources, (limited_at IS NOT NULL)::boolean AS serves_limited, serves_events, (strict_steps_at IS NULL)::boolean AS installs_allowed FROM kernel.station_pools WHERE org_id = @org_id AND id = @id;

-- name: ListPools :many
-- The pools of the Organization after a pool id, in id order: at most row_limit.
SELECT id, name, created_at, created_by, serves, serves_sources, (limited_at IS NOT NULL)::boolean AS serves_limited, serves_events, (strict_steps_at IS NULL)::boolean AS installs_allowed FROM kernel.station_pools WHERE org_id = @org_id AND id > @after ORDER BY id LIMIT @row_limit;

-- name: GetPoolByName :one
-- A pool of the Organization by its name.
SELECT id, name, created_at, created_by, serves, serves_sources, (limited_at IS NOT NULL)::boolean AS serves_limited, serves_events, (strict_steps_at IS NULL)::boolean AS installs_allowed FROM kernel.station_pools WHERE org_id = @org_id AND name = @name;

-- name: SetPoolServes :execrows
-- Says whose work a pool of the Organization takes, and what may have started it.
UPDATE kernel.station_pools SET serves = @serves::uuid[], serves_sources = @serves_sources::text[], limited_at = CASE WHEN @open::boolean THEN NULL WHEN @limit_to::boolean THEN COALESCE(limited_at, now()) ELSE limited_at END, serves_events = @serves_events::text[] WHERE org_id = @org_id AND id = @id;

-- name: SetPoolInstalls :execrows
-- Whether the steps a pool takes may be root in their containers, and so install packages; strict_steps_at says since when they may not.
UPDATE kernel.station_pools SET strict_steps_at = CASE WHEN @allowed::boolean THEN NULL ELSE COALESCE(strict_steps_at, now()) END WHERE org_id = @org_id AND id = @id;

-- name: PoolPresence :many
-- The labels of the Stations of a pool that are there to take work: not revoked, and seen since the time given or holding an item whose
-- lease has not ended. At most row_limit.
SELECT s.labels FROM kernel.stations s
WHERE s.org_id = @org_id AND s.pool_id = @pool_id AND s.revoked_at IS NULL AND (
    EXISTS (SELECT 1 FROM kernel.station_seen w WHERE w.org_id = s.org_id AND w.id = s.id AND w.seen_at >= @seen_since)
    OR EXISTS (SELECT 1 FROM kernel.station_items i WHERE i.org_id = s.org_id AND i.pool_id = s.pool_id AND i.station_id = s.id
        AND i.state = 'leased' AND i.lease_expires_at > @now::timestamptz))
ORDER BY s.id LIMIT @row_limit;

-- name: InsertJoinCode :exec
-- A new join code for a pool.
INSERT INTO kernel.station_join_codes (org_id, id, pool_id, verifier_sealed, labels, uses_left, expires_at, created_by, delegation_id)
VALUES (@org_id, @id, @pool_id, @verifier_sealed, @labels, @uses_left, @expires_at, sqlc.narg('created_by'), sqlc.narg('delegation_id'));

-- name: ReadJoinCode :one
-- A join code of the Organization, locked for the rest of the transaction so two Stations joining with its last use are taken
-- one after the other.
SELECT id, pool_id, verifier_sealed, labels, uses_left, expires_at, voided_at, created_by, delegation_id FROM kernel.station_join_codes
WHERE org_id = @org_id AND id = @id FOR UPDATE;

-- name: UseJoinCode :execrows
-- Takes one use of a join code: it must have one left, not be voided and not have expired.
UPDATE kernel.station_join_codes SET uses_left = uses_left - 1
WHERE org_id = @org_id AND id = @id AND uses_left > 0 AND voided_at IS NULL AND expires_at > @now;

-- name: VoidJoinCode :execrows
-- Voids a join code that is not yet voided.
UPDATE kernel.station_join_codes SET voided_at = @now::timestamptz WHERE org_id = @org_id AND id = @id AND voided_at IS NULL;

-- name: VoidJoinCodesMadeBy :many
-- Voids every join code of the Organization a member issued that a Station could still join with, and names them.
UPDATE kernel.station_join_codes SET voided_at = @now::timestamptz
WHERE org_id = @org_id AND created_by = @created_by::uuid AND voided_at IS NULL AND uses_left > 0 AND expires_at > @now::timestamptz
RETURNING id;

-- name: VoidJoinCodesByDelegations :many
-- Voids every join code issued under one of the delegations that a Station could still join with, and names them.
UPDATE kernel.station_join_codes SET voided_at = @now::timestamptz
WHERE org_id = @org_id AND delegation_id = ANY (@delegation_ids::uuid[]) AND voided_at IS NULL AND uses_left > 0 AND expires_at > @now::timestamptz
RETURNING id;

-- name: InsertStation :exec
-- A Station that joined a pool with a join code and its public key.
INSERT INTO kernel.stations (org_id, id, pool_id, join_code_id, public_key, labels, joined_at, created_by)
VALUES (@org_id, @id, @pool_id, @join_code_id, @public_key, @labels, @now::timestamptz, sqlc.narg('created_by'));

-- name: GetStation :one
-- A Station of the Organization: its pool, key, labels and whether it was revoked, for every request it signs.
SELECT id, pool_id, public_key, key_version, labels, joined_at, rotated_at, revoked_at FROM kernel.stations
WHERE org_id = @org_id AND id = @id;

-- name: HoldStation :one
-- Takes a shared lock on the Station's row and reads what an item's mutation checks: its key version and whether it was revoked.
-- Revoking and rotating update the same row, so they wait for the transactions that hold it and are waited for by those that take it
-- after: a claim, renewal, finish or hand-back is either wholly before the revocation or sees it.
SELECT key_version, revoked_at FROM kernel.stations WHERE org_id = @org_id AND id = @id FOR SHARE;

-- name: LockStation :one
-- Takes the exclusive lock on the Station's row that a revocation or a rotation holds until it commits.
SELECT key_version FROM kernel.stations WHERE org_id = @org_id AND id = @id FOR UPDATE;

-- name: ListStations :many
-- The Stations of a pool after a Station id, in id order, with when each was last seen: at most row_limit.
SELECT s.id, s.pool_id, s.key_version, s.labels, s.joined_at, s.rotated_at, s.revoked_at, w.seen_at
FROM kernel.stations s LEFT JOIN kernel.station_seen w ON w.org_id = s.org_id AND w.id = s.id
WHERE s.org_id = @org_id AND s.pool_id = @pool_id AND s.id > @after ORDER BY s.id LIMIT @row_limit;

-- name: RevokeStation :execrows
-- Revokes a Station that is not yet revoked.
UPDATE kernel.stations SET revoked_at = @now::timestamptz WHERE org_id = @org_id AND id = @id AND revoked_at IS NULL;

-- name: RotateStationKey :one
-- Replaces the public key of a Station that is not revoked, if the key it signed with is still its current one; the version grows,
-- so a token signed under the old key is refused from then on.
UPDATE kernel.stations SET public_key = @public_key, key_version = key_version + 1, rotated_at = @now::timestamptz
WHERE org_id = @org_id AND id = @id AND key_version = @key_version AND revoked_at IS NULL
RETURNING key_version;

-- name: TakeClaimAssertion :execrows
-- Remembers the assertion of a Station's claim until expires_at; no row is made when the assertion was remembered already, on this server or
-- another: the claim is a replay.
INSERT INTO kernel.station_claim_assertions (org_id, id, expires_at)
VALUES (@org_id, @id, @expires_at::timestamptz)
ON CONFLICT (org_id, id) DO NOTHING;

-- name: PurgeClaimAssertions :execrows
-- Removes a batch of the Organization's assertions that could not be accepted any more, oldest first, skipping a row another
-- transaction holds. A claim removes a few of them, and the sweep the rest.
DELETE FROM kernel.station_claim_assertions WHERE (org_id, id) IN (
    SELECT a.org_id, a.id FROM kernel.station_claim_assertions a
    WHERE a.org_id = @org_id AND a.expires_at < @now::timestamptz ORDER BY a.expires_at LIMIT @batch FOR UPDATE SKIP LOCKED);

-- name: ListPoolsMadeBy :many
-- The pools of the Organization a member made, after a pool id, in id order: at most row_limit.
SELECT id, name, created_at FROM kernel.station_pools
WHERE org_id = @org_id AND created_by = @created_by::uuid AND id > @after ORDER BY id LIMIT @row_limit;

-- name: ListStationsMadeBy :many
-- The Stations of the Organization that joined with a code a member issued and were not revoked, after a Station id, in id order, each
-- with the name of its pool: at most row_limit.
SELECT s.id, p.name, s.joined_at AS created_at
FROM kernel.stations s JOIN kernel.station_pools p ON p.org_id = s.org_id AND p.id = s.pool_id
WHERE s.org_id = @org_id AND s.created_by = @created_by::uuid AND s.revoked_at IS NULL AND s.id > @after ORDER BY s.id LIMIT @row_limit;

-- name: StationsWithoutMaker :one
-- Whether the Organization has a pool or a Station that was not revoked whose maker was not recorded, and whether it has a join code
-- without one that a Station could still join with.
SELECT (EXISTS (SELECT 1 FROM kernel.station_pools p WHERE p.org_id = @org_id AND p.created_by IS NULL)
        OR EXISTS (SELECT 1 FROM kernel.stations s WHERE s.org_id = @org_id AND s.created_by IS NULL AND s.revoked_at IS NULL))::boolean AS things,
       EXISTS (SELECT 1 FROM kernel.station_join_codes c WHERE c.org_id = @org_id AND c.created_by IS NULL
           AND c.voided_at IS NULL AND c.uses_left > 0 AND c.expires_at > @now::timestamptz)::boolean AS codes;
