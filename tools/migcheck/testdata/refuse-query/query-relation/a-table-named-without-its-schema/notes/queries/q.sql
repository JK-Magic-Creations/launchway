-- name: A :exec
WITH gone AS (SELECT id FROM notes.notes WHERE org_id = @org_id)
UPDATE notes SET body = '' WHERE id IN (SELECT id FROM gone);
