-- name: InsertIdentifier :exec
-- An identifier on a record; refused when the scheme asks for a value held once and another record holds it.
INSERT INTO inventory.identifiers (org_id, id, level, subject_id, scheme_id, value, is_unique)
VALUES (@org_id, @id, @level, @subject_id, @scheme_id, @value, @is_unique);

-- name: DeleteIdentifier :execrows
-- An identifier taken off a record.
DELETE FROM inventory.identifiers WHERE org_id = @org_id AND subject_id = @subject_id AND scheme_id = @scheme_id AND value = @value;

-- name: IdentifiersOf :many
-- The identifiers of the records named, with the key of each scheme, for the answer that shows them.
SELECT i.subject_id, s.key AS scheme, i.value
FROM inventory.identifiers i
JOIN inventory.identifier_schemes s ON s.org_id = i.org_id AND s.id = i.scheme_id
WHERE i.org_id = @org_id AND i.level = @level AND i.subject_id = ANY (@ids::uuid[])
ORDER BY i.subject_id, s.key, i.value;

-- name: MatchIdentifier :many
-- The ids of the records of a level that carry a value of a scheme, at most row_limit.
SELECT subject_id FROM inventory.identifiers
WHERE org_id = @org_id AND scheme_id = @scheme_id AND value = @value AND level = @level
ORDER BY subject_id
LIMIT @row_limit::int;

-- name: EraseIdentifiers :execrows
-- A batch of an Organization's identifiers, for its deletion.
DELETE FROM inventory.identifiers
WHERE inventory.identifiers.org_id = @org_id::uuid AND inventory.identifiers.id IN (
    SELECT i.id FROM inventory.identifiers i WHERE i.org_id = @org_id::uuid ORDER BY i.id LIMIT @batch::int
);
