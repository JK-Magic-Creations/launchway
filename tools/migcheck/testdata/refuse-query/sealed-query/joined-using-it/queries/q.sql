-- name: A :many
SELECT a.id FROM probe.t a JOIN probe.t b USING (org_id, w_sealed) WHERE a.org_id = @org_id;
