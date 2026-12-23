-- name: InsertPerson :exec
-- A new person.
INSERT INTO kernel.people (id, handle_sealed) VALUES (@id, @handle_sealed);

-- name: GetPerson :one
-- A person, for their user handle and their state.
SELECT id, state, handle_sealed FROM kernel.people WHERE id = @id;

-- name: LockPerson :one
-- Locks the person's row for the rest of the transaction, so changes to their passkeys are made one after the other.
SELECT id FROM kernel.people WHERE id = @id FOR UPDATE;

-- name: InsertPersonKey :exec
-- A passkey of a person. Its credential id is unique among the people's passkeys (a unique constraint).
INSERT INTO kernel.person_passkeys (id, person_id, credential, public_key, algorithm, sign_count, aaguid, is_backup_eligible, is_backed_up)
VALUES (@id, @person_id, @credential, @public_key, @algorithm, @sign_count, @aaguid, @is_backup_eligible, @is_backed_up);

-- name: GetPersonKeyByID :one
-- The passkey a sign-in names by its credential id.
SELECT id, person_id, public_key, sign_count, is_backup_eligible
FROM kernel.person_passkeys
WHERE credential = @credential;

-- name: UsePersonKey :execrows
-- A sign-in with the passkey; it changes the row only if the counter is still what the sign-in read.
UPDATE kernel.person_passkeys
SET sign_count = @sign_count, is_backed_up = @is_backed_up, last_used_at = @used_at::timestamptz
WHERE id = @id AND sign_count = @read_count;

-- name: ListPersonKeys :many
-- The passkeys of a person, oldest first: at most 100.
SELECT id, algorithm, aaguid, is_backup_eligible, is_backed_up, created_at, last_used_at
FROM kernel.person_passkeys
WHERE person_id = @person_id
ORDER BY created_at, id
LIMIT 100;

-- name: ListPersonKeyIDs :many
-- The credential ids of a person's passkeys, for the options of a ceremony: at most 100.
SELECT credential FROM kernel.person_passkeys WHERE person_id = @person_id ORDER BY created_at, id LIMIT 100;

-- name: CountPersonKeys :one
-- How many passkeys a person has.
SELECT count(*) FROM kernel.person_passkeys WHERE person_id = @person_id;

-- name: DeletePersonKey :execrows
-- Removes a passkey of the person; another person's passkey is not found.
DELETE FROM kernel.person_passkeys WHERE id = @id AND person_id = @person_id;

-- name: DeletePersonKeys :many
-- Removes every passkey of the person (a recovery replaces them), and returns their ids.
DELETE FROM kernel.person_passkeys WHERE person_id = @person_id RETURNING id;

-- name: InsertMembership :exec
-- The person is the member of the Organization.
INSERT INTO kernel.memberships (person_id, organization_id, member_id) VALUES (@person_id, @organization_id, @member_id);

-- name: MemberRecoveredAt :one
-- When the person a member of an Organization is was last recovered, if ever.
SELECT p.recovered_at FROM kernel.memberships m JOIN kernel.people p ON p.id = m.person_id
WHERE m.organization_id = @organization_id AND m.member_id = @member_id;

-- name: ListPersonMemberships :many
-- The Organizations a person is a member of, and the member they are in each.
SELECT organization_id, member_id FROM kernel.memberships WHERE person_id = @person_id ORDER BY organization_id LIMIT 1000;

-- name: GetMembership :one
-- The member a person is in an Organization.
SELECT member_id FROM kernel.memberships WHERE person_id = @person_id AND organization_id = @organization_id;

-- name: GetMember :one
-- The person a member of an Organization is.
SELECT person_id FROM kernel.memberships WHERE organization_id = @organization_id AND member_id = @member_id;

-- name: DeleteOrganizationMemberships :many
-- Removes the memberships of an Organization that is erased: at most row_limit at a time. Returns the people they were of.
DELETE FROM kernel.memberships
WHERE (person_id, organization_id) IN (SELECT m.person_id, m.organization_id FROM kernel.memberships m WHERE m.organization_id = @organization_id LIMIT @row_limit)
RETURNING person_id;

-- name: MarkUnattached :execrows
-- Marks the people of these ids who are a member of no Organization, from now: a day later they are removed, unless a membership
-- arrives first.
UPDATE kernel.people p SET unattached_at = @now::timestamptz
WHERE p.id = ANY(@ids::uuid[]) AND NOT EXISTS (SELECT 1 FROM kernel.memberships m WHERE m.person_id = p.id);

-- name: ListUnattachedPeople :many
-- The people a member of no Organization since before the time given, at most row_limit, locked. One with a membership again is
-- never listed, whatever its mark says.
SELECT p.id FROM kernel.people p
WHERE p.unattached_at <= @before::timestamptz AND NOT EXISTS (SELECT 1 FROM kernel.memberships m WHERE m.person_id = p.id)
ORDER BY p.unattached_at LIMIT @row_limit FOR UPDATE SKIP LOCKED;

