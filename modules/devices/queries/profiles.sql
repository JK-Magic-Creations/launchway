-- name: CreateProfile :one
-- A new live profile with no version. A name another live profile holds is refused by the unique index.
INSERT INTO devices.profiles (org_id, id, name, name_key, description, platform, created_at, updated_at)
VALUES (@org_id, @id, @name, @name_key, @description, @platform, now(), now())
RETURNING *;

-- name: GetProfile :one
SELECT * FROM devices.profiles WHERE org_id = @org_id AND id = @id;

-- name: LockProfile :one
-- A profile locked for a change: changes of one profile, and the numbering of its versions, run one after the other.
SELECT * FROM devices.profiles WHERE org_id = @org_id AND id = @id FOR UPDATE;

-- name: ListProfiles :many
-- A page of the profiles, live and retired, in the order of their ids, after the id of the last one seen.
SELECT * FROM devices.profiles
WHERE org_id = @org_id AND id > @after::uuid
ORDER BY id
LIMIT @page_size::int;

-- name: UpdateProfile :one
-- The new name, description and platform of a live profile, at the version that was read; no row when the version moved.
UPDATE devices.profiles
SET name = @name, name_key = @name_key, description = @description, platform = @platform, version = version + 1, updated_at = now()
WHERE org_id = @org_id AND id = @id AND state = 'live' AND version = @version
RETURNING *;

-- name: RetireProfile :one
-- A live profile retired, at the version that was read.
UPDATE devices.profiles SET state = 'retired', retired_at = now(), version = version + 1, updated_at = now()
WHERE org_id = @org_id AND id = @id AND state = 'live' AND version = @version
RETURNING *;

-- name: NextVersionNumber :one
-- The profile has a new version: its count moves up by one.
UPDATE devices.profiles SET latest_number = latest_number + 1, version = version + 1, updated_at = now()
WHERE org_id = @org_id AND id = @id AND state = 'live'
RETURNING *;

-- name: CreateVersion :one
-- A version of a profile, with the number the profile gave it.
-- No row when the profile is not one of the Organization's.
INSERT INTO devices.profile_versions (org_id, id, profile_id, number, content, content_sha256, origin, origin_ref, note, created_at)
SELECT p.org_id, @id, p.id, @number::int, @content::text, @content_sha256::text, @origin::text, sqlc.narg('origin_ref')::text, @note::text, now()
FROM devices.profiles p WHERE p.org_id = @org_id AND p.id = @profile_id
RETURNING *;

-- name: VersionByNumber :one
SELECT * FROM devices.profile_versions WHERE org_id = @org_id AND profile_id = @profile_id AND number = @number;

-- name: VersionByID :one
SELECT * FROM devices.profile_versions WHERE org_id = @org_id AND id = @id;

-- name: ListVersions :many
-- A page of the versions of a profile in the order of their numbers, after the number of the last one seen.
SELECT * FROM devices.profile_versions
WHERE org_id = @org_id AND profile_id = @profile_id AND number > @after::int
ORDER BY number
LIMIT @page_size::int;

-- name: RetireVersion :one
-- A version made unassignable. Only the time it was retired is set: its content never changes.
UPDATE devices.profile_versions SET retired_at = now()
WHERE org_id = @org_id AND profile_id = @profile_id AND number = @number AND retired_at IS NULL
RETURNING *;

-- name: EraseVersions :execrows
-- A batch of an Organization's profile versions, for its deletion.
DELETE FROM devices.profile_versions
WHERE devices.profile_versions.org_id = @org_id::uuid AND devices.profile_versions.id IN (
    SELECT v.id FROM devices.profile_versions v WHERE v.org_id = @org_id::uuid ORDER BY v.id LIMIT @batch::int
);

-- name: EraseProfiles :execrows
-- A batch of an Organization's profiles, for its deletion.
DELETE FROM devices.profiles
WHERE devices.profiles.org_id = @org_id::uuid AND devices.profiles.id IN (
    SELECT p.id FROM devices.profiles p WHERE p.org_id = @org_id::uuid ORDER BY p.id LIMIT @batch::int
);

-- name: VersionNumbers :many
-- The numbers of a set of versions of profiles.
SELECT id, number FROM devices.profile_versions WHERE org_id = @org_id AND id = ANY(@ids::uuid[]);

-- name: ShareProfile :one
-- A profile locked against its retirement, and the retirement of its versions, while a change that names it is made: both take the
-- lock for update, so one of the two waits for the other and then sees what it did.
SELECT * FROM devices.profiles WHERE org_id = @org_id AND id = @id FOR SHARE;
