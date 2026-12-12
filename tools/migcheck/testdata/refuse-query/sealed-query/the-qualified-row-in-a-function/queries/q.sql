-- name: A :many
SELECT count(DISTINCT probe.t.*) AS c FROM probe.t WHERE org_id = @org_id;
