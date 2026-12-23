-- name: CreateMirror :one
-- A new push mirror of a live repository.
INSERT INTO git.push_mirrors (org_id, id, repository_id, target_url, credential_store, credential_key, prune_mode, pool_id, interval_ms, refs_filter,
    is_enabled, allow_internal, created_at)
SELECT @org_id, @id, r.id, @target_url, @credential_store, @credential_key, @prune_mode, @pool_id, @interval_ms::bigint, @refs_filter::text[],
    @is_enabled, @allow_internal, @now::timestamptz
FROM git.repositories r WHERE r.org_id = @org_id AND r.id = @repository_id AND r.state = 'live'
RETURNING *;

-- name: CreateMirrorState :one
-- The state of a new mirror: out of date, and due at once.
INSERT INTO git.push_mirror_states (org_id, id, state, due_gen, next_due_at)
VALUES (@org_id, @id, 'due', 1, @now::timestamptz)
RETURNING *;

-- name: CountMirrors :one
-- How many push mirrors a repository has.
SELECT count(*) FROM git.push_mirrors WHERE org_id = @org_id AND repository_id = @repository_id;

-- name: MirrorByID :one
-- A push mirror of a repository.
SELECT * FROM git.push_mirrors WHERE org_id = @org_id AND repository_id = @repository_id AND id = @id;

-- name: LockMirror :one
-- A push mirror of an id, locked for a change: changes of one mirror run one after the other.
SELECT * FROM git.push_mirrors WHERE org_id = @org_id AND id = @id FOR UPDATE;

-- name: LockRepositoryMirrors :many
-- The enabled push mirrors of a repository, locked in the order of their ids: every change of a mirror takes the lock of its settings
-- row first and then its state, and a push takes the same order, so the two never wait for each other.
SELECT * FROM git.push_mirrors WHERE org_id = @org_id AND repository_id = @repository_id AND is_enabled ORDER BY id FOR UPDATE;

-- name: ListMirrors :many
-- The push mirrors of a repository, in the order of their ids, after a cursor.
SELECT * FROM git.push_mirrors WHERE org_id = @org_id AND repository_id = @repository_id AND id > @after::uuid ORDER BY id LIMIT @size;

-- name: UpdateMirror :one
-- The settings of a push mirror.
UPDATE git.push_mirrors
SET target_url = @target_url, credential_store = @credential_store, credential_key = @credential_key, prune_mode = @prune_mode,
    pool_id = @pool_id, interval_ms = @interval_ms::bigint, refs_filter = @refs_filter::text[], is_enabled = @is_enabled, allow_internal = @allow_internal
WHERE org_id = @org_id AND id = @id
RETURNING *;

-- name: DeleteMirror :execrows
-- A push mirror removed; its state goes with it.
DELETE FROM git.push_mirrors WHERE org_id = @org_id AND repository_id = @repository_id AND id = @id;

-- name: DisableMirror :execrows
-- A push mirror turned off.
UPDATE git.push_mirrors SET is_enabled = false WHERE org_id = @org_id AND id = @id AND is_enabled;

-- name: MirrorState :one
-- The state of the copying of a mirror.
SELECT * FROM git.push_mirror_states WHERE org_id = @org_id AND id = @id;

-- name: MirrorStates :many
-- The states of the copying of several mirrors.
SELECT * FROM git.push_mirror_states WHERE org_id = @org_id AND id = ANY(@ids::uuid[]) ORDER BY id;

-- name: MarkMirrorsDue :many
-- A change reached the repository: every enabled mirror of it is out of date. A mirror at rest is due now; one waiting out a backoff
-- keeps its time, one with an item out is due again when the item ends, and one with no pool or no source stays so until a person
-- changes it or asks for a push.
UPDATE git.push_mirror_states s
SET due_gen = s.due_gen + 1,
    state = CASE WHEN s.state IN ('queued', 'no_pool', 'no_source') THEN s.state ELSE 'due' END,
    next_due_at = CASE WHEN s.state = 'idle' THEN @now::timestamptz ELSE s.next_due_at END
FROM git.push_mirrors m
WHERE m.org_id = @org_id AND m.repository_id = @repository_id AND m.is_enabled AND s.org_id = m.org_id AND s.id = m.id
RETURNING s.*;

