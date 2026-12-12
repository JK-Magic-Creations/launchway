-- name: A :exec
INSERT INTO probe.t (org_id, id, w_sealed) SELECT @org_id::uuid, unnest(@ids::uuid[]), unnest(array_agg(@values_sealed::bytea[]));
