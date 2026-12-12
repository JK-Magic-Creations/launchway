-- name: A :exec
UPDATE probe.t SET w_sealed = w_sealed || @x WHERE org_id = @org_id AND id = @id;
