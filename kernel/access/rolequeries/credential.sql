-- name: GetRoleCaller :one
-- A replica as its call is judged: its keys, its state and key life, and the state and owner of its server. One read, on every call.
SELECT r.id, r.server_id, r.public_key, r.key_version, r.key_expires_at, r.state, r.previous_public_key, coalesce(r.previous_key_version, 0)::int4 AS previous_key_version, r.previous_key_used_at, r.rotated_at,
       s.state AS server_state, s.role, s.owner_org_id
FROM kernel.role_replicas r JOIN kernel.role_servers s ON s.id = r.server_id
WHERE r.id = @id;

-- name: GetRoleSelf :one
-- What a replica may read of itself: its own row and its server's role and state.
SELECT r.id, r.server_id, r.key_version, r.key_expires_at, r.state, r.versions, r.created_at, r.confirmed_at, s.role, s.state AS server_state
FROM kernel.role_replicas r JOIN kernel.role_servers s ON s.id = r.server_id
WHERE r.id = @id;

-- name: RotateRoleKey :execrows
-- Moves an active replica that is on the key version given to a new key, keeping the one it leaves; nothing when it is not active, is on
-- another version, or whose key ended before the grace floor.
UPDATE kernel.role_replicas SET previous_public_key = public_key, previous_key_version = key_version, previous_key_used_at = NULL, rotated_at = @now::timestamptz,
    public_key = @public_key, key_version = key_version + 1, key_expires_at = @key_expires_at, version = version + 1, updated_at = @now::timestamptz
WHERE id = @id AND state = 'active' AND key_version = @key_version AND key_expires_at > @grace_floor::timestamptz;

-- name: MarkRolePreviousKeyUsed :execrows
-- Notes the first use of the key a replica left, on the version given; nothing when it was noted before or the replica has moved on.
UPDATE kernel.role_replicas SET previous_key_used_at = @now::timestamptz
WHERE id = @id AND previous_key_version = @previous_key_version::int4 AND previous_key_used_at IS NULL;

-- name: CountRoleOldKeyUse :one
-- Counts a use of the key a replica left, on the version given, when the last was counted before the time given: a count of an earlier
-- version is not touched here. Nothing when the use is not to be counted (too soon, or a count of another version).
INSERT INTO kernel.role_old_key_uses (replica_id, key_version, uses, last_used_at) VALUES (@replica_id, @key_version::int4, 1, @now::timestamptz)
ON CONFLICT (replica_id) DO UPDATE SET uses = kernel.role_old_key_uses.uses + 1, last_used_at = excluded.last_used_at
WHERE kernel.role_old_key_uses.key_version = excluded.key_version AND kernel.role_old_key_uses.last_used_at < @stale_before::timestamptz
RETURNING uses;

-- name: RestartRoleOldKeyUses :one
-- Starts the count again for the key of a later rotation: one use of the version given; nothing when the count is of that version.
UPDATE kernel.role_old_key_uses SET key_version = @key_version::int4, uses = 1, last_used_at = @now::timestamptz
WHERE replica_id = @replica_id AND key_version < @key_version::int4
RETURNING uses;

-- name: GetRoleOldKeyUses :one
-- How often the key a replica left was used since, and when last; nothing when it never was.
SELECT replica_id, key_version, uses, last_used_at FROM kernel.role_old_key_uses WHERE replica_id = @replica_id;

-- name: SeeRole :exec
-- Notes that a replica was seen, when its last note is older than the time given.
INSERT INTO kernel.role_seen (replica_id, seen_at) VALUES (@replica_id, @now::timestamptz)
ON CONFLICT (replica_id) DO UPDATE SET seen_at = excluded.seen_at WHERE kernel.role_seen.seen_at < @stale_before::timestamptz;

-- name: GetRoleSeen :one
-- When a replica was last seen, as it was last stored; nothing when it never was.
SELECT replica_id, seen_at FROM kernel.role_seen WHERE replica_id = @replica_id;
