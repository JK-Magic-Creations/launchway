-- name: A :exec
WITH x AS (SELECT @plain::bytea AS w_sealed) UPDATE probe.t SET w_sealed = x.w_sealed FROM x WHERE probe.t.org_id = @org_id AND probe.t.id = @id;
