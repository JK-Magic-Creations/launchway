-- name: A :one
INSERT INTO probe.t (org_id, id, w_sealed) VALUES (@org_id, @id, @w_sealed::bytea);
