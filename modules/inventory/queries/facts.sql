-- name: GetFacts :one
SELECT * FROM inventory.project_facts WHERE org_id = @org_id AND id = @id;

-- name: LockFacts :one
-- The facts of a Project locked for a change.
SELECT * FROM inventory.project_facts WHERE org_id = @org_id AND id = @id FOR UPDATE;

-- name: InsertFacts :one
-- The first facts of a Project.
INSERT INTO inventory.project_facts (org_id, id, description, owner_id, support_group, importance, product_id, links, source)
VALUES (@org_id, @id, @description, @owner_id, @support_group, @importance, @product_id, @links::jsonb, @source)
RETURNING *;

-- name: UpdateFacts :one
-- The new facts of a Project, at the version that was read; no row when the version moved.
UPDATE inventory.project_facts
SET description = @description, owner_id = @owner_id, support_group = @support_group, importance = @importance, product_id = @product_id,
    links = @links::jsonb, source = @source, version = version + 1, updated_at = now()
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
INSERT INTO inventory.project_tags (org_id, id, tag, project_id)
SELECT @org_id, i.id, t.tag, @project_id
FROM unnest(@ids::uuid[]) WITH ORDINALITY AS i (id, n)
JOIN unnest(@tags::text[]) WITH ORDINALITY AS t (tag, n) ON t.n = i.n;

-- name: CountProductProjects :one
-- How many Projects are part of a Product, counted up to a bound.
SELECT count(*) FROM (SELECT 1 FROM inventory.project_facts WHERE org_id = @org_id AND product_id = @product_id LIMIT @bound::int) AS counted;

-- name: MatchFacts :many
-- The ids of the Projects whose facts fit every filter given, at most row_limit: a Product, an owner, a tag.
SELECT f.id FROM inventory.project_facts f
WHERE f.org_id = @org_id
  AND (NOT @has_product::bool OR f.product_id = @product_id)
  AND (NOT @has_owner::bool OR f.owner_id = @owner_id)
  AND (@tag::text = '' OR EXISTS (SELECT 1 FROM inventory.project_tags t WHERE t.org_id = f.org_id AND t.tag = @tag::text AND t.project_id = f.id))
ORDER BY f.id
LIMIT @row_limit::int;

-- name: MatchStarred :many
-- The ids of the Projects a member starred whose facts fit every filter given (a Project with no facts fits none that is given),
-- at most row_limit.
SELECT s.project_id FROM inventory.stars s
LEFT JOIN inventory.project_facts f ON f.org_id = s.org_id AND f.id = s.project_id
WHERE s.org_id = @org_id AND s.member_id = @member_id
  AND (NOT @has_product::bool OR f.product_id = @product_id)
  AND (NOT @has_owner::bool OR f.owner_id = @owner_id)
  AND (@tag::text = '' OR EXISTS (SELECT 1 FROM inventory.project_tags t WHERE t.org_id = s.org_id AND t.tag = @tag::text AND t.project_id = s.project_id))
ORDER BY s.project_id
LIMIT @row_limit::int;

-- name: SearchFacts :many
-- The ids of the Projects whose facts hold a lower-case text: the description, the support group, a tag, the name or slug of the Product.
SELECT f.id FROM inventory.project_facts f
WHERE f.org_id = @org_id AND (
    position(@q::text IN lower(f.description)) > 0
    OR position(@q::text IN lower(coalesce(f.support_group, ''))) > 0
    OR EXISTS (SELECT 1 FROM inventory.project_tags t WHERE t.org_id = f.org_id AND t.project_id = f.id AND position(@q::text IN t.tag) > 0)
    OR EXISTS (SELECT 1 FROM inventory.products p WHERE p.org_id = f.org_id AND p.id = f.product_id
               AND (position(@q::text IN lower(p.name)) > 0 OR position(@q::text IN p.slug) > 0))
)
ORDER BY f.id
LIMIT @row_limit::int;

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
