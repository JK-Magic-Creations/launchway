-- name: EndConnectionSessions :execrows
-- Ends the sessions that came through a connection of the Organization.
UPDATE kernel.person_sessions SET ended_at = @now::timestamptz, end_reason = 'revoked'
WHERE id IN (SELECT s.id FROM kernel.person_sessions s WHERE s.organization_id = @organization_id AND s.connection_id = @connection_id::uuid AND s.ended_at IS NULL ORDER BY s.id FOR UPDATE);

-- name: EndPersonConnectionSessions :many
-- Ends the sessions of a person that came through a connection, and returns their ids.
UPDATE kernel.person_sessions SET ended_at = @now::timestamptz, end_reason = 'revoked'
WHERE id IN (SELECT s.id FROM kernel.person_sessions s WHERE s.organization_id = @organization_id AND s.connection_id = @connection_id::uuid AND s.person_id = @person_id AND s.ended_at IS NULL ORDER BY s.id FOR UPDATE)
RETURNING id;

-- name: AnyMemberHasOwnKey :one
-- Whether any of the members of the Organization is a person who holds a passkey.
SELECT EXISTS (
    SELECT 1 FROM kernel.memberships m
    JOIN kernel.person_passkeys k ON k.person_id = m.person_id
    WHERE m.organization_id = @organization_id AND m.member_id = ANY(@member_ids::uuid[])
);

-- name: MarkPersonRecovered :exec
-- The person was recovered: accounts linked before now sign in no more.
UPDATE kernel.people SET recovered_at = @now::timestamptz WHERE id = @id;

-- name: GetPersonStanding :one
-- Whether the person may sign in, and when they were last recovered.
SELECT state, recovered_at FROM kernel.people WHERE id = @id;

-- name: FollowsAnother :one
-- Whether this database is a copy that follows another: what was ended there may still stand here. The database says it itself.
SELECT pg_catalog.pg_is_in_recovery()::boolean AS follows;
