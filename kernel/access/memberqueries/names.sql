-- name: SetMemberName :exec
-- Gives a member of the Organization a name, in the place of the one they had.
INSERT INTO kernel.member_names (org_id, id, name_sealed) VALUES (@org_id, @id, @name_sealed)
ON CONFLICT (org_id, id) DO UPDATE SET name_sealed = excluded.name_sealed;

-- name: GetMemberName :one
-- The name a member of the Organization goes by.
SELECT name_sealed FROM kernel.member_names WHERE org_id = @org_id AND id = @id;

-- name: SweepFormerNames :execrows
-- Removes the names of members who left before a time: at most row_limit, skipping one another transaction holds.
DELETE FROM kernel.member_names
WHERE (org_id, id) IN (SELECT n.org_id, n.id FROM kernel.member_names n WHERE n.org_id = @org_id AND n.left_at < @before::timestamptz ORDER BY n.left_at LIMIT @row_limit FOR UPDATE SKIP LOCKED);
