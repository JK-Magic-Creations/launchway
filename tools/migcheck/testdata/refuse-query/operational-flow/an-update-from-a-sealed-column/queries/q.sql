-- name: A :exec
UPDATE probe.t SET n = length(w_sealed) WHERE org_id = @org_id AND id = @id;
