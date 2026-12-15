-- name: CreateAssignment :one
-- A new live assignment. A second live assignment of the profile to the target is refused by the unique index.
-- No row when the target, the profile or the version is not one of the Organization's.
INSERT INTO devices.assignments (org_id, id, target_id, profile_id, profile_version_id, created_at, updated_at)
SELECT t.org_id, @id, t.id, v.profile_id, v.id, now(), now()
FROM devices.targets t JOIN devices.profile_versions v ON v.org_id = t.org_id
WHERE t.org_id = @org_id AND t.id = @target_id AND v.id = @profile_version_id AND v.profile_id = @profile_id
RETURNING *;

-- name: GetAssignment :one
SELECT * FROM devices.assignments WHERE org_id = @org_id AND id = @id;

-- name: LockAssignment :one
-- An assignment locked for a change.
SELECT * FROM devices.assignments WHERE org_id = @org_id AND id = @id FOR UPDATE;

-- name: ListAssignments :many
-- A page of the assignments, live and retired, in the order of their ids, after the id of the last one seen.
SELECT * FROM devices.assignments
WHERE org_id = @org_id AND id > @after::uuid
ORDER BY id
LIMIT @page_size::int;

-- name: ListAssignmentsByTarget :many
-- A page of the assignments of a target, in the order of their ids.
SELECT * FROM devices.assignments
WHERE org_id = @org_id AND target_id = @target_id AND id > @after::uuid
ORDER BY id
LIMIT @page_size::int;

-- name: MoveAssignment :one
-- A live assignment moved to another version of its profile, at the version that was read; no row when the version moved.
UPDATE devices.assignments SET profile_version_id = @profile_version_id, version = version + 1, updated_at = now()
WHERE org_id = @org_id AND id = @id AND state = 'live' AND version = @version
RETURNING *;

-- name: RetireAssignment :one
-- A live assignment retired, at the version that was read.
UPDATE devices.assignments SET state = 'retired', retired_at = now(), version = version + 1, updated_at = now()
WHERE org_id = @org_id AND id = @id AND state = 'live' AND version = @version
RETURNING *;

-- name: LiveAssignmentOfTarget :one
-- How many live assignments a target has, up to one: whether it has any.
SELECT count(*) FROM (
    SELECT a.id FROM devices.assignments a WHERE a.org_id = @org_id AND a.target_id = @target_id AND a.state = 'live' LIMIT 1
) AS one;

-- name: LiveAssignmentOfProfile :one
-- How many live assignments a profile has, up to one: whether it has any.
SELECT count(*) FROM (
    SELECT a.id FROM devices.assignments a WHERE a.org_id = @org_id AND a.profile_id = @profile_id AND a.state = 'live' LIMIT 1
) AS one;

-- name: LiveAssignmentOfVersion :one
-- How many live assignments a version has, up to one: whether it has any.
SELECT count(*) FROM (
    SELECT a.id FROM devices.assignments a WHERE a.org_id = @org_id AND a.profile_version_id = @profile_version_id AND a.state = 'live' LIMIT 1
) AS one;

-- name: EraseAssignments :execrows
-- A batch of an Organization's assignments, for its deletion.
DELETE FROM devices.assignments
WHERE devices.assignments.org_id = @org_id::uuid AND devices.assignments.id IN (
    SELECT a.id FROM devices.assignments a WHERE a.org_id = @org_id::uuid ORDER BY a.id LIMIT @batch::int
);