-- name: DeletePersonSessions :execrows
-- Removes every session of the person.
DELETE FROM kernel.person_sessions WHERE person_id = @person_id;

-- name: DeletePersonCodes :execrows
-- Removes every recovery code of the person.
DELETE FROM kernel.person_codes WHERE person_id = @person_id;

-- name: DeletePerson :execrows
-- Removes the person, once their passkeys, sessions and codes are gone.
DELETE FROM kernel.people WHERE id = @id;

-- name: InsertOrgNotice :exec
-- Queues an entry for an Organization's ledger, in the transaction of the change it is about.
INSERT INTO kernel.org_notices (id, organization_id, kind, target_kind, target_id, actor_kind, actor_ref, facts, created_at)
VALUES (@id, @organization_id, @kind, @target_kind, @target_id, @actor_kind, @actor_ref, @facts, @created_at);

-- name: ListOrgNotices :many
-- The entries waiting for their Organization's ledger: those that never failed first, then by how often they failed, each group
-- oldest first. A parked entry is not listed.
SELECT id, organization_id FROM kernel.org_notices WHERE parked_at IS NULL ORDER BY tries, id LIMIT @row_limit;

-- name: TakeOrgNotice :one
-- Takes one entry to deliver: it is deleted in the transaction that records it, so it is recorded once.
DELETE FROM kernel.org_notices WHERE id = @id
RETURNING id, organization_id, kind, target_kind, target_id, actor_kind, actor_ref, facts, created_at;

-- name: FailOrgNotice :one
-- Counts a failed delivery of an entry, and parks it at the last try allowed: it is kept, and not tried again.
UPDATE kernel.org_notices
SET tries = tries + 1, parked_at = CASE WHEN tries + 1 >= @tries_allowed::integer THEN @now::timestamptz END
WHERE id = @id AND parked_at IS NULL
RETURNING kind, organization_id, parked_at;

-- name: CountOrgNotices :one
-- The entries not yet delivered: how many wait, the time of the oldest that waits (now when none waits), and how many are parked.
SELECT count(*) FILTER (WHERE parked_at IS NULL) AS waiting,
    coalesce(min(created_at) FILTER (WHERE parked_at IS NULL), @now::timestamptz)::timestamptz AS oldest,
    count(*) FILTER (WHERE parked_at IS NOT NULL) AS parked
FROM kernel.org_notices;

-- name: CountOrganizationMemberships :one
-- How many memberships an Organization has.
SELECT count(*) FROM kernel.memberships WHERE organization_id = @organization_id;

-- name: VoidLivePersonCodes :execrows
-- Voids the person's live recovery code, if there is one: a new code for the same person replaces it.
UPDATE kernel.person_codes SET live = NULL, voided_at = @now::timestamptz WHERE person_id = @person_id AND live = 1;

-- name: InsertPersonCode :exec
-- A new code to recover a person, the person's live one.
INSERT INTO kernel.person_codes (id, person_id, organization_id, verifier_sealed, live, expires_at, reason, note_sealed)
VALUES (@id, @person_id, @organization_id, @verifier_sealed, 1, @expires_at, @reason, @note_sealed);

-- name: GetLivePersonCode :one
-- A live code to recover a person, by the id its text carries, locked for the rest of the transaction.
SELECT id, person_id, organization_id, verifier_sealed, attempts, expires_at
FROM kernel.person_codes
WHERE id = @id AND live = 1
FOR UPDATE;

-- name: CountPersonCodeAttempt :exec
-- A wrong try of the live code. Wrong tries never void a code: they only slow the next.
UPDATE kernel.person_codes SET attempts = attempts + 1 WHERE id = @id AND live = 1;

-- name: UsePersonCode :execrows
-- Uses a code: it must still be the live one and not expired.
UPDATE kernel.person_codes SET live = NULL, used_at = @now::timestamptz WHERE id = @id AND live = 1 AND expires_at > @now;

-- name: InsertPersonCeremony :exec
-- A ceremony of a person that has started.
INSERT INTO kernel.person_ceremonies (id, kind, challenge, binding_sealed, handle_sealed, session_id, organization_id, invitation_id, code_id, expires_at)
VALUES (@id, @kind, @challenge, @binding_sealed, @handle_sealed, @session_id, @organization_id, @invitation_id, @code_id, @expires_at);

-- name: GetPersonCeremony :one
-- A ceremony of a person that has not been used, locked for the rest of the transaction.
SELECT id, kind, challenge, binding_sealed, handle_sealed, session_id, organization_id, invitation_id, code_id, expires_at
FROM kernel.person_ceremonies
WHERE id = @id AND used_at IS NULL
FOR UPDATE;

