-- name: A :many
SELECT id FROM probe.t WHERE org_id = @org_id AND w_sealed::text = @guess::text;
