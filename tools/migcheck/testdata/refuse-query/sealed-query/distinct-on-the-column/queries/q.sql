-- name: A :many
SELECT DISTINCT ON (w_sealed) id FROM probe.t WHERE org_id = @org_id ORDER BY w_sealed;