-- name: UsePersonCeremony :execrows
-- Uses a ceremony of a person, once.
UPDATE kernel.person_ceremonies SET used_at = @now::timestamptz WHERE id = @id AND used_at IS NULL;

-- name: SpendPersonCeremony :execrows
-- The row of a person's ceremony that was held in its cookie, written at its end and already used: no row means it was used before.
INSERT INTO kernel.person_ceremonies (id, kind, challenge, binding_sealed, handle_sealed, organization_id, invitation_id, code_id, expires_at, used_at)
VALUES (@id, @kind, @challenge, @binding_sealed, @handle_sealed, @organization_id, @invitation_id, @code_id, @expires_at, @used_at)
ON CONFLICT (id) DO NOTHING;

-- name: InsertPersonSession :exec
-- A session of a person that has started, bound to one Organization and member.
INSERT INTO kernel.person_sessions (id, person_id, organization_id, member_id, verifier_sealed, authenticated_at, created_at, expires_at, last_seen_at, connection_id, proved_by)
VALUES (@id, @person_id, @organization_id, @member_id, @verifier_sealed, @authenticated_at, @created_at, @expires_at, @created_at, @connection_id, @proved_by::text);

-- name: GetPersonSession :one
-- A session of a person, for the check of a cookie.
SELECT s.id, s.person_id, s.organization_id, s.member_id, s.verifier_sealed, s.authenticated_at, s.created_at, s.expires_at, s.last_seen_at, s.ended_at, s.connection_id, coalesce(s.proved_by, '')::text AS proved_by, p.state AS person_state
FROM kernel.person_sessions s
JOIN kernel.people p ON p.id = s.person_id
WHERE s.id = @id;

-- name: HoldPersonSession :one
-- The session a change is made with, while it stands, held until the end of the transaction (FOR KEY SHARE): what ends a session takes the
-- row FOR UPDATE and waits; the note that it was used does not. No row: it ended or expired, or its person may not sign in.
SELECT s.id FROM kernel.person_sessions s
WHERE s.id = @id AND s.ended_at IS NULL AND s.expires_at > @now
  AND EXISTS (SELECT 1 FROM kernel.people p WHERE p.id = s.person_id AND p.state = 'active')
FOR KEY SHARE;

-- name: SeePersonSession :exec
-- The session was used: the idle time counts from now.
UPDATE kernel.person_sessions SET last_seen_at = @now WHERE id = @id AND ended_at IS NULL AND last_seen_at < @now;

-- name: EndPersonSession :execrows
-- Ends a session of the person; a session that has ended, or is another person's, is not found.
-- The row is taken FOR UPDATE, as by everything that ends a session: a change the session is making is waited for (HoldPersonSession).
UPDATE kernel.person_sessions SET ended_at = @now::timestamptz, end_reason = @reason::text
WHERE id IN (SELECT s.id FROM kernel.person_sessions s WHERE s.id = @id AND s.person_id = @person_id AND s.ended_at IS NULL FOR UPDATE);

-- name: EndPersonSessions :many
-- Ends every session of a person but one (the nil id keeps none), and returns the Organization of each. Whatever ends several sessions
-- locks them in the order of their ids.
UPDATE kernel.person_sessions SET ended_at = @now::timestamptz, end_reason = @reason::text
WHERE id IN (SELECT s.id FROM kernel.person_sessions s WHERE s.person_id = @person_id AND s.ended_at IS NULL AND s.id <> @keep ORDER BY s.id FOR UPDATE)
RETURNING organization_id;

-- name: EndOrganizationSessions :execrows
-- Ends the sessions bound to an Organization: at most row_limit at a time.
UPDATE kernel.person_sessions SET ended_at = @now::timestamptz, end_reason = 'organization_gone'
WHERE id IN (SELECT s.id FROM kernel.person_sessions s WHERE s.organization_id = @organization_id AND s.ended_at IS NULL ORDER BY s.id LIMIT @row_limit FOR UPDATE);

-- name: CountOrganizationSessions :one
-- How many sessions bound to an Organization have not ended.
SELECT count(*) FROM kernel.person_sessions WHERE organization_id = @organization_id AND ended_at IS NULL;

-- name: ListPersonSessions :many
-- The sessions of a person bound to an Organization that have not ended or expired, newest first: at most 100.
SELECT id, authenticated_at, created_at, expires_at, last_seen_at
FROM kernel.person_sessions
WHERE person_id = @person_id AND organization_id = @organization_id AND ended_at IS NULL AND expires_at > @now AND last_seen_at > @idle_since
ORDER BY created_at DESC, id
LIMIT 100;

