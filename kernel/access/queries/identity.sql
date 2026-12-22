-- name: EndConnectionSessions :execrows
-- Ends the sessions that came through a connection of the Organization.
UPDATE kernel.person_sessions SET ended_at = @now::timestamptz, end_reason = 'revoked'
WHERE organization_id = @organization_id AND connection_id = @connection_id::uuid AND ended_at IS NULL;

-- name: EndPersonConnectionSessions :many
-- Ends the sessions of a person that came through a connection, and returns their ids.
UPDATE kernel.person_sessions SET ended_at = @now::timestamptz, end_reason = 'revoked'
WHERE organization_id = @organization_id AND connection_id = @connection_id::uuid AND person_id = @person_id AND ended_at IS NULL
RETURNING id;

-- name: AnyMemberHasPasskey :one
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

-- name: TokensEndWithConnections :one
-- Whether the database takes connection_ended as the reason of a token's end. The migration that allows it comes after a rollout.
SELECT EXISTS (
    SELECT 1 FROM pg_catalog.pg_constraint
    WHERE conrelid = 'kernel.tokens'::regclass AND conname = 'tokens_revoke_check' AND pg_get_constraintdef(oid) LIKE '%connection_ended%'
);
