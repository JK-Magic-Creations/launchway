-- name: A :exec
INSERT INTO probe.t (org_id, id, w_sealed) SELECT @org_id, @id, w_sealed FROM probe.t UNION ALL SELECT @org_id, @id, @plain::bytea;
