-- name: A :exec
INSERT INTO probe.t (org_id, id, w_sealed) SELECT @org_id, @id, x.w_sealed FROM (SELECT @plain::bytea AS w_sealed) x;
