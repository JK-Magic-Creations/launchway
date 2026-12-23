-- name: InsertMember :exec
-- A new member of the Organization.
INSERT INTO kernel.members (org_id, id, role, origin) VALUES (@org_id, @id, @role, @origin);

-- name: GetMember :one
-- A member of the Organization, for the rights a request is decided by.
SELECT id, role, state FROM kernel.members WHERE org_id = @org_id AND id = @id;

-- name: HoldMember :one
-- The caller of a change, held against a removal and a loss of rights until the end of the transaction (FOR KEY SHARE, which both of them,
-- taking the row FOR UPDATE, wait for, and which other changes of the same member do not).
SELECT role, state FROM kernel.members WHERE org_id = @org_id AND id = @id FOR KEY SHARE;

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
SELECT id, purpose, role, verifier_sealed, live, expires_at FROM kernel.invitations WHERE org_id = @org_id AND id = @id;

-- name: UseInvitation :execrows
-- Uses an invitation: it must still be live and not expired.
UPDATE kernel.invitations SET live = NULL, used_at = @now::timestamptz, member_id = @member_id
WHERE org_id = @org_id AND id = @id AND live = 1 AND expires_at > @now;

-- name: LockOwnersTurn :exec
-- Waits until no other transaction is locking or holding the Owners of the Organization, and holds that turn until the transaction
-- ends. Taken before LockOwners, and before any row: a transaction locks the Owners again later, when there may be one more, and without
-- this it would wait for another that locked the new one first and waits for one of the old (a deadlock).
SELECT pg_advisory_xact_lock(hashtextextended('launchway.owners:' || sqlc.arg(org_id)::uuid::text, 0));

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

-- name: InsertMemberInvitation :exec
-- An invitation a member made.
INSERT INTO kernel.member_invitations (org_id, id, role, name_sealed, verifier_sealed, invited_by, created_at, expires_at)
VALUES (@org_id, @id, @role, @name_sealed, @verifier_sealed, @invited_by, @created_at, @expires_at);

-- name: ListMemberInvitations :many
-- The invitations of the Organization that are open or ran out not long ago, oldest first. An Organization holds at most a hundred.
SELECT id, role, name_sealed, invited_by, created_at, expires_at FROM kernel.member_invitations
WHERE org_id = @org_id ORDER BY created_at, id LIMIT 100;

-- name: CountMemberInvitations :one
-- How many invitations the Organization holds.
SELECT count(*) FROM kernel.member_invitations WHERE org_id = @org_id;

-- name: LockMemberInvitationCount :exec
-- Makes the additions of invitations in one Organization run one after the other, so that the count is exact.
SELECT pg_advisory_xact_lock(hashtextextended('launchway.member-invitations:' || sqlc.arg(org_id)::uuid::text, 0));

-- name: ReadMemberInvitation :one
-- An invitation, for the check of its link before the acceptance starts.
SELECT id, role, name_sealed, verifier_sealed, invited_by, expires_at FROM kernel.member_invitations WHERE org_id = @org_id AND id = @id;

-- name: UseMemberInvitation :one
-- Uses an invitation that has not run out: its row goes, so it is used once. Two acceptances at once are taken one after the other.
DELETE FROM kernel.member_invitations WHERE org_id = @org_id AND id = @id AND expires_at > @now::timestamptz
RETURNING role, name_sealed, invited_by;

-- name: LockMemberInvitation :one
-- An invitation, locked for the rest of the transaction, to be withdrawn or given a new link.
SELECT id, role, name_sealed, invited_by FROM kernel.member_invitations WHERE org_id = @org_id AND id = @id FOR UPDATE;

-- name: DeleteMemberInvitation :execrows
-- Removes an invitation.
DELETE FROM kernel.member_invitations WHERE org_id = @org_id AND id = @id;

-- name: DeleteMemberInvitationsBy :many
-- Removes the invitations a member made, and returns their ids.
DELETE FROM kernel.member_invitations WHERE org_id = @org_id AND invited_by = @invited_by RETURNING id;

-- name: SweepMemberInvitations :execrows
-- Removes invitations that ran out before a time: at most row_limit, skipping one another transaction holds.
DELETE FROM kernel.member_invitations
WHERE (org_id, id) IN (SELECT i.org_id, i.id FROM kernel.member_invitations i WHERE i.org_id = @org_id AND i.expires_at < @before ORDER BY i.expires_at LIMIT @row_limit FOR UPDATE SKIP LOCKED);

-- name: SetMemberName :exec
-- Gives a member of the Organization a name, in the place of the one they had.
INSERT INTO kernel.member_names (org_id, id, name_sealed) VALUES (@org_id, @id, @name_sealed)
ON CONFLICT (org_id, id) DO UPDATE SET name_sealed = excluded.name_sealed;

-- name: GetMemberName :one
-- The name a member of the Organization goes by.
SELECT name_sealed FROM kernel.member_names WHERE org_id = @org_id AND id = @id;

-- name: SweepFormerNames :execrows
-- Removes the names of members who left before a time: at most row_limit, skipping one another transaction holds.
DELETE FROM kernel.member_names
WHERE (org_id, id) IN (SELECT n.org_id, n.id FROM kernel.member_names n WHERE n.org_id = @org_id AND n.left_at < @before::timestamptz ORDER BY n.left_at LIMIT @row_limit FOR UPDATE SKIP LOCKED);

-- name: MarkFormerName :exec
-- The member has left: the name they went by is kept until it is swept or an Owner asks for it to go.
UPDATE kernel.member_names SET left_at = @left_at::timestamptz WHERE org_id = @org_id AND id = @id;

-- name: ListFormerNames :many
-- The members who left and whose name is still kept, after a member id, in id order: at most row_limit.
SELECT id, name_sealed, left_at FROM kernel.member_names
WHERE org_id = @org_id AND left_at IS NOT NULL AND id > @after ORDER BY id LIMIT @row_limit;

-- name: ForgetFormerName :execrows
-- Removes the name of a member who left; the name of one who is still a member is not found.
DELETE FROM kernel.member_names WHERE org_id = @org_id AND id = @id AND left_at IS NOT NULL;
