-- name: A :exec
UPDATE probe.t SET n = length(e_bidx) WHERE org_id = @org_id AND id = @id;
