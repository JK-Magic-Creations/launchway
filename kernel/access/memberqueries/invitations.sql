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
SELECT id, role, name_sealed, verifier_sealed, invited_by, expires_at, attempts FROM kernel.member_invitations WHERE org_id = @org_id AND id = @id;

-- name: CountMemberInvitationAttempt :exec
-- A wrong try of an invitation's link, from any address. Past a cap they are refused uncompared.
UPDATE kernel.member_invitations SET attempts = attempts + 1 WHERE org_id = @org_id AND id = @id;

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
