-- name: InsertStar :execrows
-- A member's star on a Project; no row when it is there already.
INSERT INTO inventory.stars (org_id, id, member_id, project_id, path) VALUES (@org_id, @id, @member_id, @project_id, @path)
ON CONFLICT (org_id, member_id, project_id) DO NOTHING;

-- name: DeleteStar :execrows
-- A member's star on a Project.
DELETE FROM inventory.stars WHERE org_id = @org_id AND member_id = @member_id AND project_id = @project_id;

-- name: CountStars :one
-- How many Projects a member starred, counted up to a bound.
SELECT count(*) FROM (SELECT 1 FROM inventory.stars WHERE org_id = @org_id AND member_id = @member_id LIMIT @bound::int) AS counted;

-- name: StarredAmong :many
-- Which of the Projects named a member starred.
SELECT project_id FROM inventory.stars WHERE org_id = @org_id AND member_id = @member_id AND project_id = ANY (@ids::uuid[]);

-- name: EraseStars :execrows
-- A batch of an Organization's stars, for its deletion.
DELETE FROM inventory.stars
WHERE inventory.stars.org_id = @org_id::uuid AND inventory.stars.id IN (
    SELECT s.id FROM inventory.stars s WHERE s.org_id = @org_id::uuid ORDER BY s.id LIMIT @batch::int
);
