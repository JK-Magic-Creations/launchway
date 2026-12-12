-- name: A :many
SELECT id FROM probe.t t WHERE org_id = @org_id AND (t).w_sealed = @guess::bytea ORDER BY (t).w_sealed;
