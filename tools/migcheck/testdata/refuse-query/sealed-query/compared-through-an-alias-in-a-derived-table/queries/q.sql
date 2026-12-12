-- name: A :many
SELECT id FROM (SELECT id, w_sealed AS v FROM probe.t WHERE org_id = @org_id) s WHERE v = @guess::bytea ORDER BY v;
