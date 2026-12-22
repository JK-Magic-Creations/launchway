-- name: InsertMember :exec
-- A new member of the Organization.
INSERT INTO kernel.members (org_id, id, role, origin) VALUES (@org_id, @id, @role, @origin);

-- name: GetMember :one
-- A member of the Organization, for the rights a request is decided by.
SELECT id, role, state FROM kernel.members WHERE org_id = @org_id AND id = @id;

-- name: LockMember :one
-- A member of the Organization, locked against a change until the end of the transaction (FOR NO KEY UPDATE): a token made for the
-- member is written while the lock is held, so a removal or a change of role that comes beside it waits for the token and ends it,
-- and two tokens made for the member at once are made one after the other, which keeps the count of live tokens exact. It does not
-- conflict with the key share lock a foreign key takes. Lock order: a change of role takes the owners' rows, then the member's row;
-- a mint takes only the member's row and nothing after it that a change of role holds, so the two cannot wait for each other.
SELECT id, role, state FROM kernel.members WHERE org_id = @org_id AND id = @id FOR NO KEY UPDATE;

-- name: CountMembers :one
-- How many members the Organization has.
SELECT count(*) FROM kernel.members WHERE org_id = @org_id;

-- name: ListMembers :many
-- The members of the Organization after a member id, in id order: at most row_limit, each with the name they go by if they have one.
SELECT m.id, m.role, m.state, m.origin, m.joined_at, n.name_sealed FROM kernel.members m
LEFT JOIN kernel.member_names n ON n.org_id = m.org_id AND n.id = m.id
WHERE m.org_id = @org_id AND m.id > @after ORDER BY m.id LIMIT @row_limit;

-- name: VoidLiveInvitations :many
-- Voids the live invitation of the Organization, if there is one, and returns its id: a new one replaces it.
UPDATE kernel.invitations SET live = NULL, voided_at = @now::timestamptz WHERE org_id = @org_id AND live = 1 RETURNING id;

-- name: InsertInvitation :exec
-- A new invitation, the live one of the Organization.
INSERT INTO kernel.invitations (org_id, id, purpose, role, verifier_sealed, live, expires_at)
VALUES (@org_id, @id, @purpose, @role, @verifier_sealed, 1, @expires_at);

-- name: GetInvitation :one
-- An invitation of the Organization, locked for the rest of the transaction so two acceptances are taken one after the other.
SELECT id, purpose, role, verifier_sealed, live, expires_at FROM kernel.invitations WHERE org_id = @org_id AND id = @id FOR UPDATE;

-- name: ReadInvitation :one
-- An invitation of the Organization, for the check of its link before the acceptance starts.
SELECT id, purpose, role, verifier_sealed, live, expires_at, attempts FROM kernel.invitations WHERE org_id = @org_id AND id = @id;

-- name: CountInvitationAttempt :exec
-- A wrong try of an invitation's link, from any address. Wrong tries never void it: past a cap they are refused uncompared.
UPDATE kernel.invitations SET attempts = attempts + 1 WHERE org_id = @org_id AND id = @id AND live = 1;

-- name: UseInvitation :execrows
-- Uses an invitation: it must still be live and not expired.
UPDATE kernel.invitations SET live = NULL, used_at = @now::timestamptz, member_id = @member_id
WHERE org_id = @org_id AND id = @id AND live = 1 AND expires_at > @now;

-- name: LockOwners :many
-- The Owners of the Organization, locked for the rest of the transaction, so changes of roles are made one after the other and
-- the last Owner is never demoted.
SELECT id FROM kernel.members WHERE org_id = @org_id AND role = 'owner' ORDER BY id FOR UPDATE;

-- name: SetMemberRole :execrows
-- Gives a member of the Organization another role.
UPDATE kernel.members SET role = @role WHERE org_id = @org_id AND id = @id AND role <> @role;

-- name: ListOwners :many
-- The member ids of the Owners of the Organization, and nothing else about its members.
SELECT id FROM kernel.members WHERE org_id = @org_id AND role = 'owner' ORDER BY id LIMIT 1000;

-- name: LockMemberExclusive :one
-- A member of the Organization, locked against any other lock on the row until the end of the transaction (FOR UPDATE): two commands
-- of the host that look at the member's tokens and then make one run one after the other.
SELECT id, role, state FROM kernel.members WHERE org_id = @org_id AND id = @id FOR UPDATE;

-- name: LockLeavingMember :one
-- The member who is to be removed or given another role, and how they came, locked against any other lock on the row (FOR UPDATE): a token
-- or an invitation being made for them is waited for, and then ended. Taken after the Owners (LockOwners).
SELECT id, role, origin FROM kernel.members WHERE org_id = @org_id AND id = @id FOR UPDATE;

-- name: DeleteMember :execrows
-- Removes a member of the Organization. RemoveMember is the one place that does, after it has read under the lock that an Owner is left.
DELETE FROM kernel.members WHERE org_id = @org_id AND id = @id;
