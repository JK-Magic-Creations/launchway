-- name: InsertSession :exec
-- A session that has started.
INSERT INTO kernel.sessions (id, operator_id, verifier_sealed, authenticated_at, created_at, expires_at, last_seen_at)
VALUES (@id, @operator_id, @verifier_sealed, @authenticated_at, @created_at, @expires_at, @created_at);

-- name: GetSession :one
-- A session, for the check of a cookie.
SELECT s.id, s.operator_id, s.verifier_sealed, s.authenticated_at, s.created_at, s.expires_at, s.last_seen_at, s.ended_at, o.state AS operator_state
FROM kernel.sessions s
JOIN kernel.operators o ON o.id = s.operator_id
WHERE s.id = @id;

-- name: SeeSession :exec
-- The session was used: the idle time counts from now.
UPDATE kernel.sessions SET last_seen_at = @now WHERE id = @id AND ended_at IS NULL AND last_seen_at < @now;

-- name: EndSession :execrows
-- Ends a session of the operator; a session that has ended, or is another operator's, is not found.
UPDATE kernel.sessions SET ended_at = @now::timestamptz, end_reason = @reason::text WHERE id = @id AND operator_id = @operator_id AND ended_at IS NULL;

-- name: EndOperatorSessions :execrows
-- Ends every session of an operator but one (the nil id keeps none).
UPDATE kernel.sessions SET ended_at = @now::timestamptz, end_reason = @reason::text WHERE operator_id = @operator_id AND ended_at IS NULL AND id <> @keep;

-- name: ListSessions :many
-- The sessions of an operator that have not ended or expired, newest first: at most 100.
SELECT id, authenticated_at, created_at, expires_at, last_seen_at
FROM kernel.sessions
WHERE operator_id = @operator_id AND ended_at IS NULL AND expires_at > @now AND last_seen_at > @idle_since
ORDER BY created_at DESC, id
LIMIT 100;
