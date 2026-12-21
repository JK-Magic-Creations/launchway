
-- name: LockFacts :one
-- The facts of a Project locked for a change.
SELECT * FROM inventory.project_facts WHERE org_id = @org_id AND id = @id FOR UPDATE;

-- name: InsertFacts :one
-- The first facts of a Project.
INSERT INTO inventory.project_facts (org_id, id, description, owner_id, support_group, importance, product_id, links, path, source)
VALUES (@org_id, @id, @description, @owner_id, @support_group, @importance, @product_id, @links::jsonb, @path, @source)
RETURNING *;

-- name: UpdateFacts :one
-- The new facts of a Project, at the version that was read; no row when the version moved.
UPDATE inventory.project_facts
SET description = @description, owner_id = @owner_id, support_group = @support_group, importance = @importance, product_id = @product_id,
    links = @links::jsonb, path = @path, source = @source, version = version + 1, updated_at = now()
WHERE org_id = @org_id AND id = @id AND version = @version
RETURNING *;

-- name: FactsByProjects :many
-- The facts of the Projects named, for the answer that shows a page.
SELECT * FROM inventory.project_facts WHERE org_id = @org_id AND id = ANY (@ids::uuid[]);

-- name: TagsByProjects :many
-- The tags of the Projects named.
SELECT project_id, tag FROM inventory.project_tags WHERE org_id = @org_id AND project_id = ANY (@ids::uuid[]) ORDER BY project_id, tag;

-- name: DeleteTags :execrows
-- Every tag of a Project.
DELETE FROM inventory.project_tags WHERE org_id = @org_id AND project_id = @project_id;

-- name: InsertTags :exec
-- The tags of a Project.
INSERT INTO inventory.project_tags (org_id, id, tag, project_id, path)
SELECT @org_id, i.id, t.tag, @project_id, @path
FROM unnest(@ids::uuid[]) WITH ORDINALITY AS i (id, n)
JOIN unnest(@tags::text[]) WITH ORDINALITY AS t (tag, n) ON t.n = i.n;

-- name: EraseFacts :execrows
-- A batch of an Organization's facts, for its deletion.
DELETE FROM inventory.project_facts
WHERE inventory.project_facts.org_id = @org_id::uuid AND inventory.project_facts.id IN (
    SELECT p.id FROM inventory.project_facts p WHERE p.org_id = @org_id::uuid ORDER BY p.id LIMIT @batch::int
);

-- name: EraseTags :execrows
-- A batch of an Organization's tags, for its deletion.
DELETE FROM inventory.project_tags
WHERE inventory.project_tags.org_id = @org_id::uuid AND inventory.project_tags.id IN (
    SELECT p.id FROM inventory.project_tags p WHERE p.org_id = @org_id::uuid ORDER BY p.id LIMIT @batch::int
);

-- name: RefreshFactsPath :execrows
-- The path of a Project, written beside its facts; the version does not move, for no fact changed.
UPDATE inventory.project_facts SET path = @path WHERE org_id = @org_id AND id = @id AND path <> @path;