-- name: InsertPersonFeedRow :exec
-- A row of the people's feed, written in the transaction that makes the change it names, with that transaction's id.
INSERT INTO kernel.person_feed (id, kind, session_id, person_id, organization_id, member_id, txid)
VALUES (@id, @kind, @session_id, @person_id, @organization_id, @member_id, pg_current_xact_id()::text::int8);

-- name: ReadPersonFeed :many
-- The rows of the people's feed after the key (after_txid, after_id), in the order of the transactions that wrote them.
SELECT id, txid, kind, session_id, person_id, organization_id, member_id
FROM kernel.person_feed
WHERE txid > @after_txid OR (txid = @after_txid AND id > @after_id)
ORDER BY txid, id
LIMIT @row_limit;

-- name: SweepPersonFeed :execrows
-- Removes the rows of the people's feed older than an hour.
DELETE FROM kernel.person_feed WHERE txn_at < now() - make_interval(secs => 3600);

-- name: SweepPersonCeremonies :execrows
-- Removes the ceremonies of people that have expired.
DELETE FROM kernel.person_ceremonies WHERE expires_at < now() - interval '1 hour';

-- name: SweepPersonCodes :execrows
-- Removes the codes to recover people that were made a day ago or more.
DELETE FROM kernel.person_codes WHERE created_at < now() - make_interval(secs => 86400);

-- name: SweepPersonSessions :execrows
-- Removes the sessions of people that ended or expired a day ago or more.
DELETE FROM kernel.person_sessions
WHERE id IN (SELECT s.id FROM kernel.person_sessions s WHERE coalesce(s.ended_at, s.expires_at) < now() - make_interval(secs => 86400) ORDER BY s.id FOR UPDATE SKIP LOCKED);

-- name: CountMemberKeys :one
-- How many passkeys the person of a member has, counted to at most row_limit: whether the member can sign in with one.
SELECT count(*)::int8 FROM (
    SELECT 1 FROM kernel.memberships m JOIN kernel.person_passkeys p ON p.person_id = m.person_id
    WHERE m.organization_id = @organization_id AND m.member_id = @member_id
    LIMIT @row_limit::int8
) found;

-- name: InsertSSHKey :exec
-- An SSH public key of a person. Its fingerprint is unique among all keys (a unique constraint).
INSERT INTO kernel.person_ssh_keys (id, person_id, name, key_type, key_sha256, public_key)
VALUES (@id, @person_id, @name, @key_type, @key_sha256, @public_key);

-- name: GetSSHKeyByFingerprint :one
-- The key a sign-in over SSH offers, and the person it belongs to.
SELECT id, person_id, last_used_at FROM kernel.person_ssh_keys WHERE key_sha256 = @key_sha256;

-- name: ListSSHKeys :many
-- The SSH keys of a person, oldest first: at most 100.
SELECT id, name, key_type, key_sha256, created_at, last_used_at
FROM kernel.person_ssh_keys
WHERE person_id = @person_id
ORDER BY created_at, id
LIMIT 100;

-- name: CountSSHKeys :one
-- How many SSH keys a person has.
SELECT count(*) FROM kernel.person_ssh_keys WHERE person_id = @person_id;

-- name: DeleteSSHKey :one
-- Removes an SSH key of the person, and says its fingerprint; another person's key is not found.
DELETE FROM kernel.person_ssh_keys WHERE id = @id AND person_id = @person_id RETURNING key_sha256;

-- name: DeletePersonSSHKeys :many
-- Removes every SSH key of the person (a recovery does), and returns their ids.
DELETE FROM kernel.person_ssh_keys WHERE person_id = @person_id RETURNING id;

-- name: GetSSHKeyPerson :one
-- The person who holds the key: asked for every command a connection over SSH runs, so that a removed key stops working at once.
SELECT person_id FROM kernel.person_ssh_keys WHERE id = @id;

-- name: UseSSHKey :execrows
-- A sign-in with the key: its last use is moved on only when the one kept is older than the hour (before), so a busy key writes once an
-- hour.
UPDATE kernel.person_ssh_keys SET last_used_at = @used_at::timestamptz
WHERE id = @id AND (last_used_at IS NULL OR last_used_at <= @before::timestamptz);

-- name: EndMemberSessions :execrows
-- Ends every session of a person that is bound to one Organization: they are removed from it.
UPDATE kernel.person_sessions SET ended_at = @now::timestamptz, end_reason = 'revoked'
WHERE id IN (SELECT s.id FROM kernel.person_sessions s WHERE s.person_id = @person_id AND s.organization_id = @organization_id AND s.ended_at IS NULL ORDER BY s.id FOR UPDATE);

-- name: DeleteMembership :one
-- Unties a person from the member they are in an Organization, and says who they are.
DELETE FROM kernel.memberships WHERE organization_id = @organization_id AND member_id = @member_id RETURNING person_id;
