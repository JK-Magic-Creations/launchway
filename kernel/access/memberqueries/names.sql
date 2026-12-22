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

-- name: MarkFormerName :exec
-- The member has left: the name they went by is kept until it is swept or an Owner asks for it to go.
UPDATE kernel.member_names SET left_at = @left_at::timestamptz WHERE org_id = @org_id AND id = @id;

-- name: ListFormerNames :many
-- The members who left and whose name is still kept, after a member id, in id order: at most row_limit.
SELECT id, name_sealed, left_at FROM kernel.member_names
WHERE org_id = @org_id AND left_at IS NOT NULL AND id > @after ORDER BY id LIMIT @row_limit;

-- name: ForgetFormerName :execrows
-- Removes the name of a member who left; the name of one who is still a member is not found.
DELETE FROM kernel.member_names WHERE org_id = @org_id AND id = @id AND left_at IS NOT NULL;
