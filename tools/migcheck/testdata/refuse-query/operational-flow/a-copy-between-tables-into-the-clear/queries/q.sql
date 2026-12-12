-- name: A :exec
INSERT INTO probe.t (org_id, id, n) SELECT org_id, id, length(w_sealed) FROM probe.t WHERE org_id = @org_id;
