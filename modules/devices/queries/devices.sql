-- name: CreateDevice :one
-- A new device in the state invited.
INSERT INTO devices.devices (org_id, id, name, platform, form, ownership, control_level, holder_id, site, state, state_changed_at, created_at, updated_at)
VALUES (@org_id, @id, @name, @platform, @form, @ownership, @control_level, @holder_id, @site, 'invited', now(), now(), now())
RETURNING *;

-- name: GetDevice :one
SELECT * FROM devices.devices WHERE org_id = @org_id AND id = @id;

-- name: LockDevice :one
-- A device locked for a change: changes of one device run one after the other.
SELECT * FROM devices.devices WHERE org_id = @org_id AND id = @id FOR UPDATE;

-- name: ListDevices :many
-- A page of the devices in the order of their ids, after the id of the last one seen.
SELECT * FROM devices.devices
WHERE org_id = @org_id AND id > @after::uuid
ORDER BY id
LIMIT @page_size::int;

-- name: ListDevicesByState :many
-- A page of the devices in one state, in the order of their ids.
SELECT * FROM devices.devices
WHERE org_id = @org_id AND state = @state AND id > @after::uuid
ORDER BY id
LIMIT @page_size::int;

-- name: ListDevicesByHolder :many
-- A page of the devices a member holds, in the order of their ids.
SELECT * FROM devices.devices
WHERE org_id = @org_id AND holder_id = @holder_id AND id > @after::uuid
ORDER BY id
LIMIT @page_size::int;

-- name: UpdateDevice :one
-- The new label, site and holder of a device, at the version that was read; no row when the version moved.
UPDATE devices.devices
SET name = @name, site = @site, holder_id = @holder_id, version = version + 1, updated_at = now()
WHERE org_id = @org_id AND id = @id AND version = @version
RETURNING *;

-- name: SetDeviceState :one
-- A device moved to another state, at the version that was read; no row when the version moved.
UPDATE devices.devices
SET state = @state, state_changed_at = now(), version = version + 1, updated_at = now()
WHERE org_id = @org_id AND id = @id AND version = @version
RETURNING *;

-- name: NoteReport :one
-- The device has reported a fact seen at a time: the time of its latest report moves forward, never back.
UPDATE devices.devices
SET last_reported_at = greatest(last_reported_at, @seen_at::timestamptz), version = version + 1, updated_at = now()
WHERE org_id = @org_id AND id = @id
RETURNING *;

-- name: AddHistory :exec
-- A change of enrollment state of a device.
-- No row when the device is not one of the Organization's.
INSERT INTO devices.enrollment_history (org_id, id, device_id, from_state, to_state, channel, reason, actor_kind, actor_id, created_at)
SELECT d.org_id, @id, d.id, sqlc.narg('from_state')::text, @to_state::text, sqlc.narg('channel')::text, sqlc.narg('reason')::text, @actor_kind::text,
    sqlc.narg('actor_id')::uuid, now()
FROM devices.devices d WHERE d.org_id = @org_id AND d.id = @device_id;

-- name: ListHistory :many
-- A page of the history of a device in the order of its ids, which are time ordered, after the id of the last one seen.
SELECT * FROM devices.enrollment_history
WHERE org_id = @org_id AND device_id = @device_id AND id > @after::uuid
ORDER BY id
LIMIT @page_size::int;

-- name: AddIdentifier :one
-- An identifier of a device. A value another device of the Organization holds under the scheme is refused by the unique index.
-- No row when the device is not one of the Organization's.
INSERT INTO devices.device_identifiers (org_id, id, device_id, scheme, value, created_at)
SELECT d.org_id, @id, d.id, @scheme::text, @value::text, now() FROM devices.devices d WHERE d.org_id = @org_id AND d.id = @device_id
RETURNING *;

-- name: IdentifierOwner :one
-- The device that holds a value under a scheme.
SELECT device_id FROM devices.device_identifiers WHERE org_id = @org_id AND scheme = @scheme AND value = @value;

-- name: IdentifiersOf :many
-- The identifiers of a set of devices, in the order of the devices' ids and their own.
SELECT * FROM devices.device_identifiers
WHERE org_id = @org_id AND device_id = ANY(@device_ids::uuid[])
ORDER BY device_id, id;

-- name: EraseHistory :execrows
-- A batch of an Organization's enrollment history, for its deletion.
DELETE FROM devices.enrollment_history
WHERE devices.enrollment_history.org_id = @org_id::uuid AND devices.enrollment_history.id IN (
    SELECT h.id FROM devices.enrollment_history h WHERE h.org_id = @org_id::uuid ORDER BY h.id LIMIT @batch::int
);

-- name: EraseIdentifiers :execrows
-- A batch of an Organization's device identifiers, for its deletion.
DELETE FROM devices.device_identifiers
WHERE devices.device_identifiers.org_id = @org_id::uuid AND devices.device_identifiers.id IN (
    SELECT i.id FROM devices.device_identifiers i WHERE i.org_id = @org_id::uuid ORDER BY i.id LIMIT @batch::int
);

-- name: EraseDevices :execrows
-- A batch of an Organization's devices, for its deletion.
DELETE FROM devices.devices
WHERE devices.devices.org_id = @org_id::uuid AND devices.devices.id IN (
    SELECT d.id FROM devices.devices d WHERE d.org_id = @org_id::uuid ORDER BY d.id LIMIT @batch::int
);
