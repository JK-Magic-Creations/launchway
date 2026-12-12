-- name: A :many
SELECT * FROM probe.t a JOIN probe.t b USING (org_id, id) WHERE a.org_id = @org_id ORDER BY 3;
