-- name: A :many
WITH s AS (SELECT id, w_sealed FROM probe.t WHERE org_id = @org_id) SELECT id FROM s WHERE w_sealed = @guess::bytea;