-- name: MarkMirrorDue :one
-- A push now, asked for by a person: the mirror is out of date and due at once, whatever backoff it was waiting out.
UPDATE git.push_mirror_states
SET due_gen = due_gen + 1,
    state = CASE WHEN state = 'queued' THEN 'queued' ELSE 'due' END,
    next_due_at = CASE WHEN state = 'queued' THEN next_due_at ELSE @now::timestamptz END
WHERE org_id = @org_id AND id = @id
RETURNING *;

-- name: MirrorNewTarget :one
-- The mirror pushes somewhere else, or other refs: nothing is known of what the new target holds, so the last success is forgotten and
-- the first push to it never prunes.
UPDATE git.push_mirror_states SET last_success_at = NULL WHERE org_id = @org_id AND id = @id
RETURNING *;

-- name: MirrorNoSource :one
-- The item of a mirror ended with the result no_source, which no retry changes: the mirror rests with no item until it is changed or
-- pushed on purpose.
UPDATE git.push_mirror_states
SET state = 'no_source', item_id = NULL, next_due_at = NULL, last_result = 'no_source'
WHERE org_id = @org_id AND id = @id AND item_id = @item_id
RETURNING *;

-- name: MirrorNoPool :one
-- A due mirror whose pool of Stations is gone: it rests with the result no_pool, holds no item and waits for a person.
UPDATE git.push_mirror_states
SET state = 'no_pool', item_id = NULL, next_due_at = NULL, last_result = 'no_pool'
WHERE org_id = @org_id AND id = @id AND state = 'due'
RETURNING *;

-- name: QueueMirror :one
-- A due mirror whose item was queued: it holds the item and the count the item brings the target to.
UPDATE git.push_mirror_states
SET state = 'queued', item_id = @item_id, queued_gen = due_gen
WHERE org_id = @org_id AND id = @id AND state = 'due'
RETURNING *;

-- name: MirrorPushed :one
-- The item of a mirror ended well: the target has what the mirror had when the item was queued, and the mirror is at rest, or due
-- again when a change arrived meanwhile.
UPDATE git.push_mirror_states
SET state = CASE WHEN due_gen > queued_gen THEN 'due' ELSE 'idle' END, item_id = NULL, attempts = 0,
    next_due_at = CASE WHEN due_gen > queued_gen THEN @now::timestamptz ELSE NULL END,
    last_success_at = @now::timestamptz, last_result = @result
WHERE org_id = @org_id AND id = @id AND item_id = @item_id
RETURNING *;

-- name: MirrorPushFailed :one
-- The item of a mirror ended badly or was lost: the mirror is due again after the backoff, and keeps the result code.
UPDATE git.push_mirror_states
SET state = 'due', item_id = NULL, attempts = @attempts::int, next_due_at = @next_due_at::timestamptz,
    last_result = @result
WHERE org_id = @org_id AND id = @id AND item_id = @item_id
RETURNING *;

-- name: MirrorRest :one
-- A mirror whose item was canceled (it was disabled while out): it is at rest.
UPDATE git.push_mirror_states
SET state = 'idle', item_id = NULL, next_due_at = NULL
WHERE org_id = @org_id AND id = @id
RETURNING *;

-- name: MirrorRepositoryName :one
-- The name of the live repository of a mirror, for the Station that pushes it.
SELECT name FROM git.repositories WHERE org_id = @org_id AND id = @id AND state = 'live';

-- name: MirrorSchedule :one
-- When the interval of a mirror is next due.
SELECT due_at FROM git.push_mirror_schedules WHERE org_id = @org_id AND id = @id;

-- name: SetMirrorSchedule :exec
-- The one moment the interval of a mirror is next due.
INSERT INTO git.push_mirror_schedules (org_id, id, due_at)
VALUES (@org_id, @id, @due_at::timestamptz)
ON CONFLICT (org_id, id) DO UPDATE SET due_at = excluded.due_at;

-- name: DropMirrorSchedule :exec
-- A mirror with no interval, or disabled, has no moment to come.
DELETE FROM git.push_mirror_schedules WHERE org_id = @org_id AND id = @id;
