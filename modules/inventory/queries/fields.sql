-- name: InsertFieldDefinition :one
-- A new custom field.
INSERT INTO inventory.field_definitions (org_id, id, level, key, label, type, choices, is_required, editable_by)
VALUES (@org_id, @id, @level, @key, @label, @type, @choices::text[], @is_required, @editable_by)
RETURNING *;

-- name: GetFieldDefinition :one
SELECT * FROM inventory.field_definitions WHERE org_id = @org_id AND level = @level AND key = @key;

-- name: LockFieldDefinition :one
-- A custom field locked for a change.
SELECT * FROM inventory.field_definitions WHERE org_id = @org_id AND level = @level AND key = @key FOR UPDATE;

-- name: ListFieldDefinitions :many
-- A page of the custom fields in the order of their level and key, after the last one seen; level is empty for every level, state is
-- empty for every field, active or retired for those.
SELECT * FROM inventory.field_definitions
WHERE org_id = @org_id AND (level, key) > (@after_level::text, @after_key::text)
  AND (@level::text = '' OR level = @level::text)
  AND (@state::text = '' OR (retired_at IS NOT NULL) = (@state::text = 'retired'))
ORDER BY level, key
LIMIT @page_size::int;

-- name: FieldDefinitionsOf :many
-- Every custom field of a level, for the checks of a write and the answer that shows values.
SELECT * FROM inventory.field_definitions WHERE org_id = @org_id AND level = @level ORDER BY key;

-- name: RetireFieldDefinition :one
-- A custom field retired at the version that was read; no row when the version moved.
UPDATE inventory.field_definitions SET retired_at = now(), version = version + 1, updated_at = now()
WHERE org_id = @org_id AND id = @id AND version = @version
RETURNING *;

-- name: CountFieldDefinitions :one
-- How many custom fields the Organization has, counted up to a bound.
SELECT count(*) FROM (SELECT 1 FROM inventory.field_definitions WHERE org_id = @org_id LIMIT @bound::int) AS counted;

-- name: FieldValuesOf :many
-- The values of the records named, with the key of each field.
SELECT v.subject_id, d.key, v.value
FROM inventory.field_values v
JOIN inventory.field_definitions d ON d.org_id = v.org_id AND d.id = v.definition_id
WHERE v.org_id = @org_id AND v.level = @level AND v.subject_id = ANY (@ids::uuid[])
ORDER BY v.subject_id, d.key;

-- name: SetFieldValue :execrows
-- The value of a field on a record, made or changed; no row changes when the value is the same.
INSERT INTO inventory.field_values (org_id, id, definition_id, level, subject_id, value)
VALUES (@org_id, @id, @definition_id, @level, @subject_id, @value)
ON CONFLICT (org_id, subject_id, definition_id) DO UPDATE SET value = @value, updated_at = now()
WHERE inventory.field_values.value <> @value;

-- name: ClearFieldValue :execrows
-- The value of a field taken off a record.
DELETE FROM inventory.field_values WHERE org_id = @org_id AND subject_id = @subject_id AND definition_id = @definition_id;

-- name: MatchFieldValue :many
-- The ids of the records that hold a value of a field, at most row_limit.
SELECT subject_id FROM inventory.field_values
WHERE org_id = @org_id AND definition_id = @definition_id AND value = @value
ORDER BY subject_id
LIMIT @row_limit::int;

-- name: EraseFieldValues :execrows
-- A batch of an Organization's field values, for its deletion.
DELETE FROM inventory.field_values
WHERE inventory.field_values.org_id = @org_id::uuid AND inventory.field_values.id IN (
    SELECT v.id FROM inventory.field_values v WHERE v.org_id = @org_id::uuid ORDER BY v.id LIMIT @batch::int
);

-- name: EraseFieldDefinitions :execrows
-- A batch of an Organization's custom fields, for its deletion.
DELETE FROM inventory.field_definitions
WHERE inventory.field_definitions.org_id = @org_id::uuid AND inventory.field_definitions.id IN (
    SELECT d.id FROM inventory.field_definitions d WHERE d.org_id = @org_id::uuid ORDER BY d.id LIMIT @batch::int
);
