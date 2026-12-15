-- name: CreateTarget :one
-- A new live target. A name another live target holds is refused by the unique index.
INSERT INTO devices.targets (org_id, id, name, name_key, description, expression, created_at, updated_at)
VALUES (@org_id, @id, @name, @name_key, @description, @expression, now(), now())
RETURNING *;

-- name: GetTarget :one
SELECT * FROM devices.targets WHERE org_id = @org_id AND id = @id;

-- name: LockTarget :one
-- A target locked for a change.
SELECT * FROM devices.targets WHERE org_id = @org_id AND id = @id FOR UPDATE;

-- name: ListTargets :many
-- A page of the targets, live and retired, in the order of their ids, after the id of the last one seen.
SELECT * FROM devices.targets
WHERE org_id = @org_id AND id > @after::uuid
ORDER BY id
LIMIT @page_size::int;

-- name: UpdateTarget :one
-- The new name, description and rule of a live target, at the version that was read; no row when the version moved.
UPDATE devices.targets
SET name = @name, name_key = @name_key, description = @description, expression = @expression, version = version + 1, updated_at = now()
WHERE org_id = @org_id AND id = @id AND state = 'live' AND version = @version
RETURNING *;

-- name: RetireTarget :one
-- A live target retired, at the version that was read.
UPDATE devices.targets SET state = 'retired', retired_at = now(), version = version + 1, updated_at = now()
WHERE org_id = @org_id AND id = @id AND state = 'live' AND version = @version
RETURNING *;

-- name: EraseTargets :execrows
-- A batch of an Organization's targets, for its deletion.
DELETE FROM devices.targets
WHERE devices.targets.org_id = @org_id::uuid AND devices.targets.id IN (
    SELECT t.id FROM devices.targets t WHERE t.org_id = @org_id::uuid ORDER BY t.id LIMIT @batch::int
);

-- name: ShareTarget :one
-- A target locked against its retirement while a change that names it is made: a retirement takes the lock for update, so one of
-- the two waits for the other and then sees what it did.
SELECT * FROM devices.targets WHERE org_id = @org_id AND id = @id FOR SHARE;
