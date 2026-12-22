-- name: InsertIdentityConnection :exec
-- A new connection to a provider, off.
INSERT INTO kernel.identity_connections (org_id, id, name, issuer, client_name, client_secret_sealed, created_by, created_at)
VALUES (@org_id, @id, @name, @issuer, @client_name, @client_secret_sealed, @created_by, @created_at);

-- name: ListIdentityConnections :many
-- The connections of the Organization, oldest first, never their secrets: at most 100.
SELECT id, name, issuer, client_name, state, created_at, checked_at FROM kernel.identity_connections WHERE org_id = @org_id ORDER BY created_at, id LIMIT 100;

-- name: GetIdentityConnection :one
-- A connection, with its sealed secret, for a trip to its provider.
SELECT id, name, issuer, client_name, client_secret_sealed, state, created_at, checked_at FROM kernel.identity_connections WHERE org_id = @org_id AND id = @id;

-- name: ShareIdentityConnection :one
-- A connection, held against a change until the end of the transaction: a sign-in that ends beside a turning-off is either refused or
-- its session is seen and ended.
SELECT id, issuer, client_name, state FROM kernel.identity_connections WHERE org_id = @org_id AND id = @id FOR SHARE;

-- name: LockIdentityConnection :one
-- A connection, locked for a change.
SELECT id, name, issuer, client_name, state, created_at, checked_at FROM kernel.identity_connections WHERE org_id = @org_id AND id = @id FOR UPDATE;

-- name: SetIdentityConnectionState :exec
-- Turns a connection on or off. The time of the check is kept when there is no new one.
UPDATE kernel.identity_connections SET state = @state, checked_at = coalesce(sqlc.narg(checked_at)::timestamptz, checked_at) WHERE org_id = @org_id AND id = @id;

-- name: SetIdentityConnectionClient :execrows
-- Replaces the client id and secret of a connection.
UPDATE kernel.identity_connections SET client_name = @client_name, client_secret_sealed = @client_secret_sealed WHERE org_id = @org_id AND id = @id;

-- name: DeleteIdentityConnection :execrows
-- Removes a connection, once its links are gone. Its trips go with it.
DELETE FROM kernel.identity_connections WHERE org_id = @org_id AND id = @id;

-- name: InsertExternalIdentity :exec
-- Links an account at a provider to a member.
INSERT INTO kernel.external_identities (org_id, id, connection_id, member_id, subject_sealed, subject_bidx, linked_at)
VALUES (@org_id, @id, @connection_id, @member_id, @subject_sealed, @subject_bidx, @linked_at);

-- name: FindExternalIdentity :one
-- The member an account belongs to, by the blind indexes the account may have.
SELECT id, member_id, linked_at FROM kernel.external_identities WHERE org_id = @org_id AND connection_id = @connection_id AND subject_bidx = ANY(@subject_bidx::bytea[]);

-- name: ListMemberIdentities :many
-- The accounts of a member, oldest first, each with its connection: at most 100.
SELECT e.id, e.connection_id, e.linked_at, c.name, c.issuer, c.state
FROM kernel.external_identities e
JOIN kernel.identity_connections c ON c.org_id = e.org_id AND c.id = e.connection_id
WHERE e.org_id = @org_id AND e.member_id = @member_id
ORDER BY e.linked_at, e.id
LIMIT 100;

-- name: ShareMemberIdentity :one
-- The link of a member at a connection, held against its removal until the end of the transaction: a token made beside an unlinking is
-- either refused or seen and ended.
SELECT id, linked_at FROM kernel.external_identities WHERE org_id = @org_id AND connection_id = @connection_id AND member_id = @member_id FOR SHARE;

-- name: DeleteMemberIdentity :one
-- Removes an account of the member; another member's is not found.
DELETE FROM kernel.external_identities WHERE org_id = @org_id AND id = @id AND member_id = @member_id RETURNING connection_id;

-- name: DeleteMemberIdentities :many
-- Removes every account of a member, a recovery, and returns them.
DELETE FROM kernel.external_identities WHERE org_id = @org_id AND member_id = @member_id RETURNING id, connection_id;

-- name: DeleteConnectionIdentities :execrows
-- Removes every account linked through a connection.
DELETE FROM kernel.external_identities WHERE org_id = @org_id AND connection_id = @connection_id;

-- name: ListLinkedMembers :many
-- Those of the members who can sign in through a connection that is on.
SELECT DISTINCT e.member_id
FROM kernel.external_identities e
JOIN kernel.identity_connections c ON c.org_id = e.org_id AND c.id = e.connection_id
WHERE e.org_id = @org_id AND e.member_id = ANY(@member_ids::uuid[]) AND c.state = 'on'
LIMIT 1000;

-- name: InsertIdentityCeremony :exec
-- A trip to a provider that starts.
INSERT INTO kernel.identity_ceremonies (org_id, id, kind, connection_id, binding_sealed, exchange_sealed, session_id, invitation_id, return_path, created_at, expires_at)
VALUES (@org_id, @id, @kind, @connection_id, @binding_sealed, @exchange_sealed, @session_id, @invitation_id, @return_path, @created_at, @expires_at);

-- name: SpendIdentityCeremony :execrows
-- The row of a trip that was held in its cookie, written at its end and already used: no row means it was used before.
INSERT INTO kernel.identity_ceremonies (org_id, id, kind, connection_id, binding_sealed, exchange_sealed, session_id, invitation_id, return_path, created_at, expires_at, used_at)
VALUES (@org_id, @id, @kind, @connection_id, @binding_sealed, @exchange_sealed, @session_id, @invitation_id, @return_path, @created_at, @expires_at, @used_at)
ON CONFLICT (org_id, id) DO NOTHING;

-- name: GetIdentityCeremony :one
-- A trip to a provider, to be ended.
SELECT id, kind, connection_id, binding_sealed, exchange_sealed, session_id, invitation_id, return_path, created_at, expires_at FROM kernel.identity_ceremonies WHERE org_id = @org_id AND id = @id;

-- name: UseIdentityCeremony :execrows
-- Uses a trip to a provider, once.
UPDATE kernel.identity_ceremonies SET used_at = @now::timestamptz WHERE org_id = @org_id AND id = @id AND used_at IS NULL;

-- name: SweepIdentityCeremonies :execrows
-- Removes trips that ended before a time: at most row_limit, skipping one another transaction holds. A trip that is swept is long refused.
DELETE FROM kernel.identity_ceremonies
WHERE (org_id, id) IN (SELECT c.org_id, c.id FROM kernel.identity_ceremonies c WHERE c.org_id = @org_id AND c.expires_at < @before ORDER BY c.expires_at LIMIT @row_limit FOR UPDATE SKIP LOCKED);

-- name: ListIdentityConnectionsMadeBy :many
-- The connections to identity providers of the Organization a member made, after a connection id, in id order: at most row_limit.
SELECT id, name, created_at FROM kernel.identity_connections
WHERE org_id = @org_id AND created_by = @created_by AND id > @after ORDER BY id LIMIT @row_limit;
