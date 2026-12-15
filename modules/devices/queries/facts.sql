-- name: UpsertFact :execrows
-- A fact of a device from a source, seen at a time. A report no newer than the row's own changes nothing: no row is affected.
-- No row is affected either when the device is not one of the Organization's.
INSERT INTO devices.device_facts (org_id, id, device_id, name, source, value, seen_at, recorded_at)
SELECT d.org_id, @id, d.id, @name::text, @source::text, @value::jsonb, @seen_at::timestamptz, now() FROM devices.devices d WHERE d.org_id = @org_id AND d.id = @device_id
ON CONFLICT (org_id, device_id, name, source) DO UPDATE
SET value = EXCLUDED.value, seen_at = EXCLUDED.seen_at, recorded_at = now()
WHERE devices.device_facts.seen_at < EXCLUDED.seen_at;

-- name: CountFacts :one
-- How many facts a device holds, from every source.
SELECT count(*) FROM devices.device_facts WHERE org_id = @org_id AND device_id = @device_id;

-- name: ListFacts :many
-- A page of the facts of a device in the order of their names and sources, after the last one seen.
SELECT * FROM devices.device_facts
WHERE org_id = @org_id AND device_id = @device_id AND (name, source) > (@after_name::text, @after_source::text)
ORDER BY name, source
LIMIT @page_size::int;

-- name: EraseFacts :execrows
-- A batch of an Organization's device facts, for its deletion.
DELETE FROM devices.device_facts
WHERE devices.device_facts.org_id = @org_id::uuid AND devices.device_facts.id IN (
    SELECT f.id FROM devices.device_facts f WHERE f.org_id = @org_id::uuid ORDER BY f.id LIMIT @batch::int
);
